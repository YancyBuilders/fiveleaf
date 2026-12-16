// Package roundtable schedules bounded conversations through independent agent adapters.
package roundtable

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// ErrRoundLimit stops an automatic discussion that reached its configured
// round limit. A new message from the user starts a fresh allowance.
var ErrRoundLimit = errors.New("roundtable automatic round limit reached")

const (
	MaxMessageBytes      = 2 << 20
	MaxSystemPromptBytes = 64 << 10
	MaxHistoryBytes      = 8 << 20
	MaxHistoryMessages   = 200
	MaxContextMessages   = 100
	MaxMembers           = 64
	MaxHops              = 3
	MaxTasksPerTurn      = 12
)

var (
	ErrClosed               = errors.New("roundtable is closed")
	ErrNoMembers            = errors.New("no enabled agent is available")
	ErrUnknownAgent         = errors.New("target agent is not available")
	ErrModeratorUnavailable = errors.New("the roundtable moderator is not available")
	ErrInvalidAssignment    = errors.New("the moderator must name one available member by exact ID and give a specific assignment")
	ErrConclusionRequired   = errors.New("the moderator must give the final answer")
	ErrNoMemberEvidence     = errors.New("the moderator must ask a member for evidence before concluding")
	ErrNoAnswer             = errors.New("agent returned an empty reply")
	ErrTooLarge             = errors.New("message exceeds the size limit")
	ErrTurnActive           = errors.New("finish or stop the current turn first")
	ErrHumanChairRequired   = errors.New("the human must chair the meeting to publish a conclusion")
)

type Message struct {
	ID, Role, AgentID, Name, Text string
	Time                          time.Time
	Hop                           int
	Task                          *Task  `json:",omitempty"`
	Original                      string `json:"-"`
	ToolOnly                      bool   `json:"-"`
	HumanConclusion               bool   `json:"humanConclusion,omitempty"`
}

type Adapter interface {
	Call(context.Context, []Message) (Message, error)
}

type AdapterFunc func(context.Context, []Message) (Message, error)

func (f AdapterFunc) Call(ctx context.Context, messages []Message) (Message, error) {
	return f(ctx, messages)
}

type Member struct {
	ID, Name     string
	RoleID       string
	BindingID    string
	Capabilities []string
	Enabled      bool
	Adapter      Adapter
}

type Options struct {
	ContextMessages int
	MaxHops         int
	HumanChair      bool `json:"humanChair,omitempty"`
}

type Snapshot struct {
	Messages       []Message
	ActiveTask     Message
	ParallelTasks  []Message
	HasEarlier     bool
	Busy           bool
	HumanChair     bool
	ActiveAgent    string
	Error          string
	SystemPrompt   string
	Announcement   string
	Welcome        string
	AutoRoundLimit int
	Plan           *Plan
	Blackboard     []BlackboardRecord
	Goal           string
	// FullInputs is loaded on demand from the archive for the detailed task
	// graph. The normal snapshot keeps only bounded inputs for a cheap reopen.
	FullInputs map[string]string
}

type chain struct {
	ctx        context.Context
	cancel     context.CancelFunc
	generation uint64
	target     string
	text       string
	lastMember string
	hop        int
	inflight   bool
	discussion *discussion
	task       Message
	rounds     int
	roundLimit int
	parallel   []*parallelCall
}

type parallelCall struct {
	step     int
	member   Member
	hop      int
	task     Message
	finished Message
	pending  bool
	reply    reply
}

type reply struct {
	generation uint64
	member     Member
	hop        int
	message    Message
	err        error
}

// Room owns its history and cancellation lifetime. Public methods never wait for
// an adapter; a wake channel coalesces scheduling work on the room's goroutine.
type Room struct {
	mu         sync.Mutex
	members    []Member
	options    Options
	roundLimit int
	memory     memoryRecord
	daily      dailyMemory
	dayChanges memoryDayChanges
	recent     []Message
	messages   []Message
	archive    *archive
	earlier    bool
	system     string
	active     *Member
	err        string
	chain      *chain
	generation uint64
	next       int
	closeOnce  sync.Once
	wake       chan struct{}
	checkpoint chan struct{}
	results    chan reply
	events     chan struct{}
	done       chan struct{}
	flushed    chan struct{}
	playbook   *Playbook
}

func New(members []Member, opts Options) *Room {
	r := newRoom(members, opts)
	go r.run()
	return r
}

func newRoom(members []Member, opts Options) *Room {
	return &Room{
		members: cloneMembers(members), options: normalizeOptions(opts),
		wake: make(chan struct{}, 1), checkpoint: make(chan struct{}, 1), results: make(chan reply, 1),
		events: make(chan struct{}, 1), done: make(chan struct{}), flushed: make(chan struct{}),
	}
}

func normalizeOptions(opts Options) Options {
	if opts.ContextMessages <= 0 {
		opts.ContextMessages = 10
	}
	if opts.MaxHops <= 0 {
		opts.MaxHops = MaxHops
	}
	opts.ContextMessages = min(opts.ContextMessages, MaxContextMessages)
	opts.MaxHops = min(opts.MaxHops, MaxTasksPerTurn)
	return opts
}

func cloneMembers(members []Member) []Member {
	limit := MaxMembers
	if slices.ContainsFunc(members, func(member Member) bool { return member.ID == ModeratorID }) {
		limit++
	}
	result := make([]Member, 0, min(len(members), limit))
	seen := map[string]bool{}
	for _, member := range members {
		if len(result) == limit {
			break
		}
		if strings.TrimSpace(member.ID) == "" || seen[member.ID] || len(member.ID)+len(member.Name) > 4096 {
			continue
		}
		seen[member.ID] = true
		member.Capabilities = slices.Clone(member.Capabilities)
		if member.Name == "" {
			member.Name = member.ID
		}
		result = append(result, member)
	}
	return result
}

func available(member Member) bool {
	if !member.Enabled || member.Adapter == nil {
		return false
	}
	v := reflect.ValueOf(member.Adapter)
	switch v.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return !v.IsNil()
	}
	return true
}

func sameAdapter(a, b Adapter) bool {
	return a != nil && b != nil && reflect.TypeOf(a) == reflect.TypeOf(b) && reflect.TypeOf(a).Comparable() && a == b
}

// Send interrupts an older chain only after the new text and target are valid.
// A named target in a saved group can explicitly hand off to another member.
func (r *Room) Send(text, target string) error {
	return r.send(text, target, nil)
}

func (r *Room) Discuss(topic, text, target string) error {
	if target == "" && r.playbook != nil && hasPlaybookMember(r.members, *r.playbook) {
		return r.DiscussPlaybook(topic, text, target, *r.playbook)
	}
	if target == "" && r.archive != nil && r.archive.group.Plan != nil {
		if playbook, err := PlanPlaybookConfirmed(*r.archive.group.Plan); err == nil && hasPlaybookMember(r.members, *playbook) {
			return r.DiscussPlaybook(topic, text, target, *playbook)
		}
	}
	return r.send(text, target, &discussion{topic: topic, goal: text, assignment: text})
}

func hasPlaybookMember(members []Member, playbook Playbook) bool {
	for _, step := range playbook.Steps {
		if _, ok := exactMember(members, step.RoleID); !ok {
			return false
		}
	}
	return len(playbook.Steps) != 0
}

// DiscussPlaybook runs one answer as a bounded serial playbook. Each step sees
// only its own prompt snapshot and the previous handoff, not the full
// transcript. A human target keeps the existing direct-reply behavior.
func (r *Room) DiscussPlaybook(topic, text, target string, playbook Playbook) error {
	if err := playbook.Validate(); err != nil {
		return err
	}
	if target != "" {
		return r.Discuss(topic, text, target)
	}
	if _, ok := exactMember(r.members, playbook.Steps[0].RoleID); !ok {
		return ErrPlaybookUnavailable
	}
	return r.send(text, "", &discussion{topic: topic, goal: text, assignment: text, playbook: playbook.Clone()})
}

func validateHumanText(text string) error {
	if strings.TrimSpace(text) == "" {
		return errors.New("message is empty")
	}
	if len(text) > MaxMessageBytes {
		return ErrTooLarge
	}
	if !utf8.ValidString(text) {
		return errors.New("message must be UTF-8 text")
	}
	return nil
}

func (r *Room) send(text, target string, work *discussion) error {
	if err := validateHumanText(text); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed() {
		return ErrClosed
	}
	if target != "" {
		member, ok := directMember(r.members, target)
		if !ok {
			return ErrUnknownAgent
		}
		target = member.ID
	} else if hasLeadingMention(text) {
		index := mentionedMember(r.members, text)
		if index < 0 {
			return ErrUnknownAgent
		}
		if work != nil {
			target = r.members[index].ID
		}
	} else if work != nil && work.playbook == nil {
		if _, ok := exactMember(r.members, ModeratorID); !ok && !r.options.HumanChair {
			return ErrModeratorUnavailable
		}
	} else if !slices.ContainsFunc(r.members, available) {
		return ErrNoMembers
	}
	user, err := r.recordHumanLocked(text, false)
	if err != nil {
		return err
	}
	if work != nil && r.options.HumanChair && target == "" {
		r.notifyLocked()
		return nil
	}
	if work != nil && work.playbook != nil {
		if _, ok := exactMember(r.members, work.playbook.Steps[0].RoleID); !ok {
			return ErrPlaybookUnavailable
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	if work != nil {
		work.next, work.stage = target, Direct
		work.round = r.discussionRoundLocked()
		if target == "" && work.playbook != nil {
			work.next, work.stage = work.playbook.Steps[0].RoleID, Work
		} else if target == "" {
			work.next, work.stage = ModeratorID, Coordinate
		}
		work.turnID, work.remaining = user.ID, r.options.MaxHops-1
		work.humanChair = r.options.HumanChair
		work.delegated = target != "" || work.playbook != nil
		work.evidenceGoal = wantsMemberEvidence(work.goal)
		if work.humanChair || work.playbook != nil {
			work.remaining = 0
		}
	}
	limit := r.autoRoundLimitLocked()
	if work != nil && r.archive != nil {
		work.announcement = r.archive.group.Announcement
	}
	r.chain = &chain{ctx: ctx, cancel: cancel, generation: r.generation, target: target, text: text, discussion: work, roundLimit: limit}
	r.notifyLocked()
	r.scheduleLocked()
	return nil
}

// discussionRoundLocked numbers a new discussion from its user message. The
// message is already in r.messages, so count the user messages before it
// rather than the whole history.
func (r *Room) discussionRoundLocked() int {
	round := 1
	for index := len(r.messages) - 2; index >= 0; index-- {
		if r.messages[index].Role == "user" {
			round++
		}
	}
	return round
}

func (r *Room) autoRoundLimitLocked() int {
	if r.archive != nil && r.archive.group.AutoRoundLimit != 0 {
		return r.archive.group.AutoRoundLimit
	}
	if r.roundLimit > 0 {
		return r.roundLimit
	}
	return DefaultAutoRoundLimit
}

// SetRoundLimit changes the automatic discussion limit for a room without a
// saved group. Saved meetings keep their own setting in group.json.
func (r *Room) SetRoundLimit(limit int) error {
	if limit < 1 || limit > MaxAutoRoundLimit {
		return errors.New("round limit must be between 1 and 10")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed() {
		return ErrClosed
	}
	r.roundLimit = limit
	return nil
}

func (r *Room) recordHumanLocked(text string, conclusion bool) (Message, error) {
	user := Message{ID: rand.Text(), Role: "user", Text: text, Time: r.orderedTime(time.Now()), HumanConclusion: conclusion}
	if r.chain != nil && !user.Time.After(r.chain.task.Time) {
		user.Time = r.chain.task.Time.Add(time.Nanosecond)
	}
	if err := r.persistLocked(user); err != nil {
		return Message{}, err
	}
	if r.archive != nil {
		r.archive.board.Goal = text
		if err := writeRecord(filepath.Join(r.archive.dir, "blackboard.json"), r.archive.board); err != nil {
			return Message{}, err
		}
	}
	r.stopLocked()
	r.appendLocked(user)
	r.err = ""
	return user, nil
}

func (r *Room) PublishConclusion(text string) error {
	return r.publishConclusion(text, r.flushMemoryDayChanges)
}

func (r *Room) PublishConclusionWithDeferredMemory(text string) error {
	return r.publishConclusion(text, func() { go r.flushMemoryDayChanges() })
}

func (r *Room) publishConclusion(text string, flush func()) error {
	if err := validateHumanText(text); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.unlockMemoryDayChangesWith(flush)
	switch {
	case r.closed():
		return ErrClosed
	case !r.options.HumanChair:
		return ErrHumanChairRequired
	case r.chain != nil:
		return ErrTurnActive
	}
	if _, err := r.recordHumanLocked(text, true); err != nil {
		return err
	}
	r.notifyLocked()
	return nil
}

func (r *Room) SetMembers(members []Member) {
	members = cloneMembers(members)
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed() {
		return
	}
	r.setMembersLocked(members)
}

func (r *Room) setMembersLocked(members []Member) {
	r.members = members
	if current := r.chain; current != nil && current.discussion != nil && current.discussion.stage != Direct {
		if _, ok := exactMember(members, ModeratorID); !ok {
			r.err = ErrModeratorUnavailable.Error()
			r.stopLocked()
		}
	}
	if r.chain != nil && r.active != nil {
		member, ok := exactMember(members, r.active.ID)
		if !ok || !sameAdapter(member.Adapter, r.active.Adapter) {
			r.stopLocked()
		}
	}
	r.notifyLocked()
	r.scheduleLocked()
}

func (r *Room) SetOptions(opts Options) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.setOptionsLocked(opts)
}

func (r *Room) SetHumanChair(human bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	options := r.options
	options.HumanChair = human
	return r.setOptionsLocked(options)
}

func (r *Room) setOptionsLocked(opts Options) error {
	if r.closed() {
		return ErrClosed
	}
	if r.options.HumanChair != opts.HumanChair {
		if r.chain != nil {
			return ErrTurnActive
		}
		if _, ok := exactMember(r.members, ModeratorID); !opts.HumanChair && !ok {
			return ErrModeratorUnavailable
		}
	}
	opts = normalizeOptions(opts)
	if r.chain != nil && r.memory.Window == 0 && opts.ContextMessages != r.options.ContextMessages {
		return ErrMemoryBusy
	}
	if opts != r.options {
		if r.archive != nil {
			if err := r.archive.configure(opts, r.system); err != nil {
				return err
			}
		}
		r.options = opts
		r.notifyLocked()
	}
	return nil
}

func (r *Room) SetSystemPrompt(text string) error {
	if len(text) > MaxSystemPromptBytes {
		return ErrTooLarge
	}
	if !utf8.ValidString(text) {
		return errors.New("system prompt must be UTF-8 text")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed() {
		return ErrClosed
	}
	if r.system != text {
		if r.archive != nil {
			if err := r.archive.configure(r.options, text); err != nil {
				return err
			}
		}
		r.stopLocked()
		r.system = text
		r.err = ""
		r.notifyLocked()
	}
	return nil
}

func (r *Room) Clear() error {
	r.daily.mu.Lock()
	defer r.daily.mu.Unlock()
	r.mu.Lock()
	defer func() {
		r.mu.Unlock()
		_ = r.syncMemoryDays(false)
	}()
	if r.closed() {
		return ErrClosed
	}
	cleared := r.clearedMemoryLocked()
	if r.archive != nil {
		if err := r.archive.clear(cleared); err != nil {
			return err
		}
	}
	r.memory = cleared
	if r.chain != nil {
		r.chain.task = Message{}
	}
	r.stopLocked()
	r.messages, r.recent, r.err, r.next, r.earlier = nil, nil, "", 0, false
	if r.archive != nil {
		r.archive.board = blackboardFile{}
	}
	r.dayChanges = memoryDayChanges{reset: true}
	r.notifyLocked()
	return nil
}

func (r *Room) Stop() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.closed() {
		r.stopLocked()
		r.notifyLocked()
	}
}

func (r *Room) Close() {
	<-r.CloseAsync()
}

func (r *Room) CloseAsync() <-chan struct{} {
	r.closeOnce.Do(func() {
		close(r.done)
		go func() {
			r.mu.Lock()
			r.stopLocked()
			close(r.events)
			r.mu.Unlock()
			r.flushMemoryDayChanges()
			close(r.flushed)
		}()
	})
	return r.flushed
}

func (r *Room) closed() bool {
	select {
	case <-r.done:
		return true
	default:
		return false
	}
}

func (r *Room) Snapshot() Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	snapshot := Snapshot{Messages: slices.Clone(r.messages), HasEarlier: r.earlier, Busy: r.chain != nil, HumanChair: r.options.HumanChair, Error: r.err, SystemPrompt: r.system}
	if r.archive != nil {
		snapshot.Announcement, snapshot.Welcome, snapshot.AutoRoundLimit = r.archive.group.Announcement, r.archive.group.Welcome, r.archive.group.AutoRoundLimit
		snapshot.Blackboard = slices.Clone(r.archive.board.Records)
		snapshot.Goal = r.archive.board.Goal
		if r.archive.group.Plan != nil {
			plan := *r.archive.group.Plan
			snapshot.Plan = &plan
		}
	}
	if r.active != nil {
		snapshot.ActiveAgent = r.active.ID
		snapshot.ActiveTask = r.chain.task
		for _, call := range r.chain.parallel {
			message := call.task
			if !call.pending {
				message = call.finished
			}
			snapshot.ParallelTasks = append(snapshot.ParallelTasks, message)
		}
	}
	return snapshot
}

func (r *Room) Busy() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.chain != nil
}

// Events is a coalesced wake signal: read Snapshot for current state. It closes
// when the room closes; callers must stop listening when a receive returns false.
func (r *Room) Events() <-chan struct{} { return r.events }

func (r *Room) stopLocked() {
	r.generation++
	if r.chain != nil {
		r.chain.cancel()
		if len(r.chain.parallel) > 0 {
			r.storeParallelTasksLocked(r.chain)
		}
		r.finishTaskLocked(Stopped, "")
	}
	r.chain, r.active = nil, nil
}

func (r *Room) notifyLocked() {
	select {
	case r.events <- struct{}{}:
	default:
	}
}

func (r *Room) scheduleLocked() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *Room) recordLocked(message Message) error {
	message.Time = r.orderedTime(message.Time)
	if err := r.persistLocked(message); err != nil {
		return err
	}
	r.appendLocked(message)
	return nil
}

func (r *Room) orderedTime(now time.Time) time.Time {
	if !now.After(r.memory.After) {
		now = r.memory.After.Add(time.Nanosecond)
	}
	if count := len(r.messages); count > 0 && !now.After(r.messages[count-1].Time) {
		return r.messages[count-1].Time.Add(time.Nanosecond)
	}
	return now
}

func (r *Room) persistLocked(message Message) error {
	if r.archive != nil {
		if err := r.archive.append(message); err != nil {
			return fmt.Errorf("saving roundtable message: %w", err)
		}
		r.queueConclusionDayLocked(message)
	}
	return nil
}

func messageSize(message Message) int {
	return max(len(message.Text), len(message.Original)) + len(message.ID) + len(message.AgentID) + len(message.Name) + len(message.Role) + taskSize(message.Task)
}

func (r *Room) appendLocked(message Message) {
	r.rememberLocked(message)
	r.messages = append(r.messages, message)
	bytes, start := 0, len(r.messages)
	for start > 0 && len(r.messages)-start < MaxHistoryMessages {
		size := messageSize(r.messages[start-1])
		if bytes+size > MaxHistoryBytes {
			break
		}
		bytes, start = bytes+size, start-1
	}
	if start > 0 {
		r.earlier = r.archive != nil
		r.messages = slices.Clone(r.messages[start:])
	}
}

func (r *Room) contextLocked() []Message {
	var messages []Message
	for index := len(r.messages) - 1; index >= 0 && len(messages) < r.options.ContextMessages; index-- {
		message := r.messages[index]
		if !message.Time.After(r.memory.After) {
			break
		}
		clean, ok := memoryMessage(message)
		if !ok {
			continue
		}
		message.Task, message.Original = nil, ""
		if message.Role == "assistant" && r.messages[index].Task == nil {
			message.Text = legacyPiAnswer(message.Text)
		}
		messages = append(messages, message)
		if r.memory.Paused && clean.Role == "user" {
			break
		}
	}
	slices.Reverse(messages)
	messages = LimitHistory(messages, r.memory.historyLimit())
	bytes := 0
	for i := len(messages) - 1; i >= 0; i-- {
		bytes += len(messages[i].Text)
		if bytes > MaxPromptBytes-MaxSystemPromptBytes-4096 {
			messages = messages[i+1:]
			break
		}
	}
	if r.system != "" {
		messages = append([]Message{{ID: "system", Role: "system", Text: r.system}}, messages...)
	}
	return messages
}

func (r *Room) run() {
	for {
		select {
		case <-r.done:
			return
		case result := <-r.results:
			r.accept(result)
		case <-r.wake:
			r.dispatch()
		case <-r.checkpoint:
			r.saveProgress()
		}
	}
}

func (r *Room) dispatch() {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.chain
	if r.closed() || c == nil || c.inflight {
		return
	}
	if work := c.discussion; work != nil && work.playbook != nil && work.playbook.Mode == PlaybookParallel {
		r.dispatchParallelLocked(c, work)
		return
	}
	if c.discussion != nil && c.discussion.playbook == nil && c.discussion.stage == Direct && c.roundLimit > 0 && c.rounds >= c.roundLimit {
		r.err = ErrRoundLimit.Error()
		r.stopLocked()
		r.notifyLocked()
		return
	}
	if c.discussion == nil && c.hop >= min(MaxHops, r.options.MaxHops) {
		r.stopLocked()
		r.notifyLocked()
		return
	}
	var member Member
	var ok bool
	var stage string
	seat := 1
	if c.discussion != nil {
		member, ok = exactMember(r.members, c.discussion.next)
		stage = c.discussion.dispatchStage(r.members)
		if c.discussion.playbook != nil {
			stage = Work
			step := c.discussion.playbook.Steps[c.discussion.step]
			seat = c.discussion.seatForStep(c.discussion.round, step.RoleID, step.PlanStep)
		}
	} else if c.target != "" {
		member, ok = directMember(r.members, c.target)
	} else {
		member, ok = routeAfter(r.members, c.text, &r.next, c.lastMember)
	}
	if !ok {
		if stage == Coordinate || stage == Conclusion {
			r.err = ErrModeratorUnavailable.Error()
		} else if c.target != "" || hasLeadingMention(c.text) || c.discussion != nil {
			r.err = unavailableStepError(c.discussion)
		} else if c.lastMember == "" {
			r.err = ErrNoMembers.Error()
		}
		r.stopLocked()
		r.notifyLocked()
		return
	}
	c.hop++
	c.inflight = true
	r.active = &member
	var messages []Message
	call := c.ctx
	if work := c.discussion; work != nil {
		var notes, priorTurns int
		task := &Task{TurnID: work.turnID, Assignment: work.assignment, Stage: stage, Status: Running}
		if work.playbook != nil {
			step := work.playbook.Steps[work.step]
			if !work.seatAllowed(step.RoleID, seat) {
				r.err = fmt.Sprintf("role %s cannot fill another seat", step.RoleID)
				r.stopLocked()
				r.notifyLocked()
				return
			}
			if work.playbook.Mode == PlaybookDebate {
				if work.turns == nil {
					work.turns = map[string]int{}
				}
				if work.turns[step.RoleID] >= MaxDebateRounds {
					r.err = fmt.Sprintf("debate viewpoint %s reached its round limit", step.RoleID)
					r.stopLocked()
					r.notifyLocked()
					return
				}
				work.turns[step.RoleID]++
			}
			work.board = boardExcerptForStep(r, work, step)
			brief, err := work.playbookBrief(step, previousFinding(work.notes))
			if err != nil {
				r.err = err.Error()
				r.stopLocked()
				r.notifyLocked()
				return
			}
			version := step.Version
			if version == 0 {
				if role, ok := resolvePlaybookRole(step); ok {
					version = role.Version
				}
			}
			task.Assignment = work.assignment
			task.Playbook, task.PlaybookPhase, task.RoleID, task.RoleVersion = work.playbook.Mode, work.stage, roleIDForMember(member), version
			task.BindingID = bindingIDForMember(member)
			task.StanceStrength = step.StanceStrength
			task.PlanStep = step.PlanStep
			task.Round, task.Seat = work.round, seat
			task.Instance = step.Instance
			task.Assignment = playbookAssignment(step)
			task.Input = brief
			task.Injection = &Injection{Goal: work.goal, Phase: step.Phase, Assignment: task.Assignment,
				Inputs: boundedText(brief, 12<<10), Blackboard: boundedText(work.board, 8<<10),
				OutputFormat: step.OutputFormat, OutputSchema: boundedText(step.OutputSchema, 8<<10),
				Announcement: boundedText(work.announcement, 4<<10)}
			messages = []Message{{Role: "user", Text: brief}}
			task.MemoryNotes, task.MemoryTurns = 0, 0
		} else {
			var memory []Message
			memory, notes, priorTurns = r.memoryContextLocked(work.turnID)
			messages = append(memory, Message{Role: "user", Text: work.goal})
			if stage == Coordinate {
				work.roster = r.members
			}
			task.MemoryNotes, task.MemoryTurns = notes, priorTurns
			task.Round = work.round
		}
		c.task = Message{ID: rand.Text(), Time: r.orderedTime(time.Now()), Role: "task", AgentID: member.ID, Name: member.Name, Hop: c.hop, Task: task}
		if r.archive != nil {
			if err := r.archive.append(c.task); err != nil {
				c.task = Message{}
				r.err = err.Error()
				r.stopLocked()
				r.notifyLocked()
				return
			}
		}
		call = context.WithValue(call, taskContextKey{}, taskReporter{r, c.task.ID})
		if work.playbook == nil {
			messages = append([]Message{{Role: "system", Text: work.brief(stage, r.members)}}, messages...)
		}
	} else {
		messages = r.contextLocked()
	}
	r.notifyLocked()
	result := reply{generation: c.generation, member: member, hop: c.hop}
	budget := r.memory.Budget
	go func() {
		result.message, result.err = callAdapter(call, member.Adapter, messages, budget)
		select {
		case r.results <- result:
		case <-c.ctx.Done():
		case <-r.done:
		}
	}()
}

// unavailableStepError names the role and its closed tags when a planned
// seat cannot run. It never substitutes another role: the meeting stops so
// the missing capability is visible.
func unavailableStepError(work *discussion) string {
	if work == nil || work.playbook == nil || work.step >= len(work.playbook.Steps) {
		return ErrUnknownAgent.Error()
	}
	return unavailableStepMessage(work.playbook.Steps[work.step])
}

func unavailableStepMessage(step PlaybookStep) string {
	tags := []string{"phase=" + step.Phase}
	if role, ok := resolvePlaybookRole(step); ok {
		for _, capability := range role.Capabilities {
			tags = append(tags, "cap="+capability)
		}
	}
	return fmt.Sprintf("%s: role %s (%s) is not available", ErrUnknownAgent, step.RoleID, strings.Join(tags, ", "))
}

// dispatchParallelLocked sends every step in the next read-only batch at once.
// The room still accepts each reply on its own goroutine, but the batch only
// advances after all replies arrive so plan results stay deterministic.
func (r *Room) dispatchParallelLocked(c *chain, work *discussion) {
	if work.step >= len(work.playbook.Steps) {
		work.stage = Conclusion
		r.stopLocked()
		r.notifyLocked()
		return
	}
	batch := work.playbook.Steps[work.step].Batch
	end := work.step
	for end < len(work.playbook.Steps) && work.playbook.Steps[end].Batch == batch {
		end++
	}
	if end-work.step > MaxParallelSteps {
		r.err = fmt.Sprintf("parallel batch has more than %d steps", MaxParallelSteps)
		r.stopLocked()
		r.notifyLocked()
		return
	}
	calls := make([]*parallelCall, 0, end-work.step)
	for index := work.step; index < end; index++ {
		step := work.playbook.Steps[index]
		seat := work.seatForStep(work.round, step.RoleID, step.PlanStep)
		if !work.seatAllowed(step.RoleID, seat) {
			r.err = fmt.Sprintf("role %s cannot fill another seat", step.RoleID)
			r.stopLocked()
			r.notifyLocked()
			return
		}
		if work.playbook.Mode == PlaybookDebate {
			if work.turns == nil {
				work.turns = map[string]int{}
			}
			if work.turns[step.RoleID] >= MaxDebateRounds {
				r.err = fmt.Sprintf("debate viewpoint %s reached its round limit", step.RoleID)
				r.stopLocked()
				r.notifyLocked()
				return
			}
			work.turns[step.RoleID]++
		}
		member, ok := exactMember(r.members, step.RoleID)
		if !ok {
			r.err = unavailableStepMessage(step)
			r.stopLocked()
			r.notifyLocked()
			return
		}
		c.hop++
		version := step.Version
		if version == 0 {
			if role, ok := resolvePlaybookRole(step); ok {
				version = role.Version
			}
		}
		work.board = boardExcerptForStep(r, work, step)
		prompt, err := playbookBriefFor(work, step, previousFinding(work.notes))
		if err != nil {
			r.err = err.Error()
			r.stopLocked()
			r.notifyLocked()
			return
		}
		task := &Task{
			TurnID: work.turnID, Assignment: playbookAssignment(step), Stage: Work,
			Playbook: work.playbook.Mode, PlaybookPhase: step.Phase, RoleID: roleIDForMember(member), RoleVersion: version,
			BindingID: bindingIDForMember(member),
			PlanStep:  step.PlanStep, Round: work.round, Seat: seat, Input: prompt, Status: Running,
			Instance: step.Instance,
			Injection: &Injection{Goal: work.goal, Phase: step.Phase, Assignment: playbookAssignment(step),
				Inputs: boundedText(prompt, 12<<10), Blackboard: boundedText(work.board, 8<<10),
				OutputFormat: step.OutputFormat, OutputSchema: boundedText(step.OutputSchema, 8<<10),
				Announcement: boundedText(work.announcement, 4<<10)},
		}
		message := Message{ID: rand.Text(), Time: r.orderedTime(time.Now()), Role: "task", AgentID: member.ID, Name: member.Name, Hop: c.hop, Task: task}
		if r.archive != nil {
			if err := r.archive.append(message); err != nil {
				r.err = err.Error()
				r.stopLocked()
				r.notifyLocked()
				return
			}
		}
		calls = append(calls, &parallelCall{step: index, member: member, hop: c.hop, task: message, pending: true})
		c.parallel = calls
		budget := r.memory.Budget
		go func(call *parallelCall) {
			ctx := context.WithValue(c.ctx, taskContextKey{}, taskReporter{r, call.task.ID})
			text, err := callAdapter(ctx, call.member.Adapter, []Message{{Role: "user", Text: prompt}}, budget)
			select {
			case r.results <- reply{generation: c.generation, member: call.member, hop: call.hop, message: text, err: err}:
			case <-c.ctx.Done():
			case <-r.done:
			}
		}(calls[len(calls)-1])
	}
	c.inflight = true
	r.active = &calls[0].member
	r.notifyLocked()
}

func playbookBriefFor(work *discussion, step PlaybookStep, previous string) (string, error) {
	copy := *work
	return copy.playbookBrief(step, previous)
}

// boardExcerptForStep adds the in-memory findings of the current turn to the
// persisted blackboard. A task message only receives its final text after the
// step completes, so rebuilding from messages alone would hide the upstream
// finding from the next step.
func boardExcerptForStep(room *Room, work *discussion, step PlaybookStep) string {
	board := BuildBlackboard(Snapshot{Messages: slices.Clone(room.messages)})
	for _, note := range work.notes {
		board.Rows = append(board.Rows, BlackboardRow{Phase: step.Phase, RoleID: step.RoleID, Text: note})
	}
	return BoardExcerptForInstance(board, step.Phase, step.RoleID, step.Instance, 3)
}

func (r *Room) acceptParallelLocked(c *chain, result reply) {
	work := c.discussion
	index := -1
	for i, call := range c.parallel {
		if call.pending && call.hop == result.hop && call.member.ID == result.member.ID {
			index = i
			break
		}
	}
	if index < 0 {
		return
	}
	call := c.parallel[index]
	call.pending = false
	call.reply = result
	call.finished = call.task
	finished := *call.task.Task
	finished.Finished, finished.Status = time.Now(), Completed
	call.finished.Task = &finished
	var failure string
	switch {
	case result.err != nil:
		failure = result.member.Name + ": " + boundedText(result.err.Error(), MaxStderrBytes)
	case len(result.message.Text) > MaxMessageBytes:
		failure = ErrTooLarge.Error()
	case strings.TrimSpace(result.message.Text) == "" && !result.message.ToolOnly:
		failure = ErrNoAnswer.Error()
	}
	if failure != "" {
		r.err, finished.Status, call.finished.Text = failure, Failed, failure
		r.stopLocked()
		r.notifyLocked()
		return
	}
	call.finished.Text, finished.NoAnswer = result.message.Text, result.message.ToolOnly
	for _, call := range c.parallel {
		if call.pending {
			r.notifyLocked()
			return
		}
	}
	r.finishParallelBatchLocked(c, work)
	r.notifyLocked()
}

func (r *Room) storeParallelTasksLocked(c *chain) {
	for _, call := range c.parallel {
		if call.pending {
			stopped := *call.task.Task
			stopped.Status, stopped.Finished = Stopped, time.Now()
			call.finished = call.task
			call.finished.Task = &stopped
		}
		if r.archive != nil {
			_ = r.archive.append(call.finished)
		}
		r.appendLocked(call.finished)
	}
	c.parallel = nil
}

func (r *Room) finishParallelBatchLocked(c *chain, work *discussion) {
	passed := true
	start := work.step
	retryTarget := ""
	calls := c.parallel
	r.storeParallelTasksLocked(c)
	for _, call := range calls {
		text := call.reply.message.Text
		step := work.playbook.Steps[call.step]
		if call.finished.Task != nil {
			r.storeBlackboardLocked(*call.finished.Task, call.finished, text)
		}
		work.notes = append(work.notes, fmt.Sprintf("%s (%s): %s", call.member.Name, step.Phase, boundedText(text, 3<<10)))
		if r.archive != nil && r.archive.group.Plan != nil && r.archive.group.Plan.Status == PlanRunning {
			plan := *r.archive.group.Plan
			if index := slices.IndexFunc(plan.Steps, func(saved PlanStep) bool { return saved.ID == step.PlanStep }); index >= 0 {
				noNewEvidence := false
				for _, saved := range plan.Results {
					if saved.StepID == step.PlanStep && repeatedEvidence(saved.Text, text) {
						noNewEvidence = true
					}
				}
				ok, evidence := PlanVerdict(text)
				if _, err := StructuredOutput(plan.Steps[index], text); err != nil {
					ok, evidence = false, err.Error()
				}
				checks := RunAcceptance(context.Background(), r.projectRootLocked(), plan.Steps[index].Acceptance, plan.Steps[index].Deliverables)
				for _, check := range checks {
					if !check.Passed {
						ok = false
						evidence = strings.TrimSpace(evidence + "\n" + check.Detail)
					}
				}
				status := StepPassed
				if !ok {
					status = StepFailed
					passed = false
				}
				result := PlanResult{StepID: step.PlanStep, Status: status, Text: boundedText(text, 3<<10), Checks: checks}
				var attempt PlanAttempt
				if call.finished.Task != nil {
					attempt = NewPlanAttempt(*call.finished.Task, call.finished, result, "")
				}
				result.NoNewEvidence = !ok && noNewEvidence
				if !ok {
					if target, found := RetryTarget(plan, step.PlanStep); found {
						result.RetryStep = target.ID
						retryTarget = target.ID
					}
				}
				attempt.NoNewEvidence = result.NoNewEvidence
				attempt.RetryStep = result.RetryStep
				results := slices.Clone(plan.Results)
				if existing := slices.IndexFunc(results, func(saved PlanResult) bool { return saved.StepID == step.PlanStep }); existing >= 0 {
					if attempt.StepID != "" {
						result = AddPlanAttempt(result, attempt)
						result.Attempts = append(slices.Clone(results[existing].Attempts), result.Attempts...)
					}
					results[existing] = result
				} else {
					if attempt.StepID != "" {
						result = AddPlanAttempt(result, attempt)
					}
					results = append(results, result)
				}
				plan.Results = results
				if !ok && noNewEvidence {
					plan.Status = PlanPaused
					plan.Reflection = "A step repeated the same evidence twice; the meeting stopped instead of rerunning it."
				} else if !ok && plan.Steps[index].Fixes >= plan.Steps[index].MaxFixRounds {
					plan.Status = PlanPaused
				}
				if !ok && !noNewEvidence && plan.Steps[index].Fixes < plan.Steps[index].MaxFixRounds {
					plan.Steps[index].Fixes++
					work.notes = append(work.notes, "Previous attempt failed acceptance: "+boundedText(evidence, 3<<10))
				}
				if plan.Status == PlanRunning && allStepsPassed(plan) {
					board := BuildBlackboard(Snapshot{Messages: slices.Clone(r.messages), Blackboard: slices.Clone(r.archive.board.Records), Goal: r.archive.board.Goal})
					plan.Board = &board
					gate := RunQualityGate(plan)
					plan.Quality = &gate
					if gate.Passed {
						plan.Status = PlanDone
					} else {
						plan.Status = PlanFailed
					}
				}
				if plan.Status == PlanDone || plan.Status == PlanFailed || plan.Status == PlanPaused {
					if plan.Reflection == "" {
						plan.Reflection = planReflection(plan)
					}
				}
				r.archive.group.Plan = &plan
				_ = writeRecord(filepath.Join(r.archive.dir, "group.json"), r.archive.group)
			}
		}
	}
	if r.archive != nil && r.archive.group.Plan != nil && (r.archive.group.Plan.Status == PlanFailed || r.archive.group.Plan.Status == PlanPaused) {
		r.finishTaskLocked(Failed, "")
		r.stopLocked()
		return
	}
	count := len(calls)
	c.inflight = false
	r.active = nil
	if passed {
		work.step = start + count
	} else if retryTarget != "" {
		if index := slices.IndexFunc(work.playbook.Steps, func(step PlaybookStep) bool { return step.PlanStep == retryTarget }); index >= 0 {
			work.step = index
		} else {
			work.step = start
		}
	} else {
		work.step = start
	}
	if work.step >= len(work.playbook.Steps) {
		work.stage = Conclusion
		r.finishTaskLocked(Completed, work.notes[len(work.notes)-1])
		r.stopLocked()
		return
	}
	work.next = work.playbook.Steps[work.step].RoleID
	r.scheduleLocked()
}

func callAdapter(ctx context.Context, adapter Adapter, messages []Message, budget InputBudget) (message Message, err error) {
	if budget.Total > 0 {
		size := 0
		for _, item := range messages {
			size += len(item.Text)
		}
		if size > budget.Total*4 {
			return Message{}, fmt.Errorf("group input exceeds budget (~%d / %d tokens), increase the budget or shorten the task", (size+3)/4, budget.Total)
		}
	}
	defer func() {
		if value := recover(); value != nil {
			err = fmt.Errorf("agent adapter panicked: %v", value)
		}
	}()
	return adapter.Call(ctx, messages)
}

func (r *Room) accept(result reply) {
	r.mu.Lock()
	defer r.unlockMemoryDayChanges()
	c := r.chain
	if r.closed() || c == nil || result.generation != c.generation || !c.inflight {
		return
	}
	if len(c.parallel) != 0 {
		r.acceptParallelLocked(c, result)
		return
	}
	if result.hop != c.hop {
		return
	}
	err := result.err
	if err == nil {
		switch {
		case len(result.message.Text) > MaxMessageBytes:
			err = ErrTooLarge
		case !utf8.ValidString(result.message.Text):
			err = errors.New("agent returned invalid UTF-8")
		case strings.TrimSpace(visibleAnswer(result.message.Text)) == "" && !(c.discussion != nil && result.message.ToolOnly):
			err = ErrNoAnswer
		}
	}
	if err != nil {
		r.err = result.member.Name + ": " + boundedText(err.Error(), MaxStderrBytes)
		r.finishTaskLocked(Failed, boundedText(err.Error(), MaxStderrBytes))
		r.stopLocked()
		r.notifyLocked()
		return
	}
	if c.discussion != nil {
		if result.message.ToolOnly || strings.TrimSpace(visibleAnswer(result.message.Text)) == "" {
			result.message.Text = ""
			task := *c.task.Task
			task.NoAnswer = true
			c.task.Task = &task
		}
		if c.discussion.playbook != nil {
			r.acceptPlaybookLocked(c, c.discussion, *c.task.Task, result.message.Text)
			r.notifyLocked()
			return
		}
		r.acceptTaskLocked(result.message.Text)
		r.notifyLocked()
		return
	}
	// Agent-supplied identity, timestamps and hop numbers are not authoritative.
	message := Message{ID: rand.Text(), Role: "assistant", AgentID: result.member.ID, Name: result.member.Name,
		Text: result.message.Text, Time: time.Now(), Hop: result.hop}
	if r.archive != nil && hasLeadingMention(message.Text) {
		c.target = ""
	}
	if err := r.recordLocked(message); err != nil {
		r.err = err.Error()
		r.stopLocked()
	} else if c.target != "" || c.hop >= min(MaxHops, r.options.MaxHops) {
		r.stopLocked()
	} else {
		c.text, c.inflight, c.lastMember, r.active = message.Text, false, result.member.ID, nil
		r.scheduleLocked()
	}
	r.notifyLocked()
}

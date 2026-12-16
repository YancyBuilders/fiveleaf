package roundtable

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const MaxTopicRunes = 120

const (
	MaxAnnouncementBytes  = 8000
	UnlimitedAutoRounds   = -1
	DefaultAutoRoundLimit = 4
	MaxAutoRoundLimit     = 10
)

var errMemberLimit = errors.New("meeting member limit reached")

type Participant struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Provider string `json:"provider"`
}

// BindingSnapshot records the role and Agent binding a meeting member used at
// creation. It lives beside Members so existing records and positional
// literals stay valid while history stops depending on the live settings.
type BindingSnapshot struct {
	Thinking  string `json:"thinking,omitempty"`
	ReadOnly  bool   `json:"readOnly,omitempty"`
	MemberID  string `json:"memberId"`
	RoleID    string `json:"roleId,omitempty"`
	RoleName  string `json:"roleName,omitempty"`
	BindingID string `json:"bindingId,omitempty"`
	AgentID   string `json:"agentId,omitempty"`
	Model     string `json:"model,omitempty"`
	Prompt    string `json:"prompt,omitempty"`
	Version   int    `json:"version,omitempty"`
}

type Group struct {
	ID             string            `json:"id"`
	Topic          string            `json:"topic"`
	Announcement   string            `json:"announcement,omitempty"`
	Welcome        string            `json:"welcome,omitempty"`
	AutoRoundLimit int               `json:"autoRoundLimit,omitempty"`
	Members        []Participant     `json:"members"`
	Bindings       []BindingSnapshot `json:"bindings,omitempty"`
	Created        time.Time         `json:"created"`
	Updated        time.Time         `json:"-"`
	Options        Options           `json:"options"`
	SystemPrompt   string            `json:"systemPrompt,omitempty"`
	Playbook       *Playbook         `json:"playbook,omitempty"`
	Plan           *Plan             `json:"plan,omitempty"`
}

type blackboardFile struct {
	Goal    string             `json:"goal,omitempty"`
	Records []BlackboardRecord `json:"records,omitempty"`
}

type Library struct {
	dir     string
	Project string
}

func (r *Room) projectRootLocked() string {
	if r.archive == nil {
		return ""
	}
	return r.archive.library.Project
}

func projectKey(root string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(filepath.Clean(root))))
}

func (lib Library) Key() string { return filepath.Base(lib.dir) }

func (lib Library) Path() string { return lib.dir }

func (lib Library) Owns(project string) bool {
	root, err := projectRoot(project)
	return err == nil && projectKey(root) == lib.Key()
}

func projectRoot(project string) (string, error) {
	if !filepath.IsAbs(project) {
		return "", errors.New("a local project folder is required")
	}
	root, err := filepath.EvalSymlinks(project)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("not a project folder: %s", root)
	}
	return root, nil
}

func ProjectLibrary(dataDir, project string) (Library, error) {
	if dataDir == "" {
		return Library{}, errors.New("an application data directory is required")
	}
	root, err := projectRoot(project)
	if err != nil {
		return Library{}, err
	}
	return Library{dir: filepath.Join(dataDir, "roundtables", projectKey(root)), Project: root}, nil
}

func Libraries(dataDir string, knownProjects []string) ([]Library, error) {
	if dataDir == "" {
		return nil, nil
	}
	dir := filepath.Join(dataDir, "roundtables")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || len(entries) == 0 {
		return nil, err
	}
	known := make(map[string]string)
	for _, project := range knownProjects {
		if lib, err := ProjectLibrary(dataDir, project); err == nil {
			known[lib.Key()] = lib.Project
		}
	}
	var libraries []Library
	var problems error
	for _, entry := range entries {
		key := entry.Name()
		if !entry.IsDir() || len(key) != sha256.Size*2 || strings.Trim(key, "0123456789abcdef") != "" {
			continue
		}
		lib := Library{dir: filepath.Join(dir, key), Project: known[key]}
		if lib.Project == "" {
			raw, err := os.ReadFile(filepath.Join(lib.dir, "project.json"))
			var project string
			switch {
			case err == nil:
				if json.Unmarshal(raw, &project) == nil && filepath.IsAbs(project) && projectKey(project) == key {
					lib.Project = project
				} else {
					problems = errors.Join(problems, fmt.Errorf("invalid roundtable project in %s", lib.dir))
				}
			case !errors.Is(err, os.ErrNotExist):
				problems = errors.Join(problems, err)
			}
		}
		libraries = append(libraries, lib)
	}
	return libraries, problems
}

func ValidTopic(text string) bool {
	text = strings.TrimSpace(text)
	return text != "" && utf8.ValidString(text) && utf8.RuneCountInString(text) <= MaxTopicRunes && strings.IndexFunc(text, unicode.IsControl) < 0
}

func validGroupID(id string) bool {
	return len(id) >= 26 && len(id) <= 64 && strings.Trim(id, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") == ""
}

func (group Group) HasModerator() bool {
	return slices.ContainsFunc(group.Members, func(member Participant) bool { return member.ID == ModeratorID })
}

func (group Group) validate() error {
	limit := MaxMembers
	if group.HasModerator() {
		limit++
	}
	if !validGroupID(group.ID) || !ValidTopic(group.Topic) || len(group.Members) == 0 && !group.Options.HumanChair || len(group.Members) > limit || len(group.SystemPrompt) > MaxSystemPromptBytes ||
		len(group.Announcement) > MaxAnnouncementBytes || len(group.Welcome) > MaxAnnouncementBytes || group.AutoRoundLimit < UnlimitedAutoRounds || group.AutoRoundLimit > MaxAutoRoundLimit {
		return errors.New("invalid roundtable topic or invitations")
	}
	seen := make(map[string]bool, len(group.Members))
	for _, member := range group.Members {
		id := strings.ToLower(member.ID)
		if seen[id] || strings.TrimSpace(id) == "" || strings.TrimSpace(member.Name) == "" || member.Provider == "" ||
			len(member.ID)+len(member.Name)+len(member.Provider) > 4096 {
			return errors.New("invalid or duplicate roundtable member")
		}
		seen[id] = true
	}
	bindings := make(map[string]bool, len(group.Bindings))
	for _, binding := range group.Bindings {
		id := strings.ToLower(binding.MemberID)
		if !seen[id] || bindings[id] || len(binding.MemberID)+len(binding.RoleID)+len(binding.RoleName)+len(binding.AgentID)+len(binding.Model)+len(binding.Prompt) > 8192 ||
			binding.Version < 0 {
			return errors.New("invalid or duplicate roundtable binding")
		}
		bindings[id] = true
	}
	if group.Playbook != nil {
		if err := group.Playbook.Validate(); err != nil {
			return err
		}
		for _, step := range group.Playbook.Steps {
			if !slices.ContainsFunc(group.Members, func(member Participant) bool {
				return member.ID == step.RoleID || member.ID == "roundtable:"+step.RoleID
			}) {
				return errors.New("a playbook role is not invited to the meeting")
			}
		}
	}
	if group.Plan != nil {
		if err := ValidatePlan(*group.Plan); err != nil {
			return err
		}
	}
	return nil
}

// BindingFor returns the creation-time snapshot for a meeting member. Older
// meetings have no snapshot and fall back to live settings.
func (group Group) BindingFor(memberID string) (BindingSnapshot, bool) {
	for _, binding := range group.Bindings {
		if binding.MemberID == memberID {
			return binding, true
		}
	}
	return BindingSnapshot{}, false
}

func writeRecord(path string, value any) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".pending-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = json.NewEncoder(file).Encode(value)
	if err == nil {
		err = file.Sync()
	}
	if err = errors.Join(err, file.Close()); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func (lib Library) Create(topic string, members []Participant) (Group, error) {
	return lib.CreateWithChair(topic, members, false)
}

func (lib Library) CreateWithChair(topic string, members []Participant, human bool) (Group, error) {
	return lib.CreateWithPlaybook(topic, members, human, nil)
}

// CreateWithPlaybook stores the role prompts with the meeting so reopening it
// later does not depend on a role still being installed on this machine.
func (lib Library) CreateWithPlaybook(topic string, members []Participant, human bool, playbook *Playbook) (Group, error) {
	return lib.CreateWithSettings(topic, "", DefaultAutoRoundLimit, members, human, playbook)
}

// CreateWithSettings also stores the meeting announcement and automatic round
// limit, so a new meeting starts with the group rules PiBot-style.
func (lib Library) CreateWithSettings(topic, announcement string, autoRoundLimit int, members []Participant, human bool, playbook *Playbook) (Group, error) {
	return lib.CreateWithWelcome(topic, announcement, "", autoRoundLimit, members, human, playbook)
}

// CreateWithWelcome also stores the first-visit brief shown before any message
// exists, so a group can explain how to start without spending a turn.
func (lib Library) CreateWithWelcome(topic, announcement, welcome string, autoRoundLimit int, members []Participant, human bool, playbook *Playbook) (Group, error) {
	return lib.CreateWithSnapshot(topic, announcement, welcome, autoRoundLimit, members, nil, human, playbook)
}

// CreateWithSnapshot writes the member bindings in the same atomic group
// record as the meeting. A second write would leave a window where a meeting
// is openable without the role/Agent snapshot it was created with.
func (lib Library) CreateWithSnapshot(topic, announcement, welcome string, autoRoundLimit int, members []Participant, bindings []BindingSnapshot, human bool, playbook *Playbook) (Group, error) {
	now := time.Now()
	options := Options{ContextMessages: DefaultMemoryWindow, HumanChair: human}
	if slices.ContainsFunc(members, func(member Participant) bool { return member.ID == ModeratorID }) {
		options.MaxHops = MaxTasksPerTurn
	}
	if playbook != nil {
		options.HumanChair = human
	}
	group := Group{ID: rand.Text(), Topic: strings.TrimSpace(topic), Announcement: announcement, Welcome: welcome, AutoRoundLimit: autoRoundLimit, Members: slices.Clone(members), Bindings: slices.Clone(bindings), Created: now, Updated: now, Options: normalizeOptions(options), Playbook: playbook}
	if err := group.validate(); err != nil {
		return Group{}, err
	}
	if err := os.MkdirAll(lib.dir, 0o700); err != nil {
		return Group{}, err
	}
	if err := writeRecord(filepath.Join(lib.dir, "project.json"), lib.Project); err != nil {
		return Group{}, err
	}
	dir := filepath.Join(lib.dir, group.ID)
	if err := os.Mkdir(dir, 0o700); err != nil {
		return Group{}, err
	}
	if err := writeRecord(filepath.Join(dir, "group.json"), group); err != nil {
		os.Remove(dir)
		return Group{}, err
	}
	return group, nil
}

func (lib Library) Group(id string) (Group, error) {
	var group Group
	if !validGroupID(id) {
		return group, errors.New("invalid roundtable ID")
	}
	dir := filepath.Join(lib.dir, id)
	raw, err := os.ReadFile(filepath.Join(dir, "group.json"))
	if err != nil {
		return group, err
	}
	if err := json.Unmarshal(raw, &group); err != nil {
		return Group{}, err
	}
	if group.ID != id {
		return Group{}, errors.New("roundtable ID does not match its directory")
	}
	group.Updated = group.Created
	if group.AutoRoundLimit == 0 {
		group.AutoRoundLimit = DefaultAutoRoundLimit
	}
	if info, err := os.Stat(filepath.Join(dir, "messages")); err == nil {
		group.Updated = info.ModTime()
	} else if !errors.Is(err, os.ErrNotExist) {
		return Group{}, err
	}
	return group, group.validate()
}

// UpdateGroup persists group-level metadata that does not change step
// progress. Callers use it for the creation-time binding snapshot.
func (lib Library) UpdateGroup(group Group) error {
	if err := group.validate(); err != nil {
		return err
	}
	return writeRecord(filepath.Join(lib.dir, group.ID, "group.json"), group)
}

func (lib Library) Delete(id string) error {
	if lib.dir == "" || !validGroupID(id) {
		return errors.New("invalid roundtable archive")
	}
	root, err := os.OpenRoot(lib.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()

	pending := ".deleted-" + id
	info, err := root.Lstat(id)
	if err == nil {
		if !info.IsDir() {
			return errors.New("roundtable archive is not a directory")
		}
		err = root.Rename(id, pending)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return root.RemoveAll(pending)
}

func (lib Library) EnsureModerator(id string, moderator Participant) (Group, error) {
	return lib.bindModerator(id, moderator, false)
}

func (lib Library) bindModerator(id string, moderator Participant, takeChair bool) (Group, error) {
	group, err := lib.Group(id)
	if err != nil {
		return Group{}, err
	}
	if moderator.ID != ModeratorID {
		return Group{}, errors.New("invalid moderator")
	}
	if group.Options.HumanChair && !takeChair {
		return group, nil
	}
	index := slices.IndexFunc(group.Members, func(member Participant) bool { return member.ID == ModeratorID })
	if index >= 0 {
		if !takeChair || !group.Options.HumanChair {
			return group, nil
		}
		if group.Members[index].Provider != moderator.Provider {
			return Group{}, ErrModeratorUnavailable
		}
	} else {
		group.Members = append(group.Members, moderator)
	}
	group.Options.HumanChair = false
	if err := group.validate(); err != nil {
		return Group{}, err
	}
	return group, writeRecord(filepath.Join(lib.dir, id, "group.json"), group)
}

func (room *Room) BindModerator(moderator Participant, takeChair bool, bind func(Group) []Member) error {
	room.mu.Lock()
	defer room.mu.Unlock()
	switch {
	case room.closed():
		return ErrClosed
	case takeChair && room.chain != nil:
		return ErrTurnActive
	case room.archive == nil:
		return ErrModeratorUnavailable
	}
	store := room.archive
	group, err := store.library.bindModerator(store.group.ID, moderator, takeChair)
	if err != nil {
		return err
	}
	store.group = group
	room.options = normalizeOptions(group.Options)
	room.setMembersLocked(cloneMembers(bind(group)))
	return nil
}

func (lib Library) List() ([]Group, error) {
	entries, err := os.ReadDir(lib.dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var groups []Group
	var problems error
	for _, entry := range entries {
		if !entry.IsDir() || !validGroupID(entry.Name()) {
			continue
		}
		group, err := lib.Group(entry.Name())
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				if _, err := os.Lstat(filepath.Join(lib.dir, entry.Name())); errors.Is(err, os.ErrNotExist) {
					continue
				}
			}
			problems = errors.Join(problems, fmt.Errorf("%s: %w", entry.Name(), err))
			continue
		}
		groups = append(groups, group)
	}
	slices.SortFunc(groups, func(left, right Group) int {
		return cmp.Or(right.Updated.Compare(left.Updated), cmp.Compare(left.ID, right.ID))
	})
	return groups, problems
}

type archive struct {
	dir     string
	group   Group
	library Library
	board   blackboardFile
	filesMu sync.Mutex
	files   []string
}

func messageFile(message Message) string {
	return message.Time.UTC().Format("20060102T150405.000000000") + "-" + message.ID + ".json"
}

func (store *archive) writeInput(message Message) (string, error) {
	if len(message.Task.Input) > MaxMessageBytes {
		return "", ErrTooLarge
	}
	dir := filepath.Join(store.dir, "inputs")
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	name := messageFile(message) + ".brief"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(message.Task.Input), 0o600); err != nil {
		return "", err
	}
	return name, nil
}

func (store *archive) readInput(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, "/\\") || strings.HasPrefix(name, ".") {
		return "", os.ErrNotExist
	}
	raw, err := os.ReadFile(filepath.Join(store.dir, "inputs", name))
	if err != nil {
		return "", err
	}
	if len(raw) > MaxMessageBytes {
		return "", ErrTooLarge
	}
	return string(raw), nil
}

func (store *archive) append(message Message) error {
	dir := filepath.Join(store.dir, "messages")
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	if message.Task != nil && message.Task.Input != "" {
		name, err := store.writeInput(message)
		if err != nil {
			return err
		}
		message.Task = cloneTask(*message.Task)
		message.Task.Input, message.Task.InputRef = "", name
	}
	return writeRecord(filepath.Join(dir, messageFile(message)), message)
}

// cloneTask keeps archive persistence from mutating the live in-memory task.
func cloneTask(task Task) *Task {
	task.Tools = slices.Clone(task.Tools)
	return &task
}

func (store *archive) appendBlackboard(record BlackboardRecord) error {
	store.board.Records = append(store.board.Records, record)
	if len(store.board.Records) > MaxPlaybookSteps*4 {
		store.board.Records = slices.Clone(store.board.Records[len(store.board.Records)-MaxPlaybookSteps*4:])
	}
	return writeRecord(filepath.Join(store.dir, "blackboard.json"), store.board)
}

func (store *archive) loadBlackboard() (blackboardFile, error) {
	raw, err := os.ReadFile(filepath.Join(store.dir, "blackboard.json"))
	if errors.Is(err, os.ErrNotExist) {
		return blackboardFile{}, nil
	}
	if err != nil {
		return blackboardFile{}, err
	}
	var board blackboardFile
	if err := json.Unmarshal(raw, &board); err != nil {
		return blackboardFile{}, fmt.Errorf("reading roundtable blackboard: %w", err)
	}
	if len(board.Records) > MaxPlaybookSteps*4 {
		board.Records = board.Records[len(board.Records)-MaxPlaybookSteps*4:]
	}
	return board, nil
}

func (store *archive) page(before string, limit int) ([]Message, bool, error) {
	return store.selectPage(before, limit, nil)
}

func (store *archive) filesBefore(before string) (older []string, found bool, err error) {
	store.filesMu.Lock()
	defer store.filesMu.Unlock()
	if before == "" || len(store.files) == 0 || before > store.files[len(store.files)-1] {
		entries, err := os.ReadDir(filepath.Join(store.dir, "messages"))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, false, err
		}
		files := make([]string, 0, len(entries))
		for _, entry := range entries {
			if entry.Type().IsRegular() && strings.HasSuffix(entry.Name(), ".json") {
				files = append(files, entry.Name())
			}
		}
		store.files = files
	}
	if before == "" {
		return store.files, false, nil
	}
	end, found := slices.BinarySearch(store.files, before)
	return store.files[:end], found, nil
}

func (store *archive) selectPage(before string, limit int, include func(Message) bool) ([]Message, bool, error) {
	files, _, err := store.filesBefore(before)
	if err != nil {
		return nil, false, err
	}
	return store.readPage(files, limit, include)
}

func (store *archive) readPage(files []string, limit int, include func(Message) bool) ([]Message, bool, error) {
	var page []Message
	var size int
	index := len(files) - 1
	for ; index >= 0 && len(page) < limit; index-- {
		message, err := store.readArchivedMessage(files[index])
		if err != nil {
			return nil, false, err
		}
		if include != nil && !include(message) {
			continue
		}
		size += messageSize(message)
		if size > MaxHistoryBytes && len(page) > 0 {
			break
		}
		page = append(page, message)
	}
	slices.Reverse(page)
	return page, index >= 0, nil
}

func readArchivedMessage(dir, name string) (Message, error) {
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return Message{}, err
	}
	var message Message
	if err := json.Unmarshal(raw, &message); err != nil {
		return Message{}, fmt.Errorf("%s: %w", name, err)
	}
	if messageFile(message) != name || len(message.Text) > MaxMessageBytes {
		return Message{}, errors.New("invalid roundtable message: " + name)
	}
	if message.Role == "assistant" && message.Task == nil {
		if clean := legacyPiAnswer(message.Text); clean != message.Text {
			message.Original, message.Text = message.Text, clean
		}
	}
	if message.Task != nil && message.Task.Status == Running {
		message.Task.Status = Stopped
	}
	return message, nil
}

func (store *archive) readArchivedMessage(name string) (Message, error) {
	message, err := readArchivedMessage(filepath.Join(store.dir, "messages"), name)
	if err != nil || message.Task == nil || message.Task.InputRef == "" {
		return message, err
	}
	if text, err := store.readInput(message.Task.InputRef); err == nil {
		message.Task.Input = text
	}
	return message, nil
}

func (store *archive) configure(options Options, system string) error {
	group := store.group
	group.Options, group.SystemPrompt = options, system
	if err := writeRecord(filepath.Join(store.dir, "group.json"), group); err != nil {
		return err
	}
	store.group = group
	return nil
}

// SetRoomSettings saves the meeting-level announcement and automatic round
// limit. It refuses to change them while a turn is running so the coordinator
// never works from settings that changed mid-turn.
func (room *Room) SetRoomSettings(announcement string, autoRoundLimit int) (Group, error) {
	if len(announcement) > MaxAnnouncementBytes {
		return Group{}, errors.New("roundtable announcement is too long")
	}
	if autoRoundLimit != UnlimitedAutoRounds && (autoRoundLimit < 1 || autoRoundLimit > MaxAutoRoundLimit) {
		return Group{}, errors.New("roundtable round limit must be between 1 and 10")
	}
	room.mu.Lock()
	defer room.mu.Unlock()
	if room.closed() {
		return Group{}, ErrClosed
	}
	if room.chain != nil {
		return Group{}, ErrTurnActive
	}
	if room.archive == nil {
		return Group{}, errors.New("meeting has no saved settings")
	}
	group := room.archive.group
	group.Announcement, group.AutoRoundLimit = announcement, autoRoundLimit
	if err := group.validate(); err != nil {
		return Group{}, err
	}
	if err := writeRecord(filepath.Join(room.archive.dir, "group.json"), group); err != nil {
		return Group{}, err
	}
	room.archive.group = group
	return group, nil
}

// SetPlan stores a draft plan for confirmation. A new plan cannot replace one
// that is already running.
func (room *Room) SetPlan(plan Plan) (Group, error) {
	if err := ValidatePlan(plan); err != nil {
		return Group{}, err
	}
	if plan.Status == PlanDraft {
		if err := validatePlanInputs(plan); err != nil {
			return Group{}, err
		}
	}
	room.mu.Lock()
	defer room.mu.Unlock()
	if room.closed() {
		return Group{}, ErrClosed
	}
	if room.archive == nil {
		return Group{}, errors.New("meeting has no saved settings")
	}
	if room.archive.group.Plan != nil && (room.archive.group.Plan.Status == PlanRunning || room.archive.group.Plan.Status == PlanDone) {
		return Group{}, ErrPlanRunning
	}
	group := room.archive.group
	group.Plan = &plan
	if err := writeRecord(filepath.Join(room.archive.dir, "group.json"), group); err != nil {
		return Group{}, err
	}
	room.archive.group, room.playbook = group, nil
	room.notifyLocked()
	return group, nil
}

// ConfirmPlan marks a draft plan ready. Execution still runs through the
// existing discussion loop; the plan supplies step order and acceptance.
func (room *Room) ConfirmPlan() (Group, error) {
	room.mu.Lock()
	defer room.mu.Unlock()
	if room.closed() {
		return Group{}, ErrClosed
	}
	if room.archive == nil || room.archive.group.Plan == nil {
		return Group{}, ErrPlan
	}
	group := room.archive.group
	plan := *group.Plan
	if plan.Status != PlanDraft {
		return Group{}, ErrPlan
	}
	plan.Status = PlanConfirmed
	group.Plan = &plan
	if err := writeRecord(filepath.Join(room.archive.dir, "group.json"), group); err != nil {
		return Group{}, err
	}
	room.archive.group = group
	room.notifyLocked()
	return group, nil
}

// ReopenFailedPlan returns a stopped plan to draft so the user can adjust the
// failed step. Passed results are kept; the next confirmed run skips them.
func (room *Room) ReopenFailedPlan() (Group, error) {
	room.mu.Lock()
	defer room.mu.Unlock()
	if room.closed() {
		return Group{}, ErrClosed
	}
	if room.archive == nil || room.archive.group.Plan == nil {
		return Group{}, ErrPlan
	}
	group := room.archive.group
	plan := *group.Plan
	if plan.Status != PlanFailed && plan.Status != PlanPaused {
		return Group{}, fmt.Errorf("%w: only a failed plan can be reopened", ErrPlan)
	}
	plan = RetryPlanFailures(plan)
	group.Plan = &plan
	if err := writeRecord(filepath.Join(room.archive.dir, "group.json"), group); err != nil {
		return Group{}, err
	}
	room.archive.group, room.playbook = group, nil
	room.notifyLocked()
	return group, nil
}

// StartConfirmedPlan switches a confirmed plan to running and exposes the
// derived playbook to the room. Persisting the status keeps a reopened meeting
// on the same plan instead of silently starting a fresh one.
func (room *Room) StartConfirmedPlan() (Group, error) {
	room.mu.Lock()
	defer room.mu.Unlock()
	if room.closed() {
		return Group{}, ErrClosed
	}
	if room.archive == nil || room.archive.group.Plan == nil {
		return Group{}, ErrPlan
	}
	group := room.archive.group
	plan := *group.Plan
	if plan.Status != PlanConfirmed {
		return Group{}, ErrPlan
	}
	playbook, err := PlanPlaybook(plan)
	if err != nil {
		return Group{}, err
	}
	plan.Status = PlanRunning
	group.Plan = &plan
	if err := writeRecord(filepath.Join(room.archive.dir, "group.json"), group); err != nil {
		return Group{}, err
	}
	room.archive.group, room.playbook = group, playbook
	room.notifyLocked()
	return group, nil
}

// RecordPlanResult stores the outcome of one plan step. It is called after an
// adapter reply so the plan view can show passed or failed steps.
func (room *Room) RecordPlanResult(result PlanResult) (Group, error) {
	room.mu.Lock()
	defer room.mu.Unlock()
	if room.closed() {
		return Group{}, ErrClosed
	}
	if room.archive == nil || room.archive.group.Plan == nil {
		return Group{}, ErrPlan
	}
	group := room.archive.group
	plan := *group.Plan
	if plan.Status != PlanRunning && plan.Status != PlanConfirmed {
		return Group{}, ErrPlan
	}
	results := slices.Clone(plan.Results)
	if index := slices.IndexFunc(results, func(existing PlanResult) bool { return existing.StepID == result.StepID }); index >= 0 {
		results[index] = result
	} else {
		results = append(results, result)
	}
	plan.Results = results
	if result.Status == StepPassed {
		if step, ok := planStep(plan, result.StepID); ok {
			if role, ok := planStepRole(plan, step); ok && role.Phase == PhaseClose {
				version := step.OwnerVersion
				if version == 0 {
					version = role.Version
				}
				plan.RecordDecision(step, role, version, result.Text)
			}
		}
	}
	allPassed := true
	for _, step := range plan.Steps {
		if !slices.ContainsFunc(results, func(saved PlanResult) bool {
			return saved.StepID == step.ID && saved.Status == StepPassed
		}) {
			allPassed = false
			break
		}
	}
	if allPassed {
		board := BuildBlackboard(Snapshot{Messages: slices.Clone(room.messages), Blackboard: slices.Clone(room.archive.board.Records), Goal: room.archive.board.Goal})
		plan.Board = &board
		gate := RunQualityGate(plan)
		plan.Quality = &gate
		if gate.Passed {
			plan.Status = PlanDone
		} else {
			plan.Status = PlanFailed
		}
	} else if result.Status == StepFailed {
		plan.Status = PlanPaused
	}
	if plan.Status == PlanDone || plan.Status == PlanFailed || plan.Status == PlanPaused {
		plan.Reflection = planReflection(plan)
	}
	group.Plan = &plan
	if err := writeRecord(filepath.Join(room.archive.dir, "group.json"), group); err != nil {
		return Group{}, err
	}
	room.archive.group = group
	room.notifyLocked()
	return group, nil
}

// PlanPlaybook turns a confirmed plan into a playbook. Serial plans keep the
// dependency order; parallel plans group ready steps into read-only batches.
// A missing owner or a cycle is rejected before any adapter runs.
func PlanPlaybook(plan Plan) (*Playbook, error) {
	if plan.Status != PlanConfirmed {
		return nil, fmt.Errorf("%w: plan is not confirmed", ErrPlan)
	}
	return PlanPlaybookConfirmed(plan)
}

// PlanPlaybookConfirmed builds the playbook for a confirmed or running plan.
// A reopened meeting keeps its plan status and needs the same steps to resume.
func PlanPlaybookConfirmed(plan Plan) (*Playbook, error) {
	if err := ValidatePlan(plan); err != nil {
		return nil, err
	}
	remaining := slices.Clone(plan.Steps)
	remaining = slices.DeleteFunc(remaining, func(step PlanStep) bool {
		result := planResult(plan, step.ID)
		return result != nil && result.Status == StepPassed
	})
	reviewDue := plan.Reviewer != "" && (plan.Review.Reviewer != plan.Reviewer || !plan.Review.Passed || strings.TrimSpace(plan.Review.Text) == "")
	if len(remaining) == 0 && !reviewDue {
		return nil, fmt.Errorf("%w: every step already passed", ErrPlan)
	}
	type orderedStep struct {
		step   PlanStep
		batch  int
		review bool
	}
	var ordered []orderedStep
	passed := map[string]bool{}
	for _, step := range plan.Steps {
		if result := planResult(plan, step.ID); result != nil && result.Status == StepPassed {
			passed[step.ID] = true
		}
	}
	done := maps.Clone(passed)
	for len(remaining) != 0 {
		var ready []PlanStep
		for _, step := range remaining {
			ok := true
			for _, dependency := range step.DependsOn {
				if !done[dependency] {
					ok = false
					break
				}
			}
			if ok {
				ready = append(ready, step)
			}
		}
		if len(ready) == 0 {
			return nil, fmt.Errorf("%w: dependency cycle", ErrPlan)
		}
		if plan.Parallel {
			batch := len(ordered)
			for _, step := range OrderParallelBatch(ready) {
				ordered = append(ordered, orderedStep{step: step, batch: batch})
				done[step.ID] = true
			}
			remaining = slices.DeleteFunc(remaining, func(step PlanStep) bool { return done[step.ID] })
			continue
		}
		ordered = append(ordered, orderedStep{step: ready[0]})
		done[ready[0].ID] = true
		remaining = slices.DeleteFunc(remaining, func(step PlanStep) bool { return step.ID == ready[0].ID })
	}
	if reviewDue {
		reviewer, ok := resolvePlanRole(plan, plan.Reviewer)
		dynamic, dynamicOK := plan.DynamicReviewer()
		if !ok && dynamicOK {
			reviewer = Role{
				ID: dynamic.ID, Name: dynamic.Name, Version: 1, Phase: dynamic.Phase,
				Capabilities: slices.Clone(dynamic.Caps), Modes: slices.Clone(dynamic.Modes), Norms: dynamic.Norms,
				Identity: dynamic.Identity, Limits: slices.Clone(dynamic.Limits),
				Expects: slices.Clone(dynamic.Expects), Requires: slices.Clone(dynamic.Requires),
				Forbidden: slices.Clone(dynamic.Forbidden), Output: slices.Clone(dynamic.Output),
				OutputFormat: dynamic.OutputFormat, OutputSchema: dynamic.OutputSchema,
				Examples: slices.Clone(dynamic.Examples),
			}
		}
		if strings.TrimSpace(reviewer.ID) == "" {
			return nil, fmt.Errorf("%w: unknown reviewer %q", ErrPlan, plan.Reviewer)
		}
		insert := len(ordered)
		closeAt := -1
		for index := range ordered {
			role, _ := planStepRole(plan, ordered[index].step)
			if role.Phase == PhaseClose {
				closeAt = index
			}
		}
		if closeAt >= 0 {
			insert = closeAt
		}
		batch := 0
		if plan.Parallel {
			for index := range ordered {
				batch = max(batch, ordered[index].batch+1)
			}
			for index := insert; index < len(ordered); index++ {
				ordered[index].batch = batch + 1
			}
			if insert > 0 && ordered[insert-1].batch != batch {
				batch = ordered[insert-1].batch + 1
				for index := insert; index < len(ordered); index++ {
					ordered[index].batch = batch
				}
			}
		}
		review := PlanStep{
			Title: "Independent review", Owner: plan.Reviewer, OwnerVersion: reviewer.Version,
			Task: reviewAssignment, Prompt: reviewer.Norms, Kind: StepVerify,
		}
		if dynamicOK {
			value := dynamic
			review.Dynamic = &value
		}
		ordered = slices.Insert(ordered, insert, orderedStep{step: review, batch: batch, review: true})
	}
	steps := make([]PlaybookStep, 0, len(ordered))
	batches := map[int]int{}
	if plan.Parallel {
		for _, item := range ordered {
			batches[item.batch]++
		}
	}
	for _, item := range ordered {
		step := item.step
		role, ok := planStepRole(plan, step)
		if !ok {
			return nil, fmt.Errorf("%w: unknown owner %q", ErrPlan, step.Owner)
		}
		version := StepVersionForGroup(step, plan.ID, plan.CanaryGroup)
		if version == 0 {
			version = role.Version
		}
		prompt := step.Prompt
		if strings.TrimSpace(prompt) == "" {
			prompt = role.Norms
		}
		canaryPrompt := ""
		if step.CanaryPrompt != "" && version == step.Canary {
			prompt, canaryPrompt = step.CanaryPrompt, step.CanaryPrompt
		}
		assignment := step.Task
		inputShare := StepWeight(step)
		evidence := ""
		if item.review {
			evidence = PlanEvidenceBrief(plan)
		}
		instance := step.Instance
		if instance == "" {
			instance = planStepInstance(plan, step)
		}
		steps = append(steps, PlaybookStep{RoleID: step.Owner, Phase: role.Phase, Version: version, PlanStep: step.ID,
			Instance: instance, Review: item.review, Evidence: evidence, Batch: item.batch, BatchSize: batches[item.batch], Dynamic: step.Dynamic,
			Prompt: prompt, Assignment: assignment, Expects: slices.Clone(role.Expects), Forbidden: slices.Clone(role.Forbidden),
			Requires: slices.Clone(role.Requires), Identity: role.Identity, Limits: slices.Clone(role.Limits),
			MaxInput: role.MaxInput, Output: slices.Clone(role.Output), OutputFormat: role.OutputFormat,
			OutputSchema: role.OutputSchema, Examples: slices.Clone(role.Examples),
			Canary: step.Canary, CanaryPrompt: canaryPrompt,
			CanaryPercent: step.CanaryPercent,
			NeedsUpstream: len(step.DependsOn) != 0, StanceStrength: step.StanceStrength, InputShare: inputShare})
	}
	mode := PlaybookSerial
	if plan.Parallel {
		mode = PlaybookParallel
	} else if plan.Debate {
		mode = PlaybookDebate
	}
	playbook := &Playbook{Mode: mode, Steps: steps}
	if err := playbook.Validate(); err != nil {
		return nil, err
	}
	return playbook, nil
}

// planStepInstance names one plan seat. An owner used once keeps #s1; a
// repeated owner gets a distinct seat for each later step, so the close role
// is never mistaken for a second seat.
func planStepInstance(plan Plan, step PlanStep) string {
	seat := 0
	for _, candidate := range plan.Steps {
		if candidate.Owner == step.Owner {
			seat++
		}
		if candidate.ID == step.ID {
			break
		}
	}
	return InstanceName(step.Owner, 1, max(1, seat))
}

func (room *Room) Invite(member Participant) (Group, error) {
	return room.InviteWithBinding(member, BindingSnapshot{})
}

// InviteWithBinding adds a member and its creation-time snapshot in one
// write. An empty snapshot keeps the old Invite behavior for callers that
// only know the member.
func (room *Room) InviteWithBinding(member Participant, binding BindingSnapshot) (Group, error) {
	room.mu.Lock()
	defer room.mu.Unlock()
	if room.closed() {
		return Group{}, ErrClosed
	}
	if room.archive == nil {
		return Group{}, errors.New("meeting has no saved member list")
	}
	group := room.archive.group
	if len(group.Members) >= MaxMembers {
		return Group{}, errMemberLimit
	}
	group.Members = append(slices.Clone(group.Members), member)
	if binding.MemberID != "" {
		group.Bindings = append(slices.Clone(group.Bindings), binding)
	}
	if err := group.validate(); err != nil {
		return Group{}, err
	}
	if err := writeRecord(filepath.Join(room.archive.dir, "group.json"), group); err != nil {
		return Group{}, err
	}
	room.archive.group = group
	return group, nil
}

func (store *archive) clear(memory memoryRecord) error {
	dir := filepath.Join(store.dir, "messages")
	old := filepath.Join(store.dir, ".cleared-"+rand.Text())
	renamed := os.Rename(dir, old)
	if renamed != nil && !errors.Is(renamed, os.ErrNotExist) {
		return renamed
	}
	if err := writeRecord(filepath.Join(store.dir, "memory.json"), memory); err != nil {
		if renamed == nil {
			return errors.Join(err, os.Rename(old, dir))
		}
		return err
	}
	store.board = blackboardFile{}
	if err := writeRecord(filepath.Join(store.dir, "blackboard.json"), store.board); err != nil {
		return err
	}
	if renamed == nil {
		os.RemoveAll(old)
	}
	store.filesMu.Lock()
	store.files = nil
	store.filesMu.Unlock()
	return nil
}

func (lib Library) OpenRoom(group Group, members []Member) (*Room, error) {
	if err := group.validate(); err != nil {
		return nil, err
	}
	store := &archive{dir: filepath.Join(lib.dir, group.ID), group: group, library: lib}
	if _, err := os.Stat(filepath.Join(store.dir, "group.json")); err != nil {
		return nil, err
	}
	board, err := store.loadBlackboard()
	if err != nil {
		return nil, err
	}
	store.board = board
	messages, earlier, err := store.page("", MaxHistoryMessages)
	if err != nil {
		return nil, err
	}
	room := newRoom(members, group.Options)
	if group.Playbook != nil {
		room.playbook = group.Playbook.Clone()
	}
	if group.Plan != nil && (group.Plan.Status == PlanConfirmed || group.Plan.Status == PlanRunning) {
		plan := *group.Plan
		plan.Status = PlanConfirmed
		if playbook, err := PlanPlaybookConfirmed(plan); err == nil {
			room.playbook = playbook
		}
	}
	room.archive, room.messages, room.earlier, room.system = store, messages, earlier, group.SystemPrompt
	if err := room.loadMemory(); err != nil {
		return nil, err
	}
	for index := len(messages) - 1; index >= 0; index-- {
		if messages[index].Role == "assistant" {
			if last := slices.IndexFunc(room.members, func(member Member) bool { return member.ID == messages[index].AgentID }); last >= 0 {
				room.next = (last + 1) % len(room.members)
			}
			break
		}
	}
	go room.run()
	return room, nil
}

func (room *Room) Earlier(before Message, limit int) ([]Message, bool, error) {
	if room.archive == nil {
		return nil, false, nil
	}
	return room.archive.page(messageFile(before), min(max(1, limit), MaxHistoryMessages))
}

func (room *Room) EarlierOverview(before Message, limit int) ([]Message, bool, error) {
	if room.archive == nil {
		return nil, false, nil
	}
	return room.archive.selectPage(messageFile(before), min(max(1, limit), MaxHistoryMessages), Message.InOverview)
}

type OverviewPage struct {
	Messages, TaskContext []Message
	HasEarlier            bool
}

func (room *Room) EarlierOverviewPage(before Message, limit int) (OverviewPage, error) {
	store := room.archive
	if store == nil {
		return OverviewPage{}, nil
	}
	cursor := messageFile(before)
	files, found, err := store.filesBefore(cursor)
	if err != nil {
		return OverviewPage{}, err
	}
	messages, more, err := store.readPage(files, min(max(1, limit), MaxHistoryMessages), Message.InOverview)
	if err != nil || len(messages) == 0 {
		return OverviewPage{}, err
	}
	prefix, err := room.EarlierTurnPrefix(messages[0])
	if err != nil {
		return OverviewPage{}, err
	}
	details := slices.Clip(messages)
	if len(prefix) > 0 {
		details = append(prefix, messages...)
	}
	last := messages[len(messages)-1]
	adjacent := found && files[len(files)-1] == messageFile(last)
	if task := last.Task; adjacent && last.Role == "assistant" && task != nil && task.Stage == Coordinate && task.Status == Completed && !task.NoAnswer {
		next, err := readArchivedMessage(filepath.Join(store.dir, "messages"), cursor)
		if err != nil {
			return OverviewPage{}, err
		}
		if next.Task != nil && next.Task.Stage == Work && next.Task.TurnID == task.TurnID && next.Hop == last.Hop+1 && next.AgentID != "" {
			details = append(details, next)
		}
	}
	return OverviewPage{Messages: messages, TaskContext: details, HasEarlier: more}, nil
}

// FullInputs reads the complete injected brief for the visible task records.
// The snapshot itself keeps only a bounded copy, so replaying one node does
// not require loading the whole archive into every meeting.
func (r *Room) FullInputs(messages []Message) map[string]string {
	inputs := map[string]string{}
	if r.archive == nil {
		return inputs
	}
	for _, message := range messages {
		if message.Task == nil || message.Role != "task" || message.ID == "" {
			continue
		}
		full, err := r.archive.readArchivedMessage(messageFile(message))
		if err != nil || full.Task == nil || full.Task.InputRef == "" {
			continue
		}
		text, err := r.archive.readInput(full.Task.InputRef)
		if err != nil || text == "" {
			continue
		}
		inputs[message.ID] = text
	}
	return inputs
}

func (room *Room) EarlierTurnPrefix(first Message) ([]Message, error) {
	if room.archive == nil || first.Task == nil || first.Hop == 1 {
		return nil, nil
	}
	legacy := first.Task.TurnID == ""
	if legacy && (first.Hop < 2 || first.AgentID == "") {
		return nil, nil
	}
	files, found, err := room.archive.filesBefore(messageFile(first))
	if err != nil || !found {
		return nil, err
	}
	dir := filepath.Join(room.archive.dir, "messages")
	var prefix []Message
	for index := len(files) - 1; index >= 0 && len(prefix) < 2*MaxTasksPerTurn; index-- {
		message, err := readArchivedMessage(dir, files[index])
		if err != nil {
			return nil, err
		}
		if message.Role != "assistant" && message.Role != "task" {
			break
		}
		if message.Task == nil || message.Task.TurnID != first.Task.TurnID || message.Task.Stage == Conclusion {
			break
		}
		if legacy && (message.Hop != first.Hop-len(prefix)-1 || message.AgentID == "") {
			break
		}
		message.Original = ""
		prefix = append(prefix, message)
		if message.Hop == 1 {
			break
		}
	}
	slices.Reverse(prefix)
	return prefix, nil
}

package roundtable

import (
	"cmp"
	"context"
	"crypto/rand"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	ModeratorID = "preset:moderate"
	Coordinate  = "coordinate"
	Work        = "work"
	Conclusion  = "conclusion"
	Direct      = "direct"
	Running     = "running"
	Completed   = "completed"
	Failed      = "failed"
	Stopped     = "stopped"
)

type Task struct {
	TurnID        string
	Assignment    string
	Stage         string
	Playbook      string `json:",omitempty"`
	PlaybookPhase string `json:",omitempty"`
	// Injection is the bounded, inspectable input package used for this
	// instantiation. Input keeps the rendered prompt for old records.
	Injection   *Injection `json:",omitempty"`
	RoleID      string     `json:",omitempty"`
	RoleVersion int        `json:",omitempty"`
	BindingID   string     `json:",omitempty"`
	// StanceStrength is the instance-level argument intensity captured when
	// the task starts, so replay does not infer it from the current template.
	StanceStrength string `json:",omitempty"`
	PlanStep       string `json:",omitempty"`
	Round          int    `json:",omitempty"`
	Seat           int    `json:",omitempty"`
	// Instance is the captured plan seat name, so a retry or reopen keeps the
	// exact #sN identity instead of deriving it again from message counts.
	Instance string `json:",omitempty"`
	Input    string `json:",omitempty"`
	// InputRef names the sidecar file that holds the full injected brief.
	// Older records without a ref keep using the bounded Input field.
	InputRef    string `json:",omitempty"`
	Status      string
	Finished    time.Time
	Tools       []ToolRecord `json:",omitempty"`
	NoAnswer    bool         `json:",omitempty"`
	MemoryNotes int          `json:",omitempty"`
	MemoryTurns int          `json:",omitempty"`
}

// Injection is the input package one role instance received. It is stored
// separately from the rendered prompt so the graph can show what was actually
// selected: goal, phase, assignment, upstream input and board excerpt.
type Injection struct {
	Goal         string `json:",omitempty"`
	Phase        string `json:",omitempty"`
	Assignment   string `json:",omitempty"`
	Inputs       string `json:",omitempty"`
	Blackboard   string `json:",omitempty"`
	OutputFormat string `json:",omitempty"`
	OutputSchema string `json:",omitempty"`
	Announcement string `json:",omitempty"`
}

type ToolRecord struct {
	ID, Kind, Title, Status, Detail string
	Note                            string `json:",omitempty"`
	InputOnly                       bool   `json:",omitempty"`
}

type discussion struct {
	turnID, topic, goal, assignment, next, stage string
	announcement                                 string
	remaining                                    int
	humanChair                                   bool
	notes                                        []string
	board                                        string
	roster                                       []Member
	playbook                                     *Playbook
	step                                         int
	turns                                        map[string]int
	seats                                        map[string]int
	round                                        int
	delegated                                    bool
	evidenceGoal                                 bool
}

// nextSeat gives a task a stable meeting round and seat. The round is the
// user turn that launched it; the seat distinguishes repeated instances of
// the same role in that turn.
func (d *discussion) nextSeat(round int, roleID string) int {
	if d.seats == nil {
		d.seats = map[string]int{}
	}
	key := fmt.Sprintf("%d\x00%s", round, roleID)
	d.seats[key]++
	return d.seats[key]
}

// seatForStep keeps a retry on the seat that already owns this plan step.
// Only a first attempt consumes a new seat; repeated close/retry steps reuse it.
// A plan step that names its instance keeps that seat even across turns.
func (d *discussion) seatForStep(round int, roleID, planStep string) int {
	step := d.planStep(planStep)
	if step != nil && step.Instance != "" {
		if seat := instanceSeat(step.Instance); seat > 0 {
			return seat
		}
	}
	if d.seats == nil {
		d.seats = map[string]int{}
	}
	key := fmt.Sprintf("%d\x00%s\x00%s", round, roleID, planStep)
	if d.seats[key] > 0 {
		return d.seats[key]
	}
	seat := d.nextSeat(round, roleID)
	d.seats[key] = seat
	return seat
}

func (d *discussion) planStep(planStep string) *PlaybookStep {
	if d.playbook == nil || planStep == "" {
		return nil
	}
	for index := range d.playbook.Steps {
		if d.playbook.Steps[index].PlanStep == planStep {
			return &d.playbook.Steps[index]
		}
	}
	return nil
}

func instanceSeat(instance string) int {
	_, suffix, ok := strings.Cut(instance, "#s")
	if !ok {
		return 0
	}
	seat, err := strconv.Atoi(suffix)
	if err != nil || seat <= 0 {
		return 0
	}
	return seat
}

// seatAllowed checks the role's multi-seat policy before a plan starts a
// second instance of the same role. A close role stays a single final seat.
func (d *discussion) seatAllowed(roleID string, seat int) bool {
	if seat <= 1 || d.playbook == nil {
		return true
	}
	step := slices.IndexFunc(d.playbook.Steps, func(item PlaybookStep) bool { return item.RoleID == roleID })
	if step < 0 {
		return false
	}
	role, ok := resolvePlaybookRole(d.playbook.Steps[step])
	return ok && role.CanFillSeat(seat)
}

func playbookAssignment(step PlaybookStep) string {
	if assignment := strings.TrimSpace(step.Assignment); assignment != "" {
		return assignment
	}
	return "Fulfil the " + step.Phase + " " + step.RoleID + " assignment."
}

func previousFinding(notes []string) string {
	if len(notes) == 0 {
		return ""
	}
	return notes[len(notes)-1]
}

func specialist(member Member) bool {
	return member.ID != ModeratorID && available(member)
}

func exactMember(members []Member, id string) (Member, bool) {
	for _, member := range members {
		if member.ID == id {
			return member, available(member)
		}
	}
	// Stable plan roles use role_* IDs while meeting members are invited as
	// roundtable:role_*. Treat the bare role as the same member.
	if strings.HasPrefix(id, "role_") {
		for _, member := range members {
			if member.ID == "roundtable:"+id {
				return member, available(member)
			}
		}
	}
	return Member{}, false
}

// bindingIDForMember records the identity the meeting used to reach a seat.
// The provider is already carried by Participant; this helper keeps the
// execution record self-describing without changing the adapter interface.
func bindingIDForMember(member Member) string {
	if member.BindingID != "" {
		return member.BindingID
	}
	return member.ID
}

func taskInstance(task Task) string {
	if task.Instance != "" {
		return task.Instance
	}
	return InstanceName(task.RoleID, max(1, task.Round), max(1, task.Seat))
}

func roleIDForMember(member Member) string {
	if member.RoleID != "" {
		return member.RoleID
	}
	return member.ID
}

func (d *discussion) dispatchStage(members []Member) string {
	if d.stage == Coordinate && (d.remaining == 0 || !slices.ContainsFunc(members, specialist)) {
		return Conclusion
	}
	if d.stage == Coordinate && d.evidenceGoal && !d.humanChair && !d.delegated && slices.ContainsFunc(members, specialist) {
		// The first moderator reply has no specialist evidence behind it.
		// Ask for an assignment before the conclusion prompt is even sent.
		return Coordinate
	}
	return d.stage
}

// wantsMemberEvidence is the small, explicit set of goals that cannot be
// answered from the moderator's own knowledge. It is deliberately literal:
// the scheduler must not guess that every request needs a member.
func wantsMemberEvidence(goal string) bool {
	goal = strings.ToLower(goal)
	for _, marker := range []string{"文件", "行号", "代码", "仓库", "证据", "docs/", "file", "line number", "code", "repo", "evidence"} {
		if strings.Contains(goal, marker) {
			return true
		}
	}
	return false
}

func (d *discussion) brief(stage string, members []Member) string {
	var text strings.Builder
	switch stage {
	case Coordinate:
		text.WriteString("You are the moderator. Decide who can supply the next missing piece, or give the final answer now. To delegate, reply with one line: @exact-member-ID followed by a space and one specific assignment. Select one available member from this list. You may assign the same member again. To conclude, give a stand-alone answer based on the available evidence.\nAvailable members:\n")
		if d.evidenceGoal && !d.humanChair && !d.delegated {
			text.WriteString("No member has reported yet. Ask one member for the missing evidence; do not conclude from your own knowledge.\n")
		}
		for _, member := range members {
			if specialist(member) {
				fmt.Fprintf(&text, "- @%s (%q)", member.ID, member.Name)
				if len(member.Capabilities) > 0 {
					fmt.Fprintf(&text, " %q", boundedText(strings.Join(member.Capabilities, ", "), 256))
				}
				text.WriteByte('\n')
			}
		}
	case Work:
		text.WriteString("Report your concrete finding and its evidence to the moderator. The moderator decides the next assignment and writes the conclusion. Return only your finding.\n")
	case Conclusion:
		text.WriteString("You are the moderator and have the closing assignment. Synthesize the available findings into a stand-alone answer to the user's objective. Identify any unresolved question or missing evidence. Return only the final answer. No handoff.\n")
	case Direct:
		if d.humanChair {
			text.WriteString("The human chairs this meeting and has given you the floor for one reply. Answer their assignment directly. The human selects the next speaker and publishes the meeting conclusion.\n")
		} else {
			text.WriteString("Answer the user directly as the requested member. Hand off with a leading @exact-member-ID only when explicitly necessary.\n")
		}
	}
	text.WriteString("Use the user's language. In a public answer, put the decision in the first sentence. Use up to three short supporting points unless the user requests more. Include complete requested diagrams or examples. Skip meeting recaps, startup information, skill inventories and tool logs. When asked for analysis or a plan, do not change files.\n")
	if announcement := strings.TrimSpace(d.announcement); announcement != "" {
		fmt.Fprintf(&text, "Meeting announcement:\n%s\n", boundedText(announcement, 4<<10))
	}
	fmt.Fprintf(&text, "Meeting topic: %s\nUser's objective: %s\n", d.topic, boundedText(d.goal, 16<<10))
	if stage == Work || stage == Direct {
		fmt.Fprintf(&text, "Your assignment: %s\n", boundedText(d.assignment, 4096))
	}
	for _, note := range d.notes {
		fmt.Fprintf(&text, "Previous member's finding: %s\n", note)
	}
	return text.String()
}

// playbookBrief is the bounded input contract for one serial step. It replaces
// the shared meeting transcript with only the sections this template declared,
// its own prompt snapshot, and any explicit plan evidence.
func (d *discussion) playbookBrief(step PlaybookStep, previous string) (string, error) {
	var sections []string
	boardHandoff := ExtractBoardHandoff(d.board)
	for _, expect := range step.Expects {
		switch expect {
		case "goal":
			if strings.TrimSpace(d.goal) == "" {
				return "", fmt.Errorf("%w: %s needs a goal", ErrPlaybook, step.RoleID)
			}
			sections = append(sections, "Goal: "+boundedText(d.goal, 16<<10))
		case "constraints":
			assignment := strings.TrimSpace(step.Assignment)
			if assignment == "" {
				sections = append(sections, "Assignment: use the meeting goal and your role.")
			} else {
				sections = append(sections, "Assignment: "+boundedText(assignment, MaxStepAssign))
			}
		case "upstream":
			if handoff := cmp.Or(previous, boardHandoff); handoff != "" {
				sections = append(sections, "Upstream handoff: "+boundedText(handoff, 3<<10))
			}
		case "evidence", "proposal", "decision", "conflicts":
			trimmed := strings.TrimSpace(d.board)
			if trimmed == "" {
				return "", fmt.Errorf("%w: %s needs %s", ErrPlaybook, step.RoleID, expect)
			}
			sections = append(sections, "Blackboard excerpt:\n"+boundedText(trimmed, 12<<10))
		}
	}
	if len(step.Expects) == 0 {
		sections = append(sections, "Goal: "+boundedText(d.goal, 16<<10))
		if assignment := strings.TrimSpace(step.Assignment); assignment != "" {
			sections = append(sections, "Assignment: "+boundedText(assignment, MaxStepAssign))
		}
		if previous != "" {
			sections = append(sections, "Upstream handoff: "+boundedText(previous, 3<<10))
		}
		if d.board != "" {
			sections = append(sections, "Blackboard excerpt:\n"+boundedText(d.board, 12<<10))
		}
	}
	var text strings.Builder
	var context strings.Builder
	fmt.Fprintf(&text, "Playbook phase: %s\nRole: %s\n", step.Phase, step.RoleID)
	if announcement := strings.TrimSpace(d.announcement); announcement != "" {
		fmt.Fprintf(&text, "Meeting announcement:\n%s\n", boundedText(announcement, 4<<10))
	}
	if identity := strings.TrimSpace(step.Identity); identity != "" {
		text.WriteString("Identity: " + boundedText(identity, 8<<10) + "\n")
	}
	text.WriteString(StepPrompt(step))
	text.WriteString("\n\n## Input contract\n")
	for _, section := range sections {
		context.WriteString(section)
		context.WriteByte('\n')
	}
	inputLimit := step.MaxInput
	if inputLimit <= 0 {
		inputLimit = MaxStepAssign + 20<<10
	}
	if step.InputShare > 0 && step.InputShare < 1 {
		inputLimit = min(inputLimit, max(512, int(float64(inputLimit)*step.InputShare)))
	}
	text.WriteString(boundedText(context.String(), inputLimit))
	if len(step.Limits) != 0 {
		text.WriteString("## Limits\n")
		for _, item := range step.Limits {
			fmt.Fprintf(&text, "- %s\n", boundedText(item, 512))
		}
	}
	if len(step.Forbidden) != 0 {
		text.WriteString("## Forbidden\n")
		for _, item := range step.Forbidden {
			fmt.Fprintf(&text, "- %s\n", boundedText(item, 512))
		}
	}
	if len(step.Output) != 0 {
		fmt.Fprintf(&text, "Required JSON fields: %s\n", strings.Join(step.Output, ", "))
		if schema := strings.TrimSpace(step.OutputSchema); schema != "" {
			text.WriteString("Output schema (every declared field must satisfy it):\n")
			text.WriteString(boundedText(schema, 16<<10))
			text.WriteString("\n")
		}
		text.WriteString("Return one JSON object with these fields; missing or wrongly typed fields fail the step.\n")
	}
	if len(step.Examples) != 0 {
		text.WriteString("\n## Examples from this role template\n")
		for index, example := range step.Examples {
			fmt.Fprintf(&text, "Example %d input:\n%s\n", index+1, boundedText(example.Input, 4<<10))
			fmt.Fprintf(&text, "Example %d expected output:\n%s\n", index+1, boundedText(example.Output, 4<<10))
		}
	}
	if step.Canary > 0 {
		fmt.Fprintf(&text, "Canary: this step runs on template version %d for %d%% of new plans.\n", step.Version, step.CanaryPercent)
	}
	if step.StanceStrength != "" {
		fmt.Fprintf(&text, "Stance strength: %s. Keep the same evidence standard.\n", step.StanceStrength)
	}
	if step.Review {
		text.WriteString("\n## Plan evidence\n")
		text.WriteString(boundedText(step.Evidence, 16<<10))
		text.WriteString("\nReply with `pass:` or `fail:` first, then `completeness:`, `evidence:` and `executability:` scores from 0 to 5. A vague reply fails the review.\n")
	}
	if d.playbook != nil && d.playbook.Mode == PlaybookDebate && d.step > 0 {
		text.WriteString("Debate mode: answer the upstream claim directly. State where you agree, where you disagree, and the evidence that decides it.\n")
	}
	text.WriteString("\n## Output contract\n")
	if d.playbook != nil && d.playbook.Mode == PlaybookDebate && step.Phase == PhaseClose {
		text.WriteString("This is the debate close. Preserve real disagreements instead of averaging them; label unresolved conflicts with `未决:` or `Open question:`.\n")
	}
	switch step.Phase {
	case PhaseClose:
		text.WriteString("Return a stand-alone decision. Start with the decision sentence, then at most three supporting points. Mark unresolved items with `未决:` or `Open question:`.")
	case PhaseGate:
		text.WriteString("State pass or fail for the current decision, with the evidence that decides it. Mark unresolved items with `未决:` or `Open question:`.")
	case PhaseReview:
		text.WriteString("Return concrete findings with evidence. Mark disagreements with `冲突:` or `Conflict:`. Do not repeat the upstream finding unchanged.")
	default:
		text.WriteString("Return only the finding the next phase needs. Include the evidence you used.")
	}
	text.WriteString("\nUse the user's language. Do not recap the meeting, list tools, or recite startup information.\n")
	return text.String(), nil
}

type taskContextKey struct{}

type taskReporter struct {
	room *Room
	id   string
}

func TaskID(ctx context.Context) string {
	reporter, _ := ctx.Value(taskContextKey{}).(taskReporter)
	return reporter.id
}

func ReportTool(ctx context.Context, tool ToolRecord) {
	reporter, ok := ctx.Value(taskContextKey{}).(taskReporter)
	if !ok || tool.ID == "" || ctx.Err() != nil {
		return
	}
	room := reporter.room
	room.mu.Lock()
	defer room.mu.Unlock()
	if room.chain == nil || room.chain.task.ID != reporter.id {
		return
	}
	tool.ID = boundedText(tool.ID, 256)
	tool.Kind = boundedText(tool.Kind, 64)
	tool.Status = boundedText(tool.Status, 64)
	tool.Title = boundedText(tool.Title, 512)
	tool.Detail = boundedText(tool.Detail, 4096)
	tool.Note = boundedText(tool.Note, 1024)
	task := *room.chain.task.Task
	index := slices.IndexFunc(task.Tools, func(old ToolRecord) bool { return old.ID == tool.ID })
	if index < 0 && len(task.Tools) >= 64 {
		return
	}
	task.Tools = slices.Clone(task.Tools)
	if index < 0 {
		task.Tools = append(task.Tools, tool)
	} else {
		task.Tools[index] = tool
	}
	room.chain.task.Task = &task
	if room.archive != nil && (tool.Status == "completed" || tool.Status == "failed") {
		select {
		case room.checkpoint <- struct{}{}:
		default:
		}
	}
}

func (r *Room) saveProgress() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed() || r.chain == nil || r.chain.task.Task == nil {
		return
	}
	if err := r.persistLocked(r.chain.task); err != nil {
		r.err = err.Error()
	}
	r.notifyLocked()
}

func taskSize(task *Task) int {
	if task == nil {
		return 0
	}
	size := len(task.TurnID) + len(task.Assignment) + len(task.Stage) + len(task.Status)
	size += len(task.Input) + len(task.Playbook) + len(task.PlaybookPhase) + len(task.RoleID) + len(task.PlanStep)
	for _, tool := range task.Tools {
		size += len(tool.ID) + len(tool.Kind) + len(tool.Title) + len(tool.Status) + len(tool.Detail) + len(tool.Note)
	}
	return size
}

func (message Message) InOverview() bool {
	if message.Task == nil {
		return message.Role == "user" || message.Role == "assistant" && message.Text != ""
	}
	return message.Role == "assistant" || message.Task.Status != Completed
}

func (r *Room) finishTaskLocked(status, text string) bool {
	message := r.chain.task
	if message.Task == nil {
		return true
	}
	r.chain.task = Message{}
	finished := *message.Task
	finished.Status, finished.Finished = status, time.Now()
	message.Task, message.Text = &finished, text
	if status == Completed {
		message.Role = "assistant"
	}
	var err error
	if r.archive != nil {
		err = r.archive.append(message)
		if err == nil {
			r.queueConclusionDayLocked(message)
		}
	}
	r.appendLocked(message)
	if err != nil {
		r.err = fmt.Sprintf("saving roundtable task: %v", err)
	}
	return err == nil
}

func moderatorAssignment(members []Member, first, body string) (Member, string, error) {
	var target Member
	var assignment string
	for _, member := range members {
		rest, match := strings.CutPrefix(first, "@"+member.ID)
		separator, _ := utf8.DecodeRuneInString(rest)
		if match && len(member.ID) > len(target.ID) && (rest == "" || unicode.IsSpace(separator)) {
			target, assignment = member, strings.TrimSpace(rest)
		}
	}
	if !specialist(target) {
		return Member{}, "", ErrUnknownAgent
	}
	assignment = strings.TrimSpace(assignment + "\n" + body)
	if assignment == "" || len(assignment) > 4096 || slices.ContainsFunc(strings.Split(assignment, "\n"), hasLeadingMention) {
		return Member{}, "", ErrInvalidAssignment
	}
	return target, assignment, nil
}

func (r *Room) failTaskLocked(err error, output string) {
	r.err = err.Error()
	text := r.err
	if output != "" {
		text += "\n\n" + boundedText(output, MaxMessageBytes-len(text)-2)
	}
	r.finishTaskLocked(Failed, text)
	r.stopLocked()
}

func (r *Room) acceptTaskLocked(answer string) {
	current := r.chain
	work := current.discussion
	task := *current.task.Task
	if task.Round <= 0 {
		task.Round = work.round
	}
	work.humanChair = r.options.HumanChair
	answer = strings.TrimSpace(visibleAnswer(legacyPiAnswer(answer)))
	first, body, _ := strings.Cut(answer, "\n")
	body = strings.TrimSpace(body)
	if strings.TrimSpace(first) == "FINAL" {
		answer = body
	}
	if answer == "" && !(task.Stage == Direct && task.NoAnswer) {
		r.failTaskLocked(ErrNoAnswer, "")
		return
	}
	if work.playbook != nil {
		r.acceptPlaybookLocked(current, work, task, answer)
		return
	}
	current.rounds++
	finished := false
	switch task.Stage {
	case Coordinate, Conclusion:
		if !hasLeadingMention(answer) {
			if task.Stage == Coordinate && work.evidenceGoal && !work.delegated && !r.options.HumanChair && slices.ContainsFunc(r.members, specialist) {
				r.failTaskLocked(ErrNoMemberEvidence, answer)
				return
			}
			task.Stage, finished = Conclusion, true
			break
		}
		if task.Stage == Conclusion {
			r.failTaskLocked(ErrConclusionRequired, answer)
			return
		}
		recipient, assignment, err := moderatorAssignment(work.roster, strings.TrimSpace(first), body)
		if err != nil {
			r.failTaskLocked(err, answer)
			return
		}
		if _, ok := exactMember(r.members, recipient.ID); !ok {
			r.failTaskLocked(ErrUnknownAgent, answer)
			return
		}
		work.next, work.stage, work.assignment = recipient.ID, Work, assignment
		work.delegated = true
		work.remaining--
	case Work:
		if hasLeadingMention(first) {
			answer = body
		}
		if answer == "" {
			r.failTaskLocked(ErrNoAnswer, strings.TrimSpace(first))
			return
		}
		work.notes = append(work.notes, fmt.Sprintf("%s (@%s), %s: %s", current.task.Name, current.task.AgentID, boundedText(task.Assignment, 512), boundedText(answer, 3<<10)))
		work.next, work.stage, work.assignment = ModeratorID, Coordinate, work.goal
	case Direct:
		if work.remaining == 0 || !hasLeadingMention(first) {
			finished = true
			break
		}
		index := mentionedMember(r.members, first)
		if index < 0 {
			r.failTaskLocked(ErrUnknownAgent, answer)
			return
		}
		recipient := r.members[index]
		work.next, work.assignment = recipient.ID, work.goal
		for _, alias := range []string{recipient.ID, recipient.Name} {
			end := 1 + len(alias)
			if end <= len(first) && strings.EqualFold(first[1:end], alias) {
				if assignment := strings.TrimSpace(strings.TrimLeft(first[end:], " :：,，")); assignment != "" {
					work.assignment = boundedText(assignment, 4096)
				}
				break
			}
		}
		if body != "" {
			work.notes = append(work.notes, current.task.Name+": "+boundedText(body, 3<<10))
		}
		task.Stage = Work
		work.remaining--
	}
	if task.Stage == Work || task.Stage == Direct && !task.NoAnswer {
		r.storeLegacyBlackboardLocked(task, answer)
	}
	current.task.Task = &task
	if !r.finishTaskLocked(Completed, answer) || finished {
		r.stopLocked()
		return
	}
	current.inflight, r.active = false, nil
	r.scheduleLocked()
}

func (r *Room) acceptPlaybookLocked(current *chain, work *discussion, task Task, answer string) {
	if task.NoAnswer || strings.TrimSpace(answer) == "" {
		r.failTaskLocked(fmt.Errorf("%w: %s", ErrPlaybookStep, work.stage), "")
		return
	}
	work.notes = append(work.notes, fmt.Sprintf("%s (%s): %s", current.task.Name, effectivePlaybookPhase(task), boundedText(answer, 3<<10)))
	r.storeBlackboardLocked(task, current.task, answer)
	if r.archive != nil && r.archive.group.Plan != nil && r.archive.group.Plan.Status == PlanRunning {
		plan := *r.archive.group.Plan
		if work.playbook.Steps[work.step].Review {
			passed, evidence := ReviewVerdict(answer)
			scores := ReviewScore(answer)
			for _, dimension := range []string{"completeness", "evidence", "executability"} {
				if score, ok := scores[dimension]; ok && score < ReviewPassScore {
					passed = false
				}
			}
			plan.Review = ReviewGate{Reviewer: plan.Reviewer, Passed: passed, Text: boundedText(answer, 3<<10), Scores: scores}
			if !passed {
				plan.Status = PlanFailed
				plan.Reflection = planReflection(plan)
				r.archive.group.Plan = &plan
				_ = writeRecord(filepath.Join(r.archive.dir, "group.json"), r.archive.group)
				r.err = fmt.Sprintf("independent review rejected the plan: %s", boundedText(evidence, 512))
				current.task.Task = &task
				r.finishTaskLocked(Completed, answer)
				r.stopLocked()
				return
			}
			r.archive.group.Plan = &plan
			_ = writeRecord(filepath.Join(r.archive.dir, "group.json"), r.archive.group)
			work.step++
			if work.step >= len(work.playbook.Steps) {
				task.Stage = Conclusion
				current.task.Task = &task
				r.finishTaskLocked(Completed, answer)
				r.stopLocked()
				return
			}
			task.Status = Completed
			task.Finished = time.Now()
			current.task.Task = &task
			if r.archive != nil {
				_ = r.archive.append(current.task)
			}
			r.appendLocked(current.task)
			current.task = Message{}
			work.next, work.stage = work.playbook.Steps[work.step].RoleID, Work
			current.inflight, r.active = false, nil
			r.scheduleLocked()
			return
		}
		stepID := work.playbook.Steps[work.step].PlanStep
		if index := slices.IndexFunc(plan.Steps, func(step PlanStep) bool { return step.ID == stepID }); index >= 0 {
			passed, evidence := PlanVerdict(answer)
			if _, err := StructuredOutput(plan.Steps[index], answer); err != nil {
				passed, evidence = false, err.Error()
			}
			acceptance := RunAcceptance(context.Background(), r.projectRootLocked(), plan.Steps[index].Acceptance, plan.Steps[index].Deliverables)
			for _, check := range acceptance {
				if !check.Passed {
					passed = false
					evidence = strings.TrimSpace(evidence + "\n" + check.Detail)
				}
			}
			status := StepPassed
			if !passed {
				status = StepFailed
			}
			results := slices.Clone(plan.Results)
			noNewEvidence := false
			if previous := slices.IndexFunc(results, func(saved PlanResult) bool { return saved.StepID == stepID }); previous >= 0 {
				noNewEvidence = !passed && repeatedEvidence(results[previous].Text, answer)
			}
			result := PlanResult{StepID: stepID, Status: status, Text: boundedText(answer, 3<<10), Checks: acceptance,
				References: ExplicitEvidenceReferences(answer), NoNewEvidence: noNewEvidence}
			attempt := NewPlanAttempt(task, current.task, result, "")
			role, _ := resolveRole(plan.Steps[index])
			version := plan.Steps[index].OwnerVersion
			if version == 0 {
				version = role.Version
			}
			attempt.RoleVersion = version
			if passed && role.Phase == PhaseClose {
				plan.RecordDecision(plan.Steps[index], role, version, answer)
			}
			if !passed {
				if target, ok := RetryTarget(plan, stepID); ok {
					result.RetryStep = target.ID
				}
			}
			retry := !passed && !noNewEvidence && plan.Steps[index].Fixes < plan.Steps[index].MaxFixRounds
			if retry {
				plan.Steps[index].Fixes++
			} else if !passed {
				plan.Status = PlanPaused
				if noNewEvidence {
					plan.Reflection = "A step repeated the same evidence twice; the meeting stopped instead of rerunning it."
				}
			} else if allStepsPassed(plan) {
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
			switch plan.Status {
			case PlanDone:
				attempt.Gate = "quality:passed"
			case PlanFailed:
				attempt.Gate = "quality:failed"
			case PlanPaused:
				attempt.Gate = "step:paused"
			}
			if existing := slices.IndexFunc(results, func(saved PlanResult) bool { return saved.StepID == stepID }); existing >= 0 {
				result = AddPlanAttempt(result, attempt)
				result.Attempts = append(slices.Clone(results[existing].Attempts), result.Attempts...)
				results[existing] = result
			} else {
				result = AddPlanAttempt(result, attempt)
				results = append(results, result)
			}
			plan.Results = results
			r.archive.group.Plan = &plan
			_ = writeRecord(filepath.Join(r.archive.dir, "group.json"), r.archive.group)
			if plan.Status == PlanPaused {
				r.err = fmt.Sprintf("plan step %s failed acceptance", stepID)
				current.task.Task = &task
				r.finishTaskLocked(Completed, answer)
				r.stopLocked()
				return
			}
			if retry {
				current.task.Task = &task
				current.inflight, r.active = false, nil
				work.notes = append(work.notes, "Previous attempt failed acceptance: "+boundedText(evidence, 3<<10))
				work.next, work.stage = work.playbook.Steps[work.step].RoleID, Work
				if result.RetryStep != "" && work.playbook.Mode != PlaybookDebate {
					if index := slices.IndexFunc(work.playbook.Steps, func(step PlaybookStep) bool { return step.PlanStep == result.RetryStep }); index >= 0 {
						work.step = index
						work.next = work.playbook.Steps[index].RoleID
					}
				}
				r.scheduleLocked()
				return
			}
		}
	}
	work.step++
	if work.step >= len(work.playbook.Steps) {
		if r.archive != nil && r.archive.group.Plan != nil && r.archive.group.Plan.Status == PlanRunning {
			plan := *r.archive.group.Plan
			if gate := RunQualityGate(plan); true {
				plan.Quality = &gate
				if gate.Passed {
					plan.Status = PlanDone
				} else {
					plan.Status = PlanFailed
				}
				if plan.Reflection == "" {
					plan.Reflection = planReflection(plan)
				}
				r.archive.group.Plan = &plan
				_ = writeRecord(filepath.Join(r.archive.dir, "group.json"), r.archive.group)
			}
		}
		task.Stage = Conclusion
		current.task.Task = &task
		r.finishTaskLocked(Completed, answer)
		r.stopLocked()
		return
	}
	// Finish this step's task before starting the next role. Otherwise its
	// task record is overwritten and the evidence view loses the step.
	task.Status = Completed
	task.Finished = time.Now()
	current.task.Task = &task
	if r.archive != nil {
		_ = r.archive.append(current.task)
	}
	r.appendLocked(current.task)
	current.task = Message{}
	work.next, work.stage = work.playbook.Steps[work.step].RoleID, Work
	current.inflight, r.active = false, nil
	r.scheduleLocked()
}

// storeBlackboardLocked turns one completed role answer into a structured
// record. Prose markers still supply conflict status for old adapters, but the
// record itself is persisted, so reopening does not have to infer it again.
func (r *Room) storeBlackboardLocked(task Task, message Message, answer string) {
	if r.archive == nil {
		return
	}
	record := BlackboardRecord{
		ID: rand.Text(), Kind: BlackboardRecordFinding, TurnID: task.TurnID,
		PlanStep: task.PlanStep, Template: roleTemplateID(task.RoleID), RoleID: task.RoleID,
		BindingID: task.BindingID, RoleName: message.Name,
		Phase: effectivePlaybookPhase(task), Version: task.RoleVersion,
		Round: task.Round, Seat: task.Seat, StanceStrength: task.StanceStrength,
		Text: boundedText(answer, 3<<10), Time: message.Time,
	}
	if record.Phase == PhaseClose {
		record.Kind, record.Decision = BlackboardRecordDecision, true
	}
	if record.Seat <= 0 {
		record.Seat = 1
		for _, saved := range r.archive.board.Records {
			if saved.RoleID == record.RoleID && saved.Phase == record.Phase {
				record.Seat++
			}
		}
	}
	record.Instance = InstanceName(record.RoleID, max(1, record.Round), record.Seat)
	if task.Instance != "" {
		record.Instance = task.Instance
	}
	record.Conflicts, record.Resolves, record.Open = parseBoardWrites(answer, record.Instance)
	if len(record.Conflicts) != 0 {
		board := buildPersistedBlackboard(Snapshot{Goal: r.archive.board.Goal, Blackboard: slices.Clone(r.archive.board.Records)})
		for index := range record.Conflicts {
			for _, saved := range board.Conflicts {
				if saved.Text == record.Conflicts[index].Text {
					record.Conflicts[index].Positions = append(slices.Clone(saved.Positions), record.Conflicts[index].Positions...)
					break
				}
			}
		}
	}
	if err := r.archive.appendBlackboard(record); err != nil {
		r.err = err.Error()
	}
}

// storeLegacyBlackboardLocked gives a manually chaired turn the same replay
// record a playbook step gets. Without this, reopening an older meeting falls
// back to prose parsing and never produces blackboard.json.
func (r *Room) storeLegacyBlackboardLocked(task Task, answer string) {
	if r.archive == nil || strings.TrimSpace(answer) == "" {
		return
	}
	message := Message{}
	if r.chain != nil {
		message = r.chain.task
	}
	if message.Task == nil {
		message = Message{Name: task.RoleID, Time: time.Now()}
	}
	if strings.TrimSpace(task.RoleID) == "" {
		task.RoleID = message.AgentID
	}
	if strings.TrimSpace(task.PlaybookPhase) == "" {
		task.PlaybookPhase = Direct
	}
	if task.Round <= 0 {
		task.Round = 1
		for _, saved := range r.messages {
			if saved.Role == "user" {
				task.Round++
			}
		}
	}
	r.storeBlackboardLocked(task, message, answer)
}

func effectivePlaybookPhase(task Task) string {
	role, ok := LookupRole(task.RoleID)
	if ok && role.Phase != "" {
		return role.Phase
	}
	return task.PlaybookPhase
}

// roleTemplateID separates a meeting member alias from the template that
// supplied its prompt. A legacy preset stays an alias on the task, while the
// blackboard still points at the stable template when one is known.
func roleTemplateID(roleID string) string {
	if roleID == "" {
		return ""
	}
	if ValidRoleID(roleID) {
		return roleID
	}
	if preset, ok := strings.CutPrefix(roleID, "preset:"); ok {
		if stable, ok := LegacyRole(preset); ok {
			return stable
		}
	}
	return ""
}

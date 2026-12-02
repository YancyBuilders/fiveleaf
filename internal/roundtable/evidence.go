package roundtable

import (
	"cmp"
	"slices"
	"strings"
)

// Evidence is one traceable record behind a plan step. It points at the task
// message, the checks that ran and the files the step wrote, so a decision can
// be replayed without reading the whole transcript.
type Evidence struct {
	StepID       string             `json:"stepId"`
	RoleID       string             `json:"roleId,omitempty"`
	OwnerVersion int                `json:"ownerVersion,omitempty"`
	MessageID    string             `json:"messageId,omitempty"`
	Instance     string             `json:"instance,omitempty"`
	Round        int                `json:"round,omitempty"`
	Seat         int                `json:"seat,omitempty"`
	Attempt      int                `json:"attempt,omitempty"`
	Input        string             `json:"input,omitempty"`
	RoleVersion  int                `json:"roleVersion,omitempty"`
	Status       string             `json:"status,omitempty"`
	Gate         string             `json:"gate,omitempty"`
	Text         string             `json:"text,omitempty"`
	Checks       []AcceptanceResult `json:"checks,omitempty"`
	Files        []Deliverable      `json:"files,omitempty"`
	Tools        []ToolRecord       `json:"tools,omitempty"`
}

// BuildEvidence joins plan results with the persisted task records. A step
// without a result still appears so missing evidence is visible. Every
// recorded attempt gets its own row, so a retry is not hidden by the latest
// result.
func BuildEvidence(snapshot Snapshot) []Evidence {
	if snapshot.Plan == nil {
		return nil
	}
	var evidence []Evidence
	for _, step := range snapshot.Plan.Steps {
		var items []Evidence
		if result := planResult(*snapshot.Plan, step.ID); result != nil {
			for index, attempt := range result.Attempts {
				items = append(items, Evidence{
					StepID: step.ID, RoleID: attempt.RoleID, OwnerVersion: step.OwnerVersion,
					MessageID: attempt.MessageID, Instance: attempt.Instance, Round: attempt.Round,
					Seat: attempt.Seat, Attempt: index + 1, Input: attempt.Input, RoleVersion: attempt.RoleVersion,
					Status: attempt.Status, Gate: attempt.Gate, Text: attempt.Text, Checks: attempt.Checks,
					Files: step.Deliverables,
				})
			}
			if len(items) == 0 {
				items = append(items, Evidence{
					StepID: step.ID, RoleID: step.Owner, OwnerVersion: step.OwnerVersion,
					Status: result.Status, Text: result.Text, Checks: result.Checks, Files: step.Deliverables,
				})
			}
		} else {
			items = append(items, Evidence{StepID: step.ID, RoleID: step.Owner, OwnerVersion: step.OwnerVersion, Files: step.Deliverables})
		}
		attachEvidenceMessages(items, snapshot.Messages, step)
		evidence = append(evidence, items...)
	}
	return evidence
}

func attachEvidenceMessages(items []Evidence, messages []Message, step PlanStep) {
	for _, message := range messages {
		task := message.Task
		if task == nil || task.PlaybookPhase == "" || !taskBelongsToStep(task, step) {
			continue
		}
		matched := false
		for index := range items {
			if items[index].MessageID == "" || items[index].MessageID != message.ID {
				continue
			}
			items[index].Tools = append(items[index].Tools, task.Tools...)
			if items[index].Input == "" {
				items[index].Input = task.Input
			}
			if items[index].RoleVersion == 0 {
				items[index].RoleVersion = task.RoleVersion
			}
			matched = true
		}
		if matched || len(items) != 1 || items[0].MessageID != "" {
			continue
		}
		items[0].MessageID = message.ID
		items[0].Tools = append(items[0].Tools, task.Tools...)
		if items[0].Input == "" {
			items[0].Input = task.Input
		}
		if items[0].RoleVersion == 0 {
			items[0].RoleVersion = task.RoleVersion
		}
	}
}

func taskBelongsToStep(task *Task, step PlanStep) bool {
	if task.PlanStep != "" {
		return task.PlanStep == step.ID
	}
	return task.RoleID == step.Owner
}

// RoleStats is one role's observable signal across a plan. It points at the
// template that produced the result, never at a person or an Agent.
type RoleStats struct {
	RoleID   string
	Runs     int
	Retries  int
	Rejected int
	Rewrites int
	// Violations counts machine-checkable forbidden-rule failures.
	Violations int
}

// RejectionRate is rejected attempts over runs. It returns 0 when no result
// has run yet, rather than inventing a denominator.
func (stat RoleStats) RejectionRate() float64 {
	if stat.Runs == 0 {
		return 0
	}
	return float64(stat.Rejected) / float64(stat.Runs)
}

// RewriteRate is decision rewrites over runs.
func (stat RoleStats) RewriteRate() float64 {
	if stat.Runs == 0 {
		return 0
	}
	return float64(stat.Rewrites) / float64(stat.Runs)
}

// BuildRoleStats aggregates retries, rejected attempts and decision rewrites
// per role. A missing plan yields no stats instead of invented numbers.
func BuildRoleStats(snapshot Snapshot) []RoleStats {
	if snapshot.Plan == nil {
		return nil
	}
	byRole := map[string]*RoleStats{}
	order := []string{}
	add := func(id string) *RoleStats {
		if id == "" {
			return nil
		}
		stat := byRole[id]
		if stat == nil {
			stat = &RoleStats{RoleID: id}
			byRole[id] = stat
			order = append(order, id)
		}
		return stat
	}
	for _, step := range snapshot.Plan.Steps {
		stat := add(step.Owner)
		if stat == nil {
			continue
		}
		stat.Retries += step.Fixes
	}
	recorded := map[string]bool{}
	countTask := func(message Message) {
		task := message.Task
		if task == nil || task.Status == Running || message.ID == "" {
			return
		}
		roleID := cmp.Or(task.RoleID, stableRoleID(message.AgentID))
		if roleID == "" || !slices.ContainsFunc(snapshot.Plan.Steps, func(step PlanStep) bool { return step.Owner == roleID }) {
			return
		}
		if task.PlanStep != "" {
			key := message.ID + "\x00" + task.PlanStep
			if recorded[key] {
				return
			}
			recorded[key] = true
		}
		stat := add(roleID)
		stat.Runs++
		if task.Status == Failed || task.Status == StepFailed {
			stat.Rejected++
		}
	}
	countTask(snapshot.ActiveTask)
	for _, message := range snapshot.Messages {
		countTask(message)
	}
	for _, result := range snapshot.Plan.Results {
		step, ok := planStep(*snapshot.Plan, result.StepID)
		if !ok || result.Status == StepWaiting || result.Status == StepReady || result.Status == StepRunning {
			continue
		}
		if stat := add(step.Owner); stat != nil {
			stat.Runs++
			if result.Status == StepFailed {
				stat.Rejected++
			}
		}
	}
	for _, op := range snapshot.Plan.DecisionOps {
		if stat := add(op.RoleID); stat != nil && op.Operation == DecisionRewrite {
			stat.Rewrites++
		}
	}
	for _, failure := range snapshot.Plan.QualityFailures() {
		if failure.Field != "forbidden" && failure.Field != "reference" && failure.Field != "output" {
			continue
		}
		roleID := ""
		if step, ok := planStep(*snapshot.Plan, failure.StepID); ok {
			roleID = step.Owner
		}
		if stat := add(roleID); stat != nil {
			stat.Violations++
		}
	}
	for _, result := range snapshot.Plan.Results {
		step, ok := planStep(*snapshot.Plan, result.StepID)
		if !ok || result.Status != StepFailed {
			continue
		}
		if _, err := StructuredOutput(step, result.Text); err == nil {
			continue
		}
		if stat := add(step.Owner); stat != nil {
			stat.Violations++
		}
	}
	stats := make([]RoleStats, 0, len(order))
	for _, id := range order {
		stats = append(stats, *byRole[id])
	}
	return stats
}

func stableRoleID(memberID string) string {
	if roleID, ok := strings.CutPrefix(memberID, "roundtable:"); ok {
		return roleID
	}
	return memberID
}

// RoleStatsForGroups aggregates saved plans across meetings. It is used by
// settings to show which template needs attention, not to rank people.
func RoleStatsForGroups(groups []Group) []RoleStats {
	byRole := map[string]*RoleStats{}
	order := []string{}
	for _, group := range groups {
		if group.Plan == nil {
			continue
		}
		for _, stat := range BuildRoleStats(Snapshot{Plan: group.Plan}) {
			current := byRole[stat.RoleID]
			if current == nil {
				current = &RoleStats{RoleID: stat.RoleID}
				byRole[stat.RoleID] = current
				order = append(order, stat.RoleID)
			}
			current.Runs += stat.Runs
			current.Retries += stat.Retries
			current.Rejected += stat.Rejected
			current.Rewrites += stat.Rewrites
			current.Violations += stat.Violations
		}
	}
	stats := make([]RoleStats, 0, len(order))
	for _, id := range order {
		stats = append(stats, *byRole[id])
	}
	return stats
}

package roundtable

import (
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// PlanProposal is the coordinator's explicit plan card. It only names stable
// roles already in the catalog and maps every step to one owner.
type PlanProposal struct {
	Title    string             `json:"title"`
	Steps    []PlanProposalStep `json:"steps"`
	Parallel bool               `json:"parallel,omitempty"`
	Debate   bool               `json:"debate,omitempty"`
	Reviewer string             `json:"reviewer,omitempty"`
	// DynamicRoles are plan-local viewpoints a chair can match by tags
	// without installing them into the global catalog first.
	DynamicRoles []DynamicRole `json:"dynamicRoles,omitempty"`
}

type PlanProposalStep struct {
	ID           string        `json:"id"`
	Title        string        `json:"title"`
	Owner        string        `json:"owner"`
	Phase        string        `json:"phase,omitempty"`
	Capabilities []string      `json:"capabilities,omitempty"`
	Match        string        `json:"match,omitempty"`
	Mode         string        `json:"mode,omitempty"`
	Stance       string        `json:"stance,omitempty"`
	Task         string        `json:"task"`
	DependsOn    []string      `json:"dependsOn,omitempty"`
	Deliverables []Deliverable `json:"deliverables,omitempty"`
	Acceptance   []Acceptance  `json:"acceptance,omitempty"`
}

var proposalFence = regexp.MustCompile("(?s)```(?:json)?\\s*(\\{.*?\\})\\s*```")
var proposalJSON = regexp.MustCompile(`(?s)\{.*"steps"\s*:.*\}`)

// ParsePlanProposal reads the first fenced JSON object in a coordinator
// answer. Invalid JSON is a user-visible error; it is never guessed around.
func ParsePlanProposal(text string) (PlanProposal, error) {
	match := proposalFence.FindStringSubmatch(text)
	if len(match) != 2 {
		// Some agents omit the fence even when the rest of the answer is a
		// complete object. Accept that object only when it clearly has steps.
		if raw := proposalJSON.FindString(text); raw != "" {
			match = []string{raw, raw}
		}
	}
	if len(match) != 2 {
		return PlanProposal{}, fmt.Errorf("the coordinator did not return a JSON plan block")
	}
	var proposal PlanProposal
	if err := json.Unmarshal([]byte(match[1]), &proposal); err != nil {
		return PlanProposal{}, fmt.Errorf("invalid plan proposal: %w", err)
	}
	normalizeProposalSteps(&proposal)
	return proposal, nil
}

// normalizeProposalSteps drops an empty command from a manual check. Some
// coordinators emit {"check":"manual","text":"…","command":""}; the empty key
// is not a command check and must not make the whole plan invalid.
func normalizeProposalSteps(proposal *PlanProposal) {
	for index := range proposal.Steps {
		step := &proposal.Steps[index]
		checks := step.Acceptance[:0]
		for _, check := range step.Acceptance {
			if strings.TrimSpace(check.Check) == "" {
				if strings.TrimSpace(check.Command) != "" {
					check.Check = CheckCommand
				} else {
					check.Check = CheckManual
				}
			}
			if check.Check == CheckCommand && strings.TrimSpace(check.Command) == "" {
				if strings.TrimSpace(check.Text) == "" {
					continue
				}
				check.Check = CheckManual
			}
			checks = append(checks, check)
		}
		step.Acceptance = checks
	}
}

// PlanFromProposal validates the coordinator's ownership against the role
// catalog and turns its steps into an executable plan.
func PlanFromProposal(proposal PlanProposal) (Plan, error) {
	if len(proposal.Steps) == 0 {
		return Plan{}, fmt.Errorf("%w: the coordinator returned no plan steps", ErrPlan)
	}
	plan := Plan{ID: "plan", Title: strings.TrimSpace(proposal.Title), Status: PlanDraft, Owner: ModeratorID,
		Parallel: proposal.Parallel, Debate: proposal.Debate, Reviewer: proposal.Reviewer,
		DynamicRoles: slices.Clone(proposal.DynamicRoles)}
	for index, step := range proposal.Steps {
		id := strings.TrimSpace(step.ID)
		if id == "" {
			id = fmt.Sprintf("step-%d", index+1)
		}
		var role Role
		ok := false
		var match *RoleMatch
		if strings.TrimSpace(step.Owner) == "" {
			matchMode := cmp.Or(step.Match, MatchAll)
			matches := MatchRolesWithMode(matchMode, step.Phase, step.Capabilities, cmp.Or(step.Mode, ModeSerial), nil)
			if step.Stance != "" {
				matches = slices.DeleteFunc(matches, func(role Role) bool { return role.Stance != step.Stance })
			}
			// Plan-local roles precede the catalog so a chair can select a
			// one-off viewpoint before a same-tag built-in.
			matches = append(matchDynamicRoles(step, proposal.DynamicRoles), matches...)
			if len(matches) == 0 {
				return Plan{}, fmt.Errorf("%w: no role matches step %q (%s + %s)", ErrPlan, id, step.Phase, strings.Join(step.Capabilities, "+"))
			}
			role, ok = matches[0], true
			match = &RoleMatch{
				Match: matchMode, Phase: step.Phase, Capabilities: slices.Clone(step.Capabilities),
				Mode: cmp.Or(step.Mode, ModeSerial), Stance: step.Stance, Owner: role.ID,
			}
			match.Candidates = append(match.Candidates, role.ID)
			for _, candidate := range matches[1:] {
				match.Candidates = append(match.Candidates, candidate.ID)
			}
		} else {
			role, ok = resolveRole(PlanStep{Owner: step.Owner})
			if !ok {
				return Plan{}, fmt.Errorf("%w: proposal step %q has unknown owner %q", ErrPlan, id, step.Owner)
			}
		}
		if role.Status == RoleDraft || role.Status == RoleArchived || role.Status == RoleDeprecated {
			return Plan{}, fmt.Errorf("%w: proposal step %q uses a non-active owner %q", ErrPlan, id, step.Owner)
		}
		dynamic := dynamicRoleFor(role.ID, proposal.DynamicRoles)
		plan.Steps = append(plan.Steps, PlanStep{
			ID: id, Title: step.Title, Owner: role.ID, OwnerVersion: role.Version,
			Match: match,
			Task:  step.Task, Prompt: role.Norms, DependsOn: slices.Clone(step.DependsOn),
			Deliverables: slices.Clone(step.Deliverables), Acceptance: slices.Clone(step.Acceptance),
			Kind: planStepKind(role.ID), MaxFixRounds: 2, Dynamic: dynamic,
		})
		if dynamic != nil {
			plan.rememberDynamicRole(*dynamic)
		}
	}
	for index := range plan.Steps {
		plan.Steps[index].Acceptance = DefaultAcceptanceFor(plan.Steps[index])
	}
	if err := validatePlanInputs(plan); err != nil {
		return Plan{}, err
	}
	if err := ValidatePlan(plan); err != nil {
		return Plan{}, err
	}
	return plan, nil
}

func dynamicRoleFor(id string, roles []DynamicRole) *DynamicRole {
	for index := range roles {
		if roles[index].ID == id {
			role := roles[index]
			role.Caps = slices.Clone(role.Caps)
			role.Modes = slices.Clone(role.Modes)
			role.Expects = slices.Clone(role.Expects)
			role.Forbidden = slices.Clone(role.Forbidden)
			role.Output = slices.Clone(role.Output)
			return &role
		}
	}
	return nil
}

func matchDynamicRoles(step PlanProposalStep, roles []DynamicRole) []Role {
	var matches []Role
	for _, dynamic := range roles {
		if dynamic.Phase == "" || (dynamic.ID == "" && dynamic.Name == "") {
			continue
		}
		role := Role{
			ID: dynamic.ID, Name: dynamic.Name, Identity: dynamic.Identity,
			Version: max(1, dynamic.Version), Status: RoleActive,
			Phase: dynamic.Phase, Capabilities: slices.Clone(dynamic.Caps),
			Modes: slices.Clone(dynamic.Modes), Norms: dynamic.Norms,
			MultiSeat: dynamic.MultiSeat || dynamic.Version == 0, ClosesTurn: dynamic.ClosesTurn,
			Limits:  slices.Clone(dynamic.Limits),
			Expects: slices.Clone(dynamic.Expects), Requires: slices.Clone(dynamic.Requires),
			Forbidden: slices.Clone(dynamic.Forbidden),
			Output:    slices.Clone(dynamic.Output), OutputFormat: dynamic.OutputFormat,
			OutputSchema: dynamic.OutputSchema, Examples: slices.Clone(dynamic.Examples),
		}
		if !ValidRoleID(role.ID) || role.ID != dynamic.ID || strings.TrimSpace(role.Name) == "" ||
			role.Phase != step.Phase || strings.TrimSpace(role.Norms) == "" {
			continue
		}
		if step.Mode != "" && len(role.Modes) != 0 && !role.SupportsMode(step.Mode) {
			continue
		}
		if len(step.Capabilities) != 0 && !slices.ContainsFunc(step.Capabilities, role.HasCapability) {
			continue
		}
		matches = append(matches, role)
	}
	return matches
}

// DraftPlanFromPlaybook turns the existing serial playbook into a plan the
// user can review before running. Each playbook step becomes one plan step.
func DraftPlanFromPlaybook(topic string, playbook Playbook) Plan {
	plan := Plan{ID: "plan", Title: topic, Status: PlanDraft, Owner: ModeratorID}
	for index, step := range playbook.Steps {
		id := fmt.Sprintf("step-%d", index+1)
		dependsOn := []string{}
		if index > 0 {
			dependsOn = []string{fmt.Sprintf("step-%d", index)}
		}
		plan.Steps = append(plan.Steps, PlanStep{
			ID:           id,
			Title:        strings.TrimSpace(step.Assignment),
			Owner:        step.RoleID,
			OwnerVersion: step.Version,
			Task:         strings.TrimSpace(step.Assignment),
			Prompt:       step.Prompt,
			Kind:         planStepKind(step.RoleID),
			DependsOn:    dependsOn,
			MaxFixRounds: 2,
		})
	}
	for index := range plan.Steps {
		plan.Steps[index].Acceptance = DefaultAcceptanceFor(plan.Steps[index])
	}
	return plan
}

func planStepKind(roleID string) string {
	role, ok := LookupRoleExact(roleID)
	if ok && role.HasCapability(CapVerify) && !role.HasCapability(CapImplement) {
		return StepVerify
	}
	return ""
}

// DefaultAcceptanceFor gives a plan step a visible acceptance rule even before
// a model proposes a stricter one.
func DefaultAcceptanceFor(step PlanStep) []Acceptance {
	if len(step.Acceptance) != 0 {
		return step.Acceptance
	}
	text := "负责人给出结果与证据"
	return []Acceptance{{ID: "review", Check: CheckManual, Text: text}}
}

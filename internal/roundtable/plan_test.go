package roundtable

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func validPlan() Plan {
	return Plan{
		ID: "plan", Title: "Review", Status: PlanDraft,
		Steps: []PlanStep{
			{
				ID: "implement", Title: "Implement", Owner: "role_engineering_implement_neutral_v1",
				Task: "Make the change", MaxFixRounds: 2,
				Deliverables: []Deliverable{{ID: "patch", Path: "changes.patch", Kind: "code"}},
				Acceptance:   []Acceptance{{ID: "check", Check: CheckManual, Text: "build passes"}},
			},
			{
				ID: "verify", Title: "Verify", Owner: "role_qa_verify_conservative_v1",
				Task: "Verify the change", DependsOn: []string{"implement"}, MaxFixRounds: 2,
				Acceptance: []Acceptance{{ID: "check", Check: CheckManual, Text: "acceptance passes"}},
			},
			{
				ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1",
				Task: "Write the decision", DependsOn: []string{"verify"}, MaxFixRounds: 2,
				Acceptance: []Acceptance{{ID: "check", Check: CheckManual, Text: "decision written"}},
			},
		},
	}
}

func TestPlanRejectsMissingDependencyAndCycle(t *testing.T) {
	missing := validPlan()
	missing.Steps[1].DependsOn = []string{"nope"}
	if err := ValidatePlan(missing); err == nil {
		t.Fatal("accepted a missing dependency")
	}
	cycle := validPlan()
	cycle.Steps[0].DependsOn = []string{"close"}
	if err := ValidatePlan(cycle); err == nil {
		t.Fatal("accepted a dependency cycle")
	}
}

func TestPlanRejectsUnknownFutureVersion(t *testing.T) {
	plan := validPlan()
	plan.Steps[0].OwnerVersion = 99
	if err := ValidatePlan(plan); err == nil {
		t.Fatal("accepted a template version that does not exist")
	}
}

func TestPlanPlaybookFollowsDependencies(t *testing.T) {
	plan := validPlan()
	plan.Status = PlanConfirmed
	playbook, err := PlanPlaybook(plan)
	if err != nil {
		t.Fatal(err)
	}
	if playbook.Steps[0].PlanStep != "implement" || playbook.Steps[1].PlanStep != "verify" || playbook.Steps[2].PlanStep != "close" {
		t.Fatalf("plan steps were not carried into the playbook: %+v", playbook.Steps)
	}
	var order []string
	for _, step := range playbook.Steps {
		order = append(order, step.RoleID)
	}
	want := []string{
		"role_engineering_implement_neutral_v1",
		"role_qa_verify_conservative_v1",
		"role_writer_close_neutral_v1",
	}
	if strings.Join(order, ",") != strings.Join(want, ",") {
		t.Fatalf("order = %v, want %v", order, want)
	}
}

func TestDraftPlanFromPlaybookKeepsOrder(t *testing.T) {
	playbook := Playbook{Mode: PlaybookSerial, Steps: []PlaybookStep{
		{RoleID: "role_engineering_implement_neutral_v1", Phase: PhaseReview, Assignment: "Implement"},
		{RoleID: "role_qa_verify_conservative_v1", Phase: PhaseReview, Assignment: "Verify"},
		{RoleID: "role_writer_close_neutral_v1", Phase: PhaseClose, Assignment: "Close"},
	}}
	plan := DraftPlanFromPlaybook("Review", playbook)
	if err := ValidatePlan(plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Steps) != 3 || plan.Steps[1].DependsOn[0] != plan.Steps[0].ID {
		t.Fatalf("plan = %+v", plan)
	}
}

func TestParsePlanProposalRejectsInvalidJSON(t *testing.T) {
	if _, err := ParsePlanProposal("no plan here"); err == nil {
		t.Fatal("accepted a missing plan block")
	}
	if _, err := ParsePlanProposal("```json\n{not json}\n```"); err == nil {
		t.Fatal("accepted invalid JSON")
	}
}

func TestParsePlanProposalKeepsEmptyCommandAsManual(t *testing.T) {
	proposal, err := ParsePlanProposal("```json\n" + `{"title":"Check","steps":[{"id":"step-2","title":"Review","owner":"role_engineering_review_contrarian_v1","task":"Review","acceptance":[{"id":"check","check":"manual","text":"reviewed","command":""}]}]}` + "\n```")
	if err != nil {
		t.Fatal(err)
	}
	check := proposal.Steps[0].Acceptance[0]
	if check.Check != CheckManual || check.Text != "reviewed" || check.Command != "" {
		t.Fatalf("empty command was not dropped: %+v", check)
	}
}

func TestParsePlanProposalAcceptsUnfencedObject(t *testing.T) {
	reply := "Plan follows.\n" + `{"title":"Check","steps":[{"id":"step-1","title":"Draft","phase":"draft","capabilities":["diverge"],"task":"Draft"}]}` + "\nEnd."
	proposal, err := ParsePlanProposal(reply)
	if err != nil {
		t.Fatal(err)
	}
	if proposal.Title != "Check" || len(proposal.Steps) != 1 || proposal.Steps[0].ID != "step-1" {
		t.Fatalf("unfenced plan = %+v", proposal)
	}
}

func TestPlanFromProposalAcceptsMixedCheckWithoutCommand(t *testing.T) {
	proposal, err := ParsePlanProposal("```json\n" + `{"title":"Check","steps":[{"id":"step-1","title":"Draft","owner":"role_product_draft_neutral_v1","task":"Draft","acceptance":[{"id":"a","check":"manual","text":"drafted"}]},{"id":"step-2","title":"Close","owner":"role_writer_close_neutral_v1","task":"Close","dependsOn":["step-1"],"acceptance":[{"id":"b","check":"command","text":"closed"}]}]}` + "\n```")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := PlanFromProposal(proposal)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Steps[1].Acceptance[0].Check != CheckManual || plan.Steps[1].Acceptance[0].Text != "closed" {
		t.Fatalf("empty command was not converted: %+v", plan.Steps[1].Acceptance)
	}
}

func TestPlanFromProposalUsesStableRolesAndRejectsUnknownOwner(t *testing.T) {
	proposal := PlanProposal{Title: "Release", Reviewer: "role_risk_gate_guardrail_v1", Steps: []PlanProposalStep{
		{ID: "draft", Title: "Draft", Owner: "role_product_draft_neutral_v1", Task: "Draft"},
		{ID: "review", Title: "Review", Owner: "role_engineering_review_contrarian_v1", Task: "Review", DependsOn: []string{"draft"}},
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close", DependsOn: []string{"review"}},
	}}
	plan, err := PlanFromProposal(proposal)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Steps[0].OwnerVersion != 1 || plan.Steps[0].Prompt == "" || plan.Steps[0].Acceptance == nil {
		t.Fatalf("proposal did not capture the template contract: %+v", plan.Steps[0])
	}
	proposal.Steps[1].Owner = "role_missing"
	if _, err := PlanFromProposal(proposal); err == nil {
		t.Fatal("accepted an unknown owner")
	}
}

func TestPlanFromProposalMatchesDynamicRoleTags(t *testing.T) {
	proposal := PlanProposal{
		Title: "Dynamic",
		DynamicRoles: []DynamicRole{
			{ID: "role_security_review_v1", Name: "Security review", Phase: PhaseReview, Norms: "Check security.", Caps: []string{CapVerify}, Modes: []string{ModeSerial}},
		},
		Steps: []PlanProposalStep{
			{ID: "review", Title: "Review", Phase: PhaseReview, Capabilities: []string{CapVerify}, Task: "Review", Acceptance: []Acceptance{{ID: "a", Check: CheckManual, Text: "reviewed"}}},
			{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close", DependsOn: []string{"review"}, Acceptance: []Acceptance{{ID: "b", Check: CheckManual, Text: "closed"}}},
		},
	}
	plan, err := PlanFromProposal(proposal)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Steps[0].Owner != "role_security_review_v1" || plan.Steps[0].Dynamic == nil {
		t.Fatalf("dynamic role was not matched: %+v", plan.Steps[0])
	}
	if len(plan.DynamicRoles) != 1 {
		t.Fatalf("dynamic role was not saved with the plan: %+v", plan.DynamicRoles)
	}
	plan.Status = PlanConfirmed
	playbook, err := PlanPlaybook(plan)
	if err != nil {
		t.Fatal(err)
	}
	if playbook.Steps[0].RoleID != "role_security_review_v1" {
		t.Fatalf("playbook lost the dynamic role: %+v", playbook.Steps[0])
	}
}

func TestQualityGateRejectsDanglingEvidenceReference(t *testing.T) {
	plan := validPlan()
	plan.Results = []PlanResult{
		{StepID: "implement", Status: StepPassed, Text: "pass: done"},
		{StepID: "verify", Status: StepPassed, Text: "pass: checked\nEvidence: implement, missing"},
		{StepID: "close", Status: StepPassed, Text: "Decision: ship\nEvidence: verify"},
	}
	gate := RunQualityGate(plan)
	if gate.Passed || len(gate.Failures) != 1 || gate.Failures[0].Field != "reference" {
		t.Fatalf("dangling evidence reference = %+v", gate)
	}
}

func TestQualityGateRejectsConflictsWithOneSidedEvidence(t *testing.T) {
	plan := validPlan()
	plan.Results = []PlanResult{
		{StepID: "implement", Status: StepPassed, Text: "pass: done"},
		{StepID: "verify", Status: StepPassed, Text: "pass: checked"},
		{StepID: "close", Status: StepPassed, Text: "closed"},
	}
	plan.Board = &Blackboard{Conflicts: []BlackboardConflict{{
		Text: "local index", Status: ConflictOpen,
		Positions: []ConflictPosition{{Instance: "a", Claim: "faster", Evidence: "bench.md"}},
	}}}
	gate := RunQualityGate(plan)
	if gate.Passed || len(gate.Failures) == 0 || gate.Failures[0].Field != "conflict" {
		t.Fatalf("one-sided conflict = %+v", gate)
	}
	plan.Board.Conflicts[0].Positions = append(plan.Board.Conflicts[0].Positions,
		ConflictPosition{Instance: "b", Claim: "misses deletes", Evidence: "repro.sh"})
	if gate := RunQualityGate(plan); !gate.Passed {
		t.Fatalf("two-sided conflict = %+v", gate)
	}
	plan.Board.Conflicts[0].Positions = plan.Board.Conflicts[0].Positions[:1]
	plan.Board.Conflicts[0].Status = ConflictResolved
	if gate := RunQualityGate(plan); !gate.Passed {
		t.Fatalf("resolved conflict = %+v", gate)
	}
}

func TestQualityGateRejectsForbiddenSelfVerification(t *testing.T) {
	plan := validPlan()
	plan.Steps[1].Kind = StepVerify
	plan.Steps[1].Owner = "role_qa_verify_conservative_v1"
	plan.Steps[0].Owner = "role_engineering_implement_neutral_v1"
	plan.Steps[1].Owner = "role_engineering_implement_neutral_v1"
	plan.Steps[1].Dynamic = &DynamicRole{ID: "role_qa_verify_conservative_v1", Name: "Verify", Phase: PhaseReview, Norms: "verify", Forbidden: []string{"不验收自己的实现"}}
	plan.Results = []PlanResult{
		{StepID: "implement", Status: StepPassed, Text: "pass: done"},
		{StepID: "verify", Status: StepPassed, Text: "pass: checked"},
		{StepID: "close", Status: StepPassed, Text: "closed"},
	}
	gate := RunQualityGate(plan)
	if gate.Passed || len(gate.Failures) == 0 || gate.Failures[0].Field != "forbidden" {
		t.Fatalf("forbidden self-verification = %+v", gate)
	}
}

func TestRepeatedEvidenceStopsRetry(t *testing.T) {
	if !repeatedEvidence("Fail: no proof\n", " fail: no proof ") {
		t.Fatal("whitespace-only retry was treated as new evidence")
	}
	if repeatedEvidence("Fail: no proof", "Fail: now includes build output") {
		t.Fatal("new evidence was treated as a repeat")
	}
}

func TestPlanFromProposalMatchesRoleTags(t *testing.T) {
	proposal := PlanProposal{Title: "Tagged", Steps: []PlanProposalStep{
		{ID: "draft", Title: "Draft", Phase: PhaseDraft, Capabilities: []string{CapDiverge}, Task: "Draft"},
		{ID: "review", Title: "Review", Phase: PhaseReview, Capabilities: []string{CapCritique}, Task: "Review", DependsOn: []string{"draft"}},
		{ID: "close", Title: "Close", Phase: PhaseClose, Capabilities: []string{CapSynthesize}, Task: "Close", DependsOn: []string{"review"}},
	}}
	plan, err := PlanFromProposal(proposal)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Steps[0].Owner != "role_product_draft_neutral_v1" || plan.Steps[1].Owner != "role_engineering_review_contrarian_v1" {
		t.Fatalf("tag match chose the wrong roles: %+v", plan.Steps)
	}
	if plan.Steps[0].Match == nil || plan.Steps[0].Match.Phase != PhaseDraft || plan.Steps[0].Match.Owner != plan.Steps[0].Owner ||
		!slices.Contains(plan.Steps[0].Match.Candidates, plan.Steps[0].Owner) {
		t.Fatalf("tag match trace = %+v", plan.Steps[0].Match)
	}
	proposal.Steps[0].Phase = PhaseGate
	proposal.Steps[0].Capabilities = []string{CapDiverge}
	if _, err := PlanFromProposal(proposal); err == nil {
		t.Fatal("accepted a step with no matching tags")
	}
}

func TestPlanFromProposalSupportsAnyCapabilityMatch(t *testing.T) {
	proposal := PlanProposal{Title: "Any", Steps: []PlanProposalStep{
		{ID: "review", Title: "Review", Phase: PhaseReview, Match: MatchAny,
			Capabilities: []string{CapCritique, CapVerify}, Task: "Review"},
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close", DependsOn: []string{"review"}},
	}}
	plan, err := PlanFromProposal(proposal)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Steps[0].Match == nil || plan.Steps[0].Match.Match != MatchAny || len(plan.Steps[0].Match.Candidates) < 2 {
		t.Fatalf("any-capability trace = %+v", plan.Steps[0].Match)
	}
}

func TestQualityFailuresPointAtSteps(t *testing.T) {
	plan := validPlan()
	plan.Results = []PlanResult{
		{StepID: "implement", Status: StepPassed, Text: "done"},
		{StepID: "verify", Status: StepPassed, Text: "looks fine"},
		{StepID: "close", Status: StepPassed, Text: "closed"},
	}
	gate := RunQualityGate(plan)
	if gate.Passed || len(gate.Failures) == 0 || gate.Failures[0].StepID != "verify" || gate.Failures[0].Field != "verdict" {
		t.Fatalf("quality failures = %+v", gate)
	}
	reopened := ReopenQualityFailures(plan)
	if reopened.Status != plan.Status {
		t.Fatalf("reopen changed passed evidence: %+v", reopened)
	}
}

func TestPlaybookBriefHonorsMaxInputAndForbidden(t *testing.T) {
	step := PlaybookStep{
		RoleID: "role_product_draft_neutral_v1", Phase: PhaseDraft, Prompt: strings.Repeat("p", 800),
		Assignment: "do it", Expects: []string{"goal"}, Forbidden: []string{"do not guess"}, MaxInput: 200,
	}
	work := &discussion{goal: strings.Repeat("g", 800)}
	brief, err := work.playbookBrief(step, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(brief, strings.Repeat("p", 800)) {
		t.Fatalf("maxInput truncated the role prompt instead of only its input: %q", brief)
	}
	step.MaxInput = 64 << 10
	brief, err = work.playbookBrief(step, "")
	if err != nil || !strings.Contains(brief, "do not guess") || !strings.Contains(brief, "Goal: ") {
		t.Fatalf("brief lost Forbidden or Goal: %q, %v", brief, err)
	}
}

func TestSeedRolePromptContractsAvoidDuplicateRules(t *testing.T) {
	for _, role := range seedRoles {
		for _, forbidden := range role.Forbidden {
			if strings.Contains(role.Norms, forbidden) {
				t.Fatalf("%s repeats forbidden rule %q inside norms", role.ID, forbidden)
			}
		}
		for _, limit := range role.Limits {
			if slices.Contains(role.Forbidden, limit) {
				t.Fatalf("%s repeats limit %q inside forbidden", role.ID, limit)
			}
		}
	}
}

func TestPlaybookBriefOmitsUndeclaredSections(t *testing.T) {
	step := PlaybookStep{
		RoleID: "role_product_draft_neutral_v1", Phase: PhaseDraft, Prompt: "draft",
		Assignment: "write it", Expects: []string{"goal"}, MaxInput: 64 << 10,
	}
	work := &discussion{goal: "ship it", board: "secret board"}
	brief, err := work.playbookBrief(step, "prior handoff")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(brief, "Goal: ship it") || strings.Contains(brief, "Upstream handoff") ||
		strings.Contains(brief, "Blackboard excerpt") || strings.Contains(brief, "Assignment:") {
		t.Fatalf("undeclared input leaked into the brief: %q", brief)
	}
	step.Expects = []string{"upstream"}
	if brief, err := work.playbookBrief(step, ""); err != nil || strings.Contains(brief, "Upstream handoff") {
		t.Fatalf("a first step must carry no empty handoff: %q, %v", brief, err)
	}
}

func TestPlaybookBriefCarriesStanceStrength(t *testing.T) {
	step := PlaybookStep{
		RoleID: "role_engineering_review_contrarian_v1", Phase: PhaseReview, Prompt: "review",
		Expects: []string{"goal"}, StanceStrength: StrengthStrong,
	}
	brief, err := (&discussion{goal: "ship"}).playbookBrief(step, "")
	if err != nil || !strings.Contains(brief, "Stance strength: strong") {
		t.Fatalf("stance strength missing from brief: %q, %v", brief, err)
	}
}

func TestPlaybookBriefAppliesWeightAsInputBudget(t *testing.T) {
	step := PlaybookStep{
		RoleID: "role_product_draft_neutral_v1", Phase: PhaseDraft, Prompt: strings.Repeat("p", 2000),
		Expects: []string{"goal"}, MaxInput: 4000, InputShare: 0.5,
	}
	brief, err := (&discussion{goal: strings.Repeat("g", 2000)}).playbookBrief(step, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(brief, strings.Repeat("p", 2000)) {
		t.Fatalf("weighted budget truncated the role prompt: %d bytes", len(brief))
	}
}

func TestStructuredOutputRequiresDeclaredFields(t *testing.T) {
	step := PlanStep{Owner: "role_qa_verify_conservative_v1", Dynamic: &DynamicRole{
		ID: "role_custom_verify_v1", Name: "Verify", Phase: PhaseReview, Norms: "n", Output: []string{"verdict", "findings"},
	}}
	if _, err := StructuredOutput(step, "looks fine"); err == nil {
		t.Fatal("accepted free text for a declared JSON contract")
	}
	if _, err := StructuredOutput(step, `{"verdict":"pass"}`); err == nil {
		t.Fatal("accepted a JSON object missing findings")
	}
	fields, err := StructuredOutput(step, "```json\n{\"verdict\":\"pass\",\"findings\":\"checked\"}\n```")
	if err != nil || len(fields) != 2 {
		t.Fatalf("structured output = %+v, %v", fields, err)
	}
}

func TestStructuredOutputChecksDeclaredTypes(t *testing.T) {
	schema := `{"properties":{"findings":{"type":"array","items":{"type":"object","properties":{"claim":{"type":"string"},"evidence":{"type":"string"}},"required":["claim","evidence"]}},"verdict":{"type":"string"}},"required":["findings","verdict"]}`
	step := PlanStep{Owner: "role_custom_verify_v1", Dynamic: &DynamicRole{
		ID: "role_custom_verify_v1", Name: "Verify", Phase: PhaseReview, Norms: "n",
		Output: []string{"verdict", "findings"}, OutputFormat: "json", OutputSchema: schema,
	}}
	if _, err := StructuredOutput(step, `{"verdict":"pass","findings":"checked"}`); err == nil {
		t.Fatal("accepted a string where the schema requires findings items")
	}
	if _, err := StructuredOutput(step, `{"verdict":"pass","findings":[{"claim":"x"}]}`); err == nil {
		t.Fatal("accepted an item without its required evidence")
	}
	if _, err := StructuredOutput(step, `{"verdict":"pass","findings":[{"claim":"x","evidence":"y"}]}`); err != nil {
		t.Fatalf("valid schema output was rejected: %v", err)
	}
}

func TestPlanRejectsMissingRequiredInput(t *testing.T) {
	t.Cleanup(func() { SetInstalledRoles(nil) })
	SetInstalledRoles([]Role{{
		ID: "role_security_gate_v1", Name: "Security gate", Version: 1, Status: RoleActive,
		Phase: PhaseGate, Capabilities: []string{CapVerify}, Modes: []string{ModeSerial},
		Norms: "Check it.", Requires: []string{"evidence"},
	}})
	proposal := PlanProposal{Title: "Gate", Steps: []PlanProposalStep{
		{ID: "gate", Title: "Gate", Owner: "role_security_gate_v1", Task: "Review"},
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close", DependsOn: []string{"gate"}},
	}}
	if _, err := PlanFromProposal(proposal); err == nil || !strings.Contains(err.Error(), "evidence") {
		t.Fatalf("a plan with an unsatisfied required input was accepted: %v", err)
	}
}

func TestStructuredOutputFailsTheStep(t *testing.T) {
	lib, err := ProjectLibrary(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dynamic := &DynamicRole{
		ID: "role_custom_verify_v1", Name: "Verify", Phase: PhaseReview, Norms: "Check it.",
		Caps: []string{CapVerify}, Modes: []string{ModeSerial}, Output: []string{"verdict", "findings"},
	}
	group, err := lib.Create("Structured", []Participant{
		{ID: dynamic.ID, Name: "Verify", Provider: "local"},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	})
	if err != nil {
		t.Fatal(err)
	}
	room, err := lib.OpenRoom(group, []Member{
		{ID: dynamic.ID, Name: "Verify", Enabled: true, Adapter: answer("looks fine")},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: answer("closed")},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	plan := Plan{ID: "structured", Title: "Structured", Status: PlanDraft, Steps: []PlanStep{
		{ID: "verify", Title: "Verify", Owner: dynamic.ID, Dynamic: dynamic, Task: "Verify", Kind: StepVerify,
			Acceptance: []Acceptance{{ID: "a", Check: CheckManual, Text: "verified"}}},
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close", DependsOn: []string{"verify"},
			Acceptance: []Acceptance{{ID: "b", Check: CheckManual, Text: "closed"}}},
	}}
	if _, err := room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := room.ConfirmPlan(); err != nil {
		t.Fatal(err)
	}
	if _, err := room.StartConfirmedPlan(); err != nil {
		t.Fatal(err)
	}
	if err := room.Discuss("Structured", "Run", ""); err != nil {
		t.Fatal(err)
	}
	failed := awaitRoom(t, room, func(snapshot Snapshot) bool {
		return !snapshot.Busy && snapshot.Plan != nil && snapshot.Plan.Status == PlanPaused
	})
	if result := planResult(*failed.Plan, "verify"); result == nil || result.Status != StepFailed || !strings.Contains(result.Text, "looks fine") {
		t.Fatalf("free-text output was not rejected: %+v", failed.Plan.Results)
	}
}

func TestPlanReflectionSuggestsFailedRoleVersion(t *testing.T) {
	plan := validPlan()
	plan.Status = PlanFailed
	plan.Results = []PlanResult{
		{StepID: "implement", Status: StepPassed, Text: "done"},
		{StepID: "verify", Status: StepFailed, Text: "fail"},
	}
	suggestions := PlanReflectionSuggestions(plan)
	if len(suggestions) != 1 || suggestions[0].RoleID != "role_qa_verify_conservative_v1" || suggestions[0].Version != 1 {
		t.Fatalf("reflection suggestions = %+v", suggestions)
	}
}

func TestDecisionEvidenceRecordsCitedSteps(t *testing.T) {
	plan := validPlan()
	plan.RecordDecision(plan.Steps[2], Role{ID: "role_writer_close_neutral_v1"}, 1, "Decision: ship. Evidence: verify and implement passed.")
	if len(plan.DecisionOps) != 1 || len(plan.DecisionOps[0].Evidence) != 2 ||
		plan.DecisionOps[0].Evidence[0] != "implement" || plan.DecisionOps[0].Evidence[1] != "verify" {
		t.Fatalf("decision evidence = %+v", plan.DecisionOps)
	}
}

func TestCompletedPlanSuggestsRetriedTemplate(t *testing.T) {
	plan := validPlan()
	plan.Status = PlanDone
	plan.Steps[0].Fixes = 1
	for _, step := range plan.Steps {
		plan.Results = append(plan.Results, PlanResult{StepID: step.ID, Status: StepPassed, Text: "passed"})
	}
	suggestions := PlanReflectionSuggestions(plan)
	if len(suggestions) != 1 || suggestions[0].RoleID != plan.Steps[0].Owner {
		t.Fatalf("completed plan suggestions = %+v", suggestions)
	}
}

func TestCanaryVersionIsStablePerMeeting(t *testing.T) {
	first := CanaryVersion(1, 2, 25, "meeting-1", "role_qa_verify_conservative_v1")
	second := CanaryVersion(1, 2, 25, "meeting-1", "role_qa_verify_conservative_v1")
	if first != second {
		t.Fatalf("canary switched versions for one meeting: %d then %d", first, second)
	}
	if CanaryVersion(1, 2, 0, "meeting-1", "role") != 1 || CanaryVersion(1, 2, 100, "meeting-1", "role") != 2 {
		t.Fatal("canary bounds were not respected")
	}
	seen := map[int]bool{}
	for index := 0; index < 200; index++ {
		seen[CanaryVersion(1, 2, 25, fmt.Sprintf("meeting-%d", index), "role")] = true
	}
	if !seen[1] || !seen[2] {
		t.Fatalf("canary did not split meetings: %v", seen)
	}
}

func TestStepVersionUsesCanaryPercent(t *testing.T) {
	step := PlanStep{Owner: "role_qa_verify_conservative_v1", OwnerVersion: 1, CanaryPercent: 100}
	if got := StepVersion(step, "meeting"); got != 1 {
		t.Fatalf("without a target version, canary must stay at 1, got %d", got)
	}
	step.Canary, step.CanaryPercent = 2, 100
	if got := StepVersion(step, "meeting"); got != 2 {
		t.Fatalf("a 100%% canary must switch to the target version, got %d", got)
	}
	step.CanaryPercent = 0
	if got := StepVersion(step, "meeting"); got != 1 {
		t.Fatalf("a zero percent canary must stay stable, got %d", got)
	}
}

func TestCanaryPlaybookUsesTrialPromptSnapshot(t *testing.T) {
	plan := validPlan()
	plan.Status = PlanConfirmed
	plan.Steps[0].OwnerVersion = 1
	plan.Steps[0].Prompt = "stable prompt"
	plan.Steps[0].Canary = 2
	plan.Steps[0].CanaryPercent = 100
	plan.Steps[0].CanaryStable = 1
	plan.Steps[0].CanaryPrompt = "trial prompt"
	playbook, err := PlanPlaybook(plan)
	if err != nil {
		t.Fatal(err)
	}
	step := playbook.Steps[0]
	if step.Version != 2 || StepPrompt(step) != "trial prompt" {
		t.Fatalf("canary playbook = %+v, prompt = %q", step, StepPrompt(step))
	}
	reopened := plan
	reopened.Steps = append([]PlanStep(nil), plan.Steps...)
	reopened = RollbackCanaryStep(reopened, plan.Steps[0].ID)
	rolledBack, err := PlanPlaybook(reopened)
	if err != nil {
		t.Fatal(err)
	}
	if rolledBack.Steps[0].Version != 1 || StepPrompt(rolledBack.Steps[0]) != "stable prompt" {
		t.Fatalf("rollback kept the trial prompt: %+v", rolledBack.Steps[0])
	}
}

func TestEvidencePointsAtStepMessageAndFiles(t *testing.T) {
	plan := validPlan()
	plan.Results = []PlanResult{{StepID: "implement", Status: StepPassed, Text: "done"}}
	snapshot := Snapshot{
		Plan: &plan,
		Messages: []Message{{ID: "msg-1", Role: "assistant", Task: &Task{
			RoleID: "role_engineering_implement_neutral_v1", PlaybookPhase: PhaseReview, Status: Completed,
			Tools: []ToolRecord{{ID: "tool"}},
		}}},
	}
	rows := BuildEvidence(snapshot)
	if len(rows) != len(plan.Steps) {
		t.Fatalf("rows = %+v", rows)
	}
	first := rows[0]
	if first.StepID != "implement" || first.MessageID != "msg-1" || len(first.Tools) != 1 || first.Files[0].ID != "patch" {
		t.Fatalf("evidence = %+v", first)
	}
}

func TestEvidenceMatchesPlanStepBeforeRole(t *testing.T) {
	plan := Plan{
		ID: "plan", Title: "Same owner twice", Status: PlanDraft,
		Steps: []PlanStep{
			{ID: "draft", Title: "Draft", Owner: "role_product_draft_neutral_v1", Task: "Draft"},
			{ID: "close", Title: "Close", Owner: "role_product_draft_neutral_v1", Task: "Close"},
		},
	}
	snapshot := Snapshot{
		Plan: &plan,
		Messages: []Message{
			{ID: "first", Task: &Task{RoleID: "role_product_draft_neutral_v1", PlanStep: "draft", PlaybookPhase: PhaseDraft, Status: Completed, Tools: []ToolRecord{{ID: "tool-first"}}}},
			{ID: "second", Task: &Task{RoleID: "role_product_draft_neutral_v1", PlanStep: "close", PlaybookPhase: PhaseDraft, Status: Completed, Tools: []ToolRecord{{ID: "tool-second"}}}},
		},
	}
	rows := BuildEvidence(snapshot)
	if len(rows) != 2 || rows[0].MessageID != "first" || rows[1].MessageID != "second" || rows[0].Tools[0].ID != "tool-first" || rows[1].Tools[0].ID != "tool-second" {
		t.Fatalf("evidence did not follow plan steps: %+v", rows)
	}
}

func TestEvidenceKeepsEveryStepMessage(t *testing.T) {
	plan := Plan{ID: "plan", Title: "Evidence", Status: PlanDraft, Steps: []PlanStep{
		{ID: "a", Title: "A", Owner: "role_product_draft_neutral_v1", Task: "A"},
		{ID: "b", Title: "B", Owner: "role_research_analyze_neutral_v1", Task: "B"},
		{ID: "c", Title: "C", Owner: "role_writer_close_neutral_v1", Task: "C"},
	}}
	snapshot := Snapshot{Plan: &plan, Messages: []Message{
		{ID: "m1", Task: &Task{PlanStep: "a", PlaybookPhase: PhaseDraft, Status: Completed}},
		{ID: "m2", Task: &Task{PlanStep: "b", PlaybookPhase: PhaseAnalyze, Status: Completed}},
		{ID: "m3", Task: &Task{PlanStep: "c", PlaybookPhase: PhaseClose, Status: Completed}},
	}}
	rows := BuildEvidence(snapshot)
	if len(rows) != 3 || rows[0].MessageID != "m1" || rows[1].MessageID != "m2" || rows[2].MessageID != "m3" {
		t.Fatalf("evidence rows = %+v", rows)
	}
}

func TestEvidenceKeepsEveryAttempt(t *testing.T) {
	plan := Plan{ID: "plan", Title: "Retry evidence", Status: PlanPaused, Steps: []PlanStep{
		{ID: "draft", Title: "Draft", Owner: "role_product_draft_neutral_v1", Task: "Draft", Deliverables: []Deliverable{{ID: "patch", Path: "report.md"}}},
	}}
	plan.Results = []PlanResult{{
		StepID: "draft", Status: StepFailed, Text: "second attempt failed",
		Attempts: []PlanAttempt{
			{StepID: "draft", MessageID: "first", Status: StepFailed, Text: "first attempt", Gate: "step:paused"},
			{StepID: "draft", MessageID: "second", Status: StepFailed, Text: "second attempt", Gate: "quality:failed"},
		},
	}}
	rows := BuildEvidence(Snapshot{Plan: &plan, Messages: []Message{
		{ID: "first", Task: &Task{PlanStep: "draft", PlaybookPhase: PhaseDraft, Status: Completed, Input: "first input", Tools: []ToolRecord{{ID: "one"}}}},
		{ID: "second", Task: &Task{PlanStep: "draft", PlaybookPhase: PhaseDraft, Status: Completed, Input: "second input", Tools: []ToolRecord{{ID: "two"}}}},
	}})
	if len(rows) != 2 || rows[0].MessageID != "first" || rows[1].MessageID != "second" {
		t.Fatalf("attempt rows = %+v", rows)
	}
	if rows[0].Input != "first input" || rows[1].Input != "second input" || rows[0].Attempt != 1 || rows[1].Attempt != 2 {
		t.Fatalf("attempt inputs = %+v", rows)
	}
	if len(rows[0].Tools) != 1 || rows[0].Tools[0].ID != "one" || len(rows[1].Tools) != 1 || rows[1].Tools[0].ID != "two" {
		t.Fatalf("attempt tools = %+v", rows)
	}
}

func TestPlanAcceptanceFailureStopsAfterFixRounds(t *testing.T) {
	lib, err := ProjectLibrary(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	group, err := lib.Create("Acceptance", []Participant{
		{ID: "role_engineering_implement_neutral_v1", Name: "Implement", Provider: "local"},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var implementCalls, closeCalls atomic.Int32
	room, err := lib.OpenRoom(group, []Member{
		{ID: "role_engineering_implement_neutral_v1", Name: "Implement", Enabled: true, Adapter: AdapterFunc(func(_ context.Context, _ []Message) (Message, error) {
			implementCalls.Add(1)
			return Message{Text: "implemented"}, nil
		})},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: AdapterFunc(func(_ context.Context, _ []Message) (Message, error) {
			closeCalls.Add(1)
			return Message{Text: "closed"}, nil
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	plan := Plan{ID: "plan", Title: "Acceptance", Status: PlanDraft, Steps: []PlanStep{
		{
			ID: "implement", Title: "Implement", Owner: "role_engineering_implement_neutral_v1", Task: "Implement it",
			MaxFixRounds: 1, Acceptance: []Acceptance{{ID: "fail", Check: CheckCommand, Command: "false"}},
		},
		{
			ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close it",
			DependsOn: []string{"implement"}, Acceptance: []Acceptance{{ID: "manual", Check: CheckManual, Text: "closed"}},
		},
	}}
	if _, err := room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := room.ConfirmPlan(); err != nil {
		t.Fatal(err)
	}
	if _, err := room.StartConfirmedPlan(); err != nil {
		t.Fatal(err)
	}
	if err := room.Discuss("Acceptance", "Run the plan", ""); err != nil {
		t.Fatal(err)
	}
	snapshot := awaitRoom(t, room, func(snapshot Snapshot) bool {
		return !snapshot.Busy && snapshot.Plan != nil && snapshot.Plan.Status == PlanPaused
	})
	if implementCalls.Load() != 2 || closeCalls.Load() != 0 {
		t.Fatalf("calls = implement %d close %d", implementCalls.Load(), closeCalls.Load())
	}
	if len(snapshot.Plan.Results) != 1 || snapshot.Plan.Results[0].StepID != "implement" || snapshot.Plan.Results[0].Status != StepFailed {
		t.Fatalf("plan results = %+v", snapshot.Plan.Results)
	}
	if snapshot.Plan.Steps[0].Fixes != 1 {
		t.Fatalf("fix rounds = %+v", snapshot.Plan.Steps[0])
	}
	reopened, err := room.ReopenFailedPlan()
	if err != nil || reopened.Plan == nil || reopened.Plan.Status != PlanDraft {
		t.Fatalf("paused plan could not be reopened: %+v, %v", reopened.Plan, err)
	}
	if snapshot.Error == "" {
		t.Fatal("failed plan did not report an error")
	}
	reopened, err = room.SetPlan(Plan{ID: "plan", Title: "Acceptance retry", Status: PlanDraft, Steps: []PlanStep{
		{
			ID: "implement", Title: "Implement", Owner: "role_engineering_implement_neutral_v1", Task: "Implement it",
			MaxFixRounds: 1, Acceptance: []Acceptance{{ID: "ok", Check: CheckCommand, Command: "true"}},
		},
		{
			ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close it",
			DependsOn: []string{"implement"}, Acceptance: []Acceptance{{ID: "manual", Check: CheckManual, Text: "closed"}},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if reopened.Plan == nil || len(reopened.Plan.Steps) != 2 || reopened.Plan.Steps[0].Acceptance[0].Command != "true" {
		t.Fatalf("reopened plan did not keep the revised steps: %+v", reopened.Plan)
	}
	implementCalls.Store(0)
	closeCalls.Store(0)
	if _, err := room.ConfirmPlan(); err != nil {
		t.Fatal(err)
	}
	if _, err := room.StartConfirmedPlan(); err != nil {
		t.Fatal(err)
	}
	if err := room.Discuss("Acceptance", "Run the revised plan", ""); err != nil {
		t.Fatal(err)
	}
	done := awaitRoom(t, room, func(snapshot Snapshot) bool {
		return !snapshot.Busy && snapshot.Plan != nil && snapshot.Plan.Status == PlanDone
	})
	if implementCalls.Load() != 1 || closeCalls.Load() != 1 {
		t.Fatalf("rerun calls = implement %d close %d", implementCalls.Load(), closeCalls.Load())
	}
	if done.Plan.Results[0].Status != StepPassed || done.Plan.Results[1].Status != StepPassed {
		t.Fatalf("rerun results = %+v", done.Plan.Results)
	}
}

func TestPlaybookPersistsEveryStepTask(t *testing.T) {
	lib, err := ProjectLibrary(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	group, err := lib.Create("Evidence", []Participant{
		{ID: "role_product_draft_neutral_v1", Name: "Draft", Provider: "local"},
		{ID: "role_research_analyze_neutral_v1", Name: "Research", Provider: "local"},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	})
	if err != nil {
		t.Fatal(err)
	}
	room, err := lib.OpenRoom(group, []Member{
		{ID: "role_product_draft_neutral_v1", Name: "Draft", Enabled: true, Adapter: answer("draft")},
		{ID: "role_research_analyze_neutral_v1", Name: "Research", Enabled: true, Adapter: answer("research")},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: answer("close")},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	if err := room.DiscussPlaybook("Evidence", "Run", "", Playbook{Mode: PlaybookSerial, Steps: []PlaybookStep{
		{RoleID: "role_product_draft_neutral_v1", Phase: PhaseDraft, Prompt: "d", Assignment: "A"},
		{RoleID: "role_research_analyze_neutral_v1", Phase: PhaseAnalyze, Prompt: "r", Assignment: "B"},
		{RoleID: "role_writer_close_neutral_v1", Phase: PhaseClose, Prompt: "c", Assignment: "C"},
	}}); err != nil {
		t.Fatal(err)
	}
	snapshot := awaitRoom(t, room, func(snapshot Snapshot) bool { return !snapshot.Busy })
	seen := map[string]bool{}
	for _, message := range snapshot.Messages {
		if message.Task != nil && message.Task.RoleID != "" {
			seen[message.Task.RoleID] = true
		}
	}
	if !seen["role_product_draft_neutral_v1"] || !seen["role_research_analyze_neutral_v1"] || !seen["role_writer_close_neutral_v1"] {
		t.Fatalf("missing persisted step tasks: %+v", seen)
	}
}

func TestQualityGateRejectsMissingEvidence(t *testing.T) {
	plan := validPlan()
	plan.Results = []PlanResult{{StepID: "implement", Status: StepPassed}}
	gate := RunQualityGate(plan)
	if gate.Passed || len(gate.Errors) < 2 {
		t.Fatalf("gate = %+v", gate)
	}
	plan.Results = []PlanResult{
		{StepID: "implement", Status: StepPassed, Text: "done"},
		{StepID: "verify", Status: StepPassed, Text: "pass: checked"},
		{StepID: "close", Status: StepPassed, Text: "closed"},
	}
	if gate := RunQualityGate(plan); !gate.Passed {
		t.Fatalf("gate = %+v", gate)
	}
}

func TestQualityGateRequiresVerificationVerdict(t *testing.T) {
	plan := validPlan()
	plan.Results = []PlanResult{
		{StepID: "implement", Status: StepPassed, Text: "done"},
		{StepID: "verify", Status: StepPassed, Text: "looks fine"},
		{StepID: "close", Status: StepPassed, Text: "closed"},
	}
	if gate := RunQualityGate(plan); gate.Passed {
		t.Fatalf("gate accepted a verification without a verdict: %+v", gate)
	}
	plan.Results[1].Text = "pass: checked"
	if gate := RunQualityGate(plan); !gate.Passed {
		t.Fatalf("gate = %+v", gate)
	}
}

func TestReviewGateRequiresExplicitPass(t *testing.T) {
	plan := validPlan()
	plan.Reviewer = "role_risk_gate_guardrail_v1"
	for _, text := range []string{"looks fine", "未发现问题", ""} {
		plan.Review = ReviewGate{Reviewer: plan.Reviewer, Text: text}
		if gate := RunQualityGate(plan); gate.Passed {
			t.Fatalf("accepted a vague review %q: %+v", text, gate)
		}
	}
	plan.Review = ReviewGate{Reviewer: plan.Reviewer, Passed: true, Text: "pass: all checks have evidence",
		Scores: map[string]float64{"completeness": 4, "evidence": 4, "executability": 4}}
	plan.Results = []PlanResult{
		{StepID: "implement", Status: StepPassed, Text: "done"},
		{StepID: "verify", Status: StepPassed, Text: "pass: checked"},
		{StepID: "close", Status: StepPassed, Text: "closed"},
	}
	if gate := RunQualityGate(plan); !gate.Passed {
		t.Fatalf("gate rejected an explicit review pass: %+v", gate)
	}
}

func TestReviewGateRejectsLowRubricScore(t *testing.T) {
	plan := validPlan()
	plan.Reviewer = "role_risk_gate_guardrail_v1"
	plan.Review = ReviewGate{
		Reviewer: plan.Reviewer, Passed: true, Text: "pass: checked",
		Scores: map[string]float64{"completeness": 4, "evidence": 2, "executability": 4},
	}
	plan.Results = []PlanResult{
		{StepID: "implement", Status: StepPassed, Text: "done"},
		{StepID: "verify", Status: StepPassed, Text: "pass: checked"},
		{StepID: "close", Status: StepPassed, Text: "closed"},
	}
	if gate := RunQualityGate(plan); gate.Passed {
		t.Fatalf("gate accepted a low review score: %+v", gate)
	}
}

func TestReviewGateValidation(t *testing.T) {
	plan := validPlan()
	plan.Reviewer = "role_engineering_implement_neutral_v1"
	if err := ValidatePlan(plan); err == nil {
		t.Fatal("accepted an implementer as the independent reviewer")
	}
	plan = validPlan()
	plan.Reviewer = plan.Steps[1].Owner
	if err := ValidatePlan(plan); err == nil {
		t.Fatal("accepted a reviewer that also owns a plan step")
	}
	plan = validPlan()
	plan.Reviewer = "role_risk_gate_guardrail_v1"
	plan.Steps[1].Kind = StepVerify
	if err := ValidatePlan(plan); err != nil {
		t.Fatalf("rejected a separate catalog reviewer alongside a verify step: %v", err)
	}
	if _, err := PlanPlaybookConfirmed(Plan{Status: PlanConfirmed, Reviewer: "role_missing", Steps: validPlan().Steps}); err == nil {
		t.Fatal("accepted an unknown reviewer")
	}
}

func TestDynamicReviewerPlanKeepsReviewStep(t *testing.T) {
	dynamic := &DynamicRole{
		ID: "role_dynamic_security_v1", Name: "Security", Phase: PhaseGate,
		Norms: "Check the evidence.", Caps: []string{CapVerify}, Modes: []string{ModeSerial},
	}
	plan := validPlan()
	plan.Reviewer = dynamic.ID
	plan.Steps[0].Owner = dynamic.ID
	plan.Steps[0].Dynamic = dynamic
	plan.Steps[0].Kind = StepVerify
	plan.Steps[0].Title = "Review"
	plan.Steps[0].Task = "Review"
	if err := ValidatePlan(plan); err != nil {
		t.Fatalf("rejected a valid dynamic reviewer: %v", err)
	}
}

func TestDynamicReviewerRunsBeforeClose(t *testing.T) {
	dynamic := &DynamicRole{
		ID: "role_dynamic_security_v1", Name: "Security", Phase: PhaseGate,
		Norms: "Check the evidence.", Caps: []string{CapVerify}, Modes: []string{ModeSerial},
	}
	plan := validPlan()
	plan.Reviewer = dynamic.ID
	plan.Steps[0].Owner = dynamic.ID
	plan.Steps[0].Dynamic = dynamic
	plan.Steps[0].Kind = StepVerify
	plan.Steps[0].Title = "Review"
	plan.Steps[0].Task = "Review"
	plan.Status = PlanConfirmed
	playbook, err := PlanPlaybook(plan)
	if err != nil {
		t.Fatal(err)
	}
	var review, closeSeen bool
	for _, step := range playbook.Steps {
		if step.Review {
			review = true
		}
		if step.RoleID == "role_writer_close_neutral_v1" {
			closeSeen = true
			if !review {
				t.Fatal("close ran before the dynamic review")
			}
		}
	}
	if !closeSeen {
		t.Fatal("close step missing")
	}
}

func TestReviewGateRunsBeforeClose(t *testing.T) {
	lib, err := ProjectLibrary(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	group, err := lib.Create("Review gate", []Participant{
		{ID: "role_engineering_implement_neutral_v1", Name: "Implement", Provider: "local"},
		{ID: "role_qa_verify_conservative_v1", Name: "Verify", Provider: "local"},
		{ID: "role_risk_gate_guardrail_v1", Name: "Risk", Provider: "local"},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	answer := func(name, text string) AdapterFunc {
		return func(context.Context, []Message) (Message, error) {
			order = append(order, name)
			return Message{Text: text}, nil
		}
	}
	room, err := lib.OpenRoom(group, []Member{
		{ID: "role_engineering_implement_neutral_v1", Name: "Implement", Enabled: true, Adapter: answer("implement", "implemented")},
		{ID: "role_qa_verify_conservative_v1", Name: "Verify", Enabled: true, Adapter: answer("verify", "pass: checked")},
		{ID: "role_risk_gate_guardrail_v1", Name: "Risk", Enabled: true, Adapter: answer("risk", "pass: evidence is complete\ncompleteness: 4\nevidence: 5\nexecutability: 4")},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: answer("close", "closed")},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	plan := validPlan()
	plan.Reviewer = "role_risk_gate_guardrail_v1"
	if _, err := room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := room.ConfirmPlan(); err != nil {
		t.Fatal(err)
	}
	if _, err := room.StartConfirmedPlan(); err != nil {
		t.Fatal(err)
	}
	if err := room.Discuss("Review gate", "Run", ""); err != nil {
		t.Fatal(err)
	}
	done := awaitRoom(t, room, func(snapshot Snapshot) bool {
		return !snapshot.Busy && snapshot.Plan != nil && snapshot.Plan.Status == PlanDone
	})
	if strings.Join(order, ",") != "implement,verify,risk,close" {
		t.Fatalf("step order = %v", order)
	}
	if done.Plan.Review.Reviewer != plan.Reviewer || !done.Plan.Review.Passed || done.Plan.Review.Text == "" {
		t.Fatalf("review gate was not saved: %+v", done.Plan.Review)
	}
	if done.Plan.Decision != "closed" || len(done.Plan.DecisionOps) != 1 || done.Plan.DecisionOps[0].RoleID != "role_writer_close_neutral_v1" || done.Plan.DecisionOps[0].Operation != DecisionClose {
		t.Fatalf("close decision was not recorded: %+v", done.Plan.DecisionOps)
	}
}

func TestReviewGateRejectsVagueReview(t *testing.T) {
	lib, err := ProjectLibrary(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	group, err := lib.Create("Review reject", []Participant{
		{ID: "role_engineering_implement_neutral_v1", Name: "Implement", Provider: "local"},
		{ID: "role_qa_verify_conservative_v1", Name: "Verify", Provider: "local"},
		{ID: "role_risk_gate_guardrail_v1", Name: "Risk", Provider: "local"},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	})
	if err != nil {
		t.Fatal(err)
	}
	closeCalls := 0
	room, err := lib.OpenRoom(group, []Member{
		{ID: "role_engineering_implement_neutral_v1", Name: "Implement", Enabled: true, Adapter: answer("implemented")},
		{ID: "role_qa_verify_conservative_v1", Name: "Verify", Enabled: true, Adapter: answer("pass: checked")},
		{ID: "role_risk_gate_guardrail_v1", Name: "Risk", Enabled: true, Adapter: answer("looks fine")},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: AdapterFunc(func(context.Context, []Message) (Message, error) {
			closeCalls++
			return Message{Text: "closed"}, nil
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	plan := validPlan()
	plan.Reviewer = "role_risk_gate_guardrail_v1"
	if _, err := room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := room.ConfirmPlan(); err != nil {
		t.Fatal(err)
	}
	if _, err := room.StartConfirmedPlan(); err != nil {
		t.Fatal(err)
	}
	if err := room.Discuss("Review reject", "Run", ""); err != nil {
		t.Fatal(err)
	}
	failed := awaitRoom(t, room, func(snapshot Snapshot) bool {
		return !snapshot.Busy && snapshot.Plan != nil && snapshot.Plan.Status == PlanFailed
	})
	if closeCalls != 0 {
		t.Fatal("close ran after a vague review")
	}
	if failed.Plan.Review.Passed || failed.Plan.Review.Text != "looks fine" || failed.Error == "" {
		t.Fatalf("vague review was not reported: review=%+v error=%q", failed.Plan.Review, failed.Error)
	}
}

func TestReviewGateStoresRubricScores(t *testing.T) {
	lib, err := ProjectLibrary(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	group, err := lib.Create("Review scores", []Participant{
		{ID: "role_engineering_implement_neutral_v1", Name: "Implement", Provider: "local"},
		{ID: "role_qa_verify_conservative_v1", Name: "Verify", Provider: "local"},
		{ID: "role_risk_gate_guardrail_v1", Name: "Risk", Provider: "local"},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	})
	if err != nil {
		t.Fatal(err)
	}
	room, err := lib.OpenRoom(group, []Member{
		{ID: "role_engineering_implement_neutral_v1", Name: "Implement", Enabled: true, Adapter: answer("implemented")},
		{ID: "role_qa_verify_conservative_v1", Name: "Verify", Enabled: true, Adapter: answer("pass: checked")},
		{ID: "role_risk_gate_guardrail_v1", Name: "Risk", Enabled: true, Adapter: answer("pass: checked\ncompleteness: 4\nevidence: 5\nexecutability: 4")},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: answer("closed")},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	plan := validPlan()
	plan.Reviewer = "role_risk_gate_guardrail_v1"
	if _, err := room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := room.ConfirmPlan(); err != nil {
		t.Fatal(err)
	}
	if _, err := room.StartConfirmedPlan(); err != nil {
		t.Fatal(err)
	}
	if err := room.Discuss("Review scores", "Run", ""); err != nil {
		t.Fatal(err)
	}
	done := awaitRoom(t, room, func(snapshot Snapshot) bool {
		return !snapshot.Busy && snapshot.Plan != nil && snapshot.Plan.Status == PlanDone
	})
	if done.Plan.Review.Scores["evidence"] != 5 || done.Plan.Review.Scores["completeness"] != 4 {
		t.Fatalf("review scores = %+v", done.Plan.Review.Scores)
	}
}

func TestRecordPlanResultRunsQualityGateAndStoresDecision(t *testing.T) {
	lib, err := ProjectLibrary(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	group, err := lib.Create("Record", []Participant{
		{ID: "role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	})
	if err != nil {
		t.Fatal(err)
	}
	room, err := lib.OpenRoom(group, []Member{{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: answer("closed")}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	plan := Plan{ID: "record", Title: "Record", Status: PlanDraft, Steps: []PlanStep{{
		ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", OwnerVersion: 1, Task: "Close",
		Acceptance: []Acceptance{{ID: "c", Check: CheckManual, Text: "closed"}},
	}}}
	if _, err := room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := room.ConfirmPlan(); err != nil {
		t.Fatal(err)
	}
	recorded, err := room.RecordPlanResult(PlanResult{StepID: "close", Status: StepPassed, Text: "closed"})
	if err != nil {
		t.Fatal(err)
	}
	if recorded.Plan == nil || recorded.Plan.Status != PlanDone || recorded.Plan.Quality == nil || !recorded.Plan.Quality.Passed {
		t.Fatalf("recorded plan did not run the quality gate: %+v", recorded.Plan)
	}
	if recorded.Plan.Decision != "closed" || len(recorded.Plan.DecisionOps) != 1 {
		t.Fatalf("recorded decision = %+v", recorded.Plan.DecisionOps)
	}
}

func TestTaskRecordsVersionAndInjectedInput(t *testing.T) {
	lib, err := ProjectLibrary(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	group, err := lib.Create("Trace", []Participant{
		{ID: "role_product_draft_neutral_v1", Name: "Draft", Provider: "local"},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	})
	if err != nil {
		t.Fatal(err)
	}
	room, err := lib.OpenRoom(group, []Member{
		{ID: "role_product_draft_neutral_v1", Name: "Draft", Enabled: true, Adapter: answer("drafted")},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: answer("closed")},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	plan := Plan{ID: "trace", Title: "Trace", Status: PlanDraft, Steps: []PlanStep{
		{ID: "draft", Title: "Draft", Owner: "role_product_draft_neutral_v1", OwnerVersion: 1, Task: "Draft", Acceptance: []Acceptance{{ID: "a", Check: CheckManual, Text: "drafted"}}},
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", OwnerVersion: 1, Task: "Close", DependsOn: []string{"draft"}, Acceptance: []Acceptance{{ID: "b", Check: CheckManual, Text: "closed"}}},
	}}
	if _, err := room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := room.ConfirmPlan(); err != nil {
		t.Fatal(err)
	}
	if _, err := room.StartConfirmedPlan(); err != nil {
		t.Fatal(err)
	}
	if err := room.Discuss("Trace", "Run", ""); err != nil {
		t.Fatal(err)
	}
	snapshot := awaitRoom(t, room, func(snapshot Snapshot) bool { return !snapshot.Busy })
	var sawInput, sawVersion bool
	for _, message := range snapshot.Messages {
		if message.Task == nil || message.Task.PlanStep == "" {
			continue
		}
		if message.Task.RoleVersion != 1 {
			t.Fatalf("task version = %+v", message.Task)
		}
		if strings.Contains(message.Task.Input, "Playbook phase:") && strings.Contains(message.Task.Input, "Draft") {
			sawInput = true
		}
		sawVersion = true
	}
	if !sawInput || !sawVersion {
		t.Fatalf("task trace missing input or version: %+v", snapshot.Messages)
	}
}

func TestRoleStatsPointAtTemplates(t *testing.T) {
	plan := Plan{
		ID: "stats", Title: "Stats", Status: PlanFailed,
		Steps: []PlanStep{
			{ID: "implement", Title: "Implement", Owner: "role_engineering_implement_neutral_v1", Fixes: 2},
			{ID: "verify", Title: "Verify", Owner: "role_qa_verify_conservative_v1"},
			{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1"},
		},
		Results: []PlanResult{
			{StepID: "implement", Status: StepPassed, Text: "done"},
			{StepID: "verify", Status: StepFailed, Text: "fail: check"},
		},
		DecisionOps: []PlanDecision{
			{StepID: "close", RoleID: "role_writer_close_neutral_v1", Operation: DecisionClose},
			{StepID: "close", RoleID: "role_writer_close_neutral_v1", Operation: DecisionRewrite},
		},
	}
	stats := BuildRoleStats(Snapshot{Plan: &plan})
	if len(stats) != 3 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats[0].RoleID != "role_engineering_implement_neutral_v1" || stats[0].Runs != 1 || stats[0].Retries != 2 {
		t.Fatalf("implement stats = %+v", stats[0])
	}
	if stats[1].Rejected != 1 {
		t.Fatalf("verify stats = %+v", stats[1])
	}
	if stats[2].Rewrites != 1 {
		t.Fatalf("close stats = %+v", stats[2])
	}
}

func TestRoleStatsCountForbiddenViolations(t *testing.T) {
	plan := validPlan()
	plan.Status = PlanFailed
	plan.Quality = &QualityGate{Passed: false, Failures: []QualityFailure{{StepID: "verify", Field: "forbidden", Message: "self-verification"}}}
	stats := BuildRoleStats(Snapshot{Plan: &plan})
	for _, stat := range stats {
		if stat.RoleID == "role_qa_verify_conservative_v1" {
			if stat.Violations != 1 {
				t.Fatalf("violations = %+v", stat)
			}
			return
		}
	}
	t.Fatal("verify role missing from stats")
}

func TestRoleStatsExposeRejectionAndRewriteRates(t *testing.T) {
	stat := RoleStats{Runs: 4, Rejected: 1, Rewrites: 2}
	if stat.RejectionRate() != 0.25 || stat.RewriteRate() != 0.5 {
		t.Fatalf("rates = %f, %f", stat.RejectionRate(), stat.RewriteRate())
	}
	if (RoleStats{}).RejectionRate() != 0 {
		t.Fatal("missing runs invented a rejection rate")
	}
}

func TestRoleStatsCountRecordedTasksWithoutPlanResults(t *testing.T) {
	plan := Plan{
		ID: "stats", Title: "Discussion", Status: PlanDraft,
		Steps: []PlanStep{{ID: "draft", Owner: "role_product_draft_neutral_v1"}, {ID: "close", Owner: "role_writer_close_neutral_v1"}},
	}
	messages := []Message{
		{ID: "chair", Role: "assistant", AgentID: ModeratorID, Task: &Task{Stage: Coordinate, Status: Completed}},
		{ID: "draft", Role: "assistant", AgentID: "roundtable:role_product_draft_neutral_v1",
			Task: &Task{Stage: Work, Status: Completed, RoleID: "role_product_draft_neutral_v1", PlanStep: "draft"}},
		{ID: "close", Role: "assistant", AgentID: ModeratorID, Task: &Task{Stage: Conclusion, Status: Completed}},
	}
	stats := BuildRoleStats(Snapshot{Plan: &plan, Messages: messages})
	if len(stats) != 2 {
		t.Fatalf("stats = %+v", stats)
	}
	if stats[0].Runs != 1 || stats[1].Runs != 0 {
		t.Fatalf("recorded task runs = %+v", stats)
	}
}

func TestRetryStepOnceKeepsPassedEvidence(t *testing.T) {
	plan := Plan{
		ID: "retry", Status: PlanFailed, Reviewer: "role_risk_gate_guardrail_v1",
		Steps:   []PlanStep{{ID: "draft", Owner: "role_product_draft_neutral_v1"}, {ID: "close", Owner: "role_writer_close_neutral_v1"}},
		Results: []PlanResult{{StepID: "draft", Status: StepPassed, Text: "kept"}, {StepID: "close", Status: StepFailed}},
		Quality: &QualityGate{Passed: false}, Review: ReviewGate{Reviewer: "role_risk_gate_guardrail_v1", Text: "fail"},
	}
	retried := RetryStepOnce(plan, "close")
	if retried.Status != PlanDraft || len(retried.Results) != 1 || retried.Results[0].StepID != "draft" || retried.Quality != nil || retried.Review.Reviewer != "" {
		t.Fatalf("retry kept the wrong state: %+v", retried)
	}
}

func TestFailedPlanCanBeReopenedThroughSetPlan(t *testing.T) {
	lib, err := ProjectLibrary(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	group, err := lib.Create("Reopen", []Participant{
		{ID: "role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	})
	if err != nil {
		t.Fatal(err)
	}
	room, err := lib.OpenRoom(group, []Member{{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: answer("closed")}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	plan := Plan{ID: "reopen", Title: "Reopen", Status: PlanDraft, Steps: []PlanStep{{
		ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close",
		Acceptance: []Acceptance{{ID: "c", Check: CheckManual, Text: "closed"}},
	}}}
	if _, err := room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := room.ConfirmPlan(); err != nil {
		t.Fatal(err)
	}
	if _, err := room.RecordPlanResult(PlanResult{StepID: "close", Status: StepFailed}); err != nil {
		t.Fatal(err)
	}
	reopened := RetryStepOnce(*room.Snapshot().Plan, "close")
	if _, err := room.SetPlan(reopened); err != nil {
		t.Fatalf("failed plan could not be reopened through SetPlan: %v", err)
	}
	if snapshot := room.Snapshot(); snapshot.Plan == nil || snapshot.Plan.Status != PlanDraft {
		t.Fatalf("reopened plan = %+v", snapshot.Plan)
	}
}

func TestDebatePlanKeepsBothViewpointsInBrief(t *testing.T) {
	plan := validPlan()
	plan.Debate = true
	plan.Status = PlanConfirmed
	playbook, err := PlanPlaybook(plan)
	if err != nil {
		t.Fatal(err)
	}
	if playbook.Mode != PlaybookDebate {
		t.Fatalf("mode = %q", playbook.Mode)
	}
	work := &discussion{goal: "goal", playbook: playbook, step: 1, notes: []string{"first view"}, board: "Goal: goal\nUpstream handoff: first view"}
	brief, err := work.playbookBrief(playbook.Steps[1], "first view")
	if err != nil || !strings.Contains(brief, "Debate mode") || !strings.Contains(brief, "first view") {
		t.Fatalf("brief = %q", brief)
	}
}

func TestDebateNeedsTwoViewpoints(t *testing.T) {
	plan := validPlan()
	plan.Debate = true
	plan.Steps = plan.Steps[:2]
	if err := ValidatePlan(plan); err == nil {
		t.Fatal("accepted a debate without a close")
	}
}

func TestDebateStopsAfterItsRoundBudget(t *testing.T) {
	lib, err := ProjectLibrary(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	group, err := lib.Create("Budget", []Participant{
		{ID: "role_engineering_review_contrarian_v1", Name: "Review", Provider: "local"},
		{ID: "role_risk_gate_guardrail_v1", Name: "Risk", Provider: "local"},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	room, err := lib.OpenRoom(group, []Member{
		{ID: "role_engineering_review_contrarian_v1", Name: "Review", Enabled: true, Adapter: AdapterFunc(func(context.Context, []Message) (Message, error) {
			calls++
			return Message{Text: "fail: no change"}, nil
		})},
		{ID: "role_risk_gate_guardrail_v1", Name: "Risk", Enabled: true, Adapter: AdapterFunc(func(context.Context, []Message) (Message, error) {
			calls++
			return Message{Text: "fail: no change"}, nil
		})},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: answer("closed")},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	plan := Plan{ID: "plan", Title: "Budget", Debate: true, Status: PlanDraft, Steps: []PlanStep{
		{ID: "a", Title: "A", Owner: "role_engineering_review_contrarian_v1", Task: "A", MaxFixRounds: 2, Acceptance: []Acceptance{{ID: "a", Check: CheckManual, Text: "pass"}}},
		{ID: "b", Title: "B", Owner: "role_risk_gate_guardrail_v1", Task: "B", DependsOn: []string{"a"}, MaxFixRounds: 2, Acceptance: []Acceptance{{ID: "b", Check: CheckManual, Text: "pass"}}},
		{ID: "c", Title: "C", Owner: "role_writer_close_neutral_v1", Task: "C", DependsOn: []string{"b"}, Acceptance: []Acceptance{{ID: "c", Check: CheckManual, Text: "closed"}}},
	}}
	if _, err := room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := room.ConfirmPlan(); err != nil {
		t.Fatal(err)
	}
	if _, err := room.StartConfirmedPlan(); err != nil {
		t.Fatal(err)
	}
	if err := room.Discuss("Budget", "Run", ""); err != nil {
		t.Fatal(err)
	}
	snapshot := awaitRoom(t, room, func(snapshot Snapshot) bool { return !snapshot.Busy })
	if calls >= 12 || snapshot.Error == "" {
		t.Fatalf("debate did not stop on its budget: calls=%d error=%q", calls, snapshot.Error)
	}
}

func TestDebateCloseKeepsUnresolvedConflicts(t *testing.T) {
	plan := validPlan()
	plan.Debate = true
	plan.Status = PlanConfirmed
	playbook, err := PlanPlaybook(plan)
	if err != nil {
		t.Fatal(err)
	}
	work := &discussion{goal: "goal", playbook: playbook, step: len(playbook.Steps) - 1, notes: []string{"prior"}, board: "Goal: goal\nUpstream handoff: prior"}
	brief, err := work.playbookBrief(playbook.Steps[len(playbook.Steps)-1], "prior")
	if err != nil || !strings.Contains(brief, "Preserve real disagreements") {
		t.Fatalf("close brief = %q", brief)
	}
}

func TestDebatePlanRunsTwoViewpointsAndClose(t *testing.T) {
	lib, err := ProjectLibrary(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	group, err := lib.Create("Debate", []Participant{
		{ID: "role_engineering_review_contrarian_v1", Name: "Review", Provider: "local"},
		{ID: "role_risk_gate_guardrail_v1", Name: "Risk", Provider: "local"},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var sawDebate bool
	review := AdapterFunc(func(_ context.Context, messages []Message) (Message, error) {
		return Message{Text: "claim A"}, nil
	})
	risk := AdapterFunc(func(_ context.Context, messages []Message) (Message, error) {
		sawDebate = strings.Contains(messages[len(messages)-1].Text, "Debate mode") && strings.Contains(messages[len(messages)-1].Text, "claim A")
		if !sawDebate {
			t.Logf("debate prompt: %s", messages[len(messages)-1].Text)
		}
		return Message{Text: "claim B"}, nil
	})
	room, err := lib.OpenRoom(group, []Member{
		{ID: "role_engineering_review_contrarian_v1", Name: "Review", Enabled: true, Adapter: review},
		{ID: "role_risk_gate_guardrail_v1", Name: "Risk", Enabled: true, Adapter: risk},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: answer("closed")},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	plan := Plan{ID: "plan", Title: "Debate", Status: PlanDraft, Debate: true, Steps: []PlanStep{
		{ID: "a", Title: "A", Owner: "role_engineering_review_contrarian_v1", Task: "A", Acceptance: []Acceptance{{ID: "a", Check: CheckManual, Text: "claim A"}}},
		{ID: "b", Title: "B", Owner: "role_risk_gate_guardrail_v1", Task: "B", DependsOn: []string{"a"}, Acceptance: []Acceptance{{ID: "b", Check: CheckManual, Text: "claim B"}}},
		{ID: "c", Title: "C", Owner: "role_writer_close_neutral_v1", Task: "C", DependsOn: []string{"b"}, Acceptance: []Acceptance{{ID: "c", Check: CheckManual, Text: "closed"}}},
	}}
	if _, err := room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := room.ConfirmPlan(); err != nil {
		t.Fatal(err)
	}
	if _, err := room.StartConfirmedPlan(); err != nil {
		t.Fatal(err)
	}
	if err := room.Discuss("Debate", "Run", ""); err != nil {
		t.Fatal(err)
	}
	awaitRoom(t, room, func(snapshot Snapshot) bool { return !snapshot.Busy })
	if !sawDebate {
		t.Fatal("second viewpoint did not receive the debate brief")
	}
}

func TestCanaryGroupKeepsAudienceStable(t *testing.T) {
	root := filepath.Join(t.TempDir(), "tenant-a")
	group := CanaryGroupFor(root)
	if group == "" || group != CanaryGroupFor(root) || group == CanaryGroupFor(root+"-other") {
		t.Fatal("canary group is not a stable local identity")
	}
	step := PlanStep{Owner: "role_qa_verify_conservative_v1", OwnerVersion: 1, Canary: 2, CanaryPercent: 100}
	if StepVersionForGroup(step, "meeting-a", "tenant-a") != 2 {
		t.Fatal("a grouped canary did not reach the trial version")
	}
}

func TestCanaryPercentReachesPlaybook(t *testing.T) {
	plan := validPlan()
	plan.Status = PlanConfirmed
	plan.Steps[0].OwnerVersion = 1
	plan.Steps[0].Canary = 2
	plan.Steps[0].CanaryPercent = 25
	plan.Steps[0].CanaryPrompt = "trial"
	playbook, err := PlanPlaybook(plan)
	if err != nil {
		t.Fatal(err)
	}
	if playbook.Steps[0].CanaryPercent != 25 {
		t.Fatalf("canary percent was dropped: %+v", playbook.Steps[0])
	}
}

func TestDebateRetryStaysOnSameViewpoint(t *testing.T) {
	lib, err := ProjectLibrary(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	group, err := lib.Create("Debate retry", []Participant{
		{ID: "role_engineering_review_contrarian_v1", Name: "Review", Provider: "local"},
		{ID: "role_risk_gate_guardrail_v1", Name: "Risk", Provider: "local"},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	})
	if err != nil {
		t.Fatal(err)
	}
	reviewCalls, riskCalls := 0, 0
	room, err := lib.OpenRoom(group, []Member{
		{ID: "role_engineering_review_contrarian_v1", Name: "Review", Enabled: true, Adapter: AdapterFunc(func(context.Context, []Message) (Message, error) {
			reviewCalls++
			return Message{Text: "claim A"}, nil
		})},
		{ID: "role_risk_gate_guardrail_v1", Name: "Risk", Enabled: true, Adapter: AdapterFunc(func(context.Context, []Message) (Message, error) {
			riskCalls++
			if riskCalls == 1 {
				return Message{Text: "fail: needs evidence"}, nil
			}
			return Message{Text: "pass: evidence added"}, nil
		})},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: answer("closed")},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	plan := Plan{ID: "plan", Title: "Debate retry", Status: PlanDraft, Debate: true, Steps: []PlanStep{
		{ID: "a", Title: "A", Owner: "role_engineering_review_contrarian_v1", Task: "A", Acceptance: []Acceptance{{ID: "a", Check: CheckManual, Text: "claim A"}}},
		{ID: "b", Title: "B", Owner: "role_risk_gate_guardrail_v1", Task: "B", DependsOn: []string{"a"}, MaxFixRounds: 1, Acceptance: []Acceptance{{ID: "b", Check: CheckManual, Text: "pass"}}},
		{ID: "c", Title: "C", Owner: "role_writer_close_neutral_v1", Task: "C", DependsOn: []string{"b"}, Acceptance: []Acceptance{{ID: "c", Check: CheckManual, Text: "closed"}}},
	}}
	if _, err := room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := room.ConfirmPlan(); err != nil {
		t.Fatal(err)
	}
	if _, err := room.StartConfirmedPlan(); err != nil {
		t.Fatal(err)
	}
	if err := room.Discuss("Debate retry", "Run", ""); err != nil {
		t.Fatal(err)
	}
	awaitRoom(t, room, func(snapshot Snapshot) bool { return !snapshot.Busy })
	if reviewCalls != 1 || riskCalls != 2 {
		t.Fatalf("calls = review %d risk %d", reviewCalls, riskCalls)
	}
}

func TestStaleStepsReportTemplateVersion(t *testing.T) {
	plan := validPlan()
	stale := StaleSteps(plan)
	if len(stale) != 3 || stale[0].ID != "implement" || stale[1].ID != "verify" || stale[2].ID != "close" {
		t.Fatalf("stale = %+v", stale)
	}
}

func TestRefreshVersionsSkipsPassedSteps(t *testing.T) {
	plan := validPlan()
	plan.Steps[0].OwnerVersion = 0
	plan.Steps[1].OwnerVersion = 0
	plan.Results = []PlanResult{{StepID: "implement", Status: StepPassed}}
	plan.Steps[0].Prompt = "old"
	plan.Steps[1].Prompt = "old"
	refreshed := RefreshVersions(plan)
	if refreshed.Steps[0].Prompt != "old" {
		t.Fatal("refreshed a passed step")
	}
	if refreshed.Steps[1].OwnerVersion != 1 || refreshed.Steps[1].Prompt == "old" {
		t.Fatalf("unpassed step was not refreshed: %+v", refreshed.Steps[1])
	}
}

func TestStepStatusPrefersActiveRetry(t *testing.T) {
	plan := validPlan()
	plan.Results = []PlanResult{{StepID: "implement", Status: StepFailed}}
	if got := StepStatus(plan, "implement", "implement"); got != StepRunning {
		t.Fatalf("active step status = %q", got)
	}
	if got := StepStatus(plan, "implement", ""); got != StepFailed {
		t.Fatalf("failed step status = %q", got)
	}
	if got := StepStatus(plan, "close", ""); got != StepWaiting {
		t.Fatalf("waiting step status = %q", got)
	}
	if got := StepStatus(plan, "verify", ""); got != StepWaiting {
		t.Fatalf("dependent step status = %q", got)
	}
	plan.Status = PlanConfirmed
	if got := StepStatus(plan, "verify", ""); got != StepWaiting {
		t.Fatalf("dependent step status = %q", got)
	}
	plan.Steps[2].DependsOn = nil
	if got := StepStatus(plan, "close", ""); got != StepReady {
		t.Fatalf("ready step status = %q", got)
	}
}

func TestPlanPlaybookUsesPromptSnapshot(t *testing.T) {
	plan := validPlan()
	plan.Status = PlanConfirmed
	plan.Steps[0].Prompt = "frozen implement norms"
	playbook, err := PlanPlaybook(plan)
	if err != nil {
		t.Fatal(err)
	}
	if playbook.Steps[0].Prompt != "frozen implement norms" {
		t.Fatalf("snapshot prompt = %q", playbook.Steps[0].Prompt)
	}
	role, ok := LookupRole(plan.Steps[1].Owner)
	if !ok || playbook.Steps[1].Prompt != role.Norms {
		t.Fatalf("missing prompt did not fall back to the template: %q", playbook.Steps[1].Prompt)
	}
}

func TestPlaybookBriefCarriesTemplateExamples(t *testing.T) {
	step := PlaybookStep{RoleID: "role_engineering_review_contrarian_v1", Phase: PhaseReview, Prompt: "review",
		Examples: []RoleExample{{Input: "diff", Output: "claim, evidence, severity"}}}
	brief, err := (&discussion{goal: "Check the diff"}).playbookBrief(step, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(brief, "## Examples from this role template") ||
		!strings.Contains(brief, "Example 1 input:\ndiff") ||
		!strings.Contains(brief, "Example 1 expected output:\nclaim, evidence, severity") {
		t.Fatalf("brief lost structured examples: %q", brief)
	}
}

func TestPlanSeatsKeepSeparateInstancesForRepeatedOwner(t *testing.T) {
	plan := Plan{ID: "plan", Title: "Seats", Status: PlanConfirmed, Steps: []PlanStep{
		{ID: "research-one", Title: "Research one", Owner: "role_research_analyze_neutral_v1", Instance: InstanceName("role_research_analyze_neutral_v1", 1, 1), Task: "First source"},
		{ID: "research-two", Title: "Research two", Owner: "role_research_analyze_neutral_v1", Instance: InstanceName("role_research_analyze_neutral_v1", 1, 2), Task: "Second source"},
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close", DependsOn: []string{"research-one", "research-two"}},
	}}
	if err := ValidatePlan(plan); err != nil {
		t.Fatal(err)
	}
	playbook, err := PlanPlaybook(plan)
	if err != nil {
		t.Fatal(err)
	}
	if playbook.Steps[0].Instance == playbook.Steps[1].Instance || playbook.Steps[0].Instance == "" {
		t.Fatalf("repeated owner lost its seat: %+v", playbook.Steps)
	}
}

func TestPlanSeatsRejectDuplicateInstance(t *testing.T) {
	plan := Plan{ID: "plan", Status: PlanDraft, Steps: []PlanStep{
		{ID: "one", Title: "One", Owner: "role_research_analyze_neutral_v1", Instance: "role_research_analyze_neutral_v1@r1#s1", Task: "One"},
		{ID: "two", Title: "Two", Owner: "role_research_analyze_neutral_v1", Instance: "role_research_analyze_neutral_v1@r1#s1", Task: "Two"},
	}}
	if err := ValidatePlan(plan); err == nil {
		t.Fatal("duplicate plan instance was accepted")
	}
}

func TestPlanStepStatusShowsReadyBeforeStart(t *testing.T) {
	plan := Plan{ID: "plan", Status: PlanConfirmed, Steps: []PlanStep{
		{ID: "draft", Title: "Draft", Owner: "role_product_draft_neutral_v1", Task: "Draft"},
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close", DependsOn: []string{"draft"}},
	}}
	if status := StepStatus(plan, "draft", ""); status != StepReady {
		t.Fatalf("first step status = %q, want ready", status)
	}
	if status := StepStatus(plan, "close", ""); status != StepWaiting {
		t.Fatalf("dependent step status = %q, want waiting", status)
	}
}

func TestPlanSeatInstanceReachesTaskAndBlackboard(t *testing.T) {
	plan := Plan{ID: "plan", Title: "Seats", Status: PlanConfirmed, Steps: []PlanStep{
		{ID: "research-one", Title: "Research one", Owner: "role_research_analyze_neutral_v1", Instance: "role_research_analyze_neutral_v1@r1#s1", Task: "First source", Acceptance: []Acceptance{{ID: "one", Check: CheckManual, Text: "source"}}},
		{ID: "research-two", Title: "Research two", Owner: "role_research_analyze_neutral_v1", Instance: "role_research_analyze_neutral_v1@r1#s2", Task: "Second source", Acceptance: []Acceptance{{ID: "two", Check: CheckManual, Text: "source"}}},
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close", DependsOn: []string{"research-one", "research-two"}, Acceptance: []Acceptance{{ID: "close", Check: CheckManual, Text: "closed"}}},
	}}
	playbook, err := PlanPlaybook(plan)
	if err != nil {
		t.Fatal(err)
	}
	library, err := ProjectLibrary(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	group, err := library.CreateWithPlaybook("Seats", []Participant{
		{ID: "roundtable:role_research_analyze_neutral_v1", Name: "Research", Provider: "local"},
		{ID: "roundtable:role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	}, false, playbook)
	if err != nil {
		t.Fatal(err)
	}
	room, err := library.OpenRoom(group, []Member{
		{ID: "roundtable:role_research_analyze_neutral_v1", Name: "Research", Enabled: true, Adapter: AdapterFunc(func(_ context.Context, _ []Message) (Message, error) {
			return Message{Text: "pass: evidence"}, nil
		})},
		{ID: "roundtable:role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: AdapterFunc(func(_ context.Context, _ []Message) (Message, error) {
			return Message{Text: "Decision"}, nil
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	if err := room.Discuss("Seats", "Run", ""); err != nil {
		t.Fatal(err)
	}
	awaitRoom(t, room, func(snapshot Snapshot) bool { return !snapshot.Busy })
	var instances []string
	for _, record := range room.Snapshot().Blackboard {
		instances = append(instances, record.Instance)
	}
	if !slices.Contains(instances, "role_research_analyze_neutral_v1@r1#s1") ||
		!slices.Contains(instances, "role_research_analyze_neutral_v1@r1#s2") {
		t.Fatalf("blackboard lost repeated seat instances: %+v", instances)
	}
}

func TestTaskInjectionReachesGraphNode(t *testing.T) {
	message := Message{ID: "task", Role: "task", AgentID: "role_qa_verify_conservative_v1",
		Task: &Task{Stage: Work, Status: Completed, PlanStep: "verify", Input: "rendered brief",
			Injection: &Injection{Goal: "Check the change", Phase: PhaseReview, Assignment: "verify it", Blackboard: "Goal: check", Announcement: "QA owns verification"}}}
	graph := BuildTaskGraph(Snapshot{Messages: []Message{message}})
	if len(graph.Nodes) != 1 || graph.Nodes[0].Injection == nil ||
		graph.Nodes[0].Injection.Goal != "Check the change" || graph.Nodes[0].Injection.Assignment != "verify it" {
		t.Fatalf("graph lost the injection: %+v", graph.Nodes)
	}
}

func TestReviewSeatDoesNotSeeAnotherSeatDraft(t *testing.T) {
	board := Blackboard{Goal: "Review", Rows: []BlackboardRow{
		{Phase: PhaseReview, RoleID: "role_engineering_review_contrarian_v1", Instance: "role_engineering_review_contrarian_v1@r1#s1", Name: "Review one", Text: "private draft one"},
		{Phase: PhaseReview, RoleID: "role_engineering_review_contrarian_v1", Instance: "role_engineering_review_contrarian_v1@r1#s2", Name: "Review two", Text: "private draft two"},
	}}
	one := BoardExcerptForInstance(board, PhaseReview, "role_engineering_review_contrarian_v1", "role_engineering_review_contrarian_v1@r1#s1", 8)
	two := BoardExcerptForInstance(board, PhaseReview, "role_engineering_review_contrarian_v1", "role_engineering_review_contrarian_v1@r1#s2", 8)
	if !strings.Contains(one, "private draft one") || strings.Contains(one, "private draft two") {
		t.Fatalf("seat s1 saw the other draft: %q", one)
	}
	if !strings.Contains(two, "private draft two") || strings.Contains(two, "private draft one") {
		t.Fatalf("seat s2 saw the other draft: %q", two)
	}
}

func TestEvidenceReportsOwnerVersion(t *testing.T) {
	plan := validPlan()
	plan.Steps[0].OwnerVersion = 3
	rows := BuildEvidence(Snapshot{Plan: &plan})
	if len(rows) != len(plan.Steps) || rows[0].OwnerVersion != 3 {
		t.Fatalf("evidence missing owner version: %+v", rows)
	}
}

func TestValidatePlanRequiresUsableChecks(t *testing.T) {
	command := validPlan()
	command.Steps[0].Acceptance = []Acceptance{{ID: "build", Check: CheckCommand}}
	if err := ValidatePlan(command); err == nil {
		t.Fatal("accepted a command check without a command")
	}
	exists := validPlan()
	exists.Steps[0].Acceptance = []Acceptance{{ID: "file", Check: CheckExists}}
	if err := ValidatePlan(exists); err == nil {
		t.Fatal("accepted an exists check without a deliverable")
	}
}

func TestValidatePlanRejectsTooManyFixRounds(t *testing.T) {
	plan := validPlan()
	plan.Steps[0].MaxFixRounds = MaxFixRounds + 1
	if err := ValidatePlan(plan); err == nil {
		t.Fatal("accepted more fix rounds than allowed")
	}
}

func TestPlanKeepsFutureWeightWithoutUsingIt(t *testing.T) {
	plan := validPlan()
	plan.Steps[0].Weight = 0.7
	if err := ValidatePlan(plan); err != nil {
		t.Fatal(err)
	}
	plan.Status = PlanConfirmed
	playbook, err := PlanPlaybook(plan)
	if err != nil {
		t.Fatal(err)
	}
	if playbook.Steps[0].RoleID != plan.Steps[0].Owner || playbook.Steps[0].InputShare != 0.7 {
		t.Fatalf("weight did not reach the step budget: %+v", playbook.Steps[0])
	}
}

func TestDynamicRolePlanRunsWithoutInstall(t *testing.T) {
	plan := validPlan()
	plan.Status = PlanConfirmed
	plan.Steps[0].Owner = "role_custom_security_review_v1"
	plan.Steps[0].Dynamic = &DynamicRole{
		ID: "role_custom_security_review_v1", Name: "安全审阅", Phase: PhaseReview,
		Norms: "先找最严重的越权路径，再给复现。", Modes: []string{ModeSerial}, Caps: []string{CapCritique},
	}
	playbook, err := PlanPlaybook(plan)
	if err != nil {
		t.Fatal(err)
	}
	if playbook.Steps[0].Dynamic == nil || playbook.Steps[0].Prompt == "" {
		t.Fatalf("dynamic role was lost: %+v", playbook.Steps[0])
	}
}

func TestDynamicRoleRejectsInvalidID(t *testing.T) {
	plan := validPlan()
	plan.Status = PlanConfirmed
	plan.Steps[0].Owner = "role_bad_name"
	plan.Steps[0].Dynamic = &DynamicRole{ID: "role_bad_name", Name: "Bad", Phase: PhaseReview, Norms: "bad"}
	if err := ValidatePlan(plan); err == nil {
		t.Fatal("accepted an invalid dynamic role ID")
	}
}

func TestDynamicRolePlanCallsNamedAdapter(t *testing.T) {
	lib, err := ProjectLibrary(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	group, err := lib.Create("Dynamic", []Participant{
		{ID: "role_custom_security_v1", Name: "安全审阅", Provider: "local"},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	room, err := lib.OpenRoom(group, []Member{
		{ID: "role_custom_security_v1", Name: "安全审阅", Enabled: true, Adapter: AdapterFunc(func(_ context.Context, messages []Message) (Message, error) {
			calls++
			if !strings.Contains(messages[0].Text, "先找越权路径") {
				return Message{}, ErrNoAnswer
			}
			return Message{Text: "found one"}, nil
		})},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: answer("closed")},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	plan := Plan{ID: "plan", Title: "Dynamic", Status: PlanDraft, Steps: []PlanStep{
		{ID: "security", Title: "安全审阅", Owner: "role_custom_security_v1", Task: "审阅", MaxFixRounds: 0,
			Dynamic:    &DynamicRole{ID: "role_custom_security_v1", Name: "安全审阅", Phase: PhaseReview, Norms: "先找越权路径", Modes: []string{ModeSerial}},
			Acceptance: []Acceptance{{ID: "a", Check: CheckManual, Text: "found"}}},
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close", DependsOn: []string{"security"},
			Acceptance: []Acceptance{{ID: "b", Check: CheckManual, Text: "closed"}}},
	}}
	if _, err := room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := room.ConfirmPlan(); err != nil {
		t.Fatal(err)
	}
	if _, err := room.StartConfirmedPlan(); err != nil {
		t.Fatal(err)
	}
	if err := room.Discuss("Dynamic", "Run", ""); err != nil {
		t.Fatal(err)
	}
	awaitRoom(t, room, func(snapshot Snapshot) bool {
		return !snapshot.Busy && snapshot.Plan != nil && (snapshot.Plan.Status == PlanDone || snapshot.Plan.Status == PlanPaused)
	})
	if calls != 1 {
		t.Fatalf("dynamic role calls = %d", calls)
	}
}

func TestPlanOwnerBareRoleFindsInvitedMeetingMember(t *testing.T) {
	members := []Member{
		{ID: "roundtable:role_qa_verify_conservative_v1", Name: "QA", Enabled: true, Adapter: answer("ok")},
	}
	member, ok := exactMember(members, "role_qa_verify_conservative_v1")
	if !ok || member.ID != "roundtable:role_qa_verify_conservative_v1" {
		t.Fatalf("member = %+v, %t", member, ok)
	}
}

func TestOpenRoomRestoresRunningPlaybook(t *testing.T) {
	lib, err := ProjectLibrary(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	group, err := lib.Create("Resume", []Participant{
		{ID: "role_engineering_implement_neutral_v1", Name: "Implement", Provider: "local"},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	})
	if err != nil {
		t.Fatal(err)
	}
	room, err := lib.OpenRoom(group, []Member{
		{ID: "role_engineering_implement_neutral_v1", Name: "Implement", Enabled: true, Adapter: answer("implement")},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: answer("close")},
	})
	if err != nil {
		t.Fatal(err)
	}
	plan := Plan{ID: "plan", Title: "Resume", Status: PlanDraft, Steps: []PlanStep{
		{ID: "implement", Title: "Implement", Owner: "role_engineering_implement_neutral_v1", Task: "Implement", Acceptance: []Acceptance{{ID: "a", Check: CheckManual, Text: "implement"}}},
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close", Acceptance: []Acceptance{{ID: "b", Check: CheckManual, Text: "close"}}},
	}}
	if _, err := room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := room.ConfirmPlan(); err != nil {
		t.Fatal(err)
	}
	if _, err := room.StartConfirmedPlan(); err != nil {
		t.Fatal(err)
	}
	running := room.archive.group
	room.Close()
	reopened, err := lib.OpenRoom(running, []Member{
		{ID: "role_engineering_implement_neutral_v1", Name: "Implement", Enabled: true, Adapter: answer("implement")},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: answer("close")},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reopened.Close)
	if reopened.playbook == nil {
		t.Fatal("running plan did not restore its playbook")
	}
}

type scriptedAdapter struct {
	mu    sync.Mutex
	calls []string
	reply func(call int, prompt string) string
}

func (a *scriptedAdapter) Call(_ context.Context, messages []Message) (Message, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	prompt := ""
	if len(messages) > 0 {
		prompt = messages[len(messages)-1].Text
	}
	a.calls = append(a.calls, prompt)
	return Message{Text: a.reply(len(a.calls)-1, prompt)}, nil
}

func TestPlaybookRetryRunsSameStepAgain(t *testing.T) {
	lib, err := ProjectLibrary(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	group, err := lib.Create("Retry", []Participant{
		{ID: "role_engineering_implement_neutral_v1", Name: "Implement", Provider: "local"},
		{ID: "role_qa_verify_conservative_v1", Name: "Verify", Provider: "local"},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	})
	if err != nil {
		t.Fatal(err)
	}
	var implement, verify, close scriptedAdapter
	implement.reply = func(call int, _ string) string {
		if call == 0 {
			return "fail: first attempt"
		}
		return "implemented"
	}
	verify.reply = func(_ int, _ string) string { return "pass: checked" }
	close.reply = func(_ int, _ string) string { return "closed" }
	room, err := lib.OpenRoom(group, []Member{
		{ID: "role_engineering_implement_neutral_v1", Name: "Implement", Enabled: true, Adapter: &implement},
		{ID: "role_qa_verify_conservative_v1", Name: "Verify", Enabled: true, Adapter: &verify},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: &close},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	plan := Plan{ID: "plan", Title: "Retry", Status: PlanDraft, Steps: []PlanStep{
		{
			ID: "implement", Title: "Implement", Owner: "role_engineering_implement_neutral_v1", Task: "Implement",
			MaxFixRounds: 1, Acceptance: []Acceptance{{ID: "ok", Check: CheckManual, Text: "implemented"}},
		},
		{
			ID: "verify", Title: "Verify", Owner: "role_qa_verify_conservative_v1", Task: "Verify", DependsOn: []string{"implement"},
			Acceptance: []Acceptance{{ID: "review", Check: CheckManual, Text: "checked"}},
		},
		{
			ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close", DependsOn: []string{"verify"},
			Acceptance: []Acceptance{{ID: "done", Check: CheckManual, Text: "closed"}},
		},
	}}
	if _, err := room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := room.ConfirmPlan(); err != nil {
		t.Fatal(err)
	}
	if _, err := room.StartConfirmedPlan(); err != nil {
		t.Fatal(err)
	}
	if err := room.Discuss("Retry", "Run", ""); err != nil {
		t.Fatal(err)
	}
	awaitRoom(t, room, func(snapshot Snapshot) bool {
		return !snapshot.Busy && snapshot.Plan != nil && (snapshot.Plan.Status == PlanDone || snapshot.Plan.Status == PlanPaused)
	})
	implement.mu.Lock()
	implementCalls := len(implement.calls)
	implement.mu.Unlock()
	if implementCalls != 2 || len(verify.calls) != 1 || len(close.calls) != 1 {
		t.Fatalf("calls = implement %d verify %d close %d", implementCalls, len(verify.calls), len(close.calls))
	}
}

func startParallelPlanBatch(test *testing.T, releaseDraft, releaseResearch <-chan struct{}) *Room {
	test.Helper()
	lib, err := ProjectLibrary(test.TempDir(), test.TempDir())
	if err != nil {
		test.Fatal(err)
	}
	group, err := lib.Create("Parallel", []Participant{
		{ID: "role_product_draft_neutral_v1", Name: "Draft", Provider: "local"},
		{ID: "role_research_analyze_neutral_v1", Name: "Research", Provider: "local"},
		{ID: "role_qa_verify_conservative_v1", Name: "Verify", Provider: "local"},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	})
	if err != nil {
		test.Fatal(err)
	}
	started := make(chan string, 2)
	adapter := func(id, answer string, release <-chan struct{}) Adapter {
		return AdapterFunc(func(ctx context.Context, _ []Message) (Message, error) {
			started <- id
			select {
			case <-release:
				return Message{Text: answer}, nil
			case <-ctx.Done():
				return Message{}, ctx.Err()
			}
		})
	}
	room, err := lib.OpenRoom(group, []Member{
		{ID: "role_product_draft_neutral_v1", Name: "Draft", Enabled: true, Adapter: adapter("draft", "drafted", releaseDraft)},
		{ID: "role_research_analyze_neutral_v1", Name: "Research", Enabled: true, Adapter: adapter("research", "researched", releaseResearch)},
		{ID: "role_qa_verify_conservative_v1", Name: "Verify", Enabled: true, Adapter: answer("pass: verified")},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: answer("closed")},
	})
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(room.Close)
	plan := Plan{ID: "plan", Title: "Parallel", Status: PlanDraft, Parallel: true, Steps: []PlanStep{
		{ID: "draft", Title: "Draft", Owner: "role_product_draft_neutral_v1", Task: "Draft", Acceptance: []Acceptance{{ID: "a", Check: CheckManual, Text: "drafted"}}},
		{ID: "research", Title: "Research", Owner: "role_research_analyze_neutral_v1", Task: "Research", Acceptance: []Acceptance{{ID: "b", Check: CheckManual, Text: "researched"}}},
		{ID: "verify", Title: "Verify", Owner: "role_qa_verify_conservative_v1", Task: "Verify", DependsOn: []string{"draft", "research"}, Acceptance: []Acceptance{{ID: "c", Check: CheckManual, Text: "verified"}}},
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close", DependsOn: []string{"verify"}, Acceptance: []Acceptance{{ID: "d", Check: CheckManual, Text: "closed"}}},
	}}
	if _, err := room.SetPlan(plan); err != nil {
		test.Fatal(err)
	}
	if _, err := room.ConfirmPlan(); err != nil {
		test.Fatal(err)
	}
	if _, err := room.StartConfirmedPlan(); err != nil {
		test.Fatal(err)
	}
	if err := room.Discuss("Parallel", "Run", ""); err != nil {
		test.Fatal(err)
	}
	first, second := <-started, <-started
	if first == second {
		test.Fatalf("parallel batch started only %q", first)
	}
	return room
}

func TestParallelStopPreservesFinishedReply(test *testing.T) {
	drafted := make(chan struct{})
	room := startParallelPlanBatch(test, drafted, nil)
	close(drafted)
	live := awaitRoom(test, room, func(snapshot Snapshot) bool {
		return len(snapshot.ParallelTasks) == 2 && snapshot.ParallelTasks[0].Task.Status == Completed
	})
	room.Stop()
	stopped := room.Snapshot()
	flow := BuildInteractionGraph(stopped)
	if stopped.Busy || len(stopped.ParallelTasks) != 0 || len(flow.Nodes) != 2 || flow.Handoffs() != 0 {
		test.Fatalf("unexpected stopped tasks: %+v", flow)
	}
	if flow.Nodes[0].Status != Completed || flow.Nodes[0].Text != "drafted" || !flow.Nodes[0].End.Equal(live.ParallelTasks[0].Task.Finished) || flow.Nodes[1].Status != Stopped || flow.Nodes[1].End.IsZero() {
		test.Fatalf("stopping a parallel batch lost a finished reply or left a pending task: %+v", flow.Nodes)
	}
}

func TestParallelPlanStartsBatchTogether(t *testing.T) {
	release := make(chan struct{})
	room := startParallelPlanBatch(t, release, release)
	live := BuildInteractionGraph(room.Snapshot())
	close(release)
	if len(live.Nodes) != 2 || live.Handoffs() != 0 || live.Nodes[0].Status != Running || live.Nodes[1].Status != Running {
		t.Fatalf("independent live tasks were missing or linked: %+v", live)
	}
	snapshot := awaitRoom(t, room, func(snapshot Snapshot) bool {
		return !snapshot.Busy && snapshot.Plan != nil && snapshot.Plan.Status == PlanDone
	})
	flow := BuildInteractionGraph(snapshot)
	if len(flow.Nodes) != 4 || flow.Nodes[0].Text != "drafted" || flow.Nodes[1].Text != "researched" {
		t.Fatalf("missing parallel outputs: %+v", flow.Nodes)
	}
	for _, edge := range flow.Edges {
		if edge.From == flow.Nodes[0].ID && edge.To == flow.Nodes[1].ID {
			t.Fatal("parallel siblings must not hand off to each other")
		}
	}
	if len(snapshot.Plan.Results) != 4 || snapshot.Plan.Results[0].StepID != "draft" || snapshot.Plan.Results[1].StepID != "research" {
		t.Fatalf("results order = %+v", snapshot.Plan.Results)
	}
	seen := map[string]bool{}
	for _, message := range snapshot.Messages {
		if message.Task != nil && message.Task.PlanStep != "" {
			seen[message.Task.PlanStep] = true
		}
	}
	for _, id := range []string{"draft", "research", "verify", "close"} {
		if !seen[id] {
			t.Fatalf("parallel evidence missing %q: %+v", id, seen)
		}
	}
	if len(snapshot.Blackboard) < 4 {
		t.Fatalf("parallel batch left no blackboard rows: %+v", snapshot.Blackboard)
	}
	for _, id := range []string{"draft", "research"} {
		if !slices.ContainsFunc(snapshot.Blackboard, func(record BlackboardRecord) bool {
			return record.PlanStep == id && record.Kind == BlackboardRecordFinding && record.Text != ""
		}) {
			t.Fatalf("parallel step %q did not write its finding to the blackboard", id)
		}
	}
}

func TestParallelPlanRejectsWritingStep(t *testing.T) {
	t.Cleanup(func() { SetInstalledRoles(nil) })
	SetInstalledRoles([]Role{{ID: "role_engineering_implement_neutral_v1", Name: "Implement", Version: 1, Status: RoleActive,
		Phase: PhaseReview, Capabilities: []string{CapImplement}, Modes: []string{ModeSerial, ModeParallel}, Norms: "implement",
		MultiSeat: true, ParallelSafe: false}})
	plan := Plan{ID: "plan", Title: "Parallel", Status: PlanConfirmed, Parallel: true, Steps: []PlanStep{
		{ID: "one", Title: "One", Owner: "role_engineering_implement_neutral_v1", Task: "One", Acceptance: []Acceptance{{ID: "a", Check: CheckManual, Text: "one"}}},
		{ID: "two", Title: "Two", Owner: "role_engineering_implement_neutral_v1", Task: "Two", Acceptance: []Acceptance{{ID: "b", Check: CheckManual, Text: "two"}}},
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close", DependsOn: []string{"one", "two"}, Acceptance: []Acceptance{{ID: "c", Check: CheckManual, Text: "done"}}},
	}}
	if err := ValidatePlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := PlanPlaybook(plan); err == nil {
		t.Fatal("accepted an implementation step in a parallel batch")
	}
}

func TestPlanRejectsRepeatedSingleSeatRole(t *testing.T) {
	plan := validPlan()
	plan.Steps = []PlanStep{
		{ID: "one", Title: "One", Owner: "role_engineering_implement_neutral_v1", Task: "One"},
		{ID: "two", Title: "Two", Owner: "role_engineering_implement_neutral_v1", Task: "Two"},
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close"},
	}
	if err := ValidatePlan(plan); err == nil {
		t.Fatal("accepted two seats for a single-seat role")
	}
}

func TestPlanRejectsTwoTurnClosers(t *testing.T) {
	plan := validPlan()
	plan.Steps = append(plan.Steps, PlanStep{
		ID: "close-two", Title: "Second close", Owner: "role_writer_close_neutral_v1", Task: "Close",
	})
	if err := ValidatePlan(plan); err == nil {
		t.Fatal("accepted two turn-closing roles")
	}
}

func TestPlanRejectsDraftRoleForNewPlan(t *testing.T) {
	t.Cleanup(func() { SetInstalledRoles(nil) })
	draft := Role{ID: "role_draft_review_v1", Name: "Draft review", Version: 1, Status: RoleDraft,
		Phase: PhaseReview, Capabilities: []string{CapCritique}, Modes: []string{ModeSerial}, Norms: "review"}
	SetInstalledRoles([]Role{draft})
	plan := Plan{ID: "plan", Status: PlanDraft, Steps: []PlanStep{
		{ID: "review", Title: "Review", Owner: draft.ID, Task: "Review"},
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close"},
	}}
	if err := ValidatePlan(plan); err == nil {
		t.Fatal("accepted a draft role in a new plan")
	}
}

func TestRetryPlanFailuresClearsFailedAttemptsOnly(t *testing.T) {
	plan := validPlan()
	plan.Status = PlanPaused
	plan.Steps[0].Fixes = 1
	plan.Steps[1].Fixes = 2
	plan.Results = []PlanResult{
		{StepID: "implement", Status: StepPassed, Text: "pass: done"},
		{StepID: "verify", Status: StepFailed, Text: "fail: missing proof"},
	}
	plan.Quality = &QualityGate{Passed: false}
	plan.Review = ReviewGate{Reviewer: "role_risk_gate_guardrail_v1", Passed: false, Text: "fail"}
	reopened := RetryPlanFailures(plan)
	if reopened.Status != PlanDraft || len(reopened.Results) != 1 || reopened.Results[0].StepID != "implement" ||
		reopened.Steps[0].Fixes != 1 || reopened.Steps[1].Fixes != 0 || reopened.Quality != nil || reopened.Review.Text != "" {
		t.Fatalf("reopened plan = %+v", reopened)
	}
}

func TestReopenQualityFailuresRetriesReviewStep(t *testing.T) {
	plan := Plan{ID: "plan", Status: PlanFailed, Reviewer: "role_risk_gate_guardrail_v1",
		Steps: []PlanStep{
			{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close"},
			{ID: "review", Title: "Review", Owner: "role_risk_gate_guardrail_v1", Kind: StepVerify, Task: "Review"},
		},
		Results: []PlanResult{
			{StepID: "close", Status: StepPassed, Text: "closed"},
			{StepID: "review", Status: StepPassed, Text: "fail: old review"},
		},
		Quality: &QualityGate{Failures: []QualityFailure{{Field: "review", Message: "review failed"}}},
		Review:  ReviewGate{Reviewer: "role_risk_gate_guardrail_v1", Text: "fail: old review"},
	}
	reopened := ReopenQualityFailures(plan)
	if len(reopened.Results) != 1 || reopened.Results[0].StepID != "close" ||
		reopened.Review.Text != "" || reopened.Status != PlanDraft {
		t.Fatalf("review-only reopen kept the old verdict: %+v", reopened)
	}
}

func TestDraftPlanRejectsAnyNonActiveTemplateStatus(t *testing.T) {
	for _, status := range []string{RoleDraft, RoleDeprecated, RoleArchived} {
		t.Run(status, func(t *testing.T) {
			plan := validPlan()
			role, ok := resolveRole(plan.Steps[0])
			if !ok {
				t.Fatal("missing role")
			}
			role.Status = status
			if err := InstallRole(role); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				role.Status = RoleActive
				_ = InstallRole(role)
			})
			if err := ValidatePlan(plan); err == nil {
				t.Fatalf("%s role was accepted by a new plan", status)
			}
		})
	}
}

func TestReopenedPlanKeepsItsCapturedNonActiveTemplate(t *testing.T) {
	plan := validPlan()
	role, ok := resolveRole(plan.Steps[0])
	if !ok {
		t.Fatal("missing role")
	}
	role.Status = RoleDeprecated
	if err := InstallRole(role); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		role.Status = RoleActive
		_ = InstallRole(role)
	})
	plan.Status = PlanFailed
	reopened := RetryPlanFailures(plan)
	if !reopened.Reopened {
		t.Fatal("retry did not mark the plan as reopened")
	}
	if err := ValidatePlan(reopened); err != nil {
		t.Fatalf("reopened plan lost its captured template: %v", err)
	}
}

func TestRunningPlanReopensWithItsPlaybook(t *testing.T) {
	plan := validPlan()
	plan.Status = PlanRunning
	plan.Steps[0].Instance = "role_engineering_implement_neutral_v1@r1#s1"
	members := []Participant{
		{ID: "roundtable:role_engineering_implement_neutral_v1", Name: "Implement", Provider: "local"},
		{ID: "roundtable:role_qa_verify_conservative_v1", Name: "Verify", Provider: "local"},
		{ID: "roundtable:role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	}
	library, err := ProjectLibrary(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	created, err := library.CreateWithSettings("Review", "", 4, members, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	created.Plan = &plan
	if err := writeRecord(filepath.Join(library.dir, created.ID, "group.json"), created); err != nil {
		t.Fatal(err)
	}
	room, err := library.OpenRoom(created, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	if room.playbook == nil || len(room.playbook.Steps) != 3 || room.playbook.Steps[0].Instance != "role_engineering_implement_neutral_v1@r1#s1" {
		t.Fatalf("running plan did not reopen with its playbook: %+v", room.playbook)
	}
}

func TestVerificationFailureRetriesImplementation(t *testing.T) {
	lib, err := ProjectLibrary(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	group, err := lib.Create("Verify retry", []Participant{
		{ID: "role_engineering_implement_neutral_v1", Name: "Implement", Provider: "local"},
		{ID: "role_qa_verify_conservative_v1", Name: "Verify", Provider: "local"},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	})
	if err != nil {
		t.Fatal(err)
	}
	implementCalls, verifyCalls := 0, 0
	room, err := lib.OpenRoom(group, []Member{
		{ID: "role_engineering_implement_neutral_v1", Name: "Implement", Enabled: true, Adapter: AdapterFunc(func(context.Context, []Message) (Message, error) {
			implementCalls++
			return Message{Text: "implemented"}, nil
		})},
		{ID: "role_qa_verify_conservative_v1", Name: "Verify", Enabled: true, Adapter: AdapterFunc(func(context.Context, []Message) (Message, error) {
			verifyCalls++
			if verifyCalls == 1 {
				return Message{Text: "fail: missing edge case"}, nil
			}
			return Message{Text: "pass: edge case covered"}, nil
		})},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: answer("closed")},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	plan := Plan{ID: "plan", Title: "Verify retry", Status: PlanDraft, Steps: []PlanStep{
		{ID: "implement", Title: "Implement", Owner: "role_engineering_implement_neutral_v1", Task: "Implement", MaxFixRounds: 1, Acceptance: []Acceptance{{ID: "a", Check: CheckManual, Text: "implemented"}}},
		{ID: "verify", Title: "Verify", Owner: "role_qa_verify_conservative_v1", Kind: StepVerify, Task: "Verify", DependsOn: []string{"implement"}, MaxFixRounds: 1, Acceptance: []Acceptance{{ID: "b", Check: CheckManual, Text: "verified"}}},
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close", DependsOn: []string{"verify"}, Acceptance: []Acceptance{{ID: "c", Check: CheckManual, Text: "closed"}}},
	}}
	if _, err := room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := room.ConfirmPlan(); err != nil {
		t.Fatal(err)
	}
	if _, err := room.StartConfirmedPlan(); err != nil {
		t.Fatal(err)
	}
	if err := room.Discuss("Verify retry", "Run", ""); err != nil {
		t.Fatal(err)
	}
	snapshot := awaitRoom(t, room, func(snapshot Snapshot) bool {
		return !snapshot.Busy && snapshot.Plan != nil && (snapshot.Plan.Status == PlanDone || snapshot.Plan.Status == PlanPaused)
	})
	if implementCalls != 2 || verifyCalls != 2 || snapshot.Plan.Status != PlanDone {
		t.Fatalf("calls = implement %d verify %d status %s", implementCalls, verifyCalls, snapshot.Plan.Status)
	}
}

func TestCompletedPlanRecordsReflection(t *testing.T) {
	lib, err := ProjectLibrary(t.TempDir(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	group, err := lib.Create("Reflection", []Participant{
		{ID: "role_engineering_implement_neutral_v1", Name: "Implement", Provider: "local"},
		{ID: "role_qa_verify_conservative_v1", Name: "Verify", Provider: "local"},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	})
	if err != nil {
		t.Fatal(err)
	}
	implementCalls := 0
	room, err := lib.OpenRoom(group, []Member{
		{ID: "role_engineering_implement_neutral_v1", Name: "Implement", Enabled: true, Adapter: AdapterFunc(func(context.Context, []Message) (Message, error) {
			implementCalls++
			return Message{Text: "implemented"}, nil
		})},
		{ID: "role_qa_verify_conservative_v1", Name: "Verify", Enabled: true, Adapter: AdapterFunc(func(_ context.Context, _ []Message) (Message, error) {
			if implementCalls == 1 {
				return Message{Text: "fail: retry"}, nil
			}
			return Message{Text: "pass: checked"}, nil
		})},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: answer("closed")},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(room.Close)
	plan := Plan{ID: "plan", Title: "Reflection", Status: PlanDraft, Steps: []PlanStep{
		{ID: "implement", Title: "Implement", Owner: "role_engineering_implement_neutral_v1", Task: "Implement", MaxFixRounds: 1, Acceptance: []Acceptance{{ID: "a", Check: CheckManual, Text: "implemented"}}},
		{ID: "verify", Title: "Verify", Owner: "role_qa_verify_conservative_v1", Kind: StepVerify, Task: "Verify", DependsOn: []string{"implement"}, MaxFixRounds: 1, Acceptance: []Acceptance{{ID: "b", Check: CheckManual, Text: "checked"}}},
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close", DependsOn: []string{"verify"}, Acceptance: []Acceptance{{ID: "c", Check: CheckManual, Text: "closed"}}},
	}}
	if _, err := room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := room.ConfirmPlan(); err != nil {
		t.Fatal(err)
	}
	if _, err := room.StartConfirmedPlan(); err != nil {
		t.Fatal(err)
	}
	if err := room.Discuss("Reflection", "Run", ""); err != nil {
		t.Fatal(err)
	}
	snapshot := awaitRoom(t, room, func(snapshot Snapshot) bool {
		return !snapshot.Busy && snapshot.Plan != nil && snapshot.Plan.Status == PlanDone
	})
	if snapshot.Plan.Reflection == "" {
		t.Fatal("completed plan did not record a reflection")
	}
}

func TestStepWeightIsClamped(t *testing.T) {
	if got := StepWeight(PlanStep{Weight: 0.5}); got != 0.5 {
		t.Fatalf("weight = %v", got)
	}
	for _, weight := range []float64{0, -1, 2} {
		if got := StepWeight(PlanStep{Weight: weight}); got != 1 {
			t.Fatalf("weight %v clamped to %v", weight, got)
		}
	}
}

func TestParallelBatchOrdersWeightedSteps(t *testing.T) {
	plan := Plan{
		ID: "weight", Status: PlanConfirmed, Parallel: true,
		Steps: []PlanStep{
			{ID: "draft", Title: "Draft", Owner: "role_product_draft_neutral_v1", Task: "Draft", Weight: 0.4},
			{ID: "research", Title: "Research", Owner: "role_research_analyze_neutral_v1", Task: "Research", Weight: 0.9},
			{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close", DependsOn: []string{"draft", "research"}},
		},
	}
	playbook, err := PlanPlaybook(plan)
	if err != nil {
		t.Fatal(err)
	}
	if playbook.Steps[0].PlanStep != "research" || playbook.Steps[1].PlanStep != "draft" {
		t.Fatalf("parallel batch ignored weight: %+v", playbook.Steps)
	}
}

func TestPlanRejectsSelfVerification(t *testing.T) {
	plan := validPlan()
	plan.Steps[1].Owner = plan.Steps[0].Owner
	plan.Steps[1].Kind = StepVerify
	if err := ValidatePlan(plan); err == nil {
		t.Fatal("accepted a step that verifies its own implementation")
	}
}

func TestRetryTargetSendsVerificationBackToImplementer(t *testing.T) {
	plan := validPlan()
	plan.Steps[1].Kind = StepVerify
	target, ok := RetryTarget(plan, "verify")
	if !ok || target.ID != "implement" {
		t.Fatalf("retry target = %+v, %t", target, ok)
	}
}

func TestDraftPlanMarksVerificationSteps(t *testing.T) {
	playbook := Playbook{Mode: PlaybookSerial, Steps: []PlaybookStep{
		{RoleID: "role_engineering_implement_neutral_v1", Phase: PhaseReview, Prompt: "implement", Assignment: "Implement"},
		{RoleID: "role_qa_verify_conservative_v1", Phase: PhaseReview, Prompt: "verify", Assignment: "Verify"},
		{RoleID: "role_writer_close_neutral_v1", Phase: PhaseClose, Prompt: "close", Assignment: "Close"},
	}}
	plan := DraftPlanFromPlaybook("Review", playbook)
	if plan.Steps[0].Kind != "" || plan.Steps[1].Kind != StepVerify {
		t.Fatalf("draft kinds = %+v", plan.Steps)
	}
}

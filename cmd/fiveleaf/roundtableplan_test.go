//go:build fiveleaf_agents

package main

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"fiveleaf/internal/highlight"
	"fiveleaf/internal/roundtable"
	"fiveleaf/internal/settings"
	"fiveleaf/locales"
	"github.com/egoist/mygo/i18n"
)

func TestRoundtableViewOrderKeepsOldIndexes(t *testing.T) {
	if roundtableViewChat != 0 || roundtableViewGraph != 1 || roundtableViewBlackboard != 2 || roundtableViewPlan != 3 {
		t.Fatalf("view order changed: chat=%d graph=%d blackboard=%d plan=%d",
			roundtableViewChat, roundtableViewGraph, roundtableViewBlackboard, roundtableViewPlan)
	}
}

func TestShotRoundtablePlan(t *testing.T) {
	dir := os.Getenv("SHOTS")
	if dir == "" {
		t.Skip("SHOTS is not set")
	}
	h := newRoundtableHarness(t, nil)
	plan := roundtable.Plan{ID: "plan", Title: "本地索引方案取舍", Status: roundtable.PlanDraft,
		Reviewer: "role_risk_gate_guardrail_v1",
		Steps: []roundtable.PlanStep{
			{ID: "draft", Title: "写清取舍", Owner: "role_product_draft_neutral_v1", OwnerVersion: 1, Task: "列出方案、替代方案和取舍",
				Deliverables: []roundtable.Deliverable{{ID: "doc", Path: "docs/roundtable-plan.md", Kind: "doc"}},
				Acceptance:   []roundtable.Acceptance{{ID: "review", Check: roundtable.CheckManual, Text: "写清用户和成功标准"}}},
			{ID: "verify", Title: "核对证据", Owner: "role_qa_verify_conservative_v1", OwnerVersion: 1, Task: "按验收项核对每一步",
				DependsOn: []string{"draft"}, Acceptance: []roundtable.Acceptance{{ID: "check", Check: roundtable.CheckManual, Text: "结论写通过或不通过"}}},
			{ID: "close", Title: "写决定", Owner: "role_writer_close_neutral_v1", OwnerVersion: 1, Task: "用一句话写决定和依据",
				DependsOn: []string{"verify"}, Acceptance: []roundtable.Acceptance{{ID: "decision", Check: roundtable.CheckManual, Text: "决定和未决项分开"}}},
		}}
	if _, err := h.w.meeting.room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	h.w.view = roundtableViewPlan
	h.tt.SetSize(1040, 780)
	h.tt.SetDark(true)
	h.frames()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, "roundtable-plan.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, h.tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestRoleMatchLabelsShowQueryAndCandidates(t *testing.T) {
	match := roundtable.RoleMatch{
		Phase: roundtable.PhaseReview, Capabilities: []string{roundtable.CapCritique},
		Mode: roundtable.ModeDebate, Stance: roundtable.StanceContrarian,
		Candidates: []string{"role_engineering_review_contrarian_v1", "role_qa_verify_conservative_v1"},
		Owner:      "role_engineering_review_contrarian_v1",
	}
	tags := roleMatchTags(match)
	if !strings.Contains(tags, "phase:review") || !strings.Contains(tags, "cap:critique") ||
		!strings.Contains(tags, "mode:debate") || !strings.Contains(tags, "stance:contrarian") {
		t.Fatalf("tags = %q", tags)
	}
	query := roleMatchQuery(match)
	if !strings.Contains(query, "phase=review") || !strings.Contains(query, "cap=critique") {
		t.Fatalf("query = %q", query)
	}
	if tooltip := roleMatchTooltip(match); !strings.Contains(tooltip, "→") {
		t.Fatalf("tooltip = %q", tooltip)
	}
}

func TestShotRoundtableCreateWithoutAgents(t *testing.T) {
	dir := os.Getenv("SHOTS")
	if dir == "" {
		t.Skip("SHOTS is not set")
	}
	h := newRoundtableHarness(t, nil)
	h.a.settings.AgentServers = map[string]settings.AgentServer{}
	h.w.newGroup()
	h.w.topic = "规划本地索引方案\n比较本地索引和服务端查询的取舍"
	h.w.announcement = "谁协调、谁实现、谁验收，失败交给谁修"
	h.tt.SetSize(1040, 780)
	h.tt.SetDark(true)
	h.frames()
	if !h.tt.HasText(locales.PrefsRoundtableRoleNeedsAgent()) {
		t.Fatalf("missing Agent state is not explained: %v", h.tt.Texts())
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, "roundtable-create-no-agents.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, h.tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestShotRoundtableCreateWithAgents(t *testing.T) {
	dir := os.Getenv("SHOTS")
	if dir == "" {
		t.Skip("SHOTS is not set")
	}
	h := newRoundtableHarness(t, nil)
	previous := i18n.Locale()
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(func() string { return previous }) })
	h.tt.SetLocale("zh-Hans")
	h.a.settings.AgentServers = map[string]settings.AgentServer{}
	for _, name := range []string{"Codex", "Claude", "Pi", "OMP"} {
		h.a.settings.AgentServers[strings.ToLower(name)] = roundtableTestServer(t, name, "acp")
	}
	h.w.newGroup()
	choices := h.a.meetingInvitations()
	h.w.availableAgents(choices)
	h.w.removeAgent("omp")
	for _, choice := range choices {
		if invitationSection(choice) == inviteCore && len(h.w.selected) < 3 {
			h.w.selected[choice.ID] = choice.Participant
		}
	}
	h.w.topic = "规划本地索引方案\n比较本地索引和服务端查询的取舍"
	h.w.announcement = "谁协调、谁实现、谁验收，失败交给谁修"
	h.tt.SetSize(1040, 900)
	h.tt.SetDark(false)
	h.frames()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(filepath.Join(dir, "roundtable-create-with-agents.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := png.Encode(file, h.tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestRoundtablePlanDraftAndConfirm(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	meeting := h.w.meeting
	if meeting == nil {
		t.Fatal("meeting did not open")
	}
	meeting.group.Members = []roundtable.Participant{
		{ID: "agent:alpha", Name: "Alpha", Provider: "alpha"},
		{ID: "roundtable:role_engineering_implement_neutral_v1", Name: "Implement", Provider: "alpha"},
		{ID: "roundtable:role_qa_verify_conservative_v1", Name: "Verify", Provider: "alpha"},
		{ID: "roundtable:role_writer_close_neutral_v1", Name: "Close", Provider: "alpha"},
	}
	meeting.room.SetMembers([]roundtable.Member{
		{ID: "roundtable:role_engineering_implement_neutral_v1", Name: "Implement", Enabled: true, Adapter: roundtable.AdapterFunc(func(context.Context, []roundtable.Message) (roundtable.Message, error) {
			return roundtable.Message{Text: "implemented"}, nil
		})},
		{ID: "roundtable:role_qa_verify_conservative_v1", Name: "Verify", Enabled: true, Adapter: roundtable.AdapterFunc(func(context.Context, []roundtable.Message) (roundtable.Message, error) {
			return roundtable.Message{Text: "pass: verified"}, nil
		})},
		{ID: "roundtable:role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: roundtable.AdapterFunc(func(context.Context, []roundtable.Message) (roundtable.Message, error) {
			return roundtable.Message{Text: "closed"}, nil
		})},
	})
	steps := []roundtable.PlaybookStep{
		{RoleID: "role_engineering_implement_neutral_v1", Phase: roundtable.PhaseReview, Prompt: "implement norms", Assignment: "Implement"},
		{RoleID: "role_qa_verify_conservative_v1", Phase: roundtable.PhaseReview, Prompt: "qa norms", Assignment: "Verify"},
		{RoleID: "role_writer_close_neutral_v1", Phase: roundtable.PhaseClose, Prompt: "close norms", Assignment: "Close"},
	}
	meeting.group.Playbook = roundtable.SerialPlaybook(steps...)
	h.w.view = roundtableViewPlan
	h.frames()
	if !h.tt.HasText(locales.RoundtablePlanDraftFromTemplate()) {
		t.Fatalf("empty plan page omits the draft action: %v", h.tt.Texts())
	}
	h.w.draftPlanFromMeeting()
	h.until(t, "draft plan", func() bool {
		snapshot := meeting.room.Snapshot()
		return snapshot.Plan != nil && len(snapshot.Plan.Steps) == 3
	})
	snapshot := meeting.room.Snapshot()
	if snapshot.Plan == nil || snapshot.Plan.Status != roundtable.PlanDraft || len(snapshot.Plan.Steps) != 3 {
		t.Fatalf("plan = %+v", snapshot.Plan)
	}
	h.w.openPlanEditor(snapshot.Plan)
	h.w.planDraft.Steps[0].Title = "Edited step"
	h.w.savePlanDraft()
	h.until(t, "saved plan title", func() bool {
		snapshot := meeting.room.Snapshot()
		return snapshot.Plan != nil && snapshot.Plan.Steps[0].Title == "Edited step"
	})
	snapshot = meeting.room.Snapshot()
	if snapshot.Plan == nil || snapshot.Plan.Steps[0].Title != "Edited step" {
		t.Fatalf("edited plan = %+v", snapshot.Plan)
	}
	h.w.confirmPlan()
	h.until(t, "running plan", func() bool {
		snapshot := meeting.room.Snapshot()
		return snapshot.Plan != nil && snapshot.Plan.Status == roundtable.PlanRunning
	})
	snapshot = meeting.room.Snapshot()
	if snapshot.Plan == nil || snapshot.Plan.Status != roundtable.PlanRunning {
		t.Fatalf("confirmed plan = %+v", snapshot.Plan)
	}
	if !slices.ContainsFunc(snapshot.Plan.Steps, func(step roundtable.PlanStep) bool { return step.Owner == "role_qa_verify_conservative_v1" }) {
		t.Fatal("derived plan lost the QA step")
	}
	if err := meeting.room.Discuss(meeting.group.Topic, "Run", ""); err != nil {
		t.Fatal(err)
	}
	h.until(t, "plan execution", func() bool {
		snapshot := meeting.room.Snapshot()
		return !snapshot.Busy
	})
	if snapshot := meeting.room.Snapshot(); snapshot.Plan.Status != roundtable.PlanDone {
		t.Fatalf("confirmed plan did not execute: plan=%+v members=%+v", snapshot.Plan, meeting.group.Members)
	}
}

func TestRoundtableFailedPlanCanReopenAndRerun(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	meeting := h.w.meeting
	if meeting == nil {
		t.Fatal("meeting did not open")
	}
	plan := roundtable.Plan{ID: "plan", Title: "Retry", Status: roundtable.PlanDraft, Steps: []roundtable.PlanStep{
		{ID: "check", Title: "Check", Owner: "role_qa_verify_conservative_v1", Task: "Check", Acceptance: []roundtable.Acceptance{{ID: "manual", Check: roundtable.CheckManual, Text: "looks right"}}},
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close", DependsOn: []string{"check"}, Acceptance: []roundtable.Acceptance{{ID: "done", Check: roundtable.CheckManual, Text: "closed"}}},
	}}
	if _, err := meeting.room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	if _, err := meeting.room.ConfirmPlan(); err != nil {
		t.Fatal(err)
	}
	if _, err := meeting.room.StartConfirmedPlan(); err != nil {
		t.Fatal(err)
	}
	if _, err := meeting.room.RecordPlanResult(roundtable.PlanResult{StepID: "check", Status: roundtable.StepFailed}); err != nil {
		t.Fatal(err)
	}
	meeting.room.Stop()
	if group, err := meeting.room.ReopenFailedPlan(); err != nil {
		t.Fatal(err)
	} else {
		meeting.group = group
	}
	h.w.view = roundtableViewPlan
	h.until(t, "reopened plan", func() bool {
		snapshot := meeting.room.Snapshot()
		return snapshot.Plan != nil && snapshot.Plan.Status == roundtable.PlanDraft
	})
	if reopened := meeting.room.Snapshot().Plan; len(reopened.Results) != 0 || reopened.Quality != nil ||
		reopened.Review.Text != "" || reopened.Steps[0].Fixes != 0 {
		t.Fatalf("reopened plan kept stale failure state: %+v", reopened)
	}
	if !h.tt.HasText(locales.RoundtablePlanConfirm()) {
		t.Fatalf("reopened plan has no start action: %v", h.tt.Texts())
	}
}

func TestReopenQualityFailuresOnlyClearsFailedStep(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	plan := roundtable.Plan{
		ID: "plan", Title: "Quality retry", Status: roundtable.PlanFailed,
		Steps: []roundtable.PlanStep{
			{ID: "implement", Title: "Implement", Owner: "role_engineering_implement_neutral_v1", Task: "Implement"},
			{ID: "verify", Title: "Verify", Owner: "role_qa_verify_conservative_v1", Task: "Verify"},
		},
		Results: []roundtable.PlanResult{
			{StepID: "implement", Status: roundtable.StepPassed, Text: "kept"},
			{StepID: "verify", Status: roundtable.StepPassed, Text: "looks fine"},
		},
		Quality: &roundtable.QualityGate{Passed: false, Failures: []roundtable.QualityFailure{{
			StepID: "verify", Field: "verdict", Message: "verify did not pass",
		}}},
	}
	if _, err := h.w.meeting.room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	h.w.reopenQualityFailures()
	h.until(t, "quality reopen", func() bool {
		snapshot := h.w.meeting.room.Snapshot()
		return snapshot.Plan != nil && snapshot.Plan.Status == roundtable.PlanDraft
	})
	reopened := h.w.meeting.room.Snapshot().Plan
	if len(reopened.Results) != 1 || reopened.Results[0].StepID != "implement" || reopened.Quality != nil {
		t.Fatalf("quality reopen = %+v", reopened)
	}
}

func TestPlanEditorKeepsDeliverablesAndChecks(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	meeting := h.w.meeting
	if meeting == nil {
		t.Fatal("meeting did not open")
	}
	plan := roundtable.Plan{ID: "plan", Title: "Editor", Status: roundtable.PlanDraft, Steps: []roundtable.PlanStep{
		{
			ID: "draft", Title: "Draft", Owner: "role_product_draft_neutral_v1", Task: "Write it",
			Deliverables: []roundtable.Deliverable{{ID: "doc", Path: "docs/plan.md"}},
			Acceptance: []roundtable.Acceptance{
				{ID: "manual", Check: roundtable.CheckManual, Text: "reads clearly"},
				{ID: "build", Check: roundtable.CheckCommand, Command: "go build ./..."},
			},
		},
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close", DependsOn: []string{"draft"}},
	}}
	h.w.openPlanEditor(&plan)
	if h.w.inspector.planDeliverables[0] != "docs/plan.md" || !strings.Contains(h.w.inspector.planChecks[0], "reads clearly") || h.w.inspector.planCommands[0] != "go build ./..." {
		t.Fatalf("editor lost deliverables or checks: %+v", h.w.inspector)
	}
	h.w.inspector.planDeliverables[0] = "docs/plan.md, testdata/sample.json"
	h.w.inspector.planChecks[0] = "reads clearly\nlinks resolve"
	h.w.inspector.planCommands[0] = "go test ./internal/roundtable"
	files := applyPlanDeliverables(h.w.planDraft.Steps[0].Deliverables, h.w.inspector.planDeliverables[0])
	checks := mergedPlanChecks(h.w.planDraft.Steps[0], h.w.inspector.planChecks[0], h.w.inspector.planCommands[0])
	if len(files) != 2 || files[0].ID != "doc" || files[1].Path != "testdata/sample.json" {
		t.Fatalf("deliverable edits = %+v", files)
	}
	if len(checks) != 3 || checks[0].Check != roundtable.CheckManual || checks[2].Check != roundtable.CheckCommand {
		t.Fatalf("acceptance edits = %+v", checks)
	}
	if checks[2].ID != "command-1" {
		t.Fatalf("edited command check has an unstable ID: %+v", checks[2])
	}
	step := h.w.planDraft.Steps[0]
	step.Deliverables = files
	h.w.inspector.planFiles[0] = "docs/plan.md, testdata/sample.json"
	fileChecks := mergeFileChecks(step, h.w.inspector.planFiles[0])
	if len(fileChecks) != 2 || fileChecks[0].Check != roundtable.CheckExists ||
		fileChecks[0].Deliverable != "doc" || fileChecks[1].Deliverable != "file-2" {
		t.Fatalf("file checks = %+v", fileChecks)
	}
}

func TestPlanEditorCanEnableParallel(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	meeting := h.w.meeting
	if meeting == nil {
		t.Fatal("meeting did not open")
	}
	plan := roundtable.Plan{ID: "plan", Title: "Parallel", Status: roundtable.PlanDraft, Steps: []roundtable.PlanStep{
		{ID: "draft", Title: "Draft", Owner: "role_product_draft_neutral_v1", Task: "Draft"},
		{ID: "research", Title: "Research", Owner: "role_research_analyze_neutral_v1", Task: "Research"},
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close", DependsOn: []string{"draft", "research"}},
	}}
	h.w.openPlanEditor(&plan)
	h.w.planDraft.Parallel = true
	h.w.savePlanDraft()
	h.until(t, "parallel flag saved", func() bool {
		snapshot := meeting.room.Snapshot()
		return snapshot.Plan != nil && snapshot.Plan.Parallel
	})
}

func TestPlanEditorCanMarkVerificationStep(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	plan := roundtable.Plan{ID: "plan", Title: "Verify", Status: roundtable.PlanDraft, Steps: []roundtable.PlanStep{
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close"},
	}}
	h.w.openPlanEditor(&plan)
	h.w.planDraft.Steps[0].Kind = roundtable.StepVerify
	if h.w.planDraft.Steps[0].Kind != roundtable.StepVerify {
		t.Fatal("verification flag was not kept on the draft")
	}
}

func TestPlanEditorAddsTemplateRoleStep(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	plan := roundtable.Plan{ID: "plan", Title: "Add", Status: roundtable.PlanDraft, Steps: []roundtable.PlanStep{
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close"},
	}}
	h.w.openPlanEditor(&plan)
	h.w.addPlanStep(roundtable.Roles()[2])
	if len(h.w.planDraft.Steps) != 2 || h.w.planDraft.Steps[1].Owner != "role_engineering_implement_neutral_v1" {
		t.Fatalf("added step = %+v", h.w.planDraft.Steps)
	}
}

func TestPlanEditorRejectsExtraSeatForSingleSeatRole(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	plan := roundtable.Plan{ID: "plan", Title: "Add", Status: roundtable.PlanDraft, Steps: []roundtable.PlanStep{
		{ID: "one", Title: "One", Owner: "role_writer_close_neutral_v1", Task: "One"},
	}}
	h.w.openPlanEditor(&plan)
	h.w.addPlanStep(roundtable.Role{
		ID: "role_writer_close_neutral_v1", Name: "Close", Version: 1, Phase: roundtable.PhaseClose,
		Capabilities: []string{roundtable.CapSynthesize}, Norms: "Close.",
	})
	if len(h.w.planDraft.Steps) != 1 || !strings.Contains(h.w.err, "cannot fill another plan seat") {
		t.Fatalf("single-seat role was added twice: steps=%+v err=%q", h.w.planDraft.Steps, h.w.err)
	}
}

func TestPlanEditorAddsNamedRoleAsDynamicStep(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	h.a.settings.AgentRoles["安全审阅"] = settings.AgentRole{Agent: "local", Prompt: "先找越权路径。"}
	h.w.openPlanEditor(&roundtable.Plan{ID: "plan", Status: roundtable.PlanDraft, Steps: []roundtable.PlanStep{
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close"},
	}})
	h.w.addDynamicPlanStep("安全审阅")
	steps := h.w.planDraft.Steps
	if len(steps) != 2 || steps[1].Dynamic == nil || steps[1].Dynamic.Name != "安全审阅" || steps[1].Dynamic.Norms != "先找越权路径。" {
		t.Fatalf("dynamic step = %+v", steps)
	}
}

func TestCreatedMeetingRunsDraftPlanWithPrefixedMembers(t *testing.T) {
	t.Setenv("FIVELEAF_DATA_DIR", t.TempDir())
	h := newRoundtableHarness(t, nil)
	meeting := h.w.meeting
	meeting.group.Members = []roundtable.Participant{
		{ID: "roundtable:role_engineering_implement_neutral_v1", Name: "Implement", Provider: "local"},
		{ID: "roundtable:role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	}
	adapter := roundtable.AdapterFunc(func(context.Context, []roundtable.Message) (roundtable.Message, error) {
		return roundtable.Message{Text: "ok"}, nil
	})
	meeting.room.SetMembers([]roundtable.Member{
		{ID: "roundtable:role_engineering_implement_neutral_v1", Name: "Implement", Enabled: true, Adapter: adapter},
		{ID: "roundtable:role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: adapter},
	})
	meeting.group.Playbook = roundtable.SerialPlaybook(
		roundtable.PlaybookStep{RoleID: "role_engineering_implement_neutral_v1", Phase: roundtable.PhaseReview, Prompt: "implement", Assignment: "Implement"},
		roundtable.PlaybookStep{RoleID: "role_writer_close_neutral_v1", Phase: roundtable.PhaseClose, Prompt: "close", Assignment: "Close"},
	)
	h.w.draftPlanFromMeeting()
	h.until(t, "draft plan", func() bool {
		return meeting.room.Snapshot().Plan != nil
	})
	h.w.confirmPlan()
	h.until(t, "running plan", func() bool {
		snapshot := meeting.room.Snapshot()
		return snapshot.Plan != nil && snapshot.Plan.Status == roundtable.PlanRunning
	})
	if err := meeting.room.Discuss(meeting.group.Topic, "Run", ""); err != nil {
		t.Fatal(err)
	}
	h.until(t, "plan run", func() bool {
		snapshot := meeting.room.Snapshot()
		return !snapshot.Busy
	})
	snapshot := meeting.room.Snapshot()
	if snapshot.Plan == nil || snapshot.Plan.Status != roundtable.PlanDone || snapshot.Error != "" {
		t.Fatalf("prefixed members did not run the plan: %+v", snapshot)
	}
}

func TestPlanInviteMakesRoleRunnable(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	meeting := h.w.meeting
	if meeting == nil {
		t.Fatal("meeting did not open")
	}
	meeting.group.Members = []roundtable.Participant{
		{ID: "agent:alpha", Name: "Alpha", Provider: "alpha"},
	}
	meeting.group.Playbook = roundtable.SerialPlaybook(
		roundtable.PlaybookStep{RoleID: "role_writer_close_neutral_v1", Phase: roundtable.PhaseClose, Prompt: "close", Assignment: "Close"},
	)
	h.w.openPlanEditor(&roundtable.Plan{ID: "plan", Status: roundtable.PlanDraft, Steps: []roundtable.PlanStep{
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close"},
	}})
	h.w.addPlanStep(roundtable.Roles()[3])
	h.until(t, "invited role", func() bool {
		return slices.ContainsFunc(meeting.group.Members, func(member roundtable.Participant) bool {
			return member.ID == "roundtable:role_qa_verify_conservative_v1"
		})
	})
	if !slices.ContainsFunc(meeting.group.Members, func(member roundtable.Participant) bool {
		return member.ID == "roundtable:role_qa_verify_conservative_v1"
	}) {
		t.Fatalf("invited role missing: %+v", meeting.group.Members)
	}
}

func TestRefreshPlanVersionsUpdatesOpenDraft(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	meeting := h.w.meeting
	plan := roundtable.Plan{ID: "plan", Status: roundtable.PlanDraft, Steps: []roundtable.PlanStep{
		{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", OwnerVersion: 0, Prompt: "old", Task: "Close"},
	}}
	if _, err := meeting.room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	h.w.openPlanEditor(&plan)
	h.w.refreshPlanVersions()
	h.until(t, "refreshed draft", func() bool {
		return h.w.planDraft != nil && h.w.planDraft.Steps[0].OwnerVersion == 1
	})
	if h.w.planDraft.Steps[0].Prompt == "old" {
		t.Fatal("open draft kept the stale prompt")
	}
}

func TestPlanEditorCanEnableDebate(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	meeting := h.w.meeting
	plan := roundtable.Plan{ID: "plan", Status: roundtable.PlanDraft, Steps: []roundtable.PlanStep{
		{ID: "a", Title: "A", Owner: "role_engineering_review_contrarian_v1", Task: "A"},
		{ID: "b", Title: "B", Owner: "role_risk_gate_guardrail_v1", Task: "B", DependsOn: []string{"a"}},
		{ID: "c", Title: "C", Owner: "role_writer_close_neutral_v1", Task: "C", DependsOn: []string{"b"}},
	}}
	h.w.openPlanEditor(&plan)
	h.w.planDraft.Debate = true
	h.w.savePlanDraft()
	h.until(t, "debate flag saved", func() bool {
		snapshot := meeting.room.Snapshot()
		return snapshot.Plan != nil && snapshot.Plan.Debate
	})
	h.w.view = roundtableViewPlan
	h.frames()
	if !h.tt.HasText(locales.RoundtablePlanModeDebate()) {
		t.Fatalf("debate mode label missing: %v", h.tt.Texts())
	}
}

func TestPlanViewShowsQualityGateErrors(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	plan := roundtable.Plan{ID: "plan", Status: roundtable.PlanFailed, Quality: &roundtable.QualityGate{
		Passed: false, Errors: []string{"step verify has no explicit pass or fail verdict"},
	}, Steps: []roundtable.PlanStep{{ID: "verify", Title: "Verify", Owner: "role_qa_verify_conservative_v1", Task: "Verify"}}}
	h.w.view = roundtableViewPlan
	if _, err := h.w.meeting.room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	h.frames()
	if !h.tt.HasText(locales.RoundtablePlanQualityErrors(strings.Join(plan.Quality.Errors, "；"))) {
		t.Fatalf("quality gate errors missing: %v", h.tt.Texts())
	}
}

func TestPlanViewShowsReviewGate(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	plan := roundtable.Plan{ID: "plan", Status: roundtable.PlanFailed, Reviewer: "role_risk_gate_guardrail_v1",
		Review: roundtable.ReviewGate{
			Reviewer: "role_risk_gate_guardrail_v1", Passed: false, Text: "fail: missing rollback evidence",
			Scores: map[string]float64{"completeness": 3, "evidence": 1, "executability": 3},
		},
		Steps: []roundtable.PlanStep{{ID: "close", Title: "Close", Owner: "role_writer_close_neutral_v1", Task: "Close"}},
	}
	h.w.view = roundtableViewPlan
	if _, err := h.w.meeting.room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	h.frames()
	if !h.tt.HasText(locales.RoundtableReviewFailed(plan.Reviewer)) || !h.tt.HasText("fail: missing rollback evidence") {
		t.Fatalf("review verdict missing: %v", h.tt.Texts())
	}
}

func TestEvidenceViewShowsRoleStats(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	plan := roundtable.Plan{ID: "plan", Status: roundtable.PlanFailed, Steps: []roundtable.PlanStep{
		{ID: "draft", Title: "Draft", Owner: "role_product_draft_neutral_v1", Task: "Draft", Fixes: 1},
	}, Results: []roundtable.PlanResult{{StepID: "draft", Status: roundtable.StepFailed}},
		DecisionOps: []roundtable.PlanDecision{{RoleID: "role_writer_close_neutral_v1", Operation: roundtable.DecisionRewrite}}}
	if _, err := h.w.meeting.room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	h.w.view = roundtableViewEvidence
	h.frames()
	if !h.tt.HasText(locales.RoundtableRoleStats()) ||
		!h.tt.HasText(locales.RoundtableRoleStatValues("1", "1", "1", "0", "0")) ||
		!h.tt.HasText(locales.RoundtableRoleStatValues("0", "0", "0", "1", "0")) {
		t.Fatalf("role stats missing: %v", h.tt.Texts())
	}
}

func TestEvidenceViewOpensMarkdownDeliverable(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	const relative = "docs/roundtable-evidence.md"
	path := h.path(relative)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# Evidence\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	plan := roundtable.Plan{ID: "plan", Status: roundtable.PlanDone, Steps: []roundtable.PlanStep{
		{ID: "draft", Title: "Draft", Owner: "role_product_draft_neutral_v1", Task: "Draft",
			Deliverables: []roundtable.Deliverable{{ID: "doc", Path: relative}}},
	}}
	if _, err := h.w.meeting.room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	h.w.view = roundtableViewEvidence
	h.frames()
	if err := h.tt.Click(relative); err != nil {
		t.Fatal(err)
	}
	h.until(t, "markdown evidence in the editor", func() bool {
		editor := h.a.activeEditor()
		return editor != nil && editor.path == path
	})
	if editor := h.a.activeEditor(); !editor.live || editor.buf.String() != "# Evidence\n" {
		t.Fatalf("markdown preview = %+v %q", editor.live, editor.buf.String())
	}
}

func TestEvidenceViewOpensMissingMarkdownDeliverableDraft(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	const relative = "docs/planned-evidence.md"
	plan := roundtable.Plan{ID: "plan", Status: roundtable.PlanDone, Steps: []roundtable.PlanStep{
		{ID: "draft", Title: "Draft", Owner: "role_product_draft_neutral_v1", Task: "Draft",
			Deliverables: []roundtable.Deliverable{{ID: "doc", Path: relative}}},
	}}
	if _, err := h.w.meeting.room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	h.w.view = roundtableViewEvidence
	h.frames()
	if err := h.tt.Click(relative); err != nil {
		t.Fatal(err)
	}
	h.until(t, "missing markdown evidence report", func() bool {
		editor := h.a.activeEditor()
		return editor != nil && editor.document.path == "" && strings.Contains(editor.buf.String(), relative)
	})
	editor := h.a.activeEditor()
	if editor.document.dirty() || !strings.Contains(editor.buf.String(), "尚未生成") {
		t.Fatalf("planned markdown deliverable report = %q", editor.buf.String())
	}
	if !isMarkdown(editor.document) || !editor.live || !strings.EqualFold(highlight.Name(editor.document.hl.Lexer()), "markdown") {
		t.Fatalf("planned markdown deliverable is not rendered as markdown: path=%q live=%v lexer=%q",
			editor.document.path, editor.live, highlight.Name(editor.document.hl.Lexer()))
	}
}

func TestEvidenceViewFileButtonHoverStaysCompact(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	const relative = "docs/roundtable-evidence.md"
	plan := roundtable.Plan{ID: "plan", Status: roundtable.PlanDone, Steps: []roundtable.PlanStep{
		{ID: "draft", Title: "Draft", Owner: "role_product_draft_neutral_v1", Task: "Draft",
			Deliverables: []roundtable.Deliverable{{ID: "doc", Path: relative}}},
	}}
	if _, err := h.w.meeting.room.SetPlan(plan); err != nil {
		t.Fatal(err)
	}
	h.w.view = roundtableViewEvidence
	h.frames()
	label, ok := h.tt.Find(relative)
	if !ok {
		t.Fatalf("evidence file button is missing: %v", h.tt.Texts())
	}
	if label.W > 360 {
		t.Fatalf("evidence file button spans the full row: %.1f", label.W)
	}
}

func TestReflectionSuggestionOpensVersionedTemplateEditor(t *testing.T) {
	ph := prefsRoleHarness(t)
	template := settings.RoleTemplate{
		ID: "role_security_review_v1", Name: "Security review", Version: 1, Status: "active",
		Phase: "gate", Capabilities: []string{"verify"}, Modes: []string{"serial"}, Norms: "Check evidence.",
	}
	ph.m.s.RoleTemplates[template.ID] = template
	ph.m.reload(ph.m.s.Prefs)
	w := newRoundtableWindow(ph.a, nil)
	w.openReflectionTemplate(roundtable.ReflectionSuggestion{RoleID: template.ID, Version: 1, Reason: "retry"})
	if len(ph.a.host.(*fakeHost).settingsShown) == 0 {
		t.Fatal("reflection suggestion did not open settings")
	}
}

func TestSetDynamicReviewerReplacesPreviousStep(t *testing.T) {
	first := &roundtable.DynamicRole{ID: "role_dynamic_one_v1", Name: "One", Phase: roundtable.PhaseGate, Norms: "one", Caps: []string{roundtable.CapVerify}}
	second := &roundtable.DynamicRole{ID: "role_dynamic_two_v1", Name: "Two", Phase: roundtable.PhaseGate, Norms: "two", Caps: []string{roundtable.CapVerify}}
	plan := roundtable.Plan{ID: "plan", Reviewer: first.ID, Steps: []roundtable.PlanStep{{
		ID: "review-1", Title: "One", Owner: first.ID, Task: "Review", Prompt: first.Norms,
		Dynamic: first, Kind: roundtable.StepVerify,
	}}}
	setDynamicReviewer(&plan, second)
	if plan.Reviewer != second.ID || len(plan.Steps) != 1 || plan.Steps[0].Owner != second.ID || plan.Steps[0].Dynamic != second {
		t.Fatalf("dynamic reviewer replacement = %+v", plan)
	}
	setDynamicReviewer(&plan, second)
	if len(plan.Steps) != 1 {
		t.Fatalf("re-selecting a dynamic reviewer added another step: %+v", plan.Steps)
	}
}

func TestAskChairForPlanCreatesValidatedDraft(t *testing.T) {
	reply := "```json\n" + `{"title":"Release plan","reviewer":"role_risk_gate_guardrail_v1","steps":[{"id":"draft","title":"Draft","owner":"role_product_draft_neutral_v1","task":"Draft the change","acceptance":[{"id":"a","check":"manual","text":"drafted"}]},{"id":"review","title":"Review","owner":"role_engineering_review_contrarian_v1","task":"Review it","dependsOn":["draft"],"acceptance":[{"id":"b","check":"manual","text":"reviewed"}]},{"id":"verify","title":"Verify","owner":"role_qa_verify_conservative_v1","task":"Verify it","dependsOn":["review"],"acceptance":[{"id":"c","check":"manual","text":"verified"}]},{"id":"close","title":"Close","owner":"role_writer_close_neutral_v1","task":"Close it","dependsOn":["verify"],"acceptance":[{"id":"d","check":"manual","text":"closed"}]}]}` + "\n```"
	h := newRoundtableHarness(t, roundtable.AdapterFunc(func(context.Context, []roundtable.Message) (roundtable.Message, error) {
		return roundtable.Message{Text: reply}, nil
	}))
	meeting := h.w.meeting
	if meeting == nil {
		t.Fatal("meeting did not open")
	}
	h.w.askChairForPlan()
	h.until(t, "chair plan", func() bool {
		snapshot := meeting.room.Snapshot()
		return snapshot.Plan != nil
	})
	plan := meeting.room.Snapshot().Plan
	if plan == nil || plan.Title != "Release plan" || len(plan.Steps) != 4 || plan.Reviewer != "role_risk_gate_guardrail_v1" {
		t.Fatalf("chair plan = %+v", plan)
	}
	if plan.Steps[0].OwnerVersion != 1 || plan.Steps[0].Prompt == "" || plan.Steps[0].Kind == roundtable.StepVerify {
		t.Fatalf("chair plan lost template contract: %+v", plan.Steps[0])
	}
	if plan.Source != reply {
		t.Fatalf("chair plan did not keep its source card: %q", plan.Source)
	}
}

func TestAskChairForPlanKeepsReplyAndErrorOnScreen(t *testing.T) {
	reply := "No plan here"
	h := newRoundtableHarness(t, roundtable.AdapterFunc(func(context.Context, []roundtable.Message) (roundtable.Message, error) {
		return roundtable.Message{Text: reply}, nil
	}))
	h.w.askChairForPlan()
	h.until(t, "chair failure", func() bool { return h.w.err != "" })
	h.w.view = roundtableViewPlan
	h.frames()
	if h.w.planReply != reply {
		t.Fatalf("chair reply = %q", h.w.planReply)
	}
	if !h.tt.HasText(reply) || !h.tt.HasText(h.w.err) {
		t.Fatalf("plan page hid the chair reply or error: %v", h.tt.Texts())
	}
}

func TestAskChairForPlanDropsAnEmptyCommand(t *testing.T) {
	reply := "```json\n" + `{"title":"Check","steps":[{"id":"step-1","title":"Draft","owner":"role_product_draft_neutral_v1","task":"Draft","acceptance":[{"id":"a","check":"manual","text":"drafted"}]},{"id":"step-2","title":"Close","owner":"role_writer_close_neutral_v1","task":"Close","dependsOn":["step-1"],"acceptance":[{"id":"b","check":"command","text":"reviewed"}]}]}` + "\n```"
	h := newRoundtableHarness(t, roundtable.AdapterFunc(func(context.Context, []roundtable.Message) (roundtable.Message, error) {
		return roundtable.Message{Text: reply}, nil
	}))
	h.w.askChairForPlan()
	h.until(t, "chair plan with empty command", func() bool { return h.w.meeting.room.Snapshot().Plan != nil })
	plan := h.w.meeting.room.Snapshot().Plan
	if check := plan.Steps[1].Acceptance[0]; check.Check != roundtable.CheckManual || check.Text != "reviewed" {
		t.Fatalf("empty command was not normalized: %+v", check)
	}
}

func TestAskChairForPlanSeesBoardAndRoleContracts(t *testing.T) {
	reply := "```json\n" + `{"title":"Board plan","steps":[{"id":"draft","title":"Draft","owner":"role_product_draft_neutral_v1","task":"Draft","acceptance":[{"id":"a","check":"manual","text":"drafted"}]},{"id":"close","title":"Close","owner":"role_writer_close_neutral_v1","task":"Close","dependsOn":["draft"],"acceptance":[{"id":"b","check":"manual","text":"closed"}]}]}` + "\n```"
	var prompt string
	h := newRoundtableHarness(t, roundtable.AdapterFunc(func(_ context.Context, messages []roundtable.Message) (roundtable.Message, error) {
		prompt = messages[len(messages)-1].Text
		return roundtable.Message{Text: reply}, nil
	}))
	h.w.draft = "Use the pinned evidence"
	h.w.askChairForPlan()
	h.until(t, "chair plan", func() bool { return h.w.meeting.room.Snapshot().Plan != nil })
	for _, want := range []string{"phase=close", "expects=decision,evidence,conflicts", "Goal: Use the pinned evidence"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("chair prompt lacks %q: %s", want, prompt)
		}
	}
}

func TestAskChairForPlanMatchesTagsWithoutOwner(t *testing.T) {
	reply := "```json\n" + `{"title":"Tag plan","steps":[{"id":"draft","title":"Draft","phase":"draft","capabilities":["diverge"],"task":"Draft the change","acceptance":[{"id":"a","check":"manual","text":"drafted"}]},{"id":"close","title":"Close","phase":"close","capabilities":["synthesize"],"task":"Close it","dependsOn":["draft"],"acceptance":[{"id":"b","check":"manual","text":"closed"}]}]}` + "\n```"
	h := newRoundtableHarness(t, roundtable.AdapterFunc(func(context.Context, []roundtable.Message) (roundtable.Message, error) {
		return roundtable.Message{Text: reply}, nil
	}))
	h.w.askChairForPlan()
	h.until(t, "tag plan", func() bool { return h.w.meeting.room.Snapshot().Plan != nil })
	plan := h.w.meeting.room.Snapshot().Plan
	if plan == nil || len(plan.Steps) != 2 || plan.Steps[0].Owner != "role_product_draft_neutral_v1" ||
		plan.Steps[1].Owner != "role_writer_close_neutral_v1" {
		t.Fatalf("tag plan = %+v", plan)
	}
}

func TestAskChairForPlanCarriesSeatCanary(t *testing.T) {
	reply := "```json\n" + `{"title":"Canary","steps":[{"id":"draft","title":"Draft","owner":"role_product_draft_neutral_v1","task":"Draft","acceptance":[{"id":"a","check":"manual","text":"drafted"}]},{"id":"close","title":"Close","owner":"role_writer_close_neutral_v1","task":"Close","dependsOn":["draft"],"acceptance":[{"id":"b","check":"manual","text":"closed"}]}]}` + "\n```"
	h := newRoundtableHarness(t, roundtable.AdapterFunc(func(context.Context, []roundtable.Message) (roundtable.Message, error) {
		return roundtable.Message{Text: reply}, nil
	}))
	preset, ok := presetForRoundtableRole("role_product_draft_neutral_v1")
	if !ok {
		t.Fatal("missing draft preset")
	}
	h.a.settings.AgentRolePresets[preset.id] = settings.AgentRoleOverride{
		Agent: "alpha", Version: 2, CanaryPercent: 25,
		VersionLog: []settings.RoleVersionRecord{{Version: 1}},
	}
	h.w.askChairForPlan()
	h.until(t, "canary plan", func() bool { return h.w.meeting.room.Snapshot().Plan != nil })
	plan := h.w.meeting.room.Snapshot().Plan
	if plan == nil || plan.Steps[0].OwnerVersion != 1 || plan.Steps[0].Canary != 2 || plan.Steps[0].CanaryPercent != 25 {
		t.Fatalf("canary plan = %+v", plan)
	}
}

func TestCanaryKeepsStablePromptSnapshot(t *testing.T) {
	reply := "```json\n" + `{"title":"Canary","steps":[{"id":"draft","title":"Draft","owner":"role_product_draft_neutral_v1","task":"Draft","acceptance":[{"id":"a","check":"manual","text":"drafted"}]},{"id":"close","title":"Close","owner":"role_writer_close_neutral_v1","task":"Close","dependsOn":["draft"],"acceptance":[{"id":"b","check":"manual","text":"closed"}]}]}` + "\n```"
	h := newRoundtableHarness(t, roundtable.AdapterFunc(func(context.Context, []roundtable.Message) (roundtable.Message, error) {
		return roundtable.Message{Text: reply}, nil
	}))
	preset, ok := presetForRoundtableRole("role_product_draft_neutral_v1")
	if !ok {
		t.Fatal("missing draft preset")
	}
	stable := "stable prompt"
	h.a.settings.AgentRolePresets[preset.id] = settings.AgentRoleOverride{
		Agent: "alpha", Version: 2, CanaryPercent: 25, Prompt: ptr("trial prompt"),
		VersionLog: []settings.RoleVersionRecord{{Version: 1, Prompt: &stable}},
	}
	h.w.askChairForPlan()
	h.until(t, "canary plan", func() bool { return h.w.meeting.room.Snapshot().Plan != nil })
	plan := h.w.meeting.room.Snapshot().Plan
	if plan == nil || plan.Steps[0].CanaryStable != 1 || plan.Steps[0].Prompt != stable || plan.Steps[0].CanaryPrompt != "trial prompt" {
		t.Fatalf("canary stable snapshot = %+v", plan)
	}
}

func TestAutoRollbackChangesSeatAndCanRunOnce(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	preset, ok := presetForRoundtableRole("role_product_draft_neutral_v1")
	if !ok {
		t.Fatal("missing draft preset")
	}
	h.a.settings.AgentRolePresets[preset.id] = settings.AgentRoleOverride{
		Agent: "alpha", Model: "model-b", Version: 2, CanaryPercent: 25,
		VersionLog: []settings.RoleVersionRecord{{Version: 1, Model: "model-a"}},
	}
	plan := roundtable.Plan{ID: "plan", Status: roundtable.PlanPaused, Steps: []roundtable.PlanStep{{
		ID: "draft", Title: "Draft", Owner: "role_product_draft_neutral_v1", Task: "draft",
		Canary: 2, CanaryPercent: 25, CanaryStable: 1,
	}}}
	snapshot := roundtable.Snapshot{Plan: &plan}
	h.w.autoRollbackCanary(snapshot)
	if !h.w.autoRolledBack {
		t.Fatal("canary rollback did not complete")
	}
	if binding := h.a.settings.AgentRolePresets[preset.id]; binding.Version != 1 || binding.CanaryPercent != 0 {
		t.Fatalf("seat was not rolled back: %+v", binding)
	}
	if h.w.err != "" {
		t.Fatalf("rollback wrote an error: %v", h.w.err)
	}
}

func ptr(value string) *string { return &value }

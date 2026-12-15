package roundtable

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func playbookAnswer(roleID string) Adapter {
	return AdapterFunc(func(_ context.Context, messages []Message) (Message, error) {
		if len(messages) == 0 || !strings.Contains(messages[len(messages)-1].Text, "Role: "+roleID) {
			return Message{Text: "missing role prompt"}, nil
		}
		return Message{Text: roleID + " finding"}, nil
	})
}

func TestSerialPlaybookSeesOnlyItsOwnBrief(t *testing.T) {
	steps := []PlaybookStep{
		{RoleID: "role_product_draft_neutral_v1", Phase: PhaseDraft, Prompt: "draft role"},
		{RoleID: "role_engineering_review_contrarian_v1", Phase: PhaseReview, Prompt: "review role"},
		{RoleID: "role_writer_close_neutral_v1", Phase: PhaseClose, Prompt: "close role"},
	}
	var seen []string
	members := make([]Member, 0, len(steps))
	for _, step := range steps {
		step := step
		members = append(members, Member{ID: step.RoleID, Name: step.RoleID, Enabled: true, Adapter: AdapterFunc(func(_ context.Context, messages []Message) (Message, error) {
			if len(messages) != 1 || strings.Contains(messages[0].Text, "Earlier public meeting conversation") {
				t.Errorf("step %s received shared history: %+v", step.RoleID, messages)
			}
			seen = append(seen, step.RoleID+": "+messages[0].Text)
			return Message{Text: step.RoleID + " finding"}, nil
		})})
	}
	room := New(members, Options{})
	t.Cleanup(room.Close)
	if _, ok := LookupRole("role_product_draft_neutral_v1"); !ok {
		t.Fatal("missing draft seed role")
	}
	if err := room.DiscussPlaybook("Review", "Check the estimate", "", Playbook{Mode: PlaybookSerial, Steps: steps}); err != nil {
		t.Fatal(err)
	}
	snapshot := awaitRoom(t, room, func(snapshot Snapshot) bool {
		return !snapshot.Busy && slices.ContainsFunc(snapshot.Messages, func(message Message) bool {
			return message.AgentID == steps[2].RoleID
		})
	})
	if len(seen) != 3 || !strings.Contains(seen[1], "Upstream handoff: ") || !strings.Contains(seen[1], steps[0].RoleID+" finding") ||
		!strings.Contains(seen[2], "Upstream handoff: ") || !strings.Contains(seen[2], steps[1].RoleID+" finding") {
		t.Fatalf("handoff did not follow the steps in order: %q", seen)
	}
	last := snapshot.Messages[len(snapshot.Messages)-1]
	if last.Text != steps[2].RoleID+" finding" || last.AgentID != steps[2].RoleID {
		t.Fatalf("final answer = %+v", last)
	}
}

func TestRoleIndexMatchesClosedTags(t *testing.T) {
	byPhase := MatchRolesWithMode(MatchAll, PhaseReview, []string{CapVerify}, ModeSerial, nil)
	if len(byPhase) != 1 || byPhase[0].ID != "role_qa_verify_conservative_v1" {
		t.Fatalf("phase+capability index = %+v", byPhase)
	}
	anyCapability := MatchRolesWithMode(MatchAny, PhaseReview, []string{CapImplement, CapCritique}, ModeSerial, nil)
	if len(anyCapability) != 2 || anyCapability[0].ID != "role_engineering_implement_neutral_v1" ||
		anyCapability[1].ID != "role_engineering_review_contrarian_v1" {
		t.Fatalf("any-capability index = %+v", anyCapability)
	}
	excluded := MatchRolesWithMode(MatchAll, PhaseReview, nil, ModeSerial, []string{"role_engineering_implement_neutral_v1"})
	if slices.ContainsFunc(excluded, func(role Role) bool { return role.ID == "role_engineering_implement_neutral_v1" }) {
		t.Fatalf("excluded role returned: %+v", excluded)
	}
	byStance := RolesByStance(StanceContrarian)
	if len(byStance) != 1 || byStance[0].ID != "role_engineering_review_contrarian_v1" {
		t.Fatalf("stance index = %+v", byStance)
	}
}

func TestPlaybookStopsOnUnavailableRole(t *testing.T) {
	room := New([]Member{
		{ID: "role_product_draft_neutral_v1", Enabled: true, Adapter: answer("draft")},
		{ID: "role_writer_close_neutral_v1", Enabled: false},
	}, Options{})
	t.Cleanup(room.Close)
	err := room.DiscussPlaybook("Review", "Check", "", Playbook{Mode: PlaybookSerial, Steps: []PlaybookStep{
		{RoleID: "role_product_draft_neutral_v1", Phase: PhaseDraft, Prompt: "draft role"},
		{RoleID: "role_writer_close_neutral_v1", Phase: PhaseClose, Prompt: "close role"},
	}})
	if err != nil && !slices.Contains([]error{ErrPlaybookUnavailable, ErrUnknownAgent}, err) {
		t.Fatalf("unexpected error: %v", err)
	}
	if message := unavailableStepError(&discussion{playbook: &Playbook{Mode: PlaybookSerial, Steps: []PlaybookStep{
		{RoleID: "role_writer_close_neutral_v1", Phase: PhaseClose, Prompt: "close role"},
	}}}); !strings.Contains(message, "phase=close") || !strings.Contains(message, "cap=synthesize") {
		t.Fatalf("unavailable message does not name the closed tags: %q", message)
	}
}

func TestDiscussRefusesPartialPlaybookMembers(t *testing.T) {
	room := New([]Member{
		{ID: ModeratorID, Enabled: true, Adapter: answer("conclusion")},
		{ID: "role_product_draft_neutral_v1", Enabled: true, Adapter: answer("draft")},
	}, Options{})
	t.Cleanup(room.Close)
	playbook := Playbook{Mode: PlaybookSerial, Steps: []PlaybookStep{
		{RoleID: "role_product_draft_neutral_v1", Phase: PhaseDraft, Prompt: "draft role"},
		{RoleID: "role_writer_close_neutral_v1", Phase: PhaseClose, Prompt: "close role"},
	}}
	room.playbook = &playbook
	if err := room.Discuss("Review", "Check", ""); err != nil {
		t.Fatal(err)
	}
	snapshot := awaitRoom(t, room, func(snapshot Snapshot) bool { return !snapshot.Busy })
	if slices.ContainsFunc(snapshot.Messages, func(message Message) bool {
		return message.Task != nil && message.Task.Playbook != ""
	}) {
		t.Fatalf("a partial playbook started: %+v", snapshot.Messages)
	}
}

func TestPlaybookRejectsUnavailableFirstStepBeforeRecording(t *testing.T) {
	room := New([]Member{
		{ID: "role_product_draft_neutral_v1", Enabled: false},
		{ID: "role_writer_close_neutral_v1", Enabled: true, Adapter: answer("close")},
	}, Options{})
	t.Cleanup(room.Close)
	err := room.DiscussPlaybook("Review", "Check", "", Playbook{Mode: PlaybookSerial, Steps: []PlaybookStep{
		{RoleID: "role_product_draft_neutral_v1", Phase: PhaseDraft, Prompt: "draft role"},
		{RoleID: "role_writer_close_neutral_v1", Phase: PhaseClose, Prompt: "close role"},
	}})
	if !errors.Is(err, ErrPlaybookUnavailable) {
		t.Fatalf("unexpected error: %v", err)
	}
	if snapshot := room.Snapshot(); len(snapshot.Messages) != 0 || snapshot.Busy {
		t.Fatalf("a failed preflight recorded a message: %+v", snapshot)
	}
}

func TestInstalledRoleStatusAndUpgrade(t *testing.T) {
	t.Cleanup(func() { SetInstalledRoles(nil) })
	custom := Role{
		ID: "role_security_review_v1", Name: "Security", Version: 1, Status: RoleActive,
		Phase: PhaseGate, Capabilities: []string{CapVerify}, Modes: []string{ModeSerial}, Norms: "v1",
	}
	SetInstalledRoles([]Role{custom})
	if role, ok := LookupRole(custom.ID); !ok || role.Norms != "v1" {
		t.Fatalf("installed role = %+v, %t", role, ok)
	}
	custom.Version, custom.Norms, custom.Status = 2, "v2", RoleDeprecated
	SetInstalledRoles([]Role{custom})
	if role, ok := LookupRole(custom.ID); !ok || role.Version != 2 {
		t.Fatalf("deprecated role must stay resolvable: %+v, %t", role, ok)
	}
	if slices.ContainsFunc(Roles(), func(role Role) bool { return role.ID == custom.ID }) {
		t.Fatal("deprecated role was offered for a new step")
	}
}

func TestRoleLookupUsesNewestFamilyVersion(t *testing.T) {
	t.Cleanup(func() { SetInstalledRoles(nil) })
	v1 := Role{
		ID: "role_security_review_v1", Name: "Security v1", Version: 1, Status: RoleActive,
		Phase: PhaseGate, Capabilities: []string{CapVerify}, Modes: []string{ModeSerial}, Norms: "v1",
	}
	v2 := v1
	v2.ID, v2.Version, v2.Norms = "role_security_review_v2", 2, "v2"
	SetInstalledRoles([]Role{v1, v2})
	if selected, ok := LookupRole(v1.ID); !ok || selected.ID != v2.ID {
		t.Fatalf("family lookup did not resolve to the current version: %+v, %t", selected, ok)
	}
	if old, ok := LookupRoleExact(v1.ID); !ok || old.Norms != "v1" {
		t.Fatalf("historical exact lookup was lost: %+v, %t", old, ok)
	}
}

func TestModeratorIsNotASelectableBusinessRole(t *testing.T) {
	if slices.ContainsFunc(Roles(), func(role Role) bool { return role.ID == "role_moderator_plan_neutral_v1" }) {
		t.Fatal("the fixed meeting chair was offered as a business role")
	}
	if role, ok := LookupRole("role_moderator_plan_neutral_v1"); !ok || role.ClosesTurn {
		t.Fatalf("the chair seed changed its scheduling rule: %+v, %t", role, ok)
	}
}

func TestDraftRoleIsNotSelectable(t *testing.T) {
	t.Cleanup(func() { SetInstalledRoles(nil) })
	draft := Role{ID: "role_draft_review_v1", Name: "Draft review", Version: 1, Status: RoleDraft,
		Phase: PhaseReview, Capabilities: []string{CapVerify}, Modes: []string{ModeSerial}, Norms: "check"}
	SetInstalledRoles([]Role{draft})
	if slices.ContainsFunc(Roles(), func(role Role) bool { return role.ID == draft.ID }) {
		t.Fatal("a draft template was offered for a new plan")
	}
	if _, ok := LookupRole(draft.ID); !ok {
		t.Fatal("a saved plan must still resolve its draft template by ID")
	}
}

func TestParallelBatchRejectsRoleWithoutExplicitSafety(t *testing.T) {
	t.Cleanup(func() { SetInstalledRoles(nil) })
	unsafe := Role{ID: "role_unsafe_parallel_v1", Name: "Unsafe parallel", Version: 1, Status: RoleActive,
		Phase: PhaseReview, Capabilities: []string{CapCritique}, Modes: []string{ModeSerial, ModeParallel}, Norms: "review"}
	SetInstalledRoles([]Role{unsafe})
	playbook := Playbook{Mode: PlaybookParallel, Steps: []PlaybookStep{
		{RoleID: unsafe.ID, Phase: PhaseReview, Prompt: "review", Batch: 0, BatchSize: 2},
		{RoleID: "role_writer_close_neutral_v1", Phase: PhaseClose, Prompt: "close", Batch: 1},
	}}
	if err := playbook.Validate(); err == nil {
		t.Fatal("a role without explicit parallel safety joined a parallel batch")
	}
}

func TestPlaybookRejectsRepeatedCloseRole(t *testing.T) {
	playbook := Playbook{Mode: PlaybookSerial, Steps: []PlaybookStep{
		{RoleID: "role_writer_close_neutral_v1", Phase: PhaseClose, Prompt: "close"},
		{RoleID: "role_writer_close_neutral_v1", Phase: PhaseClose, Prompt: "close again"},
	}}
	if err := playbook.Validate(); err == nil {
		t.Fatal("accepted two closing seats for one role")
	}
}

func TestPlaybookAllowsRepeatedMultiSeatRole(t *testing.T) {
	playbook := Playbook{Mode: PlaybookSerial, Steps: []PlaybookStep{
		{RoleID: "role_research_analyze_neutral_v1", Phase: PhaseAnalyze, Prompt: "research"},
		{RoleID: "role_research_analyze_neutral_v1", Phase: PhaseAnalyze, Prompt: "research again"},
		{RoleID: "role_writer_close_neutral_v1", Phase: PhaseClose, Prompt: "close"},
	}}
	if err := playbook.Validate(); err != nil {
		t.Fatalf("multi-seat role was rejected: %v", err)
	}
}

func TestInstallRoleSharesTemplateContract(t *testing.T) {
	role := Role{ID: "role_security_review_v1", Name: "Security review", Version: 1, Status: RoleActive,
		Phase: PhaseGate, Capabilities: []string{CapVerify}, Modes: []string{ModeSerial}, Norms: "Check evidence."}
	if err := InstallRole(role); err == nil {
		t.Fatal("registry accepted a template without a forbidden rule")
	}
	role.Forbidden = []string{"Do not rewrite the decision."}
	role.Name = "安全·审阅·把关"
	if err := InstallRole(role); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { SetInstalledRoles(nil) })
}

func TestRoleSchedulingMetadataIsClosed(t *testing.T) {
	if !slices.ContainsFunc(seedRoles[:], func(role Role) bool { return role.ClosesTurn && role.Phase == PhaseClose }) {
		t.Fatal("no closing role marks its turn boundary")
	}
	for _, role := range seedRoles {
		if role.HasCapability(CapImplement) && role.MultiSeat && role.SupportsMode(ModeParallel) && role.ParallelSafe {
			t.Fatalf("implementer %q is schedulable as a parallel multi-seat role", role.ID)
		}
	}
}

func TestBlackboardShowsPhasesConflictsAndDecision(t *testing.T) {
	start := time.Now()
	snapshot := Snapshot{Messages: []Message{
		{ID: "turn", Role: "user", Text: "Check the index", Time: start},
		{ID: "draft", Role: "assistant", AgentID: "role_product_draft_neutral_v1", Name: "Draft", Text: "Try the local index", Time: start.Add(time.Second),
			Task: &Task{TurnID: "turn", Stage: Work, PlaybookPhase: PhaseDraft, Status: Completed}},
		{ID: "review", Role: "assistant", AgentID: "role_engineering_review_contrarian_v1", Name: "Review", Text: "冲突: migration has no rollback\n未决: measure the rebuild", Time: start.Add(2 * time.Second),
			Task: &Task{TurnID: "turn", Stage: Work, PlaybookPhase: PhaseReview, Status: Completed}},
		{ID: "close", Role: "assistant", AgentID: "role_writer_close_neutral_v1", Name: "Close", Text: "决定：先写回滚路径。", Time: start.Add(3 * time.Second),
			Task: &Task{TurnID: "turn", Stage: Conclusion, PlaybookPhase: PhaseClose, Status: Completed}},
	}}
	board := BuildBlackboard(snapshot)
	if len(board.Rows) != 3 || board.Decision != "决定：先写回滚路径。" || board.DecisionBy != "Close" {
		t.Fatalf("board rows or decision = %+v", board)
	}
	if len(board.Conflicts) != 1 || len(board.Open) != 1 || board.Rows[0].Instance != "role_product_draft_neutral_v1@r1#s1" {
		t.Fatalf("board conflicts or instance = %+v", board)
	}
}

func TestBlackboardLegacyTaskUsesFirstRoundInstance(t *testing.T) {
	board := BuildBlackboard(Snapshot{Messages: []Message{
		{ID: "review", Role: "assistant", AgentID: "preset:review", Name: "Review", Text: "finding", Time: time.Now(),
			Task: &Task{Stage: Work, PlaybookPhase: PhaseReview, Status: Completed}},
	}})
	if len(board.Rows) != 1 || board.Rows[0].Instance != "review@r1#s1" {
		t.Fatalf("legacy instance = %+v", board.Rows)
	}
}

func TestConflictPositionsKeepBothSides(t *testing.T) {
	board := Blackboard{}
	collectBoardMarks(&board, "Conflict: local index\nPosition: local index is faster | evidence: benchmark.md\nPosition: local index misses deletes | evidence: repro.sh", "role_engineering_review_contrarian_v1@r1#s1")
	if len(board.Conflicts) != 1 || len(board.Conflicts[0].Positions) != 2 {
		t.Fatalf("positions = %+v", board.Conflicts)
	}
	first, second := board.Conflicts[0].Positions[0], board.Conflicts[0].Positions[1]
	if first.Claim != "local index is faster" || first.Evidence != "benchmark.md" || second.Claim != "local index misses deletes" || second.Evidence != "repro.sh" {
		t.Fatalf("position content = %+v", board.Conflicts[0].Positions)
	}
	if excerpt := BoardExcerpt(board, PhaseClose, "role_writer_close_neutral_v1", 3); !strings.Contains(excerpt, "local index is faster") || !strings.Contains(excerpt, "benchmark.md") {
		t.Fatalf("close excerpt lost positions: %q", excerpt)
	}
}

func TestBoardExcerptFiltersByPhase(t *testing.T) {
	board := Blackboard{
		Goal: "Ship it",
		Rows: []BlackboardRow{
			{Phase: PhaseDraft, RoleID: "role_product_draft_neutral_v1", Name: "Draft", Text: "draft finding"},
			{Phase: PhaseReview, RoleID: "role_qa_verify_conservative_v1", Name: "Verify", Text: "verify finding"},
			{Phase: PhaseReview, RoleID: "role_engineering_review_contrarian_v1", Name: "Review", Text: "review finding"},
			{Phase: PhaseGate, RoleID: "role_risk_gate_guardrail_v1", Name: "Gate", Text: "gate finding"},
		},
		Conflicts: []BlackboardConflict{{Text: "conflict A"}},
		Open:      []string{"open A"},
		Decision:  "decision A",
	}
	if excerpt := BoardExcerpt(board, PhaseReview, "role_qa_verify_conservative_v1", 3); strings.Contains(excerpt, "review finding") || !strings.Contains(excerpt, "draft finding") || !strings.Contains(excerpt, "verify finding") || !strings.Contains(excerpt, "conflict A") {
		t.Fatalf("review excerpt leaked a peer draft or lost its input: %q", excerpt)
	}
	if excerpt := BoardExcerpt(board, PhaseDraft, "role_product_draft_neutral_v1", 3); strings.Contains(excerpt, "finding") {
		t.Fatalf("draft excerpt should only carry the goal: %q", excerpt)
	}
	if excerpt := BoardExcerpt(board, PhaseGate, "role_risk_gate_guardrail_v1", 3); !strings.Contains(excerpt, "conflict A") ||
		!strings.Contains(excerpt, "verify finding") || !strings.Contains(excerpt, "gate finding") {
		t.Fatalf("gate excerpt = %q", excerpt)
	}
	if excerpt := BoardExcerpt(board, PhaseClose, "role_writer_close_neutral_v1", 3); !strings.Contains(excerpt, "decision A") || !strings.Contains(excerpt, "open A") {
		t.Fatalf("close excerpt = %q", excerpt)
	}
}

func TestBoardConflictsResolveWithoutDuplicates(t *testing.T) {
	snapshot := Snapshot{Messages: []Message{
		{ID: "user", Role: "user", Text: "Ship"},
		{ID: "task-1", Role: "assistant", Name: "Review", Text: "Conflict: use a local index\nConflict: keep the server query", Time: time.Now(),
			Task: &Task{TurnID: "user", PlaybookPhase: PhaseReview, RoleID: "role_engineering_review_contrarian_v1", Status: Completed}},
		{ID: "task-2", Role: "assistant", Name: "Close", Text: "Resolved: local index\nResolved: server query", Time: time.Now().Add(time.Second),
			Task: &Task{TurnID: "user", PlaybookPhase: PhaseClose, RoleID: "role_writer_close_neutral_v1", Status: Completed}},
	}}
	board := BuildBlackboard(snapshot)
	if len(board.Conflicts) != 2 || board.Conflicts[0].Status != ConflictResolved || board.Conflicts[1].Status != ConflictResolved {
		t.Fatalf("resolved conflicts = %+v", board.Conflicts)
	}
	excerpt := BoardExcerpt(board, PhaseGate, "role_risk_gate_guardrail_v1", 3)
	if !strings.Contains(excerpt, "Conflict (resolved):") || !strings.Contains(excerpt, "local index") {
		t.Fatalf("gate excerpt lost the conflict status: %q", excerpt)
	}
}

func TestUnmatchedConflictResolutionDoesNotGuess(t *testing.T) {
	snapshot := Snapshot{Messages: []Message{
		{ID: "user", Role: "user", Text: "Ship"},
		{ID: "one", Role: "assistant", Name: "Review", Text: "Conflict: use a local index", Time: time.Now(),
			Task: &Task{TurnID: "user", PlaybookPhase: PhaseReview, RoleID: "role_engineering_review_contrarian_v1", Status: Completed}},
		{ID: "two", Role: "assistant", Name: "Close", Text: "Resolved: a different topic", Time: time.Now().Add(time.Second),
			Task: &Task{TurnID: "user", PlaybookPhase: PhaseClose, RoleID: "role_writer_close_neutral_v1", Status: Completed}},
	}}
	board := BuildBlackboard(snapshot)
	if len(board.Conflicts) != 1 || board.Conflicts[0].Status != ConflictOpen {
		t.Fatalf("unmatched resolution changed the conflict: %+v", board.Conflicts)
	}
}

func TestBlackboardPersistsAcrossReopen(t *testing.T) {
	root, data := t.TempDir(), t.TempDir()
	lib, err := ProjectLibrary(data, root)
	if err != nil {
		t.Fatal(err)
	}
	group, err := lib.CreateWithPlaybook("Persist", []Participant{
		{ID: "role_engineering_review_contrarian_v1", Name: "Review", Provider: "local"},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Provider: "local"},
	}, false, &Playbook{Mode: PlaybookSerial, Steps: []PlaybookStep{
		{RoleID: "role_engineering_review_contrarian_v1", Phase: PhaseReview, Prompt: "review"},
		{RoleID: "role_writer_close_neutral_v1", Phase: PhaseClose, Prompt: "close"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	members := []Member{
		{ID: "role_engineering_review_contrarian_v1", Name: "Review", Enabled: true, Adapter: answer("Conflict: use a local index")},
		{ID: "role_writer_close_neutral_v1", Name: "Close", Enabled: true, Adapter: answer("Resolved: use a local index\nDecision: ship it")},
	}
	room, err := lib.OpenRoom(group, members)
	if err != nil {
		t.Fatal(err)
	}
	if err := room.Discuss("Persist", "Ship it", ""); err != nil {
		t.Fatal(err)
	}
	awaitRoom(t, room, func(snapshot Snapshot) bool { return !snapshot.Busy })
	if snapshot := room.Snapshot(); len(snapshot.Blackboard) != 2 {
		t.Fatalf("board was not written: %+v", snapshot.Blackboard)
	}
	room.Close()
	reopened, err := lib.OpenRoom(group, members)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(reopened.Close)
	snapshot := reopened.Snapshot()
	board := BuildBlackboard(snapshot)
	if !board.Persisted || len(board.Rows) != 2 || !strings.Contains(board.Decision, "Decision: ship it") {
		t.Fatalf("reopened board = %+v", board)
	}
	if len(board.Conflicts) != 1 || board.Conflicts[0].Status != ConflictResolved {
		t.Fatalf("reopened conflicts = %+v", board.Conflicts)
	}
}

func TestStoredBlackboardResolvesConflictByID(t *testing.T) {
	board := buildPersistedBlackboard(Snapshot{Goal: "Ship", Blackboard: []BlackboardRecord{
		{ID: "one", Kind: BlackboardRecordFinding, RoleID: "review", Phase: PhaseReview, Text: "Conflict: local index",
			Conflicts: []BlackboardConflict{{ID: "c1", Text: "local index", Status: ConflictOpen}}},
		{ID: "two", Kind: BlackboardRecordFinding, RoleID: "close", Phase: PhaseClose, Text: "Resolved: c1",
			Resolves: []BlackboardConflict{{Text: "c1", Resolve: "c1", Status: ConflictResolved}}},
	}})
	if len(board.Conflicts) != 1 || board.Conflicts[0].ID != "c1" || board.Conflicts[0].Status != ConflictResolved {
		t.Fatalf("stored conflict = %+v", board.Conflicts)
	}
}

func TestStoredBlackboardMergesPositionsFromTwoSpeakers(t *testing.T) {
	board := buildPersistedBlackboard(Snapshot{Goal: "Ship", Blackboard: []BlackboardRecord{
		{ID: "one", Kind: BlackboardRecordFinding, RoleID: "review", Instance: "review@r1#s1", Phase: PhaseReview, Text: "Conflict: local index",
			Conflicts: []BlackboardConflict{{Text: "local index", Status: ConflictOpen,
				Positions: []ConflictPosition{{Instance: "review@r1#s1", Claim: "faster", Evidence: "bench.md"}}}}},
		{ID: "two", Kind: BlackboardRecordFinding, RoleID: "verify", Instance: "verify@r1#s1", Phase: PhaseReview, Text: "Conflict: local index",
			Conflicts: []BlackboardConflict{{Text: "local index", Status: ConflictOpen,
				Positions: []ConflictPosition{{Instance: "verify@r1#s1", Claim: "misses deletes", Evidence: "repro.sh"}}}}},
	}})
	if len(board.Conflicts) != 1 || len(board.Conflicts[0].Positions) != 2 {
		t.Fatalf("merged positions = %+v", board.Conflicts)
	}
}

func TestBlackboardKeepsTemplateSeparateFromLegacyAlias(t *testing.T) {
	board := buildPersistedBlackboard(Snapshot{Goal: "Ship", Blackboard: []BlackboardRecord{{
		ID: "one", Kind: BlackboardRecordFinding,
		Template: "role_engineering_review_contrarian_v1", RoleID: "preset:review",
		RoleName: "Reviewer", Phase: PhaseReview, Text: "Found a risk.",
	}}})
	if len(board.Rows) != 1 || board.Rows[0].RoleID != "role_engineering_review_contrarian_v1" {
		t.Fatalf("template field was ignored: %+v", board.Rows)
	}
	legacy := buildPersistedBlackboard(Snapshot{Goal: "Ship", Blackboard: []BlackboardRecord{{
		ID: "two", Kind: BlackboardRecordFinding, RoleID: "preset:review", Text: "Legacy row.",
	}}})
	if len(legacy.Rows) != 1 || legacy.Rows[0].RoleID != "preset:review" {
		t.Fatalf("legacy row lost its alias: %+v", legacy.Rows)
	}
}

func TestBuiltInRolesShareCompleteContractsAndRetireDeployment(t *testing.T) {
	roles := BuiltinRoles()
	if len(roles) != 8 {
		t.Fatalf("built-in roles = %d, want 8", len(roles))
	}
	seen := map[string]bool{}
	for _, builtin := range roles {
		role, ok := LookupRoleExact(builtin.ID)
		if !ok || role.Norms != builtin.Prompt || !strings.Contains(role.Norms, "## Goals") && !strings.Contains(role.Norms, "## 目标") && !strings.Contains(role.Norms, "## 目標") {
			t.Fatalf("built-in %q did not use the shared prompt", builtin.Key)
		}
		if seen[builtin.ID] || len(role.Limits) == 0 || len(role.Forbidden) == 0 {
			t.Fatalf("built-in %q has incomplete or duplicate metadata", builtin.Key)
		}
		seen[builtin.ID] = true
	}
	if slices.ContainsFunc(Roles(), func(role Role) bool { return role.ID == DeployRoleID }) {
		t.Fatal("retired deployment role is still selectable for new work")
	}
	if slices.ContainsFunc(RolesIncludingDrafts(), func(role Role) bool { return role.ID == DeployRoleID }) {
		t.Fatal("retired deployment role is still in the settings catalog")
	}
	if _, ok := LookupRoleExact(DeployRoleID); !ok {
		t.Fatal("historical deployment records can no longer resolve their role")
	}
}

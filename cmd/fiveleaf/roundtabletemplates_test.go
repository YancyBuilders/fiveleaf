package main

import (
	"slices"
	"testing"

	"fiveleaf/internal/roundtable"
	"fiveleaf/internal/settings"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

func clickMeetingCreation(t *testing.T, h *roundtableHarness, label string) {
	t.Helper()
	if err := h.tt.Click(label); err != nil {
		t.Fatal(err)
	}
	h.frames()
}

func chooseMeetingTemplate(t *testing.T, h *roundtableHarness, label string) {
	t.Helper()
	clickMeetingCreation(t, h, locales.RoundtableTemplate())
	if err := h.tt.ChooseMenuItem(label); err != nil {
		t.Fatal(err)
	}
	h.frames()
}

func TestDeliveryTeamRetiresDeploymentRole(t *testing.T) {
	t.Setenv("FIVELEAF_DATA_DIR", t.TempDir())
	h := newRoundtableHarness(t, nil)
	h.a.settings.AgentRolePresets = map[string]settings.AgentRoleOverride{"deploy": {Agent: "release", Model: "release-model"}}
	h.w.newGroup()
	h.w.topic = "Delivery"
	h.frames()
	chooseMeetingTemplate(t, h, locales.TeamDelivery())
	if len(h.w.selected) != 4 {
		t.Fatalf("unexpected team: %v", h.w.selected)
	}
	h.w.createGroup()
	if h.w.creating || h.w.meeting == nil {
		t.Fatalf("create delivery room: %s", h.w.err)
	}
	group := h.w.meeting.group
	book := group.Playbook
	if book == nil || book.Validate() != nil || len(book.Steps) != 5 {
		t.Fatalf("unexpected delivery sequence: %+v", book)
	}
	for _, step := range book.Steps {
		if step.RoleID == roundtable.DeployRoleID {
			t.Fatal("new delivery team still includes retired deployment role")
		}
	}
	if role, ok := roundtable.LookupRoleExact(roundtable.DeployRoleID); !ok || role.Status != roundtable.RoleActive {
		t.Fatal("historical deployment snapshot cannot be replayed")
	}
}

func TestRoundtableTemplatesPrefillAndCreate(t *testing.T) {
	t.Setenv("FIVELEAF_DATA_DIR", t.TempDir())
	h := newRoundtableHarness(t, nil)
	h.a.settings.AgentServers["review-agent"] = roundtableTestServer(t, "Review Agent", "acp")
	h.a.settings.AgentRolePresets = map[string]settings.AgentRoleOverride{
		"review": {Agent: "review-agent", Model: "model-review"},
	}
	h.w.newGroup()
	h.frames()
	clickMeetingCreation(t, h, locales.RoundtableHumanChair())
	h.frames()
	clickMeetingCreation(t, h, locales.RoundtableBrief())
	h.tt.Type("Check the checkout redesign")
	h.frames()

	chooseMeetingTemplate(t, h, locales.RoundtableTemplateDesignReviewIntent())
	if h.w.topic != "Check the checkout redesign" {
		t.Fatalf("template appended to or replaced the handwritten task: %q", h.w.topic)
	}
	if generated := h.w.generatedAnnouncement(); generated == "" {
		t.Fatal("roster did not generate an announcement")
	}
	if h.w.welcome != locales.RoundtableTemplateDesignReviewWelcome() {
		t.Fatal("template did not bring its welcome brief")
	}
	if !h.w.createHumanChair ||
		h.w.announcement != locales.RoundtableTemplateDesignReviewAnnouncement() {
		t.Fatalf("template changed the chair or omitted its announcement: %t", h.w.createHumanChair)
	}
	if h.w.selected["roundtable:role_engineering_review_contrarian_v1"].Provider != "review-agent" ||
		h.w.selected["roundtable:role_product_draft_neutral_v1"].ID == "" ||
		h.w.selected["roundtable:role_research_analyze_neutral_v1"].ID == "" ||
		h.w.selected["roundtable:role_writer_close_neutral_v1"].ID == "" {
		t.Fatalf("design review did not select the configured roles: %+v", h.w.selected)
	}

	h.w.topic = ""
	h.frames()
	chooseMeetingTemplate(t, h, locales.RoundtableTemplateDiagnosisIntent())
	if h.w.topic != locales.RoundtableTemplateDiagnosisBrief() || h.w.selected["roundtable:role_qa_verify_conservative_v1"].ID == "" {
		t.Fatalf("template did not fill an empty task or select its members: %q, %+v", h.w.topic, h.w.selected)
	}
	chooseMeetingTemplate(t, h, locales.RoundtableTemplateDesignReviewIntent())
	if h.w.topic != locales.RoundtableTemplateDesignReviewBrief() {
		t.Fatalf("switching templates did not replace the untouched template task: %q", h.w.topic)
	}

	clickMeetingCreation(t, h, locales.RoundtableBrief())
	h.tt.Key(ui.Cmd, ui.KeyA)
	const editedTask = "Check the checkout redesign\nCheck the keyboard flow before accepting."
	h.tt.Type(editedTask)
	h.frames()
	chooseMeetingTemplate(t, h, locales.RoundtableTemplateVerificationIntent())
	if h.w.topic != editedTask {
		t.Fatalf("template replaced the edited task: %q", h.w.topic)
	}
	if h.w.announcement != locales.RoundtableTemplateVerificationAnnouncement() {
		t.Fatalf("template did not bring the verification announcement: %q", h.w.announcement)
	}
	chooseMeetingTemplate(t, h, locales.RoundtableTemplateDiagnosisIntent())
	if h.w.topic != editedTask {
		t.Fatalf("template changed the edited task: %q", h.w.topic)
	}
	chooseMeetingTemplate(t, h, locales.RoundtableTemplateVerificationIntent())
	h.w.announcement = ""
	h.frames()
	clickMeetingCreation(t, h, locales.RoundtableAnnouncementGenerate())
	if h.w.announcement == "" {
		t.Fatal("generate announcement button did not fill the announcement")
	}
	for _, choice := range h.a.meetingInvitations() {
		if choice.ID == "roundtable:role_engineering_implement_neutral_v1" {
			clickMeetingCreation(t, h, choice.Name)
		}
	}
	h.w.autoRoundLimit = 3
	clickMeetingCreation(t, h, locales.RoundtableCreate())
	meeting := h.w.meeting
	if h.w.creating || meeting.group.Topic != "Check the checkout redesign" || !meeting.group.Options.HumanChair ||
		meeting.group.AutoRoundLimit != 3 || h.w.draft != editedTask {
		t.Fatal("creating the meeting did not preserve the form choices and draft")
	}
	if len(meeting.group.Members) != 4 || meeting.group.Playbook != nil || !slices.ContainsFunc(meeting.group.Members, func(member roundtable.Participant) bool {
		return member.ID == "roundtable:role_engineering_implement_neutral_v1"
	}) {
		t.Fatalf("created roster did not reflect manual invite edits: %+v", meeting.group.Members)
	}
	if len(meeting.group.Bindings) != len(meeting.group.Members) {
		t.Fatalf("created meeting has no binding snapshot: members=%+v bindings=%+v", meeting.group.Members, meeting.group.Bindings)
	}
	members := map[string]bool{}
	for _, member := range meeting.group.Members {
		members[member.ID] = true
	}
	seen := map[string]bool{}
	for _, binding := range meeting.group.Bindings {
		if !members[binding.MemberID] || seen[binding.MemberID] {
			t.Fatalf("binding does not match one member: %+v", binding)
		}
		seen[binding.MemberID] = true
		if binding.AgentID == "" || binding.RoleID == "" || binding.Prompt == "" {
			t.Fatalf("incomplete binding snapshot: %+v", binding)
		}
		if role, ok := roundtable.LookupRoleExact(binding.RoleID); !ok || role.Version != binding.Version {
			t.Fatalf("binding lost its template version: %+v", binding)
		}
	}
	if snapshot := meeting.room.Snapshot(); len(snapshot.Messages) != 0 || snapshot.Busy {
		t.Fatal("creating from a template sent the brief")
	}
}

func TestRoundtableGroupTitleFallsBackToTaskFirstLine(t *testing.T) {
	t.Setenv("FIVELEAF_DATA_DIR", t.TempDir())
	h := newRoundtableHarness(t, nil)
	h.w.newGroup()
	h.w.topic = "  Release   review \nCheck the rollout plan."
	if got := h.w.groupTitle(); got != "Release review" {
		t.Fatalf("first line fallback = %q", got)
	}
	h.w.topic = "   \n  "
	if got := h.w.groupTitle(); got != "" {
		t.Fatalf("blank task title = %q", got)
	}
}

func TestRoundtableTemplateKeepsUnavailableRoleVisible(t *testing.T) {
	t.Setenv("FIVELEAF_DATA_DIR", t.TempDir())
	h := newRoundtableHarness(t, nil)
	h.a.settings.AgentRolePresets = map[string]settings.AgentRoleOverride{"explore": {Agent: "missing-provider"}}
	h.w.newGroup()
	h.frames()
	clickMeetingCreation(t, h, locales.RoundtableBrief())
	h.tt.Type("Investigate an intermittent failure")
	h.frames()
	chooseMeetingTemplate(t, h, locales.RoundtableTemplateDiagnosisIntent())
	if h.tt.HasText(locales.AgentRoleUnavailable()) == false {
		t.Fatal("the template hid the unavailable invitation")
	}
	h.frames()
	if _, ok := h.w.selected["roundtable:role_research_analyze_neutral_v1"]; ok {
		t.Fatal("an unavailable stable role must not be stored as a valid seat")
	}
	if h.w.unavailableSelection() != "" {
		t.Fatalf("an unavailable role blocked the form without being visible: %q", h.w.unavailableSelection())
	}
	// The template stays visible in the picker, but the unavailable seat is
	// not selected; a meeting can still be created from the remaining roster.
	h.tt.SetSize(1040, 1000)
	h.frames()
	h.w.topic = "Repair"
	h.w.selected = map[string]roundtable.Participant{}
	h.w.playbook = nil
	h.w.createHumanChair = true
	h.frames()
	h.tt.SetSize(1280, 1400)
	h.frames()
	clickMeetingCreation(t, h, locales.RoundtableCreate())
	if h.w.creating || slices.ContainsFunc(h.w.meeting.group.Members, func(member roundtable.Participant) bool {
		return member.ID == "roundtable:role_research_analyze_neutral_v1"
	}) {
		t.Fatalf("the form could not create the meeting after removing the unavailable role: creating=%t err=%q selected=%+v playbook=%v", h.w.creating, h.w.err, h.w.selected, h.w.playbook)
	}
}

func TestCollaborationTeamsDoNotOfferDeployment(t *testing.T) {
	teams := collaborationTeams[:]
	if len(teams) != 5 {
		t.Fatalf("team templates = %d, want 5", len(teams))
	}
	for _, team := range teams {
		for _, member := range team.members {
			if member == "roundtable:"+roundtable.DeployRoleID {
				t.Fatal("a new team template still recommends the retired deployment role")
			}
		}
	}
	delivery := collaborationTeams[4]
	if len(delivery.playbook) != 5 || delivery.playbook[4] != "role_writer_close_neutral_v1" {
		t.Fatalf("delivery flow = %v", delivery.playbook)
	}
}

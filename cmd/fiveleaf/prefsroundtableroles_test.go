//go:build fiveleaf_agents

package main

import (
	"strconv"
	"strings"
	"testing"

	"fiveleaf/internal/roundtable"
	"fiveleaf/internal/settings"
	"fiveleaf/locales"
)

func TestRoundtableSeatStaleVersionCanUpdate(t *testing.T) {
	ph := prefsRoleHarness(t)
	preset, ok := presetForRoundtableRole("role_product_draft_neutral_v1")
	if !ok {
		t.Fatal("missing draft preset")
	}
	ph.m.s.AgentRolePresets[preset.id] = settings.AgentRoleOverride{Version: 0}
	ph.frames()
	if !ph.pt.HasText(locales.PrefsRoundtableSeatStale("0", "1")) {
		t.Fatalf("stale seat version is not shown: %v", ph.pt.Texts())
	}
	if !ph.pt.HasText(locales.PrefsRoundtableSeatVersions()) {
		t.Fatalf("seat version actions are missing: %v", ph.pt.Texts())
	}
	ph.w.updateRoundtableSeatVersion(preset, 1)
	ph.frames()
	if ph.m.s.AgentRolePresets[preset.id].Version != 1 {
		t.Fatalf("updating the seat kept the stale version: %+v", ph.m.s.AgentRolePresets[preset.id])
	}
}

func TestRoundtableSeatShowsTemplateAndSeatVersion(t *testing.T) {
	ph := prefsRoleHarness(t)
	preset, ok := presetForRoundtableRole("role_product_draft_neutral_v1")
	if !ok {
		t.Fatal("draft role has no preset")
	}
	ph.m.s.AgentRolePresets[preset.id] = settings.AgentRoleOverride{Agent: "local", Version: 1}
	ph.frames()
	want := locales.PrefsRoundtableSeatVersion("1", "1")
	if !ph.pt.HasText(want) {
		t.Fatalf("seat version summary is missing: %v", ph.pt.Texts())
	}
}

func TestRoundtableSeatTryAndRollbackKeepsHistory(t *testing.T) {
	ph := prefsRoleHarness(t)
	preset, ok := presetForRoundtableRole("role_product_draft_neutral_v1")
	if !ok {
		t.Fatal("missing draft preset")
	}
	ph.m.s.AgentRolePresets[preset.id] = settings.AgentRoleOverride{Version: 1, Agent: "local"}
	ph.frames()
	ph.w.tryRoundtableSeatVersion(preset, 2)
	ph.m.s.Flush()
	stored := settings.Load(ph.m.s.Path())
	seat := stored.AgentRolePresets[preset.id]
	snapshot := seat.VersionLog
	if seat.Version != 2 || len(snapshot) != 1 || snapshot[0].Version != 1 || snapshot[0].Prompt == nil || !strings.Contains(*snapshot[0].Prompt, "requirement") {
		t.Fatalf("try did not keep the previous snapshot: %+v", seat)
	}
	ph.m.s.AgentRolePresets = stored.AgentRolePresets
	ph.w.rollbackRoundtableSeat(preset)
	seat = ph.m.s.AgentRolePresets[preset.id]
	if seat.Version != 1 || seat.Agent != "local" || len(seat.VersionLog) != 0 || seat.Prompt == nil || *seat.Prompt != *snapshot[0].Prompt {
		t.Fatalf("rollback did not restore the previous seat: %+v", seat)
	}
}

func TestRoundtableSeatVersionLogRejectsInvalidHistory(t *testing.T) {
	value := "prompt"
	for _, override := range []settings.AgentRoleOverride{
		{VersionLog: []settings.RoleVersionRecord{{Version: 0}}},
		{VersionLog: []settings.RoleVersionRecord{{Version: 1}, {Version: 1}}},
	} {
		if err := override.Validate(); err == nil {
			t.Fatalf("accepted invalid version history: %+v", override)
		}
	}
	if err := (settings.AgentRoleOverride{Version: 2, Prompt: &value, VersionLog: []settings.RoleVersionRecord{{Version: 1, Prompt: &value}}}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestRemoveRoleTemplateKeepsSeatsAndPlans(t *testing.T) {
	ph := prefsRoleHarness(t)
	template := settings.RoleTemplate{
		ID: "role_security_review_v1", Name: "Security review", Version: 1, Status: "active",
		Phase: "gate", Capabilities: []string{"verify"}, Modes: []string{"serial"}, Norms: "Check evidence.",
		Forbidden: []string{"Do not rewrite the decision."},
	}
	ph.m.s.RoleTemplates[template.ID] = template
	older := template
	older.ID, older.Version, older.Norms = "role_security_review_v2", 2, "Keep a newer version."
	ph.m.s.RoleTemplates[older.ID] = older
	ph.m.s.AgentRolePresets["review"] = settings.AgentRoleOverride{Agent: "local", Version: 1}
	ph.w.removeRoleTemplate(older)
	if _, exists := ph.m.s.RoleTemplates[template.ID]; exists {
		t.Fatal("template was not removed")
	}
	if _, exists := ph.m.s.RoleTemplates[older.ID]; exists {
		t.Fatal("removing the current version resurrected an older one")
	}
	if ph.m.s.AgentRolePresets["review"].Agent != "local" {
		t.Fatal("removing a template changed a seat")
	}
	prefs := ph.m.s.Prefs
	prefs.RoleTemplates[template.ID] = template
	raw, err := prefs.ExportRoleTemplates()
	if err != nil || len(raw) == 0 {
		t.Fatalf("removed template could not be restored by import: %v", err)
	}
}

func TestSaveRoleTemplateDraftPersistsContract(t *testing.T) {
	ph := prefsRoleHarness(t)
	ph.w.templateDraft = &settings.RoleTemplate{
		ID: "role_security_review_v1", Name: "Security review", Version: 1, Status: "active",
		Phase: "close", Capabilities: []string{"verify"}, Modes: []string{"serial"},
		MultiSeat: true, ClosesTurn: true,
		Identity: "Owns the security gate.", Limits: []string{"Do not rewrite the decision."},
		Expects: []string{"decision", "evidence"}, Forbidden: []string{"Do not rewrite the decision."},
		Requires: []string{"evidence"}, Output: []string{"verdict"},
		OutputFormat: "json", OutputSchema: `{"verdict":"string"}`,
		Examples: []settings.RoleExample{{Input: "a diff", Output: "pass with evidence"}},
		MaxInput: 4096, Norms: "Check evidence.",
	}
	ph.w.saveRoleTemplateDraft()
	got := ph.m.s.RoleTemplates["role_security_review_v1"]
	if got.Version != 1 || got.Identity == "" || len(got.Limits) != 1 || len(got.Requires) != 1 || len(got.Output) != 1 ||
		got.OutputFormat != "json" || got.OutputSchema == "" || len(got.Expects) != 2 || len(got.Forbidden) != 1 ||
		len(got.Examples) != 1 || !got.MultiSeat || !got.ClosesTurn || got.MaxInput != 4096 || ph.w.templateDraft != nil {
		t.Fatalf("template draft = %+v", got)
	}
}

func TestRoleTemplateEditorShowsPromptPreviewAndContractLabels(t *testing.T) {
	ph := prefsRoleHarness(t)
	ph.w.templateDraft = &settings.RoleTemplate{
		ID: "role_security_review_v1", Name: "安全·把关·底线", Version: 1, Status: "active", Phase: "gate",
		Modes: []string{"serial"}, Identity: "你负责把关。", Norms: "核对证据。",
		Expects: []string{"goal"}, Requires: []string{"evidence"}, Forbidden: []string{"不重写决议"},
		Output: []string{"verdict"}, OutputFormat: "json",
	}
	ph.frames()
	for _, text := range []string{
		locales.PrefsRoundtableTemplatePromptPreview(),
		locales.PrefsRoundtableTemplateInjectedInputs(),
		locales.PrefsRoundtableTemplateRequires(),
		locales.PrefsRoundtableTemplateModes(),
		locales.PrefsRoundtableTemplateMaxInput(),
		locales.PrefsRoundtableTemplateCanary(),
		"核对证据。",
	} {
		if !ph.pt.HasText(text) {
			t.Fatalf("template editor is missing %q: %v", text, ph.pt.Texts())
		}
	}
}

func TestRoundtableTemplateEditorOffersContractFields(t *testing.T) {
	ph := prefsRoleHarness(t)
	ph.frames()
	catalog := locales.PrefsRoundtableTemplateShow(
		strconv.Itoa(len(currentRoundtableRoles())), strconv.Itoa(len(ph.m.s.CurrentRoleTemplates())))
	if !ph.pt.HasText(locales.PrefsRoundtableTemplateNew()) || !ph.pt.HasText(locales.PrefsRoundtableTemplateInstall()) ||
		!ph.pt.HasText(catalog) {
		t.Fatalf("template actions missing: %v", ph.pt.Texts())
	}
	prefsAgentClick(t, ph, catalog)
	ph.w.templateDraft = &settings.RoleTemplate{ID: "role_security_review_v1", Name: "安全·把关·底线", Version: 1, Status: "active", Phase: "gate", Norms: "Check.", Forbidden: []string{"Do not rewrite the decision."}}
	ph.frames()
	if ph.pt.HasText(locales.PrefsRoundtableSeats()) {
		t.Fatal("template editor kept the seat list on the same scroll page")
	}
	if !ph.pt.HasText(locales.PrefsRoundtableTemplatePhase()) || !ph.pt.HasText(locales.PrefsRoundtableTemplateCaps()) ||
		!ph.pt.HasText(locales.PrefsRoundtableTemplateMultiSeat()) || !ph.pt.HasText(locales.PrefsRoundtableTemplateClosesTurn()) ||
		!ph.pt.HasText(locales.PrefsRoundtableTemplateExampleAdd()) || !ph.pt.HasText(locales.PrefsRoundtableTemplateIdentity()) ||
		!ph.pt.HasText(locales.PrefsRoundtableTemplateLimits()) || !ph.pt.HasText(locales.PrefsRoundtableTemplateRequires()) ||
		!ph.pt.HasText(locales.PrefsRoundtableTemplateOutputFormat()) || !ph.pt.HasText(locales.PrefsRoundtableTemplateOutputSchema()) {
		t.Fatalf("template editor fields missing: %v", ph.pt.Texts())
	}
}

func TestRoundtableTemplateListExpandsToEditAndRemove(t *testing.T) {
	ph := prefsRoleHarness(t)
	template := settings.RoleTemplate{
		ID: "role_security_review_v1", Name: "Security review", Version: 1, Status: "active",
		Phase: "gate", Capabilities: []string{"verify"}, Modes: []string{"serial"},
		Expects: []string{"decision", "evidence"}, Forbidden: []string{"Do not rewrite the decision."},
		Output: []string{"verdict", "findings"}, Norms: "Check evidence.",
	}
	ph.m.s.RoleTemplates[template.ID] = template
	ph.m.reload(ph.m.s.Prefs)
	ph.frames()
	if ph.pt.HasText("JSON: verdict, findings") {
		t.Fatal("installed template details were open before the user asked for them")
	}
	catalog := locales.PrefsRoundtableTemplateShow(
		strconv.Itoa(len(currentRoundtableRoles())), strconv.Itoa(len(ph.m.s.CurrentRoleTemplates())))
	prefsAgentClick(t, ph, catalog)
	if !ph.pt.HasText(template.ID) || !ph.pt.HasText("JSON: verdict, findings") {
		t.Fatalf("expanded templates omit their contract: %v", ph.pt.Texts())
	}
	prefsAgentClick(t, ph, locales.PrefsRoleEdit()+": "+template.Name+" · "+template.ID)
	if ph.w.templateDraft == nil || ph.w.templateDraft.ID != template.ID || ph.w.templateDraft.Forbidden[0] != template.Forbidden[0] {
		t.Fatalf("template edit did not copy the installed definition: %+v", ph.w.templateDraft)
	}
	prefsAgentClick(t, ph, locales.ButtonCancel())
	prefsAgentClick(t, ph, locales.PrefsRoundtableTemplateRemove()+": "+template.Name+" · "+template.ID)
	if _, exists := ph.m.s.RoleTemplates[template.ID]; exists {
		t.Fatal("template remove did not reach the catalog")
	}
}

func TestInstalledTemplateWithoutPresetCanBeBound(t *testing.T) {
	ph := prefsRoleHarness(t)
	template := settings.RoleTemplate{
		ID: "role_security_review_v1", Name: "Security review", Version: 1, Status: "active",
		Phase: "gate", Capabilities: []string{"verify"}, Modes: []string{"serial"}, Norms: "Check evidence.",
		Forbidden: []string{"Do not rewrite the decision."},
	}
	ph.m.s.RoleTemplates[template.ID] = template
	ph.m.s.AgentServers["local"] = settings.AgentServer{Name: "Local Agent", Command: "never-start"}
	ph.m.s.Flush()
	ph.m.reload(settings.Load(ph.m.s.Path()).Prefs)
	ph.frames()
	if !ph.pt.HasText(template.Name) || !ph.pt.HasText(locales.PrefsRoundtableRoleUnbound()) {
		t.Fatalf("unbound installed template is hidden: %v", ph.pt.Texts())
	}
	role, ok := roundtable.LookupRole(template.ID)
	if !ok {
		t.Fatal("installed template is missing from the catalog")
	}
	ph.w.bindRoundtableCatalogRole(role, "local")
	if got := ph.m.s.AgentRolePresets[template.ID]; got.Agent != "local" || got.Version != 1 {
		t.Fatalf("binding an installed template = %+v", got)
	}
	if invitation := roundtableInvitation(t, ph.a, "roundtable:"+template.ID); invitation.problem != "" ||
		invitation.Provider != "local" || invitation.role.Prompt != template.Norms {
		t.Fatalf("installed template did not resolve for a meeting: %+v", invitation)
	}
}

func TestSavingEditedTemplateCreatesNewVersionAndKeepsOld(t *testing.T) {
	ph := prefsRoleHarness(t)
	previous := settings.RoleTemplate{
		ID: "role_security_review_v1", Name: "Security review", Version: 1, Status: "active",
		Phase: "gate", Capabilities: []string{"verify"}, Modes: []string{"serial"}, Norms: "Check evidence.",
		Forbidden: []string{"Do not rewrite the decision."},
	}
	ph.m.s.RoleTemplates[previous.ID] = previous
	edited := previous.Clone()
	edited.Norms = "Check evidence and rollback."
	ph.w.templateSource = &previous
	ph.w.templateDraft = &edited
	ph.w.saveRoleTemplateDraft()
	if _, ok := ph.m.s.RoleTemplates[previous.ID]; !ok {
		t.Fatal("saving an edit removed the historical version")
	}
	current, ok := ph.m.s.RoleTemplates["role_security_review_v2"]
	if !ok || current.Version != 2 || current.Norms != edited.Norms {
		t.Fatalf("edited template = %+v, %t", current, ok)
	}
	if latest := ph.m.s.CurrentRoleTemplates(); len(latest) != 1 || latest[0].ID != current.ID {
		t.Fatalf("new tasks did not see the edited version: %+v", latest)
	}
}

func TestRestoringOldRoleTemplateCreatesNewVersion(t *testing.T) {
	ph := prefsRoleHarness(t)
	previous := settings.RoleTemplate{
		ID: "role_security_review_v1", Name: "Security review", Version: 1, Status: "archived",
		Phase: "gate", Capabilities: []string{"verify"}, Modes: []string{"serial"}, Norms: "Old check.",
		Forbidden: []string{"Do not rewrite the decision."},
	}
	current := previous
	current.ID, current.Version, current.Status, current.Norms = "role_security_review_v2", 2, "active", "New check."
	ph.m.s.RoleTemplates[previous.ID] = previous
	ph.m.s.RoleTemplates[current.ID] = current
	ph.frames()
	ph.w.restoreRoleTemplateVersion(previous)
	restored := ph.m.s.RoleTemplates["role_security_review_v3"]
	if restored.Version != 3 || restored.Status != "active" || restored.Norms != "Old check." {
		t.Fatalf("restored template = %+v", restored)
	}
	if ph.m.s.RoleTemplates[previous.ID].Norms != "Old check." || ph.m.s.RoleTemplates[current.ID].Norms != "New check." {
		t.Fatal("restoring a version rewrote history")
	}
}

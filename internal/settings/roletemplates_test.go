package settings

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
)

func sampleRoleTemplate() RoleTemplate {
	return RoleTemplate{
		ID: "role_security_review_v1", Name: "Security review", Version: 1,
		Phase: "gate", Status: "active", Capabilities: []string{"verify"},
		Modes: []string{"serial"}, Stance: "guardrail", Norms: "Check the evidence.",
		Forbidden: []string{"Do not rewrite the decision."},
	}
}

func TestRoleTemplatesRoundTripWithoutAgentRegistrations(t *testing.T) {
	source := Default().Prefs
	template := sampleRoleTemplate()
	template.Identity = "Owns the security review."
	template.Limits = []string{"Do not rewrite the decision."}
	template.Requires = []string{"goal", "proposal"}
	template.Output = []string{"findings"}
	template.OutputFormat = "json"
	template.OutputSchema = `{"findings": [{"claim": "string", "evidence": "string"}]}`
	template.Examples = []RoleExample{{Input: "a review request", Output: "findings with evidence"}}
	source.RoleTemplates[template.ID] = template
	source.AgentServers["private"] = AgentServer{Command: "secret-tool"}
	raw, err := source.ExportRoleTemplates()
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("secret-tool")) || bytes.Contains(raw, []byte("agentServers")) {
		t.Fatalf("role template export included Agent registrations: %s", raw)
	}
	var bundle struct {
		Templates map[string]RoleTemplate `json:"templates"`
	}
	if err := json.Unmarshal(raw, &bundle); err != nil || !reflect.DeepEqual(bundle.Templates[template.ID], template) {
		t.Fatalf("round trip = %+v, %v", bundle.Templates, err)
	}
	dest := Default().Prefs
	if err := dest.ImportRoleTemplates(raw); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(dest.RoleTemplates, source.RoleTemplates) || len(dest.AgentServers) != 0 {
		t.Fatalf("import changed seats or lost templates: %+v", dest)
	}
}

func TestRoleTemplatesRejectWholeBatchAndConflictingVersion(t *testing.T) {
	prefs := Default().Prefs
	template := sampleRoleTemplate()
	prefs.RoleTemplates[template.ID] = template
	before := prefs.Raw("roleTemplates")
	bad := []string{
		`{"version":1,"templates":{"role_wrong_v1":{}}}`,
		`{"version":2,"templates":{}}`,
		`{"version":1,"templates":{"role_security_review_v1":{"id":"role_security_review_v1","name":"x","version":1,"phase":"bad","norms":"x"}}}`,
		`{"version":1,"templates":{"role_security_review_v1":{"id":"role_security_review_v1","name":"x","version":2,"phase":"gate","norms":"x"}}}`,
	}
	for _, raw := range bad {
		if err := prefs.ImportRoleTemplates([]byte(raw)); err == nil || !bytes.Equal(before, prefs.Raw("roleTemplates")) {
			t.Fatalf("invalid template batch was accepted: %s", raw)
		}
	}
}

func TestRoleTemplateOutputAndCanaryValidation(t *testing.T) {
	template := sampleRoleTemplate()
	template.Output = []string{"verdict", "findings"}
	template.Examples = []RoleExample{{Input: "a review request", Output: "findings with evidence"}}
	template.CanaryPercent = 25
	if err := template.Validate(); err != nil {
		t.Fatal(err)
	}
	template.CanaryPercent = 101
	if err := template.Validate(); err == nil {
		t.Fatal("accepted an invalid canary percentage")
	}
	template.CanaryPercent = 0
	template.ClosesTurn = true
	if err := template.Validate(); err == nil {
		t.Fatal("accepted a close marker on a gate role")
	}
	template.ClosesTurn = false
	template.Examples = []RoleExample{{Input: " "}}
	if err := template.Validate(); err == nil {
		t.Fatal("accepted an empty example")
	}
	template.Examples = nil
	template.Output = []string{""}
	if err := template.Validate(); err == nil {
		t.Fatal("accepted an empty output field")
	}
}

func TestRoleTemplateExamplesAcceptLegacyStrings(t *testing.T) {
	raw := []byte(`{"version":1,"templates":{"role_security_review_v1":{
		"id":"role_security_review_v1","name":"Security review","version":1,"phase":"gate",
		"status":"active","norms":"Check evidence.","forbidden":["Do not rewrite the decision."],
		"examples":["Input: a diff\nOutput: pass"]
	}}}`)
	prefs := Default().Prefs
	if err := prefs.ImportRoleTemplates(raw); err != nil {
		t.Fatal(err)
	}
	example := prefs.RoleTemplates["role_security_review_v1"].Examples
	if len(example) != 1 || example[0].Input != "a diff" || example[0].Output != "pass" {
		t.Fatalf("legacy example = %+v", example)
	}
}

func TestRoleExampleRoundTripsAsInputAndOutput(t *testing.T) {
	prefs := Default().Prefs
	template := sampleRoleTemplate()
	template.Examples = []RoleExample{{Input: "a diff", Output: "findings with evidence"}}
	prefs.RoleTemplates[template.ID] = template
	raw, err := prefs.ExportRoleTemplates()
	if err != nil {
		t.Fatal(err)
	}
	dest := Default().Prefs
	if err := dest.ImportRoleTemplates(raw); err != nil {
		t.Fatal(err)
	}
	examples := dest.RoleTemplates[template.ID].Examples
	if len(examples) != 1 || examples[0].Input != "a diff" || examples[0].Output != "findings with evidence" {
		t.Fatalf("structured example round trip = %+v", examples)
	}
}

func TestRoleTemplateRejectsIncompleteContracts(t *testing.T) {
	template := sampleRoleTemplate()
	template.OutputFormat = "json"
	if err := template.Validate(); err == nil {
		t.Fatal("json output without fields was accepted")
	}
	template.OutputFormat = ""
	template.Forbidden = nil
	if err := template.Validate(); err == nil {
		t.Fatal("template without a forbidden rule was accepted")
	}
	template.Forbidden = []string{"Do not rewrite the decision."}
	template.Name = "Security·review"
	if err := template.Validate(); err == nil {
		t.Fatal("two-segment role name was accepted")
	}
}

func TestRoleTemplateStanceChoicesStayConsistent(t *testing.T) {
	template := sampleRoleTemplate()
	template.StanceChoices = []string{"neutral"}
	if err := template.Validate(); err == nil {
		t.Fatal("default stance outside its choices was accepted")
	}
	template.StanceChoices = []string{"guardrail", "contrarian"}
	if err := template.Validate(); err != nil {
		t.Fatal(err)
	}
	template.Modes = []string{"debate"}
	template.StanceChoices = []string{"guardrail"}
	if err := template.Validate(); err == nil {
		t.Fatal("debate role with one stance was accepted")
	}
}

func TestRoleStatusTransitions(t *testing.T) {
	if !CanTransitionRoleStatus("draft", "active") || CanTransitionRoleStatus("archived", "active") ||
		!CanTransitionRoleStatus("deprecated", "active") {
		t.Fatal("role status transitions do not follow the lifecycle")
	}
}

func TestRoleTemplateImportRejectsIllegalStatusTransition(t *testing.T) {
	prefs := Default().Prefs
	template := sampleRoleTemplate()
	template.Status = "archived"
	prefs.RoleTemplates[template.ID] = template
	raw, err := prefs.ExportRoleTemplates()
	if err != nil {
		t.Fatal(err)
	}
	var bundle struct {
		Version   int                     `json:"version"`
		Templates map[string]RoleTemplate `json:"templates"`
	}
	if err := json.Unmarshal(raw, &bundle); err != nil {
		t.Fatal(err)
	}
	edited := bundle.Templates[template.ID]
	edited.Status = "active"
	bundle.Templates[template.ID] = edited
	raw, err = json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	if err := prefs.ImportRoleTemplates(raw); err == nil {
		t.Fatal("archived template was imported as active")
	}
}

func TestEditingTemplateCreatesNewVersion(t *testing.T) {
	previous := sampleRoleTemplate()
	edited := previous.Clone()
	edited.Norms = "No longer accept an unverified decision."
	next := NextRoleTemplateVersion(previous, edited)
	if next.Version != 2 || next.ID != "role_security_review_v2" || next.Norms != edited.Norms || previous.Norms == next.Norms {
		t.Fatalf("versioned edit = %+v", next)
	}
}

func TestRoleTemplateHistoryForReturnsNewestFirst(t *testing.T) {
	prefs := Default().Prefs
	first := sampleRoleTemplate()
	second := NextRoleTemplateVersion(first, first.Clone())
	prefs.RoleTemplates[first.ID] = first
	prefs.RoleTemplates[second.ID] = second
	history := prefs.RoleTemplateHistoryFor(first.ID)
	if len(history) != 2 || history[0].Version != 2 || history[1].Version != 1 {
		t.Fatalf("template history = %+v", history)
	}
}

func TestRoleTemplateContractFieldsAndDesignSchema(t *testing.T) {
	template := sampleRoleTemplate()
	template.Identity = "Owns the security review."
	template.Limits = []string{"Do not rewrite the decision."}
	template.Requires = []string{"goal", "proposal"}
	template.Output = []string{"findings", "open_questions"}
	template.OutputFormat = "json"
	template.OutputSchema = `{"findings": [{"claim": "string", "evidence": "string", "severity": "string", "confidence": "number"}], "open_questions": ["string"]}`
	if err := template.Validate(); err != nil {
		t.Fatal(err)
	}
	fields, err := ParseRoleOutputSchema(template.OutputSchema)
	if err != nil {
		t.Fatal(err)
	}
	if fields["type"] != "object" {
		t.Fatalf("schema was not normalized: %+v", fields)
	}
	template.OutputSchema = "findings:\n  - { claim, evidence }\nopen_questions: [string]"
	if _, err := ParseRoleOutputSchema(template.OutputSchema); err != nil {
		t.Fatalf("design shorthand did not parse: %v", err)
	}
	template.OutputSchema = `{"findings": "not-json"}`
	template.OutputFormat = ""
	if err := template.Validate(); err == nil {
		t.Fatal("accepted a schema without the json format")
	}
}

func TestRoleTemplateRequiresClosedInputs(t *testing.T) {
	template := sampleRoleTemplate()
	template.Requires = []string{"invented_input"}
	if err := template.Validate(); err == nil {
		t.Fatal("accepted an unknown required input")
	}
}

func TestTemplateMetadataAndSeatBindingStaySeparate(t *testing.T) {
	prefs := Default().Prefs
	template := sampleRoleTemplate()
	prefs.RoleTemplates[template.ID] = template
	prefs.AgentRolePresets["review"] = AgentRoleOverride{Agent: "alpha", Model: "model-a", Version: 1}
	template.Name = "Renamed review"
	template.Capabilities = []string{"verify"}
	prefs.RoleTemplates[template.ID] = template
	if binding := prefs.AgentRolePresets["review"]; binding.Agent != "alpha" || binding.Model != "model-a" {
		t.Fatalf("template metadata edit changed the seat binding: %+v", binding)
	}
}

func TestCurrentRoleTemplatesUsesNewestFamilyVersion(t *testing.T) {
	prefs := Default().Prefs
	v1 := sampleRoleTemplate()
	v2 := v1.Clone()
	v2.ID, v2.Version, v2.Name = "role_security_review_v2", 2, "Security review v2"
	prefs.RoleTemplates[v1.ID] = v1
	prefs.RoleTemplates[v2.ID] = v2
	current := prefs.CurrentRoleTemplates()
	if len(current) != 1 || current[0].ID != v2.ID {
		t.Fatalf("current templates = %+v", current)
	}
	if got, ok := prefs.CurrentRoleVersion(v1.ID); !ok || got.ID != v2.ID {
		t.Fatalf("family current version = %+v, %t", got, ok)
	}
}

func TestRoleTemplateRejectsInvalidStableID(t *testing.T) {
	template := sampleRoleTemplate()
	template.ID, template.Version = "role_Bad-ID_v1", 1
	if err := template.Validate(); err == nil {
		t.Fatal("accepted an ID that the runtime catalog would discard")
	}
}

func TestAgentSeatCanaryRollback(t *testing.T) {
	var override AgentRoleOverride
	for index := 0; index < 100; index++ {
		candidate := ApplyCanaryVersion(AgentRoleOverride{Version: 1}, 1, 2, 25, fmt.Sprintf("meeting-%d", index), "role_qa_verify_conservative_v1")
		if candidate.Version == 2 {
			override = candidate
			break
		}
	}
	if override.Version != 2 || override.CanaryPercent != 25 || len(override.VersionLog) != 1 {
		t.Fatalf("canary = %+v", override)
	}
	if !CanaryRollbackNeeded(override, true) {
		t.Fatal("failed canary did not request rollback")
	}
	restored := RollbackTrialVersion(override)
	if restored.Version != 1 || restored.CanaryPercent != 0 || len(restored.VersionLog) != 0 {
		t.Fatalf("rollback = %+v", restored)
	}
	if CanaryRollbackNeeded(AgentRoleOverride{Version: 1, CanaryPercent: 0}, true) {
		t.Fatal("normal seat requested canary rollback")
	}
}

func TestRollbackKeepsAgentWhenSnapshotOmitsIt(t *testing.T) {
	restored := RollbackTrialVersion(AgentRoleOverride{
		Agent: "alpha", Version: 2, CanaryPercent: 50,
		VersionLog: []RoleVersionRecord{{Version: 1, Model: "model-a"}},
	})
	if restored.Agent != "alpha" || restored.Version != 1 || restored.CanaryPercent != 0 {
		t.Fatalf("rollback dropped the live Agent: %+v", restored)
	}
}

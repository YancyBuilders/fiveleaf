//go:build !fiveleaf_agents

package main

import (
	"testing"

	"slices"

	"fiveleaf/internal/agents"
	"fiveleaf/internal/settings"
)

func TestNoAgentBuildDisablesAgentCapabilities(t *testing.T) {
	if agentCapabilityEnabled {
		t.Fatal("agent capability should be disabled")
	}
	a := &app{settings: settings.Default()}
	a.settings.AgentServers = map[string]settings.AgentServer{"local": {Name: "Local", Command: "never-run", Protocol: "cli"}}
	if providers := a.agentProviders(); len(providers) != 0 {
		t.Fatalf("providers = %+v", providers)
	}
	for _, cmd := range a.commands() {
		if agentCommandID(cmd.id) {
			t.Fatalf("agent command remains registered: %s", cmd.id)
		}
	}
	for _, id := range []string{"view.agent", "agent.newChat", "sel.copilotComplete", "git.copilotCommit"} {
		if agentCommand(id) {
			t.Fatalf("agent command remains runnable: %s", id)
		}
	}
	for _, category := range settingsCategories() {
		if category == settings.CatAgent {
			t.Fatal("Agent settings category remains visible")
		}
	}
	for _, group := range availablePrefsGroups() {
		if slices.Contains(group.categories, settings.CatAgent) {
			t.Fatalf("Agent settings group remains visible: %+v", group)
		}
	}
	if len(availablePrefsGroups()) != len(prefsGroups)-1 {
		t.Fatalf("filtering Agent settings removed unrelated groups: %+v", availablePrefsGroups())
	}
	for _, field := range (&prefsWindow{}).shown(false) {
		if field.Category == settings.CatAgent {
			t.Fatalf("Agent settings field remains visible: %s", field.Key)
		}
	}
	if pluginCategoryAvailable(pluginCategory{id: "agents"}) {
		t.Fatal("plugin Agents category remains available")
	}
	if a.canCompleteInline(&editor{}) {
		t.Fatal("inline Copilot remains available")
	}
	a.agent = &agentChat{}
	a.openAgentPage()
	a.newChatPage()
	a.beginAgent("probe")
	a.sendChat(a.agent)
	a.promptChat(a.agent, "probe")
	a.continueSessionWith(agents.Session{}, "")
	a.suggestWithCopilot()
	(&gitContext{}).draftWithCopilot()
	if a.agentChats != nil || a.agent.client != nil || a.agent.connecting {
		t.Fatal("agent runtime was started")
	}
}

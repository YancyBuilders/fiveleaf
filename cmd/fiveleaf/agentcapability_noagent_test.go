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
		if category == settings.CatAgent || category == settings.CatBots || category == settings.CatBotGroup {
			t.Fatal("Agent settings category remains visible")
		}
	}
	visible := availablePrefsGroups()
	for _, group := range prefsGroups {
		want := group.id != settings.CatAgent && group.id != settings.CatBots
		if slices.ContainsFunc(visible, func(item prefGroup) bool { return item.id == group.id }) != want {
			t.Fatalf("incorrect visibility for %s", group.id)
		}
	}
	for _, field := range settings.Schema {
		if agentCategory(field.Category) && settingsFieldAvailable(field) {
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

package main

import (
	"testing"

	"fiveleaf/internal/settings"
	"fiveleaf/locales"
	"github.com/egoist/mygo/i18n"
)

func TestAgentChoiceCards(t *testing.T) {
	if !agentCapabilityEnabled {
		t.Skip("requires agent support")
	}
	previous := i18n.Locale()
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(func() string { return previous }) })
	harness := newHarness(t, true)
	agentHome(t, harness.root)
	project := harness.a
	project.window.SidebarClosed = true
	harness.tt.SetSize(1060, 720)
	harness.tt.SetDark(false)
	project.settings.AgentServers = map[string]settings.AgentServer{
		"demo":     {Name: "Codex", Protocol: "cli", Command: "codex"},
		"claude":   {Name: "Claude Code", Protocol: "cli", Command: "claude"},
		"pi":       {Name: "Pi", Protocol: "cli", Command: "pi"},
		"disabled": {Disabled: true},
	}
	project.agent.provider = "demo"
	project.openAgentPage()
	first := project.agent
	first.draft = "请检查当前项目的变更"
	harness.settle()
	harness.shot("fiveleaf-agent-choice")
	if err := harness.tt.Click(locales.AgentChoose() + " · Claude Code"); err != nil {
		t.Fatal(err)
	}
	harness.settle()
	if project.agent.provider != "claude" || project.agent.draft != "请检查当前项目的变更" || first.hasDraft() {
		t.Fatal("card did not move the draft to the selected agent")
	}
	first.draft = "independent"
	if err := harness.tt.Click(locales.AgentChoose() + " · Codex"); err != nil {
		t.Fatal(err)
	}
	harness.settle()
	if project.agent != first || first.draft != "independent" {
		t.Fatal("existing draft was overwritten")
	}
}

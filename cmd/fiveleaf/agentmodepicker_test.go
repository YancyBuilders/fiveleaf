package main

import (
	"fmt"
	"slices"
	"testing"

	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

func TestAgentModePickerGroupsAndKeyboard(t *testing.T) {
	harness, _ := agentRoleHarness(t, "thinking-mixed")
	connectAgentModelTest(t, harness)
	chat := harness.a.agent
	chat.draft = "keep the question"
	chat.genericModes[0].group, chat.genericModes[0].description = "Built-in", "Ask before editing"
	chat.genericModes[1].group, chat.genericModes[1].description = "Plugins", "Inspect without editing"
	harness.settle()
	if err := harness.tt.Click(locales.AgentMode()); err != nil {
		t.Fatal(err)
	}
	harness.settle()
	texts := harness.tt.Texts()
	previous := -1
	for _, label := range []string{locales.AgentModeBuiltIn(), "Ask before editing", locales.AgentModePlugins(), "Inspect without editing"} {
		index := slices.Index(texts, label)
		if index <= previous {
			t.Fatalf("missing or unordered mode group %q: %v", label, texts)
		}
		previous = index
	}
	harness.shot("agent-mode-groups")
	harness.key(0, ui.KeyDown)
	harness.settle()
	if !harness.tt.Focused("Plan") || agentGenericMode(chat) != "ask" || chat.configuring {
		t.Fatal("moving keyboard focus applied a choice or skipped the next group")
	}
	harness.key(0, ui.KeyEnter)
	harness.untilLong("keyboard mode change", func() bool { return !chat.configuring && agentGenericMode(chat) == "plan" })
	harness.settle()
	if chat.err != "" || chat.draft != "keep the question" || chat.mode != "medium" || harness.tt.HasText("Ask") {
		t.Fatalf("mode choice left the menu open or disturbed draft or thinking: error=%q draft=%q thinking=%q", chat.err, chat.draft, chat.mode)
	}
}

func TestAgentModePickerFitsAndDismisses(t *testing.T) {
	harness, _ := agentRoleHarness(t, "mode-resets-model")
	harness.a.window.SidebarClosed = true
	connectAgentModelTest(t, harness)
	chat := harness.a.agent
	chat.modes[0].group, chat.modes[1].group = "Built-in", "Plugins"
	chat.modes = append(chat.modes, agentChoice{id: "custom", name: "Custom", group: "Built-in"})
	for index := range 28 {
		chat.modes = append(chat.modes, agentChoice{id: fmt.Sprint(index), name: fmt.Sprintf("Plugin %02d", index), group: "Plugins", description: "Review the current workspace files"})
	}
	for _, size := range [][2]int{{980, 720}, {340, 420}} {
		harness.tt.SetSize(size[0], size[1])
		harness.settle()
		if err := harness.tt.Click(locales.AgentMode()); err != nil {
			t.Fatal(err)
		}
		harness.settle()
		harness.key(0, ui.KeyDown)
		harness.settle()
		if !harness.tt.Focused("Custom") || chat.modes[1].id != "plan" {
			t.Fatal("noncontiguous modes did not group stably or changed the adapter order")
		}
		harness.key(0, ui.KeyEnd)
		harness.settle()
		last, found := harness.tt.Find("Plugin 27")
		draft, _ := harness.tt.Find(locales.AgentDraft())
		if !found || !harness.tt.Focused("Plugin 27") || last.X < 0 || last.Y < 0 || last.W <= 0 || last.X+last.W > float32(size[0]) || last.Y+last.H > draft.Y {
			t.Fatalf("last mode not visible above draft at %v: row=%+v draft=%+v", size, last, draft)
		}
		harness.shot(fmt.Sprintf("agent-mode-scroll-%d", size[0]))
		harness.key(0, ui.KeyEscape)
		harness.settle()
		if harness.tt.HasText("Plan") || !harness.tt.Focused(locales.AgentMode()) || chat.mode != "ask" {
			t.Fatal("Escape did not dismiss modes and restore focus without applying")
		}
	}
	if err := harness.tt.Click(locales.AgentMode()); err != nil {
		t.Fatal(err)
	}
	harness.settle()
	if err := harness.tt.Click(locales.AgentDraft()); err != nil {
		t.Fatal(err)
	}
	harness.settle()
	if harness.tt.HasText("Plan") || !harness.tt.Focused(locales.AgentDraft()) || chat.mode != "ask" {
		t.Fatal("outside click failed to dismiss modes and focus the draft")
	}
}

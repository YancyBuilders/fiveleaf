//go:build fiveleaf_agents

package main

import (
	"testing"

	"fiveleaf/internal/settings"
	"fiveleaf/locales"
)

func TestBotPickerSearch(t *testing.T) {
	ph := newPrefsHarness(t)
	ph.pt.SetSize(680, 660)
	window := ph.w
	window.navigate(settings.CatAgent, "agentRolePresets", nil)
	window.botSource, window.botCategory, window.botQuery, window.botPageIndex = 2, 1, " ", 1
	ph.frames()
	click := func(label string) {
		t.Helper()
		if err := ph.pt.Click(label); err != nil {
			t.Fatal(err)
		}
		ph.frames()
	}
	click(locales.PrefsRoleAdd())
	click(locales.BotSearch())
	ph.pt.Type("no-such-preset-xyz")
	ph.frames()
	if !ph.pt.HasText(locales.SearchNoResults()) {
		t.Fatal("unmatched picker search did not show the empty state")
	}
	click(locales.BotPickRole())
	if window.botSource != 2 || window.botCategory != 1 || window.botQuery != " " || window.botPageIndex != 1 {
		t.Fatal("returning from the picker changed the gallery filters or page")
	}
	click(locales.PrefsRoleAdd())
	click(locales.BotSearch())
	preset := agentRolePresets[3]
	ph.pt.Type(preset.name())
	ph.frames()
	if window.botChoice != "preset:"+preset.id {
		t.Fatalf("picker selected %q after searching for %q", window.botChoice, preset.name())
	}
	click(locales.BotUseRole())
	if window.roleDraft == nil || window.roleDraft.prompt != preset.prompt() {
		t.Fatal("compact confirmation did not use the filtered preset")
	}
	description, found := ph.pt.Find(locales.BotDescription())
	prompt, hasPrompt := ph.pt.Find(locales.PrefsRolePrompt())
	if !found || !hasPrompt || description.X > prompt.X+80 {
		t.Fatalf("compact fields should start next to the portrait: description=%+v prompt=%+v", description, prompt)
	}
}

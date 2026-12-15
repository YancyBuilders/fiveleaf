package main

import (
	"encoding/json"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"

	"fiveleaf/internal/keymap"
	"fiveleaf/internal/roundtable"
	"fiveleaf/internal/settings"
	"fiveleaf/locales"
)

// shot writes the settings window to the folder of $SHOTS.
func (ph *prefsHarness) shot(name string) {
	dir := os.Getenv("SHOTS")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		ph.t.Fatal(err)
	}
	png.Encode(f, ph.pt.Image())
	f.Close()
}

func TestSettingsDesignShots(t *testing.T) {
	if os.Getenv("SHOTS") == "" {
		t.Skip()
	}
	locale := i18n.Locale()
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(func() string { return locale }) })
	ph, _ := withPluginsPage(t)
	ph.w.set("agentServers", json.RawMessage(`{"codex":{"name":"Codex","command":"codex"},"claude":{"name":"Claude Code","command":"claude"},"pi":{"name":"Pi","command":"pi"},"dsh":{"name":"DSH","command":"dsh"},"local":{"name":"Local Agent","command":"local-agent","disabled":true}}`))
	servers, originalChat := ph.m.s.Prefs.Raw("agentServers"), ph.a.agent
	ph.pt.SetLocale("zh-Hans")
	for _, dark := range []bool{false, true} {
		suffix := "light"
		if dark {
			suffix = "dark"
		}
		ph.pt.SetDark(dark)
		ph.pt.SetSize(1120, 806)
		for index, target := range [][2]string{{settings.CatGeneral, ""}, {settings.CatAppearance, ""}, {settings.CatEditor, "formatting"}, {settings.CatTerminal, "layout"}, {settings.CatDiff, ""}, {prefsShortcuts, ""}, {settings.CatAgent, ""}, {settings.CatBots, ""}, {settings.CatPlugins, ""}, {settings.CatBotGroup, ""}, {settings.CatFonts, ""}, {settings.CatEditor, "formatting"}, {settings.CatAgent, ""}, {settings.CatGeneral, "diagnostics"}, {settings.CatTerminal, ""}} {
			ph.w.section, ph.w.settingsTab = target[0], target[1]
			ph.w.folder, ph.w.providerQuery = "", ""
			if index == 9 {
				ph.w.botSeat = newestRoundtableRoles(roundtable.RolesIncludingDrafts())[1].ID
			}
			if index == 11 {
				ph.w.folder = ph.root
				ph.w.setFolder(ph.w.scope(), "formatOnSave", json.RawMessage(`{"*":true}`))
			}
			if index == 12 {
				ph.w.providerQuery = "Local"
				ph.w.set("agentServers", json.RawMessage(`{"local":{"name":"Local Agent","command":"local-agent"}}`))
				ph.a.agent = &agentChat{agentTarget: agentTarget{provider: "local"}, currentModel: "Hy4-flash", err: "未找到启动命令。请检查可执行文件路径后再试。"}
			}
			if index == 8 {
				for category, item := range pluginCategories {
					if item.id == "formatters" {
						ph.w.plugins.filters = pluginFilters{kind: category, status: pluginsInstalled}
					}
				}
			}
			ph.frames()
			ph.shot(fmt.Sprintf("%02d-%s", index+1, suffix))
			ph.pt.SetSize(680, 660)
			ph.frames()
			ph.shot(fmt.Sprintf("narrow-%02d-%s", index+1, suffix))
			if index == 11 {
				if err := ph.pt.Click(locales.PrefsInherit()); err != nil {
					t.Fatal(err)
				}
				ph.frames()
				if ph.w.scope().f.Has("formatOnSave") {
					t.Fatal("format override still present")
				}
			}
			if index == 12 {
				if err := ph.pt.Click(ph.a.agent.err); err != nil {
					t.Fatal(err)
				}
				ph.frames()
				if ph.w.providerError != "local" {
					t.Fatal("provider error did not expand")
				}
				ph.shot("expanded-error-" + suffix)
				ph.w.providerError = ""
				ph.w.set("agentServers", servers)
				ph.a.agent = originalChat
			}
			ph.pt.SetSize(1120, 806)
		}
	}
}

func TestPrefsVisualSamples(t *testing.T) {
	ph := newPrefsHarness(t)
	ph.pt.SetSize(1120, 806)
	ph.w.section, ph.w.settingsTab = settings.CatAppearance, "effects"
	ph.w.set("micaEnabled", json.RawMessage(`true`))
	ph.w.set("micaAnimation", json.RawMessage(`false`))
	ph.frames()
	ph.shot("effects")
	ph.w.section, ph.w.settingsTab = settings.CatDiff, ""
	for _, mode := range []string{"", "eol", "all", "blank"} {
		ph.w.set("diffWhitespace", json.RawMessage(strconv.Quote(mode)))
		ph.frames()
		ph.shot("whitespace-" + mode)
		if ph.pt.HasText("↵") != (mode != "blank") {
			t.Fatalf("unexpected blank-line marker for %q", mode)
		}
	}
	for _, mode := range []string{"", "char", "line"} {
		ph.w.set("diffHighlight", json.RawMessage(strconv.Quote(mode)))
		ph.frames()
		ph.shot("highlight-" + mode)
	}
	ph.w.set("diffLayout", json.RawMessage(`"split"`))
	ph.pt.SetSize(680, 660)
	ph.frames()
	ph.shot("narrow-split")
}

func TestShotPrefs(t *testing.T) {
	if os.Getenv("SHOTS") == "" {
		t.Skip()
	}
	for _, dark := range []bool{true, false} {
		ph := newPrefsHarness(t)
		ph.pt.SetDark(dark)
		suffix := "-light"
		if dark {
			suffix = "-dark"
		}
		ph.w.set("sidebarRight", json.RawMessage(`true`))
		ph.w.set("panelPosition", json.RawMessage(`"right"`))
		ph.w.set("vim", json.RawMessage(`true`))
		ph.w.section = settings.CatAppearance
		ph.frames()
		ph.shot("prefs-appearance" + suffix)
		ph.pt.Key(0, ui.KeyDown)
		ph.frames()
		ph.pt.Key(0, ui.KeyDown)
		ph.pt.Advance(60 * time.Millisecond)
		ph.pt.Frame()
		ph.shot("prefs-sections-moving" + suffix)
		ph.frames()
		ph.shot("prefs-sections" + suffix)
		ph.w.section = settings.CatFonts
		ph.w.set("fontSize", json.RawMessage(`15`))
		ph.frames()
		ph.shot("prefs-fonts" + suffix)
		ph.w.reset("fontSize", nil)
		ph.frames()
		ph.shot("prefs-undo" + suffix)
		ph.pt.Click("Dismiss")
		ph.frames()
		ph.w.section = settings.CatDiff
		ph.frames()
		ph.shot("prefs-diff" + suffix)
		ph.w.section = settings.CatEditor
		ph.frames()
		ph.shot("prefs-editor" + suffix)
		ph.w.query = "font"
		ph.frames()
		ph.shot("prefs-search" + suffix)
		ph.w.query = "nothing like it"
		ph.frames()
		ph.shot("prefs-none" + suffix)
		ph.w.query = ""
		ph.w.section = prefsShortcuts
		ph.m.keys, _ = keymap.Parse([]byte(`[{"key": "f9", "command": "file.newWindow"}, {"key": "cmd+k cmd+o", "command": "file.openFolder"}, {"key": "cmd+n", "command": "-file.new"}, {"key": "cmd+b", "command": "git.fetch"}]`))
		ph.a.keys = ph.m.keys
		ph.frames()
		ph.shot("prefs-keys" + suffix)
		k := &ph.w.keys
		ph.pt.Click("Save")
		ph.frames()
		ph.pt.Key(0, ui.KeyDown)
		ph.frames()
		ph.shot("prefs-keys-focus" + suffix)
		ph.pt.Click("Conflicts")
		ph.frames()
		ph.shot("prefs-keys-conflicts" + suffix)
		k.filter = keysAll
		ph.w.section = settings.CatFonts
		ph.w.families = []string{"Courier New", "Menlo", "Monaco", "PT Mono"}
		ph.frames()
		ph.pt.Click("Show Fonts")
		ph.frames()
		ph.pt.Key(0, ui.KeyDown)
		ph.pt.Key(0, ui.KeyDown)
		ph.frames()
		ph.shot("prefs-fonts-picker" + suffix)
		ph.pt.Key(0, ui.KeyEscape)
		ph.w.section = prefsShortcuts
		ph.frames()
		rows := k.rows(ph.a)
		k.record(rows[0].cmd)
		k.strokes = rows[1].keys
		ph.frames()
		ph.shot("prefs-record" + suffix)
		k.recording = nil
		ph.w.section, ph.w.folder = settings.CatEditor, ph.root
		ph.frames()
		ph.shot("prefs-folder" + suffix)
	}
}

func TestShotPrefsGroups(t *testing.T) {
	if os.Getenv("SHOTS") == "" {
		t.Skip()
	}
	for _, lang := range []string{"en", "zh-Hans"} {
		for _, dark := range []bool{true, false} {
			for _, width := range []int{940, 640} {
				mode := "light"
				if dark {
					mode = "dark"
				}
				name := fmt.Sprintf("prefs-groups-%s-%s-%d", lang, mode, width)
				t.Run(name, func(t *testing.T) {
					locale := i18n.Locale()
					i18n.SetLocaleFunc(func() string { return lang })
					t.Cleanup(func() { i18n.SetLocaleFunc(func() string { return locale }) })
					ph := newPrefsHarness(t)
					ph.pt.SetLocale(lang)
					ph.pt.SetDark(dark)
					ph.pt.SetSize(width, 680)
					for _, cat := range []string{settings.CatEditor, settings.CatFonts, settings.CatGit, settings.CatDiff} {
						ph.w.section = cat
						ph.frames()
						ph.shot(name + "-" + cat)
					}
					ph.w.section, ph.w.folder = settings.CatVim, ph.root
					ph.w.setFolder(ph.w.scope(), "editorMode", json.RawMessage(`"helix"`))
					ph.frames()
					ph.shot(name + "-folder")
				})
			}
		}
	}
}

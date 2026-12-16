package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fiveleaf/internal/acp"
	"fiveleaf/internal/settings"
	"fiveleaf/locales"
	"github.com/egoist/mygo/i18n"
)

func TestAgentWorkPreferences(test *testing.T) {
	previous := i18n.Locale()
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	test.Cleanup(func() { i18n.SetLocaleFunc(func() string { return previous }) })
	harness := newPrefsHarness(test)
	harness.w.section = settings.CatAgent
	harness.pt.SetDark(false)
	harness.pt.SetLocale("zh-Hans")
	harness.pt.SetSize(980, 850)
	harness.w.settingsTab = "safety"
	harness.frames()
	if !harness.pt.HasText(prefTitle("agentDefaultPermission")) {
		test.Fatal("missing default permission in safety settings")
	}
	harness.w.settingsTab = "chat"
	harness.frames()
	values := map[string]string{
		"agentDefaultPermission": `"read-only"`, "agentSteps": `"verbose"`, "agentStepCollapse": `"nextInput"`,
		"agentRecommendations": "true", "agentCodeView": "false", "agentUsage": `"detailed"`,
		"agentFilePreview": "false", "agentSimulateTyping": "false", "agentBusySend": `"interrupt"`,
	}
	for key, value := range values {
		field, ok := settings.FieldOf(key)
		if !ok || field.Folder || key != "agentDefaultPermission" && !harness.pt.HasText(prefTitle(key)) {
			test.Fatalf("missing or project-scoped chat setting %s", key)
		}
		for _, option := range field.Options {
			if label := prefOption(key, option); label == "" || strings.HasPrefix(label, "pref") {
				test.Fatalf("untranslated %s option %q", key, option)
			}
		}
		harness.w.set(key, json.RawMessage(value))
	}
	harness.frames()
	harness.shot("agent-settings-zh")
	harness.m.s.Flush()
	loaded := settings.Load(harness.m.s.Path())
	for key, value := range values {
		if got := string(loaded.Raw(key)); got != value {
			test.Fatalf("reloaded %s = %s, want %s", key, got, value)
		}
		loaded.Reset(key)
		if !loaded.IsDefaultKey(key) {
			test.Fatalf("reset %s failed", key)
		}
	}
	if !loaded.AgentCodeView || !loaded.AgentFilePreview || !loaded.AgentSimulateTyping || loaded.AgentRecommendations {
		test.Fatal("existing chat behavior changed on reset")
	}
	harness.pt.SetSize(530, 680)
	harness.pt.SetDark(true)
	harness.frames()
	harness.shot("agent-settings-narrow-zh")
}

func TestAgentWorkSteps(test *testing.T) {
	tool := &agentTool{kind: "read", title: "Read data", text: "visible output", status: "completed", turn: 1}
	harness := agentToolViewHarness(test, tool)
	chat, prefs := harness.a.agent, harness.a.settings
	chat.turn, chat.busy = 1, true
	prefs.AgentSteps = "verbose"
	check := func(expected bool) {
		test.Helper()
		harness.settle()
		if harness.tt.HasText(tool.text) != expected {
			test.Fatalf("output visible = %v, want %v for %s / %s, turn %d", !expected, expected, prefs.AgentSteps, prefs.AgentStepCollapse, chat.turn)
		}
	}
	check(true)
	chat.busy = false
	check(false)
	prefs.AgentStepCollapse = "nextInput"
	check(true)
	chat.turn++
	check(false)
	prefs.AgentStepCollapse = "never"
	check(true)
	prefs.AgentSteps = "compact"
	check(false)
	tool.status = "failed"
	check(true)
	clickAgentToolHeader(harness, "Read")
	prefs.AgentSteps = "verbose"
	check(false)
}

func TestAgentWorkViewAndRecommendation(test *testing.T) {
	harness := previewChat(test)
	chat, prefs := harness.a.agent, harness.a.settings
	prefs.AgentFilePreview = false
	change := previewFile(test, harness, "sample.go", "old", "new")
	previewEdit(test, harness, "update", "completed", change)
	if chat.preview.issued != 0 || len(harness.a.cols) > 1 {
		test.Fatal("disabled previews opened a file")
	}
	chat.busy, chat.lastTask = false, agentTaskCompleted
	chat.messages = append(chat.messages, &agentMessage{role: "assistant", text: "Updated the sample."})
	chat.details.open = true
	harness.settle()
	prompt := locales.AgentSuggestReview("sample.go")
	if !harness.tt.HasText(locales.AgentTurnChanges()) || harness.tt.HasText(prompt) {
		test.Fatal("the default coding view must show the diff without suggestions")
	}
	prefs.AgentCodeView = false
	harness.settle()
	if harness.tt.HasText(locales.AgentTurnChanges()) {
		test.Fatal("the coding view is still open")
	}
	chat.details.open = false
	prefs.AgentRecommendations, prefs.AgentUsage = true, "detailed"
	chat.acceptContextUsage(acp.UsageState{Used: 3500, Size: 10000})
	harness.settle()
	if !harness.tt.HasText(locales.AgentWorkCounts("1", "1")) || !harness.tt.HasText("3.5k / 10k") {
		test.Fatalf("missing usage detail: %v", harness.tt.Texts())
	}
	harness.clickDetail(prompt)
	if chat.draft != prompt || chat.busy || harness.tt.HasText(locales.AgentTurnChanges()) {
		test.Fatal("recommendation must populate a draft without starting a turn")
	}
}

func TestAgentWorkReadOnly(test *testing.T) {
	original := acp.Config{Env: map[string]string{"PRESERVE": "1"}}
	configured := chatPermissionConfig(original, "read-only")
	if configured.Env["FIVELEAF_AGENT_PERMISSION"] != "read-only" || configured.Env["PRESERVE"] != "1" || len(original.Env) != 1 {
		test.Fatal("permission must only apply to the new process")
	}
	harness, document := editHarness(test, "readonly.go", "original\n")
	path, err := filepath.EvalSymlinks(document.path)
	if err != nil {
		test.Fatal(err)
	}
	chat := harness.a.agent
	chat.defaultPermission = "read-only"
	handler := harness.a.chatHandler(chat)
	result := make(chan error, 1)
	go func() {
		result <- handler.WriteTextFile(context.Background(), acp.WriteRequest{Path: path, Content: "changed\n"})
	}()
	harness.until("read-only rejection", func() bool {
		select {
		case err = <-result:
			return true
		default:
			return false
		}
	})
	if err == nil || !strings.Contains(err.Error(), "read-only") {
		test.Fatalf("expected read-only rejection, got %v", err)
	}
	if data, readErr := os.ReadFile(path); readErr != nil || string(data) != "original\n" || document.buf.String() != string(data) {
		test.Fatal("read-only chat changed file or buffer")
	}
}

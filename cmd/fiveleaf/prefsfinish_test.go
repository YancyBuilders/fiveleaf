package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fiveleaf/internal/acp"
	"fiveleaf/internal/settings"
)

func TestPrefsDSHDiscovery(t *testing.T) {
	if os.Getenv("FIVELEAF_TEST_DSH") != "1" {
		t.Skip("requires a local DSH ACP profile")
	}
	root := t.TempDir()
	config := acp.Config{Name: "DSH", Command: "dsh", Args: []string{"--profile", "acp"}}
	for attempt := range 2 {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		models, err := acp.DiscoverModels(ctx, config, root)
		cancel()
		if err != nil || len(models) == 0 {
			t.Fatalf("discovery %d: %d models, %v", attempt, len(models), err)
		}
		t.Logf("discovery %d: %d models", attempt, len(models))
	}
}

func TestPrefsDSHReconnect(t *testing.T) {
	if !agentCapabilityEnabled || os.Getenv("FIVELEAF_TEST_DSH") != "1" {
		t.Skip("requires Agent support and a local DSH ACP profile")
	}
	fixture := newHarness(t, true)
	application := fixture.a
	t.Cleanup(application.closeAllAgents)
	server := settings.AgentServer{Name: "DSH", Command: filepath.Join(t.TempDir(), "missing"), Args: []string{"--profile", "acp"}}
	application.settings.AgentServers = map[string]settings.AgentServer{"qa": server}
	application.showAgent()
	chat := application.agent
	chat.provider, chat.draft = "qa", "keep draft"
	application.reconnectChat(chat)
	fixture.untilLong("failed launch", func() bool { return !chat.connecting })
	if chat.err == "" || chat.sessionID != "" {
		t.Fatal("missing adapter did not fail")
	}
	server.Command = "dsh"
	application.settings.AgentServers["qa"] = server
	application.reconnectChat(chat)
	fixture.untilLong("DSH reconnect", func() bool { return !chat.connecting })
	if chat.err != "" || chat.sessionID == "" || chat.draft != "keep draft" || len(chat.models) == 0 {
		t.Fatalf("reconnect failed: %s, models %d, draft kept %v", chat.err, len(chat.models), chat.draft == "keep draft")
	}
}

func TestPrefsCloseModifiedTab(t *testing.T) {
	for choice, action := range []string{"save", "discard", "cancel"} {
		t.Run(action, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "sample.txt")
			if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			state := settings.Load(filepath.Join(t.TempDir(), "settings.json"))
			t.Cleanup(state.Flush)
			state.AutoSave, state.ConfirmUnsaved, state.LastTabAction = true, true, "close"
			host := &fakeHost{folder: root, choice: choice}
			application, tester := untitledApp(t, state, root, host, nil)
			application.openFile(path, true)
			fixture := &harness{t: t, a: application, h: host, tt: tester, root: root}
			fixture.settle()
			editor := application.activeEditor()
			editor.edit(editor.sel, textEdit{0, 0, "changed "})
			application.closeActive()
			step(tester)
			if len(host.asked) != 1 || host.closed != (choice != 2) || (application.activeTab() != nil) != (choice == 2) {
				t.Fatalf("questions %v, closed %v, active %v", host.asked, host.closed, application.activeTab() != nil)
			}
			want := "original"
			if choice == 0 {
				want = "changed original"
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != want {
				t.Fatalf("disk %q, %v", data, err)
			}
		})
	}
}

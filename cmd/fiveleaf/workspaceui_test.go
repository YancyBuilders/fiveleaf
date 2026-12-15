package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fiveleaf/internal/agents"
	"fiveleaf/internal/git"
	"fiveleaf/locales"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

func TestWelcomeRecentLayout(t *testing.T) {
	previous := i18n.Locale()
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(func() string { return previous }) })
	harness := newHarness(t, false)
	harness.tt.SetLocale("zh-Hans")
	if agentCapabilityEnabled {
		harness.a.sessions.loaded = true
		harness.a.sessions.version++
		harness.a.sessions.sessions = []agents.Session{
			{Harness: agents.Codex, ID: "outside", Title: "其他项目", Dir: t.TempDir()},
			{Harness: agents.Codex, ID: "sidebar", Title: "优化会话侧栏", Dir: harness.root, Updated: time.Now()},
			{Harness: agents.Claude, ID: "tabs", Title: "审查标签栏改动", Dir: harness.root, Updated: time.Now().Add(-23 * time.Minute)},
		}
	}
	for _, name := range []string{"desktop-check", "leaf-docs", "playground"} {
		dir := filepath.Join(t.TempDir(), name)
		if err := os.Mkdir(dir, 0755); err != nil {
			t.Fatal(err)
		}
		harness.a.settings.Recent = append(harness.a.settings.Recent, dir)
	}
	harness.a.closed = []closedTab{{path: harness.path("main.go")}, {path: harness.path("go.mod")}, {path: harness.path("README.md")}}
	for _, width := range []int{1100, 540} {
		harness.tt.SetSize(width, 740)
		harness.settle()
		if !harness.tt.HasText("README.md") || !harness.tt.HasText("leaf-docs") {
			t.Fatal(harness.tt.Texts())
		}
		if agentCapabilityEnabled && (!harness.tt.HasText("优化会话侧栏") || harness.tt.HasText("其他项目")) {
			t.Fatal(harness.tt.Texts())
		}
		if width == 1100 {
			harness.shot("welcome-recent")
			resume, foundResume := harness.tt.Find(locales.WelcomeResume())
			quick, foundQuick := harness.tt.Find(locales.WelcomeStart())
			if !foundResume || !foundQuick || quick.H > 40 || quick.X-resume.X < 400 || quick.X-resume.X > 425 {
				t.Fatalf("unexpected welcome columns: resume=%v quick=%v", resume, quick)
			}
		} else {
			harness.shot("welcome-compact")
		}
	}
}

func TestWelcomeCloneDestination(t *testing.T) {
	for address, want := range map[string]string{
		"https://example.org/org/project.git": "project", "git@example.org:org/project.git": "project", "ssh://git@example.org/org/project": "project",
		"https://example.org/..": "", "https://example.org/%2E%2E": "", "https://example.org/.git": "", "file:///tmp/project": "", "--help": "", "https://user:pass@example.org/org/project": "",
	} {
		if got := cloneDestination(address); got != want {
			t.Errorf("%q: got %q, want %q", address, got, want)
		}
	}
}

func TestCommitGraphPreviewAndSearch(t *testing.T) {
	harness := newHarness(t, true)
	run := graphHistoryFixture(harness)
	const filename = "preview file.txt"
	if err := os.WriteFile(filepath.Join(harness.root, filename), []byte("first\nsecond\n"), 0644); err != nil {
		t.Fatal(err)
	}
	run("add", filename)
	run("commit", "-qm", "Add preview file")
	harness.a.run("git.openGraph")
	harness.settleGit()
	graph := harness.a.activeTab().tool.graph
	if len(graph.preview) != 1 || graph.preview[0].Added != 2 || graph.preview[0].Path != filename {
		t.Fatalf("preview %+v, %v", graph.preview, graph.previewErr)
	}
	harness.shot("graph-with-preview")
	if err := harness.tt.Click(locales.GraphFind()); err != nil {
		t.Fatal(err)
	}
	harness.tt.Type("MINA")
	harness.settle()
	if !harness.tt.HasText("Draw merge lanes") || harness.tt.HasText("Add preview file") {
		t.Fatal(harness.tt.Texts())
	}
	parent := t.TempDir()
	destination := filepath.Join(parent, "checkout")
	if err := git.CloneRepository(context.Background(), parent, harness.root, destination); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(destination, filename)); err != nil {
		t.Fatal(err)
	}
}

func TestNotificationApprovalJump(t *testing.T) {
	if !agentCapabilityEnabled {
		t.Skip()
	}
	harness := agentWorkspaceHarness(t)
	workspace := harness.a
	chat := workspace.agent
	workspace.newChatPage()
	setTabTaskFixture(chat, agentTaskApproval)
	chat.taskReceipt = workspace.rememberNotice("Agent", ui.Toast{Title: "Check request", Type: "approval"})
	workspace.noticeHistoryOpen = true
	harness.settle()
	harness.shot("approval-history")
	if err := harness.tt.Click("Check request"); err != nil {
		t.Fatal(err)
	}
	harness.settle()
	if workspace.agent != chat || len(chat.permissions) != 1 || chat.taskReceipt.unread() || workspace.noticeHistoryOpen {
		t.Fatal("approval jump did not preserve the pending request")
	}
}

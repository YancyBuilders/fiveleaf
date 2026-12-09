package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"fiveleaf/internal/agents"
	"fiveleaf/internal/settings"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

// agentViewFixture renders a configured agent without launching a process.
func agentViewFixture(hs *harness) {
	hs.a.settings.AgentServers = map[string]settings.AgentServer{
		"demo": {Name: "Demo Agent", Protocol: "cli", Command: "demo-agent"},
	}
	hs.a.openAgentPage()
}

func sizeChatWorkspace(hs *harness, width float32) {
	hs.a.settings.SidebarRight = true
	hs.a.window.SidebarClosed, hs.a.window.SidebarWidth = false, 420
	hs.tt.SetSize(int(width+hs.a.window.SidebarWidth), 760)
}

func logRoleRuntimeEvent(event roleRuntimeEvent) {
	raw, _ := json.Marshal(event)
	file, err := os.OpenFile(os.Getenv("FIVELEAF_ROLE_LOG"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		os.Exit(2)
	}
	_, err = file.Write(append(raw, '\n'))
	closeErr := file.Close()
	if err != nil || closeErr != nil {
		os.Exit(2)
	}
}

// agentHome makes a home folder of a session of Claude Code in dir, and
// an older one in another folder, and has the tests read it.
func agentHome(t testing.TB, dir string) string {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	now := time.Now()
	for id, cwd := range map[string]string{"here": dir, "there": "/elsewhere"} {
		p := filepath.Join(home, ".claude", "projects", "p-"+id, id+".jsonl")
		os.MkdirAll(filepath.Dir(p), 0o755)
		line := `{"type":"user","message":{"content":"fix ` + id + `"},"cwd":"` + filepath.ToSlash(cwd) + `"}` + "\n"
		if err := os.WriteFile(p, []byte(line), 0o644); err != nil {
			t.Fatal(err)
		}
		if id == "there" {
			os.Chtimes(p, now.Add(-time.Hour), now.Add(-time.Hour))
		}
	}
	return home
}

const sessionContinuationTranscript = `{"role":"user","content":"original task: fix the login flow"}
{"role":"assistant","content":"original progress: the redirect needs a regression test"}
`

func continuationSource(t *testing.T, root string) agents.Session {
	t.Helper()
	path := filepath.Join(t.TempDir(), "history.jsonl")
	if err := os.WriteFile(path, []byte(sessionContinuationTranscript), 0o600); err != nil {
		t.Fatal(err)
	}
	return agents.Session{Harness: agents.Codex, ID: "source-id", Title: "Login repair", Dir: root, Transcript: path}
}

func prefsAgentClick(t *testing.T, ph *prefsHarness, label string) {
	t.Helper()
	ph.frames()
	if _, found := ph.pt.Find(label); found {
		ph.pt.SetSize(940, 1600)
		ph.frames()
	}
	if err := ph.pt.Click(label); err != nil {
		t.Fatal(err)
	}
	ph.frames()
}

func agentRosterHarness(t *testing.T) *harness {
	t.Helper()
	hs := newHarness(t, true)
	hs.a.settings.AgentServers = map[string]settings.AgentServer{
		"alpha": agentTestServer(t, "Alpha", "acp"),
		"beta":  {Name: "Beta", Command: "test-cli", Protocol: "cli", Capabilities: []string{"search"}},
	}
	hs.a.openAgentPage()
	hs.until("roster connection", func() bool { return hs.a.agent.sessionID != "" })
	sizeChatWorkspace(hs, 600)
	hs.settle()
	return hs
}

func agentRichOutputFixture(hs *harness) {
	agentViewFixture(hs)
	tool := &agentTool{title: "Read agent.go", kind: "read", status: "completed", text: "package main\n"}
	hs.a.agent.tools = []*agentTool{tool}
	hs.a.agent.messages = []*agentMessage{
		{role: "user", text: "Explain the update and show a Go example."},
		{role: "thought", text: "Inspect the current implementation.\n\nCheck the behavior before proposing a change."},
		{role: "tool", tool: tool},
		{role: "assistant", text: "## Rendered output\n\n**Ready to use.** Replies keep their structure and `code` stays readable.\n\n- Streaming replies keep your reading position.\n- Tool details remain available when you expand them.\n\n```go\nfunc greet(name string) string {\n    // Keep the original Markdown when copying.\n    return fmt.Sprintf(\"Hello, %s!\", name)\n}\n```\n\n| Item | Result |\n| :--- | :--- |\n| Syntax highlighting | Enabled |\n| Context display | 9% |\n\n> Copy a code block to reuse the exact snippet."},
	}
}

func agentNavigationHarness(t *testing.T, root, savedView string) *harness {
	t.Helper()
	agentHome(t, root)
	s := settings.Default()
	s.MarkdownMode = ""
	w := s.NewWindow()
	w.Folder, w.SidebarView = root, savedView
	h := &fakeHost{folder: root}
	a := newApp(h, s, w)
	t.Cleanup(a.shutdown)
	hs := &harness{t: t, a: a, h: h, root: root, tt: ui.NewTester(a.view, 1200, 760)}
	hs.tt.SetDark(true)
	hs.settle()
	return hs
}

func requireAgentNavigation(t *testing.T, hs *harness, page string) {
	t.Helper()
	a, tt := hs.a, hs.tt
	if a.window.SidebarView != page || a.window.SidebarClosed {
		t.Fatalf("Agent shows %q, closed=%v, want %q open", a.window.SidebarView, a.window.SidebarClosed, page)
	}
	chrome := hs.layoutOf(locales.CmdViewSessions(), locales.PrefsTitle())
	activity, gear := chrome[locales.CmdViewSessions()], chrome[locales.PrefsTitle()]
	if gear.Y < 0 || gear.Y+gear.H > titleBarH || activity.Y < titleBarH {
		t.Fatalf("expected Settings in the title bar and Sessions in the sidebar: settings=%v sessions=%v", gear, activity)
	}
	labels := []string{locales.SessionsStartChat(), locales.AgentRoster(), locales.SessionsFind()}
	if page != "sessions" {
		for _, label := range labels {
			if bounds, found := tt.Find(label); found {
				t.Errorf("Sessions control %q is visible on page %q: %v", label, page, bounds)
			}
		}
		return
	}
	controls := hs.layoutOf(labels...)
	controls[locales.CmdViewSessions()] = activity
	left := float32(0)
	if a.settings.SidebarRight {
		width, _ := a.review.ctx.Size()
		left = width - a.window.SidebarWidth
	}
	for label, bounds := range controls {
		if bounds.W <= 0 || bounds.H <= 0 || bounds.Y < titleBarH || bounds.X < left || bounds.X+bounds.W > left+a.window.SidebarWidth+1 {
			t.Fatalf("%q falls outside the Sessions sidebar at x=%v, width=%v: %v", label, left, a.window.SidebarWidth, bounds)
		}
	}
	start, menu := controls[locales.SessionsStartChat()], controls[locales.AgentRoster()]
	gap := menu.X - (start.X + start.W)
	if menu.Y < activity.Y+activity.H || menu.Y != start.Y || gap < 0 || gap > 12 {
		t.Fatalf("the Sessions launcher must be beside New Chat: new=%v launcher=%v", start, menu)
	}
}

func configureCopilotTestAgent(t testing.TB, hs *harness) string {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "copilot.jsonl")
	hs.a.settings.AgentServers = map[string]settings.AgentServer{
		"chat": {Command: "unused-chat-agent"},
		"copilot-backend": {Command: executable, Args: []string{"-test.run=^TestAgentRoleRuntimeProcess$"},
			Env: map[string]string{"FIVELEAF_ROLE_RUNTIME": "copilot", "FIVELEAF_ROLE_LOG": logPath}},
	}
	hs.a.settings.Copilot = settings.CopilotConfig{Agent: "copilot-backend", Model: "model-b"}
	hs.a.agent.provider, hs.a.agent.draft = "chat", "chat-only text"
	return logPath
}

func prefsAgentHarness(t *testing.T) *prefsHarness {
	ph := newPrefsHarness(t)
	ph.w.section, ph.w.query = settings.CatAgent, "agentServers"
	ph.pt.SetSize(940, 1100)
	ph.frames()
	return ph
}

func writeAgentContextFixture(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func sessionIDs(ss []agents.Session) string {
	ids := make([]string, len(ss))
	for i, s := range ss {
		ids[i] = s.ID
	}
	return strings.Join(ids, " ")
}

func sessionsOfToday(t *testing.T, hs *harness, n int) *sessionsState {
	skipOnWindows(t, "the sessions' folders are POSIX paths")
	a := hs.a
	agentHome(t, hs.root)
	a.sessions.all = 1
	a.showSessions()
	hs.settle()
	st := &a.sessions
	if !st.read.Start(a.root, 0) {
		t.Fatal("cannot hold the session scanner while testing fixed rows")
	}
	t.Cleanup(func() { st.read.Done(a.root) })
	now := time.Now()
	ss := make([]agents.Session, n)
	for i := range ss {
		id := "s" + strconv.Itoa(i)
		ss[i] = agents.Session{Harness: agents.Codex, ID: id, Title: "fix " + id, Dir: hs.root, Updated: now.Add(-time.Duration(i) * time.Second)}
	}
	st.sessions = ss
	st.version++
	hs.settle()
	return st
}

func agentTestServer(t *testing.T, name, protocol string) settings.AgentServer {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return settings.AgentServer{Name: name, Protocol: protocol, Command: exe, Args: []string{"-test.run=^TestAgentAppProcess$"},
		Env: map[string]string{"FIVELEAF_AGENT_TEST": protocol, "ROUND_MEMBER": name}, TimeoutSeconds: 10}
}

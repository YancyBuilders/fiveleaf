package main

import (
	"bytes"
	"image"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"fiveleaf/internal/settings"
	"fiveleaf/locales"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

func TestAgentTabTaskLifecycle(t *testing.T) {
	for _, protocol := range []string{"acp", "cli"} {
		t.Run(protocol, func(t *testing.T) {
			hs := newHarness(t, true)
			app, chat := hs.a, hs.a.agent
			working := roundtableTestServer(t, "Demo", protocol)
			broken := working
			broken.Command = filepath.Join(t.TempDir(), "missing-agent")
			app.settings.AgentServers = map[string]settings.AgentServer{"demo": broken}
			const question = "Review this change"
			chat.draft = question
			app.openAgentPage()
			hs.untilLong("initial connection attempt", func() bool { return !chat.connecting })
			if chat.taskState() != agentTaskIdle {
				t.Fatal("opening a chat with a draft started a task")
			}
			app.sendChat(chat)
			if chat.taskState() != agentTaskRunning {
				t.Fatal("submitting a task did not mark it running")
			}
			hs.untilLong("failed send", func() bool { return !chat.requestInFlight() })
			if chat.taskState() != agentTaskFailed || chat.draft != question || chat.err == "" {
				t.Fatalf("failed task: state=%v draft=%q err=%q", chat.taskState(), chat.draft, chat.err)
			}
			if !slices.Contains(hs.tt.Announcements(), locales.AgentStatusFailed()) {
				t.Fatal("the failed send did not show a task notification")
			}
			app.settings.AgentServers["demo"] = working
			app.beginChat(chat, "")
			hs.untilLong("reconnection", func() bool { return !chat.connecting })
			if chat.err != "" || chat.taskState() != agentTaskFailed {
				t.Fatalf("reconnecting changed the task result: state=%v err=%q", chat.taskState(), chat.err)
			}
			app.sendChat(chat)
			if chat.taskState() != agentTaskRunning {
				t.Fatal("retry still shows the failed turn")
			}
			hs.untilLong("reply to retry", func() bool { return !chat.requestInFlight() })
			if !slices.Contains(hs.tt.Announcements(), locales.AgentStatusCompleted()) {
				t.Fatal("the completed retry did not show a task notification")
			}
			app.disconnectChat(chat)
			if chat.taskState() != agentTaskCompleted {
				t.Fatalf("completed turn lost after disconnect: state=%v err=%q", chat.taskState(), chat.err)
			}
			chat.draft = "Stop this turn"
			app.sendChat(chat)
			app.stopChat(chat)
			if chat.draft != "Stop this turn" {
				t.Fatalf("Stop did not immediately restore the unsent draft: %q", chat.draft)
			}
			hs.untilLong("stopped task settled", func() bool { return !chat.requestInFlight() })
			hs.settle()
			if chat.taskState() != agentTaskIdle || chat.draft != "Stop this turn" {
				t.Fatalf("stopped task: state=%v draft=%q", chat.taskState(), chat.draft)
			}
			if !slices.Contains(hs.tt.Announcements(), locales.AgentTaskIdle()) {
				t.Fatal("stopping the task did not notify that it returned to idle")
			}
		})
	}
}

func TestAgentTabTaskACPStopReason(t *testing.T) {
	for reason, want := range map[string]agentTaskState{
		"cancelled": agentTaskIdle, "refusal": agentTaskFailed, "max_tokens": agentTaskFailed, "max_turn_requests": agentTaskFailed,
	} {
		t.Run(reason, func(t *testing.T) {
			hs, _, _ := lifecycleHarness(t, reason)
			lifecycleSend(t, hs, "Try this task")
			chat := hs.a.agent
			if chat.sessionID == "" || chat.err != "" || chat.taskState() != want {
				t.Fatalf("stop reason %s: state=%v err=%q", reason, chat.taskState(), chat.err)
			}
			message := map[string]string{
				"cancelled": locales.AgentStatusCancelled(), "refusal": locales.AgentReplyDeclined(),
				"max_tokens": locales.AgentReplyTokenLimit(), "max_turn_requests": locales.AgentReplyRequestLimit(),
			}[reason]
			if failure := chat.messages[0].failure; failure == nil || failure.reason != message {
				t.Fatalf("stop reason %s: failure=%+v, want %q", reason, failure, message)
			}
		})
	}
}

func TestAgentTabTaskReplyAndDisconnect(t *testing.T) {
	for _, scenario := range []string{"quiet-reply", "exit-before-reply"} {
		t.Run(scenario, func(t *testing.T) {
			hs, _, _ := lifecycleHarness(t, scenario)
			app, chat := hs.a, hs.a.agent
			app.connectAgent()
			hs.untilLong("connected", func() bool { return chat.sessionID != "" })
			client := chat.client
			const question = "Last question"
			chat.draft = question
			app.sendAgent()
			want := agentTaskFailed
			if scenario == "quiet-reply" {
				want = agentTaskCompleted
				deadline := time.Now().Add(5 * time.Second)
				for {
					if !chat.busy {
						break
					}
					if !chat.promptWritten {
						chat.events.drain()
					} else {
						chat.events.mu.Lock()
						queued := len(chat.events.queue) > 0
						chat.events.mu.Unlock()
						if queued {
							break
						}
					}
					if time.Now().After(deadline) {
						t.Fatal("the prompt result did not reach the UI queue")
					}
					time.Sleep(time.Millisecond)
				}
				client.Close()
				app.disconnectExitedChat(chat, client)
			}
			hs.untilLong("disconnected after prompt", func() bool { return chat.client == nil && !chat.busy })
			if chat.taskState() != want || chat.draft != "" || chat.err == "" {
				t.Fatalf("after disconnect: state=%v draft=%q err=%q", chat.taskState(), chat.draft, chat.err)
			}
			if want == agentTaskFailed && !slices.ContainsFunc(chat.messages, func(msg *agentMessage) bool {
				return msg.role == "user" && msg.text == question && msg.failure != nil && msg.failure.draft.text == question
			}) {
				t.Fatal("the failed prompt is missing from the transcript")
			}
			if scenario == "quiet-reply" && !slices.ContainsFunc(chat.messages, func(msg *agentMessage) bool {
				return msg.role == "system" && msg.text == locales.AgentEmptyReply()
			}) {
				t.Fatal("the empty completed reply is missing its transcript notice")
			}
		})
	}
}

func TestAgentTabTaskIconsHoldStill(t *testing.T) {
	for _, locale := range []string{"en", "zh-Hans", "ja"} {
		t.Run(locale, func(t *testing.T) {
			previous := i18n.Locale()
			i18n.SetLocaleFunc(func() string { return locale })
			t.Cleanup(func() { i18n.SetLocaleFunc(func() string { return previous }) })
			hs := agentWorkspaceHarness(t)
			app := hs.a
			app.window.SidebarClosed = true
			hs.tt.SetScale(2)
			var closeLabels []string
			first := app.activeTab()
			for index, item := range []struct {
				state         agentTaskState
				title, status string
			}{
				{agentTaskRunning, "检查索引", locales.AgentTaskRunning()}, {agentTaskApproval, "更新依赖", locales.AgentTaskApproval()},
				{agentTaskCompleted, "整理日志", locales.AgentStatusCompleted()}, {agentTaskFailed, "运行测试", locales.AgentStatusFailed()}, {agentTaskIdle, "", locales.AgentTaskIdle()},
			} {
				if index > 0 {
					app.newChatPage()
				}
				chat := app.agent
				if item.title != "" {
					chat.messages = []*agentMessage{{role: "user", text: item.title}}
				}
				setTabTaskFixture(chat, item.state)
				last := app.activeTab()
				closeLabels = append(closeLabels, last.closeLabel())
				hs.settle()
				tab, status, close := last.name(), item.status, last.closeLabel()
				bounds := hs.layoutOf(tab, status, close)
				if slot := bounds[status]; slot.W <= 0 || slot.W > 16 || slot.W != slot.H {
					t.Fatalf("status %q does not fit a square icon slot: %v", status, slot)
				}
				if bounds[status].X <= bounds[tab].X || bounds[status].X+bounds[status].W > bounds[close].X || bounds[status].Y >= bounds[tab].Y+bounds[tab].H {
					t.Fatalf("status %q is not between its title and close button: %v", status, bounds)
				}
			}
			last := app.activeTab()
			edges := hs.layoutOf(first.name(), last.closeLabel())
			left, right := edges[first.name()], edges[last.closeLabel()]
			hs.shotRect("agent-tab-tasks-"+locale, image.Rect(int(left.X)-4, int(left.Y)-3, int(right.X+right.W)+8, int(left.Y+left.H)+3), 2)
			rest := hs.layoutOf(closeLabels...)
			for _, state := range []agentTaskState{agentTaskApproval, agentTaskRunning, agentTaskCompleted, agentTaskFailed, agentTaskIdle} {
				setTabTaskFixture(first.tool.chat, state)
				hs.settle()
				label, _, _ := state.mark(app.pal)
				visible := hs.layoutOf(label)[label]
				if visible.X < left.X || visible.X+visible.W > rest[first.closeLabel()].X {
					t.Fatalf("background tab did not update to %q: %v", label, visible)
				}
				sameLayout(t, label, rest, hs.layoutOf(closeLabels...))
			}
		})
	}
}

func TestAgentTabTaskIconMotion(t *testing.T) {
	workbench := &app{pal: darkPal}
	var chat agentChat
	tt := ui.NewTester(func(c *ui.Context) {
		workbench.chatTabStatus(c, &chat, darkPal.strip)
	}, 32, 32)
	for _, test := range []struct {
		state  agentTaskState
		reduce bool
	}{
		{agentTaskRunning, false}, {agentTaskApproval, false}, {agentTaskRunning, false},
		{agentTaskCompleted, false}, {agentTaskFailed, false}, {agentTaskIdle, false}, {agentTaskRunning, true},
	} {
		setTabTaskFixture(&chat, test.state)
		tt.SetPreferences(ui.Preferences{ReduceMotion: test.reduce})
		tt.Frame()
		wantMotion := test.state == agentTaskRunning && !test.reduce
		for range 3 {
			before := bytes.Clone(tt.Image().Pix)
			tt.Advance(125 * time.Millisecond)
			moved := !bytes.Equal(before, tt.Image().Pix)
			if moved != wantMotion {
				t.Fatalf("state %v, reduced motion %v: icon moved = %v, want %v", test.state, test.reduce, moved, wantMotion)
			}
		}
	}
}

func TestAgentTabSearchReadsOnlySelectedCompletion(t *testing.T) {
	hs := agentWorkspaceHarness(t)
	project := hs.a
	first := project.agent
	project.newChatPage()
	second := project.agent
	hs.settle()
	first.lastTask = agentTaskCompleted
	first.taskReceipt = project.rememberNotice("Agent", ui.Toast{Type: "success"})
	second.taskReceipt = project.rememberNotice("Agent", ui.Toast{Type: "approval"})
	hs.settle()
	if !first.taskReceipt.unread() {
		t.Fatal("background completion marked read")
	}
	if err := hs.tt.Click(locales.TabSearchOpen()); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	items := project.pluginPick.items
	if len(items) != 2 || items[1].Label != items[0].Label+" 2" {
		t.Fatalf("expected distinct chat labels: %v", items)
	}
	project.closePluginPicker(0)
	hs.settle()
	if project.agent != first || first.taskReceipt.unread() || !second.taskReceipt.unread() || first.taskState() != agentTaskCompleted {
		t.Fatal("selecting a completion must clear only its receipt and preserve the result")
	}
}

func TestAgentTaskNoticesFollowBackgroundChat(t *testing.T) {
	hs := agentWorkspaceHarness(t)
	workspace, tester := hs.a, hs.tt
	chat := workspace.agent
	const title = "Check the imports"
	chat.messages = []*agentMessage{{role: "user", text: title}}
	workspace.newChatPage()
	sibling := workspace.agent
	hs.settle()
	action := locales.AgentViewChat()
	if tester.HasText(action) {
		t.Fatal("opening an idle conversation showed a task notification")
	}
	tester.Announcements()
	handler := workspace.chatHandler(chat)
	for _, state := range []agentTaskState{agentTaskRunning, agentTaskApproval, agentTaskRunning, agentTaskCompleted} {
		handler.post(func() { setTabTaskFixture(chat, state) })
		hs.settle()
		status, _, _ := state.mark(workspace.pal)
		if got := tester.Announcements(); !slices.Equal(got, []string{title, status}) {
			t.Fatalf("notification for %s: got %q", status, got)
		}
		var buttons int
		for _, label := range tester.Texts() {
			if label == action {
				buttons++
			}
		}
		if buttons != 1 || workspace.agent != sibling {
			t.Fatalf("%s: found %d notification actions, selected original chat = %v", status, buttons, workspace.agent == chat)
		}
		handler.post(func() { chat.messages = append(chat.messages, &agentMessage{role: "assistant", text: "More output"}) })
		hs.settle()
		if got := tester.Announcements(); slices.Contains(got, title) {
			t.Fatalf("streaming output repeated the notification: %q", got)
		}
	}
	if err := tester.Click(action); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if workspace.agent != chat || !workspace.chatShown(chat) || tester.HasText(action) {
		t.Fatal("the notification did not open its own chat and dismiss")
	}
}

func TestAgentTaskNoticeFromBackgroundProject(t *testing.T) {
	frame, projects, tester := railFixture(t, t.TempDir(), t.TempDir())
	owner := projects[0].a
	chat := owner.agent
	chat.connectionAttempted = true
	server := settings.AgentServer{Command: "fixture-acp"}
	owner.settings.AgentServers = map[string]settings.AgentServer{"test": server}
	chat.provider, chat.connected = "test", &agentProvider{id: "test", config: server}
	const title = "Review background project"
	chat.messages = []*agentMessage{{role: "user", text: title}}
	owner.openChatPage(chat)
	handler := owner.chatHandler(chat)
	frame.active = projects[1]
	step(tester)
	handler.post(func() { setTabTaskFixture(chat, agentTaskApproval) })
	step(tester)
	if !tester.HasText(title) || !tester.HasText(locales.AgentTaskApproval()) || frame.active != projects[1] {
		t.Fatal("the background approval notification did not appear in the current project")
	}
	if err := tester.Click(locales.AgentViewChat()); err != nil {
		t.Fatal(err)
	}
	if owner.host.(*fakeHost).showed != owner || !owner.chatShown(chat) {
		t.Fatal("the notification did not bring its owning project and chat forward")
	}
}

func setTabTaskFixture(chat *agentChat, state agentTaskState) {
	chat.busy = state == agentTaskRunning || state == agentTaskApproval
	chat.permissions = nil
	if state == agentTaskApproval {
		chat.permissions = []*agentPermission{{title: "Allow?"}}
	}
	if !chat.busy {
		chat.lastTask = state
	}
}

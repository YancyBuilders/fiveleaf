package main

import (
	"slices"
	"strings"
	"testing"

	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

func TestAgentComposerBusySend(t *testing.T) {
	for _, scenario := range []struct {
		name, setting string
		mods          ui.Modifiers
		interrupt     bool
	}{
		{"EnterQueues", "", 0, false},
		{"CmdOrCtrlInterrupts", "", ui.Cmd, true},
		{"EnterInterrupts", "interrupt", 0, true},
		{"CmdOrCtrlQueues", "interrupt", ui.Cmd, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			hs, logPath, gatePath := lifecycleHarness(t, "codex-stop-ack")
			hs.a.settings.AgentBusySend = scenario.setting
			chat := startBusyComposer(t, hs)
			session := chat.sessionID
			hs.tt.Type("next question")
			hs.key(scenario.mods, ui.KeyEnter)
			if chat.queued == nil || chat.queued.draft.text != "next question" || chat.hasDraft() || chat.stopping != scenario.interrupt {
				t.Fatalf("wrong busy action: queued=%+v draft=%q stopping=%v", chat.queued, chat.draft, chat.stopping)
			}
			if !scenario.interrupt {
				hs.a.stopChat(chat)
			}
			hs.untilLong("cancel notification", func() bool { return lifecycleHas(lifecycleEvents(t, logPath), "cancel", session) })
			hs.tt.Type("keep this draft")
			hs.key(scenario.mods, ui.KeyEnter)
			if chat.turn != 1 || chat.draft != "keep this draft" || len(lifecycleEvents(t, logPath)) != 3 {
				t.Fatal("a second send displaced the pending message before cancellation was acknowledged")
			}
			releaseLifecycleGate(t, gatePath)
			hs.untilLong("stop or follow-up complete", func() bool { return !chat.requestInFlight() })
			if chat.draft != "keep this draft" {
				t.Fatalf("draft changed on completion: %q", chat.draft)
			}
			if scenario.interrupt {
				checkLifecycleCancelledThenReplied(t, lifecycleEvents(t, logPath), session)
			} else if chat.queued == nil || chat.turn != 1 || !hs.tt.HasText(locales.AgentQueuePaused()) {
				t.Fatal("manual stop unexpectedly resumed queued message")
			}
		})
	}
}

func startBusyComposer(t *testing.T, hs *harness) *agentChat {
	t.Helper()
	hs.a.openAgentPage()
	chat := hs.a.agent
	hs.untilLong("chat connected", func() bool { return chat.sessionID != "" && !chat.connecting })
	hs.clickDetail(locales.AgentDraft())
	hs.tt.Type("interrupt this question")
	hs.key(0, ui.KeyEnter)
	hs.untilLong("busy prompt", func() bool { return chat.promptWritten && len(chat.messages) == 2 })
	return chat
}

func TestAgentComposerInterruptDraft(t *testing.T) {
	for _, action := range []string{"send", "edit", "remove", "switch"} {
		t.Run(action, func(t *testing.T) {
			hs, logPath, gatePath := lifecycleHarness(t, "codex-stop-ack")
			hs.a.settings.AgentBusySend = "interrupt"
			chat := startBusyComposer(t, hs)
			hs.tt.Type("inspect module")
			hs.a.addChatDetailFile(chat, hs.path("go.mod"))
			hs.untilLong("file attached", func() bool { return chat.contextLoading == 0 && chat.sources.draft.hasFiles() })
			want := chat.draftPrompt()
			hs.clickDetail(locales.AgentInterruptSend())
			hs.untilLong("waiting on cancellation", func() bool { return hs.tt.HasText(locales.AgentInterruptPending()) })
			switch action {
			case "edit":
				hs.clickDetail(locales.AgentQueueEdit())
			case "remove":
				hs.clickDetail(locales.AgentQueueRemove())
			case "switch":
				hs.a.openFile(hs.path("go.mod"), true)
				hs.untilLong("chat hidden", func() bool { return !hs.a.chatShown(chat) })
			}
			releaseLifecycleGate(t, gatePath)
			hs.untilLong("interrupt finished", func() bool { return !chat.requestInFlight() })
			events := lifecycleEvents(t, logPath)
			if action == "send" {
				if len(events) != 4 || events[3].Kind != "prompt" || events[3].Text != want || chat.queued != nil {
					t.Fatalf("expected one follow-up with attachment, got %+v", events)
				}
				return
			}
			if len(events) != 3 || chat.turn != 1 {
				t.Fatalf("unexpected follow-up: %+v", events)
			}
			if action == "switch" {
				if chat.queued == nil || chat.queued.draft.promptText(chat.queued.draft.text) != want {
					t.Fatal("switching lost the pending attachment")
				}
			} else if chat.queued != nil || action == "edit" && chat.draftPrompt() != want || action == "remove" && chat.hasDraft() {
				t.Fatalf("pending message after %s: draft=%q queue=%+v", action, chat.draftPrompt(), chat.queued)
			}
		})
	}
}

func TestAgentACPQueuedFollowUpPreservesNextDraft(t *testing.T) {
	hs, logPath := agentRoleHarness(t, "permission")
	connectAgentModelTest(t, hs)
	app, chat := hs.a, hs.a.agent
	client := chat.client
	chat.draft = "First question"
	app.sendChat(chat)
	hs.untilLong("first prompt sent", func() bool { return chat.promptWritten && len(chat.permissions) == 1 })
	chat.draft = "Follow-up with a file"
	app.addChatDetailFile(chat, hs.path("go.mod"))
	hs.untilLong("file attachment", func() bool { return chat.contextLoading == 0 && chat.sources.draft.hasFiles() })
	wanted := chat.draftPrompt()
	hs.settle()
	hs.shot("agent-queue-action-and-approval")
	if err := hs.tt.Click(locales.AgentQueueFollowUp()); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if chat.queued == nil {
		t.Fatalf("queue action did not stage the draft: active=%v err=%q", chat.canQueueDraft(), chat.err)
	}
	if chat.hasDraft() || !hs.tt.HasText(locales.AgentQueuedFollowUp()) || len(queuedTestPrompts(t, logPath)) != 1 {
		t.Fatal("queueing should clear the composer and wait for the first prompt")
	}
	hs.shot("agent-queued-follow-up")
	hs.tt.Type("Still typing the next draft")
	if chat.draft != "Still typing the next draft" {
		t.Fatalf("queue action did not return keyboard focus to the composer: %q", chat.draft)
	}
	chat.permissions[0].choose("allow")
	hs.untilLong("queued prompt sent", func() bool { return chat.turn == 2 && len(chat.permissions) == 1 })
	prompts := queuedTestPrompts(t, logPath)
	if chat.client != client || chat.queued != nil || chat.draft != "Still typing the next draft" ||
		len(prompts) != 2 || !strings.HasSuffix(prompts[1].Text, "[user]\n"+wanted+"\n\n") || strings.Contains(prompts[1].Text, chat.draft) {
		t.Fatalf("queued follow-up changed connection, draft, or payload: draft=%q prompts=%+v", chat.draft, prompts)
	}
	chat.permissions[0].choose("allow")
	hs.untilLong("follow-up complete", func() bool { return !chat.busy })
	if chat.pendingQueued || len(queuedTestPrompts(t, logPath)) != 2 {
		t.Fatal("the submitted follow-up was left queued or dispatched twice")
	}
}

func TestAgentACPQueuedFollowUpStaysPausedAfterStop(t *testing.T) {
	hs, logPath := agentRoleHarness(t, "permission")
	connectAgentModelTest(t, hs)
	app, chat := hs.a, hs.a.agent
	client := chat.client
	chat.draft = "First question"
	app.sendChat(chat)
	hs.untilLong("waiting on approval", func() bool { return chat.promptWritten && len(chat.permissions) == 1 })
	chat.draft = "Keep this follow-up"
	app.queueChatDraft(chat)
	queued := chat.queued
	if queued == nil {
		t.Fatal("follow-up was not queued")
	}
	app.stopChat(chat)
	hs.untilLong("original turn finished after stop", func() bool { return !chat.busy })
	if chat.client != client || chat.lastTask != agentTaskCompleted || chat.queued != queued ||
		!hs.tt.HasText(locales.AgentQueuePaused()) || len(queuedTestPrompts(t, logPath)) != 1 {
		t.Fatal("Stop should park the follow-up even after a late end_turn")
	}
	chat.draft = "Send this manually"
	app.sendChat(chat)
	hs.untilLong("manual prompt on same connection", func() bool { return chat.turn == 2 && len(chat.permissions) == 1 })
	chat.permissions[0].choose("allow")
	hs.untilLong("manual prompt complete", func() bool { return !chat.busy })
	if chat.queued != queued || len(queuedTestPrompts(t, logPath)) != 2 {
		t.Fatal("an unrelated turn resumed the paused follow-up")
	}
	if err := hs.tt.Click(locales.AgentQueueEdit()); err != nil {
		t.Fatal(err)
	}
	hs.untilLong("queued message restored for editing", func() bool { return chat.queued == nil })
	if chat.draft != "Keep this follow-up" {
		t.Fatalf("edited draft = %q", chat.draft)
	}
}

func queuedTestPrompts(t *testing.T, path string) []roleRuntimeEvent {
	t.Helper()
	return slices.DeleteFunc(agentRoleEvents(t, path), func(event roleRuntimeEvent) bool { return event.Kind != "prompt" })
}

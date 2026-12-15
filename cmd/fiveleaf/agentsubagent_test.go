package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"fiveleaf/internal/acp"
	"fiveleaf/locales"
	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/ui"
)

func (hs *harness) openSubagentList() {
	hs.t.Helper()
	hs.clickDetail(locales.AgentChatDetails())
	hs.clickDetail(locales.AgentSubagents())
}

func TestAgentSubagentRowOwnsItsTranscript(t *testing.T) {
	hs := newHarness(t, true)
	agentViewFixture(hs)
	chat := hs.a.agent
	chat.sessionID, chat.busy = "parent-session", true
	child := &agentSubagent{
		id: "parent-session:subagent:review-1", title: "Review routing",
		description: "Check the route and report the failing case",
		status:      "running", startedAt: time.Now().Add(-time.Minute),
	}
	chat.subagents = []*agentSubagent{child}
	chat.messages = []*agentMessage{{role: "user", text: "Review this change"}}
	hs.settle()
	if hs.tt.HasText(child.title) || hs.tt.HasText(child.description) {
		t.Fatal("child activity escaped the closed conversation details")
	}
	hs.clickDetail(locales.AgentChatDetails())
	if hs.tt.HasText(child.title) || !hs.tt.HasText(locales.RunningActive("1")) {
		t.Fatal("conversation details should contain only the live count")
	}
	hs.clickDetail(locales.AgentSubagents())
	if !hs.tt.HasText("Review routing") || !hs.tt.HasText("Check the route and report the failing case") {
		t.Fatal("the subagent announcement is not visible in conversation details")
	}
	child.messages = []*agentMessage{{role: "assistant", text: "The route rejects an empty path."}}
	hs.settle()
	if !hs.tt.HasText(child.messages[0].text) {
		t.Fatal("the open panel did not update while the child was running")
	}
	hs.clickDetail(child.title)
	if !hs.tt.HasText(child.messages[0].text) || hs.tt.HasText(locales.AgentChatAddSource()) {
		t.Fatal("the thread did not replace the overview with its own transcript")
	}
	hs.key(0, ui.KeyEscape)
	hs.settle()
	if !hs.tt.HasText(locales.AgentSubagentActive()) || hs.tt.HasText(locales.AgentChatAddSource()) {
		t.Fatal("Escape did not return to the subagent list")
	}
	hs.clickDetail(child.title)
	if !hs.tt.HasText("The route rejects an empty path.") {
		t.Fatal("opening the subagent did not show its own transcript")
	}
	child.status, child.finishedAt = "completed", time.Now()
	hs.settle()
	texts := hs.tt.Texts()
	header := slices.Index(texts, child.title)
	if header < 0 || !hs.tt.HasText("The route rejects an empty path.") || slices.Contains(texts[header+1:], locales.AgentStatusRunning()) {
		t.Fatal("a finished subagent still looks like it is running")
	}
	hs.clickDetail(locales.AgentSubagentBack())
	if !hs.tt.HasText(locales.AgentSubagentEnded()+" · 1") || hs.tt.HasText(locales.AgentSubagentActive()+" · 1") || !chat.busy {
		t.Fatal("a finished subagent must move to the ended group while the parent is busy")
	}
	hs.clickDetail(child.title)
	hs.clickDetail(locales.AgentHideChatDetails())
	if hs.tt.HasText(child.title) || hs.tt.HasText(child.messages[0].text) {
		t.Fatal("closing the panel left child output in the conversation")
	}
}

func TestAgentSubagentAcceptsACPAnnouncement(t *testing.T) {
	hs := newHarness(t, true)
	agentViewFixture(hs)
	chat := hs.a.agent
	chat.sessionID, chat.busy = "parent-session", true
	var update acp.Update
	copyAgentJSON(map[string]any{
		"sessionId": "parent-session",
		"_meta": map[string]any{"update": map[string]any{
			"sessionUpdate": "subagent_update", "sessionId": "parent-session:subagent:child",
			"title": "Review routing", "description": "Check the route", "state": map[string]any{"state": "running"},
		}},
	}, &update)
	hs.a.chatHandler(chat).Update(update)
	hs.settle()
	child := chat.subagentByID("parent-session:subagent:child")
	if child == nil || child.status != "running" || child.title != "Review routing" {
		t.Fatalf("subagent announcement was not applied: %+v", chat.subagents)
	}
	var chunk acp.Update
	copyAgentJSON(map[string]any{
		"sessionId": "parent-session",
		"update":    map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "Found the failing case."}},
		"_meta":     map[string]any{"fiveleaf_subagent": "parent-session:subagent:child"},
	}, &chunk)
	hs.a.chatHandler(chat).Update(chunk)
	hs.settle()
	if len(child.messages) != 1 || child.messages[0].text != "Found the failing case." {
		t.Fatalf("a subagent's message was not attached to its row: %+v", child.messages)
	}
}

func TestAgentSubagentAdoptsThoughtBeforeAnnouncement(t *testing.T) {
	hs := newHarness(t, true)
	agentViewFixture(hs)
	chat := hs.a.agent
	chat.sessionID, chat.busy = "parent-session", true
	handler := hs.a.chatHandler(chat)
	var thought acp.Update
	copyAgentJSON(map[string]any{
		"sessionId": "parent-session",
		"update": map[string]any{"sessionUpdate": "agent_thought_chunk", "messageId": "child-thought",
			"content": map[string]string{"type": "text", "text": "Reading the delegated file."}},
	}, &thought)
	handler.Update(thought)
	hs.settle()
	child := &agentSubagent{id: "parent-session:subagent:child", title: "Review routing", status: "running"}
	chat.subagents = []*agentSubagent{child}
	var announcement acp.Update
	copyAgentJSON(map[string]any{
		"sessionId": "parent-session",
		"_meta": map[string]any{"update": map[string]any{
			"sessionUpdate": "subagent_update", "sessionId": child.id, "title": child.title,
		}},
	}, &announcement)
	handler.Update(announcement)
	hs.settle()
	if hs.tt.HasText("Reading the delegated file.") {
		t.Fatal("the delegated thought remained in the conversation")
	}
	hs.openSubagentList()
	if len(child.messages) != 1 || child.messages[0].text != "Reading the delegated file." || !hs.tt.HasText("Reading the delegated file.") {
		t.Fatal("the thought before the subagent announcement did not move into the child transcript")
	}
}

func TestAgentSubagentOwnsItsToolCalls(t *testing.T) {
	hs := newHarness(t, true)
	agentViewFixture(hs)
	chat := hs.a.agent
	chat.sessionID, chat.busy = "parent-session", true
	child := &agentSubagent{id: "parent-session:subagent:child", title: "Review routing", status: "running"}
	chat.subagents = []*agentSubagent{child}
	var update acp.Update
	copyAgentJSON(map[string]any{
		"sessionId": "parent-session",
		"update": map[string]any{
			"sessionUpdate": "tool_call", "toolCallId": "child-read", "title": "Read child file",
			"kind": "read", "status": "completed", "_meta": map[string]any{"fiveleaf_subagent": child.id},
		},
	}, &update)
	hs.a.chatHandler(chat).Update(update)
	hs.settle()
	if len(child.tools) != 1 || child.tools[0].title != "Read child file" {
		t.Fatalf("subagent tool was not linked to its row: %+v", child.tools)
	}
	if hs.tt.HasText("child file") || hs.tt.HasText(child.title) {
		t.Fatal("the child tool is visible outside conversation details")
	}
	hs.openSubagentList()
	if !hs.tt.HasText("Read child file") || hs.tt.HasText(locales.AgentSubagentWaiting()) {
		t.Fatal("a tool-only update should replace the waiting state")
	}
}

func TestAgentSubagentLifecycle(t *testing.T) {
	hs := newHarness(t, true)
	agentViewFixture(hs)
	chat := hs.a.agent
	chat.sessionID, chat.busy = "parent", true
	handler := hs.a.chatHandler(chat)
	announce := func(session, state, reason string) {
		fields := map[string]any{"sessionUpdate": "subagent_update", "sessionId": "worker"}
		if state != "" {
			fields["state"] = map[string]any{"state": state, "stopReason": reason}
		}
		var update acp.Update
		copyAgentJSON(map[string]any{"sessionId": session, "_meta": map[string]any{"update": fields}}, &update)
		handler.Update(update)
		hs.settle()
	}
	announce("parent", "running", "")
	child := chat.subagentByID("worker")
	if child == nil {
		t.Fatal("worker not announced")
	}
	announce("parent", "idle", "cancelled")
	ended := child.finishedAt
	for _, state := range []string{"", "unknown", "idle"} {
		announce("parent", state, "")
		if label, done := agentSubagentStatus(child); !done || label != locales.AgentStatusCancelled() || ended.IsZero() || child.finishedAt != ended {
			t.Fatalf("late metadata changed the cancelled state: %+v", child)
		}
	}
	announce("other", "running", "")
	if child.status != "cancelled" {
		t.Fatal("an unrelated session restarted the worker")
	}
	announce("parent", "running", "")
	if agentSubagentDone(child) || child.startedAt.Before(ended) || !child.finishedAt.IsZero() {
		t.Fatalf("a resumed child kept its previous timer: %+v", child)
	}
	chat.finishPendingTask(agentTaskIdle, "cancelled")
	if child.status != "cancelled" || !agentSubagentDone(child) {
		t.Fatal("stopping the session left a child running")
	}
}

func TestAgentSubagentStreamsStaySeparate(t *testing.T) {
	hs := newHarness(t, true)
	agentViewFixture(hs)
	chat := hs.a.agent
	chat.sessionID, chat.busy, chat.adapterName = "parent", true, "@agentclientprotocol/codex-acp"
	handler := hs.a.chatHandler(chat)
	emit := func(owner string, fields map[string]any) {
		var update acp.Update
		copyAgentJSON(map[string]any{"sessionId": "parent", "_meta": map[string]any{"fiveleaf_subagent": owner}, "update": fields}, &update)
		handler.Update(update)
	}
	for _, owner := range []string{"", "one", "two"} {
		emit(owner, map[string]any{"sessionUpdate": "agent_message_chunk", "messageId": "shared", "content": map[string]string{"type": "text", "text": "reply-" + owner}})
		emit(owner, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "shared", "kind": "read", "title": "Read file-" + owner, "status": "completed"})
	}
	hs.settle()
	for _, owner := range []string{"one", "two"} {
		child := chat.subagentByID(owner)
		if child == nil || len(child.messages) != 1 || child.messages[0].text != "reply-"+owner || len(child.tools) != 1 || child.tools[0].title != "Read file-"+owner {
			t.Fatalf("shared IDs mixed streams for %s: %+v", owner, child)
		}
		if hs.tt.HasText("reply-"+owner) || hs.tt.HasText("file-"+owner) {
			t.Fatal("child activity leaked into the main chat")
		}
	}
	if !hs.tt.HasText("reply-") || !hs.tt.HasText("file-") {
		t.Fatal("parent output missing")
	}
	hs.openSubagentList()
	if !hs.tt.HasText("file-one") || !hs.tt.HasText("file-two") {
		t.Fatal("missing the latest activity for parallel calls")
	}
	hs.shot("agent-subagents-live")
	hs.clickDetail(agentSubagentLabel(chat.subagentByID("one")))
	if !hs.tt.HasText("reply-one") || hs.tt.HasText("reply-two") || hs.tt.HasText("file-two") {
		t.Fatal("the first transcript did not isolate the child stream")
	}
	hs.clickDetail(locales.AgentSubagentNext())
	if !hs.tt.HasText("reply-two") || hs.tt.HasText("reply-one") || hs.tt.HasText("file-one") {
		t.Fatal("the second transcript did not isolate the child stream")
	}
}

func TestAgentSubagentCoordinationDoesNotRenderToolCards(t *testing.T) {
	hs := newHarness(t, false)
	agentViewFixture(hs)
	chat := hs.a.agent
	chat.sessionID, chat.busy = "parent", true
	chat.ensureSubagent("worker").title = "Verify UI"
	for _, call := range []struct {
		name, id string
		input    map[string]any
	}{
		{"wait", "coordination", map[string]any{"receiverThreadIds": []string{"thread"}, "agentsStates": map[string]any{}}},
		{"wait", "all", map[string]any{"senderThreadId": "root", "receiverThreadIds": []string{}, "agentsStates": map[string]any{}}},
		{"wait", "ordinary", map[string]any{"command": "wait for normal process"}},
	} {
		agentOutputUpdate(t, hs, map[string]any{"sessionUpdate": "tool_call", "toolCallId": call.id, "title": call.name, "kind": "other", "status": "in_progress", "rawInput": call.input})
	}
	if slices.Contains(hs.tt.Texts(), "wait") || hs.tt.HasText(locales.AgentToolCalls()) || !hs.tt.HasText("wait for normal process") {
		t.Fatalf("unexpected wait cards: %q", hs.tt.Texts())
	}
	agentOutputUpdate(t, hs, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "coordination", "status": "failed", "rawOutput": "Wait failed"})
	if !hs.tt.HasText("Wait failed") {
		t.Fatal("a coordination error disappeared")
	}
}

func TestAgentSubagentHistoryKeepsLatestResultVisible(t *testing.T) {
	hs := newHarness(t, false)
	agentViewFixture(hs)
	chat := hs.a.agent
	chat.details.open, chat.details.showAgents = true, true
	child := chat.ensureSubagent("check")
	child.title = "Check the greeting"
	child.tools = []*agentTool{{title: "Read file '/tmp/app/sample.txt'", kind: "read", status: "completed", locations: []agentLocation{{Path: "/tmp/app/sample.txt"}}}}
	child.messages = []*agentMessage{{role: "assistant", text: "Earlier progress"}, {role: "assistant", text: "Latest result"}}
	for _, width := range []int{1440, 390, 200} {
		hs.a.window.SidebarClosed = true
		hs.tt.SetSize(width, 680)
		hs.settle()
		if hs.tt.HasText("Earlier progress") || !hs.tt.HasText("Latest result") || hs.tt.HasText("Read sample.txt") {
			t.Fatalf("missing compact live result at %d", width)
		}
		if bounds := hs.detailBounds(child.title); bounds.X < 0 || bounds.X+bounds.W > float32(width) {
			t.Fatalf("subagent outside the workspace at %d: %+v", width, bounds)
		}
		if width == 390 {
			hs.shot("agent-subagents-narrow")
		}
	}
	hs.clickDetail(child.title)
	if !hs.tt.HasText("Earlier progress") || !hs.tt.HasText("Latest result") || !hs.tt.HasText("Read sample.txt") {
		t.Fatal("opening the history lost the child transcript")
	}
}

func TestAgentSubagentThreadNavigation(t *testing.T) {
	hs := newHarness(t, true)
	agentViewFixture(hs)
	chat := hs.a.agent
	chat.sessionID, chat.busy = "main", true
	chat.messages = []*agentMessage{{role: "user", text: "Verify both packages"}}
	first, second, third := chat.ensureSubagent("one"), chat.ensureSubagent("two"), chat.ensureSubagent("three")
	first.title, second.title, third.title = "Review handlers", "Review routing", "Verify build"
	first.status, first.finishedAt, third.status = "completed", time.Now(), "requires_action"
	first.messages = []*agentMessage{{role: "assistant", text: "All handlers passed"}}
	second.messages = []*agentMessage{{role: "assistant", text: "Checking the routes"}}
	hs.settle()
	draft := hs.detailBounds(locales.AgentDraft())
	hs.clickDetail(locales.AgentChatDetails())
	if !hs.tt.HasText(locales.AgentSubagentCompletedCount("1")) || hs.tt.HasText(first.title) || hs.tt.HasText(second.title) {
		t.Fatal("missing completion count or child activity leaked into summary")
	}
	hs.clickDetail(locales.AgentSubagents())
	if hs.detailBounds(third.title).Y >= hs.detailBounds(second.title).Y || hs.detailBounds(second.title).Y >= hs.detailBounds(first.title).Y {
		t.Fatal("approval and running threads must precede completed threads")
	}
	hs.shot("agent-thread-overview")
	hs.clickDetail(second.title)
	if hs.tt.HasText(first.title) || hs.tt.HasText(third.title) || !hs.tt.HasText("Checking the routes") {
		t.Fatal("selecting one thread still shows the other threads")
	}
	second.status, second.finishedAt = "completed", time.Now()
	second.messages = append(second.messages, &agentMessage{role: "assistant", text: "All routes passed"})
	hs.settle()
	if !hs.tt.HasText("All routes passed") || hs.tt.HasText(first.title) {
		t.Fatal("changing the sort order moved the selection")
	}
	hs.key(ui.Alt, ui.KeyRight)
	hs.settle()
	if !hs.tt.HasText(third.title) || hs.tt.HasText(second.title) || !hs.tt.HasText(locales.AgentTaskApproval()) {
		t.Fatal("next did not follow spawn order")
	}
	hs.key(ui.Alt, ui.KeyRight)
	hs.settle()
	if !hs.tt.HasText(first.title) || !hs.tt.HasText("All handlers passed") {
		t.Fatal("next did not wrap to the first thread")
	}
	hs.key(ui.Alt, ui.KeyLeft)
	hs.settle()
	if !hs.tt.HasText(third.title) || hs.tt.HasText(first.title) {
		t.Fatal("previous did not return to the last thread")
	}
	hs.key(0, ui.KeyEscape)
	hs.settle()
	if !hs.tt.HasText(first.title) || !hs.tt.HasText(second.title) || !hs.tt.HasText(third.title) {
		t.Fatal("Escape did not restore the thread list")
	}
	hs.key(0, ui.KeyEscape)
	hs.settle()
	if chat.details.open || hs.detailBounds(locales.AgentDraft()) != draft || hs.tt.HasText("All routes passed") {
		t.Fatal("closing the panel changed the parent chat")
	}
}

func TestAgentSubagentThreadActivityOrder(t *testing.T) {
	hs := newHarness(t, true)
	agentViewFixture(hs)
	chat := hs.a.agent
	chat.sessionID, chat.busy = "main", true
	child := chat.ensureSubagent("worker")
	child.title = "Check module"
	handler := hs.a.chatHandler(chat)
	emit := func(fields map[string]any) {
		var update acp.Update
		copyAgentJSON(map[string]any{"sessionId": "main", "_meta": map[string]any{"fiveleaf_subagent": "worker"}, "update": fields}, &update)
		handler.Update(update)
	}
	reply := func(text string) {
		emit(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": text}})
	}
	reply("Checking ")
	reply("module")
	emit(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "call", "title": "Read go.mod", "kind": "read", "status": "in_progress"})
	reply("Found the module")
	emit(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "call", "status": "completed", "rawOutput": "module tiny"})
	hs.settle()
	if len(child.messages) != 2 || child.messages[0].text != "Checking module" || child.messages[1].text != "Found the module" || len(child.tools) != 1 {
		t.Fatalf("anonymous reply chunks were joined across a tool call: %d messages, %d calls", len(child.messages), len(child.tools))
	}
	hs.openSubagentList()
	hs.clickDetail(child.title)
	if hs.detailBounds("Checking module").Y >= hs.detailBounds("Read go.mod").Y || hs.detailBounds("Read go.mod").Y >= hs.detailBounds("Found the module").Y {
		t.Fatal("the transcript reordered messages and tool calls")
	}
	hs.clickDetail("Read go.mod")
	if !hs.tt.HasText("module tiny") {
		t.Fatal("opening a child tool did not show its output")
	}
	hs.shot("agent-thread-activity")
}

func TestAgentSubagentThreadScrollAndParent(t *testing.T) {
	hs := newHarness(t, false)
	agentViewFixture(hs)
	chat := hs.a.agent
	chat.sessionID, chat.busy = "main", true
	parent := chat.ensureSubagent("build")
	parent.title = "Build app"
	var announcement acp.Update
	copyAgentJSON(map[string]any{"sessionId": "main", "_meta": map[string]any{
		"fiveleaf_subagent_parent": "build",
		"update":                   map[string]any{"sessionUpdate": "subagent_update", "sessionId": "check", "title": "Check build output"},
	}}, &announcement)
	hs.a.chatHandler(chat).Update(announcement)
	hs.settle()
	child := chat.subagentByID("check")
	if child == nil || child.parent != parent {
		t.Fatal("lost the immediate parent on a nested announcement")
	}
	child.messages = []*agentMessage{{role: "assistant", text: strings.Repeat("Build succeeded.\n\n", 56)}}
	hs.a.window.SidebarClosed = true
	hs.tt.SetSize(390, 680)
	hs.settle()
	hs.openSubagentList()
	hs.clickDetail(child.title)
	if !hs.tt.HasText(parent.title) || child.scroll.MaxY <= 0 || child.scroll.Y != child.scroll.MaxY {
		t.Fatalf("nested transcript missing parent or not following its end: %.1f/%.1f", child.scroll.Y, child.scroll.MaxY)
	}
	child.scroll.Y = 38
	child.messages = append(child.messages, &agentMessage{role: "assistant", text: "More output"})
	hs.settle()
	if child.scroll.Y != 38 {
		t.Fatalf("a live reply pulled the reader to %.1f", child.scroll.Y)
	}
	hs.clickDetail(locales.AgentSubagentPrevious())
	if hs.tt.HasText(child.title) || !hs.tt.HasText(parent.title) {
		t.Fatal("previous button did not switch to the parent")
	}
	hs.clickDetail(locales.AgentSubagentNext())
	if child.scroll.Y != 38 || !hs.tt.HasText(child.title) {
		t.Fatal("switching threads lost the reading position")
	}
	hs.clickDetail(locales.AgentJumpLatest())
	if child.scroll.Y != child.scroll.MaxY {
		t.Fatal("could not return to live updates")
	}
	hs.clickDetail(locales.AgentSubagentBack())
	if chat.details.thread != nil || !chat.details.open || !hs.tt.HasText(locales.AgentSubagentActive()) {
		t.Fatal("back did not restore the subagent list")
	}
}

func TestAgentSubagentTurnHistory(t *testing.T) {
	hs := newHarness(t, true)
	agentViewFixture(hs)
	chat := hs.a.agent
	chat.sessionID, chat.busy = "root", true
	child := chat.ensureSubagent("child")
	child.title = "Check imports"
	child.description = "Inspect the original list"
	child.messages = []*agentMessage{{role: "assistant", text: "First report", streamID: "same"}}
	child.tools = []*agentTool{{id: "read", title: "Read imports", status: "completed"}}
	child.startedAt = time.Now().Add(-time.Minute)
	child.status, child.finishedAt = "completed", child.startedAt.Add(15*time.Second)
	var update acp.Update
	copyAgentJSON(map[string]any{"sessionId": "root", "_meta": map[string]any{"update": map[string]any{
		"sessionUpdate": "subagent_update", "sessionId": "child", "state": map[string]string{"state": "running"},
		"description": "Inspect the new list",
		"_meta":       map[string]string{"model": "provider/team/example-model", "reasoningEffort": "high"},
	}}}, &update)
	hs.a.chatHandler(chat).Update(update)
	hs.settle()
	if len(child.previous) != 1 || len(child.tools) > 0 || len(child.messages) > 0 {
		t.Fatal("a subsequent turn overwrote the previous one")
	}
	child.messages = []*agentMessage{{role: "assistant", text: "Second report", streamID: "same"}}
	hs.openSubagentList()
	hs.clickDetail(child.title)
	if !hs.tt.HasText("First report") || !hs.tt.HasText("Second report") || hs.tt.HasText("Read imports") || !hs.tt.HasText("example-model · High") {
		t.Fatal("the two turns or their disclosure state are missing")
	}
	if hs.tt.HasText("Inspect the original list") || !hs.tt.HasText("Inspect the new list") {
		t.Fatal("a collapsed turn should hide only its own assignment")
	}
	hs.clickDetail(locales.AgentSubagentElapsed("15s"))
	if !hs.tt.HasText("Read imports") || !hs.tt.HasText("Second report") || !hs.tt.HasText("Inspect the original list") {
		t.Fatal("opening the first turn lost the live reply")
	}
	hs.clickDetail(locales.PanelMaximize())
	if !hs.tt.HasText(locales.PanelRestore()) || hs.tt.HasText(locales.AgentDraft()) || !hs.tt.HasText("provider/team/example-model · High") {
		t.Fatal("the thread did not fill the chat workspace")
	}
	hs.clickDetail(locales.PanelRestore())
	if !hs.tt.HasText(locales.AgentDraft()) || !hs.tt.HasText("Read imports") {
		t.Fatal("restoring the panel lost the open history")
	}
}

func subagentPanelFixture(hs *harness) {
	agentViewFixture(hs)
	chat := hs.a.agent
	chat.messages = []*agentMessage{{role: "user", text: "核对订单并检查导入结果"}}
	now := time.Now()
	active := chat.ensureSubagent("orders")
	active.title, active.startedAt = "核对订单", now.Add(-200*time.Second)
	active.tools = []*agentTool{{kind: "read", title: "Read orders.csv", status: "in_progress", startedAt: now}}
	imports := chat.ensureSubagent("imports")
	imports.title, imports.status = "检查导入结果", "completed"
	imports.model, imports.effort = "example-model", "high"
	imports.startedAt, imports.finishedAt = now.Add(-time.Hour-92*time.Second), now.Add(-time.Hour)
	imports.tools = []*agentTool{{title: "Read import.csv", status: "completed"}}
	imports.messages = []*agentMessage{{role: "assistant", text: "**导入完成**\n\n- 已读取 `import.csv` 的 248 条订单。\n- 剔除 37 条退单后，剩余 **211** 条。"}}
	prior := chat.ensureSubagent("schema")
	prior.title, prior.status = "检查字段格式", "completed"
	prior.startedAt, prior.finishedAt = now.Add(-5*time.Hour-time.Minute), now.Add(-5*time.Hour)
	chat.details.open, chat.details.showAgents = true, true
}

func TestAgentSubagentPanelLayout(t *testing.T) {
	locale := i18n.Locale()
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(func() string { return locale }) })
	hs := newHarness(t, false)
	hs.tt.SetLocale("zh-Hans")
	hs.tt.SetScale(2)
	hs.tt.SetSize(1440, 900)
	subagentPanelFixture(hs)
	chat := hs.a.agent
	chat.details.showAgents = false
	hs.settle()
	if !hs.tt.HasText("1 个运行中") || !hs.tt.HasText("2 完成") || hs.tt.HasText("核对订单\n") {
		t.Fatal("incorrect summary counts")
	}
	hs.shot("subagents-summary")
	hs.clickDetail(locales.AgentSubagents())
	if !hs.tt.HasText("活跃 · 1") || !hs.tt.HasText("已结束 · 2") || !hs.tt.HasText("3m 20s") || !hs.tt.HasText("Read orders.csv") {
		t.Fatal("missing grouped live activity")
	}
	hs.shot("subagents-list")
	hs.clickDetail("检查导入结果")
	if !hs.tt.HasText("用时 1m 32s") || hs.tt.HasText("Read import.csv") {
		t.Fatal("completed thread did not fold activity")
	}
	hs.shot("subagents-detail")
}

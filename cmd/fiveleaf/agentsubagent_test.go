package main

import (
	"testing"
	"time"

	"fiveleaf/internal/acp"
	"fiveleaf/locales"
)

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
	if !hs.tt.HasText("Review routing") || !hs.tt.HasText("Check the route and report the failing case") {
		t.Fatal("the subagent announcement is not visible in the conversation")
	}
	child.messages = []*agentMessage{{role: "assistant", text: "The route rejects an empty path."}}
	hs.settle()
	if err := hs.tt.Click("Review routing"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if !hs.tt.HasText("The route rejects an empty path.") {
		t.Fatal("opening the subagent did not show its own transcript")
	}
	child.status, child.finishedAt = "completed", time.Now()
	hs.settle()
	if !hs.tt.HasText(locales.AgentStatusCompleted()) {
		t.Fatal("a finished subagent still looks like it is running")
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
}

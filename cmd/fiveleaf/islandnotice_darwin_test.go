package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestIslandNoticeCopy(t *testing.T) {
	owner := newHarness(t, true).a
	island := agentIsland{expanded: true, inbox: true}
	for index, toast := range []ui.Toast{{Title: "没有插件为 go 提供语言服务器"}, {Title: "Build", Description: "first\nsecond"}} {
		receipt := owner.rememberNotice("FiveLeaf", toast)
		island.enqueue(owner, nil, toast, receipt, time.Now())
		island.click(-4 - 2*index)
		if got := owner.services.ReadClipboard(); got != []string{"没有插件为 go 提供语言服务器", "Build\nfirst\nsecond"}[index] {
			t.Fatalf("copied %q", got)
		}
		if !receipt.unread() || !island.expanded || !island.inbox {
			t.Fatal("copy changed notification state")
		}
	}
}

func TestIslandNoticeReadPreservesApproval(t *testing.T) {
	owner := newHarness(t, true).a
	var island agentIsland
	now := time.Now()
	completed, pending := new(agentChat), new(agentChat)
	toast := ui.Toast{Type: "success", Title: "Review"}
	completed.taskReceipt = owner.rememberNotice("Agent", toast)
	island.change(owner, completed, agentTaskCompleted, now)
	island.change(owner, pending, agentTaskApproval, now)
	island.enqueue(owner, completed, toast, completed.taskReceipt, now)
	island.notices[0].receipt.read()
	if !island.refreshNotices(now) || completed.taskReceipt.unread() || len(island.notices) != 0 || len(island.tasks) != 1 || island.tasks[0].chat != pending {
		t.Fatal("reading a completion must leave the pending approval intact")
	}
}

func TestIslandNoticeHistory(t *testing.T) {
	owner := newHarness(t, true).a
	var island agentIsland
	now := time.Now()
	chat := owner.agent
	chat.messages = []*agentMessage{{role: "assistant", text: "previous"}, {role: "user", text: "next"}}
	if islandReply(chat) != "" {
		t.Fatal("preview reused an earlier reply")
	}
	chat.messages = append(chat.messages, &agentMessage{role: "assistant", text: "Tests\npassed"})
	toast := ui.Toast{Title: "Review", Type: "success", Description: "Completed"}
	receipt := owner.rememberNotice("Agent", toast)
	island.enqueue(owner, chat, toast, receipt, now)
	if island.previewText != "Tests passed" || island.notices[0].detail != "Completed" || owner.settings.Notifications[0].Description != "Completed" {
		t.Fatal("reply should be previewed without persisting its content")
	}
	if island.refreshNotices(now.Add(4*time.Second)) || !island.refreshNotices(now.Add(5*time.Second)) || island.rowCount() != 1 || island.previewText != "" {
		t.Fatal("preview timeout should keep the unread item")
	}
	island.expanded = true
	other := owner.rememberNotice("FiveLeaf", ui.Toast{Title: "Build"})
	island.enqueue(owner, nil, ui.Toast{Title: "Build"}, other, now)
	island.refreshNotices(now)
	if !island.inbox || !island.previewUntil.IsZero() || island.rowCount() != 2 {
		t.Fatal("an incoming notification interrupted the open inbox")
	}
	receipt.read()
	if !island.refreshNotices(now) || island.rowCount() != 1 || island.notices[0].title != "Build" {
		t.Fatal("bell and island disagree after reading one item")
	}
	owner.settings.Notifications = nil
	if !island.refreshNotices(now) || island.rowCount() != 0 || island.inbox {
		t.Fatal("clearing the bell left stale island items")
	}
}

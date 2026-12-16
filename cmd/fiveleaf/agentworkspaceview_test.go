//go:build fiveleaf_agents

package main

import (
	"slices"
	"testing"
	"time"

	"fiveleaf/locales"
	"github.com/egoist/mygo/i18n"
)

func TestAgentWorkspacePermissionEntry(t *testing.T) {
	hs := agentWorkspaceHarness(t)
	hs.tt.SetSize(1320, 860)
	chat := hs.a.agent
	chat.permissionInitialized, chat.defaultPermission = true, "read-only"
	hs.a.settings.AgentDefaultPermission = "workspace-write"
	hs.settle()
	hs.clickDetail(locales.AgentWorkspaceDirectory())
	if !hs.tt.HasText(locales.PrefOptAgentDefaultPermissionReadonly()) {
		t.Fatal("workspace should display the session launch permission")
	}
	hs.clickDetail(locales.PrefTitleAgentDefaultPermission())
	if len(hs.h.settingsShown) != 1 || hs.h.settingsShown[0] != "agent:agentDefaultPermission" || chat.defaultPermission != "read-only" {
		t.Fatalf("unexpected permission navigation: %v", hs.h.settingsShown)
	}
}

func TestAgentInlineChanges(t *testing.T) {
	previous := i18n.Locale()
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(func() string { return previous }) })
	hs := agentWorkspaceHarness(t)
	hs.tt.SetLocale("zh-Hans")
	hs.tt.SetSize(880, 880)
	hs.tt.SetDark(false)
	hs.a.settings.AgentCodeView = true
	chat := hs.a.agent
	edit := &agentTool{kind: "edit", status: "completed", editorWrite: true, turn: 1, changes: []agentChange{
		{path: hs.path("order.go"), existed: true, oldText: "old\n", newText: "new\n"},
		{path: hs.path("order_test.go"), newText: "test\n"},
	}}
	chat.turn = 2
	chat.tools = []*agentTool{edit}
	chat.messages = []*agentMessage{{role: "user", text: "优化订单查询"}, {role: "tool", tool: edit}, {role: "assistant", text: "已优化查询并补充测试。"}, {role: "user", text: "测试结果如何？"}, {role: "assistant", text: "测试通过。"}}
	hs.settle()
	hs.clickDetail(locales.CardFilesChanged(2))
	hs.shot("inline-changes")
	hs.clickDetail(locales.AgentReviewChange() + ": order.go")
	column := hs.a.column()
	if diff := column.tabs[column.active].diff; diff == nil || diff.snapshot == "" {
		t.Fatal("expected first turn snapshot")
	}
}

func TestAgentTraceBeforeTools(t *testing.T) {
	start := time.Unix(1000, 0)
	chat := &agentChat{busy: true, turn: 2, turnStarted: start, messages: []*agentMessage{{role: "user", text: "check"}}}
	turns, total, _, _ := traceEntries(chat, "", start.Add(3*time.Second))
	if len(turns) != 1 || !turns[0].running || turns[0].title != "check" || total.label() != "3.00 s" {
		t.Fatal("missing active turn before first tool")
	}
	chat.tools = []*agentTool{{turn: 2, status: "completed", startedAt: start, finishedAt: start.Add(time.Second)}}
	turns, _, _, _ = traceEntries(chat, "", start.Add(4*time.Second))
	if len(turns) != 1 || !turns[0].running || len(turns[0].children) != 1 || turns[0].label() != "4.00 s" {
		t.Fatal("lost active turn after tool finished")
	}
	chat.busy = false
	chat.turnFinished = start.Add(5 * time.Second)
	turns, _, _, _ = traceEntries(chat, "", start.Add(time.Hour))
	if turns[0].running || turns[0].label() != "5.00 s" {
		t.Fatal("turn timer did not stop")
	}
}

func TestAgentTraceOverlap(t *testing.T) {
	start := time.Unix(1000, 0)
	chat := &agentChat{tools: []*agentTool{
		{turn: 1, kind: "read", status: "completed", startedAt: start, finishedAt: start.Add(8 * time.Second)},
		{turn: 1, kind: "search", status: "completed", startedAt: start.Add(3 * time.Second), finishedAt: start.Add(10 * time.Second)},
		{turn: 1, kind: "edit", status: "completed", startedAt: start},
	}}
	turns, total, _, _ := traceEntries(chat, "", start.Add(time.Hour))
	if len(turns) != 1 || total.label() != "10.00 s" || turns[0].label() != "10.00 s" {
		t.Fatal("parallel steps must share wall time and completed steps must not keep ticking")
	}
	left, size := traceBar(100, 10*time.Second, 3*time.Second, 7*time.Second)
	if left != 30 || size != 70 {
		t.Fatalf("unexpected parallel interval %v + %v", left, size)
	}
	filtered, span, _, _ := traceEntries(chat, "search", start.Add(time.Hour))
	if len(filtered) != 1 || len(filtered[0].children) != 1 || span != total {
		t.Fatal("search changed timeline scale or included unrelated steps")
	}
}

func TestAgentTraceViews(t *testing.T) {
	previous := i18n.Locale()
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(func() string { return previous }) })
	hs := agentWorkspaceHarness(t)
	hs.tt.SetLocale("zh-Hans")
	hs.tt.SetSize(796, 880)
	hs.a.settings.AgentCodeView = true
	chat := hs.a.agent
	chat.turn = 2
	chat.usage.total, chat.usage.rate = 6200, 42.8
	chat.tools = nil
	chat.messages = nil
	start := time.Now().Add(-time.Minute)
	add := func(turn uint64, kind, title string, from, to int) {
		tool := &agentTool{kind: kind, title: title, status: "completed", turn: turn,
			startedAt: start.Add(time.Duration(from) * time.Millisecond), finishedAt: start.Add(time.Duration(to) * time.Millisecond)}
		chat.tools = append(chat.tools, tool)
		chat.messages = append(chat.messages, &agentMessage{role: "tool", tool: tool})
	}
	chat.messages = append(chat.messages, &agentMessage{role: "user", text: "定位问题"})
	add(1, "search", "定位问题", 0, 8400)
	chat.messages = append(chat.messages, &agentMessage{role: "user", text: "修复对话跳转与思考计时"})
	add(2, "read", "读取文件", 8400, 11600)
	add(2, "edit", "修改文件", 11600, 13050)
	add(2, "read", "读取变更", 13050, 14250)
	add(2, "think", "生成审查意见", 14250, 31350)
	member := &agentSubagent{id: "review", title: "Claude Code", model: "Hy4", turn: 2, status: "completed", tools: chat.tools[3:5]}
	for _, tool := range member.tools {
		tool.subagent = member
	}
	chat.subagents = []*agentSubagent{member}
	add(2, "execute", "运行测试", 31350, 37050)
	failed := chat.tools[len(chat.tools)-1]
	failed.status, failed.text = "failed", "思考结束后，计时器仍在更新\nTestTimer failed"
	hs.settle()
	hs.clickDetail(locales.WorkspaceTrace())
	hs.shot("trace-tree")
	if !hs.tt.HasText("37.05 s") || !hs.tt.HasText("生成审查意见") || !hs.tt.HasText("1 项失败") {
		t.Fatalf("missing trace details: %v", hs.tt.Texts())
	}
	hs.clickDetail(locales.WorkspaceTimeline())
	hs.shot("trace-timeline")
	if !hs.tt.HasText("10s") || !hs.tt.HasText("37.05s") {
		t.Fatal("missing timeline ticks")
	}
	hs.tt.SetDark(false)
	hs.settle()
	hs.shot("trace-timeline-light")
	hs.clickDetail(locales.TraceTree())
	hs.shot("trace-tree-light")
	hs.clickDetail(locales.WorkspaceTimeline())
	hs.clickDetail(locales.TraceOutput())
	if hs.tt.HasText(locales.TraceOutput()) || !hs.tt.HasText("TestTimer failed") {
		t.Fatalf("expected output on first click: %v", hs.tt.Texts())
	}
	hs.clickDetail(locales.TraceCollapse())
	if hs.tt.HasText("生成审查意见") {
		t.Fatal("collapse left child visible")
	}
	hs.clickDetail(locales.TraceExpand())
	hs.clickDetail(locales.TraceTree())
	if !hs.tt.HasText("生成审查意见") || hs.tt.HasText("37.05s") {
		t.Fatal("tree did not restore child")
	}
}

func TestAgentWorkspaceViews(t *testing.T) {
	previous := i18n.Locale()
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(func() string { return previous }) })
	hs := agentWorkspaceHarness(t)
	hs.tt.SetLocale("zh-Hans")
	hs.tt.SetDark(false)
	hs.tt.SetSize(1320, 860)
	hs.a.showSessions()
	hs.a.settings.AgentCodeView = true
	chat := hs.a.agent
	chat.draft = "补充空订单的测试"
	tool := &agentTool{kind: "edit", title: "Edit", status: "completed", startedAt: time.Now().Add(-time.Second), finishedAt: time.Now(), expanded: true, expansionSet: true}
	tool.changes = []agentChange{{path: hs.path("order.go"), existed: true, oldText: "user := repo.FindUser(id)\n", newText: "users := repo.FindUsers(ids)\nuser := users[id]\n"}}
	now := time.Now()
	read := &agentTool{kind: "read", title: "Read order.go", status: "completed"}
	search := &agentTool{kind: "search", title: "Search FindUser", status: "completed"}
	tests := &agentTool{kind: "execute", title: "Bash", targetKind: "command", target: "pytest -q", status: "completed", text: "..................\n18 passed in 2.30s", startedAt: now.Add(-2300 * time.Millisecond), finishedAt: now}
	chat.tools = []*agentTool{read, search, tool, tests}
	read.startedAt, search.startedAt = now.Add(-90*time.Second), now.Add(-80*time.Second)
	chat.messages = []*agentMessage{{role: "user", text: "优化订单列表查询，避免逐条读取用户信息，并补充测试。", modelLabel: "Hy4-flash"}, {role: "assistant", text: "订单列表里每条记录都会单独查一次用户。我把这些请求合并成一次批量查询。", startedAt: now.Add(-100 * time.Second)}, {role: "tool", tool: read}, {role: "tool", tool: search}, {role: "tool", tool: tool}}
	chat.messages = append(chat.messages, &agentMessage{role: "tool", tool: tests})
	chat.subagents = []*agentSubagent{
		{id: "backend", title: "后端开发", status: "completed", startedAt: now.Add(-2 * time.Minute), finishedAt: now.Add(-75 * time.Second), messages: []*agentMessage{{role: "assistant", text: "批量查询已实现"}}},
		{id: "tests", title: "测试工程师", avatar: 1, status: "completed", startedAt: now.Add(-85 * time.Second), finishedAt: now.Add(-20 * time.Second), messages: []*agentMessage{{role: "assistant", text: "18 项测试通过"}}},
		{id: "review", title: "代码审查", avatar: 2, status: "running", startedAt: now.Add(-time.Minute), description: "正在检查边界条件"},
	}
	chat.team.tasks = []agentPlan{{"定位重复查询 · @后端开发", "completed"}, {"合并查询 · @后端开发", "completed"}, {"补充测试 · @测试工程师", "completed"}, {"检查边界条件 · @代码审查", "in_progress"}}
	hs.settle()
	if !chat.details.open {
		t.Fatal("expected details dock alongside the conversation")
	}
	if hs.tt.HasText(locales.WorkspaceWritten()) || !hs.tt.HasText(locales.WorkspaceInspect()) {
		t.Fatal("an unconfirmed edit must be reviewable without claiming a write")
	}
	tool.editorWrite = true
	hs.settle()
	if !hs.tt.HasText(locales.WorkspaceWritten()) {
		t.Fatal("missing editor write confirmation")
	}
	hs.shot("workspace-chat")
	if slices.Contains(hs.tt.Texts(), locales.WorkspaceChanges()) || !hs.tt.HasText(locales.CardFilesChanged(1)) {
		t.Fatal("expected inline changes without a changes tab")
	}
	if !hs.tt.HasText("批量查询已实现") || !hs.tt.HasText("正在检查边界条件") || !hs.tt.HasText("Hy4-flash") {
		t.Fatal("missing completed or active member preview or reply model")
	}
	if !hs.tt.HasText(locales.WorkspaceReads(1) + " · " + locales.WorkspaceSearches(1)) {
		t.Fatal("missing lookup summary before edit")
	}
	hs.clickDetail(locales.AgentToolCalls())
	if !hs.tt.HasText("Read") || !hs.tt.HasText("Search") || !hs.tt.HasText(locales.WorkspaceInspect()) {
		t.Fatalf("opening lookup summary must preserve the edit card: %v", hs.tt.Texts())
	}
	hs.clickDetail("后端开发")
	if chat.page != workspaceTeam || chat.details.thread != chat.subagents[0] || chat.details.showAgents {
		t.Fatal("member details should open in the team tab")
	}
	hs.clickDetail(locales.AgentSubagentBack())
	hs.clickDetail(locales.WorkspaceConversation())
	hs.clickDetail(locales.WorkspaceAll())
	if chat.page != workspaceTeam || chat.team.tab != 0 {
		t.Fatal("view all must open the team roster")
	}
	hs.clickDetail(locales.WorkspaceConversation())
	hs.clickDetail(locales.AgentHideChatDetails())
	hs.settle()
	if chat.details.open {
		t.Fatal("dismissed details reopened")
	}
	hs.clickDetail(locales.AgentChatDetails())
	if hs.tt.HasText(locales.AgentContextComposition()) {
		t.Fatal("usage details tab should be removed from the agent workspace")
	}
	for _, item := range []struct {
		label string
		page  agentWorkspacePage
		shot  string
	}{
		{locales.WorkspaceTrace(), workspaceTrace, "workspace-trace"},
		{locales.AgentTeam(), workspaceTeam, "workspace-team"},
		{locales.WorkspaceConversation(), workspaceChat, "workspace-return"},
	} {
		hs.clickDetail(item.label)
		if chat.page != item.page || chat.draft != "补充空订单的测试" {
			t.Fatalf("failed to switch to %s with draft intact", item.label)
		}
		hs.shot(item.shot)
		if item.page == workspaceTrace {
			hs.clickDetail(locales.AgentTurnNumber("1"))
			if hs.tt.HasText(read.title) {
				t.Fatal("collapsed turn shows tools")
			}
			hs.clickDetail(locales.AgentTurnNumber("1"))
			if !hs.tt.HasText(read.title) || !hs.tt.HasText(search.title) {
				t.Fatal("trace turn did not expand")
			}
			if !hs.tt.HasText("Bash") || !hs.tt.HasText("pytest -q") {
				t.Fatal("trace should show the test command")
			}
			hs.clickDetail(locales.WorkspaceTimeline() + " · " + locales.WorkspaceActivity())
			hs.clickDetail(locales.AgentTools() + " · Read")
			if chat.traceKind != "Read" || hs.tt.HasText(tool.title) || !hs.tt.HasText(read.title) {
				t.Fatal("read filter should hide edits")
			}
			hs.clickDetail(locales.WorkspaceTimeline() + " · Read")
			hs.clickDetail(locales.AgentTools() + " · " + locales.WorkspaceActivity())
			if !hs.tt.HasText(tool.title) {
				t.Fatal("clearing the activity filter should restore edits")
			}
		}
	}
	hs.clickDetail(locales.PrefTitleAgentRolePresets())
	hs.shot("workspace-bots")
	hs.clickDetail(locales.AgentBuiltinRoles())
	if !hs.tt.HasText(locales.WorkspaceRoles(len(agentRolePresets))) {
		t.Fatal("built-in bot count does not match catalog")
	}
	if !hs.tt.HasText(locales.WorkspaceStartBot()) {
		t.Fatal("missing bot actions")
	}
	hs.clickDetail(locales.WorkspaceStartBot())
	if hs.a.agent == chat || !hs.a.agent.hasRole() {
		t.Fatal("expected separate bot chat")
	}
}

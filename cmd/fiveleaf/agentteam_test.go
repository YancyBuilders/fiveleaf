//go:build fiveleaf_agents

package main

import (
	"testing"
	"time"

	"fiveleaf/locales"
	"github.com/egoist/mygo/i18n"
)

func TestAgentTeamOverview(t *testing.T) {
	locale := i18n.Locale()
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	t.Cleanup(func() { i18n.SetLocaleFunc(func() string { return locale }) })
	hs := newHarness(t, false)
	hs.tt.SetLocale("zh-Hans")
	hs.tt.SetSize(1240, 820)
	subagentPanelFixture(hs)
	chat := hs.a.agent
	chat.openTeamPage(nil)
	chat.team = agentTeamState{enabled: true, tasks: []agentPlan{{"核对订单总数", "in_progress"}, {"生成汇总报告", "pending"}, {"检查导入结果", "completed"}, {"检查字段格式", "completed"}}}
	now := time.Now()
	chat.subagents[1].startedAt, chat.subagents[1].finishedAt = now.Add(-180*time.Second), now.Add(-60*time.Second)
	chat.subagents[2].startedAt, chat.subagents[2].finishedAt = now.Add(-240*time.Second), now.Add(-110*time.Second)
	chat.subagents[2].messages = []*agentMessage{{role: "assistant", text: "订单编号和金额字段格式一致。", startedAt: chat.subagents[2].finishedAt}}
	chat.subagents[1].messages[0].startedAt = chat.subagents[1].finishedAt
	hs.settle()
	hs.shot("team-overview")
	if !hs.tt.HasText("生成汇总报告") || !hs.tt.HasText(locales.WorkspaceMembers()) || !hs.tt.HasText(locales.WorkspaceQueue()) || !hs.tt.HasText(locales.WorkspaceDuration()) {
		t.Fatal("missing timeline or queue")
	}
	hs.clickDetail(locales.WorkspaceEvents())
	preview := hs.detailBounds("Read import.csv")
	if preview.W < 150 || preview.X+preview.W > 690 {
		t.Fatalf("event preview outside the left column: %+v", preview)
	}
	hs.shot("team-events")
	chat.team.query = "订单编号"
	hs.settle()
	if !hs.tt.HasText("订单编号和金额字段格式一致。") || hs.tt.HasText("Read orders.csv") {
		t.Fatal("event search failed")
	}
	hs.tt.SetSize(390, 740)
	hs.settle()
	hs.shot("team-narrow")
}

func TestAgentTeamKeepsDraftLayout(t *testing.T) {
	for _, width := range []float32{1040, 600} {
		hs := newHarness(t, true)
		sizeChatWorkspace(hs, width)
		agentViewFixture(hs)
		hs.settle()
		hs.tt.Type("Keep this draft")
		hs.settle()
		before := hs.detailBounds(locales.AgentDraft())
		for _, action := range []string{locales.AgentTeam(), locales.AgentTeamEnable(), locales.AgentTeamDisable(), locales.WorkspaceConversation()} {
			hs.clickDetail(action)
			if after := hs.detailBounds(locales.AgentDraft()); after != before || hs.a.agent.draft != "Keep this draft" {
				t.Fatalf("%s at width %v: draft moved from %v to %v or lost text", action, width, before, after)
			}
		}
		if hs.a.agent.details.showAgents || hs.a.agent.page != workspaceChat {
			t.Fatal("returning to chat should leave the team panel closed")
		}
	}
}

func TestAgentTeamModelPicker(t *testing.T) {
	hs, _ := agentRoleHarness(t, "thinking")
	hs.a.window.SidebarClosed = true
	connectAgentModelTest(t, hs)
	chat := hs.a.agent
	thinkingRailTest(t, hs)
	hs.clickDetail(locales.AgentTeamCollaboration())
	if !chat.team.enabled || !chat.team.selected || !hs.tt.HasText(locales.AgentTeamOn()) || chat.page != workspaceChat {
		t.Fatal("model picker did not enable collaboration in place")
	}
	hs.shot("team-picker")
	hs.clickDetail(locales.AgentTeamCollaboration())
	if chat.team.enabled || !hs.tt.HasText(locales.AgentTeamOff()) {
		t.Fatal("model picker did not disable collaboration")
	}
}

func TestAgentTeamPanel(t *testing.T) {
	hs := newHarness(t, true)
	agentViewFixture(hs)
	chat := hs.a.agent
	hs.settle()
	hs.clickDetail(locales.AgentTeam())
	if chat.team.enabled || !hs.tt.HasText(locales.AgentTeamEmpty()) {
		t.Fatal("opening the panel must not enable delegation")
	}
	hs.clickDetail(locales.AgentTeamEnable())
	if !chat.team.enabled || !chat.team.selected {
		t.Fatal("team selection not recorded")
	}
	chat.team.tasks = []agentPlan{{content: "Sum · @lead", status: "completed"}}
	chat.subagents = []*agentSubagent{{id: "sum", title: "Calculate", status: "idle", messages: []*agentMessage{{role: "assistant", text: "329"}}}}
	hs.settle()
	hs.clickDetail(locales.AgentTeamTasks() + " · 1")
	hs.clickDetail(locales.AgentTeamDisable())
	if chat.team.enabled || !hs.tt.HasText("Sum · @lead") {
		t.Fatal("turning off team mode must keep the board")
	}
	hs.clickDetail(locales.AgentTeamMessages())
	if !hs.tt.HasText("329") {
		t.Fatal("missing member reply")
	}
}

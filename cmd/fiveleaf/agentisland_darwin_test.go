package main

import (
	"testing"
	"time"

	"fiveleaf/internal/settings"
)

func TestAgentIslandLifecycle(t *testing.T) {
	var island agentIsland
	first, second := new(agentChat), new(agentChat)
	first.provider, second.provider = "codex", "codex"
	now := time.Now()
	island.change(new(app), first, agentTaskRunning, now)
	island.change(new(app), second, agentTaskRunning, now)
	island.change(new(app), first, agentTaskApproval, now.Add(time.Second))
	if len(island.tasks) != 2 || island.tasks[0].start != now || island.tasks[0].state != agentTaskApproval {
		t.Fatal("approval must keep the original task and start time")
	}
	island.change(new(app), second, agentTaskFailed, now)
	if island.expire(now.Add(actionNoticeTimeout-time.Millisecond)) || !island.expire(now.Add(actionNoticeTimeout)) || len(island.tasks) != 1 || island.tasks[0].chat != first {
		t.Fatal("only the finished task should expire")
	}
	island.change(new(app), first, agentTaskCompleted, now)
	island.change(new(app), first, agentTaskRunning, now.Add(time.Second))
	if island.expire(now.Add(time.Hour)) || !island.change(nil, first, agentTaskIdle, now) || len(island.tasks) != 0 {
		t.Fatal("retry must cancel expiry and discard must remove the task")
	}
}

func TestAgentIslandBackgroundProject(t *testing.T) {
	if !agentCapabilityEnabled {
		t.Skip("requires fiveleaf_agents")
	}
	frame, projects, _ := railFixture(t, t.TempDir(), t.TempDir())
	var island agentIsland
	for _, project := range projects {
		chat := project.a.agent
		chat.connectionAttempted = true
		chat.provider = "codex"
		island.change(project.a, chat, agentTaskRunning, time.Now())
	}
	frame.active = projects[1]
	island.hidden = true
	island.click(3)
	owner := projects[0].a
	if owner.host.(*fakeHost).showed != owner || !owner.chatShown(owner.agent) {
		t.Fatal("wrong project selected for same-name agents")
	}
}

func TestAgentIslandClickOpensTaskChat(t *testing.T) {
	if !agentCapabilityEnabled {
		t.Skip("requires fiveleaf_agents")
	}
	frame, projects, _ := railFixture(t, t.TempDir(), t.TempDir())
	owner := projects[0].a
	chat := owner.agent
	owner.settings.AgentServers = map[string]settings.AgentServer{"fixture": {Name: "Fixture", Protocol: "cli", Command: "fixture"}}
	owner.initChatTarget(chat)
	var island agentIsland
	island.change(owner, chat, agentTaskRunning, time.Now())
	frame.active = projects[1]
	island.showTask(0)
	if owner.host.(*fakeHost).showed != owner || owner.agent != chat || !owner.chatShown(chat) {
		t.Fatal("clicking a running island task did not show its conversation")
	}
}

func TestAgentIslandFrame(t *testing.T) {
	area := islandRect(-1440, 20, 1440, 880)
	frame := islandFrame(area, railPoint{X: -10, Y: 40}, 380, 218)
	if frame != islandRect(-380, 20, 380, 218) {
		t.Fatalf("expanded panel escaped the secondary display: %v", frame)
	}
}

func TestAgentIslandOverlap(t *testing.T) {
	primary := islandRect(0, 0, 1920, 1080)
	left := islandRect(-1440, 0, 1440, 900)
	above := islandRect(0, 1080, 1440, 900)
	crossing := islandRect(-500, 200, 600, 400)
	if islandOverlap(crossing, left, 1080) <= islandOverlap(crossing, primary, 1080) || islandOverlap(islandRect(50, -300, 200, 100), above, 1080) != 20000 {
		t.Fatal("wrong display overlap for Quartz coordinates")
	}
}

func TestAgentIslandExternalFocus(t *testing.T) {
	var island agentIsland
	if !island.followDisplay() || island.display.Size.Width == 0 {
		t.Fatal("no display selected without a focused FiveLeaf window")
	}
}

func TestAgentIslandDisplayFocus(t *testing.T) {
	primary := islandRect(0, 0, 1920, 1080)
	secondary := islandRect(-1440, 0, 1440, 900)
	visible := islandRect(-1440, 20, 1440, 850)
	saved := railPoint{X: 300, Y: 700}
	island := agentIsland{anchor: saved}
	if island.moveToDisplay(primary, primary) || island.anchor != saved {
		t.Fatal("first focus lost the saved position")
	}
	if !island.moveToDisplay(secondary, visible) || island.anchor != (railPoint{X: -720, Y: 864}) {
		t.Fatalf("expected top center below the secondary menu bar, got %v", island.anchor)
	}
	dragged := railPoint{X: -400, Y: 600}
	island.anchor = dragged
	if island.moveToDisplay(secondary, visible) || island.anchor != dragged {
		t.Fatal("same-screen focus moved the island")
	}
	if !island.moveToDisplay(primary, primary) || island.anchor != primary.islandTop() {
		t.Fatal("returning to the primary display did not recenter the island")
	}
}

func TestAgentIslandFocusedTheme(t *testing.T) {
	light, dark := &palette{}, &palette{dark: true}
	owner := &app{pal: light}
	front := &app{pal: dark}
	island := agentIsland{tasks: []islandTask{{owner: owner}}, focused: &frame{active: &desktop{a: front}}}
	if island.currentTheme() != dark {
		t.Fatal("background task overrode focused window theme")
	}
	island.focused = nil
	if island.currentTheme() != light {
		t.Fatal("missing fallback after closing the focused window")
	}
}

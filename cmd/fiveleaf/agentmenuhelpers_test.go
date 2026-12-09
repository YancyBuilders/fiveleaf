package main

import (
	"fiveleaf/locales"
)

func (hs *harness) openAgentMenuItems() []*agentMenuItem {
	if !hs.a.agentMenu.open {
		return nil
	}
	return hs.a.agentMenuItems(hs.a.agentMenu.agentMenuOrigin)
}

func (hs *harness) openAgentMenu(button string) {
	hs.t.Helper()
	launcher := button == locales.AgentRoster()
	if launcher && !hs.a.sessionsVisible() {
		hs.a.run("view.sessions")
		hs.settle()
	}
	if err := hs.tt.Click(button); err != nil {
		hs.t.Fatal(err)
	}
	if menu := &hs.a.agentMenu; !menu.open || menu.launcher != launcher {
		hs.t.Fatalf("clicking %q did not open its menu", button)
	}
}

func (hs *harness) chooseSessionsAgentItem(label string) {
	hs.t.Helper()
	if !hs.a.sessionsVisible() {
		hs.t.Fatalf("Sessions must already be visible when choosing %q", label)
	}
	hs.openAgentMenu(locales.AgentRoster())
	if err := hs.tt.Click(label); err != nil {
		hs.t.Fatal(err)
	}
	hs.settle()
}

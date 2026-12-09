package main

import (
	"testing"

	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

func connectAgentModelTest(t *testing.T, hs *harness) {
	t.Helper()
	hs.a.showAgent()
	if chat := hs.a.agent; !chat.connecting && chat.client == nil {
		hs.a.connectAgent()
	}
	hs.untilLong("model connection", func() bool { return !hs.a.agent.connecting })
	if s := hs.a.agent; s.err != "" || s.sessionID == "" || len(s.models) == 0 {
		t.Fatalf("model connection: error=%q session=%q models=%v", s.err, s.sessionID, s.models)
	}
	hs.settle()
}

func chooseAgentModelTest(t *testing.T, hs *harness, id string) {
	t.Helper()
	if err := hs.tt.Click(locales.AgentModel()); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if err := hs.tt.Click(id); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	hs.untilLong("model selection", func() bool { return !hs.a.agent.configuring })
	if hs.a.agent.modelPicker.open {
		hs.key(0, ui.KeyEscape)
		hs.settle()
	}
}

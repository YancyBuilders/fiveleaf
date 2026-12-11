package main

import (
	"strings"
	"testing"

	"fiveleaf/locales"
)

func clickActionsControl(t *testing.T, h *roundtableHarness, label string) {
	t.Helper()
	x := float32(300)
	limit := float32(620)
	for range 8 {
		h.tt.Wheel(x, 400, 0, -400)
		h.frames()
	}
	for range 24 {
		if bounds, found := h.tt.Find(label); found {
			x = max(1, bounds.X+bounds.W/2)
			if bounds.Y >= 0 && bounds.Y+bounds.H <= limit {
				if err := h.tt.Click(label); err != nil {
					t.Fatal(err)
				}
				h.frames()
				return
			}
			if bounds.Y > limit {
				h.tt.Wheel(x, 400, 0, 400)
				h.frames()
				continue
			}
		}
		h.tt.Wheel(x, 400, 0, 400)
		h.frames()
	}
	t.Fatalf("control %q did not scroll into view", label)
}

func chooseMeetingAction(t *testing.T, h *roundtableHarness, label string) {
	t.Helper()
	if h.w.drawer == meetingDrawerClosed {
		if err := h.tt.Click(locales.RoundtableMeetingActions()); err != nil {
			t.Fatal(err)
		}
	}
	h.frames()
	if h.w.drawer != meetingDrawerActions {
		t.Fatalf("drawer = %v", h.w.drawer)
	}
	if !h.tt.HasText(label) {
		t.Fatalf("actions panel misses %q: %v", label, h.tt.Texts())
	}
}

func TestRoundtableActionsPanelReplacesHeaderButtons(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	h.frames()
	if err := h.tt.Click(locales.RoundtableMeetingActions()); err != nil {
		t.Fatal(err)
	}
	h.frames()
	if h.w.drawer != meetingDrawerActions {
		t.Fatalf("drawer = %v", h.w.drawer)
	}
	for _, label := range []string{locales.RoundtableExport(), locales.RoundtableMemberPanel(), locales.RoundtableGroupMemory(), locales.RoundtableGroupSettings(), locales.RoundtableCollaboration()} {
		if !h.tt.HasText(label) {
			t.Fatalf("actions panel misses %q: %v", label, h.tt.Texts())
		}
	}
	if menu := h.tt.Menu(); len(menu) != 0 {
		t.Fatalf("meeting actions still opens a menu: %v", menu)
	}
	if strings.Contains(strings.Join(h.tt.Texts(), "\n"), "meeting-actions-choice") {
		t.Fatal("meeting actions still exposes a segmented picker")
	}
}

func TestRoundtableActionsPanelMemberSwitchHidesList(t *testing.T) {
	h := newRoundtableHarness(t, nil)
	h.w.inspector.setVisible(true)
	h.frames()
	chooseMeetingAction(t, h, locales.RoundtableGroupMemory())
	if !h.tt.HasText(locales.RoundtableMemberPanel()) {
		t.Fatal("member panel switch is missing")
	}
	if err := h.tt.Click(locales.RoundtableMemberPanel()); err != nil {
		t.Fatal(err)
	}
	h.frames()
	if h.w.inspector.visible(false) {
		t.Fatal("member panel switch did not hide the list")
	}
}

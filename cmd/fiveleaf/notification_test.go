package main

import (
	"image"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"

	"fiveleaf/locales"
)

func TestNotificationCopyKeepsAction(test *testing.T) {
	fixture := newHarness(test, true)
	fixture.tt.SetSize(320, 420)
	called := false
	message := note{
		message:     "Could not start the terminal",
		description: strings.Repeat("shell output\n", 8) + "last line",
		label:       "Try again",
		action:      func() { called = true },
	}
	fixture.a.tell(message)
	fixture.settle()
	fixture.shotRect("notification-narrow", image.Rect(0, 0, 320, 420), 1)
	if err := fixture.tt.Click(locales.CopyLabel()); err != nil {
		test.Fatal(err)
	}
	if got := fixture.tt.Clipboard(); got != message.message+"\n"+message.description {
		test.Fatalf("copied %q", got)
	}
	if called || len(fixture.a.settings.Notifications) != 1 || !fixture.tt.HasText(locales.LogCopied()) {
		test.Fatal("copy should confirm in place without running the action or removing the notice")
	}
	if err := fixture.tt.Click(message.label); err != nil || !called {
		test.Fatalf("action after copy: called=%v, err=%v", called, err)
	}
}

func TestNotificationHistoryCopy(test *testing.T) {
	fixture := newHarness(test, false)
	message := note{message: "Build failed", description: "first\nsecond\nthird\nfourth"}
	fixture.a.tell(message)
	fixture.settle()
	fixture.tt.Advance(5 * time.Second)
	if err := fixture.tt.Click(locales.NotificationHistory()); err != nil {
		test.Fatal(err)
	}
	fixture.settle()
	if err := fixture.tt.Click(locales.CopyLabel()); err != nil {
		test.Fatal(err)
	}
	if got := fixture.tt.Clipboard(); got != message.message+"\n"+message.description {
		test.Fatalf("copied %q", got)
	}
	if !fixture.a.noticeHistoryOpen || len(fixture.a.settings.Notifications) != 1 {
		test.Fatal("copy dismissed the history or its entry")
	}
	fixture.shotRect("notification-history", image.Rect(740, 0, 1200, 270), 1)
	if err := fixture.tt.Click(locales.NotificationRemove(message.message)); err != nil || len(fixture.a.settings.Notifications) != 0 {
		test.Fatalf("dismiss after copy: %v", err)
	}
}

func TestNotificationClearsBellTooltip(test *testing.T) {
	previous := i18n.Locale()
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	test.Cleanup(func() { i18n.SetLocaleFunc(func() string { return previous }) })
	fixture := newHarness(test, false)
	fixture.tt.SetLocale("zh-Hans")
	fixture.tt.SetScale(2)
	fixture.a.settings.MicaEnabled = true
	fixture.a.settings.MicaAnimation = false
	message := "无法启动终端：terminal: libghostty-vt.dylib is missing from the app: build it with mygo build"
	fixture.a.fail("%s", message)
	fixture.settle()
	bell := fixture.detailBounds(locales.NotificationHistory())
	gear := fixture.detailBounds(locales.PrefsTitle())
	if bell.X < gear.X+gear.W || bell.Y != gear.Y {
		test.Fatalf("bell %v should follow settings %v", bell, gear)
	}
	fixture.tt.Move(bell.X+bell.W/2, bell.Y+bell.H/2)
	fixture.tt.Advance(time.Second)
	step(fixture.tt)
	fixture.shotRect("notification-tooltip", image.Rect(740, 0, 1200, 210), 2)
	labels := 0
	for _, text := range fixture.tt.Texts() {
		if text == locales.NotificationHistory() {
			labels++
		}
	}
	if labels != 2 {
		test.Fatalf("expected bell and tooltip, got %d labels", labels)
	}
	content := fixture.detailBounds(message)
	metrics := fixture.a.pal.metricsOr()
	gap := content.Y - metrics.inset - 1 - bell.Y - bell.H
	if gap < metrics.control+metrics.gap || content.Y > 160 || content.X < 740 {
		test.Errorf("expected upper-right toast below bell tooltip, got %v with gap %v", content, gap)
	}
	if err := fixture.tt.Click(locales.CopyLabel()); err != nil || fixture.tt.Clipboard() != message {
		test.Fatalf("copying the error: %v, got %q", err, fixture.tt.Clipboard())
	}
}

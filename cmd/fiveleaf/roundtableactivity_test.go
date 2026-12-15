package main

import (
	"context"
	"image"
	"strings"
	"testing"
	"time"

	"fiveleaf/internal/roundtable"
	"fiveleaf/locales"
	"github.com/egoist/mygo/i18n"
)

func TestRoomTimelineNavigatesAndForwards(test *testing.T) {
	replies := []string{"@agent:beta Check the cache", "@agent:alpha Verify the fix", "All checks passed."}
	fixture := newRoundtableHarness(test, roundtable.AdapterFunc(func(context.Context, []roundtable.Message) (roundtable.Message, error) {
		reply := replies[0]
		replies = replies[1:]
		return roundtable.Message{Text: reply}, nil
	}))
	room := fixture.w.meeting.room
	if err := room.Discuss("Review", "Check the imports", "agent:alpha"); err != nil {
		test.Fatal(err)
	}
	fixture.until(test, "replies", func() bool { return !room.Busy() })
	click := func(label string) {
		test.Helper()
		if err := fixture.tt.Click(label); err != nil {
			test.Fatal(err)
		}
		fixture.frames()
	}
	messages := room.Snapshot().Messages
	fixture.w.draft = "Keep my question"
	click(locales.RoundtableGraphView())
	click(locales.RoundtableActivityTransfers())
	if _, found := fixture.tt.Find(locales.RoundtableGraphNodeTarget("Alpha", messages[1].Task.Assignment, 1)); found {
		test.Fatal("the initial assignment appeared as a handoff")
	}
	click(locales.RoundtableActivitySource("Alpha"))
	if fixture.w.graphSel != messages[1].ID || fixture.w.drawer != meetingDrawerNode {
		test.Fatal("the link did not open its source")
	}
	click(locales.CloseEsc())
	click(locales.RoundtableActivityOriginal())
	click(locales.RoundtableGraphNodeTarget("Alpha", messages[3].Task.Assignment, 3))
	if fixture.w.graphSel != messages[3].ID {
		test.Fatal("the timeline opened the wrong reply")
	}
	click(locales.RoundtableActivityForward())
	if err := fixture.tt.ChooseMenuItem("Beta"); err != nil {
		test.Fatal(err)
	}
	fixture.frames()
	if fixture.w.view != roundtableViewChat || !fixture.tt.Focused(locales.AgentDraft()) || fixture.w.target != "agent:beta" {
		test.Fatalf("forward did not address Beta in the composer: %q, %q", fixture.w.target, fixture.w.draft)
	}
	if !strings.Contains(fixture.w.draft, "Keep my question") || !strings.Contains(fixture.w.draft, "> All checks passed.") || strings.Contains(fixture.w.draft, "Check the imports") || len(room.Snapshot().Messages) != len(messages) {
		test.Fatalf("unexpected draft or a message was sent: %q", fixture.w.draft)
	}
	click(locales.RoundtableGraphView())
	click(locales.RoundtableGraphNodeTarget("Alpha", messages[3].Task.Assignment, 3))
	click(locales.RoundtableActivityAsk("Alpha"))
	if fixture.w.target != "agent:alpha" || !strings.HasPrefix(fixture.w.draft, "@Alpha Keep my question") || strings.Contains(fixture.w.draft, "@Beta") {
		test.Fatal(fixture.w.draft)
	}
}

func TestRoomTimelineFiltersAndNarrowLayout(test *testing.T) {
	previous := i18n.Locale()
	i18n.SetLocaleFunc(func() string { return "zh-Hans" })
	test.Cleanup(func() { i18n.SetLocaleFunc(func() string { return previous }) })
	snapshot := graphRenderSnapshot()
	snapshot.Messages[1].Task.Status = roundtable.Failed
	snapshot.Messages[2].Task.Status = roundtable.Stopped
	snapshot.Messages[3].Task.Status = roundtable.Running
	snapshot.Messages[3].Task.Finished = time.Time{}
	window, tester := graphRenderTester(test, &snapshot, 390)
	for _, size := range []int{390, 1440} {
		tester.SetSize(size, 800)
		tester.Advance(motionEnter)
		step(tester)
		if window.graphScroll.MaxX > 1 || tester.HasText(locales.RoundtableActivityForward()) || tester.HasText(locales.RoundtableActivityAsk("Chair")) {
			test.Fatal("overflow or edit actions in read-only timeline")
		}
		(&harness{t: test, tt: tester}).shotRect("room-"+map[int]string{390: "narrow", 1440: "wide"}[size], image.Rect(0, 0, size, 800), 1)
	}
	if err := tester.Click(locales.RoundtableActivityIssues()); err != nil {
		test.Fatal(err)
	}
	step(tester)
	if !tester.HasText(locales.RoundtableFailed()) || !tester.HasText(locales.RoundtableStopped()) || tester.HasText("Assignment 0") || tester.HasText("Assignment 3") {
		test.Fatal(tester.Texts())
	}
	if err := tester.Click(locales.MenuTasks()); err != nil {
		test.Fatal(err)
	}
	step(tester)
	if !tester.HasText(locales.RoundtableGraphNodes()) || !tester.HasText(locales.RoundtableGraphMatrix()) || !tester.HasText(locales.RoundtableGraphStandby()) {
		test.Fatal("member lanes and handoff matrix should remain available")
	}
}

func TestRoomTimelineInterleavedReplies(test *testing.T) {
	start := time.Unix(100, 0)
	graph := roundtable.Graph{Nodes: []roundtable.GraphNode{
		{ID: "slow", Kind: roundtable.GraphHandoff, Parallel: true, Start: start, End: start.Add(4 * time.Minute), Status: roundtable.Completed},
		{ID: "fast", Kind: roundtable.GraphHandoff, Parallel: true, Start: start.Add(time.Second), End: start.Add(2 * time.Minute), Status: roundtable.Completed},
		{ID: "waiting", Kind: roundtable.GraphHandoff, Parallel: true, Start: start.Add(3 * time.Minute), Status: roundtable.Running},
	}}
	events := roomEvents(graph, nil)
	roomEventLanes(events)
	want := []string{"sent:slow", "sent:fast", "reply:fast", "sent:waiting", "reply:slow"}
	if len(events) != len(want) {
		test.Fatalf("unexpected timeline length %d", len(events))
	}
	for index, key := range want {
		if events[index].key() != key {
			test.Fatalf("event %d got %q, want %q", index, events[index].key(), key)
		}
	}
	if events[0].end != 4 || events[1].end != 2 || events[3].end != len(events) || events[0].lane == events[1].lane || events[3].lane != events[1].lane {
		test.Fatalf("overlapping tracks or a reply connected to the wrong task: %+v", events)
	}
}

func TestRoomTimelineRevealsOriginalAfterScroll(test *testing.T) {
	snapshot := graphRenderSnapshot()
	snapshot.Messages = snapshot.Messages[:1]
	first := snapshot.Messages[0]
	first.Task.Playbook = roundtable.PlaybookParallel
	first.Task.Finished = first.Time.Add(time.Minute)
	for index := 1; index <= 12; index++ {
		snapshot.Messages = append(snapshot.Messages, roundtable.Message{Role: "user", Text: "Follow-up", Time: first.Time.Add(time.Duration(index) * time.Second)})
	}
	window, tester := graphRenderTester(test, &snapshot, 395)
	tester.Scroll(220, 420, 0, 1000)
	step(tester)
	if window.graphScroll.Y < roomEventHeight {
		test.Fatal("the original assignment should be above the viewport")
	}
	if err := tester.Click(locales.RoundtableActivityOriginal()); err != nil {
		test.Fatal(err)
	}
	for range 8 {
		step(tester)
	}
	if window.graphScroll.Y > 1 {
		test.Fatalf("original assignment not revealed, offset %v", window.graphScroll.Y)
	}
	for _, label := range []string{locales.RoundtableActivityChanges(), locales.SidebarFiles(), locales.MenuTasks(), locales.RoundtableActivity()} {
		if err := tester.Click(label); err != nil {
			test.Fatal(err)
		}
		step(tester)
	}
	if window.graphSection != roomTimeline || !tester.HasText(locales.RoundtableActivitySent(first.Name)) {
		test.Fatal("could not return to the timeline")
	}
}

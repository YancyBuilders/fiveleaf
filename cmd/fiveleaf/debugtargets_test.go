package main

import (
	"math"
	"testing"

	"fiveleaf/locales"

	"github.com/egoist/mygo/ui"
)

func TestDebugConsoleDock(t *testing.T) {
	harness := newHarness(t, true)
	app := harness.a
	app.showDebug()
	position := func() ui.Rect {
		harness.settle()
		bounds, found := harness.tt.Find(locales.DebugOutput())
		if !found {
			t.Fatal("missing debug console")
		}
		return bounds
	}
	click := func(label string) {
		if err := harness.tt.Click(label); err != nil {
			t.Fatal(err)
		}
		harness.settle()
	}
	before := position()
	click(app.pal.title(locales.DebugCallStack()))
	if position().Y != before.Y {
		t.Fatal("expanding the stack moved the console")
	}
	harness.drag(before.X+40, before.Y-7, before.X+40, before.Y-57)
	resized := position()
	if resized.Y >= before.Y || app.window.ConsoleHeight == 0 {
		t.Fatal("dragging did not resize the console")
	}
	click(locales.PanelMaximize())
	if position().Y >= resized.Y {
		t.Fatal("maximize did not expand the console")
	}
	click(locales.PanelRestore())
	click(locales.DebugOutput())
	if position().Y <= before.Y {
		t.Fatal("collapse did not dock the header")
	}
	click(locales.DebugOutput())
	if position().Y != resized.Y {
		t.Fatal("console forgot the resized height")
	}
}

func TestDebugPanelKeepsItsLayoutThroughSteps(t *testing.T) {
	h := newHarness(t, true)
	a := h.a
	d := &a.debug
	file := writeLayoutFile(t, h.root, "debug-layout.go", "package main\n")
	a.openFile(file, true)
	h.settle()
	session := d.newSession(nil, h.root)
	session.ready = true
	thread := 1
	session.stopped = &stoppedEvent{Reason: "breakpoint", ThreadID: &thread}
	d.session = session
	d.focusTarget(session)
	a.showDebug()

	bounds := func(label string) ui.Rect {
		t.Helper()
		r, ok := h.tt.Find(label)
		if !ok {
			t.Fatalf("missing debug control %q", label)
		}
		return r
	}
	controls := []string{locales.DebugFinish(), locales.DebugNextBreakpoint(), locales.DebugStepOver(), locales.DebugStepInto(), locales.DebugStepOut()}
	labels := append(controls, a.pal.title(locales.DebugCallStack()),
		a.pal.title(locales.DebugVariables()), a.pal.title(locales.DebugBreakpoints()), "debug-layout.go")
	h.settle()
	tab := bounds("debug-layout.go")
	for _, label := range controls {
		if got := bounds(label); got.Y+got.H > tab.Y || got.X <= tab.X {
			t.Errorf("%q at %v should be in the top bar above the editor tabs at %v", label, got, tab)
		}
	}
	before := make([]ui.Rect, len(labels))
	for i, label := range labels {
		before[i] = bounds(label)
	}
	check := func(phase string) {
		t.Helper()
		h.settle()
		for i, label := range labels {
			if got := bounds(label); got != before[i] {
				t.Errorf("%s moved %q from %v to %v", phase, label, before[i], got)
			}
		}
	}
	d.continued(session)
	check("continue")

	session.stopped = &stoppedEvent{Reason: "step", ThreadID: &thread}
	d.focusTarget(session)
	for i := range 9 {
		d.frames = append(d.frames, dapFrame{ID: i + 1, Name: "main.fib"})
		d.vars = append(d.vars, dapVariable{Name: "n", Value: "4"})
	}
	check("pause with longer stack and more variables")
	a.window.SidebarClosed = true
	h.settle()
	for i, label := range controls {
		if got := bounds(label); got != before[i] {
			t.Errorf("hiding the sidebar moved %q from %v to %v", label, before[i], got)
		}
	}
}

func TestDebugToolbarFitsAtMaxZoom(t *testing.T) {
	for _, platform := range []struct {
		os  string
		bar ui.TitleBar
	}{
		{"darwin", ui.TitleBar{Height: titleBarH, Left: 80}},
		{"windows", ui.TitleBar{Height: titleBarH, Right: 138}},
		{"linux", ui.TitleBar{Height: titleBarH, Right: 110}},
	} {
		t.Run(platform.os, func(t *testing.T) {
			onOS(t, platform.os)
			h := newHarness(t, false)
			h.gitRepo()
			h.h.updateState = updateStatus{phase: updateAvailable, version: "0.22.0"}
			a := h.a
			file := writeLayoutFile(t, h.root, "debug-toolbar.go", "package main\nfunc main() {}\n")
			a.openFile(file, true)
			a.showDebug()
			const width = 640
			a.settings.ZoomLevel = 8
			zoom := float32(math.Pow(1.2, float64(a.settings.ZoomLevel)))
			h.tt.SetTitleBar(platform.bar)
			h.tt.SetSize(width, 760)
			h.settle()
			idle := h.layoutOf(locales.DebugRun(), locales.DebugStart(), locales.PrefsTitle())
			run, start := idle[locales.DebugRun()], idle[locales.DebugStart()]
			if run.W <= 0 || run.X < 0 || run.X+run.W > width*zoom || run.Y != start.Y || overlaps(run, start) || overlaps(run, idle[locales.PrefsTitle()]) {
				t.Errorf("run control at %v should fit beside the start control at %v", run, start)
			}

			session := a.debug.newSession(nil, h.root)
			thread := 1
			session.ready = true
			session.stopped = &stoppedEvent{Reason: "breakpoint", ThreadID: &thread}
			a.debug.session = session
			a.debug.focusTarget(session)
			h.settle()
			settings := h.layoutOf(locales.PrefsTitle())[locales.PrefsTitle()]
			if settings.X < platform.bar.Left || settings.X+settings.W > width-platform.bar.Right {
				t.Errorf("settings overlap the window controls: %v", settings)
			}
			controls := []string{locales.DebugFinish(), locales.DebugNextBreakpoint(), locales.DebugStepOver(), locales.DebugStepInto(), locales.DebugStepOut()}
			bounds := h.layoutOf(controls...)
			first := bounds[controls[0]]
			var end float32
			for _, label := range controls {
				r := bounds[label]
				if r.W <= 0 || r.X+r.W > width*zoom || r.Y != first.Y || (end > 0 && r.X+0.5 < end) {
					t.Errorf("%q at %v should fit in one row inside the window", label, r)
				}
				end = r.X + r.W
			}
			if overlaps(ui.Rect{X: first.X, Y: first.Y, W: end - first.X, H: first.H}, settings) {
				t.Errorf("debug controls overlap settings: %v / %v", first, settings)
			}
			if err := h.tt.Click(locales.PrefsTitle()); err != nil || len(h.tt.Menu()) == 0 {
				t.Errorf("settings did not open its menu: %v", err)
			}
			h.tt.CloseMenu()
			if _, ok := h.tt.Find(locales.DebugStarting()); ok {
				t.Error("the compact toolbar showed a starting label instead of a finish button")
			}
		})
	}
}

func TestDebugCallStackScrollsAndExpandsFrames(t *testing.T) {
	h := newHarness(t, true)
	a, d := h.a, &h.a.debug
	session := d.newSession(nil, h.root)
	session.ready = true
	thread := 1
	stop := &stoppedEvent{Reason: "breakpoint", ThreadID: &thread}
	session.stopped = stop
	d.session = session
	d.focusTarget(session)
	for i := range 9 {
		name := "main.fib"
		if i >= 3 {
			name = "main.main"
		}
		frame := dapFrame{ID: i + 1, Name: name, Line: 5 + i}
		frame.Source.Path = "main.go"
		d.frames = append(d.frames, frame)
	}
	d.framesFor = stop
	d.scopes = []dapScope{{Name: "Locals", VariablesReference: 3}}
	d.vars = []dapVariable{{Name: "n", Value: "1", Type: "int"}}
	d.frame = 1
	d.variablesFor = debugFrameKey{stop, 1}
	a.showDebug()
	h.settle()
	groups := groupDebugFrames(d.frames)
	if len(groups) != 2 || len(groups[0].frames) != 3 || len(groups[1].frames) != 6 {
		t.Fatalf("consecutive equal frames were not grouped: %+v", groups)
	}
	if len(d.groupOpen) != 0 {
		t.Fatal("the first group is expanded before it was opened")
	}
	arrowLabel := "main.fib ×3 " + locales.DebugCallStack()
	if err := h.tt.Click(arrowLabel); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !d.groupOpen[groups[0].key] {
		t.Fatal("clicking the frame's arrow did not open its tree")
	}
	if err := h.tt.Click("main.main ×6 " + locales.DebugCallStack()); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if got := d.framesScroll.MaxY; got <= 0 {
		t.Fatalf("the fully expanded call stack is not scrollable: %v", got)
	}
	d.framesScroll.Y = d.framesScroll.MaxY
	h.settle()
	if d.framesScroll.Y != d.framesScroll.MaxY {
		t.Fatalf("the call stack could not reach its end: %v", d.framesScroll)
	}
	d.framesScroll.Y = 0
	h.settle()
	if _, ok := h.tt.Find("main.fib ×3"); !ok {
		t.Error("the grouped row does not show its frame count")
	}
	d.framesScroll.Y = 0
	h.settle()
	for _, want := range []string{"main.go:5", "main.go:6", "main.go:7", "#1", "#2", "#3"} {
		if _, ok := h.tt.Find(want); !ok {
			t.Errorf("the expanded group does not show frame detail %q: %q", want, h.tt.Texts())
		}
	}
	if err := h.tt.Click(arrowLabel); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if d.groupOpen[groups[0].key] {
		t.Fatal("clicking the arrow again did not close the frame")
	}
	if err := h.tt.Click(arrowLabel); err != nil {
		t.Fatal(err)
	}
	h.settle()
	next := &stoppedEvent{Reason: "step", ThreadID: &thread}
	session.stopped = next
	d.focusTarget(session)
	d.mu.Lock()
	d.framesFor = next
	d.mu.Unlock()
	h.settle()
	if !d.groupOpen[groups[0].key] {
		t.Fatal("stepping collapsed the expanded frame group")
	}
}

func TestDebugReturnsToRunningParentWhenChildEnds(t *testing.T) {
	h := newHarness(t, false)
	a, d := h.a, &h.a.debug
	parent := d.newSession(nil, h.root)
	parent.ready = true
	d.session = parent
	child := d.newSession(parent, h.root)
	child.stopped = &stoppedEvent{Reason: "breakpoint"}
	d.focusTarget(child)
	a.endDebugTarget(child, nil)
	if d.target != parent || d.stopped != nil || d.statusText() != locales.DebugRunning() {
		t.Fatal("the ended child is still the selected target")
	}
}

func TestDebugTargetKeepsFramesAcrossStops(t *testing.T) {
	var app app
	first := app.debug.newSession(nil, "")
	first.ready = true
	app.debug.session, app.debug.target = first, first
	app.debug.stopped = &stoppedEvent{Reason: "breakpoint"}
	first.stopped = app.debug.stopped
	app.debug.focusTarget(first)
	frame := dapFrame{ID: 7, Name: "main.fib", Line: 5}
	frame.Source.Path = "main.go"
	app.debug.frames = []dapFrame{frame}
	app.debug.framesFor = first.stopped
	app.debug.scopes = []dapScope{{Name: "Locals", VariablesReference: 3}}
	app.debug.vars = []dapVariable{{Name: "n", Value: "4"}}
	app.debug.threads = []dapThread{{ID: 1}}
	app.debug.thread = &app.debug.threads[0].ID
	app.debug.frame = 7
	if line := app.debug.pausedLine("main.go"); line != 4 {
		t.Fatalf("the first stop painted editor line %d, want 5", line+1)
	}

	app.debug.continued(first)
	second := &stoppedEvent{Reason: "breakpoint"}
	first.stopped = second
	app.debug.focusTarget(first)
	if len(app.debug.frames) != 1 || len(app.debug.scopes) != 1 || len(app.debug.vars) != 1 || len(app.debug.threads) != 1 {
		t.Fatal("a stop in the same session cleared the panels")
	}
	if app.debug.status != locales.DebugPaused() {
		t.Fatalf("status = %q", app.debug.status)
	}
	if line := app.debug.pausedLine("main.go"); line != -1 {
		t.Fatalf("a new pause painted the previous stop's line %d", line+1)
	}

	other := app.debug.newSession(first, "")
	app.debug.focusTarget(other)
	if len(app.debug.frames) != 0 || len(app.debug.scopes) != 0 || len(app.debug.vars) != 0 || len(app.debug.threads) != 0 {
		t.Fatal("switching targets kept the old session's panels")
	}
}

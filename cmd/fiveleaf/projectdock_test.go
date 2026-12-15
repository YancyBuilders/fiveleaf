package main

import (
	"image"
	"math"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"fiveleaf/locales"
)

func TestRailDockGeometry(test *testing.T) {
	parent := mygo.Rectangle{X: -1000, Y: 70, Width: 800, Height: 600}
	for _, sample := range []struct {
		side   string
		point  mygo.Point
		bounds mygo.Rectangle
	}{
		{"left", mygo.Point{X: -1022, Y: 253}, mygo.Rectangle{X: -1076, Y: 220, Width: 70, Height: 300}},
		{"right", mygo.Point{X: -182, Y: 253}, mygo.Rectangle{X: -194, Y: 220, Width: 70, Height: 300}},
		{"top", mygo.Point{X: -717, Y: 58}, mygo.Rectangle{X: -750, Y: -6, Width: 300, Height: 70}},
		{"bottom", mygo.Point{X: -717, Y: 684}, mygo.Rectangle{X: -750, Y: 676, Width: 300, Height: 70}},
	} {
		placement := railPlacement{length: 240, zoom: 1.25}
		placement.side, placement.position = placement.snap(parent, sample.point)
		if placement.side != sample.side || placement.position != 0.5 || placement.bounds(parent) != sample.bounds {
			test.Errorf("%s: snapped to %+v at %+v, want centered at %+v", sample.side, placement, placement.bounds(parent), sample.bounds)
		}
		placement.length = 1000
		placement.side, placement.position = placement.snap(parent, sample.point)
		want := sample.bounds
		if sample.side == "top" || sample.side == "bottom" {
			want.X, want.Width = parent.X, parent.Width
		} else {
			want.Y, want.Height = parent.Y, parent.Height
		}
		if placement.side != sample.side || placement.position != 0.5 || placement.bounds(parent) != want {
			test.Errorf("oversized %s: snapped to %+v at %+v, want %+v", sample.side, placement, placement.bounds(parent), want)
		}
	}
}

func TestRailTooltipInsideWindow(test *testing.T) {
	parent := mygo.Rectangle{X: -1020, Y: 70, Width: 800, Height: 600}
	display := mygo.Rectangle{X: -1400, Y: -200, Width: 1800, Height: 1200}
	active := &app{pal: lightPalette()}
	label := locales.In("zh-Hans").RailMove()
	for _, side := range []string{"left", "right", "top", "bottom"} {
		for _, zoom := range []float32{1, 1.25} {
			for _, fullscreen := range []bool{false, true} {
				placement := railPlacement{side: side, zoom: zoom, position: 0.5, length: 260}
				layout := railDockLayout(placement, parent, display, fullscreen)
				button := ui.Rect{X: (railW - railAction) / 2, Y: railInset, W: railAction, H: railAction}
				if horizontalRail(side) {
					button.X, button.Y = button.Y, button.X
				}
				tester := ui.NewTester(func(context *ui.Context) {
					context.SetZoom(zoom)
					context.Root().Background(active.pal.chrome)
					ui.Overlay(context, func() {
						box := layout.popupAnchor(parent, context.Zoom(), button)
						anchor := ui.Box(context).Absolute().Left(box.X).Top(box.Y).Size(box.W, box.H).PassThrough()
						tip := ui.Column(context).Role(ui.RoleTooltip).Label("rail-tip")
						placeRailTip(tip, anchor, side)
						active.railControlLabel(context, tip, label)
					})
				}, parent.Width, parent.Height)
				step(tester)
				tip, found := tester.Find("rail-tip")
				text, visible := tester.Find(label)
				inset := layout.inset * zoom
				gap := map[string]float32{
					"left": tip.X, "top": tip.Y,
					"right": float32(parent.Width) - tip.X - tip.W, "bottom": float32(parent.Height) - tip.Y - tip.H,
				}[side]
				if !found || !visible || gap < max(4, inset-1) || text.X-tip.X < 7*zoom || tip.X+tip.W-text.X-text.W < 7*zoom ||
					text.Y-tip.Y < 4*zoom || tip.Y+tip.H-text.Y-text.H < 4*zoom {
					test.Errorf("%s at %.2fx fullscreen=%v: tooltip %+v, text %+v, gap %.1f, reserved %.1f", side, zoom, fullscreen, tip, text, gap, inset)
				}
				if side == "left" && !fullscreen && zoom == 1.25 {
					(&harness{t: test, tt: tester}).shotRect("rail-tip-left", image.Rect(0, 120, 170, 210), 1)
				}
			}
		}
	}
}

func TestRailDockSnapLimits(test *testing.T) {
	parent := mygo.Rectangle{Width: 800, Height: 600}
	placement := railPlacement{length: 240, zoom: 1}
	for _, sample := range []struct {
		point    mygo.Point
		side     string
		position float32
	}{
		{mygo.Point{X: -4, Y: 1}, "left", 0},
		{mygo.Point{X: 804, Y: 599}, "right", 1},
		{mygo.Point{X: 1, Y: -4}, "top", 0},
		{mygo.Point{X: 799, Y: 604}, "bottom", 1},
	} {
		if side, position := placement.snap(parent, sample.point); side != sample.side || position != sample.position {
			test.Errorf("at %+v got %q %v, want %q %v", sample.point, side, position, sample.side, sample.position)
		}
	}
}

func TestRailFollowsSidebar(t *testing.T) {
	frame, hosts, tester := railFixture(t, workspaceFixture(t))
	for _, right := range []bool{true, false, true} {
		hosts[0].a.setSidebarRight(right)
		step(tester)
		pin, found := tester.Find(locales.RailUnpin())
		if !found || pin.W == 0 || (pin.X > 600) != right {
			t.Fatalf("sidebar right=%v, project rail pin %v", right, pin)
		}
		if !hosts[0].a.railBesideSidebar() || hosts[0].a.railWidth(hosts[0].a.pinnedRailSide()) != railFixedSpace {
			t.Fatalf("missing sidebar recess on right=%v", right)
		}
		if right {
			(&harness{t: t, tt: tester}).shot("rail-right")
		}
	}
	if agentCapabilityEnabled {
		if err := tester.Click(locales.CmdViewSessions()); err != nil {
			t.Fatal(err)
		}
		step(tester)
		if !hosts[0].a.sessionsVisible() {
			t.Fatal("right rail blocked the sessions button")
		}
	}
	if err := tester.Click(locales.RailUnpin()); err != nil {
		t.Fatal(err)
	}
	step(tester)
	if side, _ := frame.m.s.RailPlacement(); side != "right" {
		t.Fatalf("unpin moved the rail to %q", side)
	}
}

func TestRailDockDragAndPin(test *testing.T) {
	other := test.TempDir()
	frame, hosts, tester := railFixture(test, test.TempDir(), other)
	find := func(label string, minimum float32) ui.Rect {
		test.Helper()
		bounds, ok := tester.Find(label)
		if !ok || min(bounds.W, bounds.H) < minimum-0.01 {
			test.Fatalf("missing or clipped %q: %+v", label, bounds)
		}
		return bounds
	}
	project := filepath.Base(other)
	initial, unpin := find(project, railFixedTarget), find(locales.RailUnpin(), railFixedAction)
	if err := tester.Click(locales.RailUnpin()); err != nil {
		test.Fatal(err)
	}
	step(tester)
	if side, position := frame.m.s.RailPlacement(); side != "left" || position != 0.5 {
		test.Fatalf("unpin placed projects at %q %v", side, position)
	}
	for _, drop := range []struct {
		side   string
		across float32
		down   float32
	}{
		{"top", 500, 3}, {"right", 1197, 260}, {"bottom", 550, 757}, {"left", 3, 300},
	} {
		if err := railDragTo(tester, locales.RailMove(), drop.across, drop.down); err != nil {
			test.Fatal(err)
		}
		if side, _ := frame.m.s.RailPlacement(); side != drop.side || frame.dock.drag != nil || !slices.Equal(frame.tabs, hosts) || frame.active != hosts[0] {
			test.Fatalf("drag to %s ended on %q, active or order changed, or drag still active", drop.side, side)
		}
		grip, tab, pin := find(locales.RailMove(), railAction), find(project, railTarget), find(locales.RailPin(), railAction)
		if drop.side == "top" || drop.side == "bottom" {
			if grip.X+grip.W > tab.X || tab.X+tab.W > pin.X || tab.Y < titleBarH || tab.Y+tab.H > 760 ||
				drop.side == "top" && tab.Y >= titleBarH+railSpace || drop.side == "bottom" && tab.Y < 760-railSpace {
				test.Errorf("%s: grip %+v project %+v pin %+v", drop.side, grip, tab, pin)
			}
		} else if grip.Y+grip.H > tab.Y || tab.Y+tab.H > pin.Y || drop.side == "left" && tab.X >= railSpace || drop.side == "right" && tab.X < 1200-railSpace {
			test.Errorf("%s: grip %+v project %+v pin %+v", drop.side, grip, tab, pin)
		}
	}
	frame.m.s.ProjectTabs = false
	step(tester)
	for _, label := range []string{project, locales.RailMove(), locales.RailPin()} {
		if _, visible := tester.Find(label); visible {
			test.Errorf("%q still visible with project tabs off", label)
		}
	}
	frame.m.s.ProjectTabs = true
	step(tester)
	if err := tester.Click(locales.RailPin()); err != nil {
		test.Fatal(err)
	}
	step(tester)
	if _, visible := tester.Find(locales.RailMove()); visible || !hosts[0].a.railPinned() || find(project, railFixedTarget) != initial || find(locales.RailUnpin(), railFixedAction) != unpin {
		test.Error("pinning did not restore the original fixed rail")
	}
}

func TestRailFollowsSidebarToggle(test *testing.T) {
	other := workspaceFixture(test)
	frame, hosts, tester := railFixture(test, workspaceFixture(test), other)
	active := hosts[0].a
	control := active.withKey(locales.CmdViewSidebar(), "view.sidebar")
	project := filepath.Base(other)
	for _, side := range []string{"", "right", "top"} {
		frame.setRailPlacement(side, 0.35)
		step(tester)
		before, found := tester.Find(project)
		if !found {
			test.Fatalf("%q: missing project before closing", side)
		}
		placement := frame.dock.placement
		for _, closed := range []bool{true, false} {
			if err := tester.Click(control); err != nil {
				test.Fatal(err)
			}
			step(tester)
			after, shown := tester.Find(project)
			if active.window.SidebarClosed != closed || shown == closed || !frame.m.s.ProjectTabs {
				test.Fatalf("%q: sidebar closed=%v, project visible=%v", side, active.window.SidebarClosed, shown)
			}
			if closed && (frame.dock.placement != (railPlacement{}) || frame.dock.layout.inset != 0) {
				test.Fatalf("%q: hidden rail still reserves space", side)
			}
			if !closed && (placement != frame.dock.placement || before != after) {
				test.Fatalf("%q: project moved from %+v to %+v", side, before, after)
			}
		}
	}
}

func TestRailDockOverflow(test *testing.T) {
	var dirs []string
	for range 7 {
		dirs = append(dirs, test.TempDir())
	}
	frame, _, tester := railFixture(test, dirs...)
	tester.SetSize(640, 420)
	for _, side := range []string{"right", "top"} {
		frame.setRailPlacement(side, 0.5)
		step(tester)
		grip, hasGrip := tester.Find(locales.RailMove())
		pin, hasPin := tester.Find(locales.RailPin())
		first, hasFirst := tester.Find(filepath.Base(dirs[1]))
		if !hasGrip || !hasPin || !hasFirst || frame.dock.capacity > railCapacityMax || pin.X+pin.W > 640 || pin.Y+pin.H > 420 || pin.W < railAction || pin.H < railAction {
			test.Fatalf("%s: grip %+v, pin %+v, project %+v", side, grip, pin, first)
		}
		for _, dir := range dirs[frame.dock.capacity:] {
			if _, found := tester.Find(filepath.Base(dir)); found {
				test.Errorf("%s: hidden project %q is still on the bar", side, dir)
			}
		}
	}
}

func TestRailBarCapacity(test *testing.T) {
	var dirs []string
	for range 8 {
		dirs = append(dirs, test.TempDir())
	}
	for _, sample := range []struct {
		count    int
		width    int
		height   int
		capacity int
	}{
		{4, 1200, 760, 4},
		{5, 1200, 760, 4},
		{8, 1200, 760, 4},
		{8, 640, 420, 4},
	} {
		frame, _, tester := railFixture(test, dirs[:sample.count]...)
		tester.SetSize(sample.width, sample.height)
		frame.setRailPlacement("left", 0.5)
		step(tester)
		if frame.dock.capacity != sample.capacity {
			test.Errorf("%d projects at %dx%d: capacity %d, want %d", sample.count, sample.width, sample.height, frame.dock.capacity, sample.capacity)
		}
	}
}

func TestRailFixedBarCapacity(test *testing.T) {
	var dirs []string
	for range 8 {
		dirs = append(dirs, test.TempDir())
	}
	frame, _, tester := railFixture(test, dirs[:8]...)
	check := func(height, count, want int) {
		test.Helper()
		tester.SetSize(1200, height)
		frame.tabs = frame.tabs[:count]
		step(tester)
		active := frame.active.a
		room := float32(height-titleBarH) - active.statusHeight()
		if !active.settings.MicaEnabled {
			room -= active.pal.metricsOr().pad
		}
		const endInset = 18
		length := int(math.Round(float64(room)*0.80)) - 2*endInset
		if frame.dock.capacity != want {
			test.Fatalf("%d high: capacity %d, want %d", height, frame.dock.capacity, want)
		}
		if frame.dock.placement.length != length {
			test.Errorf("%d high: bar length %d, want %d", height, frame.dock.placement.length, length)
		}
		visible, hidden := frame.railProjects()
		if len(visible) != min(want, len(frame.tabs)) || len(visible)+len(hidden) != len(frame.tabs) {
			test.Errorf("%d high: visible %d hidden %d, want %d visible", height, len(visible), len(hidden), want)
		}
		if frame.active != nil && !slices.Contains(visible, frame.active) {
			test.Errorf("%d high: active project hidden", height)
		}
		pin, hasPin := tester.Find(locales.RailUnpin())
		add, hasAdd := tester.Find(locales.CmdFileOpenFolder())
		if !hasPin || !hasAdd || pin.W != railFixedAction || pin.H != railFixedAction || add.H < railFixedAction-1 ||
			pin.Y < float32(height)/2-float32(length)/2 || add.Y+add.H > float32(height)/2+float32(length)/2 {
			test.Errorf("%d high: add %+v (%v), pin %+v (%v)", height, add, hasAdd, pin, hasPin)
		}
		contentCenter := float32(titleBarH) + room/2
		center := (pin.Y + add.Y + add.H) / 2
		if math.Abs(float64(center-contentCenter)) > 1 {
			test.Errorf("%d high: bar center %v, expected near content center %v", height, center, contentCenter)
		}
		if add.W != 46 || add.X != 6 || pin.X+pin.W/2 != add.X+add.W/2 {
			test.Errorf("%d high: misaligned fixed rail controls: pin %+v, add %+v", height, pin, add)
		}
		margin := room*0.10 + endInset
		top, bottom := pin.Y-titleBarH-railFixedInset, titleBarH+room-add.Y-add.H-railFixedInset
		if math.Abs(float64(top-margin)) > 1 || math.Abs(float64(bottom-margin)) > 1 {
			test.Errorf("%d high: margins %.1f, %.1f, want %.1f", height, top, bottom, margin)
		}
	}
	for _, mica := range []bool{false, true} {
		frame.m.s.MicaEnabled = mica
		check(420, 4, 4)
		if mica {
			check(420, 8, 4)
		} else {
			check(420, 8, 3)
		}
		check(460, 8, 4)
		check(606, 3, 3)
		check(760, 8, 8)
		check(1200, 8, 8)
	}
	frame.setRailPlacement("left", 0.5)
	step(tester)
	if frame.dock.capacity > railCapacityMax {
		test.Errorf("external bar exceeded %d items: %d", railCapacityMax, frame.dock.capacity)
	}
	frame.setRailPlacement("", 0)
	tester.SetSize(1200, 260)
	step(tester)
	shortRoom := float32(260-titleBarH) - frame.active.a.statusHeight()
	if frame.dock.placement.length > int(shortRoom) {
		test.Errorf("short window bar length %d exceeds content %v", frame.dock.placement.length, shortRoom)
	}
	frame.setRailPlacement("left", 0.5)
	step(tester)
	if frame.dock.capacity > railCapacityMax {
		test.Errorf("external bar exceeded %d items: %d", railCapacityMax, frame.dock.capacity)
	}
}

func TestRailItemSize(test *testing.T) {
	if target, gap := railItemSize(""); target != 36 || gap != 0 {
		test.Errorf("fixed item size %d,%d, want 36,0", target, gap)
	}
	if target, gap := railItemSize("left"); target != railTarget || gap != railGap {
		test.Errorf("external item size %d,%d, want %d,%d", target, gap, railTarget, railGap)
	}
}

func TestRailFullScreenLayout(test *testing.T) {
	parent := mygo.Rectangle{X: 0, Y: 0, Width: 1200, Height: 800}
	display := mygo.Rectangle{Width: 1200, Height: 800}
	placement := railPlacement{side: "left", position: 0.5, length: 264, zoom: 1}
	for _, sample := range []struct {
		side   string
		bounds mygo.Rectangle
	}{
		{"left", mygo.Rectangle{X: 6, Y: 268, Width: 56, Height: 264}},
		{"right", mygo.Rectangle{X: 1138, Y: 268, Width: 56, Height: 264}},
		{"top", mygo.Rectangle{X: 468, Y: 6, Width: 264, Height: 56}},
		{"bottom", mygo.Rectangle{X: 468, Y: 738, Width: 264, Height: 56}},
	} {
		placement.side = sample.side
		layout := railDockLayout(placement, parent, display, true)
		if layout.bounds != sample.bounds || layout.side != sample.side || layout.inset != railSpace {
			test.Errorf("%s: layout %+v, want bounds %+v", sample.side, layout, sample.bounds)
		}
		if !screenRect(layout.bounds).In(screenRect(display)) {
			test.Errorf("%s: bounds %+v outside display", sample.side, layout.bounds)
		}
	}
}

func TestRailDockLayoutRestore(test *testing.T) {
	parent := mygo.Rectangle{X: 100, Y: 100, Width: 800, Height: 600}
	display := mygo.Rectangle{Width: 1200, Height: 800}
	placement := railPlacement{side: "left", position: 0.5, length: 264, zoom: 1}
	fullscreen := railDockLayout(placement, parent, display, true)
	if fullscreen.inset != railSpace || fullscreen.bounds.X != parent.X+railInset {
		test.Fatalf("full screen did not inset the window: %+v", fullscreen)
	}
	restored := railDockLayout(placement, parent, display, false)
	if restored.inset != 0 || restored.bounds != placement.bounds(parent) {
		test.Errorf("restore did not return outside the window: %+v", restored)
	}
	blocked := railDockLayout(placement, mygo.Rectangle{Width: 800, Height: 600}, mygo.Rectangle{Width: 800, Height: 600}, false)
	if blocked.side != "" {
		test.Errorf("no outside space still docked externally: %+v", blocked)
	}
}

func TestRailDockLayoutScale(test *testing.T) {
	parent := mygo.Rectangle{Width: 1200, Height: 800}
	display := parent
	placement := railPlacement{side: "bottom", position: 0.5, length: 264, zoom: 1.25}
	layout := railDockLayout(placement, parent, display, true)
	thickness := placement.pixels(railW)
	length := placement.pixels(placement.length)
	if layout.bounds.Height != thickness || layout.bounds.Width != length || layout.inset != float32(thickness+2*placement.pixels(railInset))/placement.zoom {
		test.Errorf("scaled layout: %+v, thickness %d length %d", layout, thickness, length)
	}
	if !screenRect(layout.bounds).In(screenRect(display)) {
		test.Errorf("scaled bounds outside display: %+v", layout.bounds)
	}
}

func TestRailFullScreenInsetTransparency(test *testing.T) {
	frame, _, tester := railFixture(test, test.TempDir())
	step(tester)
	if frame.dock.transparent {
		test.Fatal("ordinary window switched to transparent backing")
	}
}

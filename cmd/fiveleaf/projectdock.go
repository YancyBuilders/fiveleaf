package main

import (
	"math"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"fiveleaf/locales"
)

type railPlacement struct {
	side     string
	position float32
	length   int
	zoom     float32
}

type railDock struct {
	window      *mygo.Window
	placement   railPlacement
	layout      railLayout
	inline      bool
	capacity    int
	transparent bool
	wallpaper   func()
	drag        *railGesture
	justDragged bool
	tip         *railTooltip
}

type railLayout struct {
	bounds mygo.Rectangle
	inset  float32
	side   string
}

const railCapacityMax = 4
const railFixedWidth = 46
const railFixedSpace = railFixedWidth + railInset
const railFixedAction = 32
const railFixedInset = (railFixedWidth - railFixedAction) / 2
const railFixedTarget = 36
const railFixedSpacing = 0
const railFixedGap = 2

type railTooltip struct {
	anchor ui.Rect
	build  func(*ui.Context, ui.Element)
}

type railGesture struct {
	start    mygo.Point
	offset   mygo.Point
	target   string
	position float32
}

func horizontalRail(side string) bool { return side == "top" || side == "bottom" }

func railThickness(side string) float32 {
	if side == "" {
		return railFixedWidth
	}
	return railW
}

func railSize(horizontal bool, across, along float32) (float32, float32) {
	if horizontal {
		return along, across
	}
	return across, along
}

func (active *app) pinnedRailSide() string {
	if active.settings.SidebarRight {
		return "right"
	}
	return "left"
}

func (active *app) railWidth(side string) float32 {
	if side == active.pinnedRailSide() && active.railBesideSidebar() {
		return railFixedSpace
	}
	if side == "left" || side == "right" {
		return railSpace
	}
	return 0
}

func railItemSize(side string) (target, gap int) {
	if side == "" {
		return railFixedTarget, railFixedSpacing
	}
	return railTarget, railGap
}

func railFixedBarLength(room float32) int {
	minimum := 2 * (railFixedInset + railFixedAction + railFixedTarget)
	recess := float64(room) * (1 - 2*sidebarRailMargin)
	length := int(math.Round(recess)) - 2*sidebarRailEndGap
	return min(max(length, minimum), max(1, int(room)))
}

func railFixedCapacity(length, count int) int {
	room := length - 2*(railFixedInset+railFixedAction)
	slots := room / railFixedTarget
	if count > slots {
		return max(slots-1, 1)
	}
	return count
}

func (placement railPlacement) pixels(length int) int {
	return int(math.Ceil(float64(placement.zoom * float32(length))))
}

func (placement railPlacement) bounds(parent mygo.Rectangle) mygo.Rectangle {
	thickness := placement.pixels(railW)
	length := placement.pixels(placement.length)
	if horizontalRail(placement.side) {
		length = min(length, parent.Width)
		origin := parent.Y - thickness - railInset
		if placement.side == "bottom" {
			origin = parent.Y + parent.Height + railInset
		}
		return mygo.Rectangle{X: parent.X + int(float32(parent.Width-length)*placement.position), Y: origin, Width: length, Height: thickness}
	}
	length = min(length, parent.Height)
	origin := parent.X - thickness - railInset
	if placement.side == "right" {
		origin = parent.X + parent.Width + railInset
	}
	return mygo.Rectangle{X: origin, Y: parent.Y + int(float32(parent.Height-length)*placement.position), Width: thickness, Height: length}
}

func railDockLayout(placement railPlacement, parent, display mygo.Rectangle, fullscreen bool) railLayout {
	if placement.side == "" {
		return railLayout{}
	}
	thickness := placement.pixels(railW)
	length := min(placement.pixels(placement.length), railAlong(placement, parent)-2*placement.pixels(railInset))
	travel := max(railAlong(placement, parent)-length-2*placement.pixels(railInset), 0)
	var bounds mygo.Rectangle
	if horizontalRail(placement.side) {
		bounds = mygo.Rectangle{
			X: parent.X + placement.pixels(railInset) + int(float32(travel)*placement.position), Y: parent.Y,
			Width: length, Height: thickness,
		}
		if placement.side == "bottom" {
			bounds.Y += parent.Height - thickness
		}
	} else {
		bounds = mygo.Rectangle{
			X: parent.X, Y: parent.Y + placement.pixels(railInset) + int(float32(travel)*placement.position),
			Width: thickness, Height: length,
		}
		if placement.side == "right" {
			bounds.X += parent.Width - thickness
		}
	}
	if !fullscreen {
		outside := placement.bounds(parent)
		if screenRect(outside).In(screenRect(display)) {
			return railLayout{bounds: outside, side: placement.side}
		}
		return railLayout{}
	}
	minimum, maximum := display.Y, display.Y+display.Height
	if horizontalRail(placement.side) {
		minimum, maximum = display.X, display.X+display.Width
	}
	boundsAt := func(at, origin, room int) int {
		shift := max(minimum-origin, 0) + min(maximum-(origin+room), 0)
		return min(max(at+shift, origin), origin+room-length)
	}
	switch placement.side {
	case "top":
		bounds.Y = parent.Y + placement.pixels(railInset)
		bounds.X = boundsAt(bounds.X, parent.X, parent.Width)
	case "bottom":
		bounds.Y = parent.Y + parent.Height - thickness - placement.pixels(railInset)
		bounds.X = boundsAt(bounds.X, parent.X, parent.Width)
	case "left":
		bounds.X = parent.X + placement.pixels(railInset)
		bounds.Y = boundsAt(bounds.Y, parent.Y, parent.Height)
	case "right":
		bounds.X = parent.X + parent.Width - thickness - placement.pixels(railInset)
		bounds.Y = boundsAt(bounds.Y, parent.Y, parent.Height)
	}
	return railLayout{
		bounds: bounds,
		inset:  float32(thickness+2*placement.pixels(railInset)) / placement.zoom,
		side:   placement.side,
	}
}

func railAlong(placement railPlacement, parent mygo.Rectangle) int {
	if horizontalRail(placement.side) {
		return parent.Width
	}
	return parent.Height
}

func (placement railPlacement) snap(parent mygo.Rectangle, point mygo.Point) (string, float32) {
	left, right := point.X-parent.X, parent.X+parent.Width-point.X
	top, bottom := point.Y-parent.Y, parent.Y+parent.Height-point.Y
	along, length := top, parent.Height
	placement.side = "left"
	if min(top, bottom) < min(left, right) {
		along, length = left, parent.Width
		placement.side = "top"
		if bottom < top {
			placement.side = "bottom"
		}
	} else if right < left {
		placement.side = "right"
	}
	travel := length - placement.pixels(placement.length)
	if travel <= 0 {
		return placement.side, 0.5
	}
	return placement.side, clamp(float32(along-placement.pixels(railInset+railAction/2))/float32(travel), 0, 1)
}

func (frame *frame) watchRail() {
	window := frame.win
	window.OnMove(frame.positionRail)
	window.OnResize(frame.positionRail)
	window.OnEnterFullScreen(frame.positionRail)
	window.OnLeaveFullScreen(frame.positionRail)
	window.OnMaximize(frame.positionRail)
	window.OnUnmaximize(frame.positionRail)
	window.OnMinimize(frame.positionRail)
	window.OnRestore(frame.positionRail)
	window.OnHide(frame.positionRail)
	window.OnShow(frame.positionRail)
	stop := mygo.Screen.OnDisplaysChanged(frame.positionRail)
	window.OnClosed(func() {
		stop()
		syncRailWallpaper(window, &frame.dock, false)
		frame.dock = railDock{}
	})
}

func (frame *frame) layoutRail(context *ui.Context, active *app, enabled bool) string {
	enabled = enabled && frame.m.s.ProjectTabs && !active.window.SidebarClosed
	var next railPlacement
	if enabled {
		next.side, next.position = frame.m.s.RailPlacement()
		next.zoom = context.Zoom()
		if next.side == "" {
			_, height := context.Size()
			room := height - titleBarH - active.statusHeight() - active.railBottomInset()
			next.length = railFixedBarLength(room)
			frame.dock.capacity = railFixedCapacity(next.length, len(frame.tabs))
		} else {
			frame.dock.capacity = railBarCapacity(context, next.side, len(frame.tabs))
			visible := min(frame.dock.capacity, len(frame.tabs))
			target, gap := railItemSize(next.side)
			next.length = 2*railInset + 2*railAction + target + railFixedGap + visible*(target+gap)
			if visible < len(frame.tabs) {
				next.length += target + gap
			}
		}
	}
	dock := &frame.dock
	changed := next != dock.placement
	if changed {
		if next.side != dock.placement.side {
			dock.drag = nil
			dock.inline = false
		}
		dock.placement = next
	}
	dock.layout = frame.railLayout()
	frame.syncRailBackground()
	if changed {
		if frame.win != nil && (next.side != "" || dock.window != nil) {
			frame.win.Update(frame.positionRail)
		}
	}
	if !enabled {
		frame.more = railMoreState{}
		dock.tip = nil
		frame.hoverOn = nil
		return ""
	}
	if next.side == "" {
		return active.pinnedRailSide()
	}
	if dock.layout.side != "" && !dock.inline {
		if window := dock.window; window != nil {
			window.Invalidate()
			return ""
		}
	}
	return next.side
}

func (frame *frame) railCapacity() int {
	if frame.dock.capacity > 0 {
		return frame.dock.capacity
	}
	return railCapacityMax
}

func railBarCapacity(context *ui.Context, side string, count int) int {
	width, height := context.Size()
	along := width
	if !horizontalRail(side) {
		along = height
	}
	target, gap := railItemSize(side)
	available := int(along) - 2*railInset - 2*railAction - target - railFixedGap
	slots := available / (target + gap)
	capacity := min(slots, count)
	if slots < count {
		capacity = slots - 1
	}
	return min(max(capacity, 1), railCapacityMax)
}

func (frame *frame) railLayout() railLayout {
	dock := &frame.dock
	if dock.placement.side == "" || frame.win == nil || frame.win.IsDestroyed() {
		return railLayout{}
	}
	parent := frame.win.Bounds()
	display := mygo.Screen.DisplayMatching(parent)
	area := display.WorkArea
	if area.Width <= 0 || area.Height <= 0 || frame.win.IsFullScreen() {
		area = display.Bounds
	}
	return railDockLayout(dock.placement, parent, area, frame.win.IsFullScreen())
}

func (frame *frame) positionRail() {
	dock, parent := &frame.dock, frame.win
	if parent == nil || parent.IsDestroyed() || frame.life == lifeClosing || dock.drag != nil {
		return
	}
	if dock.placement.side == "" && dock.window == nil {
		return
	}
	layout := frame.railLayout()
	dock.layout = layout
	frame.syncRailBackground()
	bounds := layout.bounds
	external := layout.side != "" && !dock.inline && !parent.IsMinimized() && parent.IsVisible()
	if !external {
		if window := dock.window; window != nil {
			dock.window = nil
			dock.tip = nil
			window.Destroy()
			parent.Invalidate()
		}
		return
	}
	if dock.window == nil {
		window := mygo.NewWindow(mygo.WindowOptions{
			Title: locales.PrefTitleProjectTabs(), Parent: parent, Content: ui.View(frame.railWindowView),
			Frameless: true, Hidden: true, Transparent: true, SkipTaskbar: true,
			Vibrancy:        windowVibrancy(frame.m.s.WindowOpacity),
			DisableMinimize: true, DisableMaximize: true, DisableFullScreen: true, DisableResize: true,
			X: bounds.X, Y: bounds.Y, Width: bounds.Width, Height: bounds.Height,
			CornerRadius: dock.placement.pixels(railW / 2),
		})
		if window.IsDestroyed() {
			dock.inline = true
			parent.Invalidate()
			return
		}
		dock.window = window
		window.OnClose(func(event *mygo.CloseEvent) {
			if frame.life == lifeOpen && frame.m.life == lifeOpen && dock.window == window {
				event.PreventDefault()
				frame.setRailPlacement("", 0)
			}
		})
		window.ShowInactive()
		parent.Update(func() { parent.Invalidate() })
	}
	if dock.window.Bounds() != bounds {
		dock.window.SetBounds(bounds)
	}
	dock.window.Invalidate()
}

func (frame *frame) syncRailBackground() {
	window := frame.win
	if window == nil || window.IsDestroyed() {
		return
	}
	transparent := frame.dock.layout.inset > 0 && !frame.dock.inline
	if transparent == frame.dock.transparent {
		return
	}
	color := "#131317"
	if transparent {
		color = "#00000000"
	}
	if err := window.SetBackgroundColor(color); err != nil {
		return
	}
	vibrancy := windowVibrancy(frame.m.s.WindowOpacity)
	if transparent {
		vibrancy = mygo.VibrancyNone
	}
	window.SetVibrancy(vibrancy)
	frame.dock.transparent = transparent
	syncRailWallpaper(window, &frame.dock, transparent)
	window.Invalidate()
}

var syncRailWallpaper = func(*mygo.Window, *railDock, bool) {}

func (frame *frame) railWindowView(context *ui.Context) {
	dock := &frame.dock
	if frame.active == nil || dock.window == nil || dock.placement.side == "" {
		return
	}
	active := frame.active.a
	if active.pal == nil {
		return
	}
	context.SetZoom(dock.placement.zoom)
	previous := dock.tip
	dock.tip = nil
	active.copyDrop = context.Modifiers()&ui.Alt != 0
	frame.railWindowContent(context, active, dock.placement.side)
	if (previous == nil) != (dock.tip == nil) || previous != nil && dock.tip != nil && previous.anchor != dock.tip.anchor {
		frame.win.Invalidate()
	}
}

func (frame *frame) railWindowContent(context *ui.Context, active *app, side string) {
	prefs := &active.settings.Prefs
	materialOf(context).configure(prefs)
	context.Root().Background(ui.Transparent).Radius(railW / 2).Clip()
	back := ui.Box(context).Fill()
	materialBackdrop(context, back, active.pal, prefs.WindowOpacity,
		!prefs.MicaAnimation || context.Preferences().ReduceMotion).Children(func() {
		rail := ui.Box(context.Key("rail")).Fill().Background(windowBackground(context, prefs.WindowOpacity, railGround(active.pal)))
		frame.railView(context, active, rail, side)
	})
}

func (frame *frame) railControlTip(context *ui.Context, button ui.Element, label string) {
	if frame.dock.window == nil {
		button.Tooltip(label)
		return
	}
	button.Description(label)
	frame.railTooltip(context, button, func(context *ui.Context, tip ui.Element) {
		frame.active.a.railControlLabel(context, tip, label)
	})
}

func (active *app) railControlLabel(context *ui.Context, tip ui.Element, label string) {
	active.floating(context, tip, false).Padding(5, 8).Radius(6).Children(func() {
		ui.Text(context, label).FontSize(12).TextColor(active.pal.text)
	})
}

func (frame *frame) railTooltip(context *ui.Context, button ui.Element, build func(*ui.Context, ui.Element)) {
	ui.TooltipBase(context, button, func(tip ui.Element) {
		dock := &frame.dock
		if dock.window != nil {
			tip.Invisible()
			if dock.drag == nil {
				dock.tip = &railTooltip{anchor: button.Bounds(), build: build}
			}
			return
		}
		placeRailTip(tip, button, dock.placement.side)
		build(context, tip)
	})
}

func placeRailTip(tip, anchor ui.Element, side string) {
	switch side {
	case "top":
		tip.AttachTo(anchor, ui.AnchorBottom, ui.AnchorTop).Margin(railInset, 0, 0, 0)
	case "bottom":
		tip.AttachTo(anchor, ui.AnchorTop, ui.AnchorBottom).Margin(0, 0, railInset, 0)
	case "right":
		tip.AttachTo(anchor, ui.AnchorLeft, ui.AnchorRight).Margin(0, railInset, 0, 0)
	default:
		tip.AttachTo(anchor, ui.AnchorRight, ui.AnchorLeft).Margin(0, 0, 0, railInset)
	}
}

func (layout railLayout) popupAnchor(parent mygo.Rectangle, zoom float32, button ui.Rect) ui.Rect {
	thickness := max(1, layout.inset-railInset)
	if horizontalRail(layout.side) {
		button.X += float32(layout.bounds.X-parent.X) / zoom
		button.Y, button.H = 0, thickness
		if layout.side == "bottom" {
			button.Y = float32(parent.Height)/zoom - thickness
		}
	} else {
		button.Y += float32(layout.bounds.Y-parent.Y) / zoom
		button.X, button.W = 0, thickness
		if layout.side == "right" {
			button.X = float32(parent.Width)/zoom - thickness
		}
	}
	return button
}

func (frame *frame) railPopupAnchor(context *ui.Context, box ui.Rect) ui.Element {
	if frame.dock.window != nil && frame.win != nil {
		box = frame.dock.layout.popupAnchor(frame.win.Bounds(), context.Zoom(), box)
	}
	return ui.Box(context).Absolute().Left(box.X).Top(box.Y).Size(box.W, box.H).PassThrough()
}

func (frame *frame) railOverlay(context *ui.Context, color ui.Color) {
	dock := &frame.dock
	if dock.drag != nil {
		frame.railDropHint(context, color)
		return
	}
	if dock.tip == nil || dock.window == nil || dock.placement.side == "" {
		return
	}
	ui.Overlay(context, func() {
		anchor := frame.railPopupAnchor(context, dock.tip.anchor)
		tip := ui.Column(context.Key("rail-tip")).PassThrough().Role(ui.RoleTooltip)
		placeRailTip(tip, anchor, dock.placement.side)
		dock.tip.build(context, tip)
	})
}

func (frame *frame) inlineRail(context *ui.Context, active *app, side string) {
	placement := frame.dock.placement
	horizontal := horizontalRail(side)
	slot := ui.Box(context.Key("rail-slot")).Shrink(0).AlignItems(ui.Center)
	if side == "right" && active.railBesideSidebar() {
		slot.PassThrough()
	} else {
		slot.Background(windowBackground(context, active.settings.WindowOpacity, active.pal.sidebarRing()))
		active.grained(slot)
	}
	if horizontal {
		slot.Row().Height(railSpace).Padding(railInset)
	} else {
		if placement.side == "" {
			align := ui.Center
			if active.railBesideSidebar() {
				align = ui.End
				if side == "right" {
					align = ui.Start
				}
			}
			slot.Column().Width(active.railWidth(side)).Justify(ui.Center).AlignItems(align).Padding(0, 0, active.railBottomInset(), 0)
		} else {
			bottom := active.pal.metricsOr().pad
			if materialOf(context).mica() {
				bottom = 0
			}
			slot.Column().Width(railSpace).Padding(0, railInset, bottom, railInset)
		}
	}
	slot.Children(func() {
		if placement.side != "" && placement.position > 0 {
			ui.Box(context).Grow(placement.position)
		}
		rail := ui.Box(context.Key("rail"))
		if placement.side == "" {
			rail.Size(railFixedWidth, float32(placement.length)).MinHeight(0).Shrink(1)
		} else {
			width, height := railSize(horizontal, railW, float32(placement.length))
			rail.Size(width, height).MinHeight(0).MinWidth(0).Shrink(1)
			if placement.position < 1 {
				ui.Box(context).Grow(1 - placement.position)
			}
		}
		frame.railView(context, active, rail, placement.side)
	})
}

func (frame *frame) setRailPlacement(side string, position float32) {
	frame.m.s.SetRailPlacement(side, position)
	if frame.win != nil {
		frame.win.Invalidate()
		if side == "" {
			frame.show()
		}
	}
}

func (frame *frame) railPin(context *ui.Context, active *app, side string) {
	label, color := locales.RailPin(), active.pal.muted
	if side == "" {
		label, color = locales.RailUnpin(), active.pal.accent
	}
	size := float32(railAction)
	if side == "" {
		size = railFixedAction
	}
	button := ui.ButtonBase(context.Key("rail-pin")).Size(size, size).Shrink(0).Radius(size / 2).Label(label)
	frame.railControlTip(context, button, label)
	if button.Hovered() {
		button.Background(active.pal.surfaceHover)
	}
	button.Children(func() {
		icon := ui.Icon(context, iconRailPin).Size(17, 17).TextColor(color)
		if side == "" {
			icon.Rotate(38)
		}
	})
	if button.Clicked() {
		if side == "" {
			frame.setRailPlacement(active.pinnedRailSide(), 0.5)
		} else {
			frame.setRailPlacement("", 0)
		}
		context.Invalidate()
	}
}

func (frame *frame) railHandle(context *ui.Context, active *app, side string) {
	button := ui.ButtonBase(context.Key("rail-grip")).Size(railAction, railAction).Shrink(0).Radius(railAction / 2).
		Label(locales.RailMove()).Cursor(ui.CursorGrab)
	if frame.dock.drag != nil {
		button.Cursor(ui.CursorGrabbing)
	} else {
		frame.railControlTip(context, button, locales.RailMove())
	}
	button.Children(func() {
		icon := ui.Icon(context, iconRailGrip).Size(18, 18).TextColor(active.pal.muted)
		if horizontalRail(side) {
			icon.Rotate(90)
		}
	})
	bounds := button.Bounds()
	width, height := context.Size()
	zoom := context.Zoom()
	button.HandleInput(func(event ui.InputEvent) bool {
		if event.Button != 0 || event.Kind != ui.InputPointerDown && frame.dock.drag == nil {
			return false
		}
		point := mygo.Point{X: int((bounds.X + event.X) * zoom), Y: int((bounds.Y + event.Y) * zoom)}
		parent := mygo.Rectangle{Width: int(width * zoom), Height: int(height * zoom)}
		if frame.win != nil {
			parent = frame.win.Bounds()
			origin := parent
			if window := frame.dock.window; window != nil {
				origin = window.Bounds()
			}
			point.X += origin.X
			point.Y += origin.Y
		}
		return frame.railPointer(event.Kind, parent, point)
	})
	button.ContextMenu(func(menu *ui.Menu) {
		for _, option := range railSides() {
			if menu.Item(option.label).Checked(side == option.side).Chosen() {
				frame.setRailPlacement(option.side, 0.5)
			}
		}
	})
	if button.Clicked() && !frame.dock.justDragged {
		frame.railSideMenu(bounds)
	}
	frame.dock.justDragged = false
}

func (frame *frame) railPointer(kind ui.InputKind, parent mygo.Rectangle, point mygo.Point) bool {
	dock := &frame.dock
	if kind == ui.InputPointerDown {
		dock.drag = &railGesture{start: point}
		if dock.window != nil {
			origin := dock.window.Bounds()
			dock.drag.offset = mygo.Point{X: point.X - origin.X, Y: point.Y - origin.Y}
		}
		return true
	}
	drag := dock.drag
	if drag == nil || kind != ui.InputPointerMove && kind != ui.InputPointerUp {
		return false
	}
	side, position := dock.placement.snap(parent, point)
	if drag.target != "" || math.Hypot(float64(point.X-drag.start.X), float64(point.Y-drag.start.Y)) >= railGap {
		drag.target, drag.position = side, position
		if dock.window != nil && kind == ui.InputPointerMove {
			dock.window.SetPosition(point.X-drag.offset.X, point.Y-drag.offset.Y)
			frame.win.Invalidate()
		}
	}
	if kind == ui.InputPointerUp {
		dock.drag = nil
		dock.justDragged = drag.target != ""
		if dock.justDragged {
			frame.setRailPlacement(side, position)
			if dock.window != nil && side == dock.placement.side && position == dock.placement.position {
				frame.win.Update(frame.positionRail)
			}
		}
	}
	return true
}

func (frame *frame) railDropHint(context *ui.Context, color ui.Color) {
	drag := frame.dock.drag
	if drag == nil || drag.target == "" {
		return
	}
	width, height := context.Size()
	length := float32(frame.dock.placement.length)
	hint := ui.Box(context.Key("rail-hint")).Absolute().PassThrough().Radius(2).Background(color)
	if horizontalRail(drag.target) {
		length = min(width, length)
		hint.Size(length, 4).Left((width - length) * drag.position)
		if drag.target == "top" {
			hint.Top(0)
		} else {
			hint.Bottom(0)
		}
	} else {
		length = min(height, length)
		hint.Size(4, length).Top((height - length) * drag.position)
		if drag.target == "left" {
			hint.Left(0)
		} else {
			hint.Right(0)
		}
	}
}

func railSides() []struct{ side, label string } {
	return []struct{ side, label string }{
		{"left", locales.RailDockLeft()}, {"right", locales.RailDockRight()},
		{"top", locales.RailDockTop()}, {"bottom", locales.RailDockBottom()},
	}
}

func (frame *frame) railSideMenu(bounds ui.Rect) {
	window := frame.dock.window
	if window == nil {
		window = frame.win
	}
	if window == nil {
		return
	}
	var items []*mygo.MenuItem
	for _, option := range railSides() {
		items = append(items, &mygo.MenuItem{Label: option.label, Type: mygo.MenuItemRadio,
			Checked: option.side == frame.dock.placement.side,
			Click:   func(*mygo.MenuItem, *mygo.Window) { frame.setRailPlacement(option.side, 0.5) },
		})
	}
	zoom := frame.dock.placement.zoom
	window.Update(func() {
		mygo.NewMenu(items).PopupAt(window, int(bounds.X*zoom), int((bounds.Y+bounds.H)*zoom))
	})
}

package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"fiveleaf/locales"
)

type railMoreState struct {
	open   bool
	pinned bool
	hidden []*desktop
	side   string
	anchor ui.Rect
	active int
	leftAt time.Time
	inside bool
	window bool
}

func (frame *frame) railProjects() (visible, hidden []*desktop) {
	capacity := max(frame.railCapacity(), 1)
	visible = slices.Clone(frame.tabs[:min(capacity, len(frame.tabs))])
	hidden = slices.Clone(frame.tabs[len(visible):])
	if active := frame.active; active != nil {
		if at := slices.Index(hidden, active); at >= 0 {
			hidden = append([]*desktop{visible[len(visible)-1]}, slices.Delete(hidden, at, at+1)...)
			visible[len(visible)-1] = active
		}
	}
	return visible, hidden
}

func (frame *frame) railMore(context *ui.Context, active *app, hidden []*desktop, side string) {
	state := &frame.more
	if len(hidden) == 0 || state.window != (frame.dock.window != nil) || state.side != side || state.active != active.window.ID {
		*state = railMoreState{}
	}
	if state.window && context.Shortcut(0, ui.KeyEscape) {
		state.open, state.pinned = false, false
	}
	target, _ := railItemSize(side)
	width, height := railSize(horizontalRail(side), railThickness(side), float32(target))
	button := ui.ButtonBase(context.Key("rail-more")).Size(width, height).Shrink(0).
		Label(locales.RailMoreProjects()).Role(ui.RoleMenuButton).FocusRing(false).Background(ui.Transparent)
	button.Description(locales.RailMoreProjects())
	hot := button.Hovered()
	opened, inside := state.open, state.inside
	if button.Clicked() {
		state.pinned = !state.pinned
		state.open = state.pinned
	} else if hot && !opened && !inside {
		state.pinned = false
		state.open = true
	} else if hot && opened && !state.pinned {
		state.leftAt = time.Time{}
	}
	button.Expanded(state.open)
	face := ui.Transparent
	if hot || state.open {
		face = active.pal.text.Alpha(0.08)
	}
	button.Children(func() {
		ui.Box(context).Absolute().Fill().Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			size, radius := railBadgeSize(side)
			ui.Box(context).Size(size, size).Radius(radius).Background(face).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
				ui.Icon(context, iconMore).FontSize(18).TextColor(active.pal.muted)
			})
		})
	})
	state.side = side
	state.anchor = button.Bounds()
	state.hidden = hidden
	state.active = active.window.ID
	state.inside = hot
	state.window = frame.dock.window != nil
	if state.window && (state.open != opened || hot != inside) {
		frame.win.Invalidate()
	}
}

func (frame *frame) railMoreOverlay(context *ui.Context, active *app) {
	state := &frame.more
	if !frame.m.s.ProjectTabs || state.active != active.window.ID || len(state.hidden) == 0 ||
		state.window != (frame.dock.window != nil) ||
		state.window && (state.side == "" || frame.dock.window == nil) {
		*state = railMoreState{}
		return
	}
	if len(frame.tabs) <= frame.railCapacity() || state.window && state.side != frame.dock.placement.side {
		*state = railMoreState{}
		return
	}
	if !state.open {
		return
	}
	ui.Overlay(context, func() {
		anchor := frame.railPopupAnchor(context, state.anchor)
		panel := ui.PopoverBase(context.Key("rail-more"), anchor, &state.open, func(panel ui.Element) {
			placeRailTip(panel, anchor, state.side)
			panel.Width(260).MaxHeight(320).MinWidth(0)
			frame.railMorePanel(context, active, panel)
		})
		if panel.Dismissed() {
			state.pinned, state.leftAt = false, time.Time{}
		}
		if !state.open {
			state.pinned = false
			return
		}
		if state.pinned || state.inside || panel.Hovered() || panel.FocusWithin() {
			state.leftAt = time.Time{}
			return
		}
		if state.leftAt.IsZero() {
			state.leftAt = context.Now()
			context.After(hoverLeave)
		} else if context.Now().Sub(state.leftAt) >= hoverLeave {
			state.open, state.pinned, state.leftAt = false, false, time.Time{}
		}
	})
}

func railMoreParent(where, name string) string {
	if where == "" || where == name {
		return ""
	}
	if suffix := "/" + name; len(where) > len(suffix) && strings.HasSuffix(where, suffix) {
		return where[:len(where)-len(suffix)]
	}
	return where
}

func (frame *frame) railMorePanel(context *ui.Context, active *app, panel ui.Element) {
	state := &frame.more
	active.floating(context, panel, false).Role(ui.RoleMenu).Label(locales.RailMoreProjects()).Padding(6).Radius(10).Clip()
	names := make([]string, len(frame.tabs))
	for index, project := range frame.tabs {
		names[index], _ = railName(project.a.folder())
	}
	labels := railLabels(names)
	colors := frame.railTileColors(active.pal)
	panel.Children(func() {
		ui.Scroll(context.Key("rail-more-items")).MaxHeight(300).Children(func() {
			for _, project := range state.hidden {
				if project == nil || project.a == nil {
					continue
				}
				dir := project.a.folder()
				name, where := railName(dir)
				index := slices.Index(frame.tabs, project)
				label, color := "", colors[dir]
				if index >= 0 {
					label = labels[index]
				}
				if own := railLabel(frame.m.s.ProjectTabStyle[dir].Label); own != "" {
					label = own
				}
				if override, ok := railColor(active.pal, frame.m.s.ProjectTabStyle[dir].Color); ok {
					color = override
				}
				row := ui.ButtonBase(context.Key(fmt.Sprintf("rail-more-%d", project.a.window.ID))).Row().FillWidth().Height(48).
					Label(name).Description(where).FocusRing(false).Padding(4, 8).Gap(9).AlignItems(ui.Center).Radius(6).Background(ui.Transparent)
				if row.Hovered() {
					row.Background(active.pal.text.Alpha(0.08))
				}
				row.Children(func() {
					badge := projectBadge(active.pal, color, 0, unit(row.Hovered()), false)
					size, radius := railBadgeSize("")
					ui.Box(context).Size(size, size).Shrink(0).Draw(func(pt *ui.Painter, box ui.Rect) {
						badge.paint(pt, box, radius, 1)
						paintLabel(pt, box, label, 12, badge.ink)
					})
					ui.Column(context).MinWidth(0).Grow(1).AlignItems(ui.Stretch).Justify(ui.Center).Children(func() {
						ui.Text(context, name).FontSize(13).TextColor(active.pal.text).SingleLine().Ellipsis("…")
						ui.Text(context, railMoreParent(where, name)).FontSize(11).TextColor(active.pal.muted).SingleLine().Ellipsis("…")
					})
				})
				if row.Clicked() {
					frame.activate(project)
					if frame.dock.window != nil {
						frame.show()
					}
					state.open, state.pinned, state.leftAt = false, false, time.Time{}
				}
			}
		})
	})
}

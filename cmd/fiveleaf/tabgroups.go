package main

import (
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"fiveleaf/locales"
)

type tabGroup struct {
	name      string
	agent     bool
	collapsed bool
	color     int
	owner     *column
}

func (group *tabGroup) tint(pal *palette) ui.Color {
	blue := ui.RGB(65, 103, 218)
	if pal.dark {
		blue = ui.RGB(143, 180, 255)
	}
	if group.agent {
		return blue
	}
	colors := [...]ui.Color{blue, pal.added, pal.modified, pal.accent}
	return colors[group.color%len(colors)]
}

func (group *tabGroup) surface(pal *palette) ui.Color {
	if group.agent && !pal.dark {
		return pal.strip.Mix(ui.RGB(117, 166, 250), 0.32)
	}
	return pal.strip.Mix(group.tint(pal), 0.20)
}

func (group *tabGroup) paint(painter *ui.Painter, bounds ui.Rect, pal *palette, active, first, last, divider, hovered bool) {
	if bounds.W <= 0 || bounds.H <= 0 {
		return
	}
	ink := group.tint(pal)
	fill := group.surface(pal)
	left, right := bounds.X, bounds.X+bounds.W
	bottom := bounds.Y + bounds.H - 1
	painter.Fill(bounds, fill, 0)
	if active {
		foot := min(float32(8), bounds.W/4)
		radius := min(float32(10), bounds.W/2-foot)
		top := bounds.Y + 3
		var edge ui.Path
		edge.MoveTo(left, bottom).
			QuadTo(left+foot, bottom, left+foot, bottom-foot).
			LineTo(left+foot, top+radius).
			QuadTo(left+foot, top, left+foot+radius, top).
			LineTo(right-foot-radius, top).
			QuadTo(right-foot, top, right-foot, top+radius).
			LineTo(right-foot, bottom-foot).
			QuadTo(right-foot, bottom, right, bottom)
		painter.FillPath(&edge, pal.editor)
		painter.StrokePath(&edge, 2, ink)
		return
	}
	if hovered {
		painter.Fill(ui.Rect{X: left + 3, Y: bounds.Y + 3, W: bounds.W - 6, H: bounds.H - 6}, ink.Alpha(0.10), 7)
	}
	if divider {
		painter.Fill(ui.Rect{X: right - 1, Y: bounds.Y + 8, W: 1, H: bounds.H - 16}, ink.Alpha(0.38), 0.5)
	}
	if first {
		left += 7
	}
	if last {
		right -= 7
	}
	painter.Fill(ui.Rect{X: left, Y: bottom - 1, W: right - left, H: 2}, ink, 0)
}

func (col *column) gatherTabGroups() {
	last := make(map[*tabGroup]int)
	active := col.tab()
	for index, tab := range col.tabs {
		group := tab.group
		if group == nil {
			continue
		}
		if group.owner != nil && group.owner != col {
			tab.group = nil
			continue
		}
		if previous, found := last[group]; found && previous+1 < index {
			copy(col.tabs[previous+2:index+1], col.tabs[previous+1:index])
			col.tabs[previous+1] = tab
			for other, position := range last {
				if position > previous {
					last[other]++
				}
			}
			col.active, col.revealed = slices.Index(col.tabs, active), 0
			index = previous + 1
		}
		last[group] = index
	}
}

func (col *column) canGroupDrop(tab, target *colTab) bool {
	return tab != nil && tab != target && slices.Contains(col.tabs, tab) && (tab.group == nil || !tab.group.agent) && (target == nil || slices.Contains(col.tabs, target) && (target.group == nil || !target.group.agent && target.group != tab.group))
}

func (a *app) groupDroppedTab(col *column, tab, target *colTab) {
	if !col.canGroupDrop(tab, target) || !slices.Contains(a.cols, col) {
		return
	}
	group := target.group
	if group == nil {
		group = &tabGroup{name: target.name(), color: target.id, owner: col}
		a.setTabGroup(target, group)
	}
	a.setTabGroup(tab, group)
	a.activate(col, slices.Index(col.tabs, tab), true)
}

func (a *app) setTabGroup(tab *colTab, group *tabGroup) {
	col, _ := a.locate(tab)
	if col == nil || tab.group != nil && tab.group.agent || group != nil && (group.agent || group.owner != col) {
		return
	}
	if group != nil {
		a.keepTab(tab)
		group.collapsed = false
	}
	tab.group = group
	col.gatherTabGroups()
	col.revealed = 0
	a.rememberTabs()
}

func (a *app) tabMembershipMenu(menu *ui.Menu, col *column, tab *colTab) {
	if menu.Item(locales.TabGroupNew()).Chosen() {
		a.post(func() {
			a.prompt = &prompt{title: locales.TabGroupNew(), value: tab.name(), done: func(value string) string {
				if name := strings.TrimSpace(value); name != "" {
					a.setTabGroup(tab, &tabGroup{name: name, color: tab.id, owner: col})
				}
				return ""
			}}
		})
	}
	var groups []*tabGroup
	for _, other := range col.tabs {
		if group := other.group; group != nil && !group.agent && group != tab.group && !slices.Contains(groups, group) {
			groups = append(groups, group)
		}
	}
	if len(groups) > 0 {
		menu.Submenu(locales.TabGroupAdd(), func(sub *ui.Menu) {
			for _, group := range groups {
				if sub.Item(group.name).Chosen() {
					a.post(func() { a.setTabGroup(tab, group) })
				}
			}
		})
	}
	if tab.group != nil && menu.Item(locales.TabGroupRemove()).Chosen() {
		a.post(func() { a.setTabGroup(tab, nil) })
	}
}

func (a *app) tabGroupMenu(menu *ui.Menu, col *column, group *tabGroup) {
	if !group.agent {
		if menu.Item(locales.TabGroupRename()).Chosen() {
			a.post(func() {
				a.prompt = &prompt{title: locales.TabGroupRename(), value: group.name, done: func(value string) string {
					if name := strings.TrimSpace(value); name != "" {
						group.name, col.revealed = name, 0
					}
					return ""
				}}
			})
		}
		if menu.Item(locales.TabGroupUngroup()).Chosen() {
			a.post(func() {
				for _, tab := range col.tabs {
					if tab.group == group {
						tab.group = nil
					}
				}
				col.revealed = 0
			})
		}
	}
	if menu.Item(locales.TabGroupClose()).Chosen() {
		a.post(func() {
			members := slices.DeleteFunc(slices.Clone(col.tabs), func(tab *colTab) bool { return tab.group != group })
			a.closeTabs(members, nil, nil)
		})
	}
}

func (a *app) tabGroupHeader(context *ui.Context, col *column, first *colTab, count int) {
	group := first.group
	pal := a.pal
	metrics := pal.metricsOr()
	tint := group.tint(pal)
	ink := white
	if contrast(ink, tint) < 4.5 {
		ink = black
	}
	label := group.name + " · " + strconv.Itoa(count)
	tip := label
	if group.agent {
		tip += "\n" + locales.TabGroupReadOnly(group.name)
	}
	header := ui.ButtonBase(context.Key(group)).KeepFocus().Label(label).Tooltip(tip).Expanded(!group.collapsed).
		Height(tabStripH).Padding(0, 6).AlignItems(ui.Center).Shrink(0)
	last := group.collapsed && (col.tab() == nil || col.tab().group != group)
	header.Draw(func(painter *ui.Painter, bounds ui.Rect) {
		group.paint(painter, bounds, pal, false, true, last, false, false)
	})
	if !group.agent {
		if item, ok := ui.Drop[dragItem](header); ok {
			a.post(func() { a.groupDroppedTab(col, item.tab, first) })
		}
		if item, ok := a.dragOver(header); ok && col.canGroupDrop(item.tab, first) {
			tint = tint.Mix(ink, 0.3)
		}
	}
	if header.Hovered() || header.FocusVisible() {
		tint = tint.Mix(ink, 0.10)
	}
	header.ContextMenu(func(menu *ui.Menu) { a.tabGroupMenu(menu, col, group) })
	if header.Clicked() {
		a.post(func() {
			group.collapsed = !group.collapsed
			col.revealed = 0
		})
	}
	header.Children(func() {
		ui.Row(context).Height(20).Padding(0, 7).Gap(metrics.gap).AlignItems(ui.Center).Radius(6).Background(tint).Children(func() {
			ui.Text(context, group.name).FontSize(metrics.textBody).FontWeight(metrics.weightMedium).TextColor(ink).SingleLine().MaxWidth(112).Ellipsis("…")
			if group.collapsed {
				ui.Text(context, strconv.Itoa(count)).FontSize(metrics.textSmall).FontFeatures("tnum").TextColor(ink).SingleLine().Shrink(0)
			}
		})
	})
}

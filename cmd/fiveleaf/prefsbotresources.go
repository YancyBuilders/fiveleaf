package main

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"fiveleaf/internal/roundtable"
	"fiveleaf/internal/settings"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
	uiicons "github.com/smallnest/uix/components/lucide"
)

type botResources struct {
	meeting *agentMeeting
	tab     int
	budget  roundtable.InputBudget
}

func (w *prefsWindow) botDefaults(c *ui.Context, fields []settings.Field, scope *prefFolder) {
	if scope != nil {
		for _, field := range fields {
			if field.Key != "roleTemplates" {
				w.row(c, field, scope)
			}
		}
		return
	}
	width, _ := c.Size()
	fieldRow := func(key, label string) {
		index := slices.IndexFunc(fields, func(field settings.Field) bool { return field.Key == key })
		if index < 0 {
			return
		}
		ui.Row(c.Key(key)).Grow(1).Basis(0).MinWidth(0).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, label).FontSize(15).FontWeight(500).Width(118).Shrink(1).TextColor(w.pal.text)
			w.control(c, fields[index], w.m.s.Prefs.Raw(key), nil)
			w.resetButton(c, fields[index], nil, !w.m.s.Prefs.IsDefaultKey(key))
		})
	}
	row := func(body func()) {
		ui.Row(c).Height(64).Margin(0, 20).Gap(20).AlignItems(ui.Center).Children(body)
	}
	row(func() { fieldRow("roundtableAnnouncement", locales.RoundtableAnnouncement()) })
	ui.Box(c).Height(1).Margin(0, 20).Background(w.pal.border)
	chair := func() { fieldRow("roundtableChairBot", locales.RoundtableChairBot()) }
	limit := func() { fieldRow("roundtableAutoRoundLimit", locales.RoundtableAutoRoundLimit()) }
	if width < 1010 {
		row(chair)
		row(limit)
	} else {
		row(func() {
			chair()
			limit()
		})
	}
}

func (w *prefsWindow) botProject(scope *prefFolder) *desktop {
	if scope != nil {
		return scope.h
	}
	if slices.Contains(w.m.wins, w.botOrigin) {
		return w.botOrigin
	}
	if len(w.m.wins) == 1 {
		return w.m.wins[0]
	}
	return nil
}

func (w *prefsWindow) resourceGroup(scope *prefFolder) *roundtableWindow {
	project := w.botProject(scope)
	if project == nil || project.a.loadsClosed {
		return nil
	}
	window := project.a.meetingWindow
	if window == nil || window.closed || window.creating || window.meeting == nil || window.meeting.room == nil {
		return nil
	}
	return window
}

func (w *prefsWindow) groupResourceLinks(c *ui.Context, scope *prefFolder) {
	window := w.resourceGroup(scope)
	for index, label := range []string{locales.BotSharedResources(), locales.BotBudget()} {
		button := settingsAction(c.Key(label), label, iconChevronRight).Disabled(window == nil)
		if window == nil {
			button.Tooltip(locales.BotOpenGroup())
		} else if button.Tooltip(window.meeting.group.Topic).Clicked() {
			w.resources = botResources{meeting: window.meeting, tab: index + 2, budget: window.meeting.room.Memory().Budget}
		}
	}
}

func (w *prefsWindow) groupResourcePage(c *ui.Context, scope *prefFolder) {
	window := w.resourceGroup(scope)
	state := &w.resources
	if window == nil || window.meeting != state.meeting {
		w.resources = botResources{}
		w.invalidate()
		return
	}
	meeting := state.meeting
	room := meeting.room
	snapshot := room.Snapshot()
	editable := !meeting.readOnly && !snapshot.Busy && meeting.changing == nil
	memory := room.Memory()
	pal := w.pal
	ui.Scroll(c.Key("group-page").Key(state.tab)).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).WidthPercent(100).MaxWidth(prefsPageWidth).AlignSelf(ui.Center).Padding(24, 36).Gap(20).Children(func() {
			ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
				if w.iconButton(c, "back", iconChevronLeft, locales.LeaderBack(), pal.text, false) {
					w.resources = botResources{}
				}
				ui.Text(c, meeting.group.Topic).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").FontSize(18).FontWeight(600)
				ui.Text(c, locales.RoundtablePeople(len(meeting.speakers))).FontSize(13).TextColor(pal.muted)
			})
			if state.meeting == nil {
				return
			}
			labels := []string{locales.RoundtableBasicInfo(), locales.RoundtableMembers(), locales.BotSharedResources(), locales.BotBudget()}
			parts := ui.SegmentedBase(c.Key("resources"), &state.tab, len(labels))
			parts.Track.FillWidth().Height(40).Padding(4).Gap(3).Radius(10).Background(pal.text.Alpha(.05)).Children(func() {
				for index, label := range labels {
					segment := parts.Segment(index).Label(label).Grow(1).Basis(0).MinWidth(0).Height(32).Center().Radius(7).Cursor(ui.CursorPointer)
					ink := pal.muted
					if state.tab == index {
						segment.Background(pal.surface)
						ink = pal.accent
					} else if segment.Hovered() || segment.FocusVisible() {
						segment.Background(pal.hover)
						ink = pal.text
					}
					segment.Children(func() {
						ui.Text(c, label).FontSize(13).FontWeight(600).TextColor(ink).SingleLine().MinWidth(0).Ellipsis("…").Tooltip(label)
					})
				}
			})
			if meeting.readOnly || snapshot.Busy {
				hint := locales.RoundtableGroupSettingsBusy()
				if meeting.readOnly {
					hint = locales.SessionsMeetingReadOnly()
				}
				ui.Text(c, hint).TextColor(pal.muted).FontSize(13)
			}
			switch state.tab {
			case 0:
				window.groupBasics(c, snapshot)
			case 1:
				for _, speaker := range meeting.speakers {
					ui.Row(c.Key(speaker.ID)).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
						portraitKey := speaker.ID
						if strings.HasPrefix(portraitKey, "roundtable:") {
							portraitKey = portraitKeyForRole(strings.TrimPrefix(portraitKey, "roundtable:"))
						}
						botPortrait(c, pal, iconAgent, portraitKey, 36)
						ui.Text(c, meeting.memberLabel(speaker)).Grow(1).FontWeight(600).FontSize(15)
						ui.Text(c, speaker.detail()).TextColor(pal.muted).FontSize(13)
					})
				}
			case 2:
				hint := locales.RoundtableMemorySharingOff()
				if memory.Shared {
					hint = locales.RoundtableMemorySharingOn()
				}
				w.resourceRows(c, window.a.root, locales.BotSharedResources(), locales.RoundtableShareMemory(), hint, func() {
					shared := memory.Shared
					if ui.Switch(c, &shared).Label(locales.RoundtableShareMemory()).Disabled(!editable).Changed() && editable {
						window.changeMemory(func(target *roundtable.Room) error { return target.SetMemorySharing(shared) }, w.invalidate)
					}
				})
				label := locales.BotAppDefault()
				if memory.Budget.Total > 0 {
					label = strconv.Itoa(memory.Budget.Total) + " tok"
				}
				w.resourceBudgetLink(c, label, func() { state.tab = 3 })
			case 3:
				budgetEditor(c, pal, &state.budget, memory.Budget, editable, true, func(next roundtable.InputBudget) {
					window.changeMemory(func(target *roundtable.Room) error { return target.SetInputBudget(next) }, w.invalidate)
				})
			}
			if message := window.inspector.memory.err; message != "" {
				ui.Text(c, message).TextColor(pal.dangerFg).FontSize(13)
			}
		})
	})
}

func projectNameEllipsis(c *ui.Context, name string) string {
	letters := []rune(name)
	if len(letters) < 10 {
		return "…"
	}
	ending := letters[max(len(letters)/2, len(letters)-14):]
	for len(ending) > 0 {
		marker := "…" + string(ending)
		if width, _ := c.MeasureText(0, ui.Span{Text: marker, Size: 13}); width <= 124 {
			return marker
		}
		ending = ending[1:]
	}
	return "…"
}

func (w *prefsWindow) resourceRows(c *ui.Context, root, heading, title, hint string, control func()) {
	pal := w.pal
	projectName := filepath.Base(filepath.Clean(root))
	if root == "" {
		projectName = "—"
	}
	projectEnd := projectNameEllipsis(c, projectName)
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
		ui.Text(c, heading).FontSize(17).FontWeight(600).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(heading)
		if root != "" {
			ui.Text(c, projectName).FontSize(13).TextColor(pal.muted).MaxWidthPercent(45).MinWidth(0).SingleLine().Ellipsis(projectEnd).Tooltip(root)
		}
	})
	ui.Column(c.Key("resources-card")).FillWidth().Border(1, pal.border).Radius(settingsCardRadius).Children(func() {
		row := func(icon *ui.SVG, ink ui.Color, label, detail, tooltip, ellipsis string, action func()) {
			ui.Row(c.Key(label)).FillWidth().MinHeight(84).Padding(11, 24).Gap(14).AlignItems(ui.Center).Children(func() {
				ui.Box(c.Key("icon")).Size(40, 40).Shrink(0).Radius(11).Center().Background(ink.Alpha(0.12)).Children(func() {
					ui.Icon(c, icon).FontSize(19).TextColor(ink)
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
					ui.Text(c, label).FontSize(16).FontWeight(600).TextColor(pal.text)
					ui.Text(c, detail).FontSize(13).TextColor(pal.muted).MaxLines(2).Ellipsis(ellipsis).Tooltip(tooltip)
				})
				if action != nil {
					action()
				}
			})
		}
		row(uiicons.Book(), pal.added, title, hint, hint, "…", control)
		ui.Box(c).FillWidth().Height(1).Background(pal.border)
		row(iconFolder, pal.accent, locales.BotProjectContext(), projectName, root, projectEnd, nil)
	})
}

func (w *prefsWindow) resourceBudgetLink(c *ui.Context, value string, open func()) {
	pal := w.pal
	link := ui.ButtonBase(c.Key("group-budget-link")).FillWidth().Gap(10).Radius(8).Padding(4, 0).Cursor(ui.CursorPointer).Label(locales.BotBudget())
	if link.Hovered() || link.FocusVisible() {
		link.Background(pal.hover)
	}
	if link.Clicked() {
		open()
	}
	link.Children(func() {
		ui.Text(c, locales.BotBudget()).Grow(1).FontSize(17).FontWeight(600).TextColor(pal.text)
		ui.Text(c, value).FontSize(14).TextColor(pal.accent)
		ui.Icon(c, iconChevronRight).FontSize(14).TextColor(pal.accent).Shrink(0)
	})
	ui.Text(c, locales.GroupBudgetHint()).FontSize(13).TextColor(pal.muted)
}

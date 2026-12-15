package main

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
	uiicons "github.com/smallnest/uix/components/lucide"
)

func agentSubagentLabel(child *agentSubagent) string {
	if child == nil {
		return ""
	}
	if name := cmp.Or(child.title, child.name, child.description); name != "" {
		return name
	}
	id := child.id
	if index := strings.LastIndex(id, ":"); index >= 0 && index+1 < len(id) {
		id = id[index+1:]
	}
	if len(id) > 8 {
		id = id[len(id)-8:]
	}
	return "Agent " + id
}

func agentSubagentStatus(child *agentSubagent) (string, bool) {
	if child == nil {
		return locales.AgentStatusPending(), false
	}
	switch child.status {
	case "idle", "completed":
		return locales.AgentStatusCompleted(), true
	case "requires_action":
		return locales.AgentTaskApproval(), false
	case "running", "":
		return locales.AgentStatusRunning(), false
	default:
		return agentStatusLabel(child.status), agentSubagentDone(child)
	}
}

func subagentDuration(start, end time.Time) string {
	if start.IsZero() {
		return ""
	}
	if end.IsZero() {
		end = time.Now()
	}
	seconds := max(0, int(end.Sub(start)/time.Second))
	if seconds < 60 {
		return strconv.Itoa(seconds) + "s"
	}
	return strconv.Itoa(seconds/60) + "m " + strconv.Itoa(seconds%60) + "s"
}

func (chat *agentChat) activeSubagents() int {
	active := 0
	for _, child := range chat.subagents {
		if child != nil && !agentSubagentDone(child) {
			active++
		}
	}
	return active
}

func (a *app) subagentSummary(context *ui.Context, chat *agentChat) {
	var first, active *agentSubagent
	finished, running, interrupted := 0, 0, false
	for _, child := range chat.subagents {
		if child == nil {
			continue
		}
		first = cmp.Or(first, child)
		if agentSubagentDone(child) {
			finished++
			interrupted = interrupted || child.status == "failed" || child.status == "cancelled"
		} else {
			active = cmp.Or(active, child)
			running++
		}
	}
	if first == nil {
		return
	}
	palette := a.pal
	metrics := palette.metricsOr()
	ended := locales.AgentSubagentCompletedCount(strconv.Itoa(finished))
	if interrupted {
		ended = locales.AgentSubagentEndedCount(strconv.Itoa(finished))
	}
	primary := ended
	if active != nil {
		primary = locales.RunningActive(strconv.Itoa(running))
	}
	ui.Box(context).Height(1).Shrink(0).Margin(metrics.pad).Background(palette.border)
	button := ui.ButtonBase(context.Key("subagents")).Column().FillWidth().MinWidth(0).AlignItems(ui.Stretch).
		Gap(metrics.inset).Padding(metrics.pad).Radius(metrics.radius).Cursor(ui.CursorPointer).Label(locales.AgentSubagents())
	if button.Hovered() || button.FocusVisible() {
		button.Background(palette.hover)
	}
	button.Children(func() {
		ui.Text(context, locales.AgentSubagents()).FontSize(metrics.textBody).TextColor(palette.muted).SingleLine().MinWidth(0)
		ui.Row(context).FillWidth().MinWidth(0).AlignItems(ui.Center).Gap(metrics.pad).Children(func() {
			subagentAvatar(context, cmp.Or(active, first), 15)
			ui.Text(context, primary).FontSize(metrics.textBody).FontWeight(metrics.weightMedium).TextColor(palette.text).
				FontFeatures("tnum").SingleLine().Grow(1).MinWidth(0)
			if active != nil && finished > 0 {
				ui.Text(context, ended).FontSize(metrics.textBody).TextColor(palette.muted).FontFeatures("tnum").SingleLine().MinWidth(0)
			}
		})
	})
	if button.Clicked() {
		if chat.team.enabled {
			chat.openTeamPage(nil)
			return
		}
		chat.details.showAgents = true
		chat.details.thread = nil
		a.invalidate()
	}
}

func (a *app) subagentPanel(context *ui.Context, chat *agentChat, width float32, wide bool) {
	palette := a.pal
	metrics := palette.metricsOr()
	details := &chat.details
	if details.thread != nil && !slices.Contains(chat.subagents, details.thread) {
		details.thread = nil
	}
	title := locales.AgentSubagents()
	panel := ui.Column(context.Key("subagents")).MinHeight(0).MinWidth(0).Clip().Role(ui.RoleGroup).
		Label(title).Background(palette.surface)
	if wide {
		panel.Grow(1)
	} else {
		panel.Width(clamp(width*0.44, 360, 590)).Shrink(0).BorderWidth(0, 0, 0, 1).BorderColor(palette.border)
	}
	panel.Children(func() {
		ui.Row(context.Key("tabs")).FillWidth().MinWidth(0).AlignItems(ui.Center).Gap(metrics.gap).Shrink(0).
			Padding(metrics.gap, metrics.pad).BorderWidth(0, 0, 1, 0).BorderColor(palette.border).Children(func() {
			ui.Row(context.Key("tab")).AlignItems(ui.Center).Gap(metrics.pad).Height(metrics.control+metrics.gap).
				Padding(0, metrics.gap, 0, metrics.inset).Background(palette.hover).Radius(metrics.radiusCard).
				Grow(1).MaxWidth(234).MinWidth(0).Children(func() {
				ui.Icon(context, uiicons.Bot()).FontSize(15).TextColor(palette.text).Shrink(0)
				ui.Text(context, title).FontSize(metrics.textBody).FontWeight(metrics.weightMedium).
					TextColor(palette.text).SingleLine().Grow(1).MinWidth(0)
				if a.iconButton(context, iconX, locales.AgentChatDetails(), false).Cursor(ui.CursorPointer).Shrink(0).Clicked() {
					details.showAgents, details.thread = false, nil
				}
			})
			ui.Spacer(context).Grow(1).MinWidth(0)
			if width >= 750 {
				icon, label := uiicons.Maximize(), locales.PanelMaximize()
				if details.maximized {
					icon, label = uiicons.Minimize(), locales.PanelRestore()
				}
				if a.iconButton(context, icon, label, false).Cursor(ui.CursorPointer).Shrink(0).Clicked() {
					details.maximized = !details.maximized
				}
			}
			if a.iconButton(context, uiicons.PanelRight(), locales.AgentHideChatDetails(), false).Cursor(ui.CursorPointer).Shrink(0).Clicked() {
				details.open = false
			}
		})
		if child := details.thread; child != nil {
			a.agentSubagentThread(context, chat, child, !wide || width < 590)
		} else {
			a.subagentList(context, chat)
		}
	})
	if tab := a.activeTab(); tab != nil && tab.tool != nil && tab.tool.chat == chat {
		switch {
		case panel.OverlayShortcut(0, ui.KeyEscape):
			if details.thread != nil {
				details.backToSubagents()
			} else {
				details.open = false
			}
		case details.thread != nil && panel.OverlayShortcut(ui.Alt, ui.KeyLeft):
			chat.stepSubagent(-1)
		case details.thread != nil && panel.OverlayShortcut(ui.Alt, ui.KeyRight):
			chat.stepSubagent(1)
		}
	}
	if !details.open {
		details.showAgents, details.thread = false, nil
		chat.focusNext = true
	}
}

func (a *app) subagentList(context *ui.Context, chat *agentChat) {
	palette := a.pal
	metrics := palette.metricsOr()
	ui.Scroll(context.Key("list")).TrackScroll(&chat.details.overview).FillWidth().MinWidth(0).Grow(1).MinHeight(0).
		Padding(2*metrics.inset, metrics.inset).Gap(2 * metrics.inset).Children(func() {
		var approval, active, ended []*agentSubagent
		for _, child := range chat.subagents {
			if child == nil {
				continue
			}
			if agentSubagentDone(child) {
				ended = append(ended, child)
			} else if child.status == "requires_action" {
				approval = append(approval, child)
			} else {
				active = append(active, child)
			}
		}
		slices.SortStableFunc(ended, func(left, right *agentSubagent) int { return right.finishedAt.Compare(left.finishedAt) })
		section := func(label string, children []*agentSubagent) {
			if len(children) == 0 {
				return
			}
			ui.Column(context.Key(label)).FillWidth().MinWidth(0).Gap(metrics.gap).Children(func() {
				ui.Text(context, label+" · "+strconv.Itoa(len(children))).FontSize(metrics.textSmall).FontWeight(metrics.weightMedium).
					TextColor(palette.muted).FontFeatures("tnum").Padding(0, metrics.inset, metrics.pad, metrics.inset)
				for _, child := range children {
					a.agentSubagentRow(context, chat, child)
				}
			})
		}
		section(locales.AgentSubagentActive(), append(approval, active...))
		section(locales.AgentSubagentEnded(), ended)
		chat.details.returnTo = nil
	})
}

func (a *app) subagentToolLabel(tool *agentTool) string {
	label := agentToolKindLabel(tool)
	heading := a.toolHeading(tool, label, tool.title)
	if heading.target == "" && tool.title != "" {
		return tool.title
	}
	return strings.TrimSpace(label + " " + heading.summary)
}

func (a *app) subagentPreview(child *agentSubagent) string {
	var message *agentMessage
	if len(child.messages) > 0 {
		message = child.messages[len(child.messages)-1]
	}
	if len(child.tools) > 0 && (message == nil || child.toolAfter(message)) {
		return a.subagentToolLabel(child.tools[len(child.tools)-1])
	}
	if message != nil && strings.TrimSpace(message.text) != "" {
		preview, _ := agentVisibleText(strings.TrimSpace(message.text), 384)
		return preview
	}
	if child.description != "" && child.description != agentSubagentLabel(child) {
		return child.description
	}
	return locales.AgentSubagentWaiting()
}

func (a *app) agentSubagentRow(context *ui.Context, chat *agentChat, child *agentSubagent) {
	palette := a.pal
	metrics := palette.metricsOr()
	title := agentSubagentLabel(child)
	status, done := agentSubagentStatus(child)
	row := ui.ButtonBase(context.Key(child)).FillWidth().MinWidth(0).Padding(metrics.inset).Gap(metrics.inset).
		Radius(metrics.radiusCard).AlignItems(ui.Start).Label(title).Description(status).Cursor(ui.CursorPointer)
	if row.Hovered() || row.FocusVisible() {
		row.Background(palette.hover)
	}
	if chat.details.returnTo == child {
		row.Focus().ScrollIntoView()
	}
	if row.Clicked() {
		chat.details.thread = child
		a.invalidate()
	}
	row.Children(func() {
		subagentAvatar(context, child, 20)
		ui.Column(context).Grow(1).MinWidth(0).Gap(metrics.gap).Children(func() {
			ui.Row(context).FillWidth().MinWidth(0).MinHeight(20).Gap(metrics.pad).AlignItems(ui.Center).Children(func() {
				ui.Text(context, title).FontSize(metrics.textBody).TextColor(palette.text).Grow(1).MinWidth(0).
					SingleLine().Ellipsis("…").Tooltip(title + "\n" + child.id)
				when := subagentDuration(child.startedAt, child.finishedAt)
				if done && !child.finishedAt.IsZero() {
					when = ago(child.finishedAt, time.Now())
					context.After(time.Minute)
				} else if !done {
					context.After(time.Second)
				}
				ui.Text(context, when).FontSize(metrics.textSmall).FontFeatures("tnum").TextColor(palette.muted).SingleLine().MinWidth(0)
			})
			preview, ink := "", palette.muted
			switch child.status {
			case "failed":
				preview, ink = status, palette.dangerFg
			case "cancelled":
				preview = status
			case "requires_action":
				preview, ink = status, palette.modifiedFg
			default:
				if !done {
					preview = a.subagentPreview(child)
				} else if child.parent != nil {
					preview = agentSubagentLabel(child.parent)
				}
			}
			if preview != "" {
				ui.Text(context, preview).FontSize(metrics.textBody).TextColor(ink).SingleLine().Ellipsis("…").MinWidth(0).Tooltip(preview)
			}
		})
	})
}

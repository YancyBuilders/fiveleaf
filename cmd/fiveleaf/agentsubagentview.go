package main

import (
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
	if child.title != "" {
		return child.title
	}
	if child.description != "" {
		return child.description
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
	case "cancelled":
		return locales.AgentStatusCancelled(), true
	case "failed":
		return locales.AgentStatusFailed(), true
	case "requires_action":
		return locales.AgentTaskApproval(), false
	case "running", "":
		return locales.AgentStatusRunning(), false
	case "unknown":
		return agentStatusLabel(""), false
	default:
		return agentStatusLabel(child.status), false
	}
}

func agentSubagentElapsed(child *agentSubagent) string {
	if child == nil || child.startedAt.IsZero() {
		return ""
	}
	end := child.finishedAt
	if end.IsZero() {
		end = time.Now()
	}
	elapsed := end.Sub(child.startedAt)
	if elapsed > 24*time.Hour {
		return ""
	}
	if elapsed < time.Second {
		return ""
	}
	if elapsed < time.Minute {
		return strconv.FormatFloat(elapsed.Seconds(), 'f', 1, 64) + "s"
	}
	return strconv.Itoa(int(elapsed.Minutes())) + "m" + strconv.Itoa(int(elapsed.Seconds())%60) + "s"
}

func (a *app) agentSubagentRun(c *ui.Context, chat *agentChat, children []*agentSubagent, p *palette, live bool) {
	if len(children) == 0 {
		return
	}
	metrics := p.metricsOr()
	ui.Column(c.Key("subagents")).FillWidth().MinWidth(0).Gap(metrics.gap).Children(func() {
		for _, child := range children {
			a.agentSubagentRow(c, chat, child, p, live)
		}
	})
}

func (a *app) agentSubagentRow(c *ui.Context, chat *agentChat, child *agentSubagent, p *palette, live bool) {
	if child == nil {
		return
	}
	metrics := p.metricsOr()
	status, _ := agentSubagentStatus(child)
	title := agentSubagentLabel(child)
	ink, bar := p.muted, p.faint
	switch child.status {
	case "completed", "idle":
		bar = p.addedFg.Alpha(0.8)
	case "failed":
		ink, bar = p.dangerFg, p.dangerFg
	case "requires_action":
		ink, bar = p.modifiedFg, p.modifiedFg
	default:
		ink, bar = p.accent, p.accent
	}
	open := live || agentSubagentDone(child)
	if chat.subagentChoices != nil && chat.subagentChoices[child.id] {
		open = chat.subagentExpanded[child.id]
	}
	ui.Column(c.Key(child.id)).FillWidth().MinWidth(0).Children(func() {
		row := ui.ButtonBase(c.Key("toggle")).FillWidth().MinWidth(0).Padding(metrics.gap, metrics.gap).Gap(metrics.gap).
			Radius(metrics.radius).AlignItems(ui.Center).Label(title).Description(status).Expanded(open)
		if row.Hovered() || row.FocusVisible() {
			row.Background(p.hover)
		}
		if row.Clicked() && !live {
			open = !open
			if chat.subagentChoices == nil {
				chat.subagentChoices, chat.subagentExpanded = make(map[string]bool), make(map[string]bool)
			}
			chat.subagentChoices[child.id], chat.subagentExpanded[child.id] = true, open
			a.invalidate()
		}
		row.Children(func() {
			ui.Box(c.Key("status-bar")).Width(2).MinHeight(metrics.control - 8).AlignSelf(ui.Stretch).Radius(1).Background(bar).Shrink(0)
			ui.Icon(c, uiicons.Users()).FontSize(13).TextColor(ink).Shrink(0)
			ui.Column(c.Key("line")).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Row(c.Key("title-line")).FillWidth().MinWidth(0).Gap(metrics.gap).AlignItems(ui.Center).Children(func() {
					ui.Text(c, title).FontSize(metrics.textBody).FontWeight(metrics.weightMedium).TextColor(p.text).
						MaxLines(2).Grow(1).MinWidth(0).Tooltip(title)
				})
				ui.Row(c.Key("status-line")).FillWidth().MinWidth(0).Gap(metrics.gap).AlignItems(ui.Center).Children(func() {
					if elapsed := agentSubagentElapsed(child); elapsed != "" {
						ui.Text(c, elapsed).FontSize(metrics.textSmall).FontFeatures("tnum").TextColor(p.muted).Shrink(0)
					}
					ui.Text(c, status).FontSize(metrics.textSmall).TextColor(ink).SingleLine().Shrink(0)
				})
				if child.description != "" && child.description != title {
					ui.Text(c.Key("description"), child.description).FontSize(metrics.textSmall).TextColor(p.muted).
						MaxLines(2).MinWidth(0)
				}
			})
			chevron := iconChevronRight
			if open {
				chevron = iconChevronDown
			}
			ui.Icon(c, chevron).FontSize(11).TextColor(p.muted).Shrink(0)
		})
		if open {
			ui.Column(c.Key("transcript")).FillWidth().MinWidth(0).Gap(metrics.gap).
				Padding(0, metrics.gap+8).BorderWidth(0, 0, 0, 1).BorderColor(p.border).Padding(0, 0, 0, metrics.inset).
				Children(func() {
					if len(child.messages) == 0 && !agentSubagentDone(child) {
						ui.Text(c, locales.AgentSubagentWaiting()).FontSize(metrics.textSmall).TextColor(p.muted)
						return
					}
					for _, message := range child.messages {
						if message == nil || strings.TrimSpace(message.text) == "" {
							continue
						}
						ui.Text(c, message.text).FontSize(metrics.textSmall).LineHeight(1.45).TextColor(p.muted).Selectable()
					}
					for _, tool := range child.tools {
						a.agentToolView(c, tool, p, true, false)
					}
				})
		}
	})
}

package main

import (
	"math"
	"strings"
	"time"

	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
	uiicons "github.com/smallnest/uix/components/lucide"
)

func (a *app) agentSubagentThread(context *ui.Context, chat *agentChat, child *agentSubagent, compact bool) {
	palette := a.pal
	metrics := palette.metricsOr()
	title := agentSubagentLabel(child)
	ui.Row(context.Key("thread-header")).FillWidth().MinWidth(0).AlignItems(ui.Center).Gap(metrics.pad).Shrink(0).
		Padding(metrics.pad, metrics.inset).BorderWidth(0, 0, 1, 0).BorderColor(palette.border).Children(func() {
		if a.iconButton(context, uiicons.ArrowLeft(), locales.AgentSubagentBack(), false).Shrink(0).Cursor(ui.CursorPointer).Clicked() {
			chat.details.backToSubagents()
		}
		subagentAvatar(context, child, 20)
		ui.Text(context, title).FontSize(metrics.textBody).FontWeight(metrics.weightMedium).TextColor(palette.text).
			Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(title + "\n" + child.id)
		if child.model != "" {
			model := child.model
			if index := strings.LastIndexByte(model, '/'); compact && index >= 0 && index+1 < len(model) {
				model = model[index+1:]
			}
			effort := ""
			if child.effort != "" {
				effort = " · " + agentThinkingLabel(agentChoice{id: child.effort})
			}
			ui.Text(context, model+effort).FontSize(metrics.textSmall).TextColor(palette.muted).SingleLine().Ellipsis("…").
				MaxWidthPercent(42).MinWidth(0).Tooltip(child.model + effort)
		}
		if len(chat.subagents) > 1 {
			if a.iconButton(context, uiicons.ChevronLeft(), locales.AgentSubagentPrevious(), false).Shrink(0).Cursor(ui.CursorPointer).Clicked() {
				chat.stepSubagent(-1)
			}
			if a.iconButton(context, iconChevronRight, locales.AgentSubagentNext(), false).Shrink(0).Cursor(ui.CursorPointer).Clicked() {
				chat.stepSubagent(1)
			}
		}
	})
	follow := child.scroll.Y >= child.scroll.MaxY-2
	if follow {
		child.scroll.Y = math.MaxFloat32
	}
	ui.Scroll(context.Key(child)).TrackScroll(&child.scroll).FillWidth().MinWidth(0).Grow(1).MinHeight(0).
		Padding(2*metrics.inset, metrics.inset+metrics.pad).Gap(2 * metrics.inset).Children(func() {
		if child.parent != nil {
			ui.Row(context).Gap(metrics.pad).MinWidth(0).AlignItems(ui.Center).Children(func() {
				ui.Icon(context, uiicons.CornerDownRight()).FontSize(13).TextColor(palette.muted).Shrink(0)
				ui.Text(context, agentSubagentLabel(child.parent)).FontSize(metrics.textSmall).TextColor(palette.muted).SingleLine().MinWidth(0)
			})
		}
		for index, turn := range child.previous {
			a.subagentTurnView(context.Key(index), chat, turn, index > 0)
		}
		turn := child.currentTurn()
		a.subagentTurnView(context.Key(len(child.previous)), chat, turn, len(child.previous) > 0)
		child.expanded, child.expansionSet = turn.expanded, turn.expansionSet
	})
	if !follow {
		latest := a.iconButton(context.Key("latest"), iconChevronDown, locales.AgentJumpLatest(), false).
			Absolute().Bottom(metrics.inset).Right(metrics.inset).Background(palette.surface).Border(1, palette.border).Cursor(ui.CursorPointer)
		if latest.Clicked() {
			child.scroll.Y = math.MaxFloat32
		}
	}
}

func (a *app) subagentTurnView(context *ui.Context, chat *agentChat, turn *subagentTurn, showTime bool) {
	palette := a.pal
	metrics := palette.metricsOr()
	complete := turn.status == "completed" || turn.status == "idle"
	var result *agentMessage
	if complete && len(turn.messages) > 0 {
		if last := turn.messages[len(turn.messages)-1]; last != nil && last.role == "assistant" {
			result = last
		}
	}
	showActivity := turn.description != "" || len(turn.tools) > 0 || len(turn.messages) > 1 || result == nil && len(turn.messages) > 0
	open := result == nil
	if turn.expansionSet {
		open = turn.expanded
	}
	ui.Column(context).FillWidth().MinWidth(0).Gap(metrics.inset).Children(func() {
		if showTime && !turn.startedAt.IsZero() {
			stamp := turn.startedAt.Local().Format("01-02 15:04")
			ui.Text(context, stamp).AlignSelf(ui.Center).FontSize(metrics.textSmall).FontFeatures("tnum").TextColor(palette.muted).Margin(metrics.pad, 0)
		}
		label := locales.AgentSubagentActivity()
		if elapsed := subagentDuration(turn.startedAt, turn.finishedAt); elapsed != "" {
			label = locales.AgentSubagentElapsed(elapsed)
		}
		if turn.finishedAt.IsZero() && !complete {
			context.After(time.Second)
		}
		ui.Row(context.Key("duration")).FillWidth().MinWidth(0).AlignItems(ui.Center).Gap(metrics.pad).Children(func() {
			if showActivity {
				toggle := ui.ButtonBase(context.Key("toggle")).Label(label).Expanded(open).Cursor(ui.CursorPointer).
					MinWidth(0).MinHeight(metrics.control).Gap(metrics.gap).Radius(metrics.radius).AlignItems(ui.Center)
				if toggle.Hovered() || toggle.FocusVisible() {
					toggle.Background(palette.hover)
				}
				if toggle.Clicked() {
					open = !open
					turn.expanded, turn.expansionSet = open, true
					a.invalidate()
				}
				toggle.Children(func() {
					ui.Text(context, label).FontSize(metrics.textBody).FontFeatures("tnum").TextColor(palette.muted).SingleLine().MinWidth(0)
					icon := iconChevronRight
					if open {
						icon = iconChevronDown
					}
					ui.Icon(context, icon).FontSize(12).TextColor(palette.muted).Shrink(0)
				})
			} else {
				ui.Text(context, label).FontSize(metrics.textBody).TextColor(palette.muted).SingleLine().MinWidth(0)
			}
			if !complete {
				status, ink := agentStatusLabel(turn.status), palette.muted
				switch turn.status {
				case "failed":
					ink = palette.dangerFg
				case "requires_action":
					status, ink = locales.AgentTaskApproval(), palette.modifiedFg
				case "running":
					ink = palette.accent
				}
				ui.Text(context, status).FontSize(metrics.textSmall).TextColor(ink).SingleLine().MinWidth(0)
			}
		})
		if open && turn.description != "" {
			ui.Text(context, turn.description).FontSize(metrics.textBody).LineHeight(1.45).TextColor(palette.text).
				MinWidth(0).Selectable().Padding(metrics.pad).Radius(metrics.radius).Background(palette.hover)
		}
		if len(turn.tools)+len(turn.messages) == 0 {
			label := locales.AgentSubagentWaiting()
			if complete || !turn.finishedAt.IsZero() {
				label = locales.AgentSubagentEmpty()
			}
			ui.Text(context, label).FontSize(metrics.textSmall).TextColor(palette.muted).MinWidth(0)
		}
		if open && showActivity {
			toolIndex := 0
			for index, message := range turn.messages {
				if message == nil || message == result || strings.TrimSpace(message.text) == "" {
					continue
				}
				for toolIndex < len(turn.tools) && !turn.tools[toolIndex].startedAt.After(message.startedAt) {
					a.subagentToolLine(context, turn.tools[toolIndex])
					toolIndex++
				}
				streaming := turn.finishedAt.IsZero() && index == len(turn.messages)-1 && toolIndex == len(turn.tools)
				ui.Column(context.Key(message)).FillWidth().MinWidth(0).Children(func() {
					a.agentMessageView(context, chat, message, streaming)
				})
			}
			for _, tool := range turn.tools[toolIndex:] {
				a.subagentToolLine(context, tool)
			}
		}
		if result != nil {
			ui.Column(context.Key(result)).FillWidth().MinWidth(0).Children(func() {
				a.agentMessageView(context, chat, result, false)
			})
		}
	})
}

func (a *app) subagentToolLine(context *ui.Context, tool *agentTool) {
	palette := a.pal
	metrics := palette.metricsOr()
	label, output := a.subagentToolLabel(tool), tool.outputText()
	ink := palette.muted
	if tool.status == "failed" {
		ink = palette.dangerFg
	}
	open := tool.expanded || !tool.expansionSet && tool.status == "failed"
	ui.Column(context.Key(tool)).FillWidth().MinWidth(0).Gap(metrics.gap).Children(func() {
		var row ui.Element
		if output != "" {
			row = ui.ButtonBase(context.Key("toggle")).Expanded(open).Cursor(ui.CursorPointer).Radius(metrics.radius)
			if row.Hovered() || row.FocusVisible() {
				row.Background(palette.hover)
			}
			if row.Clicked() {
				open = !open
				tool.expanded, tool.expansionSet = open, true
				a.invalidate()
			}
		} else {
			row = ui.Row(context.Key("tool"))
		}
		row.FillWidth().MinWidth(0).Gap(metrics.gap).AlignItems(ui.Center).MinHeight(metrics.control).
			Label(label).Description(agentStatusLabel(tool.status)).Children(func() {
			icon := iconToolbox
			if output != "" {
				icon = iconChevronRight
				if open {
					icon = iconChevronDown
				}
			}
			ui.Icon(context, icon).FontSize(12).TextColor(ink).Shrink(0)
			ui.Text(context, label).FontSize(metrics.textSmall).TextColor(palette.text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0).Tooltip(tool.title)
			ui.Text(context, agentStatusLabel(tool.status)).FontSize(metrics.textSmall).TextColor(ink).SingleLine().Shrink(0)
		})
		if open && output != "" {
			a.agentToolCodeBlock(context, palette, "output", locales.AgentToolOutput(), output, "", 160, nil)
		}
	})
}

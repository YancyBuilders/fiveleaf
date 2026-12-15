package main

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"fiveleaf/internal/linediff"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

func (chat *agentChat) turnChanges() []agentChange {
	var tools []*agentTool
	for _, tool := range chat.tools {
		if tool != nil && tool.turn == chat.turn && len(tool.changes) > 0 {
			tools = append(tools, tool)
		}
	}
	return changesFromTools(tools)
}

func changesFromTools(tools []*agentTool) []agentChange {
	var changes []agentChange
	latest := make(map[string]int)
	for _, tool := range tools {
		if tool.status != "completed" || tool.kind == "read" {
			continue
		}
		for _, change := range tool.changes {
			if change.path == "" || change.path == "/dev/null" || change.existed && change.oldText == change.newText {
				continue
			}
			if index, found := latest[change.path]; found && changes[index].newText == change.oldText {
				changes[index].newText = change.newText
				continue
			}
			latest[change.path] = len(changes)
			changes = append(changes, change)
		}
	}
	return slices.DeleteFunc(changes, func(change agentChange) bool {
		return change.existed && change.oldText == change.newText
	})
}

func (workspace *app) chatTurnChanges(context *ui.Context, chat *agentChat) {
	workspace.turnChangeCard(context, chat, nil, chat.turnChanges())
}

func (workspace *app) turnChangeCard(context *ui.Context, chat *agentChat, first *agentTool, changes []agentChange) {
	if len(changes) == 0 {
		return
	}
	palette := workspace.pal
	var key any = "turn-stats"
	if first != nil {
		key = &first.changes
	}
	card := ui.Column(context.Key(key)).FillWidth().MinWidth(0)
	if first != nil {
		card.Border(1, palette.border).Radius(10).Padding(4)
	}
	card.Children(func() {
		type lineCounts struct{ added, removed int }
		type turnStats struct {
			changes []agentChange
			files   []lineCounts
			paths   int
			lineCounts
		}
		stats := ui.Local(card, "totals", func() turnStats { return turnStats{} })
		if !slices.Equal(stats.changes, changes) {
			*stats = turnStats{changes: changes, files: make([]lineCounts, len(changes))}
			paths := make(map[string]bool)
			for index, change := range changes {
				paths[change.path] = true
				for _, hunk := range linediff.Hunks(splitLines(change.oldText, change.existed), splitLines(change.newText, true)) {
					stats.files[index].added += hunk.BLen
					stats.files[index].removed += hunk.ALen
				}
				stats.added += stats.files[index].added
				stats.removed += stats.files[index].removed
			}
			stats.paths = len(paths)
		}
		counts := func(lines lineCounts) {
			ui.Text(context, "+"+strconv.Itoa(lines.added)).FontSize(13).FontWeight(600).TextColor(palette.addedFg).Shrink(0)
			ui.Text(context, "−"+strconv.Itoa(lines.removed)).FontSize(13).FontWeight(600).TextColor(palette.removedFg).Shrink(0)
		}
		label := locales.AgentTurnChanges()
		if first != nil {
			label = locales.CardFilesChanged(stats.paths)
		}
		header := workspace.chatDetailRow(context.Key("summary"), label)
		expanded := ui.Local(header, "expanded", func() bool { return first == nil })
		if header.Clicked() {
			*expanded = !*expanded
		}
		header.Children(func() {
			ui.Text(context, label).FontSize(13).FontWeight(600).TextColor(palette.text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			counts(stats.lineCounts)
			arrow := iconChevronRight
			if *expanded {
				arrow = iconChevronDown
			}
			ui.Icon(context, arrow).FontSize(13).TextColor(palette.muted).Shrink(0)
		})
		if !*expanded {
			return
		}
		for index, change := range changes {
			label := workspace.relPath(change.path)
			row := workspace.chatDetailRow(context.Key(index), locales.AgentReviewChange()+": "+label).Tooltip(label)
			row.Children(func() {
				ui.Icon(context, iconFileCode).FontSize(14).TextColor(palette.muted).Shrink(0)
				ui.Text(context, label).FontSize(14).TextColor(palette.text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
				counts(stats.files[index])
				ui.Icon(context, iconChevronRight).FontSize(13).TextColor(palette.muted).Shrink(0)
			})
			if row.Clicked() {
				workspace.postChatAction(chat, func() { workspace.reviewAgentChange(change) })
			}
		}
	})
}

func (chat *agentChat) suggestedFollowUp() string {
	for index := len(chat.tools) - 1; index >= 0; index-- {
		tool := chat.tools[index]
		if tool == nil || tool.turn != chat.turn {
			continue
		}
		if tool.status == "failed" {
			return locales.AgentSuggestFailure()
		}
		if tool.status == "completed" && len(tool.changes) > 0 && tool.kind != "read" {
			return locales.AgentSuggestReview(filepath.Base(tool.changes[0].path))
		}
	}
	return locales.AgentSuggestCheck()
}

func (workspace *app) agentRecommendation(context *ui.Context, chat *agentChat, last *agentMessage) {
	if chat.requestInFlight() || chat.lastTask != agentTaskCompleted || chat.err != "" || chat.queued != nil ||
		last == nil || last.role != "assistant" || last.historical || strings.TrimSpace(last.text) == "" || chat.draft != "" || chat.hasDraft() {
		return
	}
	palette := workspace.pal
	metrics := palette.metricsOr()
	prompt := chat.suggestedFollowUp()
	button := ui.ButtonBase(context.Key("agent-recommendation")).AlignSelf(ui.Start).MaxWidthPercent(100).MinWidth(0).
		Label(prompt).Tooltip(prompt).Padding(metrics.pad, metrics.inset).Gap(metrics.pad).AlignItems(ui.Center).
		Radius(metrics.radiusCard).Border(1, palette.border).Cursor(ui.CursorPointer).Transition(hoverFade)
	if button.Hovered() || button.FocusVisible() {
		button.Background(palette.hover)
	}
	button.Children(func() {
		ui.Icon(context, iconSparkles).FontSize(14).TextColor(palette.muted).Shrink(0)
		ui.Text(context, prompt).FontSize(metrics.textBody).TextColor(palette.text).SingleLine().Ellipsis("…").Shrink(1).MinWidth(0)
		ui.Icon(context, iconArrowRight).FontSize(14).TextColor(palette.muted).Shrink(0)
	})
	if button.Clicked() {
		workspace.postChatAction(chat, func() {
			if !chat.requestInFlight() && chat.draft == "" && !chat.hasDraft() {
				chat.draft, chat.focusNext = prompt, true
			}
		})
	}
}

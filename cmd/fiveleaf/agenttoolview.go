package main

import (
	"bytes"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"fiveleaf/internal/linediff"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

func agentToolExpanded(tool *agentTool, grouped, live bool) bool {
	if tool.expansionSet {
		return tool.expanded
	}
	if tool.status == "failed" {
		return true
	}
	return !grouped && live && (tool.status == "in_progress" || tool.status == "running")
}

func agentToolKindLabel(tool *agentTool) string {
	if tool == nil {
		return "Tool"
	}
	title := strings.ToLower(strings.TrimSpace(tool.title))
	kind := strings.ToLower(strings.TrimSpace(tool.kind))
	if kind == "mcp" || strings.Contains(title, "mcp") ||
		len(tool.rawInput) > 0 && strings.Contains(string(tool.rawInput), `"server"`) {
		return "MCP"
	}
	switch kind {
	case "execute", "terminal":
		return "Bash"
	case "read":
		return "Read"
	case "edit", "delete", "move":
		return "Edit"
	case "search":
		return "Search"
	case "fetch":
		return "Fetch"
	case "think":
		return "Think"
	}
	for _, prefix := range []struct{ name, label string }{
		{"bash", "Bash"}, {"shell", "Bash"}, {"read", "Read"}, {"edit", "Edit"}, {"search", "Search"},
	} {
		if strings.HasPrefix(title, prefix.name) {
			return prefix.label
		}
	}
	if kind != "" {
		return strings.ToUpper(kind[:1]) + kind[1:]
	}
	return "Tool"
}

func agentToolIcon(tool *agentTool) *ui.SVG {
	if agentToolKindLabel(tool) == "MCP" {
		return iconPlug
	}
	kind := ""
	if tool != nil {
		kind = strings.ToLower(strings.TrimSpace(tool.kind))
	}
	switch kind {
	case "read":
		return iconFileText
	case "search":
		return iconSearch
	case "execute", "terminal":
		return iconTerminal
	case "edit", "delete", "move":
		return iconPencil
	default:
		return iconFileCode
	}
}

func agentToolElapsed(tool *agentTool) string {
	if tool == nil || tool.startedAt.IsZero() {
		return ""
	}
	end := tool.finishedAt
	if end.IsZero() {
		end = time.Now()
	}
	elapsed := end.Sub(tool.startedAt)
	if elapsed < 0 {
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

func agentToolTargetLabel(target, kind string) string {
	switch kind {
	case "command":
		target = strings.Join(strings.Fields(target), " ")
	case "path":
		if !strings.Contains(target, "\n") {
			target = filepath.Base(target)
		}
	}
	if len(target) > 160 {
		target = target[:96] + "…"
	}
	return target
}

func agentToolPreview(output string) string {
	lines := strings.Split(strings.TrimRight(output, "\n"), "\n")
	start := max(0, len(lines)-2)
	for _, line := range lines[start:] {
		if strings.TrimSpace(line) != "" {
			start = max(0, min(start, len(lines)-2))
			break
		}
	}
	var tail []string
	for _, line := range lines[start:] {
		if strings.TrimSpace(line) != "" {
			tail = append(tail, strings.TrimRight(line, " \t"))
		}
	}
	preview := strings.Join(tail, "\n")
	if len(preview) > 320 {
		preview = preview[len(preview)-320:]
	}
	return preview
}

func agentToolChangeCounts(changes []agentChange) (added, removed int) {
	for _, change := range changes {
		oldLines := strings.Count(strings.TrimSuffix(change.oldText, "\n"), "\n") + 1
		newLines := strings.Count(strings.TrimSuffix(change.newText, "\n"), "\n") + 1
		if strings.TrimSpace(change.oldText) == "" {
			oldLines = 0
		}
		if strings.TrimSpace(change.newText) == "" {
			newLines = 0
		}
		switch {
		case newLines > oldLines:
			added += newLines - oldLines
		case oldLines > newLines:
			removed += oldLines - newLines
		default:
			added += newLines
			removed += oldLines
		}
	}
	return added, removed
}

func toolTargetTooltip(title string, tool *agentTool, output string) string {
	parts := []string{title}
	if tool.target != "" && tool.target != agentToolTargetLabel(tool.target, tool.targetKind) {
		parts = append(parts, tool.target)
	}
	if output != "" {
		parts = append(parts, agentToolPreview(output))
	}
	return strings.Join(parts, "\n")
}

type agentToolRunDisclosure struct {
	open, chosen bool
}

func agentToolRunStatus(tools []*agentTool) (status string, open bool) {
	for _, tool := range tools {
		open = open || tool.expansionSet && tool.expanded || len(tool.changes) > 0
		switch tool.status {
		case "failed":
			return "failed", true
		case "in_progress", "running":
			status = "in_progress"
			open = true
		case "", "pending":
			if status == "" {
				status = "pending"
			}
		}
	}
	return status, open || status != ""
}

func (a *app) agentToolRun(c *ui.Context, tools []*agentTool, p *palette, liveTail, reading bool) {
	if len(tools) == 0 {
		return
	}
	metrics := p.metricsOr()
	group := ui.Column(c.Key(tools[0])).FillWidth().MinWidth(0).Gap(metrics.gap + 2)
	group.Children(func() {
		// Tern groups every run of two or more calls; a single call stays a
		// plain card so its own progress lines read in place.
		grouped := len(tools) >= 2
		open := true
		if grouped {
			status, wanted := agentToolRunStatus(tools)
			disclosure := &tools[0].runDisclosure
			if disclosure.chosen {
				open = disclosure.open
			} else {
				open = wanted || liveTail || reading || group.FocusWithin() || disclosure.open
				disclosure.open = open
			}
			if agentToolRunHeader(c, p, len(tools), status, open).Clicked() {
				disclosure.open, disclosure.chosen = !open, true
				a.invalidate()
			}
			if !open {
				return
			}
		}
		items := ui.Column(c.Key("entries")).FillWidth().MinWidth(0).Gap(metrics.gap)
		if grouped {
			items.BorderWidth(0, 0, 0, 1).BorderColor(p.border).Padding(metrics.gap, 0, 0, metrics.inset)
		}
		items.Children(func() {
			for _, tool := range tools {
				a.agentToolView(c, tool, p, grouped, liveTail && len(tools) == 1)
			}
		})
	})
}

func agentToolRunHeader(c *ui.Context, p *palette, tools int, status string, open bool) ui.Element {
	metrics := p.metricsOr()
	label, count := locales.AgentToolCalls(), locales.AgentToolCallsCount(tools)
	state, ink := "", p.muted
	if status != "" && !open {
		state = agentStatusLabel(status)
		if status == "failed" {
			ink = p.dangerFg
		}
	}
	button := ui.ButtonBase(c.Key("toggle")).AlignSelf(ui.Start).MaxWidthPercent(100).MinWidth(0).MinHeight(metrics.control).
		Label(label).Description(count).Expanded(open).Cursor(ui.CursorPointer).AlignItems(ui.Center).
		Gap(metrics.gap).Padding(metrics.gap).Radius(metrics.radius).Transition(hoverFade)
	if button.Hovered() {
		button.Background(p.hover)
	}
	button.Children(func() {
		ui.Icon(c, iconToolbox).FontSize(metrics.textBody).TextColor(p.muted).Shrink(0)
		ui.Text(c, label).FontSize(metrics.textSmall).FontWeight(metrics.weightMedium).TextColor(p.text).
			SingleLine().MinWidth(0).Shrink(1)
		if state != "" {
			ui.Text(c, state).FontSize(metrics.textSmall).TextColor(ink).SingleLine().MinWidth(0).Shrink(1)
		}
		ui.Text(c, count).FontSize(metrics.textSmall).TextColor(p.muted).FontFeatures("tnum").SingleLine().MinWidth(0).Shrink(1)
		chevron := iconChevronRight
		if open {
			chevron = iconChevronDown
		}
		ui.Icon(c, chevron).FontSize(metrics.textSmall).TextColor(p.muted).Shrink(0)
	})
	return button
}

func (a *app) agentToolView(c *ui.Context, tool *agentTool, p *palette, grouped, live bool) {
	if tool == nil {
		return
	}
	metrics := p.metricsOr()
	title := tool.title
	if title == "" {
		title = locales.AgentTools()
	}
	output := tool.outputText()
	open := agentToolExpanded(tool, grouped, live)
	statusInk := p.muted
	barInk := p.faint
	switch tool.status {
	case "failed":
		statusInk, barInk = p.dangerFg, p.dangerFg
	case "in_progress", "running":
		statusInk, barInk = p.accent, p.accent
	case "completed":
		barInk = p.addedFg
	}
	target := ""
	if tool.target != "" && tool.target != title &&
		!(tool.targetKind == "path" && filepath.Base(strings.SplitN(tool.target, ":", 2)[0]) == title) {
		target = agentToolTargetLabel(tool.target, tool.targetKind)
	}
	pathOnly := target == "" && tool.targetKind == "path"
	if pathOnly && len(tool.changes) == 1 {
		target = filepath.Base(tool.changes[0].path)
	}
	kindLabel := agentToolKindLabel(tool)
	summary := title
	if strings.EqualFold(strings.TrimSpace(summary), kindLabel) ||
		strings.HasPrefix(strings.ToLower(strings.TrimSpace(summary)), strings.ToLower(kindLabel)+" ") {
		summary = ""
	}
	if target != "" && target != summary {
		if summary == "" {
			summary = target
		} else {
			summary += " " + target
		}
	}
	container := ui.Column(c.Key(tool)).FillWidth().MinWidth(0)
	container.Children(func() {
		card := ui.Column(c.Key("tool-card")).FillWidth().MinWidth(0).Gap(0).
			Radius(metrics.radiusCard).Background(p.surface).Border(1, barInk.Alpha(0.35)).Clip()
		card.Children(func() {
			row := ui.ButtonBase(c.Key("toggle")).FillWidth().MinWidth(0).Padding(metrics.gap+2, metrics.pad).
				Radius(metrics.radius).AlignItems(ui.Center).Label(strings.TrimSpace(kindLabel + " " + summary)).Tooltip(toolTargetTooltip(title, tool, output)).
				Expanded(open)
			if row.Hovered() || row.FocusVisible() {
				row.Background(p.hover)
			}
			if row.Clicked() {
				tool.expanded, tool.expansionSet = !open, true
				a.invalidate()
			}
			row.Children(func() {
				ui.Icon(c.Key("tool-icon"), agentToolIcon(tool)).FontSize(13).TextColor(statusInk).Shrink(0).
					Margin(0, metrics.gap/2, 0, 0)
				ui.Text(c.Key("kind"), kindLabel).FontSize(metrics.textBody).FontWeight(metrics.weightMedium).
					TextColor(p.text).SingleLine().Shrink(0).Width(48).Margin(0, metrics.gap/2, 0, 0)
				line := ui.Row(c.Key("line")).Grow(1).MinWidth(0).Gap(metrics.pad).AlignItems(ui.Center)
				line.Children(func() {
					if tool.subagent != nil {
						ui.Text(c.Key("subagent"), agentSubagentLabel(tool.subagent)).FontSize(metrics.textSmall).
							TextColor(p.muted).SingleLine().Shrink(0)
					}
					if summary != "" {
						ui.Text(c.Key("title"), summary).Font(a.settings.FontFamily).FontSize(metrics.textSmall).
							TextColor(p.muted).SingleLine().Grow(1).MinWidth(0).Ellipsis("…").Tooltip(toolTargetTooltip(title, tool, output)).
							Margin(0, metrics.gap/2, 0, 0)
					}
				})
				ui.Spacer(c).Grow(1).MinWidth(0)
				meta := ui.Row(c.Key("meta")).Shrink(0).Gap(metrics.gap).AlignItems(ui.Center)
				meta.Children(func() {
					if len(tool.changes) > 0 {
						added, removed := agentToolChangeCounts(tool.changes)
						ui.Row(c.Key("change-counts")).Shrink(0).Gap(4).AlignItems(ui.Center).Children(func() {
							ui.Text(c.Key("added"), "+"+strconv.Itoa(added)).FontSize(metrics.textSmall).
								FontFeatures("tnum").TextColor(p.addedFg).Shrink(0)
							ui.Text(c.Key("removed"), "-"+strconv.Itoa(removed)).FontSize(metrics.textSmall).
								FontFeatures("tnum").TextColor(p.removedFg).Shrink(0)
						})
					}
					if elapsed := agentToolElapsed(tool); elapsed != "" {
						ui.Text(c, elapsed).FontSize(metrics.textSmall).FontFeatures("tnum").TextColor(p.muted).Shrink(0)
					}
					ui.Row(c.Key("status")).Shrink(0).Gap(3).AlignItems(ui.Center).Children(func() {
						ui.Text(c, agentStatusLabel(tool.status)).FontSize(metrics.textSmall).TextColor(statusInk).
							SingleLine().Shrink(0)
					})
				})
				if output != "" {
					label := locales.AgentCopyToolOutput() + ": " + title
					copy := ui.ButtonBase(c.Key("copy")).Size(22, 22).Radius(4).Shrink(0).
						Justify(ui.Center).AlignItems(ui.Center).Label(label).Tooltip(locales.AgentCopyToolOutput())
					if copy.Hovered() || copy.FocusVisible() {
						copy.Background(p.hover)
					}
					copy.Children(func() { ui.Icon(c, iconCopy).FontSize(12).TextColor(p.muted) })
					if copy.Clicked() {
						c.WriteClipboard(output)
					}
				}
				chevron := iconChevronRight
				if open {
					chevron = iconChevronDown
				}
				ui.Icon(c.Key("chevron"), chevron).FontSize(metrics.textSmall).TextColor(p.muted).Shrink(0)
			})
			if open {
				a.agentToolBody(c, tool, p, title, output, statusInk)
			}
			for i, change := range tool.changes {
				if i == 0 && pathOnly {
					continue
				}
				b := ui.ButtonBase(c.Key(i)).FillWidth().MinWidth(0).Padding(5, 6).Radius(4).Gap(5).AlignItems(ui.Center).
					Label(locales.AgentReviewChange() + ": " + a.relPath(change.path)).Tooltip(a.relPath(change.path))
				if b.Hovered() {
					b.Background(p.hover)
				}
				b.Children(func() {
					ui.Icon(c, iconFileCode).FontSize(12).TextColor(p.muted).Shrink(0)
					ui.Text(c, filepath.Base(change.path)).FontSize(12).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
					ui.Icon(c, iconArrowRight).FontSize(12).TextColor(p.muted).Shrink(0)
				})
				if b.Clicked() {
					a.post(func() { a.reviewAgentChange(change) })
				}
			}
		})
	})
}

func agentToolLanguage(text string) string {
	trimmed := strings.TrimSpace(text)
	switch {
	case strings.HasPrefix(trimmed, "$"), strings.HasPrefix(trimmed, "go "), strings.Contains(trimmed, "go test"):
		return "bash"
	case strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "["):
		return "json"
	case strings.Contains(text, "package ") || strings.Contains(text, "func "):
		return "go"
	default:
		return ""
	}
}

func (a *app) agentToolBody(c *ui.Context, tool *agentTool, p *palette, title, output string, statusInk ui.Color) {
	metrics := p.metricsOr()
	input := a.agentToolInputSummary(tool)
	ui.Column(c.Key("tool-body")).FillWidth().MinWidth(0).Gap(metrics.gap).Padding(metrics.gap+4, metrics.gap).
		Children(func() {
			if tool.note != "" {
				ui.Text(c, tool.note).FontSize(metrics.textSmall).TextColor(statusInk).Selectable()
			}
			if input != "" {
				text, _ := agentVisibleText(input, 8*1024)
				a.agentToolCodeBlock(c, p, "input", locales.AgentToolInput(), text, 96, p.text)
			}
			if output != "" {
				text, _ := agentVisibleText(output, 8*1024)
				a.agentToolCodeBlock(c, p, "output", title, text, 220, statusInk)
			}
			if len(tool.changes) > 0 && tool.kind != "read" {
				a.agentToolDiff(c, tool, p)
			}
			if input == "" && output == "" && tool.note == "" && len(tool.changes) == 0 {
				detail := locales.AgentToolNoDetails()
				switch tool.status {
				case "", "pending", "in_progress", "running":
					detail = locales.AgentToolWaitingDetails()
				}
				ui.Text(c, detail).FontSize(metrics.textSmall).TextColor(p.muted).MinWidth(0)
			}
		})
}

func (a *app) agentToolDiff(c *ui.Context, tool *agentTool, p *palette) {
	var body bytes.Buffer
	for _, change := range tool.changes {
		oldLines := strings.Split(strings.TrimSuffix(change.oldText, "\n"), "\n")
		newLines := strings.Split(strings.TrimSuffix(change.newText, "\n"), "\n")
		if change.oldText == "" {
			oldLines = nil
		}
		if change.newText == "" {
			newLines = nil
		}
		for _, hunk := range linediff.Hunks(oldLines, newLines) {
			for i := hunk.A; i < hunk.A+hunk.ALen; i++ {
				body.WriteString("- " + oldLines[i] + "\n")
			}
			for i := hunk.B; i < hunk.B+hunk.BLen; i++ {
				body.WriteString("+ " + newLines[i] + "\n")
			}
		}
	}
	if body.Len() == 0 {
		return
	}
	text, _ := agentVisibleText(body.String(), 8*1024)
	a.agentToolCodeBlock(c, p, "diff", locales.DiffChangesName(), text, 220, p.text)
}

func (a *app) agentToolCodeBlock(c *ui.Context, p *palette, key, title, text string, height float32, inks ...ui.Color) {
	metrics := p.metricsOr()
	ink := p.text
	if len(inks) > 0 {
		ink = inks[0]
	}
	block := ui.Column(c.Key(key)).FillWidth().MinWidth(0).Radius(metrics.radius).Clip().
		Background(p.editor).Border(1, p.border).Children(func() {
		body, clipped := agentVisibleText(text, 8*1024)
		_ = clipped
		ui.ScrollBoth(c.Key("lines")).FillWidth().MinWidth(0).MaxHeight(height).Padding(metrics.gap, metrics.inset).
			Label(locales.AgentTools() + ": " + title).Children(func() {
			ui.Text(c, body).Font(a.settings.FontFamily).FontSize(metrics.textSmall).
				TextColor(ink).NoWrap().Selectable()
		})
	})
	block.Label(locales.AgentTools() + ": " + title)
}

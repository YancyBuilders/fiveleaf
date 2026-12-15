package main

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"fiveleaf/internal/linediff"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

var pytestResult = regexp.MustCompile(`^([1-9][0-9]*) passed in [0-9]+(?:\.[0-9]+)?s$`)

func passedTests(tool *agentTool) int {
	if tool == nil || tool.status != "completed" || tool.targetKind != "command" {
		return 0
	}
	command := strings.Fields(tool.target)
	if len(command) == 0 {
		return 0
	}
	output := strings.TrimSpace(tool.outputText())
	switch filepath.Base(command[0]) {
	case "pytest":
		last := output[strings.LastIndexByte(output, '\n')+1:]
		if match := pytestResult.FindStringSubmatch(strings.Trim(last, "= ")); match != nil {
			if count, err := strconv.Atoi(match[1]); err == nil {
				return count
			}
		}
	case "go":
		if len(command) < 2 || command[1] != "test" || !strings.HasPrefix(output[strings.LastIndexByte(output, '\n')+1:], "ok \t") {
			return 0
		}
		passed := 0
		for line := range strings.SplitSeq(output, "\n") {
			if strings.HasPrefix(line, "--- PASS: Test") {
				passed++
			} else if strings.HasPrefix(line, "FAIL") || strings.HasPrefix(line, "--- FAIL:") {
				return 0
			}
		}
		return passed
	}
	return 0
}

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

func agentToolBadge(label string, pal *palette) (ui.Color, ui.Color) {
	tone := pal.accent
	switch label {
	case "Edit":
		tone = ui.RGB(204, 103, 12)
	case "Read", "Fetch":
		tone = pal.changed
	case "Bash":
		tone = pal.added
	case "Search":
		tone = pal.modified
	}
	fill := tone.Alpha(0.13).Over(pal.surface)
	return legible(tone, pal.dark, fill), fill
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
		prefix, _ := agentVisibleText(target, 96)
		target = prefix + "…"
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

type agentChangeSummary struct {
	added, removed int
	target, diff   string
	sections       []agentDiffSection
	numbers        []int
}

func agentLineRange(first, last int) string {
	if last <= first {
		return strconv.Itoa(first)
	}
	return strconv.Itoa(first) + "-" + strconv.Itoa(last)
}

func (tool *agentTool) summarizeChanges() *agentChangeSummary {
	if tool.changeSummary != nil {
		return tool.changeSummary
	}
	summary := &agentChangeSummary{}
	var files []string
	var diff strings.Builder
	appendLine := func(prefix, line string, number int) {
		if diff.Len()+len(prefix)+1 > 8*1024 {
			return
		}
		if diff.Len() > 0 {
			diff.WriteByte('\n')
		}
		diff.WriteString(prefix)
		summary.numbers = append(summary.numbers, number)
		text, _ := agentVisibleText(line, 8*1024-diff.Len())
		diff.WriteString(text)
	}
	for _, change := range tool.changes {
		before, after := splitLines(change.oldText, change.existed), splitLines(change.newText, true)
		startByte := diff.Len()
		var spans []string
		for _, hunk := range linediff.Hunks(before, after) {
			summary.added += hunk.BLen
			summary.removed += hunk.ALen
			start, count := hunk.B, hunk.BLen
			if count == 0 {
				start, count = hunk.A, hunk.ALen
			}
			if len(spans) < 3 {
				spans = append(spans, agentLineRange(start+1, start+count))
			} else if len(spans) == 3 {
				spans = append(spans, "…")
			}
			for offset, line := range before[hunk.A : hunk.A+hunk.ALen] {
				appendLine("- ", line, hunk.A+offset+1)
			}
			for offset, line := range after[hunk.B : hunk.B+hunk.BLen] {
				appendLine("+ ", line, hunk.B+offset+1)
			}
		}
		if diff.Len() > startByte {
			summary.sections = append(summary.sections, agentDiffSection{path: change.path, end: diff.Len()})
		}
		if change.path != "" && len(files) < 3 {
			name := filepath.Base(change.path)
			if len(spans) > 0 {
				name += ":" + strings.Join(spans, ",")
			}
			files = append(files, name)
		}
	}
	if len(tool.changes) > 3 {
		files = append(files, "…")
	}
	summary.target = strings.Join(files, " · ")
	summary.diff = diff.String()
	tool.changeSummary = summary
	return summary
}

func toolTargetTooltip(title string, heading agentToolHeading, output string) string {
	parts := []string{title}
	if heading.target != "" && heading.target != title {
		parts = append(parts, heading.target)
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

func (a *app) showAgentSteps(chat *agentChat, turn uint64) bool {
	switch a.settings.AgentStepCollapse {
	case "nextInput":
		return turn == chat.turn
	case "never":
		return true
	}
	return chat.busy && turn == chat.turn
}

func agentLookup(tool *agentTool) bool {
	return len(tool.changes) == 0 && (tool.kind == "read" || tool.kind == "search")
}

func (a *app) agentToolRun(c *ui.Context, chat *agentChat, tools []*agentTool, p *palette, liveTail, reading bool) {
	for len(tools) > 0 {
		lookup := agentLookup(tools[0])
		end := 1
		for end < len(tools) && agentLookup(tools[end]) == lookup && passedTests(tools[0]) == 0 && passedTests(tools[end]) == 0 {
			end++
		}
		if lookup {
			for _, tool := range tools[:end] {
				if tool.status != "completed" {
					lookup = false
					break
				}
			}
		}
		a.agentToolGroup(c, chat, tools[:end], p, liveTail && end == len(tools), reading, lookup)
		tools = tools[end:]
	}
}

func (a *app) agentToolGroup(c *ui.Context, chat *agentChat, tools []*agentTool, p *palette, liveTail, reading, lookup bool) {
	if len(tools) == 0 {
		return
	}
	metrics := p.metricsOr()
	group := ui.Column(c.Key(tools[0])).FillWidth().MinWidth(0).Gap(metrics.gap + 2)
	group.Children(func() {
		style := a.settings.AgentSteps
		show := a.showAgentSteps(chat, tools[0].turn)
		grouped := len(tools) >= 2 || style == "compact"
		open := true
		if grouped {
			status, wanted := agentToolRunStatus(tools)
			disclosure := &tools[0].runDisclosure
			if disclosure.chosen {
				open = disclosure.open
			} else {
				if reading && disclosure.open {
					disclosure.chosen = true
				}
				open = status == "failed" || disclosure.chosen || disclosure.open && group.FocusWithin() || style != "compact" && (wanted || !lookup && (liveTail || show))
				disclosure.open = open
			}
			if agentToolRunHeader(c, p, tools, status, open, lookup).Clicked() {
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
				a.agentToolView(c, tool, p, grouped, liveTail && len(tools) == 1, show)
			}
		})
	})
}

func agentToolRunHeader(c *ui.Context, p *palette, tools []*agentTool, status string, open, lookup bool) ui.Element {
	metrics := p.metricsOr()
	label, count := locales.AgentToolCalls(), locales.AgentToolCallsCount(len(tools))
	if lookup {
		reads := 0
		for _, tool := range tools {
			if tool.kind == "read" {
				reads++
			}
		}
		var parts []string
		if reads > 0 {
			parts = append(parts, locales.WorkspaceReads(reads))
		}
		if reads < len(tools) {
			parts = append(parts, locales.WorkspaceSearches(len(tools)-reads))
		}
		count = strings.Join(parts, " · ")
	}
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
		if lookup {
			ui.Text(c, "✓").FontSize(13).TextColor(p.addedFg).Shrink(0)
		} else {
			ui.Icon(c, iconToolbox).FontSize(metrics.textBody).TextColor(p.muted).Shrink(0)
			ui.Text(c, label).FontSize(metrics.textSmall).FontWeight(metrics.weightMedium).TextColor(p.text).
				SingleLine().MinWidth(0).Shrink(1)
		}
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

func (a *app) agentToolView(c *ui.Context, tool *agentTool, p *palette, grouped, live, show bool) {
	a.agentToolCard(c, tool, p, grouped, live, show, false)
}

func (a *app) agentToolCard(c *ui.Context, tool *agentTool, p *palette, grouped, live, show, trace bool) {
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
	if !tool.expansionSet && tool.status != "failed" {
		switch a.settings.AgentSteps {
		case "compact":
			open = false
		case "detailed":
			open = show && (len(tool.changes) > 0 || tool.status == "running" || tool.status == "in_progress")
		case "verbose":
			open = show
		default:
			open = open || show && a.settings.AgentStepCollapse != "" && !grouped
		}
	}
	statusInk := p.muted
	border := p.border
	switch tool.status {
	case "failed":
		statusInk, border = p.dangerFg, p.dangerFg.Alpha(0.45)
	case "in_progress", "running":
		statusInk, border = p.accent, p.accent.Alpha(0.45)
	}
	kindLabel := agentToolKindLabel(tool)
	badgeInk, badgeFill := agentToolBadge(kindLabel, p)
	heading := a.toolHeading(tool, kindLabel, title)
	tooltip := toolTargetTooltip(title, heading, output)
	container := ui.Column(c.Key(tool)).FillWidth().MinWidth(0)
	expanded, chosen := &tool.expanded, &tool.expansionSet
	if trace {
		disclosure := ui.Local(container, "trace-disclosure", func() agentToolRunDisclosure { return agentToolRunDisclosure{} })
		expanded, chosen = &disclosure.open, &disclosure.chosen
		open = kindLabel == "Bash" || len(tool.changes) > 0 || tool.status == "failed"
		if *chosen {
			open = *expanded
		}
	}
	container.Children(func() {
		if count := passedTests(tool); !trace && !open && count > 0 && len(tool.changes) == 0 && tool.note == "" {
			label := locales.WorkspacePassed(count)
			button := ui.ButtonBase(c.Key("test-result")).Label(label).Tooltip(tooltip).AlignSelf(ui.Start).MaxWidthPercent(100).AlignItems(ui.Center).Gap(10).Padding(7, 4).Radius(8).Cursor(ui.CursorPointer)
			if button.Hovered() || button.FocusVisible() {
				button.Background(p.hover)
			}
			button.Children(func() {
				ui.Box(c).Size(13, 13).Radius(7).Background(p.addedFg).Shrink(0)
				ui.Text(c, label).FontSize(14).FontWeight(600).TextColor(p.text).SingleLine().MinWidth(0)
				if elapsed := agentToolElapsed(tool); elapsed != "" {
					ui.Text(c, "·  "+elapsed).FontSize(13).TextColor(p.muted).SingleLine()
				}
				ui.Icon(c, iconChevronRight).FontSize(12).TextColor(p.muted)
			})
			if button.Clicked() {
				tool.expanded, tool.expansionSet = true, true
				a.invalidate()
			}
			return
		}
		card := ui.Column(c.Key("tool-card")).FillWidth().MinWidth(0).Gap(0).
			Radius(12).Background(p.surface).Border(1, border).Clip()
		if !open && tool.status == "completed" && (kindLabel == "Read" || kindLabel == "Search") {
			card.Background(ui.Transparent).BorderColor(ui.Transparent)
		}
		card.Children(func() {
			row := ui.ButtonBase(c.Key("toggle")).FillWidth().MinWidth(0).MinHeight(46).Padding(metrics.pad, metrics.pad+6).
				Radius(metrics.radius).AlignItems(ui.Center).Label(strings.TrimSpace(kindLabel + " " + heading.summary)).Tooltip(tooltip).
				Expanded(open)
			if row.Hovered() || row.FocusVisible() {
				row.Background(p.hover)
			}
			if row.Clicked() {
				*expanded, *chosen = !open, true
				a.invalidate()
			}
			row.Children(func() {
				ui.Text(c.Key("kind"), kindLabel).FontSize(metrics.textBody).FontWeight(metrics.weightMedium).
					TextColor(badgeInk).Background(badgeFill).Radius(metrics.radius-1).Padding(2, metrics.pad+1).
					SingleLine().Shrink(0).Margin(0, metrics.pad+2, 0, 0)
				line := ui.Row(c.Key("line")).Grow(1).MinWidth(0).Gap(metrics.pad).AlignItems(ui.Center)
				line.Children(func() {
					if heading.summary != "" {
						ui.Text(c.Key("title"), heading.summary).Font(a.settings.FontFamily).FontSize(max(14, metrics.textBody)).
							TextColor(p.text).SingleLine().Grow(1).MinWidth(0).Ellipsis("…").Tooltip(tooltip).
							Margin(0, metrics.gap/2, 0, 0)
					}
				})
				meta := ui.Row(c.Key("meta")).MinWidth(0).Shrink(1).Gap(metrics.pad + 2).AlignItems(ui.Center).Clip()
				meta.Children(func() {
					if len(tool.changes) > 0 {
						summary := tool.summarizeChanges()
						ui.Row(c.Key("change-counts")).Shrink(0).Gap(metrics.pad + 2).AlignItems(ui.Center).Children(func() {
							ui.Text(c.Key("added"), "+"+strconv.Itoa(summary.added)).FontSize(metrics.textBody).FontWeight(metrics.weightMedium).
								FontFeatures("tnum").TextColor(p.addedFg).Shrink(0)
							ui.Text(c.Key("removed"), "-"+strconv.Itoa(summary.removed)).FontSize(metrics.textBody).FontWeight(metrics.weightMedium).
								FontFeatures("tnum").TextColor(p.removedFg).Shrink(0)
						})
					}
					if tool.status == "completed" && len(tool.changes) > 0 {
						return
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
				ui.Icon(c.Key("chevron"), chevron).FontSize(metrics.textBody).TextColor(p.muted).Shrink(0).Margin(0, 0, 0, metrics.gap)
			})
			if open {
				a.agentToolBody(c, tool, p, title, output, heading, statusInk)
			}
			for i, change := range tool.changes {
				b := ui.ButtonBase(c.Key(i)).FillWidth().MinWidth(0).MinHeight(39).Cursor(ui.CursorPointer).Padding(metrics.pad, 14).Radius(metrics.radius).Gap(metrics.pad).AlignItems(ui.Center).
					Label(locales.AgentReviewChange() + ": " + a.relPath(change.path)).Tooltip(a.relPath(change.path))
				if b.Hovered() || b.FocusVisible() {
					b.Background(p.hover)
				}
				b.Children(func() {
					label := locales.WorkspaceInspect()
					if len(tool.changes) > 1 {
						label = filepath.Base(change.path) + " · " + label
					}
					ui.Icon(c, iconFileCode).FontSize(14).TextColor(p.accent).Shrink(0)
					ui.Text(c, label).FontSize(13).FontWeight(metrics.weightMedium).TextColor(p.accent).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
					if tool.status == "completed" {
						state := agentStatusLabel(tool.status)
						if tool.editorWrite {
							state = locales.WorkspaceWritten()
						}
						ui.Text(c, state).FontSize(12).TextColor(p.muted).SingleLine().Tooltip(agentToolElapsed(tool))
					}
				})
				if b.Clicked() {
					a.post(func() { a.reviewAgentChange(change) })
				}
			}
		})
	})
}

func (a *app) agentToolBody(c *ui.Context, tool *agentTool, p *palette, title, output string, heading agentToolHeading, statusInk ui.Color) {
	metrics := p.metricsOr()
	input := a.toolInputs(tool, heading)
	bottom := metrics.gap
	if len(tool.changes) > 0 {
		bottom = 1
	}
	body := ui.Column(c.Key("tool-body")).FillWidth().MinWidth(0).Gap(metrics.gap).Padding(0, metrics.pad+1, bottom, metrics.pad+1)
	if len(tool.changes) > 0 && input == "" && output == "" && tool.note == "" {
		body.Padding(0)
	}
	body.Children(func() {
		if tool.note != "" {
			ui.Text(c, tool.note).FontSize(metrics.textSmall).TextColor(statusInk).Selectable()
		}
		if input != "" {
			path := ""
			if heading.kind == "command" && strings.HasPrefix(input, heading.target) {
				path = "command.sh"
			}
			a.agentToolCodeBlock(c, p, "input", locales.AgentToolInput(), input, path, 96, nil)
		}
		if output != "" {
			visible := strings.TrimSuffix(strings.TrimSuffix(output, "\n"), "\r")
			path := ""
			if tool.kind == "read" && heading.kind == "path" && tool.status == "completed" {
				path = heading.target
			}
			a.agentToolCodeBlock(c, p, "output", title, visible, path, 220, nil)
		}
		if len(tool.changes) > 0 && tool.kind != "read" {
			if summary := tool.summarizeChanges(); summary.diff != "" {
				a.agentToolCodeBlock(c, p, "diff", locales.DiffChangesName(), summary.diff, "", 220, summary)
			}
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

package main

import (
	"strconv"

	"fiveleaf/internal/acp"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
	uiicons "github.com/smallnest/uix/components/lucide"
)

func agentContextCompactionFraction(snapshot agentContextSnapshot) (float32, bool) {
	if !snapshot.known || !snapshot.compactionKnown || !snapshot.compactionEnabled || snapshot.size <= 0 {
		return 0, false
	}
	return float32(float64(max(0, min(snapshot.compactAt, snapshot.size))) / float64(snapshot.size)), true
}

func agentContextCompactionStatusLabel(status agentCompactionStatus) string {
	switch status {
	case agentCompactionManaged:
		return locales.AgentContextCompactionManaged()
	case agentCompactionRunning:
		return locales.AgentContextCompactionRunning()
	case agentCompactionCompleted:
		return locales.AgentContextCompactionCompleted()
	case agentCompactionFailed:
		return locales.AgentContextCompactionFailed()
	}
	return ""
}

func agentContextCategoryLabel(kind string) string {
	switch kind {
	case "system":
		return locales.AgentContextSystemPrompt()
	case "instructions":
		return locales.AgentContextInstructions()
	case "skills":
		return locales.AgentContextSkills()
	case "builtin_tools":
		return locales.AgentContextBuiltinTools()
	case "custom_tools":
		return locales.AgentContextCustomTools()
	case "schemas":
		return locales.AgentContextSchemas()
	case "messages":
		return locales.AgentContextMessagesTotal()
	case "user":
		return locales.AgentContextUserMessages()
	case "assistant":
		return locales.AgentContextAssistantMessages()
	case "thinking":
		return locales.AgentContextThinking()
	case "tool_calls":
		return locales.AgentContextToolCalls()
	case "tool_output":
		return locales.AgentContextToolOutput()
	default:
		return locales.AgentContextUnattributed()
	}
}

func agentContextCategoryColor(p *palette, kind string) ui.Color {
	switch kind {
	case "system", "user":
		return p.accent
	case "skills":
		return p.addedFg
	case "builtin_tools", "tool_calls", "schemas":
		return p.modifiedFg
	case "custom_tools", "thinking", "messages":
		return legible(p.ansi[5], p.dark, p.surface)
	case "assistant":
		return p.text
	case "instructions", "tool_output":
		return p.muted
	default:
		return p.faint
	}
}

func agentContextCategoryRows(snapshot agentContextSnapshot) []agentContextCategory {
	var rows []agentContextCategory
	for _, category := range snapshot.categories {
		if category.known && category.tokens > 0 {
			rows = append(rows, category)
		}
	}
	return rows
}

func agentCategoryIcon(kind string) *ui.SVG {
	switch kind {
	case "system":
		return uiicons.Cpu()
	case "instructions":
		return uiicons.FileText()
	case "skills":
		return uiicons.Sparkles()
	case "schemas", "builtin_tools":
		return uiicons.Wrench()
	case "custom_tools":
		return uiicons.Puzzle()
	case "user":
		return uiicons.User()
	case "assistant":
		return uiicons.Bot()
	case "messages":
		return uiicons.Layers()
	case "thinking":
		return uiicons.Brain()
	case "tool_calls":
		return uiicons.Command()
	case "tool_output":
		return uiicons.Terminal()
	default:
		return uiicons.Ellipsis()
	}
}

func agentContextPart(tokens, size int) string {
	return agentContextTokenCount(tokens) + " · " + agentContextDetailedPercentage(tokens, size) + "%"
}

func agentContextTokenCount(tokens int) string {
	digits := strconv.Itoa(tokens)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	return digits
}

func agentContextDetailedPercentage(tokens, size int) string {
	return agentContextPercentage(acp.UsageState{Used: tokens, Size: size})
}

func (a *app) agentContextPopup(c *ui.Context, s *agentChat, snapshot agentContextSnapshot) {
	if !s.contextDetailsOpen {
		return
	}
	p, m := a.pal, a.pal.metricsOr()
	windowWidth, windowHeight := c.Size()
	width := min(float32(680), max(0, windowWidth-2*m.inset))
	height := max(0, windowHeight-2*m.inset)
	headerHeight, footerHeight := m.control+2*m.inset, m.control+2*m.pad
	ui.DialogBase(c.Key("agent-context-details").Key(s), &s.contextDetailsOpen, func(backdrop, panel ui.Element) {
		if panel.Shortcut(0, ui.KeyEscape) {
			s.contextDetailsOpen = false
		}
		backdrop.Background(ui.RGBA(0, 0, 0, 0.28))
		a.floating(c, panel.Column().Width(width).MaxHeight(height).Radius(m.radiusCard+m.pad), true).
			Label(locales.AgentContextDetails()).Clip()
		panel.Children(func() {
			ui.Row(c.Key("title")).FillWidth().MinWidth(0).MinHeight(headerHeight).Shrink(0).Padding(m.inset, 2*m.inset).Gap(m.gap).
				AlignItems(ui.Center).Children(func() {
				ui.Icon(c, uiicons.ChartPie()).FontSize(m.textTitle + m.gap).TextColor(p.accent).Shrink(0)
				ui.Text(c, locales.AgentContext()).FontSize(m.textTitle + m.gap/2).FontWeight(m.weightMedium).TextColor(p.text).Shrink(0)
				if snapshot.model != "" {
					ui.Text(c, "· "+snapshot.model).FontSize(m.textTitle + m.gap/2).TextColor(p.muted).SingleLine().Grow(1).MinWidth(0).Tooltip(snapshot.model)
				}
			})
			ui.Box(c).FillWidth().Height(1).Shrink(0).Background(p.border)
			ui.Scroll(c.Key("context-breakdown")).FillWidth().MinWidth(0).MinHeight(0).
				MaxHeight(max(0, height-headerHeight-footerHeight-2)).Padding(m.inset, 2*m.inset).Gap(m.inset).Children(func() {
				a.agentContextInsights(c, s, snapshot, width)
			})
			ui.Box(c).FillWidth().Height(1).Shrink(0).Background(p.border)
			ui.Row(c.Key("footer")).FillWidth().MinHeight(footerHeight).Shrink(0).Padding(m.pad, 2*m.inset).Justify(ui.End).Children(func() {
				if ui.Button(c.Key("close"), locales.ButtonClose()).Height(m.control).FontSize(m.textBody).Padding(0, m.inset).Radius(m.radiusFull).Clicked() {
					s.contextDetailsOpen = false
				}
			})
		})
	})
}

func (a *app) agentContextInsights(c *ui.Context, chat *agentChat, snapshot agentContextSnapshot, width float32) {
	palette, metrics := a.pal, a.pal.metricsOr()
	note := func(text string) {
		ui.Text(c, text).FontSize(metrics.textSmall).TextColor(palette.muted).FillWidth().MinWidth(0)
	}
	divider := func() { ui.Box(c).FillWidth().Height(1).Shrink(0).Background(palette.border) }
	heading := func(label, value string) {
		ui.Row(c).FillWidth().MinWidth(0).Gap(metrics.pad).AlignItems(ui.Center).Children(func() {
			ui.Text(c, label).FontWeight(metrics.weightBold).FontSize(metrics.textTitle).TextColor(palette.text).Grow(1).MinWidth(0)
			if value != "" {
				ui.Text(c, value).FontSize(metrics.textTitle).FontFeatures("tnum").TextColor(palette.text).MinWidth(0)
			}
		})
	}
	if snapshot.known && snapshot.size > 0 {
		a.agentContextSummary(c, snapshot, width)
		ui.Box(c.Key("segments")).FillWidth().Height(metrics.gap * 2).Shrink(0).Draw(func(pt *ui.Painter, rect ui.Rect) {
			a.paintAgentContextSegments(pt, rect, snapshot)
		})
		rows := agentContextCategoryRows(snapshot)
		if len(rows) > 0 {
			heading(locales.AgentContextComposition(), "")
		}
		ui.Column(c.Key("categories")).FillWidth().MinWidth(0).Children(func() {
			for _, category := range rows {
				detail := agentContextPart(category.tokens, snapshot.size)
				if snapshot.projected {
					detail = "≈" + agentContextTokenCount(category.tokens) + " tok"
				}
				a.agentContextDetailRow(c.Key(category.kind), agentCategoryIcon(category.kind), agentContextCategoryLabel(category.kind), detail, agentContextCategoryColor(palette, category.kind))
			}
			free := agentContextPart(max(0, snapshot.size-snapshot.used), snapshot.size)
			a.agentContextDetailRow(c.Key("free"), uiicons.HardDrive(), locales.AgentContextFreeSpace(), free, palette.muted)
		})
		switch {
		case snapshot.projected:
			note(locales.AgentContextProjection())
		case snapshot.estimated:
			note(locales.AgentContextEstimated())
		case len(rows) == 1 && rows[0].kind == "unattributed":
			note(locales.AgentContextBreakdownUnavailable())
		}
	} else {
		note(locales.AgentContextUnavailable())
	}
	usage := chat.usage
	if usage.total > 0 {
		divider()
		heading(locales.AgentChatTotals(), agentContextTokenCount(usage.total)+" tok")
		ui.Column(c.Key("reported-usage")).FillWidth().MinWidth(0).Children(func() {
			row := func(icon *ui.SVG, label string, count int) {
				a.agentContextDetailRow(c, icon, label, agentContextTokenCount(count), palette.muted)
			}
			row(uiicons.ArrowDownLeft(), locales.AgentUsageInput(), usage.input)
			row(uiicons.ArrowUpRight(), locales.AgentUsageOutput(), usage.output)
			if usage.hasThought {
				row(uiicons.Brain(), locales.AgentUsageThought(), usage.thought)
			}
			if usage.cacheInput > 0 {
				detail := agentContextTokenCount(usage.cacheRead) + " · " + usage.cacheHit()
				a.agentContextDetailRow(c, uiicons.Database(), locales.AgentUsageCacheRead(), detail, palette.addedFg)
			}
			if usage.hasWrites {
				row(uiicons.Inbox(), locales.AgentUsageCacheWrite(), usage.written)
			}
		})
	}
	if chat.contextUsage != nil && chat.contextUsage.Cost.Currency != "" {
		cost := chat.contextUsage.Cost
		a.agentContextDetailRow(c.Key("cost"), uiicons.Coins(), locales.AgentUsageCost(), cost.Currency+" "+strconv.FormatFloat(cost.Amount, 'f', -1, 64), palette.muted)
	}
	if status := agentContextCompactionStatusLabel(snapshot.compactionStatus); status != "" {
		divider()
		a.agentContextDetailRow(c.Key("status"), uiicons.RefreshCw(), locales.AgentContextCompactionStatus(), status, palette.muted)
	} else if _, ok := agentContextCompactionFraction(snapshot); ok {
		divider()
		reserved := snapshot.size - max(0, min(snapshot.compactAt, snapshot.size))
		a.agentContextDetailRow(c.Key("buffer"), uiicons.Layers(), locales.AgentContextCompactBuffer(), agentContextPart(reserved, snapshot.size), palette.modifiedFg)
		note(locales.AgentContextReserveHint() + " " + locales.AgentContextCompactionHint())
	}
}

func (a *app) agentContextSummary(c *ui.Context, snapshot agentContextSnapshot, width float32) {
	p, m := a.pal, a.pal.metricsOr()
	used, summary := "—", locales.AgentContextUnreported()
	remaining := ""
	if snapshot.known && snapshot.size > 0 {
		used = agentContextTokenCount(snapshot.used)
		summary = locales.AgentContextUsageSummary(agentContextTokenCount(snapshot.size), agentContextPercentage(acp.UsageState{Used: snapshot.used, Size: snapshot.size}))
		if _, ok := agentContextCompactionFraction(snapshot); ok {
			threshold := max(0, min(snapshot.compactAt, snapshot.size))
			remaining = locales.AgentContextBeforeCompaction(agentContextTokenCount(max(0, threshold-snapshot.used)), agentContextDetailedPercentage(threshold, snapshot.size))
		} else if snapshot.compactionKnown && !snapshot.compactionEnabled {
			remaining = locales.AgentContextCompactionDisabled()
		}
	}
	box := ui.Row(c.Key("summary")).FillWidth().MinWidth(0).Gap(m.inset).AlignItems(ui.Center)
	if width < 520 {
		box.Column().AlignItems(ui.Start).Gap(m.gap)
	}
	box.Children(func() {
		usage := ui.Row(c.Key("used")).MinWidth(0).Gap(m.gap).AlignItems(ui.Center)
		if width < 520 {
			usage.Column().AlignItems(ui.Start).Gap(m.gap / 2)
		}
		usage.Children(func() {
			ui.Text(c, used).FontSize(m.textTitle * 2.8).FontFeatures("tnum").FontWeight(m.weightBold).TextColor(p.text).Shrink(0)
			ui.Text(c, summary).FontSize(m.textSmall).FontFeatures("tnum").TextColor(p.muted).MinWidth(0).Shrink(1)
		})
		if remaining == "" {
			return
		}
		if width >= 520 {
			ui.Spacer(c).MinWidth(0)
		}
		ui.Text(c, remaining).FontSize(m.textSmall).FontFeatures("tnum").TextColor(p.muted).MinWidth(0).Shrink(1)
	})
}

func (a *app) agentContextDetailRow(c *ui.Context, icon *ui.SVG, label, detail string, color ui.Color) {
	p, m := a.pal, a.pal.metricsOr()
	ui.Row(c).FillWidth().MinWidth(0).MinHeight(m.row + m.gap).Gap(m.gap * 2).AlignItems(ui.Center).Tooltip(label + " · " + detail).Children(func() {
		ui.Icon(c, icon).FontSize(m.textBody + 2).TextColor(color).Shrink(0)
		ui.Text(c, label).FontSize(m.textBody).TextColor(p.text).Grow(1).MinWidth(0)
		ui.Text(c, detail).FontSize(m.textSmall).FontFeatures("tnum").TextColor(p.muted).MinWidth(0).Shrink(1)
	})
}

func (a *app) paintAgentContextSegments(pt *ui.Painter, r ui.Rect, snapshot agentContextSnapshot) {
	p, m := a.pal, a.pal.metricsOr()
	pt.Fill(r, p.border, r.H/2)
	if !snapshot.known || snapshot.size <= 0 {
		return
	}
	pt.Clip(r, r.H/2, func() {
		if threshold, ok := agentContextCompactionFraction(snapshot); ok {
			reserve := ui.Rect{X: r.X + r.W*threshold, Y: r.Y, W: r.W * (1 - threshold), H: r.H}
			paintAgentContextStripes(pt, reserve, p.modifiedFg, m.gap)
		}
		used := min(max(snapshot.used, 0), snapshot.size)
		if snapshot.projected {
			pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * float32(float64(used)/float64(snapshot.size)), H: r.H}, p.accent, 0)
			return
		}
		pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * float32(float64(used)/float64(snapshot.size)), H: r.H}, p.faint, 0)
		filled := 0
		for _, category := range snapshot.categories {
			if !category.known || category.tokens <= 0 || filled >= used {
				continue
			}
			tokens := min(category.tokens, used-filled)
			segment := ui.Rect{X: r.X + r.W*float32(float64(filled)/float64(snapshot.size)), Y: r.Y, W: r.W * float32(float64(tokens)/float64(snapshot.size)), H: r.H}
			pt.Fill(segment, agentContextCategoryColor(p, category.kind), 0)
			filled += tokens
		}
	})
	if threshold, ok := agentContextCompactionFraction(snapshot); ok {
		paintAgentContextMarker(pt, r, threshold, p.modifiedFg, m.gap)
	}
}

func paintAgentContextMarker(pt *ui.Painter, r ui.Rect, threshold float32, color ui.Color, gap float32) {
	width := min(float32(1), r.W)
	x := max(r.X, min(r.X+r.W-width, r.X+r.W*threshold-width/2))
	pt.Fill(ui.Rect{X: x, Y: r.Y - gap/2, W: width, H: r.H + gap}, color, 0)
}

func paintAgentContextStripes(pt *ui.Painter, r ui.Rect, color ui.Color, gap float32) {
	pt.Fill(r, color.Alpha(0.16), 0)
	pt.Clip(r, 0, func() {
		var stripes ui.Path
		for x := r.X - r.H; x < r.X+r.W; x += max(gap, 1) {
			stripes.MoveTo(x, r.Y+r.H).LineTo(x+r.H, r.Y)
		}
		pt.StrokePath(&stripes, 1, color.Alpha(0.8))
	})
}

package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"fiveleaf/internal/acp"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
	uiicons "github.com/smallnest/uix/components/lucide"
)

type agentChatUsage struct {
	unsent                       uint64
	toolStart, stepAdjustment    int
	total, cacheInput, cacheRead int
	input, output, written       int
	thought                      int
	hasWrites, hasThought        bool
	rate                         float64
	generationTime               bool
	writtenAt                    time.Time
	firstDelay, generated        time.Duration
	firstSamples                 int
}

func (usage *agentChatUsage) firstChunk(received time.Time) {
	if usage.writtenAt.IsZero() || received.Before(usage.writtenAt) {
		return
	}
	usage.firstDelay += received.Sub(usage.writtenAt)
	usage.firstSamples++
	usage.writtenAt = time.Time{}
}

func (usage *agentChatUsage) beginTurn(toolCount int) {
	usage.toolStart = toolCount
	usage.writtenAt = time.Time{}
	usage.rate, usage.generationTime = 0, false
}

func (usage *agentChatUsage) record(reply acp.PromptResult, duration time.Duration, toolCount int) {
	if steps, ok := reply.Meta["fiveleafSteps"].(float64); ok && steps > 0 && steps <= math.MaxInt32 && math.Trunc(steps) == steps {
		usage.stepAdjustment += int(steps) - (toolCount - usage.toolStart)
	}
	report := reply.Usage
	if report == nil || report.TotalTokens <= 0 || report.TotalTokens > math.MaxInt-usage.total ||
		report.InputTokens < 0 || report.OutputTokens < 0 || report.InputTokens > report.TotalTokens-report.OutputTokens {
		return
	}
	input, output := report.TotalTokens-report.OutputTokens, report.OutputTokens
	extra := input - report.InputTokens
	for _, cached := range []*int{report.CachedReadTokens, report.CachedWriteTokens} {
		if cached != nil && *cached >= 0 && *cached <= extra {
			extra -= *cached
		}
	}
	if thought := report.ThoughtTokens; thought != nil && *thought >= 0 {
		if *thought == extra {
			input -= *thought
			output += *thought
		}
		if *thought <= output {
			usage.thought += *thought
			usage.hasThought = true
		}
	}
	usage.total += report.TotalTokens
	usage.output += output
	usage.input += input
	if written := report.CachedWriteTokens; written != nil && *written >= 0 && *written <= input {
		usage.written += *written
		usage.hasWrites = true
	}
	if read := report.CachedReadTokens; read != nil && *read >= 0 && input > 0 && *read <= input {
		usage.cacheRead += *read
		usage.cacheInput += input
	}
	seconds := duration.Seconds()
	if millis, ok := reply.Meta["fiveleafGenerationMs"].(float64); ok && millis >= 1 && millis <= float64((24*time.Hour).Milliseconds()) {
		seconds, usage.generationTime = millis/1000, true
		usage.generated += time.Duration(millis * float64(time.Millisecond))
	}
	if seconds > 0 && output > 0 {
		usage.rate = float64(output) / seconds
	}
}

func (usage agentChatUsage) cacheHit() string {
	if usage.cacheInput == 0 {
		return locales.AgentCacheUnknown()
	}
	return locales.AgentCacheHit(fmt.Sprintf("%.0f", 100*float64(usage.cacheRead)/float64(usage.cacheInput)))
}

func (a *app) agentUsageFooter(c *ui.Context, chat *agentChat, width float32) {
	usage := chat.usage
	if chat.turn <= usage.unsent {
		return
	}
	palette, metrics := a.pal, a.pal.metricsOr()
	counts := locales.AgentWorkCounts(strconv.FormatUint(chat.turn-usage.unsent, 10), strconv.Itoa(len(chat.tools)+usage.stepAdjustment))
	hint := counts
	elapsed := agentActivityElapsed(chat)
	if elapsed != "" {
		hint += " · " + locales.AgentSubagentElapsed(elapsed)
	}
	speed := ""
	if usage.rate > 0 {
		speed = fmt.Sprintf("%.0f tok/s", usage.rate)
		if usage.rate < 1 {
			speed = "<1 tok/s"
		}
		if usage.generationTime {
			hint += "\n" + locales.AgentGenerationSpeed(speed)
		} else {
			hint += "\n" + locales.AgentAverageSpeed(speed)
			speed = "≈" + speed
		}
	} else if !chat.busy {
		speed = elapsed
	}
	tokens := ""
	if usage.total > 0 {
		tokens = agentTokenCount(usage.total) + " tok"
		hint += "\n" + locales.AgentReportedTokens(agentContextTokenCount(usage.total))
	}
	workTitle, rate := counts, speed
	if usage.rate <= 0 {
		rate = ""
	}
	if a.settings.AgentUsage != "detailed" {
		speed = ""
	}
	iconSize, groupGap := metrics.textSmall+2, 4*metrics.gap
	remaining := width - 2*metrics.pad
	fits := func(text string, padding float32) bool {
		length, _ := c.MeasureText(0, ui.Span{Text: text, Size: metrics.textSmall, Features: "tnum"})
		if length+padding > remaining {
			return false
		}
		remaining -= length + padding
		return true
	}
	if tokens != "" {
		fits(tokens, iconSize+metrics.pad+groupGap)
		if !fits(counts, iconSize+metrics.pad) {
			counts, speed = "", ""
		}
	} else {
		fits(counts, iconSize+metrics.pad)
	}
	if speed != "" && fits(" · "+speed, 0) {
		counts += " · " + speed
	}
	ui.Row(c.Key("agent-usage-footer")).FillWidth().MinWidth(0).Height(metrics.row).Shrink(0).
		AlignItems(ui.Center).Justify(ui.Center).Gap(groupGap - 2*metrics.pad).Label(hint).Children(func() {
		group := func(key string, icon *ui.SVG, title, text string) {
			if text == "" && key == "tokens" && usage.total == 0 {
				return
			}
			button := ui.ButtonBase(c.Key(key)).Height(metrics.row).Padding(0, metrics.pad).Radius(metrics.radius).
				MinWidth(0).Shrink(1).Gap(metrics.pad).AlignItems(ui.Center).Label(title).Cursor(ui.CursorPointer).Transition(hoverFade)
			if button.Clicked() {
				if chat.usagePanel == key {
					chat.usagePanel = ""
				} else {
					chat.usagePanel = key
				}
			}
			open := chat.usagePanel == key
			button.Expanded(open)
			if open || button.Hovered() || button.FocusVisible() {
				button.Background(palette.hover)
			}
			if text == "" {
				button.Shrink(0)
			}
			button.Children(func() {
				ui.Icon(c, icon).FontSize(iconSize).TextColor(palette.muted).Shrink(0)
				if text == "" {
					return
				}
				ui.Text(c, text).FontSize(metrics.textSmall).FontFeatures("tnum").TextColor(palette.muted).
					SingleLine().MinWidth(0).Shrink(1).Ellipsis("…").Clip()
			})
			if open {
				a.usagePopup(c.Key(key+"-details"), chat, button, icon, title, workTitle, rate, elapsed)
			} else if chat.usagePanel == "" {
				button.Tooltip(hint)
			}
		}
		group("work", uiicons.Gauge(), locales.AgentSessionStats(), counts)
		group("tokens", uiicons.Database(), locales.AgentTokenStats(), tokens)
	})
}

func (a *app) usagePopup(context *ui.Context, chat *agentChat, anchor ui.Element, icon *ui.SVG, title, counts, rate, elapsed string) {
	palette, metrics := a.pal, a.pal.metricsOr()
	width, height := context.Size()
	usage := chat.usage
	work := chat.usagePanel == "work"
	open := true
	panel := ui.PopoverBase(context, anchor, &open, func(panel ui.Element) {
		panel.AttachTo(anchor, ui.AnchorTop, ui.AnchorBottom).Margin(0, 0, metrics.gap, 0)
		a.floating(context, panel.Column().Width(min(306, width-2*metrics.pad)).Radius(metrics.radiusCard+metrics.gap), false)
		ui.Scroll(context.Key("body")).FillWidth().MinWidth(0).MaxHeight(max(metrics.row, min(height, anchor.Bounds().Y)-2*metrics.pad)).Padding(metrics.inset + metrics.gap).Gap(metrics.pad).Children(func() {
			summary := counts
			if !work {
				summary = "—"
				if usage.total > 0 {
					summary = agentContextTokenCount(usage.total) + " tok"
				}
			}
			ui.Row(context).FillWidth().MinWidth(0).Gap(metrics.pad).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Icon(context, icon).FontSize(15).TextColor(palette.text).Shrink(0)
				ui.Text(context, title).FontSize(metrics.textBody).FontWeight(metrics.weightBold).TextColor(palette.text).Grow(1).MinWidth(0)
				ui.Text(context, summary).FontSize(metrics.textBody).FontWeight(metrics.weightMedium).FontFeatures("tnum").TextColor(palette.text).MinWidth(0)
			})
			ui.Box(context).FillWidth().Height(1).Background(palette.border).Margin(metrics.gap, 0)
			row := func(label, value string) {
				line := ui.Row(context.Key(label)).FillWidth().MinWidth(0).MinHeight(metrics.row).AlignItems(ui.Center).Gap(metrics.gap).Wrap()
				if width < 280 {
					line.Column().NoWrap().AlignItems(ui.Start)
				}
				line.Children(func() {
					ui.Text(context, label).FontSize(metrics.textBody).TextColor(palette.muted).Grow(1).MinWidth(0)
					ui.Text(context, value).FontSize(metrics.textBody).FontFeatures("tnum").TextColor(palette.text).MinWidth(0)
				})
			}
			if work {
				if usage.generated > 0 {
					row(locales.AgentModelTime(), usageDuration(usage.generated))
				}
				if elapsed != "" {
					row(locales.AgentTurnTime(), elapsed)
				}
				var toolTime time.Duration
				for _, tool := range chat.tools {
					if tool != nil && !tool.startedAt.IsZero() && tool.finishedAt.After(tool.startedAt) {
						toolTime += tool.finishedAt.Sub(tool.startedAt)
					}
				}
				if toolTime > 0 {
					row(locales.AgentToolTime(), usageDuration(toolTime))
				}
				if usage.firstSamples > 0 {
					row(locales.AgentFirstToken(), "≈"+usageDuration(usage.firstDelay/time.Duration(usage.firstSamples)))
				}
				if rate != "" {
					row(locales.AgentOutputRate(), rate)
				}
				return
			}
			count := func(label string, value int) { row(label, agentContextTokenCount(value)+" tok") }
			count(locales.AgentUsageInput(), usage.input)
			count(locales.AgentUsageOutput(), usage.output)
			if usage.hasThought {
				count(locales.AgentUsageThought(), usage.thought)
			}
		})
	})
	if !open || panel.OverlayShortcut(0, ui.KeyEscape) {
		chat.usagePanel = ""
	}
}

func usageDuration(duration time.Duration) string {
	if duration < time.Second {
		return duration.Round(time.Millisecond).String()
	}
	return duration.Round(100 * time.Millisecond).String()
}

func (a *app) refreshAgentUsage(s *agentChat) {
	if s.client == nil || s.sessionID == "" {
		s.contextUsage = nil
		return
	}
	usage, ok := s.client.UsageState(s.sessionID)
	if !ok {
		return
	}
	if usage.Used == 0 && !s.sessionPrompted && s.contextUsage == nil {
		return
	}
	if s.usesPiThread() && s.connected != nil {
		if size, found := piContextWindow(s.connected.config, a.root, s.model(), usage.Size); found {
			usage.Size = size
		}
	}
	s.contextUsage = &usage
}

func (s *agentChat) acceptContextUsage(usage acp.UsageState) {
	if usage.Used < 0 || usage.Size <= 0 {
		return
	}
	s.contextUsage = &usage
}

func agentTokenCount(value int) string {
	if value < 1000 {
		return strconv.Itoa(value)
	}
	unit, scale := "k", float64(1000)
	if value >= 1000000 {
		unit, scale = "M", 1000000
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(value)/scale), ".0") + unit
}

func agentContextPercentage(usage acp.UsageState) string {
	percent := 100 * float64(usage.Used) / float64(usage.Size)
	if percent > 0 && percent < 0.05 {
		return "<0.1"
	}
	return strings.TrimSuffix(strconv.FormatFloat(percent, 'f', 1, 64), ".0")
}

func (a *app) agentContextUsage(c *ui.Context, s *agentChat) ui.Element {
	p, m := a.pal, a.pal.metricsOr()
	snapshot := a.contextSnapshot(s)
	capacity, percentage, tooltip := "—", "", locales.AgentContextUnavailable()
	color, fraction := p.muted, float32(0)
	if snapshot.known && snapshot.used >= 0 && snapshot.size > 0 {
		ratio := float64(snapshot.used) / float64(snapshot.size)
		capacity = agentTokenCount(snapshot.size)
		percentage = agentContextPercentage(acp.UsageState{Used: snapshot.used, Size: snapshot.size}) + "%"
		tooltip = locales.AgentContextUsage(strconv.Itoa(snapshot.used), strconv.Itoa(snapshot.size)) + "\n" + locales.AgentContextUsageHint()
		color, fraction = p.accent, float32(max(0, min(ratio, 1)))
		switch {
		case ratio >= 0.95:
			color = p.dangerFg
		case ratio >= 0.85:
			color = p.modifiedFg
		}
	}
	if s.usesCodexThread() {
		tooltip += "\n" + locales.AgentContextCodexUsageHint()
	}
	if snapshot.compactionKnown {
		tooltip += "\n" + locales.AgentContextCompactionHint()
	}
	if status := agentContextCompactionStatusLabel(snapshot.compactionStatus); status != "" {
		tooltip += "\n" + status
	}
	if a.settings.AgentUsage == "detailed" && snapshot.known && snapshot.size > 0 {
		capacity = agentTokenCount(snapshot.used) + " / " + capacity
	}
	inset := m.radiusCard + m.pad + m.gap/2
	button := ui.ButtonBase(c.Key("agent-context-usage")).Column().FillWidth().Height(m.row).MinWidth(0).Shrink(0).
		Justify(ui.End).Gap(m.gap / 2).Label(locales.AgentContext()).Tooltip(tooltip).Cursor(ui.CursorPointer)
	button.Children(func() {
		ui.Row(c.Key("capacity")).FillWidth().MinWidth(0).Padding(0, inset).Justify(ui.End).Children(func() {
			if percentage != "" {
				ui.Text(c.Key("percentage"), percentage).FontSize(m.textSmall).FontFeatures("tnum").TextColor(p.muted).SingleLine().Shrink(0)
			}
			ui.Spacer(c).MinWidth(0)
			ui.Text(c, locales.AgentContextCapacity(capacity)).FontSize(m.textSmall).FontFeatures("tnum").TextColor(p.muted).SingleLine().MinWidth(0).Shrink(0)
		})
		ui.Box(c.Key("track")).FillWidth().Height(2).Shrink(0).Draw(func(pt *ui.Painter, r ui.Rect) {
			padding := min(inset, r.W/2)
			r.X += padding
			r.W -= 2 * padding
			pt.Fill(r, p.border, 0)
			if fraction > 0 {
				pt.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * fraction, H: r.H}, color, 0)
			}
			if threshold, ok := agentContextCompactionFraction(snapshot); ok {
				paintAgentContextMarker(pt, r, threshold, p.modifiedFg, m.gap)
			}
		})
	})
	if button.Clicked() {
		s.contextDetailsOpen = !s.contextDetailsOpen
	}
	a.agentContextPopup(c, s, snapshot)
	return button
}

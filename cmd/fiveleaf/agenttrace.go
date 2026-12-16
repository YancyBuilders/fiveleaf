package main

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
	icons "github.com/smallnest/uix/components/lucide"
)

type traceSpan struct{ start, end time.Time }

func (span *traceSpan) include(other traceSpan) {
	if other.start.IsZero() || other.end.Before(other.start) {
		return
	}
	if span.start.IsZero() || span.start.After(other.start) {
		span.start = other.start
	}
	if span.end.Before(other.end) {
		span.end = other.end
	}
}

func (span traceSpan) label() string {
	if span.start.IsZero() || span.end.Before(span.start) {
		return "—"
	}
	return fmt.Sprintf("%.2f s", span.end.Sub(span.start).Seconds())
}

func traceBar(width float32, total, offset, duration time.Duration) (left, size float32) {
	if width <= 0 || total <= 0 || duration <= 0 {
		return 0, 0
	}
	scale := float64(width) / float64(total)
	left = min(width, max(0, float32(float64(offset)*scale)))
	size = min(width-left, max(2, float32(float64(duration)*scale)))
	return left, size
}

type traceEntry struct {
	traceSpan
	title, meta string
	tool        *agentTool
	children    []*traceEntry
	turn        uint64
	failures    int
	running     bool
}

func (entry *traceEntry) add(child *traceEntry) {
	entry.children = append(entry.children, child)
	entry.include(child.traceSpan)
	entry.failures += child.failures
	entry.running = entry.running || child.running
}

type traceState struct {
	timeline, searching bool
	query               string
	turns               map[uint64]bool
	open                map[*agentTool]bool
}

func traceEntries(chat *agentChat, query string, now time.Time) ([]*traceEntry, traceSpan, []string, string) {
	kinds := []string{""}
	var total traceSpan
	var turns []*traceEntry
	titles := map[uint64]string{}
	var title string
	for _, message := range chat.messages {
		if message.role == "user" {
			title = strings.TrimSpace(message.text)
		}
		if message.tool != nil && titles[message.tool.turn] == "" {
			titles[message.tool.turn] = title
		}
	}
	query = strings.ToLower(strings.TrimSpace(query))
	groups := map[uint64]*traceEntry{}
	type memberKey struct {
		turn   uint64
		member *agentSubagent
	}
	members := map[memberKey]*traceEntry{}
	for _, tool := range chat.tools {
		if tool == nil {
			continue
		}
		kind := agentToolKindLabel(tool)
		if !slices.Contains(kinds, kind) {
			kinds = append(kinds, kind)
		}
		entry := &traceEntry{tool: tool, title: cmp.Or(tool.title, kind), meta: tool.target, traceSpan: traceSpan{tool.startedAt, tool.finishedAt}}
		entry.running = chat.busy && (tool.status == "running" || tool.status == "in_progress" || tool.status == "pending")
		if entry.running && entry.end.IsZero() {
			entry.end = now
		}
		if tool.status == "failed" {
			entry.failures = 1
		}
		total.include(entry.traceSpan)
		if chat.traceKind != "" && chat.traceKind != kind {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(entry.title+" "+entry.meta+" "+kind+" "+agentSubagentLabel(tool.subagent)), query) {
			continue
		}
		turn := groups[tool.turn]
		if turn == nil {
			turn = &traceEntry{turn: tool.turn, title: titles[tool.turn]}
			groups[tool.turn] = turn
			turns = append(turns, turn)
		}
		if member := tool.subagent; member != nil {
			key := memberKey{tool.turn, member}
			group := members[key]
			if group == nil {
				group = &traceEntry{tool: tool, title: agentSubagentLabel(member), meta: member.model}
				members[key] = group
				turn.children = append(turn.children, group)
			}
			group.add(entry)
			turn.include(entry.traceSpan)
			turn.failures += entry.failures
			turn.running = turn.running || entry.running
		} else {
			turn.add(entry)
		}
	}
	if !chat.turnStarted.IsZero() && (chat.busy || !chat.turnFinished.IsZero()) {
		span := traceSpan{chat.turnStarted, chat.turnFinished}
		if chat.busy {
			span.end = now
		}
		total.include(span)
		turn := groups[chat.turn]
		if turn == nil && chat.traceKind == "" && strings.Contains(strings.ToLower(title), query) {
			turn = &traceEntry{turn: chat.turn, title: title}
			turns = append(turns, turn)
		}
		if turn != nil {
			turn.include(span)
			turn.running = turn.running || chat.busy
		}
	}
	return turns, total, kinds, title
}

func (a *app) traceView(context *ui.Context, chat *agentChat, pane ui.Element) {
	pal := a.pal
	state := ui.Local(pane, "trace", func() traceState { return traceState{turns: map[uint64]bool{}, open: map[*agentTool]bool{}} })
	turns, total, kinds, title := traceEntries(chat, state.query, time.Now())
	if chat.busy {
		context.After(time.Second)
	}
	if !slices.Contains(kinds, chat.traceKind) {
		chat.traceKind = ""
		a.invalidate()
	}
	width := min(pane.LayoutBounds().W, 820)
	frame := ui.Column(context.Key("trace")).FillWidth().MaxWidth(820).AlignSelf(ui.Center).Grow(1).MinHeight(0).MinWidth(0)
	frame.Children(func() {
		ui.Row(context).FillWidth().Height(58).Padding(0, 14, 0, 20).AlignItems(ui.Center).Gap(7).BorderWidth(0, 0, 1, 0).BorderColor(pal.border).Children(func() {
			ui.Icon(context, icons.Workflow()).FontSize(20).TextColor(pal.accent)
			ui.Text(context, locales.WorkspaceTrace()).FontSize(17).FontWeight(600).TextColor(pal.text).Grow(1)
			if a.iconButton(context.Key("search"), iconSearch, locales.TraceSearch(), state.searching).Size(31, 31).Clicked() {
				state.searching = !state.searching
				state.query = ""
			}
			expanded := false
			for _, turn := range turns {
				if state.expanded(turn, turns) {
					expanded = true
					break
				}
			}
			glyph, hint := icons.Maximize2(), locales.TraceExpand()
			if expanded {
				glyph, hint = icons.Minimize2(), locales.TraceCollapse()
			}
			if a.iconButton(context.Key("fold"), glyph, hint, false).Size(31, 31).Clicked() {
				for _, turn := range turns {
					state.turns[turn.turn] = !expanded
				}
			}
			if a.iconButton(context.Key("exit"), iconX, locales.WorkspaceConversation(), false).Size(31, 31).Clicked() {
				chat.page = workspaceChat
				chat.focusNext = true
			}
		})
		ui.Column(context).FillWidth().Padding(23, 22, 0, 22).Gap(11).Children(func() {
			if state.searching {
				a.searchField(context, "query", &state.query, locales.TraceSearch(), nil, nil)
			} else if title != "" {
				ui.Text(context, title).FontSize(19).FontWeight(600).TextColor(pal.text).SingleLine().Ellipsis("…").FillWidth()
			}
			ui.Row(context).FillWidth().Height(22).AlignItems(ui.Center).Gap(22).Children(func() {
				metric := func(icon *ui.SVG, value string) {
					ui.Row(context).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Icon(context, icon).FontSize(15).TextColor(pal.muted)
						ui.Text(context, value).FontSize(13).FontFeatures("tnum").TextColor(pal.muted)
					})
				}
				metric(icons.Clock(), total.label())
				if chat.busy {
					metric(iconActivity, locales.AgentTaskRunning())
				}
				if chat.usage.total > 0 {
					metric(icons.Layers(), agentTokenCount(chat.usage.total)+" tok")
				}
				if chat.usage.rate > 0 && width >= 340 {
					metric(icons.Gauge(), fmt.Sprintf("%.1f tok/s", chat.usage.rate))
				}
			})
			ui.Row(context).FillWidth().Height(48).Gap(28).AlignItems(ui.Center).Children(func() {
				for index, label := range []string{locales.TraceTree(), locales.WorkspaceTimeline()} {
					selected := state.timeline == (index == 1)
					tab := ui.ButtonBase(context.Key(index)).Label(label).Role(ui.RoleTab).Checked(selected).Height(46).Center().Cursor(ui.CursorPointer)
					ink := pal.muted
					if selected {
						ink = pal.accent
						tab.BorderWidth(0, 0, 2, 0).BorderColor(ink)
					} else if tab.Hovered() {
						ink = pal.text
					}
					if tab.Clicked() {
						state.timeline = index == 1
					}
					tab.Children(func() { ui.Text(context, label).FontSize(14).FontWeight(600).TextColor(ink) })
				}
				ui.Box(context).Grow(1)
				a.traceFilter(context, chat, kinds)
			})
		})
		ui.Box(context).FillWidth().Height(1).Background(pal.border)
		axis := traceAxis{span: total, labels: min(173, max(96, width*0.316)), timeline: state.timeline}
		if state.timeline {
			axis.ticks = traceTicks(total.end.Sub(total.start).Seconds(), width-116-axis.labels)
			axis.header(context, pal, width)
		}
		ui.Scroll(context).FillWidth().Grow(1).MinHeight(0).Children(func() {
			ui.Column(context).FillWidth().Padding(0, 22, 18, 22).Children(func() {
				if len(turns) == 0 {
					ui.Text(context, locales.WorkspaceTraceEmpty()).FontSize(14).TextColor(pal.muted).Padding(20, 0)
				}
				for _, turn := range turns {
					a.traceRow(context, chat, state, axis, turn, state.expanded(turn, turns), 0, false)
				}
			})
		})
	})
}

func (state *traceState) expanded(turn *traceEntry, turns []*traceEntry) bool {
	if open, ok := state.turns[turn.turn]; ok {
		return open
	}
	return turn == turns[len(turns)-1] || turn.failures > 0 || turn.running
}

type traceAxis struct {
	ticks    []float32
	span     traceSpan
	labels   float32
	timeline bool
}

func traceTicks(seconds float64, width float32) []float32 {
	if seconds <= 0 {
		return nil
	}
	ticks := []float32{0}
	target := seconds / float64(max(1, min(4, int(width/55))))
	base := math.Pow(10, math.Floor(math.Log10(target)))
	for _, factor := range []float64{1, 2, 5, 10} {
		step := factor * base
		if step < target {
			continue
		}
		for value := step; value < seconds && float64(width)*(1-value/seconds) > 45; value += step {
			ticks = append(ticks, float32(value/seconds))
		}
		break
	}
	if width > 60 {
		ticks = append(ticks, 1)
	}
	return ticks
}

func (axis traceAxis) header(context *ui.Context, pal *palette, width float32) {
	ui.Row(context).FillWidth().Height(43).Padding(0, 22).AlignItems(ui.Center).Children(func() {
		ui.Text(context, locales.TraceSteps()).Width(axis.labels).FontSize(12).TextColor(pal.muted)
		ui.Box(context).Grow(1).Height(20).Children(func() {
			for _, fraction := range axis.ticks {
				seconds := axis.span.end.Sub(axis.span.start).Seconds() * float64(fraction)
				label := strconv.FormatFloat(math.Round(seconds*100)/100, 'f', -1, 64) + "s"
				ui.Text(context, label).Absolute().Left((width-116-axis.labels)*fraction - 5).FontSize(11).FontFeatures("tnum").TextColor(pal.muted)
			}
		})
		ui.Text(context, locales.TraceElapsed()).FontSize(12).TextColor(pal.muted)
	})
}

func (axis traceAxis) bar(context *ui.Context, pal *palette, entry *traceEntry, ink ui.Color, height float32) {
	ui.Box(context).Grow(1).Basis(0).MinWidth(0).Height(height).Draw(func(painter *ui.Painter, bounds ui.Rect) {
		for _, fraction := range axis.ticks {
			painter.Fill(ui.Rect{X: bounds.X + bounds.W*fraction, Y: bounds.Y, W: 1, H: bounds.H}, pal.border, 0)
		}
		left, size := traceBar(bounds.W, axis.span.end.Sub(axis.span.start), entry.start.Sub(axis.span.start), entry.end.Sub(entry.start))
		barHeight := float32(12)
		if entry.tool == nil {
			barHeight = 6
		}
		if size > 0 {
			painter.Fill(ui.Rect{X: bounds.X + left, Y: bounds.Y + (bounds.H-barHeight)/2, W: size, H: barHeight}, ink, 3)
		}
	})
}

func (a *app) traceRow(context *ui.Context, chat *agentChat, state *traceState, axis traceAxis, entry *traceEntry, expanded bool, depth int, last bool) {
	pal := a.pal
	tool := entry.tool
	label := locales.AgentTurnNumber(strconv.FormatUint(max(1, entry.turn), 10))
	key := context.Key(int(entry.turn))
	glyph, ink := iconChevronRight, pal.addedFg
	height, indent := float32(62), float32(33)
	if axis.timeline {
		height, indent = 44, 21
	}
	if tool != nil {
		key = context.Key(tool)
		label = entry.title
		height = 44
		if axis.timeline {
			height = 40
		}
		glyph, ink = iconTerminal, pal.accent
		switch agentToolKindLabel(tool) {
		case "Read":
			glyph, ink = iconFileText, pal.changed
		case "Edit":
			glyph, ink = iconPencil, pal.changed
		case "Search":
			glyph, ink = iconSearch, pal.changed
		case "Think":
			glyph = icons.Sparkles()
		}
		if len(entry.children) > 0 {
			key = context.Key(tool.subagent).Key(int(tool.turn))
			glyph, ink = icons.Sun(), ui.Hex("#af5522")
			if pal.dark {
				ink = ui.Hex("#f3ad81")
			}
		} else {
			expanded = state.open[tool]
		}
	} else if expanded {
		glyph = iconChevronDown
	}
	if entry.failures > 0 {
		ink = pal.dangerFg
		if tool == nil {
			ink = pal.muted
		}
	} else if entry.running {
		ink = pal.accent
	}
	group := ui.Column(key).FillWidth().MinWidth(0)
	var folded *bool
	if tool != nil && len(entry.children) > 0 {
		folded = ui.Local(group, "folded", func() bool { return false })
		expanded = !*folded
	}
	if depth > 0 {
		group.Draw(func(painter *ui.Painter, bounds ui.Rect) {
			left := bounds.X + 7 + float32(depth-1)*indent
			length := bounds.H
			if last {
				length = height / 2
			}
			painter.Fill(ui.Rect{X: left, Y: bounds.Y, W: 1, H: length}, pal.muted.Alpha(.38), 0)
			painter.Fill(ui.Rect{X: left, Y: bounds.Y + height/2, W: indent - 10, H: 1}, pal.muted.Alpha(.38), 0)
		})
	} else if !axis.timeline {
		group.BorderWidth(0, 0, 1, 0).BorderColor(pal.border)
	}
	group.Children(func() {
		row := ui.ButtonBase(context.Key("row")).FillWidth().Height(height).MinWidth(0).Label(label).Expanded(expanded).Cursor(ui.CursorPointer).AlignItems(ui.Center)
		if row.Hovered() || row.FocusVisible() {
			row.Background(pal.hover)
		}
		if !entry.start.IsZero() {
			hint := entry.start.Format("15:04:05.000")
			if !entry.end.Before(entry.start) {
				hint += " – " + entry.end.Format("15:04:05.000") + "  ·  " + entry.label()
			}
			row.Tooltip(hint)
		}
		if row.Clicked() {
			expanded = !expanded
			if tool == nil {
				state.turns[entry.turn] = expanded
			} else if folded != nil {
				*folded = !expanded
			} else {
				state.open[tool] = expanded
			}
		}
		row.Children(func() {
			names := ui.Row(context).AlignItems(ui.Center).Gap(9).MinWidth(0).Padding(0, 6, 0, min(float32(depth)*indent, axis.labels-65))
			if axis.timeline {
				names.Width(axis.labels).Shrink(0)
			} else {
				names.Grow(1).Basis(0)
			}
			names.Children(func() {
				if tool == nil {
					ui.Icon(context, glyph).FontSize(13).TextColor(pal.muted).Shrink(0)
					ui.Text(context, label).FontSize(14).TextColor(pal.muted).SingleLine().Shrink(0)
					if entry.title != "" {
						ui.Text(context, entry.title).FontSize(14).FontWeight(600).TextColor(pal.text).SingleLine().MinWidth(0).Ellipsis("…")
					}
					if !axis.timeline {
						if entry.failures > 0 {
							ui.Text(context, locales.TraceFailed(strconv.Itoa(entry.failures))).FontSize(12).TextColor(pal.dangerFg).Padding(3, 6).Radius(6).Background(pal.dangerFg.Alpha(.12)).Shrink(0)
						} else {
							ui.Text(context, locales.WorkspaceSteps(len(entry.children))).FontSize(13).TextColor(pal.muted).Shrink(0)
						}
					}
				} else {
					ui.Icon(context, glyph).FontSize(16).TextColor(ink).Shrink(0)
					ui.Text(context, label).FontSize(14).FontWeight(500).TextColor(pal.text).SingleLine().MinWidth(0).Ellipsis("…")
					if !axis.timeline && entry.meta != "" && entry.meta != label {
						ui.Text(context, entry.meta).FontSize(13).TextColor(pal.muted).SingleLine().MinWidth(0).Ellipsis("…")
					}
				}
			})
			if axis.timeline {
				axis.bar(context, pal, entry, ink, height)
			}
			ui.Row(context).Width(72).Shrink(0).Justify(ui.End).Children(func() {
				tint := pal.muted
				if tool != nil && entry.failures > 0 {
					tint = pal.dangerFg
				}
				ui.Text(context, entry.label()).FontSize(13).FontFeatures("tnum").TextColor(tint).SingleLine()
			})
			if !axis.timeline {
				ui.Row(context).Width(61).Justify(ui.End).AlignItems(ui.Center).Gap(14).Children(func() {
					mark, tint := icons.Check(), pal.addedFg
					if entry.failures > 0 {
						mark, tint = icons.CircleAlert(), pal.dangerFg
					} else if entry.running {
						mark, tint = iconActivity, pal.accent
					}
					ui.Icon(context, mark).FontSize(15).TextColor(tint)
					arrow := iconChevronRight
					if expanded {
						arrow = iconChevronDown
					}
					if tool != nil {
						ui.Icon(context, arrow).FontSize(12).TextColor(pal.muted)
					} else {
						ui.Box(context).Width(12)
					}
				})
			}
		})
		if expanded {
			for index, child := range entry.children {
				a.traceRow(context, chat, state, axis, child, false, depth+1, index == len(entry.children)-1)
			}
		}
		if tool == nil || len(entry.children) > 0 {
			return
		}
		if tool.status == "failed" && !expanded {
			message, _, _ := strings.Cut(strings.TrimSpace(tool.outputText()), "\n")
			errorRow := ui.ButtonBase(context.Key("error")).Label(locales.TraceOutput()).FillWidth().MinWidth(0).Height(40).AlignItems(ui.Center).Padding(0, 12).Gap(10).Radius(7).Background(pal.dangerFg.Alpha(.08)).Cursor(ui.CursorPointer)
			errorRow.Children(func() {
				ui.Icon(context, icons.CircleAlert()).FontSize(16).TextColor(pal.dangerFg)
				ui.Text(context, cmp.Or(message, locales.AgentStatusFailed())).FontSize(13).TextColor(pal.dangerFg).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
				ui.Text(context, locales.TraceOutput()+" ↗").TextColor(pal.muted).FontSize(12).Shrink(0)
			})
			if errorRow.Clicked() {
				state.open[tool] = true
			}
		}
		if expanded {
			ui.Column(context.Key("detail")).FillWidth().MinWidth(0).Padding(0, 0, 10, 24).Children(func() {
				heading := a.toolHeading(tool, agentToolKindLabel(tool), label)
				a.agentToolBody(context, tool, pal, label, tool.outputText(), heading, ink)
			})
		}
	})
}

package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"fiveleaf/internal/settings"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
	uiicons "github.com/smallnest/uix/components/lucide"
)

type insightView struct {
	filter, previous         insightFilter
	report                   insightReport
	day, locale              string
	version, sessions, limit int
}

func (a *app) insightButton(context *ui.Context, icon *ui.SVG, label string, selected bool) ui.Element {
	palette, metrics := a.pal, a.pal.metricsOr()
	button := ui.ButtonBase(context).Label(label).Tooltip(label).Cursor(ui.CursorPointer).Radius(metrics.radiusField).
		Height(metrics.control).MinWidth(0).Padding(0, metrics.pad).Gap(metrics.gap).Center().Transition(hoverFade)
	ink := palette.muted
	if selected {
		button.Background(palette.accent.Alpha(0.12))
		ink = palette.accent
	} else if button.Hovered() || button.FocusVisible() {
		button.Background(palette.hover)
		ink = palette.text
	}
	button.Children(func() {
		if icon != nil {
			ui.Icon(context, icon).FontSize(14).TextColor(ink).Shrink(0)
		}
		ui.Text(context, label).FontSize(metrics.textSmall).TextColor(ink).SingleLine().MinWidth(0).Shrink(1).Ellipsis("…")
	})
	return button
}

func (a *app) insightDashboard(context *ui.Context, view *insightView, width float32) {
	if !agentCapabilityEnabled {
		return
	}
	a.readSessions()
	a.refreshTranscriptUsage()
	now := time.Now()
	today := now.Format(time.DateOnly)
	filter := &view.filter
	if view.previous != *filter || view.day != today || view.locale != locales.InsightTitle() || view.version != a.insightHistory.version || view.sessions != a.sessions.version {
		if view.previous != *filter || view.limit == 0 {
			view.limit = 40
		}
		view.report = filter.report(a.insightHistory.combined(), now, a.allAgentChats(), a.sessions.sessions)
		view.previous, view.day, view.locale = *filter, today, locales.InsightTitle()
		view.version, view.sessions = a.insightHistory.version, a.sessions.version
	}
	report := &view.report
	palette, metrics := a.pal, a.pal.metricsOr()
	pad := metrics.inset * 2
	if width < 580 {
		pad = metrics.inset
	}
	ui.Scroll(context.Key("insights-scroll")).Fill().MinHeight(0).MinWidth(0).Children(func() {
		ui.Column(context.Key("insights-body")).FillWidth().MaxWidth(1200).AlignSelf(ui.Center).MinWidth(0).Padding(pad).Gap(metrics.inset + metrics.gap).Children(func() {
			ui.Row(context).FillWidth().MinWidth(0).AlignItems(ui.Center).Gap(metrics.pad).Wrap().Children(func() {
				ui.Row(context).Grow(1).MinWidth(0).Gap(metrics.pad).AlignItems(ui.Center).Children(func() {
					ui.Text(context, locales.InsightTitle()).FontSize(23).FontWeight(metrics.weightBold).TextColor(palette.text).MinWidth(0)
				})
				actionButton(context.Key("provider"), cmp.Or(filter.provider, locales.SessionsAllAgents()), iconChevronDown).MaxWidth(200).Menu(func(menu *ui.Menu) {
					if menu.Item(locales.SessionsAllAgents()).Chosen() {
						filter.provider, filter.activity = "", ""
					}
					for _, name := range report.providers {
						if menu.Item(name).Chosen() {
							filter.provider, filter.activity = name, ""
						}
					}
				})
				periods := []string{locales.InsightWeek(), locales.InsightMonth(), locales.InsightAll(), locales.SessionsToday()}
				actionButton(context.Key("period"), periods[filter.period], iconChevronDown).Menu(func(menu *ui.Menu) {
					for _, index := range []int{3, 0, 1, 2} {
						if menu.Item(periods[index]).Chosen() {
							filter.period, filter.date = index, ""
						}
					}
				})
				if a.insightButton(context.Key("settings"), uiicons.Settings2(), locales.PrefsTitle(), false).Clicked() {
					a.post(func() { a.host.showSettings(settings.CatAgent, "agentUsage") })
				}
			})
			if filter.date != "" || filter.activity != "" {
				ui.Row(context).Gap(metrics.pad).Wrap().Children(func() {
					for _, field := range []*string{&filter.date, &filter.activity} {
						if *field != "" && a.insightButton(context.Key(field), uiicons.X(), *field, true).Clicked() {
							*field = ""
						}
					}
				})
			}
			if a.insightHistory.failed {
				ui.Text(context, locales.InsightHistoryError()).TextColor(palette.dangerFg).FontSize(metrics.textBody).FillWidth()
			}
			if a.insightHistory.loading || a.insightHistory.scanning {
				ui.Progress(context, -1).Height(2).Label(locales.SessionsReading())
			} else if report.turns == 0 {
				message := locales.InsightNoActivity()
				if len(report.days) == 0 && filter.provider == "" {
					message = locales.InsightEmpty()
				}
				ui.Text(context, message).FontSize(metrics.textBody).TextColor(palette.muted).FillWidth()
			}
			a.insightMetrics(context.Key("metrics"), report)
			charts := func(draw func(func(string, float32, func()))) {
				ui.Row(context).FillWidth().MinWidth(0).Gap(metrics.inset).AlignItems(ui.Stretch).Wrap().Children(func() {
					panel := func(title string, basis float32, content func()) {
						ui.Column(context.Key(title)).Basis(basis).Grow(1).Shrink(1).MinWidth(0).Padding(metrics.pad).Gap(metrics.inset).Children(func() {
							ui.Text(context, title).FontSize(metrics.textTitle).FontWeight(metrics.weightMedium).TextColor(palette.text).MinWidth(0)
							content()
						})
					}
					draw(panel)
				})
			}
			charts(func(panel func(string, float32, func())) {
				panel(locales.InsightTrend(), 295, func() { a.insightTrend(context, view, now) })
				panel(locales.InsightByAgent(), 205, func() { a.insightAgents(context, report) })
			})
			a.insightSessionCards(context.Key("sessions"), view)
			a.insightRank(context.Key("rank"), view)
			charts(func(panel func(string, float32, func())) {
				panel(locales.InsightHeat(), 195, func() { a.insightHeat(context, view, now) })
				panel(locales.InsightUsage(), 245, func() { a.insightComposition(context, report) })
			})
		})
	})
}

func (a *app) insightAgents(context *ui.Context, report *insightReport) {
	palette := a.pal
	colors := insightColors(palette)
	names := slices.Sorted(maps.Keys(report.byAgent))
	slices.SortStableFunc(names, func(left, right string) int { return cmp.Compare(report.byAgent[right], report.byAgent[left]) })
	if report.tokens == 0 {
		ui.Text(context, "—").TextColor(palette.muted)
		return
	}
	ui.Scroll(context.Key("shares")).FillWidth().MaxHeight(152).Children(func() {
		for index, name := range names {
			percent := 100 * float32(report.byAgent[name]) / float32(report.tokens)
			ui.Column(context.Key(name)).FillWidth().Gap(5).Padding(5, 0).Children(func() {
				ui.Row(context).FillWidth().Children(func() {
					ui.Text(context, name).SingleLine().Grow(1).MinWidth(0).TextColor(palette.text).FontSize(12)
					ui.Text(context, fmt.Sprintf("%.1f%%", percent)).FontSize(12).TextColor(palette.muted).Tooltip(agentTokenCount(report.byAgent[name]))
				})
				ui.Box(context).FillWidth().Height(4).Radius(2).Background(palette.text.Alpha(0.06)).Children(func() {
					ui.Box(context).WidthPercent(percent).Height(4).Radius(2).Background(colors[index%len(colors)])
				})
			})
		}
	})
}

func (a *app) insightMetrics(context *ui.Context, report *insightReport) {
	palette, metrics := a.pal, a.pal.metricsOr()
	hit, tokens := "—", "—"
	if report.cacheInput > 0 {
		hit = fmt.Sprintf("%.1f%%", 100*float64(report.read)/float64(report.cacheInput))
	}
	if report.tokens > 0 {
		tokens = agentTokenCount(report.tokens)
	}
	ui.Row(context).FillWidth().Wrap().MinWidth(0).Gap(metrics.inset).Children(func() {
		for _, item := range []struct {
			label, value string
		}{
			{"Token", tokens},
			{locales.InsightCost(), report.cost()},
			{locales.InsightSessions(), strconv.Itoa(report.activeSessions)},
			{locales.InsightCache(), hit},
		} {
			ui.Column(context.Key(item.label)).Basis(132).Grow(1).Shrink(1).MinWidth(0).Gap(metrics.pad).Padding(metrics.pad).Children(func() {
				ui.Row(context).AlignItems(ui.Center).Gap(metrics.gap).MinWidth(0).Children(func() {
					ui.Text(context, item.label).FontSize(metrics.textSmall).TextColor(palette.muted).SingleLine().MinWidth(0).Shrink(1)
				})
				size := float32(23)
				if len(item.value) >= 9 {
					size = metrics.textTitle + 1
				}
				ui.Text(context, item.value).FontSize(size).FontWeight(metrics.weightBold).FontFeatures("tnum").TextColor(palette.text).MinWidth(0).Tooltip(item.value)
			})
		}
	})
	ui.Text(context, fmt.Sprintf("%s %d    ·    %s %d    ·    %s %s", locales.InsightTurns(), report.turns, locales.InsightToolTotal(), report.tools, locales.InsightTime(), report.duration.Round(time.Second))).FontSize(metrics.textSmall).TextColor(palette.muted).FillWidth().Padding(0, metrics.pad, metrics.pad).BorderWidth(0, 0, 1, 0).BorderColor(palette.border)
}

func (view *insightView) dayButton(context *ui.Context, date string) ui.Element {
	day := view.report.days[date]
	button := ui.ButtonBase(context.Key(date)).MinWidth(0).Label(date).Disabled(day == nil)
	if day != nil {
		button.Tooltip(date + "\n" + agentContextTokenCount(day.tokens) + " tok · " + day.cost()).Cursor(ui.CursorPointer)
		if button.Clicked() {
			if view.filter.date == date {
				view.filter.date = ""
			} else {
				view.filter.date = date
			}
		}
	}
	return button
}

func (a *app) insightTrend(context *ui.Context, view *insightView, now time.Time) {
	palette, metrics := a.pal, a.pal.metricsOr()
	peak := 1
	var dates [7]string
	for index := range dates {
		date := now.AddDate(0, 0, index-6).Format(time.DateOnly)
		dates[index] = date
		if day := view.report.days[date]; day != nil {
			peak = max(peak, day.tokens)
		}
	}
	ui.Row(context).FillWidth().MinWidth(0).Gap(metrics.gap).Children(func() {
		for _, date := range dates {
			day := view.report.days[date]
			button := view.dayButton(context, date).Basis(0).Grow(1).Column().AlignItems(ui.Center).Gap(metrics.gap).Radius(metrics.radius)
			if button.Hovered() || date == view.filter.date {
				button.Background(palette.hover)
			}
			button.Children(func() {
				ui.Row(context).Height(94).FillWidth().MinWidth(0).AlignItems(ui.End).Justify(ui.Center).Gap(2).Children(func() {
					bar := func(fraction float32, color ui.Color) {
						ui.Box(context).WidthPercent(58).MaxWidth(36).Height(max(2, fraction*90)).Radius(3).Background(color)
					}
					if day == nil || day.tokens == 0 {
						bar(0, palette.border)
					} else {
						ink := palette.accent.Alpha(0.45)
						if day.tokens == peak || date == view.filter.date {
							ink = palette.accent
						}
						bar(float32(day.tokens)/float32(peak), ink)
					}
				})
				ui.Text(context, date[5:]).FontSize(metrics.textMicro).TextColor(palette.muted).FontFeatures("tnum").SingleLine().MinWidth(0)
			})
		}
	})
}

func (a *app) insightHeat(context *ui.Context, view *insightView, now time.Time) {
	palette, metrics := a.pal, a.pal.metricsOr()
	peak := 1
	var dates [56]string
	for index := range dates {
		date := now.AddDate(0, 0, index-55).Format(time.DateOnly)
		dates[index] = date
		if day := view.report.days[date]; day != nil {
			peak = max(peak, day.tokens)
		}
	}
	ui.Row(context.Key("heat")).FillWidth().Gap(metrics.gap).Children(func() {
		for week := range 8 {
			ui.Column(context.Key(week)).Basis(0).Grow(1).MinWidth(0).Gap(metrics.gap).Children(func() {
				for _, date := range dates[week*7 : week*7+7] {
					fill := palette.text.Alpha(0.06)
					if day := view.report.days[date]; day != nil {
						fill = palette.addedFg.Alpha(0.25 + 0.75*float32(day.tokens)/float32(peak))
					}
					cell := view.dayButton(context, date).FillWidth().Height(13).Radius(3).Background(fill)
					if cell.Hovered() || date == view.filter.date {
						cell.Border(1, palette.accent)
					}
				}
			})
		}
	})
	ui.Row(context).FillWidth().Children(func() {
		ui.Text(context, dates[0][5:]).FontSize(metrics.textMicro).TextColor(palette.muted)
		ui.Spacer(context)
		ui.Text(context, dates[55][5:]).FontSize(metrics.textMicro).TextColor(palette.muted)
	})
}

func insightRing(context *ui.Context, palette *palette, totals *insightTotals, size float32) {
	ui.Box(context).Size(size, size).Shrink(0).Draw(func(painter *ui.Painter, rect ui.Rect) {
		colors := insightColors(palette)
		var stops []ui.GradientStop
		var at float32
		for index, count := range totals.parts {
			if count <= 0 || totals.tokens <= 0 {
				continue
			}
			end := min(1, at+float32(count)/float32(totals.tokens))
			stops = append(stops, ui.GradientStop{Color: colors[index], At: at}, ui.GradientStop{Color: colors[index], At: end})
			at = end
		}
		if len(stops) > 0 {
			painter.FillConicGradient(rect, ui.ConicGradient{Stops: stops}, size/2)
		} else {
			painter.Fill(rect, palette.border, size/2)
		}
		inset := size * 0.15
		painter.Fill(ui.Rect{X: rect.X + inset, Y: rect.Y + inset, W: size - 2*inset, H: size - 2*inset}, palette.editor, size/2)
	})
}

func insightColors(palette *palette) [4]ui.Color {
	return [4]ui.Color{palette.accent, palette.addedFg, palette.modifiedFg, agentContextCategoryColor(palette, "thinking")}
}

func (a *app) insightComposition(context *ui.Context, report *insightReport) {
	palette, metrics := a.pal, a.pal.metricsOr()
	colors := insightColors(palette)
	if report.tokens == 0 {
		ui.Text(context, locales.AgentContextUnreported()).FontSize(metrics.textBody).TextColor(palette.muted).Padding(metrics.inset, 0)
		return
	}
	ui.Row(context).FillWidth().MinWidth(0).AlignItems(ui.Center).Gap(metrics.inset).Grow(1).Wrap().Children(func() {
		insightRing(context, palette, &report.insightTotals, 80)
		ui.Column(context).Basis(120).Grow(1).MinWidth(0).Gap(metrics.inset).Children(func() {
			labels := []string{locales.InsightUncached(), locales.InsightCached(), locales.InsightAnswer(), locales.AgentContextThinking()}
			if report.cacheUnknown {
				labels[0] = locales.AgentUsageInput()
			}
			if report.thoughtUnknown {
				labels[2] = locales.AgentUsageOutput()
			}
			for index, label := range labels {
				if report.parts[index] == 0 && (index == 1 && report.cacheUnknown || index == 3 && report.thoughtUnknown) {
					continue
				}
				ui.Row(context.Key(index)).FillWidth().MinWidth(0).Gap(metrics.gap).AlignItems(ui.Center).Tooltip(label + " · " + agentContextTokenCount(report.parts[index]) + " tok").Children(func() {
					ui.Box(context).Size(7, 7).Radius(4).Background(colors[index]).Shrink(0)
					ui.Text(context, label).FontSize(metrics.textSmall).TextColor(palette.muted).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
					ui.Text(context, agentTokenCount(report.parts[index])).FontSize(metrics.textSmall).FontFeatures("tnum").TextColor(palette.text).Shrink(0)
				})
			}
		})
	})
}

func (a *app) insightRank(context *ui.Context, view *insightView) {
	palette, metrics := a.pal, a.pal.metricsOr()
	filter := &view.filter
	ui.Column(context).FillWidth().MinWidth(0).Gap(metrics.pad).Children(func() {
		ui.Row(context).FillWidth().Wrap().Gap(metrics.gap).Children(func() {
			icons := []*ui.SVG{uiicons.Wrench(), uiicons.Sparkles(), uiicons.Terminal()}
			for index, label := range []string{locales.AgentContextToolCalls(), locales.InsightSkills(), locales.InsightCommands()} {
				if a.insightButton(context.Key(index), icons[index], label, filter.rank == index).Clicked() {
					filter.rank, filter.activity = index, ""
				}
			}
		})
		counts := view.report.activity[filter.rank]
		names := slices.Sorted(maps.Keys(counts))
		slices.SortStableFunc(names, func(left, right string) int { return cmp.Compare(counts[right], counts[left]) })
		if len(names) == 0 {
			category := [...]string{locales.AgentContextToolCalls(), locales.InsightSkills(), locales.InsightCommands()}[filter.rank]
			ui.Text(context, category+" · "+locales.InsightNoActivity()).FontSize(metrics.textSmall).TextColor(palette.muted).Padding(metrics.pad)
			return
		}
		ui.Row(context).FillWidth().MinWidth(0).Wrap().Gap(metrics.pad).Children(func() {
			for _, name := range names[:min(12, len(names))] {
				label := name + "  ·  " + strconv.Itoa(counts[name])
				if a.insightButton(context.Key(name), nil, label, filter.activity == name).Border(1, palette.border).Clicked() {
					if filter.activity == name {
						filter.activity = ""
					} else {
						filter.activity = name
					}
				}
			}
		})
	})
}

func (a *app) insightSessionCards(context *ui.Context, view *insightView) {
	palette, metrics := a.pal, a.pal.metricsOr()
	filter, rows := &view.filter, view.report.sessions
	ui.Box(context).FillWidth().Height(1).Background(palette.border)
	ui.Row(context).FillWidth().MinWidth(0).Wrap().AlignItems(ui.Center).Gap(metrics.pad).Children(func() {
		ui.Text(context, locales.InsightSessions()+" · "+strconv.Itoa(len(rows))).FontSize(metrics.textTitle).FontWeight(metrics.weightBold).TextColor(palette.text)
		ui.Column(context).Basis(165).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			a.searchField(context, "insights-search", &filter.query, locales.SessionsFind(), nil, nil)
		})
		ui.Row(context).Gap(1).MinWidth(0).Wrap().Children(func() {
			for index, label := range []string{locales.InsightRecent(), "Token", locales.AgentContext()} {
				if a.insightButton(context.Key(index), nil, label, filter.order == index).Clicked() {
					filter.order = index
				}
			}
			if a.insightButton(context.Key("group"), uiicons.Folders(), locales.InsightGroup(), filter.grouped).Clicked() {
				filter.grouped = !filter.grouped
			}
		})
	})
	if len(rows) == 0 {
		ui.Text(context, locales.SessionsNoMatch()).FontSize(metrics.textBody).TextColor(palette.muted)
	}
	rows = rows[:min(len(rows), view.limit)]
	for len(rows) > 0 {
		end := len(rows)
		if filter.grouped {
			end = 1
			for end < len(rows) && rows[end].project == rows[0].project {
				end++
			}
			ui.Text(context, rows[0].project).FontSize(metrics.textSmall).TextColor(palette.muted)
		}
		ui.Column(context).FillWidth().MinWidth(0).Gap(2).Children(func() {
			for _, row := range rows[:end] {
				a.insightSessionCard(context.Key(row.key), row)
			}
		})
		rows = rows[end:]
	}
	if view.limit < len(view.report.sessions) && a.insightButton(context.Key("more"), iconChevronDown, locales.InsightMore(), false).Clicked() {
		view.limit += 40
	}
}

func (a *app) insightSessionCard(context *ui.Context, row *insightSession) {
	palette, metrics := a.pal, a.pal.metricsOr()
	available := row.chat != nil || row.source != nil
	var card ui.Element
	if available {
		card = ui.ButtonBase(context).Label(row.title).Transition(hoverFade)
		card.Cursor(ui.CursorPointer).Tooltip(row.title)
		if card.Hovered() || card.FocusVisible() {
			card.Background(palette.hover).BorderColor(palette.accent.Alpha(0.35))
		}
	} else {
		card = ui.Row(context).Tooltip(locales.InsightArchived())
	}
	card.FillWidth().MinWidth(0).Padding(metrics.pad).Gap(metrics.inset).
		Radius(metrics.radius).AlignItems(ui.Center)
	card.Children(func() {
		if card.Bounds().W >= 540 {
			ui.Text(context, row.title).FontSize(metrics.textBody).FontWeight(600).TextColor(palette.text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(row.project + " · " + row.model)
			ui.Text(context, row.provider).WidthPercent(23).SingleLine().TextColor(palette.muted).FontSize(metrics.textBody)
			ui.Text(context, row.cost()).WidthPercent(20).SingleLine().TextAlign(ui.End).TextColor(palette.text).FontSize(metrics.textBody)
		} else {
			insightRing(context, palette, &row.insightTotals, 36)
			ui.Column(context).Grow(1).Shrink(1).MinWidth(0).Gap(metrics.gap).Children(func() {
				ui.Text(context, row.title).FontSize(metrics.textBody).FontWeight(metrics.weightMedium).TextColor(palette.text).SingleLine().Ellipsis("…").MinWidth(0)
				info := []string{row.provider, row.project, row.updated.Local().Format("01-02 15:04")}
				if row.model != "" {
					info = append(info, row.model)
				}
				ui.Text(context, strings.Join(info, " · ")).FontSize(metrics.textSmall).TextColor(palette.muted).SingleLine().MinWidth(0).Ellipsis("…")
				if row.turns > 0 {
					numbers := []string{locales.InsightTurns() + " " + strconv.Itoa(row.turns)}
					if row.size > 0 {
						numbers = append(numbers, locales.AgentContext()+" "+agentTokenCount(row.used)+" / "+agentTokenCount(row.size))
					}
					if len(row.costs) > 0 {
						numbers = append(numbers, row.cost())
					}
					ui.Text(context, strings.Join(numbers, " · ")).FontFeatures("tnum").FontSize(metrics.textSmall).TextColor(palette.muted).MinWidth(0)
				}
			})
		}
		if row.tokens > 0 {
			ui.Text(context, agentTokenCount(row.tokens)+" tok").FontFeatures("tnum").FontWeight(metrics.weightMedium).TextColor(palette.text).FontSize(metrics.textBody).Width(86).TextAlign(ui.End).Shrink(0)
		}
		if available {
			ui.Icon(context, uiicons.ChevronRight()).FontSize(14).TextColor(palette.muted).Shrink(0)
		}
	})
	if available && card.Clicked() {
		a.post(func() {
			if row.chat != nil && slices.Contains(a.allAgentChats(), row.chat) {
				a.openChatPage(row.chat)
			} else if row.source != nil {
				a.resumeSession(*row.source)
			}
		})
	}
}

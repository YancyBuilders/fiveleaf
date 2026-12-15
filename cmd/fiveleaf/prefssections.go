package main

import (
	"cmp"
	"encoding/json"
	"net/url"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"fiveleaf/internal/settings"
	"fiveleaf/locales"
)

type settingsSection struct{ category, tab, title string }

func settingsSections(group prefGroup) []settingsSection {
	var sections []settingsSection
	for _, category := range group.categories {
		add := func(tab, title string) { sections = append(sections, settingsSection{category, tab, title}) }
		switch category {
		case settings.CatGeneral:
			add("", prefText("prefTab", "editing"))
			add("diagnostics", locales.PrefTabDiagnostics())
		case settings.CatAppearance:
			add("", locales.PrefTabThemes())
			add("layout", locales.PrefTabLayout())
			add("effects", locales.PrefTabEffects())
		case settings.CatAgent:
			add("", locales.PrefTabProviders())
			add("chat", locales.PrefTabChat())
			add("safety", locales.PrefTabSafety())
			add("context", locales.PrefTabContext())
		case settings.CatFonts:
			add("", prefTabTitle(category))
			sections = append(sections, settingsSection{settings.CatEditor, "formatting", locales.PrefTabFormatting()})
		case settings.CatTerminal:
			add("", prefTabTitle(category))
			add("layout", locales.PrefTabLayout())
		default:
			add("", prefTabTitle(category))
		}
	}
	return sections
}

func settingsTabFor(key string) string {
	switch key {
	case "formatters", "formatOnSave":
		return "formatting"
	case "terminalLocation", "panelPosition", "terminalButtonRight":
		return "layout"
	case "aiSecretFiles", "agentDefaultPermission":
		return "safety"
	case "agentSessionsClaudeDirs":
		return "context"
	case "copilot", "copilotInlineSuggestions":
		return "chat"
	}
	if agentSettingsSection(key) != "agentProviders" {
		return "chat"
	}
	switch prefCardOf(key) {
	case "layout":
		return "layout"
	case "material", "window":
		return "effects"
	}
	return ""
}

func (w *prefsWindow) groupedRows(context *ui.Context, fields []settings.Field, scope *prefFolder, title func(string) string) {
	for len(fields) > 0 {
		label := title(fields[0].Key)
		count := 1
		for count < len(fields) && title(fields[count].Key) == label {
			count++
		}
		ui.Text(context, label).FontSize(17).FontWeight(600).TextColor(w.pal.text)
		w.card(context, "settings-"+fields[0].Key, func() {
			for index, field := range fields[:count] {
				if index > 0 {
					ui.Box(context).Height(1).Margin(0, 21).Background(w.pal.border)
				}
				w.row(context, field, scope)
			}
		})
		fields = fields[count:]
	}
}
func (w *prefsWindow) diagnosticsPage(context *ui.Context) {
	pal := w.pal
	summary := "FiveLeaf " + appVersion() + " · " + runtime.GOOS + " / " + runtime.GOARCH
	ui.Row(context).Gap(16).AlignItems(ui.Center).Padding(12, 0).Children(func() {
		ui.Icon(context, iconFileCode).FontSize(24).TextColor(pal.addedFg)
		ui.Text(context, summary).FontSize(18).FontWeight(600).TextColor(pal.text)
	})
	w.card(context, "diagnostics", func() {
		action := func(label string, icon *ui.SVG, disabled bool, run func(*app)) {
			row := ui.ButtonBase(context.Key(label)).Height(72).FillWidth().Padding(0, 22).AlignItems(ui.Center).Label(label).Disabled(disabled || len(w.m.wins) == 0).Cursor(ui.CursorPointer)
			if row.Hovered() || row.FocusVisible() {
				row.Background(pal.hover)
			}
			row.Children(func() {
				ui.Text(context, label).FontSize(15).Grow(1).TextColor(pal.text)
				ui.Icon(context, icon).FontSize(16).TextColor(pal.accent)
			})
			if row.Clicked() {
				w.inFront(run)
			}
		}
		action(locales.PrefsOpenLogs(), iconFolder, crashDir == "", func(application *app) {
			path := filepath.ToSlash(crashDir)
			if runtime.GOOS == "windows" {
				path = "/" + path
			}
			target := url.URL{Scheme: "file", Path: path}
			application.services.OpenURL(target.String())
		})
		action(locales.PrefsCopyDiagnostics(), iconCopy, false, func(application *app) { application.copyText(summary) })
		action(locales.CmdHelpReportProblem(), iconExternal, false, (*app).reportFromMenu)
	})
}

func (w *prefsWindow) settingsPreview(context *ui.Context, scope *prefFolder) {
	pal := w.pal
	heading := func(label string) { ui.Text(context, label).FontSize(17).FontWeight(600).TextColor(pal.text) }
	if w.section == settings.CatAppearance && w.settingsTab == "effects" {
		prefs := w.materialPrefs()
		opacity := float32(w.liveNumber("windowOpacity", prefs.WindowOpacity))
		heading(locales.PrefsPreviewTitle())
		panel := ui.Box(context.Key("effects-preview")).Height(180).Radius(settingsCardRadius).Clip().Border(1, pal.border)
		material := ui.Local(panel, "prefs-material-sample", func() windowMaterial { return windowMaterial{} })
		material.configure(&prefs)
		still := !prefs.MicaAnimation || context.Preferences().ReduceMotion
		panel.Draw(func(painter *ui.Painter, rect ui.Rect) {
			painter.FillGradient(rect, ui.LinearGradient{From: pal.accent, To: pal.addedFg, Angle: 135}, 0)
			if material.mica() {
				material.backdrop.draw(painter, rect, pal, material.options, opacity, still)
			}
		}).Children(func() {
			tint := opacity
			if material.mica() {
				tint *= material.frost
			}
			ui.Row(context).Fill().Padding(16).Gap(18).Background(pal.editor.Alpha(tint)).Children(func() {
				ui.Column(context).WidthPercent(26).Padding(12).Radius(9).Gap(9).Background(pal.text.Alpha(.06)).Children(func() {
					for _, length := range []float32{75, 96, 63, 82} {
						ui.Box(context).WidthPercent(length).Height(9).Radius(4).Background(pal.text.Alpha(.18))
					}
				})
				ui.Column(context).Grow(1).MinWidth(0).Gap(12).Padding(8, 0).Children(func() {
					ui.Text(context, "greet.go").FontWeight(600).TextColor(pal.text)
					for _, line := range previewLines()[1:5] {
						ui.RichText(context, previewSpans(line, pal, w.monoFont(), 13, 400, "")...).SingleLine().MinWidth(0)
					}
				})
			})
		})
		return
	}
	if w.settingsTab == "formatting" {
		heading(prefSection("formatBehavior"))
		return
	}
	if w.section == settings.CatFonts {
		heading(prefSection("fontPreview"))
		return
	}
	if w.section == settings.CatDiff {
		heading(prefSection("diffPreview"))
		prefs := w.m.s.Prefs
		if scope != nil {
			prefs = scope.f.Apply(prefs)
		}
		w.diffSample(context, prefs)
		return
	}
	if w.section == settings.CatTerminal && w.settingsTab == "" && scope == nil {
		heading(prefSection("terminalPreview"))
		size := float32(w.liveNumber("terminalFontSize", float64(w.m.s.TerminalFontSize)))
		font := terminalFontFamily(cmp.Or(w.terminalPeek, w.m.s.TerminalFontFamily, w.m.s.FontFamily))
		lines := []string{"~/Projects/fiveleaf   main", "❯ go test ./internal/settings", "ok    fiveleaf/internal/settings    0.043s", "", "❯ ▏"}
		if size == 0 {
			size = float32(w.m.s.FontSize)
		}
		ui.Column(context.Key("preview")).Radius(settingsCardRadius).Border(1, pal.border).Background(pal.text.Alpha(.04)).Padding(17, 0).Clip().Children(func() {
			for index, line := range lines {
				tone := []ui.Color{pal.accent, pal.text, pal.changed, pal.addedFg, pal.text}[index]
				ui.Row(context).Height(max(29, size*1.5)).Padding(0, 20).AlignItems(ui.Center).Children(func() {
					ui.Text(context, line).Font(font).FontSize(size).TextColor(tone).SingleLine().Ellipsis("…").MinWidth(0)
				})
			}
		})
		heading(prefSection("fontDisplay"))
	}
}

func previewDiffFile() *diffFile {
	return &diffFile{
		old: diffSide{lines: []string{"func load(id int) {", "  cache.Get(id)", "  log(id)  ", "  save( id )", "}", ""}},
		new: diffSide{lines: []string{"func load(id int) {", "  cache.GetAll(id)", "  log(id)", "  save(id)", "}", ""}},
	}
}

func (w *prefsWindow) diffSample(context *ui.Context, prefs settings.Prefs) {
	pal := w.pal
	width, _ := context.Size()
	split := prefs.DiffLayout == "split" || prefs.DiffLayout == "" && width > 1220
	file := previewDiffFile()
	mode := parseDiffWhitespace(prefs.DiffWhitespace)
	highlight := parseDiffHighlight(prefs.DiffHighlight)
	font := w.monoFont()
	ui.Row(context.Key("diff-sample")).Radius(settingsCardRadius).Border(1, pal.border).Background(pal.border).Clip().Gap(1).Children(func() {
		panes := 1
		if split {
			panes = 2
		}
		for pane := range panes {
			ui.Column(context).Grow(1).Basis(0).MinWidth(0).Clip().Background(pal.editor).Padding(10, 0).Children(func() {
				line := func(index int, added, changed bool) {
					tone, fill, sign := pal.text, ui.Transparent, " "
					if changed {
						tone, sign = pal.dangerFg, "−"
						if added {
							tone, sign = pal.addedFg, "+"
						}
						fill = tone.Alpha(.09)
					}
					ui.Row(context).Height(23).Padding(0, 8).Background(fill).AlignItems(ui.Center).Children(func() {
						part := func(text string, marked bool) {
							if text == "" {
								return
							}
							label := ui.Text(context, text).Font(font).FontSize(13).TextColor(tone).SingleLine().Shrink(0)
							if marked {
								label.Background(tone.Alpha(.22))
							}
						}
						ui.Text(context, strconv.Itoa(40+index)).Font(font).FontSize(12).Width(22).Shrink(0).TextColor(pal.muted)
						ui.Text(context, sign).Font(font).FontSize(13).Width(16).Shrink(0).TextColor(tone)
						if index == 5 {
							part("↵", false)
							return
						}
						text := file.side(added).lines[index]
						start := 0
						if changed {
							for _, span := range diffSpans(file, added, index, index, highlight) {
								part(text[start:span.Start], false)
								part(strings.ReplaceAll(text[span.Start:span.End], " ", "·"), true)
								start = span.End
							}
						}
						part(text[start:], false)
					})
				}
				if prefs.DiffContext > 0 {
					line(0, false, false)
				}
				for index := 1; index <= 3; index++ {
					if normalizeDiffLine(file.old.lines[index], mode) == normalizeDiffLine(file.new.lines[index], mode) {
						if index <= 1+prefs.DiffContext || mode != whitespaceBlank && 5-index <= prefs.DiffContext {
							line(index, true, false)
						}
						continue
					}
					if pane == 0 {
						line(index, false, true)
					}
					if !split || pane == 1 {
						line(index, true, true)
					}
				}
				if prefs.DiffContext > 0 && (mode != whitespaceBlank || prefs.DiffContext >= 3) {
					line(4, true, false)
				}
				if mode != whitespaceBlank {
					if split && pane == 0 {
						ui.Box(context).Height(23)
					} else {
						line(5, true, true)
					}
				}
			})
		}
	})
}

func (w *prefsWindow) previewChoices(context *ui.Context, key string) {
	pal := w.pal
	appearance := key == "appearance"
	options := []string{"left", "", "right"}
	if appearance {
		options = []string{"light", "dark", ""}
	}
	var current string
	json.Unmarshal(w.m.s.Prefs.Raw(key), &current)
	ui.Text(context, prefTitle(key)).FontSize(17).FontWeight(600).TextColor(pal.text)
	ui.Row(context.Key(key)).Gap(16).FillWidth().Children(func() {
		for index, option := range options {
			selected := current == option
			label := prefOption(key, option)
			tile := w.first(ui.ButtonBase(context.Key("option-"+option)).Grow(1).Basis(0).MinWidth(0).Height(155).Radius(12).Padding(15).Gap(10).Column().AlignItems(ui.Stretch).Background(pal.text.Alpha(.04)).Border(1, pal.border).Label(label).Cursor(ui.CursorPointer).Disabled(appearance && alwaysDark(w.m.s.Theme)))
			if selected || tile.FocusVisible() || tile.Hovered() {
				tile.BorderColor(pal.accent)
			}
			tile.Children(func() {
				ui.Row(context).FillWidth().Height(91).Radius(6).Clip().Background(pal.editor).Children(func() {
					if appearance {
						for half := range 2 {
							night := index == 1 || index == 2 && half == 1
							background := ui.RGB(255, 255, 255)
							if night {
								background = ui.RGB(32, 33, 43)
							}
							ui.Row(context).Grow(1).Basis(0).Background(background).Children(func() {
								if half == 0 {
									ui.Box(context).WidthPercent(42).Background(pal.muted.Alpha(.17))
								}
								ui.Column(context).Grow(1).Padding(13, 0, 0, 0).Gap(8).Children(func() {
									for row, tone := range []ui.Color{pal.accent, pal.changed, pal.added, pal.accent, pal.muted} {
										length := float32(100)
										if half == 1 {
											length = []float32{45, 73, 25, 58, 34}[row]
										}
										ui.Box(context).WidthPercent(length).Height(5).Background(tone.Alpha(.78))
									}
								})
							})
						}
					} else {
						panel := func() {
							element := ui.Box(context).Background(pal.accent.Alpha(.16)).Padding(9)
							if index == 1 {
								element.Height(35)
							} else {
								element.WidthPercent(32)
							}
							element.Children(func() { ui.Icon(context, iconTerminal).FontSize(16).TextColor(pal.accent) })
						}
						if index == 0 {
							panel()
						}
						ui.Column(context).Grow(1).Children(func() {
							ui.Column(context).Grow(1).Padding(14).Gap(6).Children(func() {
								for _, length := range []float32{58, 37, 48} {
									ui.Box(context).WidthPercent(length).Height(4).Radius(2).Background(pal.muted.Alpha(.18))
								}
							})
							if index == 1 {
								panel()
							}
						})
						if index == 2 {
							panel()
						}
					}
				})
				ui.Row(context).FillWidth().Gap(4).AlignItems(ui.Center).Children(func() {
					ui.Text(context, label).Grow(1).MinWidth(0).FontSize(14).TextColor(pal.text).SingleLine().Ellipsis("…").Tooltip(label)
					if selected {
						ui.Icon(context, iconCircleCheck).FontSize(16).TextColor(pal.accent)
					} else {
						ui.Box(context).Size(15, 15).Radius(8).Border(1, pal.muted)
					}
				})
			})
			if tile.Clicked() {
				raw, _ := json.Marshal(option)
				w.set(key, raw)
			}
		}
	})
}

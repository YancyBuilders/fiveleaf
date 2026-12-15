package main

import (
	"cmp"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"fiveleaf/internal/plugin"
	"fiveleaf/internal/settings"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

func supportsFormat(format plugin.FormatterContrib, language string) bool {
	return language == "*" || slices.Contains(format.Languages, language) || slices.Contains(format.Languages, "*")
}

func (w *prefsWindow) formatterUsage(context *ui.Context, provider *plugin.Plugin, warning bool) {
	if len(provider.Contributes.Formatters) == 0 {
		return
	}
	used := map[string]bool{}
	collect := func(choices map[string]string) {
		for language, id := range choices {
			for _, format := range provider.Contributes.Formatters {
				if id != "" && (id == provider.Name || id == format.ID) && supportsFormat(format, language) {
					used[language] = true
				}
			}
		}
	}
	collect(w.m.s.Formatters)
	for _, folder := range w.prefFolders() {
		if folder.f.Has("formatters") {
			collect(folder.f.Apply(w.m.s.Prefs).Formatters)
		}
	}
	if len(used) == 0 {
		return
	}
	title, ink := locales.FormatterUsed(), w.pal.muted
	if warning {
		title, ink = locales.FormatterWarn(), w.pal.modifiedFg
		ui.Row(context.Key("affected-formats")).Padding(12).Gap(10).Radius(10).Wrap().AlignItems(ui.Center).Background(ink.Alpha(.08)).Children(func() {
			ui.Icon(context, iconTriangleAlert).FontSize(17).TextColor(ink)
			ui.Text(context, title+" · "+strings.Join(slices.Sorted(maps.Keys(used)), ", ")).Grow(1).MinWidth(140).FontSize(13).TextColor(ink)
			if settingsAction(context.Key("choose-other"), locales.FormatterSettings(), iconExternal).Clicked() {
				w.navigate(settings.CatEditor, "formatters", nil)
			}
		})
		return
	}
	ui.Text(context.Key("formatter-usage"), title+" · "+strings.Join(slices.Sorted(maps.Keys(used)), ", ")).TextColor(ink).FontSize(12)
}

func (w *prefsWindow) formatterControls(context *ui.Context, choices map[string]string, detail *plugin.Plugin, apply func(any)) {
	w.formatterRows(context, choices, detail, apply, "")
}

func (w *prefsWindow) formattingPage(context *ui.Context, scope *prefFolder) {
	prefs := w.m.s.Prefs
	if scope != nil {
		prefs = scope.f.Apply(prefs)
	}
	save, _ := settings.FieldOf("formatOnSave")
	formats, _ := settings.FieldOf("formatters")
	apply := func(value any) {
		raw, err := json.Marshal(value)
		if err != nil {
			w.errors = append(w.errors, err.Error())
			return
		}
		if scope != nil {
			w.setFolder(scope, formats.Key, raw)
		} else {
			w.set(formats.Key, raw)
		}
	}
	w.card(context, "format-behavior", func() {
		w.row(context, save, scope)
		ui.Column(context).Padding(0, 21).Children(func() { w.formatterRows(context, prefs.Formatters, nil, apply, "default") })
	})
	ui.Row(context.Key("languages")).Padding(12, 0, 0, 0).Gap(10).Wrap().AlignItems(ui.Center).Children(func() {
		ui.Text(context, locales.PrefsByLanguage()).FontSize(17).FontWeight(600).TextColor(w.pal.text)
		if scope != nil {
			status := locales.PrefsInherited()
			if scope.f.Has(formats.Key) {
				status = locales.PrefsOverridden()
			}
			ui.Text(context, status).FontSize(12).TextColor(w.pal.muted)
		}
		ui.Spacer(context)
		w.resetButton(context, formats, scope, prefChanged(w.m.s.Prefs, scope, formats.Key))
		if w.iconButton(context, "json", iconPencil, locales.PrefsEditInJSON(), w.pal.accent, false) {
			w.editSettingsJSON(scope)
		}
		if settingsAction(context.Key("manage"), locales.FormatterManage(), iconExternal).TextColor(w.pal.accent).Clicked() {
			w.openFormatterPlugins()
		}
	})
	w.card(context, "by-language", func() {
		ui.Column(context).Padding(0, 21).Children(func() { w.formatterRows(context, prefs.Formatters, nil, apply, "languages") })
	})
}

func (w *prefsWindow) openFormatterPlugins() {
	w.folder = ""
	w.navigate(settings.CatPlugins, "", nil)
	w.plugins.filters = pluginFilters{kind: slices.IndexFunc(pluginCategories, func(category pluginCategory) bool { return category.id == "formatters" })}
	w.plugins.listScroll.Y = 0
}

func (w *prefsWindow) formatterRows(context *ui.Context, choices map[string]string, detail *plugin.Plugin, apply func(any), part string) {
	providers := plugins.enabled()
	languages := map[string]bool{"*": true}
	if detail == nil {
		for language := range choices {
			languages[language] = true
		}
	}
	sources := providers
	if detail != nil {
		sources = []*plugin.Plugin{detail}
	}
	for _, provider := range sources {
		for _, format := range provider.Contributes.Formatters {
			for _, language := range format.Languages {
				languages[language] = true
			}
		}
	}
	if part == "languages" {
		delete(languages, "*")
	} else if part == "default" {
		languages = map[string]bool{"*": true}
	}
	ui.Column(context.Key("formatter-list" + part)).FillWidth().Children(func() {
		if len(languages) == 0 {
			ui.Text(context, locales.PrefsNoFormatters()).Padding(24, 0).TextColor(w.pal.muted)
		}
		for position, language := range slices.Sorted(maps.Keys(languages)) {
			label := language
			if language == "*" {
				label = locales.FormatterPreferred()
			}
			ids := []string{""}
			labels := []string{locales.FormatterAuto()}
			current := choices[language]
			selected := 0
			for _, provider := range providers {
				for _, format := range provider.Contributes.Formatters {
					if !supportsFormat(format, language) {
						continue
					}
					id := cmp.Or(format.ID, provider.Name)
					if slices.Contains(ids, id) {
						continue
					}
					if selected == 0 && (current == id || current == provider.Name) {
						selected = len(ids)
					}
					ids = append(ids, id)
					labels = append(labels, cmp.Or(format.Title, provider.Title())+" · "+id)
				}
			}
			missing := current != "" && selected == 0
			if missing {
				selected = len(ids)
				labels = append(labels, locales.FormatterMissing()+" · "+current)
				ids = append(ids, current)
			}
			row := ui.Row(context.Key("format:" + language)).FillWidth().AlignItems(ui.Center).Gap(14)
			if detail == nil {
				row.MinHeight(70)
				if position > 0 || part == "default" {
					row.BorderWidth(1, 0, 0, 0).BorderColor(w.pal.border)
				}
			} else {
				row.MinHeight(38)
			}
			row.Children(func() {
				ink := w.pal.text
				if missing {
					ink = w.pal.modifiedFg
				}
				display := label
				if detail == nil && language != "*" {
					display = cmp.Or(map[string]string{"typescript": "TypeScript", "javascript": "JavaScript", "python": "Python", "go": "Go", "css": "CSS", "json": "JSON", "markdown": "Markdown"}[language], label)
					ext := cmp.Or(map[string]string{"typescript": "ts", "javascript": "js", "python": "py", "markdown": "md", "typescriptreact": "tsx", "javascriptreact": "jsx"}[language], language)
					glyph, tone := fileIconForTheme(w.pal, w.m.s.IconTheme, "sample."+ext)
					if glyph == iconFile {
						glyph = iconFileCode
						tone = w.pal.changed
						if language == "json" || language == "javascript" {
							glyph = iconBraces
							tone = w.pal.modifiedFg
						}
					}
					ui.Box(context).Size(38, 38).Center().Radius(11).Background(tone.Alpha(.12)).Children(func() { ui.Icon(context, glyph).FontSize(19).TextColor(tone) })
				}
				ui.Text(context, display).FontSize(15).Grow(1).Basis(0).MinWidth(0).SingleLine().Ellipsis("…").TextColor(ink).Tooltip(label)
				picker := w.settingsField(ui.ButtonBase(context.Key("choice")).Label(prefTitle("formatters")+": "+label).WidthPercent(62).Padding(0, 10).AlignItems(ui.Center).Disabled(len(ids) == 1).Cursor(ui.CursorPointer))
				if detail == nil {
					picker.MaxWidth(198).Height(34)
				}
				picker.Children(func() {
					caption := labels[selected]
					if part != "" && !missing {
						caption, _, _ = strings.Cut(caption, " · ")
					}
					ui.Text(context, caption).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").TextColor(ink).Tooltip(labels[selected])
					chevron(context, true).FontSize(12).TextColor(w.pal.muted)
				})
				picker.Menu(func(menu *ui.Menu) {
					for index, option := range labels {
						if !menu.Item(option).Checked(index == selected).Chosen() || index == selected {
							continue
						}
						next := make(map[string]string, len(choices)+1)
						maps.Copy(next, choices)
						if index == 0 {
							delete(next, language)
						} else {
							next[language] = ids[index]
						}
						apply(next)
					}
				})
			})
		}
	})
}

package main

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"fiveleaf/locales"
)

func sidebarTeal(colors *palette) ui.Color {
	return langColor(colors, "#52d6c2", "#008e82")
}

func sidebarAmber(colors *palette) ui.Color {
	return langColor(colors, "#ffb558", "#e28930")
}

func sidebarDot(context *ui.Context, color ui.Color) {
	ui.Box(context).Size(12, 12).Radius(6).Shrink(0).Background(color.Alpha(0.12)).Center().Children(func() {
		ui.Box(context).Size(6, 6).Radius(3).Background(color)
	})
}

func (app *app) sidebarHeading(context *ui.Context, label string) ui.Element {
	metrics := app.pal.metricsOr()
	spacing := float32(1.4)
	if app.pal.sentence {
		spacing = 0
	} else {
		label = strings.ToUpper(label)
	}
	return ui.Text(context, label).FontSize(metrics.textMicro + 0.5).FontWeight(metrics.weightBold).
		LetterSpacing(spacing).TextColor(app.pal.muted).SingleLine()
}

func (app *app) sidebarProject(context *ui.Context) {
	colors := app.pal
	metrics := colors.metricsOr()
	name, location := railName(app.root)
	directory := ""
	if tab := app.activeTab(); tab != nil && strings.HasPrefix(tab.path(), app.root+string(filepath.Separator)) {
		directory = filepath.Dir(tab.path()[len(app.root)+1:])
		if directory == "." {
			directory = ""
		} else {
			location = filepath.Join(location, directory)
		}
	}
	titles := ui.Column(context.Key("sidebar-project")).Grow(1).MinWidth(0).Justify(ui.Center).Tooltip(location)
	titles.Children(func() {
		if directory == "" {
			ui.Text(context, name).FontSize(metrics.textBody).FontWeight(metrics.weightBold).TextColor(colors.text).SingleLine()
			return
		}
		app.sidebarHeading(context, name)
		folder := filepath.Base(directory)
		if parent := filepath.Dir(directory); parent != "." {
			pair := filepath.Base(parent) + " / " + folder
			measured, _ := context.MeasureText(0, ui.Span{Text: pair, Size: metrics.textSmall, Weight: metrics.weightMedium})
			if available := titles.LayoutBounds().W; available == 0 || measured <= available {
				folder = pair
			}
		}
		ui.Text(context, folder).FontSize(metrics.textSmall).FontWeight(metrics.weightMedium).TextColor(colors.text).SingleLine()
	})
}

func (app *app) sidebarStatus(context *ui.Context, width, shoulder float32, changes int) {
	if app.repository().git.repo == nil {
		return
	}
	colors := app.pal
	metrics := colors.metricsOr()
	_, height := context.Size()
	if (height-titleBarH-app.statusHeight()-app.railBottomInset())*sidebarRailMargin < metrics.row+metrics.pad {
		shoulder = 0
	}
	width += shoulder
	ui.Row(context.Key("sidebar-status")).Height(metrics.row+metrics.pad).Margin(0, 0, 0, -shoulder).Padding(0, metrics.pad).Shrink(0).
		BorderWidth(1, 0, 0, 0).BorderColor(colors.text.Alpha(0.08)).Gap(2).AlignItems(ui.Center).Children(func() {
		app.projectControls(context, true)
		text := func(value string) ui.Element {
			return ui.Text(context, value).FontSize(metrics.textMicro + 1).FontFeatures("tnum").SingleLine().TextColor(colors.muted)
		}
		if changes > 0 && width >= 205 {
			ui.Box(context).Size(1, 11).Background(colors.text.Alpha(0.12)).Margin(0, 3)
			untracked := 0
			for _, repo := range app.rootRepositoryList() {
				untracked += len(repo.groupEntries()[groupUntracked])
			}
			stat := func(color ui.Color, label string) {
				ui.Box(context).Size(5, 5).Radius(3).Background(color).Shrink(0).Margin(0, 2)
				text(label).Shrink(1).MinWidth(0)
			}
			if width < 260 && changes > untracked && untracked > 0 {
				stat(sidebarAmber(colors), locales.SidebarChanges(changes))
			} else {
				if changes > untracked {
					stat(sidebarAmber(colors), locales.SidebarTracked(changes-untracked))
				}
				if untracked > 0 {
					stat(sidebarTeal(colors), locales.SidebarUntracked(untracked))
				}
			}
		}
		if width >= 320 && app.activeEditor() != nil {
			ui.Spacer(context)
			text("UTF-8")
		}
	})
}

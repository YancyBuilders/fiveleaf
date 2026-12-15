package main

import (
	"fmt"
	"path/filepath"
	"time"

	"github.com/egoist/mygo/ui"

	"fiveleaf/internal/settings"
	"fiveleaf/locales"
)

func (d *debugState) beginConsole(file string) {
	d.started, d.ended, d.launchFile = time.Now(), time.Time{}, file
	d.consoleClosed = false
	d.consoleScroll = ui.ScrollState{}
}

func (a *app) debugLaunchBar(c *ui.Context, file string, idle, active, canContinue bool, status string) {
	p := a.pal
	ui.Row(c.Key("debug-launch")).Height(38).Padding(4, 8).Gap(4).Shrink(0).AlignItems(ui.Center).Children(func() {
		if idle {
			file = ""
			if editor := a.activeEditor(); editor != nil {
				file = editor.path
			}
		}
		name := locales.QuickOpenLabel()
		if file != "" {
			name = filepath.Base(file)
		}
		target := ui.ButtonBase(c.Key("target")).Grow(1).MinWidth(0).Height(28).Gap(5).Padding(0, 4).Radius(6).AlignItems(ui.Center).Justify(ui.Start).Label(locales.CmdGoQuickOpen()).Tooltip(file)
		if idle && (target.Hovered() || target.FocusVisible()) {
			target.Background(p.hover)
		}
		target.Children(func() {
			ui.Icon(c, iconFile).FontSize(13).TextColor(p.muted).Shrink(0)
			ui.Text(c, name).FontSize(12).FontWeight(600).TextColor(p.text).SingleLine().MinWidth(0).Ellipsis("…")
			if idle {
				chevron(c, true).FontSize(10).TextColor(p.muted).Shrink(0)
			}
		})
		if idle && target.Clicked() {
			a.post(func() { a.openQuick("") })
		}
		label, title, tint, icon, action := locales.DebugStart(), locales.LogLevelDebug(), p.addedFg, iconPlay, a.startDebug
		if !idle {
			label, title, tint, action = locales.DebugContinue(), locales.DebugContinue(), p.accent, a.debugContinue
			if !canContinue {
				label, title, icon, action = locales.DebugPause(), locales.DebugPause(), iconPause, a.debugPause
			}
		}
		if idle || active && (canContinue || status == locales.DebugRunning()) {
			ui.Row(c.Key("controls")).Height(28).Radius(7).Background(tint.Alpha(0.12)).AlignItems(ui.Center).Shrink(0).Children(func() {
				button := ui.ButtonBase(c.Key("launch")).Height(28).Padding(0, 7).Radius(7).Gap(4).AlignItems(ui.Center).Label(label).Cursor(ui.CursorPointer)
				if button.Hovered() || button.FocusVisible() {
					button.Background(tint.Alpha(0.12))
				}
				button.Children(func() {
					ui.Icon(c, icon).FontSize(13).TextColor(tint)
					ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(tint).SingleLine()
				})
				if button.Clicked() {
					a.post(action)
				}
				if idle {
					a.iconButton(c, iconChevronDown, locales.MenuOpenRecentMore(), false).Menu(func(menu *ui.Menu) {
						if menu.Item(locales.DebugRun()).Chosen() {
							a.post(a.runProgram)
						}
						if menu.Item(locales.PluginsDebugAdapters()).Chosen() {
							a.post(func() { a.host.showSettings(settings.CatPlugins, "") })
						}
					})
				}
			})
		}
		if !idle && a.iconButton(c, iconStopSquare, locales.DebugStop(), false).Clicked() {
			a.post(a.debugStop)
		}
	})
}

func (a *app) debugConsole(c *ui.Context, available float32, output, status string, started, ended time.Time) {
	d, p := &a.debug, a.pal
	maximum := max(92, available-110)
	height := a.window.ConsoleHeight
	if height == 0 {
		height = available * 0.35
	}
	height = clamp(height, 92, maximum)
	dock := ui.Column(c.Key("debug-output")).Padding(0, 8, 8, 8).MinHeight(0)
	switch {
	case d.consoleClosed:
		dock.Height(44).Shrink(0)
	case d.consoleMax:
		dock.Grow(1)
	default:
		dock.Height(height)
	}
	dock.Children(func() {
		if !d.consoleMax && !d.consoleClosed {
			ui.Box(c.Key("resize")).Height(10).Shrink(0).Center().Children(func() {
				ui.Box(c).Size(34, 3).Radius(2).Background(p.muted.Alpha(0.32))
				a.splitter(c, edgeTop, func(delta float32) {
					a.window.ConsoleHeight = clamp(height-delta, 92, maximum)
				}).Height(10)
			})
		}
		ui.Column(c.Key("console")).Grow(1).MinHeight(0).Radius(10).Border(1, p.border).Background(p.surface).Clip().Children(func() {
			ui.Row(c.Key("bar")).Height(34).Shrink(0).Padding(0, 4, 0, 9).AlignItems(ui.Center).Children(func() {
				head := ui.ButtonBase(c.Key("head")).Grow(1).Height(32).MinWidth(0).Gap(6).Justify(ui.Start).AlignItems(ui.Center).Label(locales.DebugOutput()).Expanded(!d.consoleClosed)
				head.Children(func() {
					ui.Icon(c, iconTerminal).FontSize(14).TextColor(p.text).Shrink(0)
					ui.Text(c, locales.DebugOutput()).FontSize(12).FontWeight(600).TextColor(p.text).MinWidth(0).SingleLine().Ellipsis("…")
				})
				if a.iconButton(c, iconTrash, locales.LogClear(), false).Clicked() {
					d.mu.Lock()
					d.output = ""
					d.mu.Unlock()
					d.consoleScroll = ui.ScrollState{}
				}
				icon, label := iconMaximize, locales.PanelMaximize()
				if d.consoleMax {
					icon, label = iconMinimize, locales.PanelRestore()
				}
				if a.iconButton(c, icon, label, false).Clicked() {
					d.consoleMax, d.consoleClosed = !d.consoleMax, false
				}
				toggle := ui.ButtonBase(c.Key("toggle")).Size(20, 26).Center().Expanded(!d.consoleClosed).Label(locales.DebugOutput())
				toggle.Children(func() { chevron(c, !d.consoleClosed).FontSize(12).TextColor(p.muted) })
				if head.Clicked() || toggle.Clicked() {
					d.consoleClosed, d.consoleMax = !d.consoleClosed, false
					a.invalidate()
				}
			})
			if d.consoleClosed {
				return
			}
			ui.Box(c).Height(1).Background(p.border).Shrink(0)
			ui.Scroll(c.Key("logs")).Grow(1).MinHeight(0).TrackScroll(&d.consoleScroll).Children(func() {
				tint := p.text
				if output == "" {
					output, tint = locales.DebugNoOutput(), p.muted
				}
				ui.Text(c, output).Font(a.settings.FontFamily).FontSize(11).TextColor(tint).Selectable().LineHeight(1.5).Padding(8, 10)
			})
			if !started.IsZero() {
				tint := p.muted
				if ended.IsZero() {
					ended = time.Now()
					tint = p.accent
					if !ended.Before(d.consoleTick) {
						d.consoleTick = ended.Add(time.Second - ended.Sub(started)%time.Second)
						time.AfterFunc(d.consoleTick.Sub(ended), a.invalidate)
					}
				}
				seconds := int(ended.Sub(started).Seconds())
				ui.Row(c.Key("status")).Height(30).Shrink(0).Padding(0, 10).Gap(6).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(p.border).Children(func() {
					ui.Box(c).Size(7, 7).Radius(4).Background(tint).Shrink(0)
					ui.Text(c, status).FontSize(11).TextColor(p.muted).Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(status)
					ui.Text(c, fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)).FontSize(11).FontFeatures("tnum").TextColor(p.muted).Shrink(0)
				})
			}
		})
	})
}

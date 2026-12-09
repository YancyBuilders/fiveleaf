package main

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/ui"

	"fiveleaf/locales"
)

type markdownPictureOverlay struct {
	view    viewer
	name    string
	focused bool
}

func (d *editor) livePictureAt(x, y float32) liveHit {
	for _, hit := range d.liveHits {
		if hit.picture != nil && hit.r.Contains(x, y) {
			return hit
		}
	}
	return liveHit{}
}

func (a *app) livePictureActions(c *ui.Context, d *editor, snap ui.TextSnapshot, picture liveHit) {
	r, p := picture.r, a.pal
	left, top := max(r.X, r.X+r.W-32), max(0, min(r.Y+6, r.Y+r.H-26))
	ui.Row(c.Key("picture-actions")).Absolute().Left(left).Top(top).Padding(2).Radius(6).
		Background(p.chrome.Alpha(0.92)).Border(1, p.border).KeepFocus().
		HandleInput(func(ev ui.InputEvent) bool { return a.scrollLiveBlock(d, ev) }).Children(func() {
		if a.smallButton(c, iconFileCode, locales.MarkdownEdit()) && d.buf.Version() == snap.Version() {
			a.setLive(d, false)
			d.goToLine(snap.LineAt(picture.at)+1, 1)
		}
	})
}

func (a *app) openMarkdownImage(r markdownInline) {
	name := strings.TrimSpace(r.text)
	if name == "" {
		name = filepath.Base(r.image)
	}
	a.markdownPicture = &markdownPictureOverlay{
		view: viewer{src: r.bitmap, w: r.w, h: r.h, loaded: true, fitEnlarge: true},
		name: name,
	}
	a.invalidate()
}

func (a *app) markdownPictureOverlayView(c *ui.Context) {
	picture := a.markdownPicture
	if picture == nil {
		return
	}
	p, v := a.pal, &picture.view
	ui.Overlay(c, func() {
		back := a.dialogBack(c)
		back.Children(func() {
			box := a.floating(c, ui.Column(c).Grow(1).AlignSelf(ui.Stretch).Margin(titleBarH+8, 24, 24, 24).Radius(10).Clip(), true).
				Role(ui.RoleDialog).Label(locales.ImageLabel(picture.name))
			box.Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(2).Padding(6, 8, 6, 12).Border(1, p.border).BorderWidth(0, 0, 1, 0).Children(func() {
					ui.Text(c, picture.name).FontSize(12).TextColor(p.muted).SingleLine().Grow(1)
					if a.smallButton(c, iconMinus, locales.CmdImageZoomOut()) {
						v.zoomBy(-1)
					}
					if a.smallButton(c, iconMaximize, locales.FitToView()) {
						v.zoomBy(0)
					}
					if a.smallButton(c, iconPlus, locales.CmdImageZoomIn()) {
						v.zoomBy(1)
					}
					if a.smallButton(c, iconX, locales.CloseEsc()) {
						a.markdownPicture = nil
					}
				})
				ui.Column(c).Grow(1).MinHeight(0).Children(func() { a.viewerView(c, v, picture.name) })
			})
			if !picture.focused {
				picture.focused = true
				v.pane.Focus()
			} else if box.PressedOutside() || back.OverlayShortcut(0, ui.KeyEscape) {
				a.markdownPicture = nil
			}
		})
	})
}

package main

import (
	"github.com/egoist/mygo/ui"

	"fiveleaf/internal/settings"
)

// The material belongs to the window, including when another project takes
// its place. Keeping it on the root also keeps separate windows independent.
type windowMaterialKey struct{}

type windowMaterial struct {
	enabled  bool
	frost    float32
	options  micaOptions
	backdrop micaState
	bounds   ui.Rect
}

func materialOf(c *ui.Context) *windowMaterial {
	return ui.Local(c.Root(), windowMaterialKey{}, func() windowMaterial { return windowMaterial{} })
}

func (m *windowMaterial) mica() bool { return m.enabled }

func (m *windowMaterial) configure(prefs *settings.Prefs) {
	m.enabled = prefs.MicaEnabled
	m.frost = float32(prefs.MicaFrost)
	m.options = micaOptions{hue: prefs.MicaHue, intensity: prefs.MicaIntensity, speed: prefs.MicaSpeed, frost: m.frost}
}

// All panes use one tint strength so the combined background can keep the
// requested window opacity. Their palette colors separate code from chrome.
// The palette stays opaque for selections, text and floating controls.
func (m *windowMaterial) tint(color ui.Color, opacity float32) ui.Color {
	return color.Alpha(m.frost * opacity)
}

func (m *windowMaterial) canvasColor(original ui.Color) ui.Color {
	if m.enabled {
		return ui.Transparent
	}
	return original
}

func (m *windowMaterial) insetColor(original ui.Color) ui.Color {
	if m.enabled {
		return original.Alpha(0.23 + 0.50*m.frost)
	}
	return original
}

func (m *windowMaterial) railSurface(rail ui.Element, colors *palette, translucent, external bool) {
	if !external {
		shadow := black.Alpha(0.10)
		if colors.dark {
			shadow = black.Alpha(0.25)
		}
		rail.Shadow(0, 2, 8, -3, shadow)
		if !m.mica() && !translucent {
			rail.Background(railGround(colors))
		}
	}
	rail.Draw(func(painter *ui.Painter, bounds ui.Rect) {
		radius := (min(bounds.W, bounds.H) - 1) / 2
		if radius <= 0 {
			return
		}
		angle := float32(180)
		if bounds.W > bounds.H {
			angle = 90
		}
		var contour ui.Path
		sidebarContour(&contour, bounds, radius, 0)
		painter.StrokePathGradient(&contour, 1, ui.LinearGradient{
			From: sidebarTeal(colors).Alpha(0.6), To: colors.accent.Alpha(0.72), Angle: angle, Oklab: true,
		})
	})
}

func (m *windowMaterial) glassCard(card ui.Element, p *palette, radius float32) {
	m.glassCardWithRail(card, p, radius, false, false)
}

func (m *windowMaterial) cardColors(colors *palette) (tint, veil ui.Color) {
	tint = colors.surface.Mix(white, 0.8)
	if colors.dark {
		tint = colors.chrome.Mix(ui.RGB(34, 38, 47), 0.72)
	}
	return tint, tint.Alpha(0.18 + 0.58*m.frost)
}

func (m *windowMaterial) paintGlass(painter *ui.Painter, area ui.Rect, veil ui.Color) {
	painter.ImageRegion(m.backdrop.canvas.Bitmap(), ui.Rect{}, m.bounds, ui.ImageOptions{})
	painter.Fill(area, veil, 0)
}

func sidebarGroupSurface(context *ui.Context, row ui.Element, colors *palette, overlay ui.Color) {
	material := materialOf(context)
	if !material.mica() {
		row.Background(overlay.Over(colors.editor.Mix(colors.text, 0.025)))
		return
	}
	tint, veil := material.cardColors(colors)
	row.Background(ui.Transparent).Draw(func(painter *ui.Painter, area ui.Rect) {
		if material.backdrop.canvas == nil {
			painter.Fill(area, overlay.Over(tint), 0)
			return
		}
		painter.Clip(area, 0, func() { material.paintGlass(painter, area, veil) })
		if overlay.A > 0 {
			painter.Fill(area, overlay, 0)
		}
	})
}

func (m *windowMaterial) glassCardWithRail(card ui.Element, p *palette, radius float32, besideRail, mirror bool) {
	tint, veil := m.cardColors(p)
	edge := p.text.Alpha(0.14)
	shadow := black.Alpha(0.09)
	if p.dark {
		edge = p.muted.Alpha(0.24)
		shadow = black.Alpha(0.20)
	}
	card.Radius(radius)
	if besideRail {
		card.Background(ui.Transparent).Border(1, ui.Transparent)
	} else {
		card.Background(tint).Border(1, edge).Shadow(0, 2, 8, -3, shadow)
	}
	card.Draw(func(pt *ui.Painter, bounds ui.Rect) {
		var glass func(ui.Rect)
		if m.backdrop.canvas != nil {
			glass = func(area ui.Rect) { m.paintGlass(pt, area, veil) }
		}
		if besideRail {
			drawSidebarRecess(pt, bounds, radius, tint, edge, glass, mirror)
		} else if glass != nil {
			inside := ui.Rect{X: bounds.X + 1, Y: bounds.Y + 1, W: bounds.W - 2, H: bounds.H - 2}
			pt.Clip(inside, max(0, radius-1), func() { glass(inside) })
		}
	})
}

// materialBackdrop draws before the panes, in one coordinate space. System
// glass can show through it, but the local material also works without it.
func materialBackdrop(c *ui.Context, box ui.Element, p *palette, opacity float64, still bool) ui.Element {
	m := materialOf(c)
	if !m.mica() {
		m.backdrop = micaState{}
		return box
	}
	alpha := float32(1)
	if translucentWindow(c, opacity) {
		alpha = float32(opacity)
	}
	// A tint at t over a backdrop at b has alpha t + b*(1-t).
	// Precomposing the light makes b uniform, so each surface ends at
	// exactly the requested opacity instead of getting denser per layer.
	tint := m.frost * alpha
	alpha = (alpha - tint) / (1 - tint)
	options := m.options
	return box.Draw(func(pt *ui.Painter, r ui.Rect) {
		m.bounds = r
		m.backdrop.draw(pt, r, p, options, alpha, still)
	})
}

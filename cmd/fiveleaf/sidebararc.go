package main

import (
	"math"

	"github.com/egoist/mygo/ui"
)

const (
	sidebarRailMargin = 0.10
	sidebarRailGap    = railInset
	sidebarRailDepth  = railFixedWidth/2 + sidebarRailGap
	sidebarRailEndGap = (sidebarRailDepth+1)/2 + 3
	sidebarCornerArc  = 0.55228475
)

func sidebarLeftContour(path *ui.Path, bounds ui.Rect, radius, depth float32) {
	left := bounds.X + 0.5
	top, bottom := bounds.Y+0.5, bounds.Y+bounds.H-0.5
	outer := left - depth
	handle := radius * (1 - sidebarCornerArc)
	path.MoveTo(outer+radius, bottom).
		CubeTo(outer+handle, bottom, outer, bottom-handle, outer, bottom-radius)
	if depth > 0 {
		start := bounds.H * sidebarRailMargin
		end := start + depth
		path.LineTo(outer, bottom-start).LineTo(left, bottom-end).
			LineTo(left, top+end).LineTo(outer, top+start)
	}
	path.LineTo(outer, top+radius).
		CubeTo(outer, top+handle, outer+handle, top, outer+radius, top)
}

func drawSidebarEdge(painter *ui.Painter, bounds ui.Rect, radius, depth float32, colors *palette, reduced bool) {
	phase := 0.0
	if !reduced {
		phase = 2 * math.Pi * float64(painter.Now().UnixNano()%int64(motionSidebarCycle)) / float64(motionSidebarCycle)
		painter.After(motionSidebarFrame)
	}
	accent := sidebarTeal(colors)
	shade := func(offset float64) ui.Color {
		return accent.Mix(colors.accent, float32(0.45+0.45*math.Sin(phase+offset)))
	}
	var highlight ui.Path
	sidebarLeftContour(&highlight, bounds, min(radius, bounds.W/2, bounds.H*sidebarRailMargin/2), depth)
	upper, lower := shade(-2), shade(2)
	painter.StrokePathGradient(&highlight, 1, ui.LinearGradient{Angle: 180, Stops: []ui.GradientStop{
		{Color: upper.Alpha(0.08), At: 0}, {Color: upper.Alpha(0.55), At: 0.045},
		{Color: shade(0).Alpha(0.72), At: 0.5},
		{Color: lower.Alpha(0.55), At: 0.955}, {Color: lower.Alpha(0.08), At: 1},
	}})
}

func sidebarContour(path *ui.Path, bounds ui.Rect, radius, depth float32) {
	right := bounds.X + bounds.W - 0.5
	top, bottom := bounds.Y+0.5, bounds.Y+bounds.H-0.5
	handle := radius * (1 - sidebarCornerArc)
	sidebarLeftContour(path, bounds, radius, depth)
	path.LineTo(right-radius, top).
		CubeTo(right-handle, top, right, top+handle, right, top+radius).
		LineTo(right, bottom-radius).
		CubeTo(right, bottom-handle, right-handle, bottom, right-radius, bottom).Close()
}

func paintSidebarSide(painter *ui.Painter, bounds ui.Rect, mirror bool, paint func()) {
	if mirror {
		painter.Transform(ui.Scaling(-1, 1), bounds.X+bounds.W/2, bounds.Y, paint)
	} else {
		paint()
	}
}

func drawSidebarRecess(painter *ui.Painter, bounds ui.Rect, radius float32, fill, edge ui.Color, glass func(ui.Rect), mirror bool) {
	start := bounds.H * sidebarRailMargin
	radius = min(radius, bounds.W/2, start/2)
	var contour ui.Path
	sidebarContour(&contour, bounds, radius, sidebarRailDepth)
	if glass == nil {
		paintSidebarSide(painter, bounds, mirror, func() { painter.FillPath(&contour, fill) })
	} else {
		top, bottom := bounds.Y+0.5, bounds.Y+bounds.H-0.5
		end := start + sidebarRailDepth
		inside := ui.Rect{X: bounds.X + 1, Y: bounds.Y + 1, W: bounds.W - 2, H: bounds.H - 2}
		surface := inside
		if !mirror {
			surface.X -= sidebarRailDepth
		}
		surface.W += sidebarRailDepth
		painter.Clip(surface, max(0, radius-1), func() {
			paint := func() { glass(surface) }
			painter.Clip(inside, 0, paint)
			cap := func(origin, angle float32) {
				painter.Transform(ui.Skewing(angle, 0), inside.X, origin, func() {
					painter.Clip(inside, 0, func() {
						painter.Transform(ui.Skewing(-angle, 0), inside.X, origin, paint)
					})
				})
			}
			strip := surface
			strip.W = sidebarRailDepth
			angle := float32(45)
			if mirror {
				strip.X = inside.X + inside.W
				angle = -angle
			}
			painter.Clip(strip, 0, func() {
				cap(top+end, angle)
				cap(bottom-end, -angle)
			})
		})
	}
	if edge.A != 0 {
		paintSidebarSide(painter, bounds, mirror, func() { painter.StrokePath(&contour, 1, edge) })
	}
}

package main

import (
	"math"

	"github.com/egoist/mygo/ui"
)

func subagentAvatar(context *ui.Context, child *agentSubagent, size float32) {
	colors := [...]ui.Color{ui.RGB(53, 106, 232), ui.RGB(0, 153, 175), ui.RGB(19, 151, 93)}
	style := child.avatar % len(colors)
	ui.Box(context).Size(size, size).Shrink(0).Draw(func(painter *ui.Painter, bounds ui.Rect) {
		radius := min(bounds.W, bounds.H) / 2
		centerX, centerY := bounds.X+bounds.W/2, bounds.Y+bounds.H/2
		painter.Fill(bounds, colors[style], radius)
		ink := ui.RGB(255, 255, 255)
		var path ui.Path
		for loop := range 2 {
			for step := range 49 {
				angle := float64(step) * math.Pi / 24
				sine, cosine := math.Sincos(angle)
				horizontal, vertical := 0.56*cosine-0.25*sine, 0.49*cosine+0.29*sine
				switch style {
				case 1:
					horizontal, vertical = 0.66*sine, 0.64*sine*cosine
				case 2:
					scale := 0.54 + 0.14*math.Cos(5*angle)
					if loop == 1 {
						scale = 0.21
					}
					horizontal, vertical = scale*sine, -scale*cosine
				}
				if loop == 1 && style != 2 {
					horizontal, vertical = -vertical, horizontal
				}
				pointX, pointY := centerX+radius*float32(horizontal), centerY+radius*float32(vertical)
				if step == 0 {
					path.MoveTo(pointX, pointY)
				} else {
					path.LineTo(pointX, pointY)
				}
			}
		}
		painter.StrokePath(&path, max(1, radius*0.115), ink)
	})
}

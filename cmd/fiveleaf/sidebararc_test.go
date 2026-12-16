package main

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"

	"fiveleaf/locales"
)

func TestSidebarEdgeMotion(test *testing.T) {
	colors := lightPalette()
	for _, depth := range []float32{0, sidebarRailDepth} {
		for _, reduced := range []bool{false, true} {
			tester := ui.NewTester(func(context *ui.Context) {
				still := context.Preferences().ReduceMotion
				ui.Box(context).Fill().Background(white).Draw(func(painter *ui.Painter, bounds ui.Rect) {
					bounds.X += depth
					bounds.W -= depth
					drawSidebarEdge(painter, bounds, 10, depth, colors, still)
				})
			}, 90, 400)
			tester.SetPreferences(ui.Preferences{ReduceMotion: reduced})
			tester.Frame()
			before := micaSnapshot(tester)
			tester.Advance(motionSidebarCycle / 4)
			after := tester.Image()
			for _, point := range [][2]int{{0, 20}, {int(depth), 200}, {0, 380}} {
				first, last := before.RGBAAt(point[0], point[1]), after.RGBAAt(point[0], point[1])
				if first == before.RGBAAt(80, 20) || (first == last) != reduced {
					test.Errorf("edge at %v depth %v reduced %v: %v to %v", point, depth, reduced, first, last)
				}
			}
		}
	}
}

func TestSidebarRailArcs(t *testing.T) {
	frame, _, tester := railFixture(t, workspaceFixture(t))
	frame.m.s.WindowOpacity = 0.6
	frame.m.s.MicaAnimation = false
	tester.SetVibrancy(true)
	for _, mica := range []bool{false, true} {
		frame.m.s.MicaEnabled = mica
		for _, height := range []int{420, 511, 606, 760} {
			tester.SetSize(960, height)
			step(tester)
			image := tester.Image()
			pin, pinned := tester.Find(locales.RailUnpin())
			add, present := tester.Find(locales.CmdFileOpenFolder())
			if !pinned || !present {
				t.Fatal("missing rail controls")
			}
			bottom := height - int(railInset)
			background := image.RGBAAt(160, height-1).A
			if image.RGBAAt(160, bottom-1).A <= background || image.RGBAAt(160, bottom).A != background {
				t.Errorf("Mica %v at %d: sidebar bottom gap differs from rail inset", mica, height)
			}
			center := float64(pin.X + pin.W/2)
			upper, lower := float64(pin.Y+pin.H/2), float64(add.Y+add.H/2)
			const capRadius = railFixedWidth / 2
			inner := int(add.X + add.W + add.X)
			outer := int(center)
			for _, row := range []int{titleBarH + 14, bottom - 15} {
				if image.RGBAAt(outer-2, row).A == 255 || image.RGBAAt(outer+3, row).A != 255 {
					t.Errorf("Mica %v at %d: missing sidebar shoulder at row %d", mica, height, row)
				}
			}
			margin := int(math.Round(float64(bottom-titleBarH) * 0.10))
			for offset := -8; offset <= inner-outer; offset++ {
				column := outer + max(offset, 0)
				for _, row := range []int{titleBarH + margin + offset, bottom - 1 - margin - offset} {
					if image.RGBAAt(column-3, row).A == 255 || image.RGBAAt(column+3, row).A != 255 {
						t.Fatalf("Mica %v at %d: expected straight sidebar bevel near (%d,%d)", mica, height, column, row)
					}
				}
			}
			for row := int(upper) - capRadius + 2; row <= int(lower)+capRadius-2; row++ {
				delta := max(upper-float64(row)-0.5, float64(row)+0.5-lower, 0)
				column := int(center + math.Sqrt((capRadius+3)*(capRadius+3)-delta*delta))
				if image.RGBAAt(column, row).A == 255 {
					t.Fatalf("Mica %v at %d: rail and sidebar touch at (%d,%d)", mica, height, column, row)
				}
			}
			straight := margin + inner - outer
			for row := titleBarH + straight; row < bottom-straight; row++ {
				if image.RGBAAt(inner-1, row).A == 255 || image.RGBAAt(inner+1, row).A != 255 {
					t.Fatalf("Mica %v at %d: unequal rail margins at row %d", mica, height, row)
				}
			}
		}
	}
}

package main

import (
	"math"

	"github.com/egoist/mygo/ui"
)

type tablePan struct {
	columns []float32
	width   float32
	total   float32
	offset  float32
}

func (preview *markdownPreview) tablePan(first int) *tablePan {
	if preview.tablePans == nil {
		preview.tablePans = make(map[int]*tablePan)
	}
	if preview.tablePans[first] == nil {
		preview.tablePans[first] = &tablePan{}
	}
	return preview.tablePans[first]
}

func (pan *tablePan) fit(columns []float32, size, width float32) {
	var minimum, natural float32
	limit := size * 9
	for _, column := range columns {
		minimum += min(column, limit)
		natural += column
	}
	pan.total, pan.width = clamp(width, minimum, natural), width
	pan.move(0)
	if cap(pan.columns) < len(columns) {
		pan.columns = make([]float32, len(columns))
	}
	pan.columns = pan.columns[:len(columns)]
	share := float32(1)
	if natural > minimum {
		share = (pan.total - minimum) / (natural - minimum)
	}
	for index, column := range columns {
		base := min(column, limit)
		pan.columns[index] = base + (column-base)*share
	}
}

func (pan *tablePan) move(delta float32) {
	pan.offset = clamp(pan.offset+delta, 0, max(0, pan.total-pan.width))
}

func (pan *tablePan) scroll(event ui.InputEvent) bool {
	if event.Kind != ui.InputScroll || pan.total <= pan.width {
		return false
	}
	delta := event.DX
	if event.Mods&ui.Shift != 0 && delta == 0 {
		delta = event.DY
	} else if math.Abs(float64(delta)) <= math.Abs(float64(event.DY)) {
		return false
	}
	pan.move(delta)
	return true
}

func (pan *tablePan) reveal(column int) {
	if column < 0 || column >= len(pan.columns) {
		return
	}
	var left float32
	for _, width := range pan.columns[:column] {
		left += width
	}
	pan.offset = min(left, max(pan.offset, left+pan.columns[column]-pan.width))
}

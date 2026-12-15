package main

import (
	"strconv"
	"strings"

	"fiveleaf/internal/highlight"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

type agentDiffSection struct {
	path string
	end  int
}

type agentCodePreview struct {
	text, path, family string
	size               float32
	pal                *palette
	summary            *agentChangeSummary
	spans              []ui.Span
	signs              []byte
}

func (preview *agentCodePreview) appendLine(line highlight.Line) {
	if len(preview.spans) > 0 {
		preview.spans[len(preview.spans)-1].Text += "\n"
	}
	spans := previewSpans(line, preview.pal, preview.family, preview.size, 0, "")
	if len(spans) == 0 {
		spans = []ui.Span{{}}
	}
	preview.spans = append(preview.spans, spans...)
}

func (preview *agentCodePreview) highlight() {
	if preview.summary == nil {
		for _, line := range highlight.Lex(highlight.Lexer(preview.path), preview.text) {
			preview.appendLine(line)
		}
		return
	}
	start := 0
	for _, section := range preview.summary.sections {
		lines := strings.Split(preview.text[start:section.end], "\n")
		start = section.end + 1
		var before, after []string
		for _, line := range lines {
			if line[0] == '-' {
				before = append(before, line[2:])
			} else {
				after = append(after, line[2:])
			}
		}
		lexer := highlight.Lexer(section.path)
		deleted := highlight.Lex(lexer, strings.Join(before, "\n"))
		inserted := highlight.Lex(lexer, strings.Join(after, "\n"))
		for _, line := range lines {
			preview.signs = append(preview.signs, line[0])
			if line[0] == '-' {
				preview.appendLine(deleted[0])
				deleted = deleted[1:]
			} else {
				preview.appendLine(inserted[0])
				inserted = inserted[1:]
			}
		}
	}
}

func (preview *agentCodePreview) paintDiff(painter *ui.Painter, bounds ui.Rect, offset, lineHeight, gutter float32, marks bool) {
	pal := preview.pal
	first := max(0, int(-offset/lineHeight))
	last := min(len(preview.signs), int((bounds.H-offset)/lineHeight)+1)
	painter.Clip(bounds, 0, func() {
		for index := first; index < last; index++ {
			tone, ink, sign := pal.added, pal.addedFg, "+"
			if preview.signs[index] == '-' {
				tone, ink, sign = pal.removed, pal.removedFg, "−"
			}
			row := ui.Rect{X: bounds.X, Y: bounds.Y + offset + float32(index)*lineHeight, W: bounds.W, H: lineHeight}
			if !marks {
				painter.Fill(row, tone.Alpha(0.12), 0)
				continue
			}
			row.W = gutter
			painter.Fill(row, tone.Alpha(0.16).Over(pal.editor), 0)
			number := ui.Span{Text: strconv.Itoa(preview.summary.numbers[index]), Color: pal.muted, Font: preview.family, Size: preview.size - 2}
			nw, nh := painter.MeasureText(0, number)
			painter.RichText(row.X+gutter-preview.size*2-nw, row.Y+(lineHeight-nh)/2, 0, number)
			mark := ui.Span{Text: sign, Color: ink, Font: preview.family, Size: preview.size, Weight: 600}
			width, height := painter.MeasureText(0, mark)
			painter.RichText(row.X+gutter-(preview.size+width)/2, row.Y+(lineHeight-height)/2, 0, mark)
		}
	})
}

func (a *app) agentToolCodeBlock(context *ui.Context, pal *palette, key, title, text, path string, height float32, summary *agentChangeSummary) {
	metrics := pal.metricsOr()
	label := locales.AgentTools() + ": " + title
	block := ui.Column(context.Key(key)).FillWidth().MinWidth(0).Radius(metrics.radius).Clip().
		Background(pal.editor).Border(1, pal.border).Label(label)
	if summary != nil {
		block.Radius(0).Border(0, pal.border)
	}
	block.Children(func() {
		body, _ := agentVisibleText(text, 8*1024)
		size := max(float32(14), metrics.textBody)
		lineHeight := float32(int(size*1.8 + 0.5))
		left := metrics.inset
		viewport := ui.ScrollBoth(context.Key("lines")).FillWidth().MinWidth(0).MaxHeight(height).Label(label)
		preview := ui.Local(viewport, "syntax", func() agentCodePreview { return agentCodePreview{} })
		if preview.text != body || preview.path != path || preview.summary != summary || preview.pal != pal || preview.family != a.settings.FontFamily || preview.size != size {
			*preview = agentCodePreview{text: body, path: path, summary: summary, pal: pal, family: a.settings.FontFamily, size: size}
			if path != "" || summary != nil {
				preview.highlight()
			}
		}
		if summary != nil {
			gutter := size * 4.6
			for _, number := range summary.numbers {
				if number >= 1000 {
					gutter = max(gutter, size*(2.6+0.65*float32(len(strconv.Itoa(number)))))
				}
			}
			left += gutter
			scroll := ui.Local(viewport, "diff-scroll", func() ui.ScrollState { return ui.ScrollState{} })
			viewport.TrackScroll(scroll).Draw(func(painter *ui.Painter, bounds ui.Rect) {
				preview.paintDiff(painter, bounds, -scroll.Y, lineHeight, gutter, false)
			}).DrawOver(func(painter *ui.Painter, bounds ui.Rect) {
				preview.paintDiff(painter, bounds, -scroll.Y, lineHeight, gutter, true)
			})
		}
		pad := metrics.gap
		if summary != nil {
			pad = 0
		}
		viewport.Padding(pad, metrics.inset, pad, left).Children(func() {
			if len(preview.spans) > 0 {
				ui.RichText(context, preview.spans...).Font(preview.family).FontSize(size).FixedLineHeight(lineHeight).TabSize(float32(tabWidth())).NoWrap().Selectable()
			} else {
				ui.Text(context, body).Font(preview.family).FontSize(size).FixedLineHeight(lineHeight).TextColor(pal.text).NoWrap().Selectable()
			}
		})
	})
}

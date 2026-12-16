package main

import (
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"fiveleaf/internal/highlight"
	"fiveleaf/internal/linediff"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

type agentSourceEdit struct {
	change    agentChange
	hunks     []linediff.Hunk
	start, at int
}

func prepareAgentSource(change agentChange) agentSourceEdit {
	before := strings.ReplaceAll(change.oldText, "\r\n", "\n")
	after := strings.ReplaceAll(change.newText, "\r\n", "\n")
	edit, _, _ := reloadEdit(before, after)
	end := edit.start + utf8.RuneCountInString(strings.TrimRight(edit.text, "\n"))
	return agentSourceEdit{change: change, hunks: linediff.Hunks(splitLines(before, change.existed), splitLines(after, true)), start: edit.start, at: end}
}

type agentSource struct {
	agentSourceEdit
	group          *tabGroup
	serial         uint64
	buf            *ui.TextBuffer
	hl             *highlight.Highlighter
	colors         colorCache
	lines          ui.TextLines
	scroll, across ui.ScrollState
	caret          caretPainter
	reveal         bool
	replay         *ui.TextBuffer
	started        time.Time
	shown          int
}

func (a *app) newAgentSource(group *tabGroup, path string) *agentSource {
	return &agentSource{group: group, buf: ui.NewTextBuffer(""), hl: highlight.New(highlight.Lexer(path), a.invalidate)}
}

func (source *agentSource) update(edit agentSourceEdit, follow bool) {
	source.agentSourceEdit = edit
	source.buf.Set(strings.ReplaceAll(edit.change.newText, "\r\n", "\n"))
	source.reveal = follow
	source.replay = nil
	if follow && edit.at > edit.start && len(edit.hunks) == 1 && source.buf.ByteLen() <= 1<<20 {
		source.started = time.Time{}
		source.shown = edit.start
		source.replay = ui.NewTextBuffer("")
		source.replay.Restore(source.buf.Snapshot())
		source.replay.Replace(edit.start, edit.at, "")
	}
}

func (source *agentSource) frame(now time.Time, skip bool) (*ui.TextBuffer, int) {
	if source.replay == nil {
		return source.buf, source.at
	}
	if source.started.IsZero() {
		source.started = now
	}
	duration := min(motionRailFlash, max(motionMove, time.Duration(source.at-source.start)*motionMicaFrame))
	elapsed := now.Sub(source.started)
	if skip || elapsed >= duration {
		source.replay = nil
		source.reveal = !skip
		return source.buf, source.at
	}
	next := source.start + int(float64(source.at-source.start)*float64(elapsed)/float64(duration))
	if next > source.shown {
		source.replay.Replace(source.shown, source.shown, source.buf.Slice(source.shown, next))
		source.shown = next
		source.reveal = true
	}
	return source.replay, source.shown
}

func (a *app) agentSourceView(context *ui.Context, source *agentSource) {
	pal, font := a.pal, a.font
	buffer, at := source.frame(context.Now(), !a.settings.AgentSimulateTyping || context.Preferences().ReduceMotion)
	if source.replay != nil {
		context.After(motionMicaFrame)
	}
	snap := buffer.Snapshot()
	count := snap.LineCount()
	line := snap.LineAt(at)
	label := locales.TabGroupReadOnly(source.group.name)
	path := a.relPath(source.change.path)
	a.toolBar(context, func() {
		ui.Icon(context, iconLock).FontSize(13).TextColor(pal.muted).Shrink(0)
		ui.Text(context, label).FontSize(12).TextColor(pal.muted).SingleLine().MinWidth(0).Grow(1).Ellipsis("…").Tooltip(path)
		ui.Text(context, locales.ReviewLine(line+1)).FontSize(12).FontFeatures("tnum").TextColor(pal.accent).Shrink(0)
		if a.toolButton(context, "agent-source-review", iconGitGraph, locales.AgentReviewChange()).Clicked() {
			change := source.change
			a.post(func() { a.reviewAgentChange(change) })
		}
	})
	view := source.across.Bounds(context)
	gutter := font.gutterWidth(count)
	left := gutter + gutterGap
	lineH := font.lineH
	if source.reveal && view.H > 0 {
		start, _ := snap.LineRange(line)
		x := font.width(snap.Slice(start, at))
		source.across.X = max(0, left+x+textPadR-view.W)
		top := editorPadY + float32(line)*lineH
		if top < source.scroll.Y || top+2*lineH > source.scroll.Y+view.H {
			source.scroll.Y = max(0, top-view.H/3)
		}
		source.reveal = false
	}
	first, last := a.linesInView(geometry{lineH: lineH, n: count}, source.scroll.Y, view.H)
	first = min(first, last)
	width := view.W
	for index := first; index <= last; index++ {
		width = max(width, left+font.width(snap.Line(index))+textPadR)
	}
	ui.ScrollHorizontal(context.Key("agent-source")).TrackScroll(&source.across).Fill().Children(func() {
		area := ui.TextAreaBufferBase(context, buffer).ReadOnly(true).NoWrap().TrackLines(&source.lines).
			Font(font.family).FontSize(font.size).FontWeight(font.weight).FontFeatures(font.featureList()...).FixedLineHeight(lineH).
			TextColor(pal.text).SelectionColor(pal.selected).FillHeight().Width(width).Padding(editorPadY, textPadR, editorPadY, left).
			Label(locales.EditorLabel(path) + " · " + label).TrackScroll(&source.scroll)
		a.takeKeys(area, placeInput, func(event ui.InputEvent) bool {
			if event.Kind == ui.InputPointerDown || event.Kind == ui.InputScroll {
				source.replay = nil
				source.reveal = false
				if chat := a.agent; chat != nil && chat.preview.group == source.group {
					chat.preview.paused = chat.turn
				}
			}
			return false
		})
		if source.hl.Lexer() != nil && source.replay == nil {
			source.hl.Request(snap, first, last)
			area.TextRanges(source.colors.ranges(source.hl, pal, snap, first, last, font.bold())...)
		}
		area.Draw(func(painter *ui.Painter, bounds ui.Rect) {
			for _, hunk := range source.hunks {
				if hunk.B > last {
					break
				}
				if hunk.B+hunk.BLen < first {
					continue
				}
				top := bounds.Y + editorPadY + float32(hunk.B)*lineH - source.scroll.Y
				height := float32(hunk.BLen) * lineH
				if buffer != source.buf {
					height = min(height, float32(max(0, line-hunk.B+1))*lineH)
				}
				if height > 0 {
					painter.Fill(ui.Rect{X: bounds.X, Y: top, W: bounds.W, H: height}, pal.added.Alpha(0.13), 0)
					painter.Fill(ui.Rect{X: bounds.X + source.across.X + gutter, Y: top, W: 3, H: height}, pal.added, 0)
				}
				if hunk.ALen > 0 {
					painter.Fill(ui.Rect{X: bounds.X + source.across.X + gutter, Y: top - 1, W: 10, H: 2}, pal.removed, 1)
				}
			}
		}).DrawOver(func(painter *ui.Painter, bounds ui.Rect) {
			origin := bounds.Y + editorPadY - source.scroll.Y
			glide := a.settings.SmoothCaret && !context.Preferences().ReduceMotion
			if !source.caret.glide.ok && glide && source.start != source.at {
				if start, ok := caretAt(&source.lines, source.start, 2); ok && start.Y >= source.scroll.Y && start.Y < source.scroll.Y+bounds.H {
					source.caret.glide.follow(start, painter.Now(), false)
				}
			}
			source.caret.paint(painter, painter.Now(), &source.lines, at, 2, bounds.X+left, origin, pal.accent, glide, a.frame)
			x := bounds.X + source.across.X
			painter.Fill(ui.Rect{X: x, Y: bounds.Y, W: gutter, H: bounds.H}, pal.editor, 0)
			for index := first; index <= last; index++ {
				ink := pal.gutter
				if index == line {
					ink = pal.accent
				}
				span := ui.Span{Text: strconv.Itoa(index + 1), Font: font.family, Size: font.size, Color: ink}
				textWidth, height := painter.MeasureText(0, span)
				painter.RichText(x+gutter-10-textWidth, origin+float32(index)*lineH+(lineH-height)/2, 0, span)
			}
		})
	})
}

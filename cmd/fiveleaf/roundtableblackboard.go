package main

import (
	"fmt"
	"strings"

	"fiveleaf/internal/roundtable"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

// blackboardView is a projection of the persisted tasks. It never introduces
// a second source of truth: editing a role or reopening the meeting rebuilds
// the same rows from the transcript.
func (w *roundtableWindow) blackboardView(c *ui.Context, snapshot roundtable.Snapshot) {
	p := w.pal
	board := roundtable.BuildBlackboard(snapshot)
	ui.Scroll(c.Key("blackboard")).FillWidth().Grow(1).MinHeight(0).Padding(14, 18, 22, 18).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(920).AlignSelf(ui.Center).Gap(12).Children(func() {
			if board.Goal == "" && len(board.Rows) == 0 {
				ui.Text(c, locales.RoundtableBlackboardEmpty()).FontSize(12.5).TextColor(p.muted)
				return
			}
			if board.Goal != "" {
				w.blackboardCard(c, "goal", locales.RoundtableBlackboardGoal(), board.Goal, "")
			}
			if board.Decision != "" {
				w.blackboardCard(c, "decision", locales.RoundtableBlackboardDecision(), board.Decision, board.DecisionBy)
			}
			if len(board.Conflicts) != 0 {
				ui.Column(c.Key("conflicts")).FillWidth().MinWidth(0).Gap(5).Children(func() {
					ui.Text(c, locales.RoundtableBlackboardConflicts(len(board.Conflicts))).FontSize(11).FontWeight(600).TextColor(p.modifiedFg)
					for index, conflict := range board.Conflicts {
						ink, tint := p.modifiedFg, p.modifiedFg.Alpha(0.08)
						if conflict.Status == roundtable.ConflictResolved {
							ink, tint = p.addedFg, p.addedFg.Alpha(0.08)
						} else if conflict.Status == roundtable.ConflictDeferred {
							ink, tint = p.muted, p.muted.Alpha(0.08)
						}
						ui.Row(c.Key(fmt.Sprintf("conflict:%d", index))).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Padding(7, 9).Radius(6).Background(tint).Children(func() {
							meetingChip(c, conflictStatusLabel(conflict.Status), ink, ink.Alpha(0.12))
							ui.Text(c, conflict.Text).FillWidth().MinWidth(0).FontSize(12).TextColor(p.text).Tooltip(conflict.Source)
						})
						for positionIndex, position := range conflict.Positions {
							ui.Row(c.Key(fmt.Sprintf("position:%d:%d", index, positionIndex))).FillWidth().MinWidth(0).Gap(6).Padding(1, 18).AlignItems(ui.Start).Children(func() {
								ui.Text(c, position.Instance).WidthPercent(28).MaxWidth(190).Shrink(0).FontSize(9.5).TextColor(p.faint).SingleLine().Tooltip(position.Instance)
								ui.Column(c).FillWidth().MinWidth(0).Gap(2).Children(func() {
									ui.Text(c, position.Claim).FillWidth().MinWidth(0).FontSize(11.5).TextColor(p.text)
									if position.Evidence != "" {
										ui.Text(c, position.Evidence).FillWidth().MinWidth(0).FontSize(10.5).TextColor(p.muted).MaxLines(3)
									}
								})
							})
						}
					}
				})
			}
			if len(board.Open) != 0 {
				ui.Column(c.Key("open-questions")).FillWidth().MinWidth(0).Gap(5).Children(func() {
					ui.Text(c, locales.RoundtableBlackboardOpen(len(board.Open))).FontSize(11).FontWeight(600).TextColor(p.muted)
					for _, question := range board.Open {
						ui.Text(c.Key(question), question).FillWidth().MinWidth(0).FontSize(12).TextColor(p.text)
					}
				})
			}
			if len(board.Rows) != 0 {
				ui.Text(c, locales.RoundtableBlackboardFindings()).FontSize(11).FontWeight(600).TextColor(p.muted).Padding(4, 0, 0, 0)
				for _, row := range board.Rows {
					entry := ui.Column(c.Key(row.Instance)).FillWidth().MinWidth(0).Gap(4).Padding(9, 10).Radius(7).Border(1, p.border)
					entry.Children(func() {
						ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
							meetingChip(c, row.Phase, p.accent, p.accent.Alpha(0.09))
							ui.Text(c, row.Name).FontSize(12).FontWeight(600).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
							if row.Instance != "" {
								ui.Text(c, row.Instance).FontSize(9.5).FontFeatures("tnum").TextColor(p.muted).SingleLine().Shrink(0).Tooltip(row.Instance)
							}
						})
						text := strings.TrimSpace(row.Text)
						if text != "" {
							ui.Text(c, text).FillWidth().FontSize(12.5).TextColor(p.text).MaxLines(6)
						}
					})
				}
			}
		})
	})
}

func conflictStatusLabel(status string) string {
	switch status {
	case roundtable.ConflictResolved:
		return locales.RoundtableBlackboardConflictResolved()
	case roundtable.ConflictDeferred:
		return locales.RoundtableBlackboardConflictDeferred()
	default:
		return locales.RoundtableBlackboardConflictOpen()
	}
}

func (w *roundtableWindow) blackboardCard(c *ui.Context, key, title, text, by string) {
	p := w.pal
	ui.Column(c.Key(key)).FillWidth().MinWidth(0).Gap(4).Padding(9, 10).Radius(7).Background(materialOf(c).insetColor(p.panel)).Border(1, p.border).Children(func() {
		ui.Row(c).FillWidth().Gap(6).Children(func() {
			ui.Text(c, title).FontSize(10.5).FontWeight(600).TextColor(p.muted).Grow(1)
			if by != "" {
				ui.Text(c, by).FontSize(10).TextColor(p.muted).SingleLine()
			}
		})
		ui.Text(c, text).FillWidth().FontSize(12.5).TextColor(p.text).MaxLines(5)
	})
}

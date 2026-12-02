package main

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"fiveleaf/internal/roundtable"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

// evidenceView lists the traceable records behind a plan: each step's output,
// checks, files and tool calls. It is read-only evidence, not a second plan.
func (w *roundtableWindow) evidenceView(c *ui.Context, snapshot roundtable.Snapshot) {
	p := w.pal
	rows := roundtable.BuildEvidence(snapshot)
	ui.Scroll(c.Key("evidence-view")).FillWidth().Grow(1).MinHeight(0).Padding(14, 18, 22, 18).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(960).AlignSelf(ui.Center).Gap(10).Children(func() {
			stats := roundtable.BuildRoleStats(snapshot)
			if snapshot.Plan != nil && snapshot.Plan.Quality != nil {
				label := locales.RoundtableQualityPassed()
				ink := p.addedFg
				if !snapshot.Plan.Quality.Passed {
					label = locales.RoundtableQualityFailed(strings.Join(snapshot.Plan.Quality.Errors, "；"))
					ink = p.dangerFg
				}
				ui.Text(c, label).FontSize(11).TextColor(ink).LineHeight(1.35)
			}
			if snapshot.Plan != nil && snapshot.Plan.Review.Reviewer != "" {
				label := locales.RoundtableReviewPending(snapshot.Plan.Review.Reviewer)
				ink := p.muted
				if snapshot.Plan.Review.Text != "" {
					if snapshot.Plan.Review.Passed {
						label, ink = locales.RoundtableReviewPassed(snapshot.Plan.Review.Reviewer), p.addedFg
					} else {
						label, ink = locales.RoundtableReviewFailed(snapshot.Plan.Review.Reviewer), p.dangerFg
					}
				}
				ui.Text(c, label).FontSize(11).TextColor(ink).LineHeight(1.35)
				if snapshot.Plan.Review.Text != "" {
					ui.Text(c, snapshot.Plan.Review.Text).FontSize(10.5).TextColor(p.muted).MaxLines(4)
				}
				if len(snapshot.Plan.Review.Scores) != 0 {
					ui.Text(c, reviewScoreLine(snapshot.Plan.Review.Scores)).FontSize(10).TextColor(p.faint).SingleLine()
				}
			}
			if len(stats) != 0 {
				w.roleStats(c, stats)
			}
			if len(rows) == 0 {
				ui.Text(c, locales.RoundtableEvidenceEmpty()).FontSize(12.5).TextColor(p.muted)
				return
			}
			for _, row := range rows {
				key := "evidence:" + row.StepID
				if row.MessageID != "" {
					key += ":" + row.MessageID
				} else if row.Attempt > 0 {
					key += fmt.Sprintf(":attempt-%d", row.Attempt)
				}
				card := ui.Column(c.Key(key)).FillWidth().MinWidth(0).Gap(4).Padding(9, 10).Radius(7).Border(1, p.border)
				card.Children(func() {
					ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
						meetingChip(c, cmp.Or(row.Status, roundtable.StepWaiting), p.accent, p.accent.Alpha(0.09))
						ui.Text(c, row.StepID).FontSize(12).FontWeight(600).TextColor(p.text).Grow(1).MinWidth(0)
						if row.Attempt > 0 {
							ui.Text(c, fmt.Sprintf("#%d", row.Attempt)).FontSize(9.5).TextColor(p.faint).Shrink(0)
						}
						if row.OwnerVersion > 0 {
							ui.Text(c, fmt.Sprintf("v%d", row.OwnerVersion)).FontSize(9.5).TextColor(p.faint).Shrink(0)
						}
						if row.Gate != "" {
							ui.Text(c, row.Gate).FontSize(9.5).TextColor(p.muted).Shrink(0).Tooltip(row.Gate)
						}
						ui.Text(c, row.RoleID).FontSize(9.5).TextColor(p.muted).SingleLine().Shrink(0).Tooltip(row.RoleID)
					})
					if row.MessageID != "" {
						ui.Text(c, locales.RoundtableEvidenceSource(row.MessageID)).FontSize(10).TextColor(p.faint).SingleLine().Tooltip(row.MessageID)
					}
					if row.Instance != "" {
						ui.Text(c, row.Instance).FontSize(9.5).TextColor(p.faint).SingleLine().Tooltip(row.Instance)
					}
					if row.Input != "" {
						ui.Text(c, locales.RoundtableEvidenceInput(row.Input)).FontSize(9.5).TextColor(p.faint).MaxLines(2).Tooltip(row.Input)
					}
					if row.Text != "" {
						ui.Text(c, row.Text).FillWidth().FontSize(12).TextColor(p.text).MaxLines(4)
					}
					for _, check := range row.Checks {
						ink := p.addedFg
						label := locales.RoundtablePlanCheckPassed()
						if !check.Passed {
							ink, label = p.dangerFg, locales.RoundtablePlanCheckFailed()
						}
						ui.Row(c.Key("check:" + check.CheckID)).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
							meetingChip(c, label, ink, ink.Alpha(0.09))
							ui.Text(c, check.Detail).FontSize(10.5).TextColor(p.muted).Grow(1).MinWidth(0).SingleLine().Tooltip(check.Detail)
						})
					}
					if len(row.Files) != 0 {
						var paths []string
						for _, file := range row.Files {
							paths = append(paths, file.Path)
						}
						ui.Text(c, locales.RoundtableEvidenceFiles(strings.Join(paths, ", "))).FontSize(10.5).TextColor(p.muted)
						for _, file := range row.Files {
							path := w.a.resolvePath(file.Path)
							if !isMarkdownPath(path) || !evidencePathAllowed(w.a.root, path) {
								continue
							}
							button := ui.ButtonBase(c.Key("evidence-file:" + row.StepID + ":" + file.Path)).AlignSelf(ui.Start).MaxWidthPercent(100).MinWidth(0).AlignItems(ui.Center).
								Label(file.Path).Tooltip(path).Cursor(ui.CursorPointer)
							if button.Hovered() {
								button.Background(p.hover)
							}
							button.Children(func() {
								ui.Icon(c, iconFileText).FontSize(11).TextColor(p.accent).Shrink(0)
								ui.Text(c, file.Path).FontSize(10.5).TextColor(p.accent).SingleLine().MinWidth(0)
							})
							if button.Clicked() {
								w.postWindow(func() {
									if !evidenceFileExists(w.a.root, path) {
										w.openEvidencePreview(row, file.Path)
										return
									}
									w.a.openFile(path, true)
									if editor := w.a.activeEditor(); editor != nil && editor.path == path && !editor.live && isMarkdown(editor.document) {
										w.a.setLive(editor, true)
									}
								})
							}
						}
					}
					if len(row.Tools) != 0 {
						ui.Text(c, locales.RoundtableEvidenceTools(len(row.Tools))).FontSize(10.5).TextColor(p.muted)
					}
				})
			}
		})
	})
}

func evidencePathAllowed(root, path string) bool {
	if root == "" {
		return false
	}
	relative, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(relative) && !strings.HasPrefix(relative, ".git"+string(filepath.Separator))
}

func evidenceFileExists(root, path string) bool {
	if !evidencePathAllowed(root, path) {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

func (w *roundtableWindow) openEvidencePreview(row roundtable.Evidence, relative string) {
	status := cmp.Or(row.Status, roundtable.StepWaiting)
	text := "# " + filepath.Base(relative) + "\n\n" +
		"- 路径：`" + relative + "`\n" +
		"- 步骤：`" + row.StepID + "`\n" +
		"- 角色：`" + row.RoleID + "`\n" +
		"- 状态：" + status + "\n" +
		"- 文件：尚未生成\n\n" +
		"这是计划声明的交付物；执行该步骤后，文档会写入项目并在证据页直接预览。\n"
	w.a.openGenerated(filepath.Base(relative), text)
}

func (w *roundtableWindow) roleStats(c *ui.Context, stats []roundtable.RoleStats) {
	p := w.pal
	ui.Column(c.Key("role-stats")).FillWidth().MinWidth(0).Gap(4).Padding(9, 10).Radius(7).
		Background(materialOf(c).insetColor(p.panel)).Border(1, p.border).Children(func() {
		ui.Text(c, locales.RoundtableRoleStats()).FontSize(10.5).FontWeight(600).TextColor(p.muted)
		for _, stat := range stats {
			ui.Row(c.Key(stat.RoleID)).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, roleDisplayName(stat.RoleID)).FontSize(11.5).TextColor(p.text).SingleLine().Grow(1).MinWidth(0).Tooltip(stat.RoleID)
				ui.Text(c, locales.RoundtableRoleStatValues(
					strconv.Itoa(stat.Runs), strconv.Itoa(stat.Retries), strconv.Itoa(stat.Rejected), strconv.Itoa(stat.Rewrites), strconv.Itoa(stat.Violations))).
					FontSize(10.5).TextColor(p.muted).Shrink(0)
				ui.Text(c, fmt.Sprintf("%.0f%% / %.0f%%", stat.RejectionRate()*100, stat.RewriteRate()*100)).
					FontSize(10).TextColor(p.muted).Shrink(0)
			})
		}
	})
}

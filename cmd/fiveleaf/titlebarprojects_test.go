package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"fiveleaf/locales"
)

func TestTitleBarProjects(t *testing.T) {
	hs := newHarness(t, true)
	a, tt := hs.a, hs.tt
	hs.settle()
	project := locales.ProjectPickerTitle()
	if r, ok := tt.Find(project); !ok || r.Y < 0 || r.Y+r.H > titleBarH {
		t.Fatalf("project entry is not in the title bar: %v %v", r, ok)
	}
	if _, ok := tt.Find(revealFolderLabel(shortenHome(hs.root))); ok {
		t.Fatal("the old status bar folder entry is still present")
	}
	if a.repository().worktreeLabel() != "" {
		t.Fatal("a folder without Git is presented as a worktree")
	}
	if err := tt.Click(project); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if !a.recents.open || !tt.HasText(locales.ProjectOpenLocal()) || !tt.HasText(locales.ProjectOpenRemote()) {
		t.Fatal("the project entry did not open the project picker with open-folder actions")
	}
	hs.key(0, ui.KeyEscape)
	run := hs.gitRepo()
	run("branch", "-m", "master")
	a.window.SidebarClosed = true
	hs.settleGit()
	if a.repository().worktreeLabel() != "main" || a.repository().branch() != "master" {
		t.Fatalf("main worktree and actual branch were conflated: %s / %s", a.repository().worktreeLabel(), a.repository().branch())
	}
	labels := []string{project, locales.WorktreeStatusTip("main"), locales.BranchLabel("master")}
	bounds := hs.layoutOf(labels...)
	for _, label := range labels {
		r := bounds[label]
		if r.Y < 0 || r.Y+r.H > titleBarH {
			t.Errorf("%q is not in the title bar: %v", label, r)
		}
	}
	for i := 1; i < len(labels); i++ {
		if bounds[labels[i-1]].X+bounds[labels[i-1]].W > bounds[labels[i]].X {
			t.Fatalf("project/worktree/branch order overlaps: %v", bounds)
		}
	}
	tt.Move(bounds[project].X+3, bounds[project].Y+3)
	hs.settle()
	sameLayout(t, "hovered project", bounds, hs.layoutOf(labels...))
	hs.shot("titlebar-projects")
}

func TestTitleBarProjectsFit(t *testing.T) {
	for _, platform := range []struct {
		os  string
		bar ui.TitleBar
	}{
		{"darwin", ui.TitleBar{Height: titleBarH, Left: 80}},
		{"windows", ui.TitleBar{Height: titleBarH, Right: 138}},
		{"linux", ui.TitleBar{Height: titleBarH, Right: 110}},
	} {
		t.Run(platform.os, func(t *testing.T) {
			onOS(t, platform.os)
			hs := newHarness(t, true)
			run := hs.gitRepo()
			branch := "feature/" + strings.Repeat("long-project-navigation-", 4)
			run("branch", "-m", branch)
			hs.a.window.SidebarClosed = true
			hs.settleGit()
			hs.tt.SetTitleBar(platform.bar)
			for _, width := range []int{640, 1200} {
				hs.tt.SetSize(width, 760)
				hs.settle()
				labels := []string{locales.ProjectPickerTitle(), locales.WorktreeStatusTip("main"), locales.BranchLabel(branch), locales.PrefsTitle()}
				if platform.os != "darwin" {
					labels = append(labels, locales.Menu())
				}
				bounds := hs.layoutOf(labels...)
				for i, label := range labels {
					r := bounds[label]
					if r.W < 20 || r.X < platform.bar.Left || r.X+r.W > float32(width)-platform.bar.Right || r.Y < 0 || r.Y+r.H > titleBarH {
						t.Errorf("width %d: %q overlaps window controls: %v", width, label, r)
					}
					for _, other := range labels[i+1:] {
						if overlaps(r, bounds[other]) {
							t.Errorf("width %d: %q overlaps %q: %v / %v", width, label, other, r, bounds[other])
						}
					}
				}
				hs.shot(fmt.Sprintf("titlebar-projects-%s-%d", platform.os, width))
			}
		})
	}
}

func TestSidebarRepositoryControls(test *testing.T) {
	harness := newHarness(test, true)
	run := harness.gitRepo()
	branch := "feature/" + strings.Repeat("long-name-", 6)
	run("branch", "-m", branch)
	app := harness.a
	app.settings.SidebarRight = false
	app.openFile(harness.path("internal/a/a.go"), true)
	harness.settleGit()
	worktreeLabel, branchLabel := locales.WorktreeStatusTip("main"), locales.BranchLabel(branch)
	for _, width := range []float32{160, 248, 360} {
		app.window.SidebarWidth = width
		harness.settle()
		fitsSidebar(test, harness.tt, width, []control{{worktreeLabel, iconLeast}, {branchLabel, iconLeast}})
		buttons := harness.layoutOf(worktreeLabel, branchLabel)
		worktree, current := buttons[worktreeLabel], buttons[branchLabel]
		if worktree.X > 28 || worktree.Y < 690 || worktree.Y != current.Y || worktree.X+worktree.W > current.X {
			test.Fatalf("repository controls at width %v: %v", width, buttons)
		}
	}
	if !harness.tt.HasText("internal / a") {
		test.Error("the sidebar did not show the active file's folder")
	}
	app.toggleSidebar()
	harness.settle()
	for label, bounds := range harness.layoutOf(worktreeLabel, branchLabel) {
		if bounds.Y+bounds.H > titleBarH {
			test.Errorf("%q did not return to the title bar: %v", label, bounds)
		}
	}
}

func TestTitleBarProjectsHideWithTabs(t *testing.T) {
	hs := newHarness(t, true)
	a, tt := hs.a, hs.tt
	project := locales.ProjectPickerTitle()
	before := a.titleBarProjectWidth()
	if _, ok := tt.Find(project); !ok {
		t.Fatal("the project name is missing with project tabs off")
	}
	a.settings.ProjectTabs = true
	hs.settle()
	if got := a.titleBarProjectWidth(); got != before-titleBarControlMinWidth {
		t.Errorf("project width with tabs: %v, want %v", got, before-titleBarControlMinWidth)
	}
	if _, ok := tt.Find(project); ok {
		t.Error("the project name is still in the title bar with project tabs on")
	}
	if r, ok := tt.Find(locales.PrefsTitle()); !ok || r.W < 20 {
		t.Errorf("the preferences button lost its room: %v %v", r, ok)
	}
	a.settings.ProjectTabs = false
	hs.settle()
	if got := a.titleBarProjectWidth(); got != before {
		t.Errorf("project width restored: %v, want %v", got, before)
	}
	if _, ok := tt.Find(project); !ok {
		t.Error("the project name did not come back")
	}
}

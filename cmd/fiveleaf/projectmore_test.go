package main

import (
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"fiveleaf/internal/settings"
	"fiveleaf/locales"
)

func TestRailMoreProjectsKeepsOrder(test *testing.T) {
	frame := &frame{m: &fiveleaf{s: settings.Default()}}
	frame.dock.capacity = 3
	frame.tabs = []*desktop{{}, {}, {}, {}, {}, {}}
	frame.active = frame.tabs[5]
	snapshot := slices.Clone(frame.tabs)
	visible, hidden := frame.railProjects()
	if !slices.Equal(visible, []*desktop{frame.tabs[0], frame.tabs[1], frame.active}) {
		test.Fatalf("visible projects %v", visible)
	}
	if !slices.Equal(hidden, []*desktop{frame.tabs[2], frame.tabs[3], frame.tabs[4]}) {
		test.Fatalf("hidden projects %v", hidden)
	}
	if !slices.Equal(frame.tabs, snapshot) {
		test.Fatal("the project order changed")
	}
}

func TestRailMorePopover(test *testing.T) {
	dirs := make([]string, 0, 8)
	for _, name := range []string{"morealpha", "morebeta", "moregamma", "moredelta", "moreepsilon", "morezeta", "moreeta", "moretheta"} {
		dirs = append(dirs, filepath.Join(test.TempDir(), name))
	}
	frame, hosts, tester := railFixture(test, dirs...)
	tester.SetSize(640, 420)
	step(tester)
	more, found := tester.Find(locales.RailMoreProjects())
	if !found {
		test.Fatalf("no more projects button: %v", tester.Texts())
	}
	tester.Move(more.X+more.W/2, more.Y+more.H/2)
	step(tester)
	if !frame.more.open || frame.more.pinned {
		test.Fatal("hover does not open the more projects panel")
	}
	project, found := tester.Find("moretheta")
	if !found {
		test.Fatalf("hidden project missing: %v", tester.Texts())
	}
	tester.Move(project.X+project.W/2, project.Y+project.H/2)
	tester.Advance(hoverLeave + time.Millisecond)
	step(tester)
	if !frame.more.open {
		test.Fatal("moving into the panel closes it")
	}
	if err := tester.Click("moreeta"); err != nil {
		test.Fatal(err)
	}
	step(tester)
	if frame.active != hosts[6] || frame.more.open || frame.more.pinned {
		test.Fatalf("choosing a hidden project: active %v, open %v, pinned %v", frame.active, frame.more.open, frame.more.pinned)
	}
	tester.Move(600, 400)
	step(tester)
	more, found = tester.Find(locales.RailMoreProjects())
	if !found {
		test.Fatal("more projects button disappeared")
	}
	tester.Move(more.X+more.W/2, more.Y+more.H/2)
	step(tester)
	if !frame.more.open {
		test.Fatal("hover did not reopen the panel")
	}
	tester.ClickAt(more.X+more.W/2, more.Y+more.H/2)
	step(tester)
	if !frame.more.open || !frame.more.pinned {
		test.Fatal("click does not pin the panel open")
	}
	tester.Key(0, ui.KeyEscape)
	step(tester)
	if frame.more.open || frame.more.pinned {
		test.Fatal("Escape does not close the panel")
	}
	tester.Move(600, 400)
	step(tester)
	tester.Move(more.X+more.W/2, more.Y+more.H/2)
	step(tester)
	if !frame.more.open {
		test.Fatal("hover does not open the panel again")
	}
	tester.Move(600, 400)
	tester.Advance(hoverLeave + time.Millisecond)
	step(tester)
	if frame.more.open {
		test.Fatal("the panel does not close after the pointer leaves")
	}
	frame.more.open, frame.more.pinned = true, true
	tester.SetSize(640, 1200)
	step(tester)
	if frame.more.open || frame.more.pinned {
		test.Fatal("the panel stays open without overflow")
	}
	if _, found := tester.Find(locales.RailMoreProjects()); found {
		test.Fatal("the more projects button stays visible without overflow")
	}
	for _, name := range []string{filepath.Base(dirs[0]), locales.CmdFileOpenFolder(), locales.RailUnpin()} {
		if _, found := tester.Find(name); !found {
			test.Fatalf("%q missing without overflow", name)
		}
	}
}

func TestRailMoreFixedBarCentersProjects(test *testing.T) {
	dirs := make([]string, 0, 3)
	for _, name := range []string{"centeralpha", "centerbeta", "centergamma"} {
		dirs = append(dirs, filepath.Join(test.TempDir(), name))
	}
	_, _, tester := railFixture(test, dirs...)
	tester.SetSize(640, 760)
	step(tester)
	pin, hasPin := tester.Find(locales.RailUnpin())
	add, hasAdd := tester.Find(locales.CmdFileOpenFolder())
	if !hasPin || !hasAdd {
		test.Fatalf("pin %+v (%v), add %+v (%v)", pin, hasPin, add, hasAdd)
	}
	first, _ := tester.Find(filepath.Base(dirs[0]))
	groupTop, groupBottom := first.Y, first.Y+first.H
	for _, dir := range dirs[1:] {
		if bounds, found := tester.Find(filepath.Base(dir)); found {
			groupTop = min(groupTop, bounds.Y)
			groupBottom = max(groupBottom, bounds.Y+bounds.H)
		}
	}
	center := (pin.Y + add.Y + add.H) / 2
	if center-(groupTop+groupBottom)/2 > railFixedInset || (groupTop+groupBottom)/2-center > railFixedInset {
		test.Fatalf("project group not centered: group %v..%v center %v pin %+v add %+v", groupTop, groupBottom, center, pin, add)
	}
}

package main

import (
	"os"
	"slices"
	"testing"

	"fiveleaf/locales"
)

func TestTabGroupsDrag(t *testing.T) {
	hs := newHarness(t, true)
	hs.a.toggleSidebar()
	for _, name := range []string{"main.go", "README.md", "go.mod"} {
		hs.a.openFile(hs.path(name), true)
	}
	hs.settle()
	col := hs.a.column()
	first, second, last := col.tabs[0], col.tabs[1], col.tabs[2]
	drag := func(name string, x, y float32) { start, top := hs.tabCenter(name); hs.drag(start, top, x, y) }
	center, top := hs.tabCenter("main.go")
	drag("go.mod", center, top)
	group := first.group
	if group == nil || last.group != group {
		t.Fatal("center drop did not create group")
	}
	header, ok := hs.tt.Find(group.name + " · 2")
	if !ok {
		t.Fatal("missing group header")
	}
	drag("README.md", header.X+header.W/2, header.Y+header.H/2)
	if second.group != group {
		t.Fatal("header drop did not join group")
	}
	drag("go.mod", center+470, top)
	if last.group != nil || first.group != group || second.group != group {
		t.Fatal("blank strip drop did not remove just one tab")
	}
}

func TestTabGroupsKeepMembersTogether(t *testing.T) {
	first, second := &tabGroup{name: "Initial"}, &tabGroup{name: "Later"}
	left, right := &colTab{group: first}, &colTab{group: first}
	start, end := &colTab{group: second}, &colTab{group: second}
	plain := &colTab{}
	col := &column{tabs: []*colTab{left, start, plain, right, end}, active: 2}
	col.gatherTabGroups()
	if !slices.Equal(col.tabs, []*colTab{left, right, start, end, plain}) || col.tab() != plain {
		t.Fatal("gathering interleaved groups lost the order or the selected tab")
	}
	first.owner = col
	other := &column{tabs: []*colTab{left}}
	other.gatherTabGroups()
	if left.group != nil || right.group != first {
		t.Fatal("a moved tab retained its original column's group")
	}
}

func TestTabGroupsFocusedStrip(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			hs := newHarness(t, theme == "dark")
			workspace := hs.a
			workspace.toggleSidebar()
			files := []string{"main.go", "config.go", "server.go"}
			var labels []string
			for _, name := range files {
				if err := os.WriteFile(hs.path(name), []byte("package main\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				workspace.openFile(hs.path(name), true)
				labels = append(labels, name, locales.CloseName(name))
			}
			hs.settle()
			col := workspace.column()
			group := &tabGroup{name: "Agent", agent: true}
			col.tabs[0].group, col.tabs[1].group = group, group
			workspace.activate(col, 1, true)
			hs.settle()
			positions := func() []float32 {
				t.Helper()
				var result []float32
				for _, label := range labels {
					bounds, ok := hs.tt.Find(label)
					if !ok || bounds.W <= 0 {
						t.Fatalf("missing tab strip control %q", label)
					}
					result = append(result, bounds.X, bounds.W)
				}
				return result
			}
			inside := positions()
			hs.shot("tab-group-" + theme + "-inside")
			workspace.activate(col, 2, true)
			hs.settle()
			hs.shot("tab-group-" + theme + "-outside")
			if outside := positions(); !slices.Equal(inside, outside) {
				t.Fatalf("switching out of the group moved the tabs or close buttons: %v -> %v", inside, outside)
			}
		})
	}
}

func TestTabGroupsFoldAndKeepActiveTab(t *testing.T) {
	hs := newHarness(t, true)
	workspace := hs.a
	workspace.toggleSidebar()
	for _, name := range []string{"first.go", "plain.go", "last.go"} {
		if err := os.WriteFile(hs.path(name), []byte("package demo\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		workspace.openFile(hs.path(name), true)
	}
	hs.settle()
	col := workspace.column()
	first, plain, last := col.tabs[0], col.tabs[1], col.tabs[2]
	group := &tabGroup{name: "Sources", owner: col}
	workspace.setTabGroup(first, group)
	workspace.setTabGroup(last, group)
	hs.settle()
	if col.tab() != last || !slices.Equal(col.tabs, []*colTab{first, last, plain}) {
		t.Fatal("assigning a tab to a group changed which file was open")
	}
	for _, collapsed := range []bool{true, false} {
		if err := hs.tt.Click("Sources · 2"); err != nil {
			t.Fatal(err)
		}
		hs.settle()
		_, firstVisible := hs.tt.Find(locales.CloseName("first.go"))
		_, lastVisible := hs.tt.Find(locales.CloseName("last.go"))
		if group.collapsed != collapsed || firstVisible == collapsed || !lastVisible || col.tab() != last {
			t.Fatalf("folded=%v first=%v last=%v", group.collapsed, firstVisible, lastVisible)
		}
	}
	workspace.setTabGroup(first, nil)
	if first.group != nil || last.group != group {
		t.Fatal("removing one member ungrouped the other tabs")
	}
	automatic := &tabGroup{name: "Agent", agent: true}
	workspace.setTabGroup(plain, automatic)
	last.group = automatic
	workspace.setTabGroup(last, nil)
	if plain.group != nil || last.group != automatic {
		t.Fatal("a manual group action changed an agent group")
	}
}

package main

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"fiveleaf/internal/roundtable"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
	uiicons "github.com/smallnest/uix/components/lucide"
)

type roomSection uint8

const (
	roomTimeline roomSection = iota
	roomTasks
	roomChanges
	roomFiles
)

func activityTab(context *ui.Context, palette *palette, label string, selected bool) bool {
	button := ui.ButtonBase(context.Key(label)).Height(26).Padding(0, 7).Radius(6).MinWidth(0).Shrink(1).
		Role(ui.RoleTab).Checked(selected).Label(label).Cursor(ui.CursorPointer).Transition(hoverFade)
	ink := palette.muted
	if selected {
		button.Background(palette.text.Alpha(0.075))
		ink = palette.text
	} else if button.Hovered() || button.FocusVisible() {
		button.Background(palette.hover)
		ink = palette.text
	}
	button.Children(func() {
		ui.Text(context, label).MinWidth(0).SingleLine().FontSize(11.5).FontWeight(600).TextColor(ink)
	})
	return button.Clicked()
}

func (w *roundtableWindow) resetTimeline() {
	w.graphSection, w.graphFilter = roomTimeline, activityAll
	w.graphMatrixOpen, w.graphMatrixPage = false, 0
	w.graphScroll = ui.ScrollState{}
}

func (w *roundtableWindow) graphView(c *ui.Context, graph roundtable.Graph, snapshot roundtable.Snapshot, width float32) {
	const gutter = 14
	width = max(1, width-2*gutter)
	summary := float32(0)
	if width >= 740 && len(graph.Nodes) > 0 {
		summary = min(440, width*0.39)
		width -= summary + gutter
	}
	ui.Row(c.Key("agent-flow")).Fill().MinWidth(0).MinHeight(0).Padding(12, gutter).Gap(gutter).AlignItems(ui.Stretch).
		Background(materialOf(c).canvasColor(meetingCanvas(w.pal))).Children(func() {
		ui.Column(c.Key("activity")).Grow(1).Basis(0).MinWidth(0).MinHeight(0).Children(func() {
			ui.Row(c.Key("sections")).FillWidth().MinWidth(0).Padding(0, 5, 8, 5).Gap(4).Shrink(0).
				BorderWidth(0, 0, 1, 0).BorderColor(w.pal.border).Children(func() {
				for index, label := range []string{locales.RoundtableActivity(), locales.MenuTasks(), locales.RoundtableActivityChanges(), locales.SidebarFiles()} {
					if activityTab(c, w.pal, label, w.graphSection == roomSection(index)) {
						w.graphSection = roomSection(index)
					}
				}
			})
			w.roomPanel(c, graph, snapshot, width, summary > 0)
		})
		if summary > 0 {
			ui.Scroll(c.Key("summary")).Width(summary).Shrink(0).MinHeight(0).Gap(12).Children(func() {
				w.graphStats(c, graph, summary)
				w.graphMatrix(c, meetingGraphRows(graph, w.meeting.speakers), summary)
			})
		}
	})
}

func (w *roundtableWindow) roomPanel(c *ui.Context, graph roundtable.Graph, snapshot roundtable.Snapshot, width float32, summary bool) {
	switch w.graphSection {
	case roomTimeline:
		w.roomTimeline(c, graph, snapshot, width, summary)
	case roomTasks:
		ui.Scroll(c.Key("room-tasks")).Grow(1).FillWidth().MinHeight(0).MinWidth(0).Padding(8).Gap(8).Children(func() {
			if len(graph.Nodes) == 0 {
				ui.Text(c, locales.RoundtableGraphNoNodes()).FillWidth().TextAlign(ui.Center).FontSize(12).TextColor(w.pal.muted).Padding(16, 8)
			} else if !summary {
				w.graphStats(c, graph, width-16)
			}
			w.graphLanes(c, meetingGraphRows(graph, w.meeting.speakers), width-16)
		})
	case roomChanges, roomFiles:
		w.roomArtifacts(c, graph, snapshot, w.graphSection == roomChanges)
	}
}

func (w *roundtableWindow) activityActions(context *ui.Context, node roundtable.GraphNode) {
	if w.meeting.readOnly || node.Kind != roundtable.GraphHandoff || w.meeting.change == meetingClear {
		return
	}
	members := w.meeting.speakers
	index := slices.IndexFunc(members, func(member meetingSpeaker) bool { return member.ID == node.AgentID })
	if index >= 0 && members[index].problem == "" {
		member := members[index]
		ask := locales.RoundtableActivityAsk(w.meeting.memberLabel(member))
		if roundtableIconButton(context, "ask", meetingAtIcon, ask, w.pal).Clicked() {
			w.draftInteraction(member, node, false)
		}
	}
	if node.Status != roundtable.Completed || strings.TrimSpace(node.Text) == "" || !slices.ContainsFunc(members, func(member meetingSpeaker) bool {
		return member.ID != node.AgentID && member.problem == ""
	}) {
		return
	}
	roundtableIconButton(context, "forward", uiicons.Forward(), locales.RoundtableActivityForward(), w.pal).Menu(func(menu *ui.Menu) {
		for _, member := range members {
			if member.ID != node.AgentID && menu.Item(w.meeting.memberLabel(member)).Disabled(member.problem != "").Chosen() {
				w.draftInteraction(member, node, true)
			}
		}
	})
}

func (w *roundtableWindow) draftInteraction(member meetingSpeaker, node roundtable.GraphNode, forward bool) {
	w.closeDrawer()
	w.returnToChat()
	if forward {
		if w.draft != "" {
			w.draft += "\n\n"
		}
		w.draft += locales.RoundtableActivityQuote(cmp.Or(node.Name, node.AgentID)) + "\n> " + strings.ReplaceAll(node.Text, "\n", "\n> ") + "\n\n"
	}
	w.addressMember(member)
}

func (w *roundtableWindow) roomArtifacts(c *ui.Context, graph roundtable.Graph, snapshot roundtable.Snapshot, changesOnly bool) {
	palette := w.pal
	ui.Scroll(c.Key("artifacts").Key(changesOnly)).Grow(1).FillWidth().MinHeight(0).MinWidth(0).Padding(8).Children(func() {
		paths := make(map[string]bool)
		rows := 0
		add := func(label, detail string, change *agentChange) {
			relative, _ := parseEvidenceSource(label)
			if !changesOnly && (paths[relative] || !filepath.IsLocal(relative) || !evidencePathAllowed(w.a.root, filepath.Join(w.a.root, relative))) {
				return
			}
			paths[relative] = true
			rows++
			button := ui.ButtonBase(c.Key(rows)).FillWidth().MinWidth(0).Justify(ui.Start).Gap(8).Radius(6).Padding(8).
				Label(label).Tooltip(label).Disabled(w.meeting.readOnly)
			if !w.meeting.readOnly {
				button.Cursor(ui.CursorPointer)
			}
			if button.Hovered() || button.FocusVisible() {
				button.Background(palette.hover)
			}
			button.Children(func() {
				icon := iconFileText
				if changesOnly {
					icon = iconDiff
				}
				ui.Icon(c, icon).FontSize(14).TextColor(palette.muted).Shrink(0)
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Text(c, label).SingleLine().MinWidth(0).FontSize(12).TextColor(palette.text)
					if detail != "" {
						ui.Text(c, detail).SingleLine().MinWidth(0).FontSize(11).TextColor(palette.muted)
					}
				})
			})
			if button.Clicked() && !w.meeting.readOnly {
				w.post(func() {
					if changesOnly {
						w.a.reviewAgentChange(*change)
					} else {
						w.openEvidenceSource(label)
					}
				})
			}
		}
		for _, node := range slices.Backward(graph.Nodes) {
			for _, tool := range node.Tools {
				for _, change := range w.meeting.reviews[node.ID][tool.ID] {
					add(w.a.relPath(change.path), cmp.Or(node.Name, node.AgentID)+" · "+nodeDrawerToolName(tool), &change)
				}
				if !changesOnly && strings.ContainsAny(tool.Detail, "#:") {
					for _, source := range meetingEvidenceMatches(tool.Detail) {
						add(source, node.Name, nil)
					}
				}
			}
		}
		if !changesOnly {
			for _, source := range meetingEvidenceSources(snapshot) {
				add(source, locales.RoundtableEvidenceSources(), nil)
			}
			if snapshot.Plan != nil {
				for _, step := range snapshot.Plan.Steps {
					for _, file := range step.Deliverables {
						add(file.Path, step.Title, nil)
					}
				}
			}
		}
		if rows == 0 {
			label := locales.CrumbsEmpty()
			if changesOnly {
				label = locales.DiffNoChanges()
			}
			ui.Text(c, label).FillWidth().TextAlign(ui.Center).FontSize(12).TextColor(palette.muted).Padding(20, 8)
		}
	})
}

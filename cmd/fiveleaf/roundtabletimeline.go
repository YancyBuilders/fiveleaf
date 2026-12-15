package main

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"fiveleaf/internal/roundtable"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
	uiicons "github.com/smallnest/uix/components/lucide"
)

type activityFilter uint8

const (
	activityAll activityFilter = iota
	activityTransfers
	activityIssues
)

func activityIssue(node roundtable.GraphNode) bool {
	return node.Status == roundtable.Failed || node.Status == roundtable.Stopped
}

type roomEvent struct {
	id, name, text      string
	when                time.Time
	node, source        *roundtable.GraphNode
	step                int
	sent                bool
	mark                *ui.SVG
	portrait            *ui.SVG
	ink                 ui.Color
	lane, end, overflow int
}

func roomEvents(graph roundtable.Graph, messages []roundtable.Message) []roomEvent {
	nodes := make(map[string]*roundtable.GraphNode, len(graph.Nodes))
	for index := range graph.Nodes {
		nodes[graph.Nodes[index].ID] = &graph.Nodes[index]
	}
	incoming := make(map[string]*roundtable.GraphNode, len(graph.Edges))
	for _, edge := range graph.Edges {
		if edge.Kind == roundtable.GraphHandoff {
			incoming[edge.To] = nodes[edge.From]
		}
	}
	var events []roomEvent
	for index, message := range messages {
		if message.Role == "user" {
			id := cmp.Or(message.ID, "legacy:"+strconv.Itoa(index))
			events = append(events, roomEvent{id: id, name: locales.RoundtableHuman(), text: message.Text, when: message.Time})
		}
	}
	for index := range graph.Nodes {
		node := &graph.Nodes[index]
		if node.Kind != roundtable.GraphHandoff {
			continue
		}
		event := roomEvent{id: node.ID, name: cmp.Or(node.Name, node.AgentID), when: node.Start, node: node, text: meetingNodeTitle(*node), step: index + 1, source: incoming[node.ID]}
		event.text = taskBrief(event.text)
		if node.AgentID == roundtable.ModeratorID && (node.Stage == roundtable.Coordinate || node.Stage == roundtable.Conclusion) {
			if node.Status == roundtable.Running {
				event.text = meetingChairAction(node.Stage, event.source)
			} else if event.source != nil && node.Status == roundtable.Completed {
				event.text = locales.RoundtableActivityReturned()
				if node.Stage == roundtable.Conclusion {
					event.text = locales.RoundtableActivityCollected()
				}
			}
		}
		if event.exchange() {
			event.sent = true
			events = append(events, event)
			if node.Status == roundtable.Running || node.End.IsZero() && node.Status != roundtable.Completed && !activityIssue(*node) {
				continue
			}
			event.sent = false
		}
		if node.End.After(node.Start) {
			event.when = node.End
		}
		if node.Status != roundtable.Running {
			event.text = cmp.Or(node.Text, event.text)
		}
		events = append(events, event)
	}
	slices.SortStableFunc(events, func(left, right roomEvent) int { return left.when.Compare(right.when) })
	return events
}

func (event roomEvent) exchange() bool {
	return event.source != nil || event.node != nil && event.node.Parallel
}

func (event roomEvent) issue() bool {
	return event.node != nil && !event.sent && activityIssue(*event.node)
}

func roomEventDuration(node *roundtable.GraphNode) string {
	if node.Start.IsZero() || node.End.IsZero() {
		return ""
	}
	span := max(0, node.End.Sub(node.Start))
	if span >= time.Minute {
		return locales.RoundtableActivityMinutes(int(span.Round(time.Minute) / time.Minute))
	}
	if span >= time.Second {
		return locales.RoundtableElapsedSeconds(strconv.Itoa(int(span.Round(time.Second) / time.Second)))
	}
	return meetingDuration(span)
}

const roomEventHeight = 86

func roomEventLanes(events []roomEvent) {
	ends := make(map[string]int)
	for index, event := range events {
		if !event.sent && event.exchange() {
			ends[event.id] = index
		}
	}
	var busy [roundtable.MaxParallelSteps]int
	for index := range events {
		event := &events[index]
		if !event.sent {
			continue
		}
		end, answered := ends[event.id]
		if !answered {
			end = len(events)
		}
		event.end = end
		lane := slices.IndexFunc(busy[:], func(last int) bool { return last <= index })
		if lane < 0 {
			lane = len(busy) - 1
		}
		busy[lane] = end
		event.lane, event.overflow = min(lane, 1), max(0, lane-1)
	}
}

func (w *roundtableWindow) roomTimeline(c *ui.Context, graph roundtable.Graph, snapshot roundtable.Snapshot, width float32, summary bool) {
	palette := w.pal
	events := roomEvents(graph, snapshot.Messages)
	counts := [3]int{len(events)}
	for _, event := range events {
		if event.exchange() {
			counts[activityTransfers]++
		}
		if event.issue() {
			counts[activityIssues]++
		}
	}
	ui.Row(c.Key("room-filters")).FillWidth().MinWidth(0).AlignItems(ui.Center).Gap(12).Padding(5, 8, 5, 13).Shrink(0).Children(func() {
		for index, label := range []string{locales.RoundtableActivityAll(), locales.RoundtableActivityTransfers(), locales.RoundtableActivityIssues()} {
			filter := activityFilter(index)
			button := ui.ButtonBase(c.Key(filter)).Label(label).Checked(w.graphFilter == filter).Cursor(ui.CursorPointer).Height(26).Gap(4).Shrink(1).MinWidth(0)
			ink := palette.muted
			if w.graphFilter == filter || button.Hovered() || button.FocusVisible() {
				ink = palette.text
			}
			button.Children(func() {
				ui.Text(c, label).SingleLine().MinWidth(0).FontSize(12).FontWeight(550).TextColor(ink)
				ui.Text(c, strconv.Itoa(counts[index])).FontSize(11.5).FontFeatures("tnum").TextColor(ink)
			})
			if button.Clicked() && filter != w.graphFilter {
				w.graphFilter, w.graphScroll.Y = filter, 0
			}
		}
		if !summary && len(graph.Nodes) > 0 {
			ui.Spacer(c).MinWidth(0)
			toggle := roundtableIconButton(c, "matrix", uiicons.Grid2x2(), locales.RoundtableGraphMatrix(), palette).Expanded(w.graphMatrixOpen)
			if w.graphMatrixOpen {
				toggle.Background(palette.text.Alpha(0.075))
			}
			if toggle.Clicked() {
				w.graphMatrixOpen = !w.graphMatrixOpen
			}
		}
	})
	if !summary && w.graphMatrixOpen && len(graph.Nodes) > 0 {
		ui.Scroll(c.Key("handoffs")).FillWidth().MinWidth(0).MaxHeightPercent(44).MinHeight(0).Padding(0, 8, 6, 8).Children(func() {
			w.graphMatrix(c, meetingGraphRows(graph, w.meeting.speakers), width-16)
		})
	}
	filter := w.graphFilter
	events = slices.DeleteFunc(events, func(event roomEvent) bool {
		return filter == activityTransfers && !event.exchange() || filter == activityIssues && !event.issue()
	})
	scroll := ui.Scroll(c.Key(filter)).TrackScroll(&w.graphScroll).Grow(1).FillWidth().MinHeight(0).MinWidth(0).Clip()
	if len(events) == 0 {
		scroll.Children(func() {
			ui.Text(c, locales.RoundtableActivityEmpty()).FillWidth().TextAlign(ui.Center).FontSize(12).TextColor(palette.muted).Padding(16, 8)
		})
		return
	}
	roomEventLanes(events)
	for index := range events {
		event := &events[index]
		if event.node == nil || !event.sent && event.exchange() {
			continue
		}
		speaker := w.chatSpeaker(event.node.AgentID, event.name)
		if portrait, ok := portraitForSpeakerID(event.node.AgentID); ok {
			event.portrait = portrait
		}
		event.mark, event.ink = speaker.provider.chatMark(palette), meetingInk(palette, speaker)
		if event.portrait == nil && event.mark == iconAgent {
			event.mark = namedChatMark(palette, cmp.Or(speaker.Provider, event.name))
			if event.mark == nil && speaker.icon != iconComment {
				event.mark = speaker.icon
			}
		}
	}
	track := clamp(width*0.36, 88, 138)
	last := ui.Local(scroll, "last-event", func() string { return "" })
	latest := events[len(events)-1].key()
	if (*last != "" || snapshot.Busy) && *last != latest && w.page == nil && w.graphScroll.Y >= w.graphScroll.MaxY-2 {
		w.graphScroll.Y = math.MaxFloat32
	}
	*last = latest
	scroll.Children(func() {
		list := ui.Column(c.Key("timeline")).FillWidth().MinWidth(0).Shrink(0)
		selected := ui.Local(list, "original", func() string { return "" })
		reveal := ui.Local(list, "reveal", func() bool { return false })
		list.Draw(func(painter *ui.Painter, bounds ui.Rect) {
			paintRoomTracks(painter, bounds, events, track, palette)
		})
		list.Children(func() {
			for _, event := range events {
				row := ui.Row(c.Key(event.key())).Height(roomEventHeight).Shrink(0).FillWidth().MinWidth(0).AlignItems(ui.Stretch)
				if event.sent && event.id == *selected {
					if *reveal {
						row.ScrollIntoView()
						*reveal = false
					}
					row.Background(palette.accent.Alpha(0.07))
				}
				row.Children(func() {
					w.roomEventTrack(c, event, track)
					w.roomEventText(c, event, filter, func() {
						*selected, *reveal = event.id, true
						c.Invalidate()
					})
				})
			}
		})
	})
}

func (event roomEvent) key() string {
	if event.node == nil {
		return "user:" + event.id
	}
	if event.sent {
		return "sent:" + event.id
	}
	return "reply:" + event.id
}

func (w *roundtableWindow) roomEventTrack(c *ui.Context, event roomEvent, track float32) {
	if event.node == nil {
		ui.Box(c).Width(track).Shrink(0)
		return
	}
	label, id := event.name, event.id
	if source := event.source; event.sent && source != nil {
		label = locales.RoundtableActivitySource(cmp.Or(source.Name, source.AgentID))
		id = source.ID
	}
	button := ui.ButtonBase(c.Key("link")).Width(track).Shrink(0).Label(label).Tooltip(label).Cursor(ui.CursorPointer)
	if button.Hovered() || button.FocusVisible() {
		button.Background(w.pal.accent.Alpha(0.06))
	}
	if button.Clicked() {
		w.openNodeDrawer(id)
	}
}

func (w *roundtableWindow) roomEventText(c *ui.Context, event roomEvent, filter activityFilter, original func()) {
	palette := w.pal
	title, status, ink := event.name, "", palette.muted
	if node := event.node; node != nil {
		switch {
		case event.sent:
			title, ink = locales.RoundtableActivitySent(event.name), roomTrackInk(palette)
			if event.source != nil {
				sender := cmp.Or(event.source.Name, event.source.AgentID)
				title = locales.RoundtableDispatchTarget(sender, event.name)
			}
			switch node.Status {
			case roundtable.Completed:
				if duration := roomEventDuration(node); duration != "" {
					status = locales.RoundtableActivityAnswered(duration)
				} else {
					status = locales.RoundtableDone()
				}
			case roundtable.Running:
				status = locales.RoundtableActivityWaiting()
				if w.meeting.chat != nil && len(w.meeting.chat.permissions) > 0 && w.meeting.chatTask == node.ID {
					status, ink = locales.AgentTaskApproval(), palette.modifiedFg
				}
			}
		case event.issue():
			status, ink = taskStatusLabel(node.Status), nodeDrawerStatusInk(palette, node.Status)
		case event.exchange():
			title = locales.RoundtableActivityReply(event.name)
			if node.Stage == roundtable.Conclusion {
				title = event.name + " · " + locales.RoundtableConclusion()
			}
		case node.Status == roundtable.Running:
			status, ink = w.meetingActivity(palette.addedFg)
		}
	}
	ui.Column(c.Key("event")).Grow(1).MinWidth(0).Padding(5, 12, 4, 5).AlignItems(ui.Stretch).Children(func() {
		body := ui.Column(c.Key("body")).FillWidth().MinWidth(0).Gap(4).Radius(5)
		if event.node != nil {
			label := title
			if !event.sent {
				assignment, _ := agentVisibleText(meetingNodeTitle(*event.node), 160)
				label = locales.RoundtableGraphNodeTarget(event.name, assignment, event.step)
			}
			body.Role(ui.RoleButton).Focusable().Label(label).Cursor(ui.CursorPointer)
			if body.Hovered() || body.FocusVisible() {
				body.Background(palette.hover)
			}
			if body.Clicked() {
				w.openNodeDrawer(event.id)
			}
		}
		body.Children(func() {
			ui.Row(c).FillWidth().MinWidth(0).AlignItems(ui.Center).Gap(5).Children(func() {
				ui.Text(c, title).Grow(1).MinWidth(0).FontSize(12.5).FontWeight(600).TextColor(palette.text).SingleLine().Tooltip(title)
				if !event.when.IsZero() {
					ui.Text(c, event.when.Local().Format("15:04")).FontSize(11.5).TextColor(palette.muted).FontFeatures("tnum").Shrink(0)
				}
			})
			preview, _ := agentVisibleText(event.text, 512)
			if node := event.node; node != nil && !event.sent && node.Stage == roundtable.Coordinate && node.Status == roundtable.Completed {
				if target, assignment := w.dispatchTarget(node.Text, nil); target.ID != "" && assignment != "" {
					preview = locales.RoundtableActivityAssigned(w.meeting.memberLabel(target))
				}
			}
			ui.Text(c, strings.Join(strings.Fields(preview), " ")).FillWidth().MinWidth(0).MaxLines(2).FontSize(12).LineHeight(1.35).TextColor(mix(palette.text, palette.muted, 0.7))
		})
		if status != "" {
			ui.Text(c, status).FontSize(11.5).TextColor(legible(ink, palette.dark, palette.editor)).SingleLine().Margin(4, 0, 0, 0)
		} else if !event.sent && event.exchange() && filter != activityIssues {
			label := locales.RoundtableActivityOriginal()
			button := ui.ButtonBase(c.Key("original")).Label(label).AlignSelf(ui.Start).Height(22).Gap(4).Cursor(ui.CursorPointer)
			if button.Hovered() || button.FocusVisible() {
				ink = palette.accent
			}
			button.Children(func() {
				ui.Icon(c, uiicons.CornerDownRight()).FontSize(12).TextColor(ink)
				ui.Text(c, label).FontSize(11).TextColor(ink)
			})
			if button.Clicked() {
				original()
			}
		}
	})
}

func roomTrackInk(palette *palette) ui.Color {
	return langColor(palette, "#40d8c7", "#008779")
}

func paintRoomTracks(painter *ui.Painter, bounds ui.Rect, events []roomEvent, track float32, palette *palette) {
	mainX := bounds.X + 23
	trunk := langColor(palette, "#e99672", "#c77651")
	ink := roomTrackInk(palette)
	painter.Line(mainX, bounds.Y, mainX, bounds.Y+bounds.H, 1.6, trunk)
	branchPosition := func(lane int) float32 { return bounds.X + track*float32(52+lane*26)/100 }
	for index, event := range events {
		if !event.sent || event.overflow > 0 {
			continue
		}
		branchX := branchPosition(event.lane)
		startY := bounds.Y + float32(index)*roomEventHeight + 14
		endY := bounds.Y + float32(event.end)*roomEventHeight + 14
		var branch ui.Path
		branch.MoveTo(mainX, startY).CubeTo(mainX, startY+19, branchX, startY+14, branchX, startY+34)
		if event.end < len(events) {
			branch.LineTo(branchX, endY-30).CubeTo(branchX, endY-10, mainX, endY-18, mainX, endY)
		} else {
			branch.LineTo(branchX, bounds.Y+bounds.H).Dash(0, 4, 4)
		}
		painter.StrokePath(&branch, 1.5, ink)
		painter.StrokePolyline([][2]float32{{branchX - 3, startY + 27}, {branchX, startY + 31}, {branchX + 3, startY + 27}}, 1.5, ink)
	}
	for index, event := range events {
		centerY := bounds.Y + float32(index)*roomEventHeight + 14
		if event.sent || event.exchange() {
			dot := ui.Rect{X: mainX - 4, Y: centerY - 4, W: 8, H: 8}
			if !event.sent {
				painter.Fill(dot, ink, 4)
				continue
			}
			painter.Fill(dot, palette.editor, 4)
			painter.Stroke(dot, ink, 4, 1.5)
			branchX := branchPosition(event.lane)
			if event.overflow > 0 {
				roomTrackLabel(painter, palette, branchX, centerY+15, "+"+strconv.Itoa(event.overflow), palette.muted)
				continue
			}
			paintRoomMark(painter, palette, event, branchX, centerY+43)
			if elapsed := roomEventDuration(event.node); elapsed != "" && event.node.Status == roundtable.Completed {
				roomTrackLabel(painter, palette, branchX, centerY+65, elapsed, ink)
			}
		} else {
			paintRoomMark(painter, palette, event, mainX, centerY)
		}
	}
}

func roomTrackLabel(painter *ui.Painter, palette *palette, branchX, center float32, elapsed string, ink ui.Color) {
	width, height := painter.MeasureText(0, ui.Span{Text: elapsed, Size: 10})
	pill := ui.Rect{X: branchX - width/2 - 5, Y: center - 8, W: width + 10, H: 16}
	painter.Fill(pill, palette.editor, 8)
	painter.Stroke(pill, ink, 8, 1)
	painter.Text(branchX-width/2, center-height/2, elapsed, 10, ink)
}

func paintRoomMark(painter *ui.Painter, palette *palette, event roomEvent, centerX, centerY float32) {
	box := ui.Rect{X: centerX - 11, Y: centerY - 11, W: 22, H: 22}
	painter.Fill(box, palette.editor, 11)
	painter.Stroke(box, palette.border, 11, 1)
	if event.node == nil {
		painter.Icon(meetingHumanIcon, ui.Rect{X: centerX - 7, Y: centerY - 7, W: 14, H: 14}, palette.muted)
		return
	}
	if event.portrait != nil {
		painter.Image(event.portrait, ui.Rect{X: centerX - 8, Y: centerY - 8, W: 16, H: 16}, ui.Contain)
		return
	}
	if event.mark != nil {
		painter.Icon(event.mark, ui.Rect{X: centerX - 7, Y: centerY - 7, W: 14, H: 14}, event.ink)
		return
	}
	initial, _ := utf8.DecodeRuneInString(event.name)
	label := strings.ToUpper(string(initial))
	width, height := painter.MeasureText(0, ui.Span{Text: label, Size: 11})
	painter.Text(centerX-width/2, centerY-height/2, label, 11, event.ink)
}

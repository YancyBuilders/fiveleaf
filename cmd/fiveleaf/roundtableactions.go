package main

import (
	"fiveleaf/internal/roundtable"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

const meetingActionMemory = 1

func (w *roundtableWindow) showingMeetingMemory() bool {
	return w.drawer == meetingDrawerMemory || w.drawer == meetingDrawerActions
}

// meetingActionsPanel is one drawer for the five meeting controls. The old
// buttons and menu items are gone; their content is arranged in one panel.
func (w *roundtableWindow) meetingActionsPanel(c *ui.Context, snapshot roundtable.Snapshot, graph roundtable.Graph, panel bool) {
	ui.Scroll(c.Key("meeting-actions-content")).Grow(1).FillWidth().MinHeight(0).Padding(12, 14, 18, 14).Children(func() {
		ui.Column(c).FillWidth().MinWidth(0).Gap(12).Children(func() {
			ui.Row(c.Key("meeting-actions-toolbar")).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center).Padding(0, 0, 2, 0).Children(func() {
				if actionButton(c.Key("export-meeting"), locales.RoundtableExport(), iconDownload).AlignSelf(ui.Start).Clicked() {
					w.post(w.exportMeeting)
				}
				ui.Spacer(c).Grow(1).MinWidth(0)
				visible := panel
				label := ui.Text(c, locales.RoundtableMemberPanel()).FontSize(11.5).TextColor(w.pal.muted)
				toggle := ui.Switch(c, &visible).Label(locales.RoundtableMemberPanel())
				if label.Clicked() || toggle.Changed() {
					open := !w.inspector.visible(false)
					w.inspector.setVisible(open)
					w.inspector.chatVisibility = w.inspector.meetingPanelVisibility
				}
			})
			w.actionCard(c, locales.RoundtableGroupMemory(), func() {
				w.memoryContent(c, snapshot)
				w.memoryFooter(c, snapshot)
			})
			w.actionCard(c, locales.RoundtableGroupSettings(), func() {
				w.groupSettingsContent(c, snapshot)
				ui.Text(c, locales.RoundtableCollaboration()).FontSize(11).FontWeight(600).TextColor(w.pal.muted)
				w.collaborationContent(c, snapshot)
			})
		})
	})
}

func (w *roundtableWindow) actionCard(c *ui.Context, title string, body func()) {
	p := w.pal
	card := ui.Column(c.Key("action-card:"+title)).FillWidth().MinWidth(0).Gap(7).Padding(9, 10).Radius(7).Border(1, p.border).
		Background(materialOf(c).insetColor(p.panel))
	card.Children(func() {
		ui.Text(c, title).FontSize(12).FontWeight(600).TextColor(p.text)
		body()
	})
}

package main

import (
	"strings"

	"fiveleaf/internal/roundtable"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

type messageEditState struct {
	active       bool
	busy         bool
	target       *agentMessage
	msgID        string
	targetID     string
	input        ui.Handle
	box          ui.Handle
	draftState   agentDraftState
	focusNext    bool
	originalText string
	text         string
	submit       func(string)
	cancel       func()
}

func (e *messageEditState) begin(text string) {
	*e = messageEditState{active: true, focusNext: true, originalText: text, text: text}
}

func (e *messageEditState) stop() {
	*e = messageEditState{}
}

func (a *app) messageEditor(c *ui.Context, edit *messageEditState, width float32) {
	if !edit.active {
		return
	}
	p, m := a.pal, a.pal.metricsOr()
	box := a.chatComposeBox(c.Key("edit-compose-box")).Bind(&edit.box).
		BorderColor(p.accent.Alpha(0.45)).Background(p.editor.Mix(p.accent, 0.04)).AlignSelf(ui.End).MaxWidth(width).FillWidth().MinWidth(0).Padding(m.pad)
	box.Children(func() {
		ui.Column(c.Key("edit-message")).FillWidth().MinWidth(0).Gap(m.gap).Children(func() {
			input := a.chatDraftInput(c.Key("agent-edit-input"), &edit.text, &edit.input, locales.AgentEditMessage()).
				Label(locales.AgentEditMessage()).Disabled(edit.busy)
			previous := edit.draftState
			if previous.text == edit.text && (previous.selectionPending || previous.id != 0 && (previous.id != input.ID() || previous.build+1 < a.builds)) {
				input.SetTextSelection(previous.selection[0], previous.selection[1])
			}
			anchor, caret := input.TextAnchorCaret()
			edit.draftState = agentDraftState{id: input.ID(), build: a.builds, text: edit.text, selection: [2]int{anchor, caret}}
			if edit.focusNext {
				input.Focus()
				edit.focusNext = false
			}
			input.OnTextKey(func(key ui.TextKey) bool {
				if edit.busy {
					return key.Key == ui.KeyEnter || key.Key == ui.KeyEscape
				}
				if key.Key == ui.KeyEscape && key.Mods == 0 {
					if edit.cancel != nil {
						edit.cancel()
					}
					key.SetText("")
					return true
				}
				if key.Key != ui.KeyEnter || key.Mods != ui.Cmd && key.Mods != ui.Ctrl {
					return false
				}
				text := key.Text()
				edit.text = text
				if strings.TrimSpace(text) == "" || text == edit.originalText {
					key.SetText(text)
					return true
				}
				if edit.submit != nil {
					edit.submit(text)
				}
				return true
			})
			ui.Row(c.Key("edit-message-actions")).FillWidth().MinWidth(0).Gap(m.gap).AlignItems(ui.Center).Children(func() {
				ui.Text(c.Key("edit-message-hint"), locales.AgentEditMessageHint()).FontSize(m.textSmall).TextColor(p.muted).
					Grow(1).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(locales.AgentEditMessageHint())
				ready := !edit.busy && strings.TrimSpace(edit.text) != "" && edit.text != edit.originalText
				cancel := ui.ButtonBase(c.Key("edit-cancel")).Label(locales.ButtonCancel()).Height(30).Padding(0, m.inset).
					Radius(m.radius).Cursor(ui.CursorPointer).Transition(hoverFade).Disabled(edit.busy)
				if cancel.Hovered() || cancel.FocusVisible() {
					cancel.Background(p.hover)
				}
				cancel.Children(func() {
					ui.Text(c, locales.ButtonCancel()).FontSize(m.textSmall).FontWeight(m.weightMedium).TextColor(p.text).SingleLine()
				})
				if cancel.Clicked() && edit.cancel != nil {
					edit.cancel()
				}
				sendLabel := locales.AgentSend()
				send := ui.ButtonBase(c.Key("edit-send")).Label(sendLabel).Tooltip(sendLabel).Height(30).Padding(0, m.inset+m.gap).
					Radius(m.radius).AlignItems(ui.Center).Justify(ui.Center).Cursor(ui.CursorPointer).
					Transition(hoverFade).Disabled(!ready).Background(p.fill)
				if ready && (send.Hovered() || send.Pressed()) {
					send.Background(p.fill.Alpha(0.88))
				}
				if !ready {
					send.Background(p.fill.Alpha(0.42))
				}
				send.Children(func() {
					ui.Text(c, sendLabel).FontSize(m.textSmall).FontWeight(m.weightMedium).TextColor(p.fillText).SingleLine()
				})
				if send.Clicked() && ready && edit.submit != nil {
					edit.submit(edit.text)
				}
			})
		})
	})
}

func (a *app) messageEditButton(c *ui.Context, canEdit bool, start func()) ui.Element {
	button := a.iconButton(c, iconPencil, locales.AgentEditMessage(), false).Shrink(0).KeepFocus().Disabled(!canEdit)
	if !canEdit {
		button.Opacity(0.42)
	}
	if button.Clicked() && canEdit {
		start()
	}
	return button
}

func (w *roundtableWindow) editingMessage(message roundtable.Message) bool {
	return w.edit.active && message.ID != "" && message.ID == w.edit.msgID
}

func (w *roundtableWindow) startEditing(message roundtable.Message) {
	if w.meeting == nil {
		return
	}
	w.edit.begin(message.Text)
	w.edit.msgID = message.ID
	w.edit.targetID = w.meeting.room.MentionTarget(message.Text)
	w.edit.submit = func(text string) { w.submitEdit() }
	w.edit.cancel = func() { w.edit.stop() }
	w.focusDraft = false
	w.a.invalidate()
}

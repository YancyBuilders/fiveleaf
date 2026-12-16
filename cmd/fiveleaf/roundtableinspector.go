package main

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"

	"fiveleaf/internal/roundtable"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

type meetingInspector struct {
	budgetRoom  *roundtable.Room
	budgetDraft roundtable.InputBudget
	meetingPanelVisibility
	chatVisibility   meetingPanelVisibility
	inviting         bool
	query            string
	memory           meetingMemoryEditor
	planDepends      []string
	planDeliverables []string
	planChecks       []string
	planCommands     []string
	planFiles        []string
	planChecksSeen   []string
	planCommandsSeen []string
	planFilesSeen    []string
}

type meetingPanelVisibility struct{ open, hidden bool }

func (panel meetingPanelVisibility) visible(wide bool) bool {
	return panel.open || wide && !panel.hidden
}

func (panel *meetingPanelVisibility) setVisible(open bool) { panel.open, panel.hidden = open, !open }

func (panel *meetingInspector) switchView(from, to roundtableView) {
	if from == roundtableViewChat {
		panel.chatVisibility = panel.meetingPanelVisibility
		panel.meetingPanelVisibility = meetingPanelVisibility{}
	} else if to == roundtableViewChat {
		panel.meetingPanelVisibility = panel.chatVisibility
	}
	panel.inviting = false
}

func (w *roundtableWindow) returnToChat() {
	w.view = roundtableViewChat
	w.selectMember("")
	w.inspector = meetingInspector{memory: w.inspector.memory}
}

func (w *roundtableWindow) inspectorWidth(width float32) float32 {
	if w.memberID != "" {
		return min(408, width*0.44)
	}
	if width <= 1240 {
		return 224
	}
	return 244
}

func (w *roundtableWindow) memberInspector(c *ui.Context, snapshot roundtable.Snapshot, graph roundtable.Graph, width float32, wide bool) {
	p := w.pal
	panel := ui.Column(c.Key("member-inspector")).MinHeight(0).MinWidth(0).Background(p.editor)
	if material := materialOf(c); material.mica() {
		material.glassCard(panel, p, p.metricsOr().radiusCard)
	}
	if wide {
		panel.Width(w.inspectorWidth(width)).Shrink(0).BorderWidth(0, 0, 0, 1).BorderColor(p.border)
	} else {
		panel.Grow(1)
	}
	panel.Children(func() {
		ui.Row(c.Key("members-heading")).FillWidth().AlignItems(ui.Center).Padding(7, 8).Gap(3).Shrink(0).
			BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
			ui.Text(c, locales.RoundtableMembersHeading()).Grow(1).MinWidth(0).FontSize(12).FontWeight(600).TextColor(p.text)
			ui.Text(c, strconv.Itoa(len(w.meeting.speakers))).FontSize(10).FontFeatures("tnum").TextColor(p.muted)
			if roundtableIconButton(c, "hide-inspector", iconX, locales.ButtonClose(), p).Clicked() {
				w.inspector.setVisible(false)
				w.inspector.chatVisibility = w.inspector.meetingPanelVisibility
			}
		})
		switch {
		case w.inspector.inviting && !w.meeting.readOnly:
			w.inviteMoreMembers(c, snapshot)
		case w.memberID != "":
			if actionButton(c.Key("back"), locales.RoundtableBackToMembers(), iconChevronLeft).Margin(8, 10, 0, 10).AlignSelf(ui.Start).Clicked() {
				w.selectMember("")
			}
			w.taskHistory(c, snapshot)
		default:
			if !w.meeting.readOnly && w.meeting.group.CanInviteParticipant() {
				invite := actionButton(c.Key("invite"), locales.RoundtableInvite(), iconPlus).Margin(10, 11, 0, 11).MinHeight(30).
					AlignSelf(ui.Stretch).Justify(ui.Center).Shrink(0).Radius(7).Border(1, p.border).BorderStyle(ui.BorderDashed).Background(p.panel).TextColor(p.text)
				if invite.Hovered() || invite.FocusVisible() {
					invite.BorderColor(p.accent).TextColor(p.accent)
				}
				if invite.Clicked() {
					w.inspector.inviting, w.inspector.query = true, ""
				}
			}
			w.members(c, snapshot, graph)
			if w.err != "" && (!wide || w.view != roundtableViewChat) {
				ui.Text(c, w.err).FillWidth().MinWidth(0).Padding(6, 11).FontSize(12).TextColor(p.dangerFg).Selectable()
			}
		}
	})
}

func (w *roundtableWindow) collaborationSettings(c *ui.Context, snapshot roundtable.Snapshot) {
	ui.Scroll(c.Key("collaboration")).Grow(1).MinHeight(0).Padding(14).Children(func() { w.collaborationContent(c, snapshot) })
}

func (w *roundtableWindow) collaborationContent(c *ui.Context, snapshot roundtable.Snapshot) {
	p := w.pal
	ui.Column(c.Key("collaboration-column")).FillWidth().Gap(12).Children(func() {
		w.chairSettings(c, snapshot)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			if ui.Text(c, locales.RoundtableExpandReplies()).FontSize(12.5).TextColor(p.text).Grow(1).MinWidth(0).Cursor(ui.CursorPointer).Clicked() {
				w.showFullReplies = !w.showFullReplies
			}
			ui.Switch(c, &w.showFullReplies).Label(locales.RoundtableExpandReplies())
		})
		if w.meeting.readOnly {
			return
		}
		if w.confirmClear {
			w.confirmClearMeeting(c)
		} else if actionButton(c.Key("clear"), locales.AgentClearChat(), iconTrash).AlignSelf(ui.Start).Clicked() {
			w.confirmClear = true
		}
		if w.err != "" {
			ui.Text(c, w.err).FontSize(12).TextColor(p.dangerFg).Selectable()
		}
	})
}

// groupSettings edits the announcement and automatic round limit of an open
// meeting. They are separate from memory and from the system prompt.
func (w *roundtableWindow) groupSettings(c *ui.Context, snapshot roundtable.Snapshot) {
	ui.Scroll(c.Key("group-settings")).Grow(1).FillWidth().MinHeight(0).Padding(14).Children(func() { w.groupSettingsContent(c, snapshot) })
}

func (w *roundtableWindow) groupSettingsContent(c *ui.Context, snapshot roundtable.Snapshot) {
	p := w.pal
	editable := !w.meeting.readOnly && !snapshot.Busy && w.meeting.changing == nil
	ui.Column(c.Key("group-settings-column")).FillWidth().Gap(10).Children(func() {
		if room := w.meeting.room; room != nil {
			memory := room.Memory()
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				ui.Text(c, locales.BotSharedResources()).FontSize(15).FontWeight(600).Grow(1).TextColor(p.text)
				if actionButton(c.Key("memory"), locales.RoundtableMemoryTab(), meetingMemoryIcon).Clicked() {
					w.openMeetingMemory()
				}
			})
			w.groupBudget(c, room, memory.Budget, editable)
			if memory.Budget.Total == 0 && memory.HistoryTokens > 0 {
				historyBudgetPicker(c, memory.HistoryTokens, editable && memory.Shared, p, func(tokens int) {
					w.changeMemory(func(room *roundtable.Room) error { return room.SetHistoryTokens(tokens) }, nil)
				})
			}
		}
		w.groupBasics(c, snapshot)
	})
}

func (w *roundtableWindow) groupBasics(c *ui.Context, snapshot roundtable.Snapshot) {
	p := w.pal
	editable := !w.meeting.readOnly && !snapshot.Busy && w.meeting.changing == nil
	announcement := snapshot.Announcement
	limit := float64(snapshot.AutoRoundLimit)
	if limit < 1 {
		limit = roundtable.DefaultAutoRoundLimit
	}
	ui.Column(c.Key("basic-settings")).FillWidth().Gap(10).Children(func() {
		ui.Text(c, locales.RoundtableAnnouncement()).FontSize(12.5).FontWeight(600).TextColor(p.text)
		ui.Text(c, locales.RoundtableAnnouncementHint()).FontSize(11.5).TextColor(p.muted).LineHeight(1.4)
		ui.TextArea(c.Key("announcement"), &announcement).Label(locales.RoundtableAnnouncement()).
			FillWidth().Height(110).FontSize(12.5).Disabled(!editable)
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, locales.RoundtableAutoRoundLimit()).FontSize(12.5).TextColor(p.text).Grow(1).MinWidth(0)
			if ui.Stepper(c, &limit, 1, roundtable.MaxAutoRoundLimit, 1).Label(locales.RoundtableAutoRoundLimit()).Disabled(!editable).Changed() && editable {
				w.saveGroupSettings(announcement, int(limit))
			}
		})
		if !editable {
			ui.Text(c, locales.RoundtableGroupSettingsBusy()).FontSize(11.5).TextColor(p.muted)
		}
		if editable && announcement != snapshot.Announcement && !snapshot.Busy {
			if actionButton(c.Key("save-group"), locales.ButtonSave(), nil).Clicked() {
				if snapshot.AutoRoundLimit == roundtable.UnlimitedAutoRounds {
					limit = roundtable.UnlimitedAutoRounds
				}
				w.saveGroupSettings(announcement, int(limit))
			}
		}
		if w.err != "" {
			ui.Text(c, w.err).FontSize(12).TextColor(p.dangerFg).Selectable()
		}
	})
}

func (w *roundtableWindow) groupBudget(c *ui.Context, room *roundtable.Room, saved roundtable.InputBudget, editable bool) {
	state := &w.inspector
	if state.budgetRoom != room {
		state.budgetDraft = saved
		state.budgetRoom = room
	}
	budgetEditor(c, w.pal, &state.budgetDraft, saved, editable, false, func(next roundtable.InputBudget) {
		w.changeMemory(func(target *roundtable.Room) error { return target.SetInputBudget(next) }, nil)
	})
	if state.memory.err != "" {
		ui.Text(c, state.memory.err).TextColor(w.pal.dangerFg).FontSize(12)
	}
}

func budgetEditor(c *ui.Context, pal *palette, draft *roundtable.InputBudget, saved roundtable.InputBudget, editable, wide bool, save func(roundtable.InputBudget)) {
	values := []int{0, 2000, 4000, 8000, 16000, 32000}
	options := []string{locales.BotAppDefault(), "2,000 tok", "4,000 tok", "8,000 tok", "16,000 tok", "32,000 tok"}
	chosen := options[max(0, slices.Index(values, draft.Total))]
	column := ui.Column(c.Key("group-budget")).FillWidth().Gap(12)
	if wide {
		column.Gap(18).Padding(8, 0)
		if _, height := c.Size(); height < 720 {
			column.Gap(10).Padding(0)
		}
	} else {
		column.Radius(settingsCardRadius).Padding(14).Border(1, pal.border)
	}
	column.Children(func() {
		line := func(label string, body func(ui.Element)) {
			row := ui.Row(c.Key(label)).FillWidth().Gap(10)
			if wide {
				row.AlignItems(ui.Center).Wrap()
			} else {
				row.Column()
			}
			row.Children(func() {
				ui.Text(c, label).FontSize(15).FontWeight(600).TextColor(pal.text)
				if wide {
					ui.Spacer(c)
				}
				field := ui.Box(c.Key("field")).Column()
				if wide {
					field.Width(265).Shrink(1)
				}
				body(field)
			})
		}
		line(locales.GroupInputBudget(), func(field ui.Element) {
			field.Children(func() {
				if ui.Select(c.Key("total"), &chosen, options).Label(locales.GroupInputBudget()).FillWidth().Height(settingsControlHeight).Radius(settingsControlRadius).Disabled(!editable).Changed() && editable {
					draft.Total = values[slices.Index(options, chosen)]
					if draft.Total == 0 {
						draft.Strict = false
					}
				}
			})
		})
		ui.Text(c, locales.GroupBudgetHint()).FontSize(12).LineHeight(1.4).TextColor(pal.muted)
		if draft.Total > 0 {
			labels := []string{locales.GroupBudgetRole(), locales.GroupBudgetHistory(), locales.GroupBudgetMemory(), locales.GroupBudgetTools(), locales.GroupBudgetTask()}
			colors := []ui.Color{pal.accent, ui.RGB(54, 109, 209), ui.RGB(28, 139, 104), pal.modified, pal.muted}
			parts := draft.Allocation()
			ui.Row(c.Key("shares")).FillWidth().Gap(5).Children(func() {
				for index, part := range parts {
					ui.Spacer(c.Key(index)).Width(0).Grow(float32(part)).Height(14).Radius(4).Background(colors[index])
				}
			})
			for index, part := range parts {
				ui.Row(c.Key(index)).FillWidth().MinHeight(34).AlignItems(ui.Center).Gap(10).Children(func() {
					ui.Spacer(c).Grow(0).Shrink(0).Width(10).Height(10).Radius(3).Background(colors[index])
					ui.Text(c, labels[index]).FontSize(14).TextColor(pal.text).MinWidth(0).Grow(1)
					ui.Text(c, strconv.Itoa(part)+" tok").Width(88).TextAlign(ui.End).FontFeatures("tnum").FontSize(14).FontWeight(500).TextColor(pal.text)
					ui.Text(c, strconv.Itoa(part*100/draft.Total)+"%").Width(42).TextAlign(ui.End).FontFeatures("tnum").FontSize(14).TextColor(pal.muted)
				})
			}
			ui.Box(c).FillWidth().Height(1).Margin(8, 0).Background(pal.border)
			policies := []string{locales.GroupBudgetTrim(), locales.GroupBudgetStop()}
			policy := policies[0]
			if draft.Strict {
				policy = policies[1]
			}
			line(locales.GroupBudgetOverflow(), func(field ui.Element) {
				field.Children(func() {
					if ui.Select(c.Key("policy"), &policy, policies).Label(locales.GroupBudgetOverflow()).FillWidth().Height(settingsControlHeight).Radius(settingsControlRadius).Disabled(!editable).Changed() && editable {
						draft.Strict = policy == policies[1]
					}
				})
			})
		}
		disabled := !editable || *draft == saved
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c).Grow(1)
			if actionButton(c.Key("cancel"), locales.ButtonCancel(), nil).Disabled(disabled).Clicked() && !disabled {
				*draft = saved
			}
			button := ui.Button(c.Key("save"), locales.GroupBudgetSave()).Disabled(disabled).Height(36).Radius(9).Padding(0, 18)
			if !disabled {
				button.Background(pal.fill).TextColor(c.Theme().AccentText)
			}
			if button.Clicked() && !disabled {
				save(*draft)
			}
		})
	})
}

func (w *roundtableWindow) saveGroupSettings(announcement string, limit int) {
	w.changeMeeting(meetingMemoryChange, func(room *roundtable.Room) error {
		group, err := room.SetRoomSettings(announcement, limit)
		if err == nil {
			w.meeting.group = group
		}
		return err
	}, func(meeting *agentMeeting, err error) {
		if w.closed || w.meeting != meeting {
			return
		}
		if err != nil {
			w.err = err.Error()
		} else {
			w.err = ""
		}
	})
}

func (w *roundtableWindow) inviteMoreMembers(c *ui.Context, snapshot roundtable.Snapshot) {
	p := w.pal
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Padding(9).Gap(6).Children(func() {
		if actionButton(c, locales.RoundtableBackToMembers(), iconChevronLeft).AlignSelf(ui.Start).Clicked() {
			w.inspector.inviting = false
		}
		ui.TextInput(c.Key("invite-filter"), &w.inspector.query).FillWidth().Label(locales.RoundtableFindMembers()).Placeholder(locales.RoundtableFindMembers()).AutoFocus()
		ui.Scroll(c.Key("invite-more")).Grow(1).MinHeight(0).Children(func() {
			count := 0
			query := strings.ToLower(strings.TrimSpace(w.inspector.query))
			for _, candidate := range w.a.meetingInvitations() {
				if slices.ContainsFunc(w.meeting.speakers, func(s meetingSpeaker) bool { return s.ID == candidate.ID }) || !strings.Contains(strings.ToLower(candidate.Name+" "+candidate.ID+" "+candidate.Provider), query) {
					continue
				}
				count++
				label := locales.RoundtableAddMember(candidate.Name)
				row := ui.ButtonBase(c.Key(candidate.ID)).FillWidth().MinHeight(40).Padding(6).Gap(6).AlignItems(ui.Center).Label(label).Disabled(candidate.problem != "" || snapshot.Busy).Tooltip(candidate.detail())
				if row.Hovered() {
					row.Background(p.hover)
				}
				row.Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							meetingDot(c, p, candidate)
							ui.Text(c, candidate.Name).FontSize(12.5).TextColor(p.text).SingleLine().MinWidth(0)
						})
						ui.Text(c, cmp.Or(candidate.problem, candidate.detail())).FontSize(10.5).TextColor(p.muted).SingleLine()
					})
					ui.Icon(c, iconPlus).FontSize(13).TextColor(p.muted)
				})
				if row.Clicked() {
					w.post(func() { w.addParticipant(candidate.Participant) })
				}
			}
			if count == 0 {
				ui.Text(c, locales.RoundtableNoInvites()).FontSize(12).TextColor(p.muted).Padding(6)
			}
		})
		if snapshot.Busy {
			ui.Text(c, locales.RoundtableInviteAfterTurn()).FontSize(12).TextColor(p.muted)
		}
		if w.err != "" {
			ui.Text(c, w.err).FontSize(12).TextColor(p.dangerFg)
		}
	})
}

func (w *roundtableWindow) addParticipant(ref roundtable.Participant) {
	meeting := w.meeting
	if meeting == nil || meeting.readOnly || w.creating {
		return
	}
	if meeting.room.Snapshot().Busy {
		w.err = locales.RoundtableInviteAfterTurn()
		return
	}
	providers := w.a.agentProviders()
	if candidate := w.a.resolveSpeaker(ref, providers); candidate.problem != "" {
		w.err = candidate.problem
		return
	}
	binding := w.a.memberBinding(ref, providers)
	group, err := meeting.room.InviteParticipantWithBinding(ref, binding)
	if err != nil {
		w.err = err.Error()
		return
	}
	w.applyMemberGroup(group, providers)
}

func (w *roundtableWindow) removeParticipant(id string) {
	meeting := w.meeting
	if meeting == nil || meeting.readOnly || w.creating {
		return
	}
	if !meeting.library.Owns(w.a.root) {
		w.err = locales.SessionsMeetingReadOnly()
		return
	}
	previousTarget := meeting.room.MentionTarget(w.draft)
	_, previousToken := meeting.room.MentionBinding(w.draft)
	group, err := meeting.room.RemoveParticipant(id)
	if err != nil {
		switch {
		case errors.Is(err, roundtable.ErrTurnActive):
			w.err = locales.RoundtableRemoveAfterTurn()
		case errors.Is(err, roundtable.ErrUnknownAgent):
			w.err = locales.RoundtableTargetUnavailable()
		default:
			w.err = err.Error()
		}
		return
	}
	w.applyMemberGroup(group, w.a.agentProviders())
	if w.target == "" {
		newlyMatched := previousTarget == "" && meeting.room.MentionTarget(w.draft) != ""
		if previousTarget == id || newlyMatched {
			w.target, w.mentions.selectedToken = id, previousToken
		}
	}
	if w.target == id {
		w.viewGeneration++
	}
}

func (w *roundtableWindow) applyMemberGroup(group roundtable.Group, providers []agentProvider) {
	meeting := w.meeting
	meeting.group = group
	meeting.speakers = nil
	meeting.room.SetMembers(w.a.meetingMembers(meeting, providers))
	w.inspector.inviting, w.err = false, ""
	w.a.readSessionsNow()
}

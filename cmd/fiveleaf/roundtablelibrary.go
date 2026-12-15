package main

import (
	"cmp"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"fiveleaf/internal/bg"
	"fiveleaf/internal/roundtable"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

func (a *app) roundtableDataDir() string {
	dir := cmp.Or(os.Getenv("FIVELEAF_DATA_DIR"), os.Getenv("MAYOI_DATA_DIR"))
	if dir == "" {
		path := a.settings.Path()
		if path == "" {
			path = settingsPath()
		}
		if path != "" {
			dir = filepath.Dir(path)
		}
	}
	return dir
}

func (a *app) roundtableLibrary() (roundtable.Library, error) {
	return roundtable.ProjectLibrary(a.roundtableDataDir(), a.root)
}

func (w *roundtableWindow) newGroup() {
	if !agentCapabilityEnabled {
		w.creating = false
		return
	}
	w.viewGeneration++
	w.closeDrawer()
	w.creating, w.topic, w.brief, w.err = true, "", "", ""
	w.templateBrief = ""
	w.showSpecialists = false
	w.welcome, w.templateWelcome = "", ""
	w.templateAnnouncement = ""
	w.createHumanChair = false
	w.createChairBot = w.a.settings.RoundtableChairBot
	w.announcement = w.a.settings.RoundtableAnnouncement
	w.autoRoundLimit = roundtable.DefaultAutoRoundLimit
	if limit := w.a.settings.RoundtableAutoRoundLimit; limit > 0 && limit <= roundtable.MaxAutoRoundLimit {
		w.autoRoundLimit = limit
	}
	w.focusTopic = true
	w.selected = map[string]roundtable.Participant{}
	w.playbook = nil
	w.inviteScroll = ui.ScrollState{}
}

func (a *app) openMeetingRecord(lib roundtable.Library, id string) {
	a.meetingOpenSerial++
	if meetingRecordDeleting(lib, id) {
		return
	}
	if meeting := a.meeting; meeting != nil && meeting.library == lib && meeting.group.ID == id {
		a.showRoundtable(meeting)
		return
	}
	if closing := pendingMeetingCloses(meetingRecordKey{lib.Path(), id}); len(closing) > 0 {
		serial, root, window := a.meetingOpenSerial, a.root, a.meetingWindow
		var generation uint64
		if window != nil {
			generation = window.viewGeneration
		}
		bg.Go(func() {
			waitMeetingCloses(closing)
			a.post(func() {
				if !a.loadsClosed && a.meetingOpenSerial == serial && a.root == root && a.meetingWindow == window &&
					(window == nil || window.viewGeneration == generation) {
					a.openMeetingRecord(lib, id)
				}
			})
		})
		return
	}
	group, err := lib.Group(id)
	if err == nil {
		var meeting *agentMeeting
		meeting, err = a.startMeeting(lib, group)
		if err == nil {
			a.showRoundtable(meeting)
			return
		}
	}
	a.fail("%s", locales.SessionsContinueFailed(err.Error()))
}

type meetingDraft struct{ text, target, mention string }

func (w *roundtableWindow) enter(meeting *agentMeeting) {
	if w.creating || w.meeting != meeting {
		w.viewGeneration++
	}
	if w.meeting == meeting {
		w.creating = false
		return
	}
	if previous := w.meeting; previous != nil {
		key := previous.library.Key() + "/" + previous.group.ID
		if w.draft == "" && w.target == "" {
			delete(w.drafts, key)
		} else {
			w.drafts[key] = meetingDraft{w.draft, w.target, w.mentions.selectedToken}
		}
	}
	w.meeting, w.creating, w.confirmClear = meeting, false, false
	w.closeDrawer()
	draft := w.drafts[meeting.library.Key()+"/"+meeting.group.ID]
	w.draft, w.target, w.mentions = draft.text, draft.target, meetingMentionPicker{selectedToken: draft.mention}
	w.lastActivity, w.err = "", ""
	w.view, w.graphSel, w.pinsExpanded = roundtableViewChat, "", false
	w.resetTimeline()
	w.inspector, w.media, w.focusDraft = meetingInspector{}, nil, false
	w.selectMember("")
	w.page, w.pageCursors, w.pageGraph = nil, nil, roundtable.Graph{}
	w.membersScroll, w.scroll = ui.ScrollState{}, ui.ScrollState{Y: math.MaxFloat32}
}

func (w *roundtableWindow) invitation(choice meetingSpeaker) (roundtable.Participant, bool) {
	if choice.ID == roundtable.ModeratorID {
		return choice.Participant, !w.createHumanChair && choice.problem == ""
	}
	ref, selected := w.selected[choice.ID]
	if choice.problem != "" {
		return choice.Participant, selected
	}
	if !selected && !strings.HasPrefix(choice.ID, "agent:") {
		// Preset and stable role IDs can describe the same seat while a
		// template is applied. Keep them in sync so the picker never shows one
		// selected row and stores a different one.
		stable := stableRoleForMember(choice.ID)
		for id, candidate := range w.selected {
			if id != choice.ID && stableRoleForMember(id) == stable {
				return candidate, true
			}
		}
	}
	return ref, selected
}

// unavailableSelection returns a visible reason while a selected seat still
// points at a missing or disabled Agent. It lets the user fix that row before
// the form silently drops it.
func (w *roundtableWindow) unavailableSelection() string {
	choices := w.a.meetingInvitations()
	for _, choice := range choices {
		if _, selected := w.invitation(choice); selected && choice.problem != "" {
			if choice.ID == roundtable.ModeratorID {
				continue
			}
			return locales.RoundtableInvitationsUnavailable()
		}
	}
	return ""
}

func (w *roundtableWindow) moderatorProblem() string {
	for _, choice := range w.creationChoices(w.a.meetingInvitations()) {
		if choice.ID == roundtable.ModeratorID {
			return choice.problem
		}
	}
	return ""
}

func (w *roundtableWindow) invitations(choices []meetingSpeaker) []roundtable.Participant {
	var members []roundtable.Participant
	for _, choice := range choices {
		ref, selected := w.invitation(choice)
		if selected && choice.problem != "" {
			continue
		}
		if !selected || choice.problem != "" || ref.Provider != choice.Provider {
			continue
		}
		if slices.ContainsFunc(members, func(member roundtable.Participant) bool {
			return stableRoleForMember(member.ID) == stableRoleForMember(ref.ID)
		}) {
			continue
		}
		if ref.ID == roundtable.ModeratorID {
			members = slices.Insert(members, 0, ref)
		} else {
			members = append(members, ref)
		}
	}
	return members
}

func (w *roundtableWindow) validInvitations(members []roundtable.Participant) bool {
	if len(members) > roundtable.MaxMembers {
		return false
	}
	if w.unavailableSelection() != "" {
		return false
	}
	if len(members) != 0 && members[0].ID == roundtable.ModeratorID {
		return !w.createHumanChair && len(members) == seatCount(w.selected)+1
	}
	return w.createHumanChair && (len(members) == seatCount(w.selected) || seatCount(w.selected) == 0)
}

func seatCount(selected map[string]roundtable.Participant) int {
	seats := map[string]bool{}
	for id := range selected {
		seats[stableRoleForMember(id)] = true
	}
	return len(seats)
}

func stableRoleForMember(id string) string {
	if roleID, ok := strings.CutPrefix(id, "roundtable:"); ok {
		return roleID
	}
	presetID, ok := strings.CutPrefix(id, "preset:")
	if !ok {
		return id
	}
	for _, preset := range agentRolePresets {
		if preset.id == presetID {
			if role := preset.roundtableRoleID(); role != "" {
				return role
			}
		}
	}
	return id
}

func (w *roundtableWindow) createGroup() {
	choices := w.creationChoices(w.a.meetingInvitations())
	members := w.invitations(choices)
	if len(w.selected) != 0 && (len(members) == 0 || len(members) < seatCount(w.selected)) {
		w.err = locales.RoundtableTargetUnavailable()
		return
	}
	if w.unavailableSelection() != "" {
		w.err = locales.RoundtableInvitationsUnavailable()
		return
	}
	if !w.validInvitations(members) {
		w.err = locales.RoundtableTargetUnavailable()
		return
	}
	lib, err := w.a.roundtableLibrary()
	if err != nil {
		w.err = err.Error()
		return
	}
	bindings := w.meetingBindings(members, choices)
	var book *roundtable.Playbook
	if !w.createHumanChair && slices.Contains(w.playbook, roundtable.DeployRoleID) {
		book, err = w.playbookFor(members)
		if err != nil {
			w.err = err.Error()
			return
		}
	}
	group, err := lib.CreateWithSnapshot(w.topic, w.announcement, w.welcome, w.autoRoundLimit, members, bindings, w.createHumanChair, book)
	if err == nil {
		w.a.readSessionsNow()
		var meeting *agentMeeting
		meeting, err = w.a.startMeeting(lib, group)
		if err == nil {
			w.enter(meeting)
			return
		}
	}
	w.err = err.Error()
}

// meetingBindings snapshots the role, Agent, model and prompt selected for
// each invited member. The record is written with the meeting, so reopening
// it later does not depend on whatever the live settings say then.
func (w *roundtableWindow) meetingBindings(members []roundtable.Participant, choices []meetingSpeaker) []roundtable.BindingSnapshot {
	byID := make(map[string]meetingSpeaker, len(choices))
	for _, choice := range choices {
		byID[choice.ID] = choice
	}
	var bindings []roundtable.BindingSnapshot
	for _, member := range members {
		choice, ok := byID[member.ID]
		if !ok {
			continue
		}
		roleID := stableRoleForMember(member.ID)
		if !roundtable.ValidRoleID(roleID) {
			roleID = ""
		}
		prompt := choice.role.Prompt
		if prompt == "" {
			if role, ok := roundtable.LookupRoleExact(roleID); ok {
				prompt = role.Norms
			}
		}
		version := 0
		if roleID != "" {
			if role, ok := roundtable.LookupRoleExact(roleID); ok {
				version = role.Version
			}
		}
		bindings = append(bindings, roundtable.BindingSnapshot{
			Thinking: choice.role.Thinking, ReadOnly: choice.role.ReadOnly,
			MemberID: member.ID,
			RoleID:   roleID, RoleName: participantName(member, choice),
			BindingID: member.Provider, AgentID: member.Provider,
			Model: choice.role.Model, Prompt: prompt, Version: version,
		})
	}
	return bindings
}

// participantName keeps a caller-supplied participant name in the snapshot.
// Tests and older callers can create members without the live invitation, and
// the meeting record still needs a stable display name for replay.
func participantName(member roundtable.Participant, choice meetingSpeaker) string {
	if strings.TrimSpace(member.Name) != "" {
		return member.Name
	}
	return choice.Name
}

func (w *roundtableWindow) createView(c *ui.Context) {
	p := w.pal
	ui.Row(c.Key("create-header")).Height(54).FillWidth().Shrink(0).AlignItems(ui.Center).Gap(10).Padding(0, 16).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Children(func() {
		ui.Icon(c, iconMessageText).FontSize(19).TextColor(p.accent)
		ui.Text(c, locales.RoundtableNew()).FontSize(15).FontWeight(600).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
		if w.meeting != nil && ui.Button(c, locales.ButtonCancel()).Clicked() {
			w.enter(w.meeting)
		}
	})
	ui.Column(c.Key("create-body")).Grow(1).MinHeight(0).FillWidth().AlignItems(ui.Center).Padding(10, 22, 16, 22).Children(func() {
		w.inviteForm(c)
	})
}

func (w *roundtableWindow) inviteForm(c *ui.Context) {
	p := w.pal
	choices := w.a.meetingInvitations()
	if host := slices.IndexFunc(choices, func(s meetingSpeaker) bool { return s.ID == roundtable.ModeratorID }); host > 0 {
		first := choices[host]
		copy(choices[1:host+1], choices[:host])
		choices[0] = first
	}
	for id := range w.selected {
		if !slices.ContainsFunc(choices, func(speaker meetingSpeaker) bool { return speaker.ID == id }) {
			delete(w.selected, id)
			w.err = locales.RoundtableTargetUnavailable()
		}
	}
	ui.Column(c.Key("invite-form")).Fill().MaxWidth(760).Gap(14).Children(func() {
		ui.Row(c.Key("topic-heading")).FillWidth().MinWidth(0).AlignItems(ui.Center).Gap(8).Children(func() {
			label := ui.Text(c, locales.RoundtableTopic()).FontSize(13).FontWeight(600).TextColor(p.text).Grow(1).MinWidth(0)
			if label.Clicked() {
				w.focusTopic = true
			}
			w.templatePicker(c, choices)
		})
		ui.Column(c.Key("task")).FillWidth().Border(1, p.border).Radius(10).Padding(5).Children(func() {
			input := ui.TextInput(c.Key("topic"), &w.topic).FillWidth().Height(36).Border(0, p.border).FontSize(15).FontWeight(600).Label(locales.RoundtableTopic()).Placeholder(locales.RoundtableTopicExample())
			if w.focusTopic {
				input.Focus()
				w.focusTopic = false
			}
			ui.TextArea(c.Key("brief"), &w.brief).FillWidth().Height(52).Border(0, p.border).FontSize(13).Label(locales.RoundtableBrief()).Placeholder(locales.RoundtableBrief())
		})
		ui.Row(c.Key("meeting-settings")).FillWidth().Wrap().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Column(c).Grow(1).Children(func() { w.createHumanChair, _ = w.chairPicker(c, w.createHumanChair, false) })
			generate := w.generatedAnnouncement()
			if generate != "" && w.announcement != generate &&
				actionButton(c.Key("generate-announcement"), locales.RoundtableAnnouncementGenerate(), iconSparkles).Clicked() {
				w.announcement = generate
			}
			ui.Text(c, locales.RoundtableAutoRoundLimit()).FontSize(12).TextColor(p.muted).SingleLine()
			ui.Text(c, strconv.Itoa(w.autoRoundLimit)).FontSize(14).FontWeight(600).TextColor(p.text)
			limit := float64(w.autoRoundLimit)
			if ui.Stepper(c, &limit, 1, roundtable.MaxAutoRoundLimit, 1).Label(locales.RoundtableAutoRoundLimit()).Changed() {
				w.autoRoundLimit = int(limit)
			}
		})
		if !w.createHumanChair {
			w.chairBotPicker(c, choices)
			choices = w.creationChoices(choices)
		}
		inviteLimit := roundtable.MaxMembers
		if !w.createHumanChair {
			inviteLimit--
		}
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(12).Children(func() {
			ui.Text(c, locales.RoundtableInvite()).FontSize(15).FontWeight(600).TextColor(p.text)
			ui.Text(c, locales.RoundtableSelection(len(w.invitations(choices)))).FontSize(12).TextColor(p.muted).Grow(1)
			searchInput(c.Key("invite-search"), &w.inviteQuery, locales.CmdEditFind(), iconSearch).Width(160).MaxWidthPercent(40).Height(30)
		})
		query := strings.ToLower(strings.TrimSpace(w.inviteQuery))
		ui.Scroll(c.Key("invite-list")).TrackScroll(&w.inviteScroll).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).Gap(2).FillWidth().Children(func() {
				section := -1
				for _, choice := range choices {
					if query != "" && !strings.Contains(strings.ToLower(choice.Name+" "+choice.detail()), query) {
						continue
					}
					kind := invitationSection(choice)
					if kind != section {
						section = kind
						if kind == inviteSpecialists {
							icon := iconChevronRight
							if w.showSpecialists {
								icon = iconChevronDown
							}
							if actionButton(c.Key("specialists"), locales.RoomSpecialists(), icon).Clicked() {
								w.showSpecialists = !w.showSpecialists
							}
						} else if kind != inviteChair {
							title := [...]string{inviteCore: locales.RoomCommon(), inviteCustom: locales.RoomCustom(), inviteDirect: locales.RoomDirect()}
							ui.Text(c, title[kind]).FontSize(11).FontWeight(600).TextColor(p.muted).Padding(8, 8, 4, 8)
						}
					}
					ref, selected := w.invitation(choice)
					if kind == inviteSpecialists && !selected && !w.showSpecialists && query == "" {
						continue
					}
					host := choice.ID == roundtable.ModeratorID
					valid := choice.problem == "" && (!selected || ref.Provider == choice.Provider)
					disabled := host || !selected && (!valid || seatCount(w.selected) >= inviteLimit)
					row := ui.ButtonBase(c.Key(choice.ID)).Role(ui.RoleCheckBox).Checked(selected).Label(choice.Name).Description(choice.detail()).Disabled(disabled).
						FillWidth().MinHeight(48).BorderWidth(0, 0, 1, 0).BorderColor(p.border).Padding(0, 9).AlignItems(ui.Center).Gap(10)
					ink := p.text
					if selected {
						row.Background(p.accent.Alpha(0.10))
					}
					if !valid {
						ink = p.muted
					} else if !disabled {
						row.Cursor(ui.CursorPointer)
					}
					if row.Hovered() || row.FocusVisible() {
						row.Background(p.hover)
					}
					row.Children(func() {
						color := meetingInk(p, choice)
						ui.Box(c).Size(28, 28).Radius(8).Center().Background(color.Alpha(0.10)).Shrink(0).Children(func() {
							ui.Icon(c, cmp.Or(choice.icon, iconSparkles)).FontSize(15).TextColor(color)
						})
						ui.Text(c, choice.Name).FontSize(13).SingleLine().MinWidth(0).Grow(1).TextColor(ink)
						if role, ok := roundtable.LookupRoleExact(stableRoleForMember(choice.ID)); ok && role.Identity != "" && row.Bounds().W >= 480 {
							ui.Text(c, role.Identity).WidthPercent(40).SingleLine().Ellipsis("…").Tooltip(role.Identity).FontSize(11).TextColor(p.muted)
						}
						detail := choice.detail()
						if host && selected {
							detail = locales.RoundtableAutoJoined()
						}
						ui.Text(c, detail).FontSize(11).SingleLine().WidthPercent(22).Ellipsis("…").TextColor(p.muted).Tooltip(choice.detail())
						mark := ui.Box(c).Size(16, 16).Radius(4).Border(1, p.border).Center()
						if selected {
							mark.Background(p.accent).Children(func() { ui.Icon(c, iconCheck).FontSize(12).TextColor(p.editor) })
						}
					})
					if !disabled && row.Clicked() {
						w.playbook = nil
						if selected {
							delete(w.selected, choice.ID)
						} else {
							w.selected[choice.ID] = choice.Participant
						}
					}
				}
			})
		})
		if w.err != "" {
			ui.Text(c, w.err).FontSize(12).TextColor(p.dangerFg).Selectable()
		}
		ui.Row(c.Key("create-footer")).BorderWidth(1, 0, 0, 0).BorderColor(p.border).AlignItems(ui.Center).Padding(12, 0, 0, 0).Gap(12).Children(func() {
			members := w.invitations(choices)
			validInvitations := w.validInvitations(members)
			count := len(members)
			label := ""
			if w.a.root != "" {
				label = filepath.Base(w.a.root)
			}
			if count > roundtable.MaxMembers && len(members) != 0 {
				label = locales.RoundtableSelection(count) + " / " + strconv.Itoa(roundtable.MaxMembers)
			} else if !w.createHumanChair && (count == 0 || members[0].ID != roundtable.ModeratorID) {
				label = locales.RoundtableModeratorUnavailable()
			} else if !w.createHumanChair && w.moderatorProblem() != "" {
				label = locales.RoundtableModeratorUnavailable()
			} else if !validInvitations {
				label = locales.RoundtableInvitationsUnavailable()
			}
			if problem := w.unavailableSelection(); problem != "" {
				label = problem
			} else if length := utf8.RuneCountInString(w.topic); length > roundtable.MaxTopicRunes {
				label = locales.RoundtableTopic() + "  " + strconv.Itoa(length) + " / " + strconv.Itoa(roundtable.MaxTopicRunes)
			}
			ui.Text(c, label).FontSize(12).TextColor(p.muted).Grow(1).MinWidth(0)
			invalid := !roundtable.ValidTopic(w.topic) || !validInvitations
			if ui.Button(c, locales.RoundtableCreate()).Disabled(invalid).Clicked() {
				w.post(func() {
					w.createGroup()
					if !w.creating {
						w.draft = w.brief
					}
				})
			}
			if ui.PrimaryButton(c, locales.RoundtableStart()).Disabled(invalid).Clicked() {
				w.post(func() {
					w.createGroup()
					if !w.creating && w.meeting != nil {
						w.draft = cmp.Or(strings.TrimSpace(w.brief), w.meeting.group.Topic)
						w.send()
					}
				})
			}
		})
	})
}

const meetingPageSize = 40

func (w *roundtableWindow) historyPage(c *ui.Context, snapshot roundtable.Snapshot) []roundtable.Message {
	messages := slices.DeleteFunc(slices.Clone(snapshot.Messages), func(message roundtable.Message) bool { return !message.InOverview() })
	earlier := snapshot.HasEarlier || len(messages) > meetingPageSize
	if w.page != nil {
		messages, earlier = w.page, w.moreBefore
	} else if len(messages) > meetingPageSize {
		messages = messages[len(messages)-meetingPageSize:]
	}
	if !earlier && w.page == nil {
		return messages
	}
	ui.Row(c.Key("history-pages")).Gap(8).Padding(5, 14).AlignItems(ui.Center).Children(func() {
		if ui.Button(c, locales.RoundtableEarlier()).FontSize(11.5).Disabled(!earlier).Clicked() && len(messages) > 0 {
			first := messages[0]
			cursor := roundtable.Message{ID: first.ID, Time: first.Time}
			cursors := append(slices.Clone(w.pageCursors), cursor)
			w.post(func() { w.loadPage(cursors) })
		}
		if w.page != nil && ui.Button(c, locales.RoundtableNewer()).FontSize(11.5).Clicked() {
			cursors := w.pageCursors[:len(w.pageCursors)-1]
			w.post(func() { w.loadPage(cursors) })
		}
	})
	return messages
}

func (w *roundtableWindow) loadPage(cursors []roundtable.Message) {
	if len(cursors) == 0 {
		w.page, w.pageCursors, w.pageGraph = nil, nil, roundtable.Graph{}
		w.scroll.Y = math.MaxFloat32
		return
	}
	page, err := w.meeting.room.EarlierOverviewPage(cursors[len(cursors)-1], meetingPageSize)
	if err != nil {
		w.err = err.Error()
		return
	}
	if len(page.Messages) == 0 {
		return
	}
	w.pageGraph = roundtable.BuildTaskGraph(roundtable.Snapshot{Messages: page.TaskContext})
	w.page, w.pageCursors, w.moreBefore = page.Messages, cursors, page.HasEarlier
	w.scroll.Y = 0
}

func (w *roundtableWindow) historyGraph() roundtable.Graph {
	return w.pageGraph
}

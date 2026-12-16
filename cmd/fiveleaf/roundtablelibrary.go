package main

import (
	"cmp"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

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
	w.creating, w.topic, w.err = true, "", ""
	w.templateBrief = ""
	w.showSpecialists = false
	w.welcome, w.templateWelcome = "", ""
	w.templateAnnouncement = ""
	w.createHumanChair = false
	w.createChairBot = w.a.settings.RoundtableChairBot
	w.announcement = w.a.settings.RoundtableAnnouncement
	w.autoRoundLimit = roundtable.UnlimitedAutoRounds
	w.inviteQuery = ""
	w.createAgents = nil
	w.assignedAgents = map[string]string{}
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

func (w *roundtableWindow) groupTitle() string {
	line, _, _ := strings.Cut(strings.TrimSpace(w.topic), "\n")
	title := []rune(strings.Join(strings.Fields(line), " "))
	return string(title[:min(roundtable.MaxTopicRunes, len(title))])
}

func (w *roundtableWindow) createGroup() {
	choices := w.a.meetingInvitations()
	agents := w.availableAgents(choices)
	choices = w.creationChoices(choices)
	members := w.invitations(choices)
	if len(w.selected) != 0 && (len(members) == 0 || len(members) < seatCount(w.selected)) {
		w.err = locales.RoundtableTargetUnavailable()
		return
	}
	if w.unavailableSelection() != "" {
		w.err = locales.RoundtableInvitationsUnavailable()
		return
	}
	if !w.validInvitations(members) || !w.assignBots(members, choices, agents) {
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
	group, err := lib.CreateWithSnapshot(w.groupTitle(), w.announcement, w.welcome, w.autoRoundLimit, members, bindings, w.createHumanChair, book)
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
		w.templatePicker(c, w.a.meetingInvitations())
		if text := w.generatedAnnouncement(); text != "" && text != w.announcement && actionButton(c.Key("generate-announcement"), locales.RoundtableAnnouncementGenerate(), iconSparkles).Clicked() {
			w.announcement = text
		}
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
	agents := w.availableAgents(choices)
	form := ui.Column(c.Key("invite-form")).Fill().MaxWidth(1004).Gap(12)
	form.Children(func() {
		ui.Scroll(c.Key("invite-list")).TrackScroll(&w.inviteScroll).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Gap(14).Padding(10, 18, 10, 4).Children(func() {
				w.createFields(c, choices)
				w.agentGrid(c, agents, form.Bounds().W)
				choices = w.creationChoices(choices)
				w.botGrid(c, choices, agents, form.Bounds().W)
			})
		})
		if w.err != "" {
			ui.Text(c, w.err).FontSize(12).TextColor(p.dangerFg).Selectable()
		}
		ui.Row(c.Key("create-footer")).BorderWidth(1, 0, 0, 0).BorderColor(p.border).AlignItems(ui.Center).Padding(12, 0, 0, 0).Gap(12).Children(func() {
			members := w.invitations(choices)
			validInvitations := w.validInvitations(members)
			count := len(members)
			label := locales.RoundtableAssignHint()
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
			}
			if len(w.createAgents) == 0 {
				label = locales.RoundtableAgents()
			}
			ui.Text(c, label).FontSize(13).TextColor(p.muted).Grow(1).MinWidth(0)
			invalid := !roundtable.ValidTopic(w.groupTitle()) || !validInvitations || len(w.createAgents) == 0
			if ui.Button(c, locales.RoundtableCreate()).Disabled(invalid).Clicked() {
				w.post(func() {
					w.createGroup()
					if !w.creating {
						w.draft = strings.TrimSpace(w.topic)
					}
				})
			}
			if ui.PrimaryButton(c, locales.RoundtableStart()).Disabled(invalid).Clicked() {
				w.post(func() {
					w.createGroup()
					if !w.creating && w.meeting != nil {
						w.draft = cmp.Or(strings.TrimSpace(w.topic), w.meeting.group.Topic)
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

package main

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"fiveleaf/internal/roundtable"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

func (w *roundtableWindow) botGrid(c *ui.Context, choices, agents []meetingSpeaker, width float32) {
	p := w.pal
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Wrap().Children(func() {
		ui.Text(c, locales.RoundtableInvite()).FontSize(18).FontWeight(600).TextColor(p.text)
		ui.Text(c, locales.RoundtableSelection(seatCount(w.selected))).FontSize(14).TextColor(p.muted).Grow(1)
		if len(w.assignedAgents) > 0 && w.createLink(c.Key("reset"), locales.RoundtableResetAgents(), false).Clicked() {
			clear(w.assignedAgents)
		}
		searchInput(c.Key("invite-search"), &w.inviteQuery, locales.BotSearch(), iconSearch).Width(222).MaxWidthPercent(100).Height(34).Radius(17)
	})
	query := strings.ToLower(strings.TrimSpace(w.inviteQuery))
	var bots, specialists, direct []meetingSpeaker
	for _, choice := range choices {
		if !strings.Contains(strings.ToLower(choice.Name+" "+choice.detail()), query) {
			continue
		}
		switch invitationSection(choice) {
		case inviteChair:
			continue
		case inviteDirect:
			if w.createAgents[choice.Provider] {
				direct = append(direct, choice)
			}
		case inviteSpecialists:
			specialists = append(specialists, choice)
		default:
			bots = append(bots, choice)
		}
	}
	cols := 1
	if width >= 560 {
		cols = 2
	}
	render := func(choice meetingSpeaker) { w.botCard(c, choice, agents) }
	createGrid(c, bots, cols, render)
	if len(specialists) > 0 {
		icon := iconChevronRight
		if w.showSpecialists {
			icon = iconChevronDown
		}
		if query == "" {
			toggle := ui.ButtonBase(c.Key("specialists")).Label(locales.RoomSpecialists()).FillWidth().Height(38).Radius(10).Padding(0, 14).AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).Background(p.muted.Alpha(0.065))
			if toggle.Hovered() || toggle.FocusVisible() || w.showSpecialists {
				toggle.Background(p.accent.Alpha(0.09))
			}
			toggle.Children(func() {
				ui.Text(c, locales.RoomSpecialists()).FontSize(14).FontWeight(600).TextColor(p.text)
				ui.Text(c, strconv.Itoa(len(specialists))).FontSize(12).TextColor(p.muted).Grow(1)
				ui.Icon(c, icon).FontSize(15).TextColor(p.accent)
			})
			if toggle.Clicked() {
				w.showSpecialists = !w.showSpecialists
			}
		}
		if !w.showSpecialists && query == "" {
			specialists = slices.DeleteFunc(specialists, func(choice meetingSpeaker) bool { _, selected := w.invitation(choice); return !selected })
		}
		createGrid(c, specialists, cols, render)
	}
	if len(direct) > 0 {
		ui.Text(c, locales.RoomDirect()).FontSize(13).TextColor(p.muted)
		createGrid(c, direct, cols, render)
	}
	if len(bots)+len(specialists)+len(direct) == 0 && query != "" {
		ui.Text(c, locales.RoundtableNoInvites()).TextColor(p.muted)
	}
}

func (w *roundtableWindow) botCard(c *ui.Context, choice meetingSpeaker, agents []meetingSpeaker) {
	p := w.pal
	_, selected := w.invitation(choice)
	limit := roundtable.MaxMembers
	if !w.createHumanChair {
		limit--
	}
	disabled := !selected && (choice.problem != "" || len(w.selected) >= limit)
	border := p.border
	if selected {
		border = p.accent.Alpha(.58)
	}
	direct := invitationSection(choice) == inviteDirect
	ui.Column(c.Key("bot:"+choice.ID)).Width(0).Grow(1).MinWidth(0).Radius(15).Border(1, border).Padding(0, 16).Children(func() {
		detail := choice.problem
		if detail == "" {
			role, _ := roundtable.LookupRoleExact(stableRoleForMember(choice.ID))
			detail = cmp.Or(role.Identity, choice.role.Prompt)
		}
		row := ui.ButtonBase(c.Key(choice.ID)).Label(choice.Name).Description(detail).Role(ui.RoleCheckBox).Checked(selected).Disabled(disabled).FillWidth().Height(68).AlignItems(ui.Center).Gap(12).Radius(9)
		if !disabled {
			row.Cursor(ui.CursorPointer)
			if row.Hovered() || row.FocusVisible() {
				row.Background(p.hover)
			}
		}
		row.Children(func() {
			ink := meetingInk(p, choice)
			ui.Box(c).Size(42, 42).Radius(13).Background(ink.Alpha(.11)).Center().Shrink(0).Children(func() { ui.Icon(c, cmp.Or(choice.icon, iconSparkles)).FontSize(21).TextColor(ink) })
			ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, choice.Name).SingleLine().Ellipsis("…").FontSize(15).FontWeight(600).TextColor(p.text)
				if detail != "" {
					ui.Text(c, detail).SingleLine().Ellipsis("…").Tooltip(detail).FontSize(12).TextColor(p.muted)
				}
			})
			w.createCheck(c, selected)
		})
		toggle := row.Clicked()
		if !direct {
			ui.Row(c).FillWidth().Height(43).AlignItems(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(p.border).Children(func() {
				ui.Text(c, locales.RoundtableExecutionAgent()).FontSize(12).TextColor(p.muted).Grow(1).SingleLine()
				if !selected {
					if w.createLink(c.Key("add:"+choice.ID), locales.RoundtableAddBot(), false, disabled).Clicked() {
						toggle = true
					}
					return
				}
				label := locales.RoundtableAutomatic()
				for _, agent := range agents {
					if w.assignedAgents[choice.ID] == agent.Provider {
						label = agent.Name
					}
				}
				w.createLink(c.Key("assign:"+choice.ID), label, true).MaxWidthPercent(60).Menu(func(menu *ui.Menu) {
					if menu.Item(locales.RoundtableAutomatic()).Chosen() {
						delete(w.assignedAgents, choice.ID)
					}
					for _, agent := range agents {
						if w.createAgents[agent.Provider] && menu.Item(agent.Name).Chosen() {
							w.assignedAgents[choice.ID] = agent.Provider
						}
					}
				})
			})
		}
		if toggle && !disabled {
			w.playbook = nil
			if selected {
				delete(w.selected, choice.ID)
				delete(w.assignedAgents, choice.ID)
			} else {
				w.selected[choice.ID] = choice.Participant
			}
		}
	})
}

func (w *roundtableWindow) availableAgents(choices []meetingSpeaker) []meetingSpeaker {
	var agents []meetingSpeaker
	first := w.createAgents == nil
	if first {
		w.createAgents = map[string]bool{}
	}
	for _, choice := range choices {
		if invitationSection(choice) == inviteDirect && choice.problem == "" {
			agents = append(agents, choice)
			if first {
				w.createAgents[choice.Provider] = true
			}
		}
	}
	for id := range w.createAgents {
		if !slices.ContainsFunc(agents, func(agent meetingSpeaker) bool { return agent.Provider == id }) {
			w.removeAgent(id)
		}
	}
	for id := range w.selected {
		if !slices.ContainsFunc(choices, func(choice meetingSpeaker) bool { return choice.ID == id }) {
			delete(w.selected, id)
			delete(w.assignedAgents, id)
			w.err = locales.RoundtableTargetUnavailable()
		}
	}
	return agents
}

func (w *roundtableWindow) removeAgent(id string) {
	delete(w.createAgents, id)
	delete(w.selected, "agent:"+id)
	for bot, agent := range w.assignedAgents {
		if id == agent {
			delete(w.assignedAgents, bot)
		}
	}
}

func (w *roundtableWindow) assignBots(members []roundtable.Participant, choices, agents []meetingSpeaker) bool {
	if len(w.createAgents) == 0 {
		return false
	}
	load := map[string]int{}
	fixed := map[string]string{}
	for _, member := range members {
		id := w.assignedAgents[member.ID]
		if strings.HasPrefix(member.ID, "agent:") {
			id = member.Provider
		}
		if id != "" {
			if !w.createAgents[id] {
				return false
			}
			load[id]++
			fixed[stableRoleForMember(member.ID)] = id
		}
	}
	for index, member := range members {
		role := stableRoleForMember(member.ID)
		id := fixed[role]
		if id == "" {
			avoid := ""
			switch role {
			case "role_engineering_implement_neutral_v1":
				avoid = fixed["role_engineering_review_contrarian_v1"]
			case "role_engineering_review_contrarian_v1":
				avoid = fixed["role_engineering_implement_neutral_v1"]
			}
			for _, agent := range agents {
				candidate := agent.Provider
				if !w.createAgents[candidate] || candidate == avoid && len(w.createAgents) > 1 {
					continue
				}
				if id == "" || load[candidate] < load[id] || load[candidate] == load[id] && candidate == member.Provider {
					id = candidate
				}
			}
			if id == "" {
				return false
			}
			load[id]++
			fixed[role] = id
		}
		if id == member.Provider {
			continue
		}
		members[index].Provider = id
		for pos := range choices {
			if choices[pos].ID == member.ID {
				choices[pos].role.Agent = id
				choices[pos].role.Model = ""
				choices[pos].role.Thinking = ""
				break
			}
		}
	}
	return true
}

func (w *roundtableWindow) createLink(c *ui.Context, text string, menu bool, disabled ...bool) ui.Element {
	off := len(disabled) > 0 && disabled[0]
	cursor := ui.CursorPointer
	if off {
		cursor = ui.CursorDefault
	}
	button := ui.ButtonBase(c).Label(text).AlignItems(ui.Center).Gap(4).Height(28).Radius(6).Padding(0, 4).Cursor(cursor).Disabled(off)
	if !off && (button.Hovered() || button.FocusVisible()) {
		button.Background(w.pal.hover)
	}
	button.Children(func() {
		color := w.pal.accent
		if off {
			color = w.pal.muted
		}
		ui.Text(c, text).TextColor(color).FontSize(13).SingleLine().MinWidth(0).Ellipsis("…")
		if menu {
			ui.Icon(c, iconChevronDown).FontSize(12).TextColor(color)
		}
	})
	return button
}

func (w *roundtableWindow) createFields(c *ui.Context, choices []meetingSpeaker) {
	p := w.pal
	ui.Row(c.Key("topic-heading")).FillWidth().AlignItems(ui.Center).Wrap().Gap(10).Children(func() {
		ui.Text(c, locales.RoundtableTopic()).FontSize(20).FontWeight(600).TextColor(p.text).SingleLine().Ellipsis("…").Grow(1).MinWidth(0)
		hostChoice := 0
		if w.createHumanChair {
			hostChoice = 1
		}
		wasHost := hostChoice
		baseTheme := c.Theme()
		segTheme := *baseTheme
		if p.dark {
			segTheme.Surface = p.surface
			segTheme.SurfaceHover = p.surfaceHover
			segTheme.SurfacePressed = p.surfacePressed.Mix(p.accent, 0.14)
		} else {
			segTheme.Surface = p.surfacePressed
			segTheme.SurfaceHover = p.surfaceHover
			segTheme.Background = p.surface
		}
		segTheme.Radius = 16
		c.SetTheme(&segTheme)
		ui.Segmented(c.Key("host"), &hostChoice, locales.RoundtableBotHost(), locales.RoundtableHumanChair()).FontSize(13).Shrink(0).Label(locales.RoundtableChair())
		c.SetTheme(baseTheme)
		if hostChoice != wasHost {
			w.createHumanChair = hostChoice == 1
			if !w.createHumanChair {
				delete(w.selected, w.createChairBot)
				delete(w.assignedAgents, w.createChairBot)
			}
		}
		if len(w.createAgents) > 0 {
			if candidates := chairBotChoices(choices); len(candidates) > 0 {
				chairBotLabel := locales.RoundtableChairBot()
				for _, choice := range choices {
					if choice.ID == w.createChairBot {
						chairBotLabel = locales.RoundtableChairBot() + " · " + choice.Name
					}
				}
				chairBot := w.createLink(c.Key("chair-bot"), chairBotLabel, true, w.createHumanChair).Shrink(0)
				chairBot.Menu(func(menu *ui.Menu) {
					if menu.Item(locales.AgentRoleRoundtableModerator()).Checked(w.createChairBot == "").Chosen() {
						w.createChairBot = ""
					}
					for _, choice := range candidates {
						if menu.Item(choice.Name).Checked(w.createChairBot == choice.ID).Chosen() {
							w.createChairBot = choice.ID
							delete(w.selected, choice.ID)
							delete(w.assignedAgents, choice.ID)
						}
					}
				})
			}
		}
		limit := locales.RoundtableUnlimited()
		if w.autoRoundLimit > 0 {
			limit = locales.RoundtableRounds(strconv.Itoa(w.autoRoundLimit))
		}
		actionButton(c.Key("rounds"), limit, iconChevronDown).Shrink(0).Menu(func(menu *ui.Menu) {
			if menu.Item(locales.RoundtableUnlimited()).Chosen() {
				w.autoRoundLimit = roundtable.UnlimitedAutoRounds
			}
			for round := 1; round <= roundtable.MaxAutoRoundLimit; round++ {
				if menu.Item(locales.RoundtableRounds(strconv.Itoa(round))).Chosen() {
					w.autoRoundLimit = round
				}
			}
		})
	})
	bg := p.muted.Alpha(0.075)
	ui.Column(c.Key("task")).FillWidth().Radius(14).Background(bg).Padding(7, 10).Children(func() {
		input := ui.TextArea(c.Key("topic"), &w.topic).FillWidth().Height(76).Border(0, p.border).Background(bg.Alpha(0)).FontSize(15).Label(locales.RoundtableBrief()).Placeholder(locales.RoundtableBrief())
		if w.focusTopic {
			input.Focus()
			w.focusTopic = false
		}
	})
}

func chairBotChoices(choices []meetingSpeaker) []meetingSpeaker {
	var candidates []meetingSpeaker
	for _, choice := range choices {
		if choice.ID == roundtable.ModeratorID || invitationSection(choice) == inviteDirect || choice.problem != "" {
			continue
		}
		candidates = append(candidates, choice)
	}
	return candidates
}

func (w *roundtableWindow) createCheck(c *ui.Context, selected bool) {
	mark := ui.Box(c).Size(18, 18).Shrink(0).Radius(9).Border(1, w.pal.muted.Alpha(.45)).Center()
	if selected {
		mark.Background(w.pal.accent).BorderColor(w.pal.accent).Children(func() { ui.Icon(c, iconCheck).FontSize(13).TextColor(w.pal.editor) })
	}
}

func createGrid(c *ui.Context, items []meetingSpeaker, cols int, render func(meetingSpeaker)) {
	for row := range slices.Chunk(items, cols) {
		ui.Row(c).FillWidth().Gap(14).Children(func() {
			for _, choice := range row {
				render(choice)
			}
			for range cols - len(row) {
				ui.Box(c).Width(0).Grow(1)
			}
		})
	}
}

func (w *roundtableWindow) agentGrid(c *ui.Context, agents []meetingSpeaker, width float32) {
	p := w.pal
	ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Text(c, locales.RoundtableAgents()).FontSize(18).FontWeight(600).TextColor(p.text)
		ui.Text(c, locales.RoundtablePicked(strconv.Itoa(len(w.createAgents))+" / "+strconv.Itoa(len(agents)))).FontSize(14).TextColor(p.muted).Grow(1)
		all := len(w.createAgents) == len(agents)
		label := locales.CmdEditSelectAll()
		if all {
			label = locales.LogClear()
		}
		if len(agents) > 0 && w.createLink(c.Key("all"), label, false).Clicked() {
			for _, agent := range agents {
				if all {
					w.removeAgent(agent.Provider)
				} else {
					w.createAgents[agent.Provider] = true
				}
			}
		}
	})
	if len(agents) == 0 {
		ui.Text(c, locales.PrefsRoundtableRoleNeedsAgent()).TextColor(p.muted)
		return
	}
	createGrid(c, agents, min(len(agents), max(1, int(width/160))), func(agent meetingSpeaker) {
		selected := w.createAgents[agent.Provider]
		card := ui.ButtonBase(c.Key("pick:"+agent.Provider)).Label(locales.AgentChoose()+" · "+agent.Name).Role(ui.RoleCheckBox).Checked(selected).Width(0).Grow(1).MinWidth(0).Height(48).AlignItems(ui.Center).Padding(0, 15).Gap(12).Border(1, p.border).Radius(11).Cursor(ui.CursorPointer)
		if selected {
			card.Background(p.accent.Alpha(.10)).BorderColor(p.accent.Alpha(.55))
		}
		if card.Hovered() || card.FocusVisible() {
			card.BorderColor(p.accent)
		}
		card.Children(func() {
			ui.Icon(c, agent.provider.chatMark(p)).FontSize(18).TextColor(meetingInk(p, agent))
			ui.Text(c, agent.Name).SingleLine().Ellipsis("…").MinWidth(0).Grow(1).Tooltip(agent.Name).FontSize(14).FontWeight(500).TextColor(p.text)
			w.createCheck(c, selected)
		})
		if card.Clicked() {
			if selected {
				w.removeAgent(agent.Provider)
			} else {
				w.createAgents[agent.Provider] = true
			}
		}
	})
}

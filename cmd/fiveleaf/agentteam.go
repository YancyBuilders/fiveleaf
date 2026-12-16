package main

import (
	"context"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"fiveleaf/internal/roundtable"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
	uiicons "github.com/smallnest/uix/components/lucide"
)

const teamInstructions = "Team mode for this turn: when useful and allowed by the user, delegate independent work using available native subagents, track assignments on the shared task board or plan, wait for results and summarize. Respect all restrictions and permissions. If delegation is unavailable, work directly and do not claim delegation."

type agentTeamState struct {
	enabled, selected     bool
	tab                   int
	tasks                 []agentPlan
	session, instructions string
	query                 string
	filter                int
	selection             any
}

func (team *agentTeamState) toggle() {
	team.enabled, team.selected = !team.enabled, true
}

func claudeTeamProvider(providers []agentProvider) agentProvider {
	for _, provider := range providers {
		if provider.config.Disabled || provider.config.EffectiveProtocol() != "cli" {
			continue
		}
		if provider.id == "claude" || strings.EqualFold(provider.config.Command, "claude") ||
			strings.Contains(strings.ToLower(provider.id+" "+provider.name), "claude") {
			return provider
		}
	}
	return agentProvider{}
}

func (a *app) startTeamMember(chat *agentChat, prompt string) *agentSubagent {
	if !chat.team.enabled || prompt == "" || a.root == "" || a.conn != nil {
		return nil
	}
	provider := claudeTeamProvider(a.agentProviders())
	if provider.id == "" {
		return nil
	}
	child := chat.ensureSubagent("claude:" + strconv.FormatInt(time.Now().UnixNano(), 36))
	child.title = "Claude"
	child.name = provider.name
	child.description = locales.RoundtableCollaboration()
	child.messages = append(child.messages, &agentMessage{role: "user", text: prompt})
	tool := &agentTool{id: child.id, title: "Claude", kind: "other", status: "in_progress", startedAt: child.startedAt, subagent: child, turn: child.turn}
	chat.tools = append(chat.tools, tool)
	taskIndex := len(chat.team.tasks)
	chat.team.tasks = append(chat.team.tasks, agentPlan{content: child.title + " · " + shortenTeamPrompt(prompt), status: "in_progress"})
	h := a.chatHandler(chat)
	adapter := cliAgentAdapter(a.root, provider)
	adapter.Dir = filepath.Clean(a.root)
	go func() {
		timeout := time.Duration(provider.config.ReplyTimeoutSeconds()) * time.Second
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		reply, err := adapter.Call(ctx, []roundtable.Message{{Role: "user", Text: prompt}})
		h.post(func() {
			child.finishThought()
			if err != nil {
				child.status, child.finishedAt = "failed", time.Now()
				child.description = err.Error()
				child.messages = append(child.messages, &agentMessage{role: "assistant", text: err.Error()})
			} else {
				child.status, child.finishedAt = "completed", time.Now()
				child.messages = append(child.messages, &agentMessage{role: "assistant", text: boundedAgentText(reply.Text)})
			}
			if taskIndex < len(chat.team.tasks) && slices.Contains(chat.tools, tool) {
				chat.team.tasks[taskIndex].status = child.status
			}
			tool.status, tool.finishedAt = child.status, child.finishedAt
			tool.text = child.messages[len(child.messages)-1].text
			h.workspace().gitChanged()
		})
	}()
	return child
}

func shortenTeamPrompt(prompt string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(prompt), "\n")
	if len([]rune(line)) > 40 {
		line = string([]rune(line)[:40]) + "…"
	}
	return line
}

func (a *app) runTeamCollaboration(chat *agentChat, prompt string) bool {
	if !chat.team.enabled {
		return false
	}
	provider := claudeTeamProvider(a.agentProviders())
	if provider.id == "" {
		return false
	}
	child := a.startTeamMember(chat, prompt)
	if child == nil {
		return false
	}
	return true
}

func (a *app) agentTeamPickerRow(context *ui.Context, chat *agentChat) {
	pal := a.pal
	label := locales.AgentTeamCollaboration()
	row := ui.ButtonBase(context.Key("team-setting")).Label(label).Tooltip(locales.AgentTeamHint()).
		FillWidth().Height(36).Shrink(0).Padding(0, 16).Gap(6).AlignItems(ui.Center)
	if row.Hovered() || row.FocusVisible() {
		row.Background(pal.hover)
	}
	row.Children(func() {
		ui.Text(context, label).FontSize(14).TextColor(pal.text).SingleLine().Grow(1).MinWidth(0).Ellipsis("…")
		toggle := ui.Switch(context, &chat.team.enabled).Label(label).Size(40, 23).Radius(12).Shrink(0).Cursor(ui.CursorPointer)
		if toggle.Changed() {
			chat.team.selected = true
		}
	})
	if row.Clicked() {
		chat.team.toggle()
	}
}

func (chat *agentChat) openTeamPage(child *agentSubagent) {
	if len(chat.permissions) == 0 {
		chat.page, chat.team.tab = workspaceTeam, 0
		chat.details.showAgents, chat.details.thread = false, child
	}
}

type teamEvent struct {
	key   any
	child *agentSubagent
	at    time.Time
	text  string
	tool  bool
}

func teamInterval(chat *agentChat, now time.Time) (start, end time.Time) {
	for _, child := range chat.subagents {
		if child == nil || child.startedAt.IsZero() {
			continue
		}
		if start.IsZero() || child.startedAt.Before(start) {
			start = child.startedAt
		}
		if !agentSubagentDone(child) {
			end = now
		} else if child.finishedAt.After(end) {
			end = child.finishedAt
		}
	}
	return start, end
}

func memberTint(pal *palette, child *agentSubagent) ui.Color {
	colors := [...]ui.Color{pal.accent, ui.RGB(0, 143, 185), ui.RGB(19, 151, 108)}
	return colors[child.avatar%len(colors)]
}

func workspaceAvatar(context *ui.Context, pal *palette, child *agentSubagent) {
	icon := iconAgent
	if preset, ok := agentRolePresetsForName(agentSubagentLabel(child)); ok {
		icon = preset.icon
	}
	ink := memberTint(pal, child)
	ui.Box(context).Size(32, 32).Radius(11).Center().Shrink(0).Background(ink.Alpha(0.12)).Children(func() {
		ui.Icon(context, icon).FontSize(17).TextColor(ink)
	})
}

func (a *app) teamTimeline(context *ui.Context, chat *agentChat, wide bool) {
	pal := a.pal
	now := time.Now()
	start, end := teamInterval(chat, now)
	if wide && end.After(start) {
		ui.Row(context).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(context, locales.WorkspaceMembers()).Width(234).FontSize(17).FontWeight(600).TextColor(pal.text)
			for tick := range 5 {
				if tick > 0 {
					ui.Spacer(context).Grow(1)
				}
				ui.Text(context, start.Add(end.Sub(start)*time.Duration(tick)/4).Format("15:04:05")).FontSize(11).TextColor(pal.muted).FontFeatures("tnum")
			}
			ui.Spacer(context).Width(96)
		})
	}
	for _, child := range chat.subagents {
		if child == nil {
			continue
		}
		if !wide {
			a.agentSubagentRow(context, chat, child)
			continue
		}
		label := agentSubagentLabel(child)
		status, done := agentSubagentStatus(child)
		ink := pal.accent
		if done {
			ink = ui.RGB(27, 147, 109)
		}
		switch child.status {
		case "failed":
			ink = pal.dangerFg
		case "cancelled":
			ink = pal.muted
		case "requires_action":
			ink = pal.modifiedFg
		}
		row := ui.ButtonBase(context.Key(child)).Label(label).Description(status).FillWidth().MinWidth(0).Padding(12).Gap(10).AlignItems(ui.Center).Radius(10).Cursor(ui.CursorPointer)
		if row.Hovered() || row.FocusVisible() {
			row.Background(pal.hover)
		}
		if row.Clicked() {
			chat.details.thread = child
		}
		if chat.details.returnTo == child {
			row.Focus().ScrollIntoView()
			chat.details.returnTo = nil
		}
		row.Children(func() {
			workspaceAvatar(context, pal, child)
			ui.Column(context).Width(170).Gap(4).Children(func() {
				ui.Text(context, label).FontSize(13).FontWeight(600).TextColor(pal.text).SingleLine().Ellipsis("…").Tooltip(label)
				ui.Text(context, subagentDuration(child.startedAt, child.finishedAt)).FontSize(11).TextColor(pal.muted)
			})
			ui.Box(context).Grow(1).MinWidth(0).Height(24).Draw(func(painter *ui.Painter, bounds ui.Rect) {
				if bounds.W < 6 || child.startedAt.IsZero() || !end.After(start) {
					return
				}
				for tick := range 5 {
					painter.Fill(ui.Rect{X: bounds.X + (bounds.W-1)*float32(tick)/4, Y: bounds.Y, W: 1, H: bounds.H}, pal.border, 0)
				}
				finish := child.finishedAt
				if !done {
					finish = now
				}
				if finish.Before(child.startedAt) {
					return
				}
				scale := bounds.W / float32(end.Sub(start))
				left := min(bounds.W-6, float32(child.startedAt.Sub(start))*scale)
				length := min(bounds.W-left, max(float32(6), float32(finish.Sub(child.startedAt))*scale))
				tint := memberTint(pal, child)
				painter.Fill(ui.Rect{X: bounds.X + left, Y: bounds.Y + 6, W: length, H: 12}, tint.Alpha(0.28), 6)
				painter.Fill(ui.Rect{X: bounds.X + left + length - 6, Y: bounds.Y + 9, W: 6, H: 6}, tint, 3)
			})
			ui.Text(context, status).Width(74).FontSize(12).TextColor(ink).SingleLine().TextAlign(ui.Center)
		})
	}
}

func (a *app) teamEventList(context *ui.Context, chat *agentChat, events []teamEvent, wide bool) {
	pal, team := a.pal, &chat.team
	ui.Row(context).FillWidth().Padding(12, 16).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
		for index, label := range []string{locales.InsightAll(), locales.AgentTeamMessages(), locales.AgentTools()} {
			button := ui.ButtonBase(context.Key(index)).Label(label).Checked(team.filter == index).Padding(5, 9).Radius(7).Cursor(ui.CursorPointer)
			if button.Clicked() {
				team.filter = index
			}
			if team.filter == index || button.Hovered() || button.FocusVisible() {
				button.Background(pal.hover)
			}
			button.Children(func() { ui.Text(context, label).TextColor(pal.text).FontSize(12) })
		}
		ui.Column(context).Grow(1).MinWidth(110).MaxWidth(320).Children(func() {
			a.searchField(context, "team-query", &team.query, locales.SidebarSearch(), nil, nil)
		})
	})
	query := strings.ToLower(strings.TrimSpace(team.query))
	events = slices.DeleteFunc(events, func(event teamEvent) bool {
		if team.filter == 1 && event.tool || team.filter == 2 && !event.tool {
			return true
		}
		return query != "" && !strings.Contains(strings.ToLower(agentSubagentLabel(event.child)+" "+event.text), query)
	})
	slices.SortStableFunc(events, func(left, right teamEvent) int { return right.at.Compare(left.at) })
	if len(events) == 0 {
		ui.Text(context, locales.SearchNoResults()).Padding(16).FontSize(13).TextColor(pal.muted)
		return
	}
	selected := slices.IndexFunc(events, func(event teamEvent) bool { return event.key == team.selection })
	if selected < 0 && wide {
		selected = 0
	}
	ui.Row(context).FillWidth().MinHeight(0).Grow(1).AlignItems(ui.Stretch).Children(func() {
		list := ui.Scroll(context.Key("events")).MinWidth(0).MinHeight(0).Grow(1).Padding(8, 16).Gap(8)
		if wide {
			list.Basis(0).Grow(42).Clip()
		}
		list.Children(func() {
			for index, event := range events {
				label := agentSubagentLabel(event.child)
				row := ui.ButtonBase(context.Key(event.key)).Column().Label(label).FillWidth().MinWidth(0).Padding(12).Gap(8).Radius(10).Border(1, pal.border).Cursor(ui.CursorPointer)
				if row.Clicked() {
					if !wide && selected == index {
						team.selection = nil
					} else {
						team.selection = event.key
					}
				}
				if index == selected {
					row.Background(pal.accent.Alpha(0.065)).Border(1, pal.accentDim)
				} else if row.Hovered() || row.FocusVisible() {
					row.Background(pal.hover)
				}
				row.Children(func() {
					ui.Row(context).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						subagentAvatar(context, event.child, 16)
						ui.Text(context, label).Grow(1).MinWidth(0).FontSize(13).FontWeight(600).SingleLine().TextColor(pal.text)
						if !event.at.IsZero() {
							ui.Text(context, event.at.Format("15:04:05")).FontSize(11).TextColor(pal.muted)
						}
					})
					text := ui.Text(context, event.text).FillWidth().MinWidth(0).FontSize(13).TextColor(pal.muted)
					if wide || selected != index {
						text.SingleLine().Ellipsis("…")
					}
				})
			}
		})
		if wide {
			event := events[selected]
			ui.Scroll(context.Key("detail").Key(event.key)).MinWidth(0).MinHeight(0).Grow(58).Basis(0).Clip().BorderWidth(0, 0, 0, 1).BorderColor(pal.border).Padding(20).Gap(16).Children(func() {
				ui.Row(context).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					subagentAvatar(context, event.child, 22)
					ui.Text(context, agentSubagentLabel(event.child)).FontSize(15).FontWeight(600).TextColor(pal.text).Grow(1).MinWidth(0).SingleLine()
					if a.iconButton(context, uiicons.Bot(), locales.AgentSubagents(), false).Clicked() {
						chat.details.thread = event.child
					}
				})
				ui.Text(context, event.text).FillWidth().FontSize(14).TextColor(pal.text)
			})
		}
	})
}

func (a *app) teamEvents(chat *agentChat) []teamEvent {
	var events []teamEvent
	for _, child := range chat.subagents {
		if child == nil {
			continue
		}
		collect := func(messages []*agentMessage, tools []*agentTool) {
			for _, message := range messages {
				if message.role == "assistant" && message.text != "" {
					events = append(events, teamEvent{key: message, child: child, at: message.startedAt, text: message.text})
				}
			}
			for _, tool := range tools {
				events = append(events, teamEvent{key: tool, child: child, at: tool.startedAt, text: a.subagentToolLabel(tool), tool: true})
			}
		}
		for _, turn := range child.previous {
			collect(turn.messages, turn.tools)
		}
		collect(child.messages, child.tools)
	}
	return events
}

func (a *app) teamPanel(context *ui.Context, chat *agentChat, wide bool) {
	pal, team := a.pal, &chat.team
	tasks, taskLabel := team.tasks, locales.AgentTeamTasks()
	if tasks == nil && len(chat.plan) > 0 {
		tasks, taskLabel = chat.plan, locales.AgentPlan()
	}
	tools := 0
	for _, child := range chat.subagents {
		if child != nil {
			tools += len(child.tools)
			for _, turn := range child.previous {
				tools += len(turn.tools)
			}
		}
	}
	completed := 0
	for _, task := range tasks {
		if task.status == "completed" {
			completed++
		}
	}
	start, end := teamInterval(chat, time.Now())
	duration := "—"
	if !start.IsZero() && !end.Before(start) {
		duration = subagentDuration(start, end)
	}
	if chat.activeSubagents() > 0 {
		context.After(time.Second)
	}
	padding := float32(16)
	if wide {
		padding = 38
	}
	compact := team.tab == 2
	top, gap := padding, float32(14)
	if compact {
		top, gap = 12, 6
	}
	ui.Column(context.Key("summary")).FillWidth().Padding(top, padding, 0, padding).Gap(gap).Shrink(0).Children(func() {
		ui.Row(context).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Icon(context, uiicons.UsersRound()).FontSize(17).TextColor(pal.accent)
			ui.Text(context, locales.RoundtableOverview()).FontSize(21).FontWeight(600).TextColor(pal.text).Grow(1).MinWidth(0).SingleLine()
			label := locales.AgentTeamEnable()
			if team.enabled {
				label = locales.AgentTeamDisable()
			}
			toggle := ui.ButtonBase(context.Key("enable")).Label(label).Tooltip(locales.AgentTeamHint()).Checked(team.enabled).Height(28).Padding(0, 10).Radius(14).Gap(6).AlignItems(ui.Center).Cursor(ui.CursorPointer).Background(pal.accent.Alpha(0.09))
			if toggle.Hovered() || toggle.FocusVisible() {
				toggle.Background(pal.accent.Alpha(0.18))
			}
			toggle.Children(func() {
				ui.Text(context, label).FontSize(12).TextColor(pal.accent)
			})
			if toggle.Clicked() {
				team.toggle()
			}
		})
		if wide && !compact && len(chat.subagents) > 0 {
			ui.Text(context, agentConversationTitle(chat)+"   /   "+findChatProvider(chat.provider, a.agentProviders()).name).FontSize(14).TextColor(pal.muted).SingleLine().Ellipsis("…")
		} else if !team.enabled {
			ui.Text(context, locales.AgentTeamHint()).FontSize(12).TextColor(pal.muted).FillWidth()
		}
		ui.Row(context).FillWidth().Radius(14).Background(pal.accent.Alpha(0.045)).Children(func() {
			for index, value := range []string{strconv.Itoa(len(chat.subagents)), strconv.Itoa(completed) + " / " + strconv.Itoa(len(tasks)), strconv.Itoa(tools), duration} {
				label := []string{locales.AgentTeamMembers(), locales.WorkspaceProgress(), locales.AgentToolCalls(), locales.WorkspaceDuration()}[index]
				ink := pal.text
				if index == 1 {
					ink = pal.accent
				}
				metric := ui.Column(context.Key(index)).Basis(0).Grow(1).MinWidth(0).Gap(4)
				size := float32(19)
				if wide && !compact {
					metric.Padding(16, 20).Gap(8)
					size = 26
				} else {
					metric.Padding(8, 4)
				}
				metric.Children(func() {
					ui.Text(context, label).FontSize(11).TextColor(pal.muted).SingleLine()
					ui.Text(context, value).FontSize(size).FontWeight(600).TextColor(ink).FontFeatures("tnum").SingleLine()
				})
			}
		})
		ui.Row(context).FillWidth().Gap(6).BorderWidth(0, 0, 1, 0).BorderColor(pal.border).Children(func() {
			for index, label := range []string{locales.AgentTeamMembers() + " · " + strconv.Itoa(len(chat.subagents)), taskLabel + " · " + strconv.Itoa(len(tasks)), locales.AgentTeamMessages()} {
				button := ui.ButtonBase(context.Key(index)).Label(label).Role(ui.RoleTab).Checked(team.tab == index).Height(34).MinWidth(0).Padding(0, 8).Center().Cursor(ui.CursorPointer)
				ink := pal.muted
				if team.tab == index {
					ink = pal.accent
					button.BorderWidth(0, 0, 2, 0).BorderColor(ink)
				} else if button.Hovered() || button.FocusVisible() {
					button.Background(pal.hover)
				}
				button.Children(func() { ui.Text(context, label).FontSize(13).FontWeight(500).TextColor(ink).SingleLine() })
				if button.Clicked() {
					team.tab = index
				}
			}
		})
	})
	if team.tab == 2 {
		a.teamEventList(context, chat, a.teamEvents(chat), wide)
		return
	}
	ui.Scroll(context.Key("board").Key(team.tab)).FillWidth().MinWidth(0).Grow(1).MinHeight(0).Padding(16, padding).Gap(5).Children(func() {
		if team.tab == 0 {
			if len(chat.subagents) == 0 {
				ui.Text(context, locales.AgentTeamEmpty()).FillWidth().TextColor(pal.muted).FontSize(13)
				return
			}
			a.teamTimeline(context, chat, wide)
			if !wide || len(tasks) == 0 {
				return
			}
			ui.Row(context).FillWidth().AlignItems(ui.Center).Padding(18, 0, 4, 0).Children(func() {
				ui.Text(context, locales.WorkspaceQueue()).Grow(1).FontSize(17).FontWeight(600).TextColor(pal.text)
				events := ui.ButtonBase(context.Key("all-events")).Label(locales.WorkspaceEvents()).Gap(6).Padding(6).Radius(7).AlignItems(ui.Center).Cursor(ui.CursorPointer)
				if events.Hovered() || events.FocusVisible() {
					events.Background(pal.hover)
				}
				events.Children(func() {
					ui.Text(context, locales.WorkspaceEvents()).FontSize(13).TextColor(pal.accent)
					ui.Icon(context, iconArrowRight).FontSize(14).TextColor(pal.accent)
				})
				if events.Clicked() {
					team.tab, team.query = 2, ""
				}
			})
		}
		if len(tasks) == 0 {
			ui.Text(context, locales.AgentTeamWaiting()).FontSize(13).TextColor(pal.muted)
		}
		for _, status := range []string{"in_progress", "pending", "completed"} {
			label, ink := locales.AgentStatusRunning(), pal.accent
			if status == "completed" {
				label, ink = locales.AgentStatusCompleted(), ui.RGB(27, 147, 109)
			} else if status == "pending" {
				label, ink = locales.AgentStatusPending(), pal.muted
			}
			for offset := range tasks {
				index := offset
				if status == "completed" {
					index = len(tasks) - 1 - offset
				}
				if tasks[index].status != status {
					continue
				}
				ui.Row(context.Key("task").Key(index)).FillWidth().Padding(10, 12).Gap(10).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(pal.border).Children(func() {
					ui.Box(context).Size(7, 7).Radius(4).Background(ink).Shrink(0)
					text, owner := tasks[index].content, ""
					if wide && team.tab == 0 && team.tasks != nil {
						if subject, rest, ok := strings.Cut(text, " · @"); ok {
							name, blocked, hasBlock := strings.Cut(rest, " · ← ")
							if name != "" && subject != "" {
								text, owner = subject, name
								if hasBlock {
									text += " · ← " + blocked
								}
							}
						}
					}
					ui.Text(context, text).Grow(1).MinWidth(0).FontSize(14).TextColor(pal.text)
					if owner != "" {
						ui.Text(context, owner).WidthPercent(25).FontSize(13).TextColor(pal.muted).SingleLine().Ellipsis("…").Tooltip(owner)
					}
					ui.Text(context, label).FontSize(11).TextColor(ink).Background(ink.Alpha(0.09)).Radius(6).Padding(4, 7).Shrink(0)
				})
			}
		}
	})
}

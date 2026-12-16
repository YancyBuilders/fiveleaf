package main

import (
	"strconv"

	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
	icons "github.com/smallnest/uix/components/lucide"
)

type agentWorkspacePage int

const (
	workspaceChat agentWorkspacePage = iota
	workspaceTeam
	workspaceTrace
)

func (a *app) workspaceTabs(context *ui.Context, chat *agentChat) {
	pal := a.pal
	ui.ScrollHorizontal(context.Key("workspace-tabs")).Height(39).FillWidth().Shrink(0).BorderWidth(0, 0, 1, 0).BorderColor(pal.border).Children(func() {
		ui.Row(context).Height(38).Padding(0, 24).Gap(32).Children(func() {
			for index, label := range []string{locales.WorkspaceConversation(), locales.AgentTeam(), locales.WorkspaceTrace()} {
				page := agentWorkspacePage(index)
				if !a.settings.AgentCodeView && page == workspaceTrace {
					continue
				}
				count := 0
				if page == workspaceTeam {
					count = len(chat.subagents)
				}
				selected := page == chat.page
				button := ui.ButtonBase(context.Key(index)).Role(ui.RoleTab).Label(label).Checked(selected).Gap(5).Height(38).Padding(0, 5).Center().Cursor(ui.CursorPointer).Disabled(len(chat.permissions) > 0 && !selected)
				ink := pal.muted
				if selected {
					ink = pal.accent
					button.BorderWidth(0, 0, 2, 0).BorderColor(ink)
				} else if button.Hovered() || button.FocusVisible() {
					ink = pal.text
				}
				button.Children(func() {
					ui.Text(context, label).TextColor(ink).FontSize(14).FontWeight(500).SingleLine()
					if count > 0 {
						ui.Text(context, strconv.Itoa(count)).TextColor(ink).FontSize(11).FontFeatures("tnum")
					}
				})
				if button.Clicked() && !selected {
					chat.page = page
					chat.details.thread = nil
					chat.details.showAgents = false
					chat.focusNext = page == workspaceChat
					button.ScrollIntoView()
				}
			}
		})
	})
}

func (a *app) workspacePage(context *ui.Context, chat *agentChat) {
	pane := ui.Column(context.Key("workspace").Key(int(chat.page))).Grow(1).FillWidth().MinHeight(0).MinWidth(0)
	pane.Children(func() {
		width := pane.LayoutBounds().W
		if chat.page == workspaceTeam {
			if child := chat.details.thread; child != nil {
				a.agentSubagentThread(context, chat, child, width < 590)
			} else {
				a.teamPanel(context, chat, width >= 720)
			}
			return
		}
		a.traceView(context, chat, pane)
	})
}

func (a *app) traceFilter(context *ui.Context, chat *agentChat, kinds []string) {
	pal := a.pal
	label := func(kind string) string {
		if kind == "" {
			return locales.WorkspaceActivity()
		}
		return kind
	}
	button := ui.ButtonBase(context.Key("filter")).Label(locales.WorkspaceTimeline() + " · " + label(chat.traceKind)).Padding(8).Gap(6).Radius(8).AlignItems(ui.Center).Cursor(ui.CursorPointer)
	open := ui.Local(button, "open", func() bool { return false })
	if button.Clicked() {
		*open = !*open
	}
	if button.Hovered() || button.FocusVisible() || *open {
		button.Background(pal.hover)
	}
	button.Expanded(*open).Children(func() {
		ui.Icon(context, icons.ListFilter()).FontSize(15).TextColor(pal.muted)
		ui.Text(context, label(chat.traceKind)).FontSize(13).TextColor(pal.muted)
		ui.Icon(context, iconChevronDown).FontSize(11).TextColor(pal.muted)
	})
	if *open {
		ui.PopoverBase(context.Key("kinds"), button, open, func(panel ui.Element) {
			a.floating(context, panel.Width(162).Padding(6).Radius(12), false).Children(func() {
				for _, kind := range kinds {
					item := ui.ButtonBase(context.Key("filter-" + kind)).Label(locales.AgentTools() + " · " + label(kind)).FillWidth().Padding(8).Radius(6).Cursor(ui.CursorPointer)
					if item.Hovered() || item.FocusVisible() || chat.traceKind == kind {
						item.Background(pal.hover)
					}
					item.Children(func() { ui.Text(context, label(kind)).FontSize(14).TextColor(pal.text) })
					if item.Clicked() {
						chat.traceKind, *open = kind, false
					}
				}
			})
		})
	}
}

func (a *app) workspaceMember(context *ui.Context, chat *agentChat, child *agentSubagent) {
	pal := a.pal
	name := agentSubagentLabel(child)
	status, done := agentSubagentStatus(child)
	preview := a.subagentPreview(child)
	mark, ink := "◌", pal.accent
	if done {
		mark, ink = "✓", pal.addedFg
		if preview == locales.AgentSubagentWaiting() {
			preview = status
		}
	}
	switch child.status {
	case "failed":
		mark, ink, preview = "!", pal.dangerFg, status
	case "cancelled":
		mark, ink, preview = "–", pal.muted, status
	case "requires_action":
		mark, ink, preview = "!", pal.modifiedFg, status
	}
	row := ui.ButtonBase(context.Key(child)).FillWidth().MinWidth(0).Gap(10).Padding(4).Radius(10).AlignItems(ui.Center).Label(name).Description(status).Cursor(ui.CursorPointer)
	if row.Hovered() || row.FocusVisible() {
		row.Background(pal.hover)
	}
	row.Children(func() {
		workspaceAvatar(context, pal, child)
		ui.Column(context).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(context, name).FontSize(14).FontWeight(600).TextColor(pal.text).SingleLine().Ellipsis("…").Tooltip(name)
			ui.Text(context, preview).FontSize(12).TextColor(pal.muted).SingleLine().Ellipsis("…").Tooltip(preview)
		})
		ui.Text(context, mark).FontSize(15).TextColor(ink).Shrink(0).Tooltip(status)
	})
	if row.Disabled(len(chat.permissions) > 0).Clicked() {
		chat.openTeamPage(child)
		a.invalidate()
	}
}

func (a *app) workspaceDetails(context *ui.Context, chat *agentChat) {
	pal := a.pal
	dock := ui.Column(context.Key("details-dock")).Width(300).Shrink(0).MinHeight(0).BorderWidth(0, 0, 0, 1).BorderColor(pal.border)
	dock.Children(func() {
		ui.Row(context).FillWidth().Height(68).Padding(0, 24).AlignItems(ui.Center).Children(func() {
			ui.Text(context, locales.AgentChatDetails()).FontSize(16).FontWeight(600).TextColor(pal.text)
			a.chatExportButton(context, chat, 68, 30)
			if a.iconButton(context.Key("close"), iconX, locales.AgentHideChatDetails(), false).Absolute().Right(6).Top(19).Size(30, 30).Clicked() {
				chat.details.open = false
			}
		})
		ui.Scroll(context).Grow(1).MinHeight(0).Padding(12, 24).Gap(18).Children(func() {
			if a.settings.AgentCodeView {
				if len(chat.turnChanges()) == 0 && a.repository() != nil {
					a.chatDetailsChanges(context, a.repository(), chat)
				}
				a.chatTurnChanges(context, chat)
			}
			if len(chat.subagents) > 0 {
				ui.Row(context).FillWidth().BorderWidth(1, 0, 0, 0).BorderColor(pal.border).Padding(20, 0, 0, 0).AlignItems(ui.Center).Children(func() {
					ui.Text(context, locales.AgentTeam()).FontSize(13).FontWeight(500).TextColor(pal.muted).Grow(1)
					all := ui.ButtonBase(context.Key("team-all")).Label(locales.WorkspaceAll()).Disabled(len(chat.permissions) > 0).Padding(5).Radius(6).Gap(4).Cursor(ui.CursorPointer).AlignItems(ui.Center)
					if all.Hovered() || all.FocusVisible() {
						all.Background(pal.hover)
					}
					all.Children(func() {
						ui.Text(context, locales.WorkspaceAll()).FontSize(13).TextColor(pal.accent)
						ui.Icon(context, iconChevronRight).FontSize(12).TextColor(pal.accent)
					})
					if all.Clicked() {
						chat.openTeamPage(nil)
					}
				})
			}
			for _, child := range chat.subagents[:min(3, len(chat.subagents))] {
				if child != nil {
					a.workspaceMember(context, chat, child)
				}
			}
			tasks := chat.team.tasks
			if tasks == nil {
				tasks = chat.plan
			}
			if len(tasks) > 0 {
				completed := 0
				for _, task := range tasks {
					if task.status == "completed" {
						completed++
					}
				}
				ui.Row(context).FillWidth().BorderWidth(1, 0, 0, 0).BorderColor(pal.border).Padding(22, 0, 0, 0).Children(func() {
					ui.Text(context, locales.WorkspaceProgress()).FontSize(13).TextColor(pal.muted).Grow(1)
					ui.Text(context, strconv.Itoa(completed)+" / "+strconv.Itoa(len(tasks))).FontSize(13).TextColor(pal.muted)
				})
				ui.Row(context).FillWidth().Height(5).Gap(4).Children(func() {
					if len(tasks) <= 24 {
						for index, task := range tasks {
							ink := pal.border
							if task.status == "completed" {
								ink = pal.accent
							}
							ui.Box(context.Key(index)).Basis(0).Grow(1).Height(5).Radius(3).Background(ink)
						}
						return
					}
					ui.Box(context).FillWidth().Height(5).Radius(3).Background(pal.border).Children(func() {
						ui.Box(context).WidthPercent(100 * float32(completed) / float32(len(tasks))).Height(5).Radius(3).Background(pal.accent)
					})
				})
			}
			a.chatDetailsSources(context, chat)
		})
	})
	if tab := a.activeTab(); tab != nil && tab.tool != nil && tab.tool.chat == chat && dock.OverlayShortcut(0, ui.KeyEscape) {
		chat.details.open = false
		chat.focusNext = true
	}
}

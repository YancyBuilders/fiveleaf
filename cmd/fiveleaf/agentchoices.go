package main

import (
	"cmp"
	"slices"
	"strings"

	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
	uiicons "github.com/smallnest/uix/components/lucide"
)

func (chat *agentChat) showsAgentChoices() bool {
	return chat.page == workspaceChat && !chat.hasRole() && chat.continuation == nil && chat.historyKey == "" &&
		len(chat.messages) == 0 && len(chat.tools) == 0 && len(chat.plan) == 0 &&
		len(chat.permissions) == 0 && len(chat.authMethods) == 0 && chat.err == "" && !chat.busy && !chat.stopping
}

func moveNewChatDraft(from, to *agentChat) {
	if from == to || !from.showsAgentChoices() || !to.showsAgentChoices() ||
		from.contextLoading != 0 || to.contextLoading != 0 || from.queued != nil || to.queued != nil ||
		to.draft != "" || to.sources.draft.hasAttachments() || !from.hasDraft() {
		return
	}
	for _, ref := range from.sources.draft.refs {
		if sent, owned := from.sources.pastedImages[ref.file]; owned && !sent {
			if to.sources.pastedImages == nil {
				to.sources.pastedImages = make(map[string]bool)
			}
			to.sources.pastedImages[ref.file] = false
			delete(from.sources.pastedImages, ref.file)
		}
	}
	to.draft, to.draftState, to.expandedPaste = from.draft, from.draftState, from.expandedPaste
	to.draftState.selectionPending = true
	to.sources.draft = from.takeChatDraft()
	to.sources.valid = false
	from.draftState = agentDraftState{}
}

func (a *app) newChatChoices(chat *agentChat) []agentProvider {
	if !chat.showsAgentChoices() {
		return nil
	}
	providers := slices.DeleteFunc(a.agentProviders(), func(provider agentProvider) bool {
		return provider.config.Disabled || provider.id == ""
	})
	if len(providers) < 2 {
		return nil
	}
	recent := make(map[string]uint64)
	for _, previous := range a.agentChats {
		if previous != nil && !previous.hasRole() {
			recent[previous.provider] = max(recent[previous.provider], previous.lastFocused)
		}
	}
	slices.SortStableFunc(providers, func(left, right agentProvider) int {
		if left.id == chat.provider && left.id != right.id {
			return -1
		}
		if right.id == chat.provider && left.id != right.id {
			return 1
		}
		return cmp.Compare(recent[right.id], recent[left.id])
	})
	return providers[:min(len(providers), 3)]
}

func (a *app) agentChoiceCards(c *ui.Context, chat *agentChat, choices []agentProvider, width float32) {
	pal := a.pal
	metrics := pal.metricsOr()
	ui.Column(c.Key("agent-choices")).FillWidth().MinWidth(0).Gap(metrics.gap).Children(func() {
		ui.Row(c.Key("heading")).FillWidth().AlignItems(ui.Center).Gap(metrics.pad).Margin(0, 0, metrics.pad, 0).Children(func() {
			ui.Icon(c, uiicons.Sparkles()).FontSize(22).TextColor(pal.accent)
			ui.Text(c, locales.AgentNewSession()).FontSize(metrics.textTitle * 1.3).FontWeight(metrics.weightBold).TextColor(pal.text).Grow(1).MinWidth(0).SingleLine()
			all := ui.ButtonBase(c.Key("agent-provider")).Label(locales.AgentChoose()).Radius(metrics.radius).Padding(metrics.gap).Gap(metrics.gap).AlignItems(ui.Center)
			if all.Hovered() {
				all.Background(pal.hover)
			}
			all.Children(func() {
				ui.Text(c, locales.SessionsAllAgents()).TextColor(pal.accent).FontSize(metrics.textSmall)
				ui.Icon(c, uiicons.ChevronDown()).TextColor(pal.accent).FontSize(12)
			})
			a.agentMenuButton(c, all, chat, false)
		})
		count := min(len(choices), max(1, int(width/180)))
		ui.Row(c.Key("cards")).FillWidth().MinWidth(0).Gap(metrics.pad).Children(func() {
			for _, provider := range choices[:count] {
				selected := chat.provider == provider.id
				target := a.chatTargetState(chat, agentTarget{provider: provider.id})
				status := agentTargetStatus(target, false, pal)
				if status.label == locales.AgentOffline() {
					if selected && chat.lastFocused > 0 {
						status.label = locales.AgentModelRecent()
					} else if provider.config.Protocol != "" {
						status.label = strings.ToUpper(provider.config.Protocol)
					}
				}
				mark := provider.chatMark(pal)
				tint := pal.accent
				switch mark {
				case chatMarks["codex-acp"]:
					tint = langColor(pal, "#8bbcff", "#336bc8")
				case chatMarks["claude-acp"]:
					tint = langColor(pal, "#ff9f78", "#c75c32")
				}
				card := ui.ButtonBase(c.Key(provider.id)).Label(locales.AgentChoose()+" · "+provider.name).Tooltip(provider.name).
					Width(0).Grow(1).MinWidth(0).AlignItems(ui.Center).Padding(metrics.inset, metrics.pad).Gap(metrics.pad).
					Radius(metrics.radiusCard).Border(1, pal.border).Background(pal.surface)
				if selected {
					card.BorderColor(pal.accent).Background(pal.accent.Alpha(0.08))
				} else if card.Hovered() {
					card.Background(pal.hover).BorderColor(pal.accent.Alpha(0.5))
				}
				card.Children(func() {
					ui.Box(c).Size(32, 32).Shrink(0).Center().Radius(metrics.radius).Background(tint.Alpha(0.09)).Children(func() {
						ui.Icon(c, mark).FontSize(19).TextColor(tint)
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
						ui.Text(c, provider.name).SingleLine().FontSize(metrics.textBody).TextColor(pal.text).FontWeight(metrics.weightMedium)
						ui.Text(c, status.label).SingleLine().FontSize(metrics.textSmall).TextColor(status.color)
					})
					if selected {
						ui.Icon(c, uiicons.CircleCheck()).FontSize(16).TextColor(pal.accent).Shrink(0)
					} else {
						ui.Box(c).Size(14, 14).Radius(7).Border(1, pal.border).Shrink(0)
					}
				})
				if card.Clicked() {
					origin := agentMenuOrigin{chat: chat, tree: a.tree, root: a.root, card: true}
					a.post(func() { a.chooseMenuAgent(origin, provider.id) })
				}
			}
		})
	})
}

package main

import (
	"strconv"

	"fiveleaf/internal/settings"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

const prefsConversationKey = "conversationSettings"

type prefsConversation struct {
	project   *app
	chat      *agentChat
	resources bool
}

func (target *prefsConversation) available() bool {
	project := target.project
	if project.loadsClosed || target.chat == nil {
		return false
	}
	col, _ := project.chatTab(target.chat)
	return col != nil || project.agent == target.chat
}

func (w *prefsWindow) conversationPane(c *ui.Context, target *prefsConversation) {
	p, chat := w.pal, target.chat
	if target.resources {
		w.head(c, "resources-head", iconAgent, locales.PrefSectionBots(), nil)
		if w.settingsTabs(c, settings.CatBots, []string{prefTabTitle(settings.CatBots), prefTabTitle(settings.CatBotGroup)}, 0) != 0 {
			w.navigate(settings.CatBotGroup, "", nil)
			return
		}
		ui.Scroll(c.Key("chat-resources")).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).WidthPercent(100).MaxWidth(prefsPageWidth).AlignSelf(ui.Center).Padding(22, 36, 32, 36).Gap(24).Children(func() {
				ui.Row(c.Key("resources-title")).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
					back := w.iconButton(c, "back", iconChevronLeft, locales.AgentConversationSettings(), p.muted, false)
					if back {
						target.resources = false
					}
					ui.Text(c, locales.BotSessionResources()).FontSize(20).FontWeight(600).TextColor(p.text).Grow(1).SingleLine()
					ui.Text(c, locales.BotSessionOnly()).FontSize(13).TextColor(p.muted).SingleLine()
				})
				editable := !chat.requestInFlight()
				w.resourceRows(c, target.project.root, agentConversationTitle(chat), locales.BotReplay(), locales.BotReplayHint(), func() {
					replay := !chat.skipHistory
					if ui.Switch(c, &replay).Label(locales.BotReplay()).Bind(&w.firstH).Disabled(!editable).Changed() && editable {
						chat.skipHistory = !replay
					}
				})
				if chat.skipHistory {
					return
				}
				ui.Column(c.Key("chat-history-section")).FillWidth().Gap(14).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
						ui.Text(c, locales.BotHistoryBudget()).FontSize(17).FontWeight(600).TextColor(p.text).Grow(1)
						ui.Text(c, locales.BotOnlyThisSession()).FontSize(13).TextColor(p.muted)
					})
					ui.Column(c.Key("history-budget")).FillWidth().Radius(settingsCardRadius).Border(1, p.border).Padding(6, 24).Children(func() {
						ui.Row(c.Key("messages")).FillWidth().Height(64).AlignItems(ui.Center).Gap(12).Children(func() {
							ui.Text(c, locales.AgentContextMessages()).Grow(1).FontSize(15).FontWeight(500).TextColor(p.text)
							value := float64(chat.contextMessages)
							ui.Text(c, strconv.Itoa(chat.contextMessages)).Width(38).TextAlign(ui.End).FontSize(14).TextColor(p.text)
							if ui.Stepper(c, &value, 1, 100, 1).Label(locales.AgentContextMessages()).Disabled(!editable).Changed() && editable {
								chat.contextMessages = int(value)
							}
						})
						ui.Box(c).FillWidth().Height(1).Background(p.border)
						historyBudgetPicker(c, chat.historyTokens, editable, p, func(tokens int) { chat.historyTokens = tokens })
					})
				})
				ui.Text(c, locales.BotOnlyThisSessionHint()).FontSize(13).TextColor(p.muted).LineHeight(1.4)
			})
		})
		return
	}
	w.head(c, "conversation-head", iconAgent, locales.AgentConversationSettings(), func() {
		if settingsAction(c, locales.AgentConfigure(), iconSettings).Clicked() {
			w.navigate(settings.CatAgent, "agentServers", nil)
		}
	})
	ui.Scroll(c.Key(chat)).Grow(1).MinHeight(0).Children(func() {
		ui.Column(c).WidthPercent(100).MaxWidth(prefsPageWidth).AlignSelf(ui.Center).Padding(20, 28).Gap(10).Children(func() {
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Text(c, agentConversationTitle(chat)).Grow(1).MinWidth(0).FontSize(14).FontWeight(600).TextColor(p.text).SingleLine().Ellipsis("…")
				if settingsAction(c, locales.BotSessionResources(), iconChevronRight).Clicked() {
					target.resources = true
				}
			})
			ui.Text(c, locales.AgentSystemPrompt()).FontSize(12).TextColor(p.muted)
			if !chat.hasRole() {
				w.settingsFrame(ui.TextArea(c.Key("system"), &chat.systemPrompt)).Label(locales.AgentSystemPrompt()).Bind(&w.firstH).FillWidth().Height(80)
			} else {
				role, ok := target.project.chatRoleDefinition(chat)
				if ok {
					ui.Text(c, chat.roleLabel()+" · "+target.project.agentRoleDetail(role)).FontSize(12).TextColor(p.text)
					if role.Prompt != "" {
						text, clipped := agentVisibleText(role.Prompt, 32*1024)
						ui.Scroll(c.Key("prompt-preview")).MaxHeight(160).Children(func() {
							ui.Text(c, text).FontSize(12).TextColor(p.text).Selectable()
						})
						if clipped {
							ui.Text(c, locales.AgentMoreOutput()).FontSize(12).TextColor(p.muted)
						}
					}
				}
				if ok {
					if settingsAction(c, locales.PrefsRoleEdit(), iconPencil).Bind(&w.firstH).AlignSelf(ui.Start).Disabled(w.agentConfigurationEditing() || w.agentIOBusy).Clicked() {
						if chat.preset != nil {
							w.editPresetRole(chat.preset)
						} else {
							w.openNamedRole(chat.role, role, true)
						}
						w.navigate(settings.CatAgent, "agentRolePresets", nil)
					}
				} else {
					if settingsAction(c, locales.AgentRolesConfigure(), iconSettings).Bind(&w.firstH).AlignSelf(ui.Start).Clicked() {
						w.navigate(settings.CatAgent, "agentRolePresets", nil)
					}
				}
			}
			clearLabel := locales.AgentClearChat()
			if chat.historyKey != "" {
				clearLabel = locales.SessionsReturnToChat()
			}
			if settingsAction(c, clearLabel, nil).AlignSelf(ui.Start).Disabled(!canClearChat(chat)).Clicked() {
				target.project.post(func() {
					if target.available() && canClearChat(chat) {
						target.project.clearChat(chat)
						if chat.historyKey != "" && target.project.agent != chat {
							target.project.host.showApp(target.project)
						}
					}
				})
			}
		})
	})
}

func canClearChat(chat *agentChat) bool {
	return !chat.requestInFlight() && chat.contextLoading == 0
}

func historyBudgetPicker(c *ui.Context, current int, editable bool, pal *palette, apply func(int)) {
	values := []int{0, 2000, 4000, 8000, 16000, 32000}
	labels := []string{locales.BotAppDefault(), "2,000 tok", "4,000 tok", "8,000 tok", "16,000 tok", "32,000 tok"}
	chosen := labels[0]
	for index, value := range values {
		if current == value {
			chosen = labels[index]
		}
	}
	ui.Row(c.Key("history-budget-choice")).FillWidth().MinHeight(64).Gap(18).AlignItems(ui.Center).Children(func() {
		ui.Text(c, locales.BotHistoryLimit()).FontSize(15).TextColor(pal.text).Shrink(0)
		control := ui.Select(c.Key("budget"), &chosen, labels).Label(locales.BotHistoryBudget()).Grow(1).MinWidth(0).Height(40).Radius(9).Background(pal.surface).Disabled(!editable)
		if control.Changed() && editable {
			for index, label := range labels {
				if label == chosen {
					apply(values[index])
				}
			}
		}
	})
}

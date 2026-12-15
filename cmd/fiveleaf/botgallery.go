package main

import (
	"cmp"
	"strings"

	"fiveleaf/internal/settings"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

type botProfile struct {
	target agentTarget
	role   settings.AgentRole
	active *agentChat
}

func (a *app) botGallery(context *ui.Context, view *toolView, width float32) {
	pal := a.pal
	providers := a.agentProviders()
	var profiles []botProfile
	ui.Row(context.Key("bot-scopes")).FillWidth().Padding(0, 24).Gap(22).Wrap().BorderWidth(0, 0, 1, 0).BorderColor(pal.border).Children(func() {
		for index, label := range []string{locales.WorkspaceAllBots(), locales.WorkspaceCustom(), locales.AgentBuiltinRoles(), locales.RoundtableGroupSettings()} {
			button := ui.ButtonBase(context.Key(index)).Label(label).Height(38).Center().Padding(0, 4).Cursor(ui.CursorPointer)
			ink := pal.muted
			if index < 3 {
				button.Role(ui.RoleTab).Checked(view.botScope == index)
			}
			if view.botScope == index {
				ink = pal.accent
				button.BorderWidth(0, 0, 2, 0).BorderColor(ink)
			} else if button.Hovered() || button.FocusVisible() {
				ink = pal.text
			}
			button.Children(func() { ui.Text(context, label).FontSize(14).FontWeight(500).TextColor(ink) })
			if button.Clicked() {
				if index == 3 {
					a.post(func() { a.host.showSettings(settings.CatBotGroup, "") })
				} else {
					view.botScope = index
				}
			}
		}
	})
	query := strings.ToLower(strings.TrimSpace(view.botQuery))
	chats := a.allAgentChats()
	add := func(target agentTarget, role settings.AgentRole) {
		if query != "" && !strings.Contains(strings.ToLower(target.roleLabel()+" "+role.Prompt+" "+role.Agent+" "+role.Model), query) {
			return
		}
		profile := botProfile{target: target, role: role}
		for _, chat := range chats {
			if chat.busy && chat.agentTarget.key(0) == target.key(0) && (profile.active == nil || chat.lastFocused > profile.active.lastFocused) {
				profile.active = chat
			}
		}
		profiles = append(profiles, profile)
	}
	if view.botScope != 2 {
		for _, name := range a.agentRoleNames() {
			role := a.settings.AgentRoles[name].ForAgent(a.agent.provider)
			add(agentTarget{role: name, provider: role.Agent}, role)
		}
	}
	if view.botScope != 1 {
		for index := range agentRolePresets {
			preset := &agentRolePresets[index]
			binding := a.settings.AgentRolePresets[preset.id]
			provider := agentPresetProvider(providers, binding.Agent, binding.Model)
			add(agentTarget{preset: preset, provider: provider.id}, binding.Resolve(provider.id, preset.prompt()))
		}
	}
	ui.Column(context).FillWidth().MaxWidth(1040).AlignSelf(ui.Center).Padding(18, 20).Gap(14).Shrink(0).Children(func() {
		ui.Row(context).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
			ui.Text(context, locales.PrefTitleAgentRolePresets()).FontSize(20).FontWeight(600).TextColor(pal.text)
			ui.Text(context, locales.WorkspaceRoles(len(profiles))).FontSize(13).TextColor(pal.muted)
			ui.Spacer(context).Grow(1)
			if width >= 800 {
				ui.Column(context).Width(244).Children(func() {
					a.searchField(context, "bot-search", &view.botQuery, locales.WorkspaceBotSearch(), nil, nil)
				})
			}
			create := ui.ButtonBase(context.Key("add")).Label(locales.PrefsRoleAdd()).Height(34).Padding(0, 14).Gap(5).Radius(10).Center().Background(pal.accent).Cursor(ui.CursorPointer)
			if create.Hovered() || create.FocusVisible() {
				create.Background(pal.accent.Mix(pal.text, 0.15))
			}
			create.Children(func() {
				ui.Icon(context, iconPlus).FontSize(15).TextColor(pal.surface)
				ui.Text(context, locales.PrefsRoleAdd()).FontSize(14).FontWeight(600).TextColor(pal.surface)
			})
			if create.Clicked() {
				a.post(func() { a.host.showSettings(settings.CatBots, "bot:new") })
			}
		})
		if width < 800 {
			a.searchField(context, "bot-search", &view.botQuery, locales.WorkspaceBotSearch(), nil, nil)
		}
	})
	columns := 1
	if width >= 740 {
		columns = 2
	}
	ui.Scroll(context.Key("bot-cards")).FillWidth().Grow(1).MinHeight(0).Children(func() {
		ui.Column(context).FillWidth().MaxWidth(1040).AlignSelf(ui.Center).Padding(0, 20, 20, 20).Gap(16).Children(func() {
			if len(profiles) == 0 {
				ui.Text(context, locales.SearchNoResults()).FontSize(14).TextColor(pal.muted)
			}
			for start := 0; start < len(profiles); start += columns {
				ui.Row(context.Key(start)).FillWidth().Gap(16).Children(func() {
					for offset := range columns {
						if start+offset >= len(profiles) {
							ui.Spacer(context).Basis(0).Grow(1)
							continue
						}
						a.botCard(context.Key(offset), profiles[start+offset], providers)
					}
				})
			}
		})
	})
}

func (a *app) botCard(context *ui.Context, profile botProfile, providers []agentProvider) {
	pal, target := a.pal, profile.target
	name, icon, key := target.roleLabel(), iconAgent, "named:"+target.role
	if target.preset != nil {
		icon, key = target.preset.icon, "preset:"+target.preset.id
	}
	provider, available := roleAgentLabel(providers, target.provider)
	available = available && target.provider != ""
	card := ui.Column(context.Key(key)).Basis(0).Grow(1).MinWidth(0).Gap(22).Padding(22).Radius(16).Background(pal.surface).Border(1, pal.border)
	if card.Hovered() || card.FocusWithin() {
		card.BorderColor(pal.accentDim)
	}
	card.Children(func() {
		ui.Row(context).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			botPortrait(context, pal, icon, key, 48)
			ui.Column(context).Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Text(context, name).FontSize(16).FontWeight(600).TextColor(pal.text).SingleLine().Tooltip(name)
				binding := provider + "  /  " + cmp.Or(profile.role.Model, locales.AgentDefaultModel())
				ui.Text(context, binding).FontSize(12).TextColor(pal.muted).SingleLine().Tooltip(binding)
			})
			if a.iconButton(context, iconPencil, locales.PrefsRoleEdit()+": "+name, false).Clicked() {
				a.post(func() { a.host.showSettings(settings.CatBots, "bot:"+key) })
			}
		})
		intro, _, _ := strings.Cut(strings.TrimSpace(profile.role.Prompt), "\n")
		intro = cmp.Or(profile.role.Description, intro)
		ui.Text(context, cmp.Or(intro, locales.PrefsRoleEmptyPrompt())).FontSize(14).TextColor(pal.muted).SingleLine().Ellipsis("…").Tooltip(intro)
		ui.Row(context).FillWidth().AlignItems(ui.Center).Gap(7).Padding(10, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(pal.border).Children(func() {
			state, tint, label := locales.AgentTaskIdle(), pal.addedFg, locales.WorkspaceStartBot()
			if profile.active != nil {
				state, tint, label = agentConversationTitle(profile.active), pal.accent, locales.WorkspaceViewBot()
			} else if !available {
				state, tint = locales.AgentRoleUnavailable(), pal.modifiedFg
			}
			ui.Box(context).Size(7, 7).Radius(4).Background(tint)
			ui.Text(context, state).FontSize(12).TextColor(pal.muted).Grow(1).MinWidth(0).SingleLine().Tooltip(state)
			start := ui.ButtonBase(context.Key("start")).Label(label).Disabled(!available && profile.active == nil).Height(28).Center().Radius(6).Gap(5).Padding(0, 6).Cursor(ui.CursorPointer)
			if start.Hovered() || start.FocusVisible() {
				start.Background(pal.accent.Alpha(0.08))
			}
			start.Children(func() {
				ui.Text(context, label).FontSize(13).FontWeight(600).TextColor(pal.accent)
				ui.Icon(context, iconArrowRight).FontSize(14).TextColor(pal.accent)
			})
			if start.Clicked() {
				a.post(func() {
					if profile.active != nil {
						a.openChatPage(profile.active)
						return
					}
					chat := a.blankChat()
					chat.agentTarget = target
					if target.preset != nil {
						chat.presetDefaultPrompt = target.preset.prompt()
					}
					chat.systemPrompt = profile.role.Prompt
					a.openChatPage(chat)
				})
			}
		})
	})
}

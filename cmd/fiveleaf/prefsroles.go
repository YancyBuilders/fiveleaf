package main

import (
	"cmp"
	"encoding/json"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	uiicons "github.com/smallnest/uix/components/lucide"

	"fiveleaf/internal/roundtable"
	"fiveleaf/internal/settings"
	"fiveleaf/locales"
)

type prefRoleDraft struct {
	fromGroup            bool
	thinking             string
	readOnly             bool
	description          string
	agent, model, prompt string
	preset               *agentRolePreset
	named                *prefNamedRole
	defaultPrompt        string
	originalOverride     settings.AgentRoleOverride
	copilot              *settings.CopilotConfig
	hadOverride          bool
	models               prefRoleModels
	focus                bool
	err                  string
}

func (w *prefsWindow) agentConfigurationEditing() bool {
	return w.agentDraft != nil || w.roleDraft != nil || w.templateDraft != nil
}

func (w *prefsWindow) editPresetRole(preset *agentRolePreset) {
	if w.agentConfigurationEditing() || w.agentIOBusy {
		return
	}
	override, exists := w.m.s.AgentRolePresets[preset.id]
	defaultPrompt := preset.prompt()
	role := override.Resolve("", defaultPrompt)
	if override.Prompt != nil {
		override.Prompt = &role.Prompt
	}
	w.roleDraft = &prefRoleDraft{fromGroup: w.section == settings.CatBotGroup, preset: preset, agent: role.Agent, model: role.Model, prompt: role.Prompt,
		thinking: role.Thinking, readOnly: role.ReadOnly,
		defaultPrompt: defaultPrompt, focus: true, originalOverride: override, hadOverride: exists}
}

func (w *prefsWindow) closeRoleDraft() {
	if draft := w.roleDraft; draft != nil {
		draft.models.clear()
		w.roleDraft = nil
	}
}

func (d *prefRoleDraft) override() settings.AgentRoleOverride {
	override := d.originalOverride
	override.Agent, override.Model = d.agent, d.model
	override.Thinking, override.ReadOnly = d.thinking, d.readOnly
	if d.prompt != d.defaultPrompt {
		prompt := d.prompt
		override.Prompt = &prompt
	} else {
		override.Prompt = nil
	}
	return override
}

func (w *prefsWindow) roleDraftCurrent() bool {
	d := w.roleDraft
	if d == nil || d.preset == nil {
		return false
	}
	current, exists := w.m.s.AgentRolePresets[d.preset.id]
	if exists != d.hadOverride || !reflect.DeepEqual(current, d.originalOverride) {
		d.err = locales.PrefsRoleConflict()
		return false
	}
	return true
}

func (w *prefsWindow) saveAgentRole() bool {
	if draft := w.roleDraft; draft != nil && draft.named != nil {
		return w.saveNamedRole(draft)
	}
	if !w.roleDraftCurrent() {
		return false
	}
	d := w.roleDraft
	override := d.override()
	if err := override.Validate(); err != nil {
		d.err = err.Error()
		return false
	}
	presets := maps.Clone(w.m.s.AgentRolePresets)
	if presets == nil {
		presets = map[string]settings.AgentRoleOverride{}
	}
	if settings.EmptyAgentRoleOverride(override) {
		delete(presets, d.preset.id)
	} else {
		presets[d.preset.id] = override
	}
	if !w.applyRoleSetting("agentRolePresets", presets) {
		return false
	}
	w.closeRoleDraft()
	return true
}

func (w *prefsWindow) applyRoleSetting(key string, definitions any) bool {
	raw, err := json.Marshal(definitions)
	prefs := w.m.s.Prefs
	if err == nil {
		err = prefs.Set(key, raw)
	}
	if err != nil {
		if w.roleDraft != nil {
			w.roleDraft.err = err.Error()
		} else {
			w.errors = append(w.errors, err.Error())
		}
		return false
	}
	w.m.reload(prefs)
	w.m.s.Changed()
	return true
}

func (w *prefsWindow) roleAgentChoices(selected string) []agentChoice {
	choices := []agentChoice{{}}
	for _, provider := range (&app{settings: w.m.s}).agentProviders() {
		label := provider.id
		if provider.name != "" && provider.name != provider.id {
			label = provider.name + " · " + provider.id
		}
		if provider.config.Disabled {
			label += " · " + locales.PrefsAgentDisabled()
		}
		choices = append(choices, agentChoice{id: provider.id, name: label})
	}
	// A missing plugin or removed agent remains a real choice. Opening the
	// editor must never replace its saved ID with the first available agent.
	if selected != "" && !slices.ContainsFunc(choices, func(choice agentChoice) bool { return choice.id == selected }) {
		choices = append(choices, agentChoice{id: selected, name: selected})
	}
	return choices
}

func (w *prefsWindow) resetRolePresets(preset *agentRolePreset) bool {
	remaining := maps.Clone(w.m.s.AgentRolePresets)
	removed := map[string]settings.AgentRoleOverride{}
	for id, override := range remaining {
		if preset == nil || id == preset.id {
			removed[id] = override
			delete(remaining, id)
		}
	}
	if len(removed) == 0 {
		return true
	}
	if !w.applyRoleSetting("agentRolePresets", remaining) {
		return false
	}
	key, name := "reset:agentRolePresets", prefTitle("agentRolePresets")
	if preset != nil {
		key, name = key+":"+preset.id, preset.name()
	}
	w.undoable(key, locales.PrefsWasReset(name), func() {
		current := maps.Clone(w.m.s.AgentRolePresets)
		for id := range removed {
			if _, exists := current[id]; exists {
				w.errors = append(w.errors, locales.PrefsRoleConflict())
				return
			}
		}
		if current == nil {
			current = map[string]settings.AgentRoleOverride{}
		}
		maps.Copy(current, removed)
		w.applyRoleSetting("agentRolePresets", current)
	})
	return true
}

func roleAgentLabel(providers []agentProvider, id string) (string, bool) {
	if id == "" {
		return locales.PrefsRoleCurrentAgent(), true
	}
	for _, provider := range providers {
		if provider.id == id {
			return cmp.Or(provider.name, id), !provider.config.Disabled
		}
	}
	return id, false
}

func (w *prefsWindow) botBackTitle(c *ui.Context, label string) ui.Element {
	button := ui.ButtonBase(c).Label(label).Gap(8).Height(36).Radius(8).Padding(0, 8).AlignItems(ui.Center).Cursor(ui.CursorPointer).Transition(hoverFade)
	if button.Hovered() || button.FocusVisible() {
		button.Background(w.pal.hover)
	}
	return button.Children(func() {
		ui.Icon(c, iconChevronLeft).FontSize(18).TextColor(w.pal.muted)
		ui.Text(c, label).FontSize(20).FontWeight(600).TextColor(w.pal.text)
	})
}

func (w *prefsWindow) botPrimary(c *ui.Context, label string) ui.Element {
	button := ui.ButtonBase(c).Label(label).Height(36).Padding(0, 15).Gap(8).Center().Radius(9).Background(w.pal.fill).Cursor(ui.CursorPointer).Disabled(w.agentConfigurationEditing() || w.agentIOBusy).Transition(hoverFade)
	if button.IsDisabled() {
		button.Background(w.pal.text.Alpha(.06)).Border(1, w.pal.border).Cursor(ui.CursorDefault)
	} else if button.Hovered() {
		button.Background(w.pal.fillHover)
	}
	if button.FocusVisible() {
		button.Shadow(0, 0, 0, 3, w.pal.accent.Alpha(.25))
	}
	return button.Children(func() {
		ink := c.Theme().AccentText
		if button.IsDisabled() {
			ink = w.pal.faint
		}
		ui.Icon(c, iconPlus).FontSize(16).TextColor(ink)
		ui.Text(c, label).SingleLine().FontSize(14).FontWeight(600).TextColor(ink)
	})
}

func (w *prefsWindow) botMore(c *ui.Context, name string) ui.Element {
	more := ui.ButtonBase(c).Label("… "+name).Size(30, 30).Center().Radius(8).Cursor(ui.CursorPointer).Disabled(w.agentConfigurationEditing() || w.agentIOBusy)
	if more.Hovered() || more.FocusVisible() {
		more.Background(w.pal.hover)
	}
	return more.Children(func() { ui.Icon(c, uiicons.Ellipsis()).FontSize(18).TextColor(w.pal.muted) })
}

func (w *prefsWindow) botFilters(c *ui.Context) {
	if w.botPicking {
		return
	}
	options := []string{locales.BotSources(), locales.PrefTitleAgentRoles(), locales.AgentBuiltinRoles()}
	source := options[w.botSource]
	filter := w.settingsField(ui.ButtonBase(c.Key("bot-source")).Label(source)).MinWidth(118).Padding(0, 12).Gap(6).AlignItems(ui.Center).Cursor(ui.CursorPointer)
	filter.Children(func() {
		ui.Text(c, source).Grow(1).FontSize(14).TextColor(w.pal.text).SingleLine()
		chevron(c, true).FontSize(11).TextColor(w.pal.muted)
	})
	filter.Menu(func(menu *ui.Menu) {
		for index, label := range options {
			if menu.Item(label).Checked(w.botSource == index).Chosen() {
				w.botSource = index
			}
		}
	})
	ui.Spacer(c)
	more := ui.ButtonBase(c.Key("bot-transfer")).Label(locales.BotTransfer()).Tooltip(locales.BotTransfer()).Size(40, 36).Border(1, w.pal.border).Center().Radius(8).Cursor(ui.CursorPointer).Disabled(w.agentConfigurationEditing() || w.agentIOBusy)
	if more.Hovered() || more.FocusVisible() {
		more.Background(w.pal.hover)
	}
	more.Children(func() { ui.Icon(c, uiicons.Ellipsis()).FontSize(16).TextColor(w.pal.muted) })
	more.Menu(func(menu *ui.Menu) {
		if len(w.m.s.AgentRolePresets) > 0 && menu.Item(locales.PrefsRoleRestoreAll()).Chosen() {
			w.resetRolePresets(nil)
		}
		if menu.Item(locales.PrefsRoleImport()).Chosen() {
			w.importAgentConfiguration(roleFile)
		}
		if menu.Item(locales.PrefsRoleExport()).Chosen() {
			w.exportAgentConfiguration(roleFile)
		}
	})
}

var botNotes = map[string]func() string{"explore": locales.BotExplore, "plan": locales.BotPlan, "implement": locales.BotImplement, "test": locales.BotTest, "review": locales.BotReview, "diagnose": locales.BotDiagnose, "document": locales.BotDocument}

func (w *prefsWindow) agentRolesControl(c *ui.Context) {
	p := w.pal
	ui.Column(c.Key("prefs-roles")).FillWidth().Children(func() {
		if d := w.roleDraft; d != nil && d.copilot == nil {
			w.agentRoleForm(c)
			return
		}
		providers := (&app{settings: w.m.s}).agentProviders()
		disabled := w.agentConfigurationEditing() || w.agentIOBusy
		width, _ := c.Size()
		wide := width-prefsSidebarW >= 560
		searching := w.query != ""
		if searching {
			w.roundtableTemplatesControl(c)
			if w.templateDraft != nil {
				return
			}
			w.roundtableRolesControl(c)
		}
		query := strings.ToLower(strings.TrimSpace(w.botQuery))
		shown := 0
		row := func(name string, role settings.AgentRole, preset *agentRolePreset) {
			lead, _, _ := strings.Cut(strings.TrimSpace(role.Prompt), "\n")
			if preset != nil && botNotes[preset.id] != nil && role.Prompt == preset.prompt() {
				lead = botNotes[preset.id]()
			}
			if !searching && (w.botSource == 1 && preset != nil || w.botSource == 2 && preset == nil || query != "" && !strings.Contains(strings.ToLower(name+" "+lead+" "+role.Prompt), query)) {
				return
			}
			shown++
			key := "named:" + name
			icon := iconAgent
			if preset != nil {
				key = "preset:" + preset.id
				icon = preset.icon
			}
			line := ui.Row(c.Key(key)).FillWidth().MinHeight(75).Padding(10, 6).Gap(8).AlignItems(ui.Center).Radius(10)
			if line.Hovered() {
				line.Background(p.accent.Alpha(0.065))
			}
			line.Children(func() {
				label, available := roleAgentLabel(providers, role.Agent)
				model := cmp.Or(role.Model, locales.AgentDefaultModel())
				if role.Agent == "" && role.Model == "" {
					label, model = locales.BotDefault(), ""
				}
				botPortrait(c, p, icon, key, 38)
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(4).Padding(0, 6).Children(func() {
					ui.Text(c, name).FontSize(16).FontWeight(600).TextColor(p.text).SingleLine().MinWidth(0).Tooltip(name)
					ui.Text(c, cmp.Or(lead, locales.PrefsRoleEmptyPrompt())).FontSize(14).TextColor(p.muted).SingleLine().Ellipsis("…").Tooltip(role.Prompt)
					if !wide {
						ui.Text(c, strings.TrimSuffix(label+" · "+model, " · ")).FontSize(11).TextColor(p.muted).SingleLine()
					}
					if !available {
						ui.Text(c, locales.AgentRoleUnavailable()).FontSize(11).TextColor(p.modifiedFg)
					}
				})
				if wide {
					ui.Column(c).WidthPercent(21).Gap(4).AlignItems(ui.Start).Children(func() {
						if model == "" {
							ui.Text(c, label).FontSize(14).TextColor(p.muted).SingleLine()
						} else {
							ui.Text(c, label).MaxWidth(130).FontSize(13).FontWeight(500).TextColor(p.text).SingleLine().Tooltip(label)
							ui.Text(c, model).MaxWidth(130).FontSize(12).TextColor(p.muted).SingleLine().Tooltip(model)
						}
					})
				}
				if !searching {
					edit := func() {
						if preset != nil {
							w.editPresetRole(preset)
						} else {
							w.openNamedRole(name, role, true)
						}
					}
					if wide {
						ui.Row(c.Key("shortcuts")).Width(76).Gap(12).Children(func() {
							if !line.Hovered() {
								return
							}
							if w.iconButton(c, "copy", iconCopy, locales.PrefsRoleCopy()+": "+name, p.accent, disabled) {
								w.copyRole(name, role)
							}
							if w.iconButton(c, "edit", iconPencil, locales.PrefsRoleEdit()+": "+name, p.accent, disabled) {
								edit()
							}
						})
					}
					w.botMore(c.Key("more"), name).Menu(func(menu *ui.Menu) {
						if menu.Item(locales.PrefsRoleEdit()).Chosen() {
							edit()
						}
						if menu.Item(locales.PrefsRoleCopy()).Chosen() {
							w.copyRole(name, role)
						}
						if preset == nil {
							if menu.Item(locales.PrefsRoleRemove()).Chosen() {
								w.removeNamedRole(name)
							}
						} else if _, changed := w.m.s.AgentRolePresets[preset.id]; changed && menu.Item(locales.PrefsRoleRestore()).Chosen() {
							w.resetRolePresets(preset)
						}
					})
					return
				}
				ui.Box(c.Key("role-action")).Size(26, 26).Shrink(0).Children(func() {
					if preset == nil {
						if w.iconButton(c, "remove", iconTrash, locales.PrefsRoleRemove()+": "+name, p.dangerFg, disabled) {
							w.removeNamedRole(name)
						}
						return
					}
					if _, changed := w.m.s.AgentRolePresets[preset.id]; changed && w.iconButton(c, "restore", iconUndo, locales.PrefsRoleRestore()+": "+name, p.accent, disabled) {
						w.resetRolePresets(preset)
					}
				})
				if w.iconButton(c, "copy", iconCopy, locales.PrefsRoleCopy()+": "+name, p.accent, disabled) {
					w.copyRole(name, role)
				}
				if w.iconButton(c, "edit", iconPencil, locales.PrefsRoleEdit()+": "+name, p.accent, disabled) {
					if preset != nil {
						w.editPresetRole(preset)
					} else {
						w.openNamedRole(name, role, true)
					}
				}
			})
			if !searching {
				ui.Box(c.Key("rule:"+key)).Height(1).Margin(0, 0, 0, 60).Background(p.border)
			}
		}
		if len(w.m.s.AgentRoles) > 0 && (searching || w.botSource != 2 && query == "") {
			ui.Text(c, locales.PrefTitleAgentRoles()).FontSize(12).FontWeight(600).TextColor(p.muted).Padding(12, 8, 4, 8)
		}
		for _, name := range slices.Sorted(maps.Keys(w.m.s.AgentRoles)) {
			row(name, w.m.s.AgentRoles[name], nil)
		}
		if searching || w.botSource != 1 && query == "" {
			ui.Row(c).AlignItems(ui.Center).Gap(14).Height(46).Children(func() {
				ui.Text(c, locales.AgentBuiltinRoles()).FontSize(17).FontWeight(600).TextColor(p.text)
				if !searching {
					ui.Text(c, strconv.Itoa(len(agentRolePresets))).FontSize(14).TextColor(p.muted)
					ui.Spacer(c)
					if wide {
						ui.Text(c, locales.BotFollowHint()).FontSize(14).TextColor(p.muted).SingleLine().Shrink(1)
						ui.Icon(c, uiicons.Info()).FontSize(16).TextColor(p.muted).Tooltip(locales.BotFollowHint())
					}
				}
			})
		}
		for index := range agentRolePresets {
			preset := &agentRolePresets[index]
			if searching && preset.roundtableRoleID() != "" {
				continue
			}
			row(preset.name(), w.m.s.AgentRolePresets[preset.id].Resolve("", preset.prompt()), preset)
		}
		if searching {
			w.botTransferActions(c, disabled)
		} else if shown == 0 {
			ui.Text(c, locales.SearchNoResults()).Padding(24).TextColor(p.muted)
		}
	})
}

func (w *prefsWindow) botTransferActions(c *ui.Context, disabled bool) {
	compactActionRow(c, ui.Start).Children(func() {
		if settingsAction(c, locales.PrefsRoleImport(), iconDownload).Disabled(disabled).Clicked() {
			w.importAgentConfiguration(roleFile)
		}
		if settingsAction(c, locales.PrefsRoleExport(), iconPush).Disabled(disabled).Clicked() {
			w.exportAgentConfiguration(roleFile)
		}
	})
}

func botPortrait(context *ui.Context, pal *palette, icon *ui.SVG, key string, size float32) {
	if portrait := botPortraits[strings.TrimPrefix(key, "preset:")]; portrait != nil {
		ui.Box(context).Size(size, size).Shrink(0).Draw(func(painter *ui.Painter, bounds ui.Rect) {
			painter.Image(portrait, bounds, ui.Contain)
		})
		return
	}
	ink := meetingInk(pal, meetingSpeaker{Participant: roundtable.Participant{ID: key}})
	switch key {
	case "preset:implement":
		ink = pal.changed
	case "preset:review":
		ink = pal.dangerFg.Mix(pal.accent, .28)
	case "preset:test":
		ink = pal.changed.Mix(pal.added, .52)
	}
	ui.Box(context).Size(size, size).Shrink(0).Center().Radius(size * 0.3).Background(ink.Alpha(0.13)).Children(func() {
		ui.Icon(context, icon).FontSize(size * 0.5).TextColor(ink)
	})
}

func rolePromptPreview(prompt string) string {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return ""
	}
	text, clipped := agentVisibleText(prompt, 320)
	if !clipped {
		return text
	}
	return text + "…"
}

func (w *prefsWindow) agentRoleForm(c *ui.Context) {
	d, p := w.roleDraft, w.pal
	width, height := c.Size()
	compact := height < 750
	gap, promptHeight, inset := float32(16), float32(156), float32(14)
	if compact {
		gap, promptHeight, inset = 5, 70, 6
	}
	ui.Column(c.Key("prefs-role-form")).Gap(gap).Padding(4, 0).Children(func() {
		if w.botBackTitle(c.Key("back"), locales.PrefsRoleEdit()).AlignSelf(ui.Start).Clicked() {
			w.closeRoleDraft()
			return
		}
		ui.Row(c.Key("identity")).FillWidth().Padding(0, inset/2).Gap(14).AlignItems(ui.Center).Children(func() {
			if named := d.named; named != nil {
				botPortrait(c, p, iconAgent, "named:"+named.name, 54)
				fields := ui.Row(c.Key("identity-fields")).Grow(1).MinWidth(0).Gap(gap)
				if width < 920 {
					fields.Column().AlignItems(ui.Stretch)
				}
				fields.Children(func() {
					ui.Column(c.Key("name")).Grow(1).MinWidth(0).Gap(4).Children(func() {
						ui.Text(c, locales.PrefsRoleName()).FontSize(11.5).TextColor(p.muted)
						input := w.settingsField(ui.TextInput(c.Key("input"), &named.name)).FillWidth().Label(locales.PrefsRoleName())
						if d.focus {
							input.Focus().ScrollIntoView()
							d.focus = false
						}
					})
					ui.Column(c.Key("summary")).Grow(1).MinWidth(0).Gap(4).Children(func() {
						ui.Text(c, locales.BotDescription()).FontSize(12).TextColor(p.muted)
						w.settingsField(ui.TextInput(c.Key("description"), &d.description)).FillWidth().Label(locales.BotDescription())
					})
				})
			} else {
				botPortrait(c, p, d.preset.icon, "preset:"+d.preset.id, 54)
				ui.Text(c, d.preset.name()).FontSize(17).FontWeight(600).TextColor(p.text)
			}
		})
		ui.Text(c, locales.BotRuntime()).FontSize(17).FontWeight(600).TextColor(p.text)
		thinkingField := func() {
			values := []string{"", "auto", "off", "minimal", "low", "medium", "high", "xhigh", "max"}
			labels := []string{locales.PrefDefaultAgentDefaultPermission(), locales.AgentThinkingAuto(), locales.AgentThinkingOff(), locales.AgentThinkingMinimal(), locales.AgentThinkingLow(), locales.AgentThinkingMedium(), locales.AgentThinkingHigh(), locales.AgentThinkingXhigh(), locales.AgentThinkingMax()}
			selected := labels[max(0, slices.Index(values, d.thinking))]
			ui.Column(c.Key("bot-thinking")).Grow(1).Basis(0).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, locales.AgentThinking()).FontSize(11.5).TextColor(p.muted)
				if ui.Select(c.Key("intensity"), &selected, labels).Label(locales.AgentThinking()).FillWidth().Radius(settingsControlRadius).Height(settingsControlHeight).Changed() {
					d.thinking = values[slices.Index(labels, selected)]
				}
			})
		}
		if width >= 920 {
			ui.Row(c.Key("runtime")).FillWidth().Gap(18).Children(func() {
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() { w.roleAgentField(c, d, locales.PrefsRoleCurrentAgent()) })
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() { w.roleModelControl(c, d) })
				thinkingField()
			})
		} else {
			w.roleAgentField(c, d, locales.PrefsRoleCurrentAgent())
			ui.Row(c.Key("compact-runtime")).FillWidth().Gap(10).Children(func() {
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(func() { w.roleModelControl(c, d) })
				thinkingField()
			})
		}
		ui.Column(c.Key("prompt")).Gap(4).Children(func() {
			ui.Text(c, locales.PrefsRolePrompt()).FontSize(16).FontWeight(600).TextColor(p.text)
			prompt := w.settingsFrame(ui.TextArea(c.Key("input"), &d.prompt)).FillWidth().
				Height(promptHeight).Radius(10).Padding(12, 14).Label(locales.PrefsRolePrompt())
			if prompt.Bounds().H == 0 {
				prompt.SetTextSelection(0, 0)
			}
		})
		ui.Row(c.Key("bot-permissions")).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Icon(c, uiicons.Shield()).FontSize(16).TextColor(p.muted)
			ui.Text(c, locales.BotPermissionLimit()).Grow(1).FontSize(14).FontWeight(600).TextColor(p.text)
			labels := []string{locales.BotInheritPermission(), locales.PrefOptAgentDefaultPermissionReadonly()}
			selected := labels[0]
			if d.readOnly {
				selected = labels[1]
			}
			if ui.Select(c.Key("permission"), &selected, labels).Label(locales.BotPermissionLimit()).Width(164).Height(settingsControlHeight).Radius(settingsControlRadius).Changed() {
				d.readOnly = selected == labels[1]
			}
		})
		if !compact {
			ui.Text(c, locales.BotRoleHint()).FontSize(13).TextColor(p.muted).Padding(0, 6, 0, 0)
		}
		if d.err != "" {
			ui.Text(c, d.err).FontSize(12).TextColor(p.dangerFg).Selectable()
		}
		if !compact {
			ui.Box(c).FillWidth().Height(1).Background(p.border).Margin(6, 0)
		}
		compactActionRow(c, ui.End).Gap(12).Children(func() {
			if d.preset != nil {
				atDefault := !d.hadOverride && d.agent == "" && d.model == "" && d.prompt == d.defaultPrompt && d.thinking == "" && !d.readOnly
				restore := settingsAction(c.Key("defaults"), locales.PrefsRoleRestore(), iconUndo).Disabled(atDefault)
				if restore.Clicked() && w.roleDraftCurrent() && w.resetRolePresets(d.preset) {
					w.closeRoleDraft()
				}
			}
			if settingsAction(c.Key("cancel"), locales.ButtonCancel(), nil).Clicked() {
				w.closeRoleDraft()
			}
			if w.primaryButton(c, "save", locales.ButtonSave(), false).Height(36).Padding(0, 20).Clicked() {
				w.saveAgentRole()
			}
		})
	})
}

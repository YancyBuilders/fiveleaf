package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"fiveleaf/internal/acp"
	"fiveleaf/internal/roundtable"
	"fiveleaf/internal/settings"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

type botSeatLayout struct {
	role          string
	width, height float32
}

// roundtableRolesControl lists the seats: each role template bound to one
// Agent and model. The template itself lives in the roundtable role catalog.
func (w *prefsWindow) roundtableRolesControl(c *ui.Context) {
	p := w.pal
	roles := newestRoundtableRoles(roundtable.RolesIncludingDrafts())
	providers := (&app{settings: w.m.s}).agentProviders()
	width, height := c.Size()
	layout := botSeatLayout{role: w.botSeat, width: width, height: height}
	reveal := layout != w.seatLayout
	w.seatLayout = layout
	wide := width-prefsSidebarW >= 560
	ui.Column(c.Key("roundtable-roles")).FillWidth().Gap(7).Padding(0, 2, 0, 2).Children(func() {
		ui.Row(c.Key("members-header")).FillWidth().AlignItems(ui.Center).Gap(8).Wrap().Children(func() {
			ui.Text(c, locales.PrefsRoundtableSeats()).FontSize(16).FontWeight(600).TextColor(p.text).Tooltip(locales.PrefsRoundtableSeatsHint())
			ui.Text(c, strconv.Itoa(len(roles))).FontSize(13).TextColor(p.muted)
			ui.Spacer(c)
			if w.query == "" && !w.templatesOpen {
				manage := ui.ButtonBase(c.Key("manage-templates")).Label(locales.BotManage()).Padding(8, 14).Radius(8).Cursor(ui.CursorPointer)
				if manage.Hovered() || manage.FocusVisible() {
					manage.Background(p.hover)
				}
				manage.Children(func() { ui.Text(c, locales.BotManage()).FontSize(14).FontWeight(600).TextColor(p.accent) })
				if manage.Clicked() {
					w.templatesOpen, w.seatsOpen = true, 0
				}
				w.botPrimary(c.Key("new-template"), locales.BotAddMember()).Menu(func(menu *ui.Menu) {
					create := func(name string, role settings.AgentRole) {
						w.templateDraft = &settings.RoleTemplate{Name: name, Norms: role.Prompt, Version: 1, Status: "draft", Phase: "review", Modes: []string{"serial"}}
						w.memberDraft = &prefRoleDraft{agent: role.Agent, model: role.Model}
						w.templateDraft.Forbidden = []string{locales.BotMemberDefaultRule()}
						w.templateSource = nil
					}
					if menu.Item(locales.PrefsRoundtableTemplateNew()).Chosen() {
						create("", settings.AgentRole{})
					}
					for _, name := range slices.Sorted(maps.Keys(w.m.s.AgentRoles)) {
						if menu.Item(locales.PrefTitleAgentRoles() + " · " + name).Chosen() {
							create(name, w.m.s.AgentRoles[name])
						}
					}
					for _, preset := range agentRolePresets {
						if menu.Item(locales.AgentBuiltinRoles() + " · " + preset.name()).Chosen() {
							create(preset.name(), w.m.s.AgentRolePresets[preset.id].Resolve("", preset.prompt()))
						}
					}
				})
			}
		})
		if w.templatesOpen {
			segment := ui.Segmented(c.Key("role-sections"), &w.seatsOpen, locales.PrefsRoundtableTemplates(), locales.PrefsRoundtableSeats()).FontSize(11)
			segment.FillWidth().MaxWidth(320)
			if w.seatsOpen == 0 {
				ui.Text(c, locales.PrefsRoundtableRolesOrder()).FontSize(11).TextColor(p.faint).Padding(0, 0, 0, 2)
				return
			}
			ui.Text(c, locales.PrefsRoundtableRolesOrder()).FontSize(11).TextColor(p.faint).Padding(0, 0, 0, 2)
		}
		if !w.templatesOpen && w.query != "" {
			ui.Text(c, locales.PrefsRoundtableRolesOrder()).FontSize(11).TextColor(p.faint).Padding(0, 0, 0, 2)
		}
		if w.query == "" {
			ui.Box(c).Height(6)
		}
		for _, role := range roles {
			preset, ok := presetForRoundtableRole(role.ID)
			if w.query == "" {
				card := ui.Column(c.Key("seat:"+role.ID)).FillWidth().MinWidth(0).Radius(12).Border(1, ui.Transparent)
				if layout.role == role.ID {
					card.Background(p.accent.Alpha(.035)).BorderColor(p.accent.Alpha(.35))
					if reveal {
						card.ScrollIntoView()
					}
				} else {
					card.BorderWidth(0, 0, 1, 0).BorderColor(p.border)
				}
				card.Children(func() {
					if !w.memberSummary(c, role, preset, ok, providers, wide) {
						return
					}
					if !ok {
						w.unboundRoundtableRole(c, role, providers, wide)
						return
					}
					binding := w.m.s.AgentRolePresets[preset.id]
					inset := float32(16)
					if wide {
						inset = 76
					}
					ui.Column(c).FillWidth().Padding(2, 18, 28, inset).Gap(8).Children(func() {
						if wide {
							ui.Row(c).Gap(16).Children(func() {
								ui.Text(c, locales.PrefsRoleAgent()).Grow(1).Basis(0).TextColor(p.muted).FontSize(13)
								ui.Text(c, locales.AgentRoleModel()).Grow(1).Basis(0).TextColor(p.muted).FontSize(13)
								ui.Box(c).Width(102)
							})
							ui.Row(c.Key("actor")).FillWidth().Gap(16).AlignItems(ui.Center).Children(func() {
								w.roundtableRoleActor(c, preset, binding, providers, true)
								version, _, _ := strings.Cut(locales.PrefsRoundtableSeatVersion(strconv.Itoa(role.Version), strconv.Itoa(binding.Version)), " · ")
								ui.Text(c, version).Width(102).SingleLine().Ellipsis("…").TextColor(p.accent).FontSize(13).Tooltip(role.ID)
							})
						} else {
							w.roundtableRoleActor(c, preset, binding, providers, false)
						}
						ui.Text(c, locales.BotBindingHint()).FontSize(12).TextColor(p.muted)
					})
				})
				continue
			}
			if !ok {
				w.unboundRoundtableRole(c, role, providers, wide)
				continue
			}
			w.boundRoundtableRole(c, preset, role, providers, wide)
		}
	})
}

func (w *prefsWindow) memberSummary(c *ui.Context, role roundtable.Role, preset agentRolePreset, builtIn bool, providers []agentProvider, wide bool) bool {
	pal := w.pal
	key, name, icon := role.ID, role.Name, iconAgent
	if builtIn {
		key, name, icon = preset.id, collaborationPreset(preset).name(), preset.icon
	}
	binding := w.m.s.AgentRolePresets[key]
	open := w.botSeat == role.ID
	ui.Row(c.Key("header")).FillWidth().Height(63).Padding(0, 18).Gap(14).AlignItems(ui.Center).Children(func() {
		row := ui.ButtonBase(c.Key("member:" + role.ID)).Label(name).Expanded(open).Grow(1).MinWidth(0).Height(60).Gap(16).Radius(10).AlignItems(ui.Center).Cursor(ui.CursorPointer)
		if row.Hovered() || row.FocusVisible() {
			row.Background(pal.hover)
		}
		row.Children(func() {
			botPortrait(c, pal, icon, portraitKeyForRole(role.ID), 38)
			ui.Text(c, name).FontSize(16).FontWeight(600).TextColor(pal.text).Grow(1).Basis(0).MinWidth(0).SingleLine().Ellipsis("…").Tooltip(role.Norms)
			if wide {
				stage, _, _ := strings.Cut(roleTags(role), " · ")
				switch preset.id {
				case "plan":
					stage = locales.BotDraftStage()
				case "explore":
					stage = locales.BotAnalyzeStage()
				case "implement":
					stage = locales.BotBuildStage()
				case "review":
					stage = locales.BotReviewStage()
				}
				ui.Text(c, stage).WidthPercent(16).FontSize(14).SingleLine().Ellipsis("…").TextColor(pal.muted)
			}
			label, available := roleAgentLabel(providers, binding.Agent)
			if binding.Agent == "" || !available {
				if wide {
					ui.Box(c).WidthPercent(46)
				}
				if binding.Agent == "" {
					label = locales.BotPending()
				} else {
					label = locales.AgentRoleUnavailable()
				}
				ui.Text(c, label).FontSize(12).TextColor(pal.modifiedFg).SingleLine()
			} else {
				ui.Text(c, label).WidthPercent(24).FontSize(14).TextColor(pal.text).SingleLine().Ellipsis("…")
				if wide {
					model := binding.Model
					if model == "" {
						model = locales.AgentDefaultModel()
					}
					ui.Text(c, model).WidthPercent(24).FontSize(14).TextColor(pal.muted).SingleLine().Ellipsis("…").Tooltip(model)
				}
			}
		})
		if builtIn {
			w.botMore(c.Key("actions"), name).Menu(func(menu *ui.Menu) {
				if menu.Item(locales.PrefsRoleEdit()).Chosen() {
					w.editPresetRole(&preset)
				}
				if menu.Item(locales.PrefsRoleCopy()).Chosen() {
					w.copyRole(preset.name(), binding.Resolve("", preset.prompt()))
				}
				if binding.Version < role.Version {
					if menu.Item(locales.PrefsRoundtableSeatUpdate()).Chosen() {
						w.updateRoundtableSeatVersion(preset, role.Version)
					}
					if menu.Item(locales.PrefsRoundtableSeatTry()).Chosen() {
						w.tryRoundtableSeatVersion(preset, role.Version)
					}
				}
				if len(binding.VersionLog) > 0 && menu.Item(locales.PrefsRoundtableSeatRollback()).Chosen() {
					w.rollbackRoundtableSeat(preset)
				}
				if _, changed := w.m.s.AgentRolePresets[key]; changed && menu.Item(locales.PrefsRoleRestore()).Chosen() {
					w.resetRolePresets(&preset)
				}
			})
		}
		toggle := ui.ButtonBase(c.Key("expand")).Size(26, 30).Center().Label(locales.PrefsRoundtableRoleBind() + ": " + name).Expanded(open).Cursor(ui.CursorPointer)
		toggle.Children(func() {
			angle := float32(90)
			if open {
				angle = -90
			}
			ui.Icon(c, iconChevronRight).AnimatePose(ui.Pose{Rotate: angle}, ui.Snappy).FontSize(13).TextColor(pal.muted)
		})
		if row.Clicked() || toggle.Clicked() {
			w.botSeat = role.ID
			if open {
				w.botSeat = ""
			}
		}
	})
	return open
}

func (w *prefsWindow) boundRoundtableRole(c *ui.Context, preset agentRolePreset, role roundtable.Role, providers []agentProvider, wide bool) {
	p := w.pal
	line := ui.Column(c.Key("role:"+role.ID)).FillWidth().MinWidth(0).Gap(4).Padding(5, 6).Radius(6)
	w.rowHover(line, false)
	line.Children(func() {
		head := ui.Row(c.Key("head")).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center)
		head.Children(func() {
			if w.query != "" {
				w.roundtableRoleIdentity(c, preset, role)
			} else {
				ui.Text(c, roleTags(role)).FontSize(12).TextColor(p.muted).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
			}
			binding := w.m.s.AgentRolePresets[preset.id]
			if binding.Version >= role.Version {
				ui.Text(c, locales.PrefsRoundtableSeatVersion(strconv.Itoa(role.Version), strconv.Itoa(binding.Version))).FontSize(11).TextColor(p.muted).Tooltip(role.ID)
			}
			if binding.Version < role.Version {
				ui.Text(c, locales.PrefsRoundtableSeatStale(strconv.Itoa(binding.Version), strconv.Itoa(role.Version))).FontSize(9.5).TextColor(p.modifiedFg).Shrink(0)
			}
			if (binding.Version < role.Version || len(binding.VersionLog) != 0) && wide {
				seatVersions := settingsAction(c.Key("seat-versions"), locales.PrefsRoundtableSeatVersions(), iconUndo).Shrink(0)
				seatVersions.Menu(func(menu *ui.Menu) {
					if binding.Version < role.Version {
						if menu.Item(locales.PrefsRoundtableSeatUpdate()).Chosen() {
							w.updateRoundtableSeatVersion(preset, role.Version)
						}
						if menu.Item(locales.PrefsRoundtableSeatTry()).Chosen() {
							w.tryRoundtableSeatVersion(preset, role.Version)
						}
					}
					if len(binding.VersionLog) != 0 && menu.Item(locales.PrefsRoundtableSeatRollback()).Chosen() {
						w.rollbackRoundtableSeat(preset)
					}
				})
			}
			if _, changed := w.m.s.AgentRolePresets[preset.id]; changed && w.iconButton(c, "restore", iconUndo, locales.PrefsRoleRestore()+": "+preset.name(), p.accent, w.agentConfigurationEditing() || w.agentIOBusy) {
				w.resetRolePresets(&preset)
			}
			if w.iconButton(c, "copy", iconCopy, locales.PrefsRoleCopy()+": "+preset.name(), p.accent, w.agentConfigurationEditing() || w.agentIOBusy) {
				w.copyRole(preset.name(), w.m.s.AgentRolePresets[preset.id].Resolve("", preset.prompt()))
			}
			if w.iconButton(c, "edit", iconPencil, locales.PrefsRoleEdit()+": "+preset.name(), p.accent, w.agentConfigurationEditing() || w.agentIOBusy) {
				w.editPresetRole(&preset)
			}
		})
		binding := w.m.s.AgentRolePresets[preset.id]
		ui.Row(c.Key("actor")).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
			w.roundtableRoleActor(c, preset, binding, providers, wide)
			if !wide && (binding.Version < role.Version || len(binding.VersionLog) != 0) {
				seatVersions := settingsAction(c.Key("seat-versions-compact"), locales.PrefsRoundtableSeatVersions(), iconUndo).Shrink(0)
				seatVersions.Menu(func(menu *ui.Menu) {
					if binding.Version < role.Version {
						if menu.Item(locales.PrefsRoundtableSeatUpdate()).Chosen() {
							w.updateRoundtableSeatVersion(preset, role.Version)
						}
						if menu.Item(locales.PrefsRoundtableSeatTry()).Chosen() {
							w.tryRoundtableSeatVersion(preset, role.Version)
						}
					}
					if len(binding.VersionLog) != 0 && menu.Item(locales.PrefsRoundtableSeatRollback()).Chosen() {
						w.rollbackRoundtableSeat(preset)
					}
				})
			}
		})
	})
}

// unboundRoundtableRole keeps an installed template visible before it has a
// built-in preset. Binding it writes to the catalog role ID itself, so a later
// template install does not need a hidden compatibility preset.
func (w *prefsWindow) unboundRoundtableRole(c *ui.Context, role roundtable.Role, providers []agentProvider, wide bool) {
	p := w.pal
	line := ui.Column(c.Key("role:"+role.ID)).FillWidth().MinWidth(0).Gap(4).Padding(5, 6).Radius(6)
	w.rowHover(line, false)
	line.Children(func() {
		ui.Row(c.Key("head")).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			if preset, ok := presetForRoundtableRole(role.ID); ok {
				botPortrait(c, p, preset.icon, portraitKeyForRole(role.ID), 24)
			} else {
				meetingDot(c, p, meetingSpeaker{Participant: roundtable.Participant{ID: role.ID, Name: role.Name}})
			}
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
				ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
					ui.Text(c, role.Name).FontSize(12.5).TextColor(p.text).SingleLine().MinWidth(0)
					ui.Text(c, role.Phase).FontSize(9.5).TextColor(p.muted).Border(1, p.border).Radius(3).Padding(0, 4).Shrink(0)
					ui.Text(c, fmt.Sprintf("v%d", role.Version)).FontSize(9).TextColor(p.faint).Shrink(0)
				})
				ui.Text(c, roleTags(role)).FontSize(10.5).TextColor(p.muted).SingleLine().MinWidth(0)
			})
			ui.Text(c, locales.PrefsRoundtableRoleUnbound()).FontSize(10).TextColor(p.modifiedFg).Shrink(0)
		})
		binding := w.m.s.AgentRolePresets[role.ID]
		ui.Row(c.Key("actor")).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
			agents := w.roleAgentChoices(binding.Agent)
			labels := make([]string, 1, len(agents))
			labels[0] = locales.PrefsRoundtableRoleAuto()
			chosen := labels[0]
			for _, agent := range agents[1:] {
				labels = append(labels, agent.name)
				if agent.id == binding.Agent {
					chosen = agent.name
				}
			}
			picker := w.settingsField(ui.Combobox(c.Key("agent:"+role.ID), &chosen, labels)).FillWidth().
				Label(locales.PrefsRoleAgent()).Tooltip(locales.PrefsRoundtableRoleBind())
			if picker.Changed() {
				if index := slices.Index(labels, chosen); index >= 0 {
					w.bindRoundtableCatalogRole(role, agents[index].id)
				}
			}
		})
		draft := w.roundtableRoleDraft(agentRolePreset{id: role.ID}, binding)
		if model, changed := w.roundtableRoleModelPicker(c, role.ID, draft, binding, providers, wide); changed {
			w.saveRoundtableCatalogRoleModel(role, binding, model)
		}
	})
}

func (w *prefsWindow) saveRoundtableCatalogRoleModel(role roundtable.Role, binding settings.AgentRoleOverride, model string) {
	if binding.Model == model {
		return
	}
	presets := maps.Clone(w.m.s.AgentRolePresets)
	if presets == nil {
		presets = map[string]settings.AgentRoleOverride{}
	}
	override := presets[role.ID]
	override.Agent, override.Model = binding.Agent, model
	presets[role.ID] = override
	w.applyRoleSetting("agentRolePresets", presets)
}

func (w *prefsWindow) bindRoundtableCatalogRole(role roundtable.Role, agent string) {
	presets := maps.Clone(w.m.s.AgentRolePresets)
	if presets == nil {
		presets = map[string]settings.AgentRoleOverride{}
	}
	before := maps.Clone(presets)
	override := presets[role.ID]
	override.Agent = agent
	override.Model = ""
	override.Version = role.Version
	presets[role.ID] = override
	if !w.applyRoleSetting("agentRolePresets", presets) {
		return
	}
	name := agent
	for _, choice := range w.roleAgentChoices(agent) {
		if choice.id == agent {
			name = choice.name
			break
		}
	}
	w.undoable("roundtable-role:"+role.ID, locales.PrefsRoundtableRoleBound(role.Name, name), func() {
		w.applyRoleSetting("agentRolePresets", before)
	})
}

func (w *prefsWindow) updateRoundtableSeatVersion(preset agentRolePreset, version int) {
	presets := maps.Clone(w.m.s.AgentRolePresets)
	if presets == nil {
		presets = map[string]settings.AgentRoleOverride{}
	}
	override := presets[preset.id]
	override.VersionLog = appendVersionSnapshot(override, override.Resolve("", preset.prompt()).Prompt)
	override.CanaryPercent = 0
	override.Version = version
	presets[preset.id] = override
	before := maps.Clone(w.m.s.AgentRolePresets)
	if !w.applyRoleSetting("agentRolePresets", presets) {
		return
	}
	w.undoable("roundtable-seat:"+preset.id, locales.PrefsRoundtableSeatUpdated(preset.name(), strconv.Itoa(version)), func() {
		w.applyRoleSetting("agentRolePresets", before)
	})
}

// tryRoundtableSeatVersion moves one seat to a new template version without
// touching the catalog. The previous snapshot stays in versionLog, so a bad
// rollout can be rolled back from the same row.
func (w *prefsWindow) tryRoundtableSeatVersion(preset agentRolePreset, version int) {
	presets := maps.Clone(w.m.s.AgentRolePresets)
	if presets == nil {
		presets = map[string]settings.AgentRoleOverride{}
	}
	override := presets[preset.id]
	override.VersionLog = appendVersionSnapshot(override, override.Resolve("", preset.prompt()).Prompt)
	override.Version = version
	override.CanaryPercent = 25
	presets[preset.id] = override
	before := maps.Clone(w.m.s.AgentRolePresets)
	w.applyRoleSetting("agentRolePresets", presets)
	w.undoable("roundtable-seat-try:"+preset.id, locales.PrefsRoundtableSeatTrying(preset.name(), strconv.Itoa(version)), func() {
		w.applyRoleSetting("agentRolePresets", before)
	})
}

func (w *prefsWindow) rollbackRoundtableSeat(preset agentRolePreset) {
	presets := maps.Clone(w.m.s.AgentRolePresets)
	if presets == nil {
		return
	}
	current, ok := presets[preset.id]
	if !ok || len(current.VersionLog) == 0 {
		return
	}
	before := maps.Clone(w.m.s.AgentRolePresets)
	restored := rollbackVersion(current)
	presets[preset.id] = restored
	if !w.applyRoleSetting("agentRolePresets", presets) {
		return
	}
	w.undoable("roundtable-seat-rollback:"+preset.id, locales.PrefsRoundtableSeatRolledBack(preset.name(), strconv.Itoa(current.Version), strconv.Itoa(restored.Version)), func() {
		w.applyRoleSetting("agentRolePresets", before)
	})
}

func appendVersionSnapshot(override settings.AgentRoleOverride, prompt string) []settings.RoleVersionRecord {
	if override.Version == 0 {
		return override.VersionLog
	}
	value := prompt
	record := settings.RoleVersionRecord{Version: override.Version, Agent: override.Agent, Model: override.Model}
	if value != "" {
		record.Prompt = &value
	}
	log := append(slices.Clone(override.VersionLog), record)
	if len(log) > settings.MaxRoleVersionLog {
		log = log[len(log)-settings.MaxRoleVersionLog:]
	}
	return log
}

func rollbackVersion(override settings.AgentRoleOverride) settings.AgentRoleOverride {
	return settings.RollbackTrialVersion(override)
}

// roundtableTemplatesControl is the catalog side: it describes each template
// without binding it, so changing a template never silently rewrites a seat.
func (w *prefsWindow) roundtableTemplatesControl(c *ui.Context) {
	p := w.pal
	if w.templateDraft != nil {
		ui.Column(c.Key("role-template-layout")).Grow(1).MinHeight(0).Children(func() {
			w.roleTemplateEditor(c)
		})
		return
	}
	var stats []roundtable.RoleStats
	if len(w.m.wins) != 0 && w.m.wins[0].a != nil {
		if lib, err := w.m.wins[0].a.roundtableLibrary(); err == nil {
			if groups, err := lib.List(); err == nil {
				stats = roundtable.RoleStatsForGroups(groups)
			}
		}
	}
	statByRole := make(map[string]roundtable.RoleStats, len(stats))
	for _, stat := range stats {
		statByRole[stat.RoleID] = stat
	}
	ui.Column(c.Key("roundtable-templates")).FillWidth().Gap(14).Padding(0, 2).Children(func() {
		if w.query == "" && w.section == settings.CatBotGroup && w.templatesOpen {
			ui.Row(c.Key("template-header")).FillWidth().AlignItems(ui.Center).Gap(14).Wrap().Children(func() {
				if w.botBackTitle(c.Key("back"), locales.PrefsRoundtableTemplates()).Clicked() {
					w.templatesOpen = false
				}
				ui.Spacer(c)
				importLabel := ui.ButtonBase(c.Key("import")).Label(locales.PrefsRoundtableTemplateInstall()).Height(36).Padding(0, 12).Radius(8).Gap(6).AlignItems(ui.Center).Background(ui.Transparent).Cursor(ui.CursorPointer).Disabled(w.agentIOBusy)
				if importLabel.Hovered() || importLabel.FocusVisible() {
					importLabel.Background(p.hover)
				}
				importLabel.Children(func() {
					ui.Text(c, locales.PrefsRoundtableTemplateInstall()).FontSize(14).FontWeight(600).TextColor(p.accent)
				})
				if importLabel.Clicked() && !w.agentIOBusy {
					w.importAgentConfiguration(roleTemplateFile)
				}
				if w.botPrimary(c.Key("new"), locales.PrefsRoundtableTemplateNew()).Clicked() {
					w.templateDraft = &settings.RoleTemplate{Version: 1, Status: "draft", Phase: "review", Modes: []string{"serial"}}
					w.templateSource = nil
				}
			})
			ui.Text(c, locales.PrefsRoundtableTemplatesHint()).FontSize(14).TextColor(p.muted)
			w.templateBrowser(c, statByRole)
			return
		}
		ui.Text(c, locales.PrefsRoundtableTemplates()).FontSize(12.5).FontWeight(600).TextColor(p.text)
		ui.Text(c, locales.PrefsRoundtableTemplatesHint()).FontSize(11.5).TextColor(p.muted).LineHeight(1.4)
		catalog, installed := strconv.Itoa(len(currentRoundtableRoles())), strconv.Itoa(len(w.m.s.CurrentRoleTemplates()))
		label := locales.PrefsRoundtableTemplateShow(catalog, installed)
		if w.templatesOpen {
			label = locales.PrefsRoundtableTemplateHide()
		}
		button := ui.ButtonBase(c.Key("toggle-role-templates")).FillWidth().MinHeight(26).Gap(6).AlignItems(ui.Center).
			Expanded(w.templatesOpen).Cursor(ui.CursorPointer).Padding(0, 7).Radius(5).Border(1, p.border)
		button.Children(func() {
			chevron(c, w.templatesOpen).FontSize(11).TextColor(p.accent).Shrink(0)
			ui.Text(c, label).FontSize(11).TextColor(p.text).SingleLine().MinWidth(0)
		})
		if button.Clicked() {
			w.templatesOpen = !w.templatesOpen
		}
		if !w.templatesOpen {
			compactActionRow(c, ui.Start).Padding(6, 0, 0, 0).Children(func() {
				if settingsAction(c.Key("install-role-template"), locales.PrefsRoundtableTemplateInstall(), iconDownload).Disabled(w.agentConfigurationEditing() || w.agentIOBusy).Clicked() {
					w.importAgentConfiguration(roleTemplateFile)
				}
				if settingsAction(c.Key("new-role-template"), locales.PrefsRoundtableTemplateNew(), iconPlus).Disabled(w.agentConfigurationEditing() || w.agentIOBusy).Clicked() {
					w.templateDraft = &settings.RoleTemplate{Version: 1, Status: "draft", Phase: "review", Modes: []string{"serial"}}
					w.templateSource = nil
				}
				if settingsAction(c.Key("export-role-template"), locales.PrefsRoundtableTemplateExport(), iconPush).Disabled(w.agentConfigurationEditing() || w.agentIOBusy).Clicked() {
					w.exportAgentConfiguration(roleTemplateFile)
				}
			})
			return
		}
		if w.seatsOpen != 0 {
			return
		}
		for _, role := range currentRoundtableRoles() {
			w.roleTemplateRow(c, role, statByRole[role.ID])
		}
		if w.templateDraft != nil {
			w.roleTemplateEditor(c)
			return
		}
		compactActionRow(c, ui.Start).Padding(6, 0, 0, 0).Children(func() {
			if settingsAction(c.Key("install-role-template"), locales.PrefsRoundtableTemplateInstall(), iconDownload).Disabled(w.agentConfigurationEditing() || w.agentIOBusy).Clicked() {
				w.importAgentConfiguration(roleTemplateFile)
			}
			if settingsAction(c.Key("new-role-template"), locales.PrefsRoundtableTemplateNew(), iconPlus).Disabled(w.agentConfigurationEditing() || w.agentIOBusy).Clicked() {
				w.templateDraft = &settings.RoleTemplate{Version: 1, Status: "draft", Phase: "review", Modes: []string{"serial"}}
				w.templateSource = nil
			}
			if settingsAction(c.Key("export-role-template"), locales.PrefsRoundtableTemplateExport(), iconPush).Disabled(w.agentConfigurationEditing() || w.agentIOBusy).Clicked() {
				w.exportAgentConfiguration(roleTemplateFile)
			}
		})
	})
}

func (w *prefsWindow) templateBrowser(c *ui.Context, stats map[string]roundtable.RoleStats) {
	pal := w.pal
	query := strings.ToLower(strings.TrimSpace(w.templateQuery))
	roles := slices.DeleteFunc(slices.Clone(currentRoundtableRoles()), func(role roundtable.Role) bool {
		return !strings.Contains(strings.ToLower(role.Name+" "+role.ID+" "+role.Identity), query)
	})
	width, _ := c.Size()
	panel := ui.Row(c.Key("templates-browser")).FillWidth().Gap(28)
	listHeight := min(float32(380), width/3)
	if width < 930 {
		panel.Column().Gap(16)
		listHeight = 126
	}
	choose := func(id string) {
		if id != w.templateKey {
			w.templateKey = id
			w.templateHistoryOpen, w.templateAdvancedOpen = false, false
		}
	}
	if len(roles) > 0 && !slices.ContainsFunc(roles, func(role roundtable.Role) bool { return role.ID == w.templateKey }) {
		choose(roles[0].ID)
	}
	panel.Children(func() {
		list := ui.Column(c.Key("templates-list")).Padding(14).Gap(8).Radius(12).Background(pal.text.Alpha(.035))
		if width >= 930 {
			list.Width(235).Shrink(0).AlignSelf(ui.Start)
		} else {
			list.FillWidth().Padding(10)
		}
		list.Children(func() {
			w.settingsField(ui.SearchField(c.Key("search-template"), &w.templateQuery)).FillWidth().Label(locales.BotSearch()).Placeholder(locales.BotSearch())
			ui.Scroll(c.Key("template-items")).MaxHeight(listHeight).Children(func() {
				ui.Column(c).FillWidth().Children(func() {
					for _, role := range roles {
						item := ui.ButtonBase(c.Key(role.ID)).FillWidth().Height(42).Radius(8).Padding(0, 12).Gap(10).Justify(ui.Start).AlignItems(ui.Center).Label(role.Name).Cursor(ui.CursorPointer)
						if item.Clicked() {
							choose(role.ID)
						}
						if w.templateKey == role.ID {
							item.Selected(true)
							item.Background(pal.active)
						} else if item.Hovered() || item.FocusVisible() {
							item.Background(pal.hover)
						}
						item.Children(func() {
							icon := iconAgent
							if preset, ok := presetForRoundtableRole(role.ID); ok && preset.icon != nil {
								icon = preset.icon
							}
							botPortrait(c, pal, icon, portraitKeyForRole(role.ID), 28)
							nameColor := pal.text
							weight := 400
							if w.templateKey == role.ID {
								nameColor = pal.accent
								weight = 600
							}
							ui.Text(c, role.Name).FontSize(15).FontWeight(weight).TextColor(nameColor).SingleLine().Ellipsis("…").MinWidth(0)
						})
					}
				})
			})
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(18).Children(func() {
			if len(roles) == 0 {
				w.noneFound(c, locales.SearchNoResults())
			}
			for _, role := range roles {
				if role.ID == w.templateKey {
					w.roleTemplateRow(c, role, stats[role.ID])
				}
			}
		})
	})
}

func (w *prefsWindow) roleTemplateRow(c *ui.Context, role roundtable.Role, stat roundtable.RoleStats) {
	p := w.pal
	installed := w.m.s.RoleTemplates[role.ID]
	if installed.ID == "" {
		installed, _ = w.m.s.CurrentRoleVersion(role.ID)
	}
	if w.templatesOpen && w.botPage() {
		icon := iconAgent
		if preset, ok := presetForRoundtableRole(role.ID); ok && preset.icon != nil {
			icon = preset.icon
		}
		ui.Row(c.Key("detail-title")).FillWidth().AlignItems(ui.Center).Gap(14).Children(func() {
			botPortrait(c, p, icon, portraitKeyForRole(role.ID), 44)
			ui.Text(c, role.Name).FontSize(20).FontWeight(600).TextColor(p.text).MinWidth(0).SingleLine().Ellipsis("…")
			ui.Text(c, fmt.Sprintf("v%d", role.Version)).FontSize(14).TextColor(p.muted)
			ui.Spacer(c)
			if w.iconButton(c, "export-template", iconPush, locales.PrefsRoundtableTemplateExport(), p.accent, w.agentIOBusy) {
				w.exportAgentConfiguration(roleTemplateFile)
			}
			if installed.ID != "" {
				if w.iconButton(c, "edit-template", iconPencil, locales.PrefsRoleEdit()+": "+role.Name+" · "+role.ID, p.accent, w.agentConfigurationEditing() || w.agentIOBusy) {
					draft := installed.Clone()
					w.templateDraft, w.templateSource = &draft, &installed
				}
				if w.iconButton(c, "remove-template", iconTrash, locales.PrefsRoundtableTemplateRemove()+": "+role.Name+" · "+role.ID, p.dangerFg, w.agentConfigurationEditing() || w.agentIOBusy) {
					w.removeRoleTemplate(installed)
				}
			}
		})
		ui.Text(c, roleTags(role)).FontSize(14).TextColor(p.muted)
		ui.Box(c).FillWidth().Height(1).Background(p.border)
		section := func(label, text string) {
			if text != "" {
				ui.Column(c.Key(label)).FillWidth().Gap(6).Padding(10, 0).Children(func() {
					ui.Text(c, label).FontSize(15).FontWeight(600)
					ui.Text(c, text).FontSize(14).LineHeight(1.6).TextColor(p.muted).Selectable()
				})
			}
		}
		section(locales.BotDescription(), role.Identity)
		section(locales.BotNorms(), role.Norms)
		section(locales.BotForbidden(), strings.Join(role.Forbidden, "\n"))
		ui.Box(c).FillWidth().Height(1).Background(p.border)
		if history := w.m.s.RoleTemplateHistoryFor(role.ID); len(history) > 1 {
			ui.Column(c.Key("template-history")).FillWidth().Gap(8).Children(func() {
				label := ui.ButtonBase(c.Key("toggle-history")).FillWidth().MinHeight(40).Gap(8).AlignItems(ui.Center).Radius(8).Cursor(ui.CursorPointer).Label(locales.PrefsRoundtableTemplateHistoryFor(role.Name)).Expanded(w.templateHistoryOpen)
				if label.Hovered() || label.FocusVisible() {
					label.Background(p.hover)
				}
				label.Children(func() {
					chevron(c, w.templateHistoryOpen).FontSize(13).TextColor(p.muted)
					ui.Text(c, locales.PrefsRoundtableTemplateHistory()).FontSize(14).FontWeight(500).TextColor(p.text)
					ui.Spacer(c)
					ui.Text(c, strconv.Itoa(len(history))).FontSize(13).TextColor(p.muted)
				})
				if label.Clicked() {
					w.templateHistoryOpen = !w.templateHistoryOpen
				}
				if w.templateHistoryOpen {
					for _, previous := range history {
						ui.Row(c.Key(fmt.Sprintf("version-%d", previous.Version))).FillWidth().MinHeight(36).Padding(0, 26).Gap(10).AlignItems(ui.Center).Children(func() {
							ui.Text(c, fmt.Sprintf("v%d", previous.Version)).FontSize(13).FontWeight(500).TextColor(p.text)
							ui.Text(c, previous.Status).FontSize(13).TextColor(p.muted)
							ui.Spacer(c)
							if previous.ID != installed.ID {
								if settingsAction(c.Key("restore"), locales.PrefsRoundtableTemplateHistory(), iconUndo).Clicked() {
									w.restoreRoleTemplateVersion(previous)
								}
							}
						})
					}
				}
			})
			ui.Box(c).FillWidth().Height(1).Background(p.border)
		}
		ui.Column(c.Key("template-details")).FillWidth().Gap(4).Children(func() {
			if stat.Runs+stat.Retries+stat.Rejected+stat.Rewrites+stat.Violations != 0 {
				ui.Text(c, locales.PrefsRoundtableTemplateSignals(strconv.Itoa(stat.Runs), strconv.Itoa(stat.Retries), strconv.Itoa(stat.Rejected), strconv.Itoa(stat.Rewrites), strconv.Itoa(stat.Violations))).FontSize(12).TextColor(p.faint).Padding(0, 0, 6, 0)
				ui.Box(c).FillWidth().Height(1).Background(p.border)
			}
			label := ui.ButtonBase(c.Key("toggle-advanced")).FillWidth().MinHeight(40).Gap(8).AlignItems(ui.Center).Radius(8).Cursor(ui.CursorPointer).Label(locales.PrefsRoundtableTemplateCaps()).Expanded(w.templateAdvancedOpen)
			if label.Hovered() || label.FocusVisible() {
				label.Background(p.hover)
			}
			label.Children(func() {
				chevron(c, w.templateAdvancedOpen).FontSize(13).TextColor(p.muted)
				ui.Text(c, locales.PrefsRoundtableTemplateCaps()).FontSize(14).FontWeight(500).TextColor(p.text)
				ui.Spacer(c)
				ui.Text(c, strings.Join(role.Capabilities, ", ")).FontSize(13).TextColor(p.muted).SingleLine().Ellipsis("…")
			})
			if label.Clicked() {
				w.templateAdvancedOpen = !w.templateAdvancedOpen
			}
			if w.templateAdvancedOpen {
				ui.Column(c.Key("advanced-body")).FillWidth().Gap(7).Padding(12, 18).Children(func() {
					detail := func(label, text string) {
						if text != "" {
							ui.Row(c.Key(label)).FillWidth().Gap(12).Children(func() {
								ui.Text(c, label).FontSize(12.5).TextColor(p.muted).Width(164).Shrink(0)
								ui.Text(c, text).FontSize(12.5).TextColor(p.text).Selectable().Grow(1).MinWidth(0)
							})
						}
					}
					detail(locales.PrefsRoundtableTemplatePhase(), role.Phase)
					detail(locales.PrefsRoundtableTemplateStatus(), role.Status)
					detail(locales.PrefsRoundtableTemplateModes(), strings.Join(role.Modes, ", "))
					detail(locales.PrefsRoundtableTemplateCaps(), strings.Join(role.Capabilities, ", "))
					detail(locales.PrefsRoundtableTemplateInjectedInputs(), strings.Join(role.Expects, ", "))
					detail(locales.PrefsRoundtableTemplateValidatedInputs(), strings.Join(role.Requires, ", "))
					detail(locales.PrefsRoundtableTemplateOutputFields(), strings.Join(role.Output, ", "))
					if len(role.Examples) > 0 {
						detail(locales.PrefsRoundtableTemplateExamples(), locales.PrefsRoundtableTemplateExamplesCount(len(role.Examples)))
					}
					if len(role.Limits) > 0 {
						detail(locales.PrefsRoundtableTemplateLimits(), strings.Join(role.Limits, "\n"))
					}
				})
			}
		})
		return
	}
	width, _ := c.Size()
	narrow := width-prefsSidebarW < 520
	ui.Column(c.Key("template:" + role.ID)).FillWidth().MinWidth(0).Gap(7).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
			icon := iconAgent
			if preset, ok := presetForRoundtableRole(role.ID); ok && preset.icon != nil {
				icon = preset.icon
			}
			botPortrait(c, p, icon, portraitKeyForRole(role.ID), 24)
			ui.Text(c, role.Name).FontSize(11.5).FontWeight(600).TextColor(p.text).SingleLine().MinWidth(0)
			ui.Text(c, fmt.Sprintf("v%d", role.Version)).FontSize(9.5).TextColor(p.faint).Shrink(0)
			if role.Status != "" {
				ui.Text(c, role.Status).FontSize(9.5).TextColor(p.muted).Border(1, p.border).Radius(3).Padding(0, 4).Shrink(0)
			}
			ui.Text(c, role.Phase).FontSize(9.5).TextColor(p.muted).Shrink(0)
		})
		if !narrow {
			ui.Text(c, role.ID).FontSize(12).TextColor(p.faint).SingleLine().Selectable()
			if len(role.Expects) != 0 {
				ui.Text(c, locales.PrefsRoundtableTemplateExpects(strings.Join(role.Expects, ", "))).FontSize(10).TextColor(p.muted).SingleLine()
			}
		}
		if len(role.Forbidden) != 0 {
			ui.Text(c, locales.PrefsRoundtableTemplateForbidden(strings.Join(role.Forbidden, "；"))).FontSize(10).TextColor(p.muted).MaxLines(2)
		}
		if len(role.Output) != 0 && !narrow {
			ui.Text(c, "JSON: "+strings.Join(role.Output, ", ")).FontSize(10).TextColor(p.muted).SingleLine()
		}
		if len(role.Requires) != 0 && !narrow {
			ui.Text(c, locales.PrefsRoundtableTemplateRequiresValue(strings.Join(role.Requires, ", "))).FontSize(10).TextColor(p.muted).SingleLine()
		}
		if len(role.Examples) != 0 && !narrow {
			ui.Text(c, locales.PrefsRoundtableTemplateExamplesCount(len(role.Examples))).FontSize(10).TextColor(p.muted).SingleLine()
		}
		if stat.Runs+stat.Retries+stat.Rejected+stat.Rewrites+stat.Violations != 0 && !narrow {
			ui.Text(c, locales.PrefsRoundtableTemplateSignals(
				strconv.Itoa(stat.Runs), strconv.Itoa(stat.Retries), strconv.Itoa(stat.Rejected), strconv.Itoa(stat.Rewrites), strconv.Itoa(stat.Violations))).
				FontSize(10).TextColor(p.faint).SingleLine()
		}
		if installed.ID != "" {
			ui.Row(c).FillWidth().Gap(6).Children(func() {
				label := locales.PrefsRoleEdit() + ": " + role.Name + " · " + role.ID
				if edit := settingsAction(c.Key("edit-template"), locales.PrefsRoleEdit(), iconPencil); edit.Label(label).Clicked() {
					draft := installed.Clone()
					w.templateDraft = &draft
					w.templateSource = &installed
				}
				if history := w.m.s.RoleTemplateHistoryFor(role.ID); len(history) > 1 {
					versions := settingsAction(c.Key("template-history"), locales.PrefsRoundtableTemplateHistory(), iconUndo).Shrink(0)
					versions.Label(locales.PrefsRoundtableTemplateHistoryFor(role.Name))
					versions.Menu(func(menu *ui.Menu) {
						for _, previous := range history {
							if previous.ID == installed.ID {
								continue
							}
							if menu.Item(fmt.Sprintf("v%d · %s", previous.Version, previous.Status)).Chosen() {
								w.restoreRoleTemplateVersion(previous)
							}
						}
					})
				}
				remove := locales.PrefsRoundtableTemplateRemove() + ": " + role.Name + " · " + role.ID
				if button := settingsAction(c.Key("remove-template"), locales.PrefsRoundtableTemplateRemove(), iconTrash); button.Label(remove).Clicked() {
					w.removeRoleTemplate(installed)
				}
			})
		}
	})
}

// restoreRoleTemplateVersion promotes an old definition into a new version.
// It never rewrites the archived record, so a later rollback and plan replay
// still see exactly what ran.
func (w *prefsWindow) restoreRoleTemplateVersion(previous settings.RoleTemplate) {
	current, ok := w.m.s.CurrentRoleVersion(previous.ID)
	if !ok {
		return
	}
	restored := settings.NextRoleTemplateVersion(current, previous.Clone())
	restored.Status = "active"
	if err := restored.Validate(); err != nil {
		w.errors = append(w.errors, err.Error())
		return
	}
	templates := maps.Clone(w.m.s.RoleTemplates)
	if templates == nil {
		templates = map[string]settings.RoleTemplate{}
	}
	templates[restored.ID] = restored
	before := maps.Clone(w.m.s.RoleTemplates)
	if !w.applyRoleSetting("roleTemplates", templates) {
		return
	}
	w.undoable("restore-role-template:"+restored.ID, locales.PrefsRoundtableTemplateRestored(previous.Name, strconv.Itoa(restored.Version)), func() {
		w.applyRoleSetting("roleTemplates", before)
	})
}

func (w *prefsWindow) roleTemplateEditor(c *ui.Context) {
	p := w.pal
	draft := w.templateDraft
	ui.Column(c.Key("role-template-editor")).FillWidth().Grow(1).MinHeight(0).Gap(6).Padding(8, 9).Radius(7).Border(1, p.border).
		Background(materialOf(c).insetColor(p.panel)).Children(func() {
		title := locales.PrefsRoundtableTemplateNew()
		if w.memberDraft != nil {
			title = locales.BotAddMember()
		}
		ui.Text(c, title).FontSize(17).FontWeight(600).TextColor(p.text)
		idText := w.settingsField(ui.TextInput(c.Key("template-id"), &draft.ID)).FillWidth().Label("ID")
		if w.templateSource != nil {
			idText.Disabled(true)
		}
		w.settingsField(ui.TextInput(c.Key("template-name"), &draft.Name)).FillWidth().Label(locales.PrefsRoleName())
		ui.Scroll(c.Key("template-fields")).Grow(1).MinHeight(180).Children(func() {
			ui.Column(c.Key("template-fields-body")).FillWidth().Gap(6).Children(func() {
				if w.memberDraft != nil {
					w.agentModelFields(c.Key("member"), w.memberDraft, locales.PrefsRoundtableRoleAuto())
				}
				w.settingsFrame(ui.TextArea(c.Key("template-identity"), &draft.Identity)).FillWidth().Height(44).Label(locales.PrefsRoundtableTemplateIdentity())
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.End).Children(func() {
					version := float64(draft.Version)
					if ui.Stepper(c, &version, 1, 1_000_000, 1).Label(locales.PrefsRoundtableTemplateVersion()).Changed() {
						draft.Version = int(version)
					}
					phase := draft.Phase
					phases := []string{roundtable.PhaseDraft, roundtable.PhaseAnalyze, roundtable.PhaseReview, roundtable.PhaseGate, roundtable.PhaseClose}
					if w.settingsField(ui.Select(c.Key("template-phase"), &phase, phases)).Label(locales.PrefsRoundtableTemplatePhase()).Changed() {
						draft.Phase = phase
					}
					status := draft.Status
					statuses := []string{roundtable.RoleDraft, roundtable.RoleActive, roundtable.RoleDeprecated, roundtable.RoleArchived}
					if w.settingsField(ui.Select(c.Key("template-status"), &status, statuses)).Label(locales.PrefsRoundtableTemplateStatus()).Changed() {
						draft.Status = status
					}
				})
				caps := strings.Join(draft.Capabilities, ", ")
				w.settingsField(ui.TextInput(c.Key("template-caps"), &caps)).FillWidth().Label(locales.PrefsRoundtableTemplateCaps())
				draft.Capabilities = splitPlanKeys(caps)
				modes := strings.Join(draft.Modes, ", ")
				w.settingsField(ui.TextInput(c.Key("template-modes"), &modes)).FillWidth().Label(locales.PrefsRoundtableTemplateModes())
				draft.Modes = splitPlanKeys(modes)
				ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
					w.toggle(c, &draft.MultiSeat).Label(locales.PrefsRoundtableTemplateMultiSeat())
					w.toggle(c, &draft.ClosesTurn).Label(locales.PrefsRoundtableTemplateClosesTurn())
				})
				stance := draft.Stance
				stances := []string{roundtable.StanceNeutral, roundtable.StanceConservative, roundtable.StanceContrarian, roundtable.StanceGuardrail}
				if !slices.Contains(stances, stance) {
					stance = roundtable.StanceNeutral
				}
				ui.Row(c).FillWidth().Gap(6).Children(func() {
					if w.settingsField(ui.Select(c.Key("template-stance"), &stance, stances)).Label(locales.PrefsRoundtableStanceNeutral()).Changed() {
						draft.Stance = stance
					}
					choices := strings.Join(draft.StanceChoices, ", ")
					w.settingsField(ui.TextInput(c.Key("template-stance-choices"), &choices)).FillWidth().Label(locales.PrefsRoundtableTemplateStanceChoices())
					draft.StanceChoices = splitPlanKeys(choices)
				})
				expects := strings.Join(draft.Expects, ", ")
				w.settingsField(ui.TextInput(c.Key("template-expects"), &expects)).FillWidth().Label(locales.PrefsRoundtableTemplateInjectedInputs())
				draft.Expects = splitPlanKeys(expects)
				requires := strings.Join(draft.Requires, ", ")
				w.settingsField(ui.TextInput(c.Key("template-requires"), &requires)).FillWidth().Label(locales.PrefsRoundtableTemplateRequires())
				draft.Requires = splitPlanKeys(requires)
				maxInput := float64(draft.MaxInput)
				if ui.Stepper(c, &maxInput, 0, 256<<10, 1024).Label(locales.PrefsRoundtableTemplateMaxInput()).Changed() {
					draft.MaxInput = int(maxInput)
				}
				canary := float64(draft.CanaryPercent)
				if ui.Stepper(c, &canary, 0, 100, 5).Label(locales.PrefsRoundtableTemplateCanary()).Changed() {
					draft.CanaryPercent = int(canary)
				}
				ui.Row(c).FillWidth().Gap(6).Children(func() {
					format := draft.OutputFormat
					if format == "" {
						format = "json"
					}
					if w.settingsField(ui.Select(c.Key("template-output-format"), &format, []string{"json"})).Label(locales.PrefsRoundtableTemplateOutputFormat()).Changed() {
						draft.OutputFormat = format
					}
					output := strings.Join(draft.Output, ", ")
					w.settingsField(ui.TextInput(c.Key("template-output"), &output)).FillWidth().Label(locales.PrefsRoundtableTemplateOutputFields())
					draft.Output = splitPlanKeys(output)
				})
				w.settingsFrame(ui.TextArea(c.Key("template-output-schema"), &draft.OutputSchema)).FillWidth().Height(56).Label(locales.PrefsRoundtableTemplateOutputSchema())
				details := ui.Column(c.Key("template-contracts")).FillWidth().Gap(6)
				details.Children(func() {
					for index := range draft.Examples {
						example := &draft.Examples[index]
						ui.Row(c.Key(fmt.Sprintf("template-example-head-%d", index))).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, fmt.Sprintf("Example %d", index+1)).FontSize(10.5).TextColor(p.muted).Grow(1)
							if settingsAction(c.Key(fmt.Sprintf("remove-example-%d", index)), locales.ButtonDelete(), iconTrash).Shrink(0).Clicked() {
								draft.Examples = slices.Delete(draft.Examples, index, index+1)
							}
						})
						w.settingsFrame(ui.TextArea(c.Key(fmt.Sprintf("template-example-input-%d", index)), &example.Input)).FillWidth().Height(40).
							Label(locales.PrefsRoundtableTemplateExampleInput())
						w.settingsFrame(ui.TextArea(c.Key(fmt.Sprintf("template-example-output-%d", index)), &example.Output)).FillWidth().Height(40).
							Label(locales.PrefsRoundtableTemplateExampleOutput())
					}
					if len(draft.Examples) < settings.MaxRoleExamples &&
						settingsAction(c.Key("add-example"), locales.PrefsRoundtableTemplateExampleAdd(), iconPlus).Clicked() {
						draft.Examples = append(draft.Examples, settings.RoleExample{})
					}
					forbidden := strings.Join(draft.Forbidden, "\n")
					w.settingsFrame(ui.TextArea(c.Key("template-forbidden"), &forbidden)).FillWidth().Height(40).Label(locales.PrefsRoundtableTemplateForbidden(""))
					draft.Forbidden = splitPlanLines(forbidden)
					limits := strings.Join(draft.Limits, "\n")
					w.settingsFrame(ui.TextArea(c.Key("template-limits"), &limits)).FillWidth().Height(36).Label(locales.PrefsRoundtableTemplateLimits())
					draft.Limits = splitPlanLines(limits)
					w.settingsFrame(ui.TextArea(c.Key("template-norms"), &draft.Norms)).FillWidth().Height(56).Label(locales.PrefsRolePrompt())
					ui.Text(c, locales.PrefsRoundtableTemplatePromptPreview()).FontSize(10.5).FontWeight(600).TextColor(p.muted)
					preview := roleTemplatePromptPreview(*draft)
					ui.Text(c, preview).FillWidth().MinWidth(0).FontSize(10).TextColor(p.faint).MaxLines(6).Tooltip(preview)
				})
			})
		})
		compactActionRow(c, ui.End).Children(func() {
			if settingsAction(c.Key("cancel-template"), locales.ButtonCancel(), nil).Clicked() {
				w.clearMemberDraft()
				w.templateDraft = nil
				w.templateSource = nil
			}
			if ui.PrimaryButton(c, locales.ButtonSave()).Clicked() {
				w.saveRoleTemplateDraft()
			}
		})
	})
}

func roleTemplatePromptPreview(template settings.RoleTemplate) string {
	var parts []string
	if identity := strings.TrimSpace(template.Identity); identity != "" {
		parts = append(parts, identity)
	}
	if norms := strings.TrimSpace(template.Norms); norms != "" {
		parts = append(parts, norms)
	}
	if len(template.Forbidden) != 0 {
		parts = append(parts, "禁忌："+strings.Join(template.Forbidden, "；"))
	}
	if len(template.Output) != 0 {
		parts = append(parts, "输出字段："+strings.Join(template.Output, ", "))
	}
	if len(parts) == 0 {
		return "尚未填写提示词"
	}
	return strings.Join(parts, "\n")
}

func (w *prefsWindow) clearMemberDraft() {
	if w.memberDraft != nil {
		w.memberDraft.models.clear()
		w.memberDraft = nil
	}
}

func (w *prefsWindow) saveRoleTemplateDraft() {
	draft := w.templateDraft
	if draft == nil {
		return
	}
	template := *draft
	templates := maps.Clone(w.m.s.RoleTemplates)
	if templates == nil {
		templates = map[string]settings.RoleTemplate{}
	}
	// Saving reads the draft directly. The editor's input widgets only run
	// while the template section is painted, and a save must not depend on
	// whether that frame happened yet.
	normalizeRoleTemplateDraft(&template)
	if w.templateSource != nil {
		template = settings.NextRoleTemplateVersion(*w.templateSource, template)
	}
	if installed := w.m.s.RoleTemplates[template.ID]; installed.ID != "" && w.templateSource == nil {
		w.errors = append(w.errors, fmt.Sprintf("role template %q is already installed; edit it to create a new version", template.ID))
		return
	}
	if err := template.Validate(); err != nil {
		w.errors = append(w.errors, err.Error())
		return
	}
	if previous, ok := templates[w.templateSourceID()]; ok && !settings.CanTransitionRoleStatus(previous.Status, template.Status) {
		w.errors = append(w.errors, fmt.Sprintf("%s -> %s", previous.Status, template.Status))
		return
	}
	templates[template.ID] = template
	if member := w.memberDraft; member != nil {
		prefs := w.m.s.Prefs
		bindings := maps.Clone(prefs.AgentRolePresets)
		if _, exists := bindings[template.ID]; exists {
			w.errors = append(w.errors, locales.PrefsRoleNameConflict())
			return
		}
		if bindings == nil {
			bindings = make(map[string]settings.AgentRoleOverride)
		}
		bindings[template.ID] = settings.AgentRoleOverride{Agent: member.agent, Model: strings.TrimSpace(member.model), Version: template.Version}
		for key, value := range map[string]any{"roleTemplates": templates, "agentRolePresets": bindings} {
			raw, err := json.Marshal(value)
			if err == nil {
				err = prefs.Set(key, raw)
			}
			if err != nil {
				w.errors = append(w.errors, err.Error())
				return
			}
		}
		w.m.reload(prefs)
		w.m.s.Changed()
		w.botSeat = template.ID
		w.clearMemberDraft()
	} else if !w.applyRoleSetting("roleTemplates", templates) {
		return
	}
	w.templateDraft = nil
	w.templateSource = nil
}

func normalizeRoleTemplateDraft(template *settings.RoleTemplate) {
	template.Name = strings.TrimSpace(template.Name)
	if template.ID == "" {
		slug := strings.ToLower(template.Name)
		slug = strings.Map(func(r rune) rune {
			switch {
			case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
				return r
			default:
				return '_'
			}
		}, slug)
		slug = strings.Trim(slug, "_")
		if slug == "" {
			slug = "custom"
		}
		template.ID = "role_" + slug + "_v" + strconv.Itoa(max(1, template.Version))
	}
	template.Identity = strings.TrimSpace(template.Identity)
	template.Norms = strings.TrimSpace(template.Norms)
	template.OutputFormat = strings.TrimSpace(template.OutputFormat)
	template.OutputSchema = strings.TrimSpace(template.OutputSchema)
	template.Output = normalizedRoleList(template.Output)
	template.Expects = normalizedRoleList(template.Expects)
	template.Requires = normalizedRoleList(template.Requires)
	template.Forbidden = normalizedRoleList(template.Forbidden)
	template.Limits = normalizedRoleList(template.Limits)
	if len(template.Output) != 0 && template.OutputFormat == "" {
		template.OutputFormat = "json"
	}
}

func normalizedRoleList(items []string) []string {
	var out []string
	for _, item := range items {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func (w *prefsWindow) templateSourceID() string {
	if w.templateSource != nil {
		return w.templateSource.ID
	}
	if w.templateDraft != nil {
		return w.templateDraft.ID
	}
	return ""
}

// removeRoleTemplate removes only the installed definition. Seats and plans
// keep their captured prompt and version; new plans stop offering the role.
func (w *prefsWindow) removeRoleTemplate(template settings.RoleTemplate) {
	templates := maps.Clone(w.m.s.RoleTemplates)
	if templates == nil {
		return
	}
	if _, ok := templates[template.ID]; !ok {
		return
	}
	delete(templates, template.ID)
	// Removing the current version must not silently resurrect an older one.
	// A family is either present at one current version or gone entirely.
	for id := range templates {
		if id != template.ID && roleTemplateFamilyOf(id) == roleTemplateFamilyOf(template.ID) {
			delete(templates, id)
		}
	}
	before := maps.Clone(w.m.s.RoleTemplates)
	if !w.applyRoleSetting("roleTemplates", templates) {
		return
	}
	w.undoable("remove-role-template:"+template.ID, locales.PrefsRoundtableTemplateRemoved(template.Name), func() {
		w.applyRoleSetting("roleTemplates", before)
	})
}

func (w *prefsWindow) roundtableRoleIdentity(c *ui.Context, preset agentRolePreset, role roundtable.Role) {
	role.Name = collaborationPreset(preset).name()
	p := w.pal
	botPortrait(c, p, preset.icon, portraitKeyForRole(role.ID), 24)
	ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
		ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
			ui.Text(c, role.Name).FontSize(12.5).TextColor(p.text).SingleLine().MinWidth(0)
			ui.Text(c, role.Phase).FontSize(9.5).TextColor(p.muted).Border(1, p.border).Radius(3).Padding(0, 4).Shrink(0)
			ui.Text(c, fmt.Sprintf("v%d", role.Version)).FontSize(9).TextColor(p.faint).Shrink(0)
		})
		ui.Text(c, roleTags(role)).FontSize(10.5).TextColor(p.muted).SingleLine().MinWidth(0)
		if role.Norms != "" {
			ui.Text(c, role.Norms).FontSize(10).TextColor(p.faint).MaxLines(1).SingleLine().MinWidth(0).Tooltip(role.Norms)
		}
	})
}

func roleTags(role roundtable.Role) string {
	tags := make([]string, 0, len(role.Capabilities))
	for _, capability := range role.Capabilities {
		tags = append(tags, roundtableCapabilityLabel(capability))
	}
	return strings.Join(tags, " · ") + " · " + roundtableStanceLabel(role.Stance)
}

func (w *prefsWindow) roundtableRoleActor(c *ui.Context, preset agentRolePreset, binding settings.AgentRoleOverride, providers []agentProvider, wide bool) {
	p := w.pal
	agents := w.roleAgentChoices(binding.Agent)
	label, available := roleAgentLabel(providers, binding.Agent)
	ink := p.muted
	switch {
	case binding.Agent == "":
		ink = p.faint
	case !available:
		ink = p.modifiedFg
	}
	chosen := locales.PrefsRoundtableRoleAuto()
	if binding.Agent == "" {
		chosen = locales.PrefsRoundtableRoleNeedsAgent()
	} else {
		for _, agent := range agents[1:] {
			if agent.id == binding.Agent {
				chosen = agent.name
				break
			}
		}
	}
	agentLabels := make([]string, 1, len(agents))
	agentLabels[0] = locales.PrefsRoundtableRoleAuto()
	for _, agent := range agents[1:] {
		agentLabels = append(agentLabels, agent.name)
	}
	if !available && binding.Agent != "" {
		agentLabels = append(agentLabels, chosen)
	}
	if !wide {
		ui.Text(c, locales.PrefsRoleAgent()).FontSize(13).TextColor(p.muted)
	}
	picker := w.settingsField(ui.Combobox(c.Key("agent:"+preset.id), &chosen, agentLabels)).Shrink(0)
	if wide {
		picker.Width(190)
	} else {
		picker.FillWidth()
	}
	picker.
		Label(locales.PrefsRoleAgent()).Tooltip(label)
	if w.botPage() {
		if wide {
			picker.Width(0).Grow(1).Basis(0).MinWidth(0).Height(34).FontSize(13)
		} else {
			picker.Height(34).FontSize(13)
		}
	} else if binding.Agent == "" {
		picker.BorderColor(p.modifiedFg)
	}
	if picker.Changed() {
		if index := slices.Index(agentLabels, chosen); index >= 0 {
			w.bindRoundtableRole(preset, agents[index].id)
		}
	}
	if binding.Agent != "" && !available {
		ui.Text(c, locales.AgentRoleUnavailable()).FontSize(10.5).TextColor(ink).SingleLine().Shrink(0).Tooltip(locales.AgentRoleUnavailable())
	}
	draft := w.roundtableRoleDraft(preset, binding)
	if binding.Model != "" && draft.model != binding.Model {
		draft.model = binding.Model
	}
	if model, changed := w.roundtableRoleModelPicker(c, preset.id, draft, binding, providers, wide); changed {
		w.saveRoundtableRoleModel(preset, binding, model)
	}
}

func (w *prefsWindow) roundtableRoleModelPicker(c *ui.Context, key string, draft *prefRoleDraft, binding settings.AgentRoleOverride, providers []agentProvider, wide bool) (string, bool) {
	provider := findChatProvider(binding.Agent, providers)
	choices := w.roundtableRoleModels(key, draft, provider)
	modelLabels := []string{locales.AgentDefaultModel()}
	modelChosen := modelLabels[0]
	if draft.model != "" {
		modelChosen = draft.model
	}
	for _, choice := range choices {
		label := choice.ID
		if choice.Name != "" && choice.Name != choice.ID {
			label = choice.Name + " · " + choice.ID
		}
		modelLabels = append(modelLabels, label)
		if choice.ID == draft.model {
			modelChosen = label
		}
	}
	if len(choices) == 0 {
		modelChosen = draft.model
		if modelChosen == "" {
			modelChosen = locales.AgentDefaultModel()
		}
		modelLabels = []string{modelChosen}
	}
	if w.botPage() && !wide {
		ui.Text(c, locales.AgentRoleModel()).FontSize(13).TextColor(w.pal.muted)
	}
	model := w.settingsField(ui.Combobox(c.Key("model:"+key), &modelChosen, modelLabels)).
		Label(locales.PrefsRoleModel()).Shrink(0)
	if wide {
		model.Grow(1).MinWidth(150)
	} else {
		model.Grow(1).MinWidth(0)
	}
	if w.botPage() {
		if wide {
			model.Grow(1).Basis(0).MinWidth(0).Height(34).FontSize(13)
		} else {
			model.FillWidth().Height(34).FontSize(13)
		}
	}
	if model.Changed() {
		next := ""
		if index := slices.Index(modelLabels, modelChosen); index > 0 && len(choices) != 0 {
			next = choices[index-1].ID
		}
		return next, true
	}
	return "", false
}

func (w *prefsWindow) roundtableRoleModels(key string, draft *prefRoleDraft, provider agentProvider) []acp.ModelChoice {
	if provider.config.Command == "" || provider.config.Disabled {
		return nil
	}
	if draft.models.provider != nil && draft.models.provider.id != provider.id {
		draft.models.clear()
	}
	if len(draft.models.choices) == 0 {
		draft.models.choices = w.liveRoleModels(provider)
	}
	return draft.models.choices
}

func (w *prefsWindow) roundtableRoleDraft(seat agentRolePreset, binding settings.AgentRoleOverride) *prefRoleDraft {
	if w.roleModels == nil {
		w.roleModels = map[string]*prefRoleDraft{}
	}
	draft := w.roleModels[seat.id]
	if draft == nil || draft.agent != binding.Agent {
		draft = &prefRoleDraft{agent: binding.Agent, model: binding.Model, preset: &seat}
		w.roleModels[seat.id] = draft
	}
	return draft
}

func (w *prefsWindow) saveRoundtableRoleModel(preset agentRolePreset, binding settings.AgentRoleOverride, model string) {
	if binding.Model == model {
		return
	}
	presets := maps.Clone(w.m.s.AgentRolePresets)
	if presets == nil {
		presets = map[string]settings.AgentRoleOverride{}
	}
	override := presets[preset.id]
	override.Agent, override.Model = binding.Agent, model
	presets[preset.id] = override
	w.applyRoleSetting("agentRolePresets", presets)
}

func roundtableCapabilityLabel(capability string) string {
	switch capability {
	case roundtable.CapDeploy:
		return locales.RoomDeploy()
	case roundtable.CapDiverge:
		return locales.PrefsRoundtableCapabilityDiverge()
	case roundtable.CapResearch:
		return locales.PrefsRoundtableCapabilityResearch()
	case roundtable.CapCritique:
		return locales.PrefsRoundtableCapabilityCritique()
	case roundtable.CapVerify:
		return locales.PrefsRoundtableCapabilityVerify()
	case roundtable.CapSynthesize:
		return locales.PrefsRoundtableCapabilitySynthesize()
	case roundtable.CapModerate:
		return locales.PrefsRoundtableCapabilityModerate()
	default:
		return capability
	}
}

func roundtableStanceLabel(stance string) string {
	switch stance {
	case roundtable.StanceNeutral:
		return locales.PrefsRoundtableStanceNeutral()
	case roundtable.StanceConservative:
		return locales.PrefsRoundtableStanceConservative()
	case roundtable.StanceContrarian:
		return locales.PrefsRoundtableStanceContrarian()
	case roundtable.StanceGuardrail:
		return locales.PrefsRoundtableStanceGuardrail()
	default:
		return stance
	}
}

func (w *prefsWindow) bindRoundtableRole(preset agentRolePreset, agent string) {
	presets := maps.Clone(w.m.s.AgentRolePresets)
	if presets == nil {
		presets = map[string]settings.AgentRoleOverride{}
	}
	before := maps.Clone(presets)
	override := presets[preset.id]
	override.Agent = agent
	override.Model = ""
	presets[preset.id] = override
	if !w.applyRoleSetting("agentRolePresets", presets) {
		return
	}
	name := agent
	for _, choice := range w.roleAgentChoices(agent) {
		if choice.id == agent {
			name = choice.name
			break
		}
	}
	w.undoable("roundtable-role:"+preset.id, locales.PrefsRoundtableRoleBound(preset.name(), name), func() {
		w.applyRoleSetting("agentRolePresets", before)
	})
}

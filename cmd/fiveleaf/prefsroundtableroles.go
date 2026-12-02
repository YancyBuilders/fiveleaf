package main

import (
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

// roundtableRolesControl lists the seats: each role template bound to one
// Agent and model. The template itself lives in the roundtable role catalog.
func (w *prefsWindow) roundtableRolesControl(c *ui.Context) {
	p := w.pal
	roles := newestRoundtableRoles(roundtable.RolesIncludingDrafts())
	providers := (&app{settings: w.m.s}).agentProviders()
	width, _ := c.Size()
	wide := width-prefsSidebarW >= 560
	ui.Column(c.Key("roundtable-roles")).FillWidth().Gap(7).Padding(0, 2, 0, 2).Children(func() {
		ui.Text(c, locales.PrefsRoundtableSeats()).FontSize(12.5).FontWeight(600).TextColor(p.text)
		ui.Text(c, locales.PrefsRoundtableSeatsHint()).FontSize(11.5).TextColor(p.muted).LineHeight(1.4)
		if w.templatesOpen {
			segment := ui.Segmented(c.Key("role-sections"), &w.seatsOpen, locales.PrefsRoundtableTemplates(), locales.PrefsRoundtableSeats()).FontSize(11)
			segment.FillWidth().MaxWidth(320)
			if w.seatsOpen == 0 {
				ui.Text(c, locales.PrefsRoundtableRolesOrder()).FontSize(11).TextColor(p.faint).Padding(0, 0, 0, 2)
				return
			}
			ui.Text(c, locales.PrefsRoundtableRolesOrder()).FontSize(11).TextColor(p.faint).Padding(0, 0, 0, 2)
		}
		if !w.templatesOpen {
			ui.Text(c, locales.PrefsRoundtableRolesOrder()).FontSize(11).TextColor(p.faint).Padding(0, 0, 0, 2)
		}
		for _, role := range roles {
			preset, ok := presetForRoundtableRole(role.ID)
			if !ok {
				w.unboundRoundtableRole(c, role, providers, wide)
				continue
			}
			w.boundRoundtableRole(c, preset, role, providers, wide)
		}
	})
}

func (w *prefsWindow) boundRoundtableRole(c *ui.Context, preset agentRolePreset, role roundtable.Role, providers []agentProvider, wide bool) {
	p := w.pal
	line := ui.Column(c.Key("role:"+role.ID)).FillWidth().MinWidth(0).Gap(4).Padding(5, 6).Radius(6)
	w.rowHover(line, false)
	line.Children(func() {
		head := ui.Row(c.Key("head")).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center)
		head.Children(func() {
			w.roundtableRoleIdentity(c, preset, role)
			binding := w.m.s.AgentRolePresets[preset.id]
			ui.Text(c, locales.PrefsRoundtableSeatVersion(strconv.Itoa(role.Version), strconv.Itoa(binding.Version))).
				FontSize(9.5).TextColor(p.faint).Shrink(0).Tooltip(role.ID)
			if binding.Version < role.Version {
				ui.Text(c, locales.PrefsRoundtableSeatStale(strconv.Itoa(binding.Version), strconv.Itoa(role.Version))).FontSize(9.5).TextColor(p.modifiedFg).Shrink(0)
			}
			if (binding.Version < role.Version || len(binding.VersionLog) != 0) && wide {
				seatVersions := actionButton(c.Key("seat-versions"), locales.PrefsRoundtableSeatVersions(), iconUndo).Shrink(0)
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
				seatVersions := actionButton(c.Key("seat-versions-compact"), locales.PrefsRoundtableSeatVersions(), iconUndo).Shrink(0)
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
			meetingDot(c, p, meetingSpeaker{Participant: roundtable.Participant{ID: role.ID, Name: role.Name}})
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
			picker := ui.Combobox(c.Key("agent:"+role.ID), &chosen, labels).FillWidth().FontSize(11).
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
	ui.Column(c.Key("roundtable-templates")).FillWidth().Gap(6).Padding(0, 2).Children(func() {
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
				if actionButton(c.Key("install-role-template"), locales.PrefsRoundtableTemplateInstall(), iconDownload).Disabled(w.agentConfigurationEditing() || w.agentIOBusy).Clicked() {
					w.importAgentConfiguration(roleTemplateFile)
				}
				if actionButton(c.Key("new-role-template"), locales.PrefsRoundtableTemplateNew(), iconPlus).Disabled(w.agentConfigurationEditing() || w.agentIOBusy).Clicked() {
					w.templateDraft = &settings.RoleTemplate{Version: 1, Status: "draft", Phase: "review", Modes: []string{"serial"}}
					w.templateSource = nil
				}
				if actionButton(c.Key("export-role-template"), locales.PrefsRoundtableTemplateExport(), iconPush).Disabled(w.agentConfigurationEditing() || w.agentIOBusy).Clicked() {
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
			if actionButton(c.Key("install-role-template"), locales.PrefsRoundtableTemplateInstall(), iconDownload).Disabled(w.agentConfigurationEditing() || w.agentIOBusy).Clicked() {
				w.importAgentConfiguration(roleTemplateFile)
			}
			if actionButton(c.Key("new-role-template"), locales.PrefsRoundtableTemplateNew(), iconPlus).Disabled(w.agentConfigurationEditing() || w.agentIOBusy).Clicked() {
				w.templateDraft = &settings.RoleTemplate{Version: 1, Status: "draft", Phase: "review", Modes: []string{"serial"}}
				w.templateSource = nil
			}
			if actionButton(c.Key("export-role-template"), locales.PrefsRoundtableTemplateExport(), iconPush).Disabled(w.agentConfigurationEditing() || w.agentIOBusy).Clicked() {
				w.exportAgentConfiguration(roleTemplateFile)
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
	ui.Column(c.Key("template:"+role.ID)).FillWidth().MinWidth(0).Gap(3).Padding(6, 7).Radius(6).
		Border(1, p.border).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, role.Name).FontSize(11.5).FontWeight(600).TextColor(p.text).SingleLine().MinWidth(0)
			ui.Text(c, fmt.Sprintf("v%d", role.Version)).FontSize(9.5).TextColor(p.faint).Shrink(0)
			if role.Status != "" {
				ui.Text(c, role.Status).FontSize(9.5).TextColor(p.muted).Border(1, p.border).Radius(3).Padding(0, 4).Shrink(0)
			}
			ui.Text(c, role.Phase).FontSize(9.5).TextColor(p.muted).Shrink(0)
		})
		ui.Text(c, role.ID).FontSize(9.5).TextColor(p.faint).SingleLine().Selectable()
		if len(role.Expects) != 0 {
			ui.Text(c, locales.PrefsRoundtableTemplateExpects(strings.Join(role.Expects, ", "))).FontSize(10).TextColor(p.muted).SingleLine()
		}
		if len(role.Forbidden) != 0 {
			ui.Text(c, locales.PrefsRoundtableTemplateForbidden(strings.Join(role.Forbidden, "；"))).FontSize(10).TextColor(p.muted).MaxLines(2)
		}
		if len(role.Output) != 0 {
			ui.Text(c, "JSON: "+strings.Join(role.Output, ", ")).FontSize(10).TextColor(p.muted).SingleLine()
		}
		if len(role.Requires) != 0 {
			ui.Text(c, locales.PrefsRoundtableTemplateRequiresValue(strings.Join(role.Requires, ", "))).FontSize(10).TextColor(p.muted).SingleLine()
		}
		if len(role.Examples) != 0 {
			ui.Text(c, locales.PrefsRoundtableTemplateExamplesCount(len(role.Examples))).FontSize(10).TextColor(p.muted).SingleLine()
		}
		if stat.Runs+stat.Retries+stat.Rejected+stat.Rewrites+stat.Violations != 0 {
			ui.Text(c, locales.PrefsRoundtableTemplateSignals(
				strconv.Itoa(stat.Runs), strconv.Itoa(stat.Retries), strconv.Itoa(stat.Rejected), strconv.Itoa(stat.Rewrites), strconv.Itoa(stat.Violations))).
				FontSize(10).TextColor(p.faint).SingleLine()
		}
		if installed.ID != "" {
			ui.Row(c).FillWidth().Gap(6).Children(func() {
				label := locales.PrefsRoleEdit() + ": " + role.Name + " · " + role.ID
				if edit := actionButton(c.Key("edit-template"), locales.PrefsRoleEdit(), iconPencil); edit.Label(label).Clicked() {
					draft := installed.Clone()
					w.templateDraft = &draft
					w.templateSource = &installed
				}
				if history := w.m.s.RoleTemplateHistoryFor(role.ID); len(history) > 1 {
					versions := actionButton(c.Key("template-history"), locales.PrefsRoundtableTemplateHistory(), iconUndo).Shrink(0)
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
				if button := actionButton(c.Key("remove-template"), locales.PrefsRoundtableTemplateRemove(), iconTrash); button.Label(remove).Clicked() {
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
		ui.Text(c, locales.PrefsRoundtableTemplateNew()).FontSize(12.5).FontWeight(600).TextColor(p.text)
		idText := ui.TextInput(c.Key("template-id"), &draft.ID).FillWidth().FontSize(11).Label("ID")
		if w.templateSource != nil {
			idText.Disabled(true)
		}
		ui.TextInput(c.Key("template-name"), &draft.Name).FillWidth().FontSize(11).Label(locales.PrefsRoleName())
		ui.Scroll(c.Key("template-fields")).Grow(1).MinHeight(180).Children(func() {
			ui.Column(c.Key("template-fields-body")).FillWidth().Gap(6).Children(func() {
				ui.TextArea(c.Key("template-identity"), &draft.Identity).FillWidth().Height(44).FontSize(11).Label(locales.PrefsRoundtableTemplateIdentity())
				ui.Row(c).FillWidth().Gap(6).AlignItems(ui.End).Children(func() {
					version := float64(draft.Version)
					if ui.Stepper(c, &version, 1, 1_000_000, 1).Label(locales.PrefsRoundtableTemplateVersion()).Changed() {
						draft.Version = int(version)
					}
					phase := draft.Phase
					phases := []string{roundtable.PhaseDraft, roundtable.PhaseAnalyze, roundtable.PhaseReview, roundtable.PhaseGate, roundtable.PhaseClose}
					if ui.Select(c.Key("template-phase"), &phase, phases).Label(locales.PrefsRoundtableTemplatePhase()).Changed() {
						draft.Phase = phase
					}
					status := draft.Status
					statuses := []string{roundtable.RoleDraft, roundtable.RoleActive, roundtable.RoleDeprecated, roundtable.RoleArchived}
					if ui.Select(c.Key("template-status"), &status, statuses).Label(locales.PrefsRoundtableTemplateStatus()).Changed() {
						draft.Status = status
					}
				})
				caps := strings.Join(draft.Capabilities, ", ")
				ui.TextInput(c.Key("template-caps"), &caps).FillWidth().FontSize(11).Label(locales.PrefsRoundtableTemplateCaps())
				draft.Capabilities = splitPlanKeys(caps)
				modes := strings.Join(draft.Modes, ", ")
				ui.TextInput(c.Key("template-modes"), &modes).FillWidth().FontSize(11).Label(locales.PrefsRoundtableTemplateModes())
				draft.Modes = splitPlanKeys(modes)
				ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Switch(c, &draft.MultiSeat).Label(locales.PrefsRoundtableTemplateMultiSeat())
					ui.Switch(c, &draft.ClosesTurn).Label(locales.PrefsRoundtableTemplateClosesTurn())
				})
				stance := draft.Stance
				stances := []string{roundtable.StanceNeutral, roundtable.StanceConservative, roundtable.StanceContrarian, roundtable.StanceGuardrail}
				if !slices.Contains(stances, stance) {
					stance = roundtable.StanceNeutral
				}
				ui.Row(c).FillWidth().Gap(6).Children(func() {
					if ui.Select(c.Key("template-stance"), &stance, stances).Label(locales.PrefsRoundtableStanceNeutral()).Changed() {
						draft.Stance = stance
					}
					choices := strings.Join(draft.StanceChoices, ", ")
					ui.TextInput(c.Key("template-stance-choices"), &choices).FillWidth().FontSize(11).Label(locales.PrefsRoundtableTemplateStanceChoices())
					draft.StanceChoices = splitPlanKeys(choices)
				})
				expects := strings.Join(draft.Expects, ", ")
				ui.TextInput(c.Key("template-expects"), &expects).FillWidth().FontSize(11).Label(locales.PrefsRoundtableTemplateInjectedInputs())
				draft.Expects = splitPlanKeys(expects)
				requires := strings.Join(draft.Requires, ", ")
				ui.TextInput(c.Key("template-requires"), &requires).FillWidth().FontSize(11).Label(locales.PrefsRoundtableTemplateRequires())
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
					if ui.Select(c.Key("template-output-format"), &format, []string{"json"}).Label(locales.PrefsRoundtableTemplateOutputFormat()).Changed() {
						draft.OutputFormat = format
					}
					output := strings.Join(draft.Output, ", ")
					ui.TextInput(c.Key("template-output"), &output).FillWidth().FontSize(11).Label(locales.PrefsRoundtableTemplateOutputFields())
					draft.Output = splitPlanKeys(output)
				})
				ui.TextArea(c.Key("template-output-schema"), &draft.OutputSchema).FillWidth().Height(56).FontSize(11).Label(locales.PrefsRoundtableTemplateOutputSchema())
				details := ui.Column(c.Key("template-contracts")).FillWidth().Gap(6)
				details.Children(func() {
					for index := range draft.Examples {
						example := &draft.Examples[index]
						ui.Row(c.Key(fmt.Sprintf("template-example-head-%d", index))).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, fmt.Sprintf("Example %d", index+1)).FontSize(10.5).TextColor(p.muted).Grow(1)
							if actionButton(c.Key(fmt.Sprintf("remove-example-%d", index)), locales.ButtonDelete(), iconTrash).Shrink(0).Clicked() {
								draft.Examples = slices.Delete(draft.Examples, index, index+1)
							}
						})
						ui.TextArea(c.Key(fmt.Sprintf("template-example-input-%d", index)), &example.Input).FillWidth().Height(40).FontSize(11).
							Label(locales.PrefsRoundtableTemplateExampleInput())
						ui.TextArea(c.Key(fmt.Sprintf("template-example-output-%d", index)), &example.Output).FillWidth().Height(40).FontSize(11).
							Label(locales.PrefsRoundtableTemplateExampleOutput())
					}
					if len(draft.Examples) < settings.MaxRoleExamples &&
						actionButton(c.Key("add-example"), locales.PrefsRoundtableTemplateExampleAdd(), iconPlus).Clicked() {
						draft.Examples = append(draft.Examples, settings.RoleExample{})
					}
					forbidden := strings.Join(draft.Forbidden, "\n")
					ui.TextArea(c.Key("template-forbidden"), &forbidden).FillWidth().Height(40).FontSize(11).Label(locales.PrefsRoundtableTemplateForbidden(""))
					draft.Forbidden = splitPlanLines(forbidden)
					limits := strings.Join(draft.Limits, "\n")
					ui.TextArea(c.Key("template-limits"), &limits).FillWidth().Height(36).FontSize(11).Label(locales.PrefsRoundtableTemplateLimits())
					draft.Limits = splitPlanLines(limits)
					ui.TextArea(c.Key("template-norms"), &draft.Norms).FillWidth().Height(56).FontSize(11).Label(locales.PrefsRolePrompt())
					ui.Text(c, locales.PrefsRoundtableTemplatePromptPreview()).FontSize(10.5).FontWeight(600).TextColor(p.muted)
					preview := roleTemplatePromptPreview(*draft)
					ui.Text(c, preview).FillWidth().MinWidth(0).FontSize(10).TextColor(p.faint).MaxLines(6).Tooltip(preview)
				})
			})
		})
		compactActionRow(c, ui.End).Children(func() {
			if actionButton(c.Key("cancel-template"), locales.ButtonCancel(), nil).Clicked() {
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
	if !w.applyRoleSetting("roleTemplates", templates) {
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
	p := w.pal
	meetingDot(c, p, meetingSpeaker{Participant: roundtable.Participant{ID: role.ID, Name: role.Name}})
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
	picker := ui.Combobox(c.Key("agent:"+preset.id), &chosen, agentLabels).FontSize(11).Shrink(0)
	if wide {
		picker.Width(190)
	} else {
		picker.Grow(1).MinWidth(0)
	}
	picker.
		Label(locales.PrefsRoleAgent()).Tooltip(label)
	if binding.Agent == "" {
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
	model := ui.Combobox(c.Key("model:"+key), &modelChosen, modelLabels).FontSize(11).
		Label(locales.PrefsRoleModel()).Shrink(0)
	if wide {
		model.Grow(1).MinWidth(150)
	} else {
		model.Grow(1).MinWidth(0)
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

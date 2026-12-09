package main

import (
	"cmp"
	"context"
	"encoding/json"
	"reflect"
	"slices"
	"time"

	"fiveleaf/internal/acp"
	"fiveleaf/internal/remote"
	"fiveleaf/internal/settings"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

type prefCopilotDraft struct {
	agent, model, err string
	original          settings.CopilotConfig
	models             prefCopilotModels
	focus              bool
}

type prefCopilotModels struct {
	provider *agentProvider
	choices  []acp.ModelChoice
	cancel   context.CancelFunc
	result   <-chan copilotModelResult
	err      string
	manual   bool
}

type copilotModelResult struct {
	choices []acp.ModelChoice
	err     error
}

func (models *prefCopilotModels) clear() {
	if models.cancel != nil {
		models.cancel()
	}
	*models = prefCopilotModels{}
}

func (w *prefsWindow) copilotControl(c *ui.Context) {
	current := w.m.s.Copilot
	if draft := w.copilotDraft; draft != nil {
		ui.Column(c.Key("copilot-form")).FillWidth().Gap(8).Children(func() {
			w.copilotModelFields(c, draft)
			if draft.err != "" {
				ui.Text(c, draft.err).FontSize(12).TextColor(w.pal.dangerFg)
			}
			compactActionRow(c, ui.End).Children(func() {
				if actionButton(c, locales.ButtonCancel(), nil).Clicked() {
					w.copilotDraft = nil
				}
				if w.primaryButton(c, "save", locales.ButtonSave(), false).Clicked() {
					selection := settings.CopilotConfig{Agent: draft.agent, Model: draft.model}
					provider := findChatProvider(selection.Agent, (&app{settings: w.m.s}).agentProviders())
					switch {
					case current != w.copilotDraft.original:
						draft.err = locales.PrefsAgentConflict()
					case provider.config.EffectiveProtocol() == "cli" && selection.Model != "" && !slices.ContainsFunc(provider.config.Args, func(arg string) bool { return arg == "{model}" }):
						draft.err = locales.CopilotCLIModel()
					default:
						raw, err := json.Marshal(selection)
						prefs := w.m.s.Prefs
						if err == nil {
							err = prefs.Set("copilot", raw)
						}
						if err != nil {
							draft.err = err.Error()
						} else {
							w.m.reload(prefs)
							w.m.s.Changed()
							w.copilotDraft = nil
						}
					}
				}
			})
		})
		return
	}
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		label := locales.PluginsOff()
		if current.Agent != "" {
			name, available := copilotAgentLabel((&app{settings: w.m.s}).agentProviders(), current.Agent)
			label = name + " · " + cmp.Or(current.Model, locales.AgentDefaultModel())
			if !available {
				label = locales.CopilotUnavailable(name) + " · " + cmp.Or(current.Model, locales.AgentDefaultModel())
			}
		}
		ui.Text(c, label).FontSize(12).SingleLine().Grow(1).MinWidth(0).TextColor(w.pal.text).Tooltip(label)
		if actionButton(c, locales.CopilotConfigure(), iconSettings).Disabled(w.agentConfigurationEditing() || w.agentIOBusy).Clicked() {
			w.copilotDraft = &prefCopilotDraft{agent: current.Agent, model: current.Model, original: current, focus: true}
		}
	})
}

func copilotAgentLabel(providers []agentProvider, id string) (string, bool) {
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

func (w *prefsWindow) copilotAgentChoices(selected string) []agentChoice {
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
	if selected != "" && !slices.ContainsFunc(choices, func(choice agentChoice) bool { return choice.id == selected }) {
		choices = append(choices, agentChoice{id: selected, name: selected})
	}
	return choices
}

func (w *prefsWindow) liveCopilotModels(provider agentProvider) []acp.ModelChoice {
	for _, window := range w.m.wins {
		for _, chat := range window.a.allAgentChats() {
			if chat != nil && chat.connected != nil && chat.connected.id == provider.id && len(chat.models) != 0 && reflect.DeepEqual(chat.connected.config, provider.config) {
				return chat.models
			}
		}
	}
	return nil
}

func (w *prefsWindow) loadCopilotModels(sv ui.Services, d *prefCopilotDraft, provider agentProvider) {
	d.models.clear()
	provider.config = cloneAgentServer(provider.config)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	result := make(chan copilotModelResult, 1)
	d.models.provider, d.models.cancel, d.models.result = &provider, cancel, result
	root := ""
	if len(w.m.wins) > 0 && !remote.Is(w.m.wins[0].a.root) {
		root = w.m.wins[0].a.root
	}
	go func() {
		defer cancel()
		choices, err := acp.DiscoverModels(ctx, agentACPConfig(provider), root)
		result <- copilotModelResult{choices, err}
		sv.Invalidate()
	}()
}

func (w *prefsWindow) copilotModelFields(c *ui.Context, d *prefCopilotDraft) {
	provider := findChatProvider(d.agent, (&app{settings: w.m.s}).agentProviders())
	models := &d.models
	if models.provider != nil && !reflect.DeepEqual(*models.provider, provider) {
		models.clear()
	}
	select {
	case result := <-models.result:
		models.choices, models.cancel, models.result = result.choices, nil, nil
		if result.err != nil {
			models.err = result.err.Error()
		} else if len(result.choices) == 0 {
			models.err = locales.PrefsRoleNoModels()
		}
	default:
	}
	choices := models.choices
	canLoad := provider.config.Command != "" && !provider.config.Disabled && provider.config.EffectiveProtocol() == "acp" && provider.config.Validate() == nil
	if canLoad && len(choices) == 0 {
		choices = w.liveCopilotModels(provider)
	}
	ui.Column(c.Key("agent")).Gap(4).Children(func() {
		ui.Text(c, locales.PrefsRoleAgent()).FontSize(11.5).TextColor(w.pal.muted)
		choices := w.copilotAgentChoices(d.agent)
		choices[0].name = locales.PluginsOff()
		labels, chosen := make([]string, len(choices)), locales.PluginsOff()
		for index, choice := range choices {
			labels[index] = choice.name
			if choice.id == d.agent {
				chosen = choice.name
			}
		}
		selectAgent := ui.Select(c.Key("input"), &chosen, labels).FillWidth().FontSize(12).Label(locales.PrefsRoleAgent())
		if d.focus {
			selectAgent.Focus().ScrollIntoView()
			d.focus = false
		}
		if selectAgent.Changed() {
			if index := slices.Index(labels, chosen); index >= 0 && choices[index].id != d.agent {
				d.models.clear()
				d.agent, d.model, d.err = choices[index].id, "", ""
			}
		}
		if _, available := copilotAgentLabel((&app{settings: w.m.s}).agentProviders(), d.agent); d.agent != "" && !available {
			ui.Text(c, locales.AgentRoleUnavailable()).FontSize(11).TextColor(w.pal.muted)
		}
	})
	ui.Column(c.Key("model:" + d.agent)).Gap(4).FillWidth().Children(func() {
		ui.Text(c, locales.AgentModel()).FontSize(11.5).TextColor(w.pal.muted)
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			if len(choices) == 0 || models.manual {
				ui.TextInput(c.Key("id"), &d.model).Label(locales.PrefsRoleModel()).Placeholder(locales.AgentDefaultModel()).Grow(1).MinWidth(0).FontSize(12).Disabled(d.agent == "")
				if len(choices) > 0 && w.iconButton(c, "choices", iconList, locales.AgentModel(), w.pal.accent, false) {
					models.manual = false
				}
			} else {
				labels := []string{locales.AgentDefaultModel()}
				chosen := labels[0]
				if d.model != "" {
					chosen = d.model
				}
				for _, choice := range choices {
					label := choice.ID
					if choice.Name != "" && choice.Name != choice.ID {
						label = choice.Name + " · " + choice.ID
					}
					labels = append(labels, label)
					if choice.ID == d.model {
						chosen = label
					}
				}
				labels = append(labels, locales.PrefsRoleManualModel())
				if ui.Combobox(c.Key("choices"), &chosen, labels).Label(locales.PrefsRoleModel()).Grow(1).MinWidth(0).FontSize(12).Changed() {
					switch index := slices.Index(labels, chosen); {
					case index == 0:
						d.model = ""
					case index == len(labels)-1:
						models.manual = true
					case index > 0:
						d.model = choices[index-1].ID
					}
				}
			}
			if canLoad && w.iconButton(c, "load", iconRefresh, locales.PrefsRoleLoadModels(), w.pal.accent, models.cancel != nil) {
				w.loadCopilotModels(c.Services(), d, provider)
			}
		})
		if models.cancel != nil {
			ui.Text(c, locales.Loading()).FontSize(11).TextColor(w.pal.muted)
		} else if models.err != "" {
			ui.Text(c, models.err).FontSize(11).TextColor(w.pal.muted).Selectable()
		}
	})
}

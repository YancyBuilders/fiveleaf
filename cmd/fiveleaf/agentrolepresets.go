package main

import (
	"strings"

	"fiveleaf/internal/roundtable"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

type agentRolePreset struct {
	id           string
	name, prompt func() string
	icon         *ui.SVG
}

// roundtableRoleID maps a built-in preset to the stable role used by a new
// serial playbook. An empty ID keeps a manual preset such as implement or
// document out of automatic selection.
func (preset agentRolePreset) roundtableRoleID() string {
	if legacy, ok := roundtable.LegacyRole(preset.id); ok {
		return legacy
	}
	return ""
}

func presetForRoundtableRole(id string) (agentRolePreset, bool) {
	if builtin, ok := roundtable.BuiltinRoleByID(id); ok {
		for _, preset := range agentRolePresets {
			if preset.id == builtin.Key {
				return preset, true
			}
		}
	}
	for _, presetID := range roundtable.PresetForRole(id) {
		for _, preset := range agentRolePresets {
			if preset.id == presetID {
				return preset, true
			}
		}
	}
	return agentRolePreset{}, false
}

var agentRolePresets = [...]agentRolePreset{
	{"explore", locales.AgentRoleExplorer, func() string { return builtinPrompt("explore") }, iconFileSearch},
	{"plan", locales.AgentRolePlanner, func() string { return builtinPrompt("plan") }, iconClipboardList},
	{"implement", locales.AgentRoleImplementer, func() string { return builtinPrompt("implement") }, iconBraces},
	{"test", locales.AgentRoleTester, func() string { return builtinPrompt("test") }, iconCircleCheck},
	{"review", locales.AgentRoleReviewer, func() string { return builtinPrompt("review") }, iconPullRequest},
	{"diagnose", locales.AgentRoleDiagnostician, locales.AgentRoleDiagnosticianPrompt, iconBug},
	{"document", locales.AgentRoleDocWriter, locales.AgentRoleDocWriterPrompt, iconFileText},
	{"requirements", locales.AgentRoleRequirementsAnalyst, locales.AgentRoleRequirementsAnalystPrompt, iconScrollText},
	{"interaction", locales.AgentRoleInteractionDesigner, locales.AgentRoleInteractionDesignerPrompt, iconColumns},
	{"compatibility", locales.AgentRoleCompatibilityMaintainer, locales.AgentRoleCompatibilityMaintainerPrompt, iconPlug},
	{"risk", locales.AgentRoleRiskGate, func() string { return builtinPrompt("risk") }, iconLock},
	{"close", locales.AgentRoleCloser, func() string { return builtinPrompt("close") }, iconCircleCheck},
	{"moderate", locales.AgentRoleRoundtableModerator, func() string { return builtinPrompt("moderate") }, iconMessageText},
}

func collaborationPreset(preset agentRolePreset) agentRolePreset {
	if builtin, ok := roundtable.BuiltinRoleByKey(preset.id); ok {
		preset.name = func() string { return builtin.RoomName }
		preset.prompt = func() string { return builtin.Prompt }
	}
	return preset
}

func (preset agentRolePreset) portraitKey() string {
	if builtin, ok := roundtable.BuiltinRoleByKey(preset.id); ok {
		return "preset:" + builtin.Key
	}
	return "preset:" + preset.id
}

func botPresetPrompt(preset agentRolePreset) string {
	if builtin, ok := roundtable.BuiltinRoleByKey(preset.id); ok {
		return builtin.Prompt
	}
	return preset.prompt()
}

func builtinPrompt(key string) string {
	builtin, ok := roundtable.BuiltinRoleByKey(key)
	if !ok {
		panic("missing built-in role: " + key)
	}
	return builtin.Prompt
}

func agentPresetProvider(providers []agentProvider, assigned, model string) agentProvider {
	if assigned != "" {
		return findChatProvider(assigned, providers)
	}
	var fallback agentProvider
	for _, provider := range providers {
		if provider.config.Disabled {
			continue
		}
		if provider.config.Validate() == nil && provider.presetModelCompatible(model) {
			return provider
		}
		if fallback.id == "" {
			fallback = provider
		}
	}
	return fallback
}

func portraitKeyForRole(id string) string {
	if builtin, ok := roundtable.BuiltinRoleByID(id); ok {
		return "preset:" + builtin.Key
	}
	return id
}

func portraitForSpeakerID(id string) (*ui.SVG, bool) {
	name := id
	if strings.HasPrefix(name, "roundtable:") {
		name = strings.TrimPrefix(name, "roundtable:")
	}
	name = strings.TrimPrefix(name, "preset:")
	if builtin, ok := roundtable.BuiltinRoleByKey(name); ok {
		return botPortraits[builtin.Key], true
	}
	if builtin, ok := roundtable.BuiltinRoleByID(name); ok {
		return botPortraits[builtin.Key], true
	}
	return nil, false
}

package main

import (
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
	{"explore", locales.AgentRoleExplorer, locales.AgentRoleExplorerPrompt, iconFileSearch},
	{"plan", locales.AgentRolePlanner, locales.AgentRolePlannerPrompt, iconClipboardList},
	{"implement", locales.AgentRoleImplementer, locales.AgentRoleImplementerPrompt, iconBraces},
	{"test", locales.AgentRoleTester, locales.AgentRoleTesterPrompt, iconCircleCheck},
	{"review", locales.AgentRoleReviewer, locales.AgentRoleReviewerPrompt, iconPullRequest},
	{"diagnose", locales.AgentRoleDiagnostician, locales.AgentRoleDiagnosticianPrompt, iconBug},
	{"document", locales.AgentRoleDocWriter, locales.AgentRoleDocWriterPrompt, iconFileText},
	{"requirements", locales.AgentRoleRequirementsAnalyst, locales.AgentRoleRequirementsAnalystPrompt, iconScrollText},
	{"interaction", locales.AgentRoleInteractionDesigner, locales.AgentRoleInteractionDesignerPrompt, iconColumns},
	{"compatibility", locales.AgentRoleCompatibilityMaintainer, locales.AgentRoleCompatibilityMaintainerPrompt, iconPlug},
	{"risk", locales.AgentRoleRiskGate, locales.AgentRoleRiskGatePrompt, iconLock},
	{"close", locales.AgentRoleCloser, locales.AgentRoleCloserPrompt, iconCircleCheck},
	{"moderate", locales.AgentRoleRoundtableModerator, locales.AgentRoleRoundtableModeratorPrompt, iconMessageText},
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

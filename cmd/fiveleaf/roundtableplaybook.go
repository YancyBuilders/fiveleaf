package main

import (
	"errors"
	"slices"

	"fiveleaf/internal/roundtable"
	"fiveleaf/locales"
)

// defaultPlaybookRoles keeps the template order when the meeting started from
// one, and otherwise follows the draft-to-close phase order. Manual invites
// remain the source of membership; only available stable roles can be steps.
func (a *app) defaultPlaybookRoles(members []roundtable.Participant) []string {
	var invited []string
	for _, member := range members {
		if id, ok := stringsCutRole(member.ID); ok && slices.ContainsFunc(roundtable.Roles(), func(role roundtable.Role) bool { return role.ID == id }) {
			if slices.Contains(invited, id) {
				continue
			}
			invited = append(invited, id)
		}
	}
	if len(invited) < 2 {
		return nil
	}
	slices.SortStableFunc(invited, func(left, right string) int {
		return roleOrder(left) - roleOrder(right)
	})
	if last, ok := roundtable.LookupRole(invited[len(invited)-1]); !ok || last.Phase != roundtable.PhaseClose {
		return nil
	}
	return invited
}

func stringsCutRole(id string) (string, bool) {
	const prefix = "roundtable:"
	if len(id) <= len(prefix) || id[:len(prefix)] != prefix {
		return "", false
	}
	return id[len(prefix):], true
}

func roleOrder(id string) int {
	role, _ := roundtable.LookupRole(id)
	for index, phase := range []string{
		roundtable.PhaseDraft, roundtable.PhaseAnalyze, roundtable.PhaseReview,
		roundtable.PhaseGate, roundtable.PhaseClose,
	} {
		if role.Phase == phase {
			if index == 2 && role.HasCapability(roundtable.CapVerify) {
				return index*10 + 1
			}
			return index*10 + 2
		}
	}
	return 100
}

func (w *roundtableWindow) playbookFor(members []roundtable.Participant) (*roundtable.Playbook, error) {
	var steps []roundtable.PlaybookStep
	for _, id := range w.playbook {
		if !slices.ContainsFunc(members, func(member roundtable.Participant) bool { return member.ID == "roundtable:"+id }) {
			continue
		}
		role, ok := roundtable.LookupRoleExact(id)
		if !ok {
			return nil, errPlaybookUnavailable(locales.AgentRoleUnavailable())
		}
		speaker := w.a.resolveSpeaker(roundtable.Participant{ID: "roundtable:" + id, Name: role.ID, Provider: participantProvider(members, "roundtable:"+id)}, w.a.agentProviders())
		if speaker.problem != "" {
			return nil, errPlaybookUnavailable(speaker.problem)
		}
		step := roundtable.PlaybookStep{RoleID: id, Phase: role.Phase, Version: role.Version,
			Prompt: speaker.role.Prompt, Assignment: "", Expects: slices.Clone(role.Expects),
			Requires: slices.Clone(role.Requires), Identity: role.Identity, Limits: slices.Clone(role.Limits),
			Forbidden: slices.Clone(role.Forbidden), MaxInput: role.MaxInput, Output: slices.Clone(role.Output),
			OutputFormat: role.OutputFormat, OutputSchema: role.OutputSchema, Examples: slices.Clone(role.Examples)}
		if presetID := presetIDForPlanOwner(id); presetID != "" {
			binding := w.a.settings.AgentRolePresets[presetID]
			step.Canary, step.CanaryPercent = binding.Version, binding.CanaryPercent
			if binding.CanaryPercent != 0 {
				step.CanaryPrompt = versionPrompt(binding, binding.Version)
			}
		}
		steps = append(steps, step)
	}
	if len(steps) == 0 {
		return nil, nil
	}
	return roundtable.SerialPlaybook(steps...), nil
}

func participantProvider(members []roundtable.Participant, id string) string {
	for _, member := range members {
		if member.ID == id {
			return member.Provider
		}
	}
	return ""
}

func errPlaybookUnavailable(text string) error {
	return errors.New(text)
}

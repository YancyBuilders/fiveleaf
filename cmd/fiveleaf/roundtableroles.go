package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"fiveleaf/internal/roundtable"
	"fiveleaf/internal/settings"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

type meetingSpeaker struct {
	roundtable.Participant
	provider agentProvider
	role     settings.AgentRole
	icon     *ui.SVG
	problem  string
	adapter  *speakerAdapter
}

const (
	inviteChair = iota
	inviteCustom
	inviteCore
	inviteSpecialists
	inviteDirect
)

func invitationSection(choice meetingSpeaker) int {
	switch {
	case choice.ID == roundtable.ModeratorID:
		return inviteChair
	case strings.HasPrefix(choice.ID, "agent:"):
		return inviteDirect
	case strings.HasPrefix(choice.ID, "preset:"), choice.ID == "roundtable:role_risk_gate_guardrail_v1":
		return inviteSpecialists
	case strings.HasPrefix(choice.ID, "roundtable:"):
		if _, ok := presetForRoundtableRole(strings.TrimPrefix(choice.ID, "roundtable:")); ok {
			return inviteCore
		}
	}
	return inviteCustom
}

func (a *app) meetingInvitations() []meetingSpeaker {
	providers := a.agentProviders()
	var choices []meetingSpeaker
	seen := map[string]bool{}
	add := func(id, name, provider string) {
		key := stableRoleForMember(id)
		if seen[key] {
			return
		}
		seen[key] = true
		choices = append(choices, a.resolveSpeaker(roundtable.Participant{ID: id, Name: name, Provider: provider}, providers))
	}
	for _, name := range a.agentRoleNames() {
		role := a.settings.AgentRoles[name]
		provider := role.Agent
		if role.FollowCurrentAgent {
			provider = agentPresetProvider(providers, "", role.Model).id
		}
		add("role:"+name, name, provider)
	}
	for _, preset := range agentRolePresets {
		if stable := preset.roundtableRoleID(); stable != "" {
			continue
		}
		binding := a.settings.AgentRolePresets[preset.id]
		provider := agentPresetProvider(providers, binding.Agent, binding.Model)
		add("preset:"+preset.id, preset.name(), provider.id)
	}
	for _, role := range currentRoundtableRoles() {
		preset, ok := presetForRoundtableRole(role.ID)
		if ok {
			binding := a.settings.AgentRolePresets[preset.id]
			provider := agentPresetProvider(providers, binding.Agent, binding.Model)
			add("roundtable:"+role.ID, collaborationPreset(preset).name(), provider.id)
		} else {
			// Installed templates have no built-in preset, but must still be
			// selectable so a new template can be bound to an Agent.
			binding := a.settings.AgentRolePresets[role.ID]
			provider := agentPresetProvider(providers, binding.Agent, binding.Model)
			add("roundtable:"+role.ID, role.Name, provider.id)
		}
	}
	for _, provider := range providers {
		add("agent:"+provider.id, provider.name, provider.id)
	}
	slices.SortStableFunc(choices, func(left, right meetingSpeaker) int {
		return invitationSection(left) - invitationSection(right)
	})
	return choices
}

// memberBinding snapshots one member with the same fields a new meeting
// records. It is shared by plan invites and the inspector so a late member
// does not open with a different prompt or model than the rest of the table.
func (a *app) memberBinding(ref roundtable.Participant, providers []agentProvider) roundtable.BindingSnapshot {
	speaker := a.resolveSpeaker(ref, providers)
	roleID := stableRoleForMember(ref.ID)
	if !roundtable.ValidRoleID(roleID) {
		roleID = ""
	}
	version := 0
	if roleID != "" {
		if role, ok := roundtable.LookupRoleExact(roleID); ok {
			version = role.Version
		}
	}
	bindingID := ref.Provider
	name := ref.Name
	if name == "" {
		name = speaker.Name
	}
	return roundtable.BindingSnapshot{
		MemberID: ref.ID, RoleID: roleID, RoleName: name,
		BindingID: bindingID, AgentID: ref.Provider, Model: speaker.role.Model,
		Prompt: speaker.role.Prompt, Version: version,
	}
}

// currentRoundtableRoles lists one row per template family. Historical
// versions remain addressable by ID for replay, but the catalog view should
// not present two active versions of the same template as separate roles.
func currentRoundtableRoles() []roundtable.Role {
	roles := roundtable.Roles()
	return newestRoundtableRoles(roles)
}

// newestRoundtableRoles keeps one row per template family. The catalog also
// holds historical versions for exact plan replay, but a new meeting or a
// settings list must not present both v1 and v2 as selectable roles.
func newestRoundtableRoles(roles []roundtable.Role) []roundtable.Role {
	newest := map[string]roundtable.Role{}
	for _, role := range roles {
		family := roleTemplateFamilyOf(role.ID)
		if current, ok := newest[family]; !ok || role.Version > current.Version {
			newest[family] = role
		}
	}
	return slices.DeleteFunc(roles, func(role roundtable.Role) bool {
		return newest[roleTemplateFamilyOf(role.ID)].ID != role.ID
	})
}

func roleTemplateFamilyOf(id string) string {
	if index := strings.LastIndex(id, "_v"); index > 0 {
		return id[:index]
	}
	return id
}

func (a *app) resolveSpeaker(ref roundtable.Participant, providers []agentProvider) meetingSpeaker {
	speaker := meetingSpeaker{Participant: ref, provider: findChatProvider(ref.Provider, providers), icon: iconComment}
	kind, name, _ := strings.Cut(ref.ID, ":")
	var err error
	switch kind {
	case "role":
		role, found := a.settings.AgentRoles[name]
		role = role.ForAgent(ref.Provider)
		if !found || role.Agent != ref.Provider {
			err = errors.New(locales.AgentRoleUnavailable())
		} else {
			speaker.role, err = role, role.Validate()
		}
	case "preset":
		index := slices.IndexFunc(agentRolePresets[:], func(preset agentRolePreset) bool { return preset.id == name })
		binding := a.settings.AgentRolePresets[name]
		if index < 0 || binding.Agent != "" && binding.Agent != ref.Provider {
			err = errors.New(locales.AgentRoleUnavailable())
		} else {
			preset := agentRolePresets[index]
			speaker.icon = preset.icon
			speaker.role = binding.Resolve(ref.Provider, botPresetPrompt(preset))
			err = binding.Validate()
		}
	case "roundtable":
		preset, ok := presetForRoundtableRole(name)
		if ok {
			speaker.icon = preset.icon
			speaker.role = roleForSeat(a.settings.AgentRolePresets[preset.id], ref.Provider, botPresetPrompt(preset))
			err = speaker.role.Validate()
			break
		}
		role, found := roundtable.LookupRole(name)
		if !found {
			err = errors.New(locales.AgentRoleUnavailable())
			break
		}
		speaker.role = roleForSeat(a.settings.AgentRolePresets[role.ID], ref.Provider, role.Norms)
		err = speaker.role.Validate()
	case "agent":
		if name != ref.Provider {
			err = errors.New(locales.AgentRoleUnavailable())
		}
	default:
		err = errors.New(locales.AgentRoleUnavailable())
	}
	speaker = a.finishSpeaker(speaker, err)
	return speaker
}

// finishSpeaker applies the provider checks shared by live presets and
// creation-time binding snapshots.
func (a *app) finishSpeaker(speaker meetingSpeaker, err error) meetingSpeaker {
	if err == nil && speaker.provider.id == "" {
		err = errors.New(locales.AgentRoleUnavailable())
	}
	if err == nil {
		switch {
		case speaker.provider.config.Command == "":
			err = errors.New(locales.AgentRoleUnavailable())
		case speaker.provider.config.Disabled:
			err = errors.New(locales.AgentDisabled())
		default:
			err = speaker.provider.config.Validate()
		}
	}
	if err == nil && speaker.provider.config.EffectiveProtocol() == "cli" {
		speaker.provider, err = agentRoleCLIProvider(speaker.provider, speaker.role.Model)
	}
	if err != nil {
		speaker.problem = err.Error()
	}
	if emptyRoleErr := (settings.AgentRole{}).Validate(); speaker.problem == emptyRoleErr.Error() {
		speaker.problem = locales.PrefsRoundtableRoleNeedsAgent()
	}
	return speaker
}

// resolveMeetingSpeaker prefers the binding recorded when the meeting was
// created. The live settings remain the fallback for old meetings that have
// no snapshot, but changing a seat later must not silently rewrite history.
func (a *app) resolveMeetingSpeaker(ref roundtable.Participant, binding *roundtable.BindingSnapshot, providers []agentProvider) meetingSpeaker {
	if binding == nil || binding.AgentID == "" {
		return a.resolveSpeaker(ref, providers)
	}
	snapshot := ref
	snapshot.Provider = binding.AgentID
	speaker := meetingSpeaker{Participant: snapshot, provider: findChatProvider(binding.AgentID, providers), icon: iconComment}
	role := settings.AgentRole{Agent: binding.AgentID, Model: binding.Model, Prompt: binding.Prompt, Thinking: binding.Thinking, ReadOnly: binding.ReadOnly}
	if current := a.resolveSpeaker(snapshot, providers); current.role.ReadOnly {
		role.ReadOnly = true
	}
	if role.Prompt == "" {
		role.Prompt = ref.Name
	}
	if kind, name, _ := strings.Cut(ref.ID, ":"); kind == "roundtable" {
		if current, ok := roundtable.LookupRoleExact(name); ok {
			if binding.RoleName != "" {
				speaker.Name = binding.RoleName
			} else {
				speaker.Name = current.Name
			}
			if binding.Prompt == "" {
				role.Prompt = current.Norms
			}
		}
	}
	speaker.role = role
	if err := role.Validate(); err != nil {
		speaker.problem = err.Error()
		return speaker
	}
	return a.finishSpeaker(speaker, nil)
}

// roleForSeat follows the Agent actually selected for the meeting. An empty
// override stays empty until the chair is assigned, which surfaces the normal
// "needs an Agent" state instead of an internal empty-Agent validation error.
func roleForSeat(binding settings.AgentRoleOverride, provider, prompt string) settings.AgentRole {
	return binding.Resolve(provider, prompt)
}

type speakerAdapter struct {
	backend        roundtable.Adapter
	header, roster string
}

func (speaker *speakerAdapter) Call(ctx context.Context, messages []roundtable.Message) (roundtable.Message, error) {
	header := speaker.header
	position := 0
	if roundtable.TaskID(ctx) != "" && len(messages) > 0 && messages[0].Role == "system" {
		position = 1
	} else {
		header += "\nInvited members: " + speaker.roster
	}
	return speaker.backend.Call(ctx, slices.Insert(slices.Clone(messages), position, roundtable.Message{Role: "system", Text: header}))
}

func (a *app) meetingMembers(meeting *agentMeeting, providers []agentProvider) []roundtable.Member {
	meeting.providers = cloneAgentProviders(providers)
	meeting.roles = maps.Clone(a.settings.AgentRoles)
	meeting.presets = maps.Clone(a.settings.AgentRolePresets)
	old := meeting.speakers
	meeting.speakers = make([]meetingSpeaker, 0, len(meeting.group.Members))
	var roster []string
	for _, ref := range meeting.group.Members {
		roster = append(roster, fmt.Sprintf("%q (@%s)", ref.Name, ref.ID))
	}
	group := strings.Join(roster, ", ")
	var members []roundtable.Member
	for index, ref := range meeting.group.Members {
		var snapshot *roundtable.BindingSnapshot
		if binding, ok := meeting.group.BindingFor(ref.ID); ok {
			snapshot = &binding
		}
		speaker := a.resolveMeetingSpeaker(ref, snapshot, meeting.providers)
		if speaker.problem == "" {
			if index < len(old) && old[index].adapter != nil && old[index].Participant == ref && old[index].role == speaker.role && reflect.DeepEqual(old[index].provider, speaker.provider) {
				speaker.adapter = old[index].adapter
			} else {
				header := fmt.Sprintf("Roundtable topic: %q\nYour role: %q (@%s). Follow the current assignment.\n%s", meeting.group.Topic, ref.Name, ref.ID, speaker.role.Prompt)
				speaker.adapter = &speakerAdapter{backend: a.adapterFor(speaker.provider, meeting, speaker.role), header: header, roster: group}
			}
		}
		meeting.speakers = append(meeting.speakers, speaker)
		bindingID := ""
		roleID := ""
		if snapshot != nil {
			bindingID, roleID = snapshot.BindingID, snapshot.RoleID
		}
		if bindingID == "" {
			bindingID = ref.Provider
		}
		if roleID == "" {
			roleID = stableRoleForMember(ref.ID)
			if !roundtable.ValidRoleID(roleID) {
				roleID = ""
			}
		}
		members = append(members, roundtable.Member{ID: ref.ID, Name: ref.Name, RoleID: roleID, BindingID: bindingID,
			Capabilities: slices.Clone(speaker.provider.config.Capabilities), Enabled: speaker.problem == "", Adapter: speaker.adapter})
	}
	return members
}

func (speaker meetingSpeaker) detail() string {
	if speaker.problem != "" {
		return speaker.problem
	}
	return meetingSpeakerModel(speaker)
}

func (m *agentMeeting) memberLabel(speaker meetingSpeaker) string {
	for _, other := range m.speakers {
		if other.ID != speaker.ID && strings.EqualFold(other.Name, speaker.Name) {
			return speaker.Name + " · @" + speaker.ID
		}
	}
	return speaker.Name
}

package main

import (
	"slices"
	"strings"

	"fiveleaf/internal/roundtable"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

type meetingTemplate struct {
	label, intent, brief, announcement func() string
	welcome                            func() string
	members                            []string
	playbook                           []string
}

var meetingTemplates = [...]meetingTemplate{
	{
		locales.RoundtableTemplateDesignReview, locales.RoundtableTemplateDesignReviewIntent, locales.RoundtableTemplateDesignReviewBrief, locales.RoundtableTemplateDesignReviewAnnouncement,
		locales.RoundtableTemplateDesignReviewWelcome,
		[]string{"roundtable:role_product_draft_neutral_v1", "roundtable:role_research_analyze_neutral_v1", "roundtable:role_engineering_review_contrarian_v1", "roundtable:role_risk_gate_guardrail_v1", "roundtable:role_writer_close_neutral_v1"},
		[]string{"role_product_draft_neutral_v1", "role_research_analyze_neutral_v1", "role_engineering_review_contrarian_v1", "role_risk_gate_guardrail_v1", "role_writer_close_neutral_v1"},
	},
	{
		locales.RoundtableTemplateDiagnosis, locales.RoundtableTemplateDiagnosisIntent, locales.RoundtableTemplateDiagnosisBrief, locales.RoundtableTemplateDiagnosisAnnouncement,
		locales.RoundtableTemplateDiagnosisWelcome,
		[]string{"roundtable:role_research_analyze_neutral_v1", "roundtable:role_engineering_review_contrarian_v1", "roundtable:role_qa_verify_conservative_v1", "roundtable:role_writer_close_neutral_v1"},
		[]string{"role_research_analyze_neutral_v1", "role_engineering_review_contrarian_v1", "role_qa_verify_conservative_v1", "role_writer_close_neutral_v1"},
	},
	{
		locales.RoundtableTemplateVerification, locales.RoundtableTemplateVerificationIntent, locales.RoundtableTemplateVerificationBrief, locales.RoundtableTemplateVerificationAnnouncement,
		locales.RoundtableTemplateVerificationWelcome,
		[]string{"roundtable:role_qa_verify_conservative_v1", "roundtable:role_engineering_review_contrarian_v1", "roundtable:role_writer_close_neutral_v1"},
		[]string{"role_qa_verify_conservative_v1", "role_engineering_review_contrarian_v1", "role_writer_close_neutral_v1"},
	},
}

func teamTemplate(name, brief func() string, presets ...string) meetingTemplate {
	team := meetingTemplate{label: name, intent: name, brief: brief, announcement: brief, welcome: name}
	for _, preset := range presets {
		id, ok := roundtable.LegacyRole(preset)
		if !ok {
			panic("unknown team role: " + preset)
		}
		member := "roundtable:" + id
		if !slices.Contains(team.members, member) {
			team.members = append(team.members, member)
		}
		team.playbook = append(team.playbook, id)
	}
	if presets[len(presets)-1] != "close" {
		team.playbook = nil
	}
	return team
}

var collaborationTeams = []meetingTemplate{
	teamTemplate(locales.TeamDev, locales.TeamDevBrief, "implement", "review", "test"),
	teamTemplate(locales.TeamDesign, locales.TeamDesignBrief, "plan", "explore", "close"),
	teamTemplate(locales.TeamDebug, locales.TeamDebugBrief, "explore", "implement", "test"),
	teamTemplate(locales.TeamReview, locales.TeamReviewBrief, "explore", "review", "risk"),
	teamTemplate(locales.TeamDelivery, locales.TeamDeliveryBrief, "plan", "implement", "review", "test", "close"),
}

func (w *roundtableWindow) templatePicker(c *ui.Context, choices []meetingSpeaker) {
	actionButton(c.Key("meeting-template"), locales.RoundtableTemplate(), iconClipboardList).Shrink(0).Menu(func(menu *ui.Menu) {
		for _, team := range collaborationTeams {
			if menu.Item(team.intent()).Chosen() {
				w.applyMeetingTemplate(team, choices)
			}
		}
		for _, template := range meetingTemplates {
			if menu.Item(template.intent()).Chosen() {
				w.applyMeetingTemplate(template, choices)
			}
		}
	})
}

// generatedAnnouncement describes the current roster and playbook so the user
// can publish group rules without writing them from scratch.
func (w *roundtableWindow) generatedAnnouncement() string {
	if len(w.playbook) == 0 {
		return ""
	}
	var phases []string
	var owners []string
	for _, id := range w.playbook {
		role, ok := roundtable.LookupRole(id)
		if !ok {
			continue
		}
		phases = append(phases, role.Phase)
		if preset, ok := presetForRoundtableRole(id); ok {
			role.Name = collaborationPreset(preset).name()
		}
		owners = append(owners, role.Phase+"："+role.Name)
	}
	if len(owners) == 0 {
		return ""
	}
	return locales.RoundtableAnnouncementGenerated(strings.Join(phases, " → "), strings.Join(owners, "；"))
}

func (w *roundtableWindow) applyMeetingTemplate(template meetingTemplate, choices []meetingSpeaker) {
	selected := make(map[string]roundtable.Participant, len(template.members))
	missing := false
	have := map[string]bool{}
	for _, id := range template.members {
		index := slices.IndexFunc(choices, func(choice meetingSpeaker) bool { return choice.ID == id })
		if index == -1 || choices[index].problem != "" {
			missing = true
			continue
		}
		key := stableRoleForMember(id)
		if have[key] {
			continue
		}
		have[key] = true
		selected[id] = choices[index].Participant
	}
	w.selected = selected
	clear(w.assignedAgents)
	w.err = ""
	if missing {
		w.err = locales.AgentRoleUnavailable()
		w.playbook = nil
	}
	if !missing {
		w.playbook = slices.Clone(template.playbook)
	}
	if missing {
		// Keep the template order for valid seats, but do not require a
		// missing role to be invited before the form can be repaired.
		w.playbook = slices.DeleteFunc(w.playbook, func(id string) bool {
			return !slices.ContainsFunc(choices, func(choice meetingSpeaker) bool {
				return choice.ID == "roundtable:"+id && choice.problem == ""
			})
		})
	}
	if strings.TrimSpace(w.announcement) == "" || w.announcement == w.templateAnnouncement {
		w.templateAnnouncement = template.announcement()
		w.announcement = w.templateAnnouncement
	}
	if strings.TrimSpace(w.topic) == "" || w.topic == w.templateBrief {
		w.templateBrief = template.brief()
		w.topic = w.templateBrief
	}
	if strings.TrimSpace(w.welcome) == "" || w.welcome == w.templateWelcome {
		w.templateWelcome = template.welcome()
		w.welcome = w.templateWelcome
	}
}

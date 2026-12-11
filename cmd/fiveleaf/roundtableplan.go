package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"fiveleaf/internal/roundtable"
	"fiveleaf/internal/settings"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

// planView shows the confirmed or draft plan. It is a view of saved state, not
// a second scheduler: executing it still goes through the roundtable room.
func (w *roundtableWindow) planView(c *ui.Context, snapshot roundtable.Snapshot) {
	p := w.pal
	plan := snapshot.Plan
	w.seatCanary = 0
	if plan != nil {
		for _, step := range plan.Steps {
			if step.CanaryPercent != 0 && step.Canary != 0 {
				w.seatCanary = step.Canary
				break
			}
		}
	}
	ui.Scroll(c.Key("plan-view")).FillWidth().Grow(1).MinHeight(0).Padding(14, 18, 22, 18).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(960).AlignSelf(ui.Center).Gap(10).Children(func() {
			if plan == nil {
				ui.Text(c, locales.RoundtablePlanEmpty()).FontSize(12.5).TextColor(p.muted)
				if w.planReply != "" {
					ui.Text(c, locales.RoundtablePlanChairReply()).FontSize(10.5).TextColor(p.muted)
					ui.Text(c, w.planReply).FontSize(11.5).TextColor(p.text).LineHeight(1.35).MaxLines(18).Selectable()
				}
				if !w.meeting.readOnly && !snapshot.Busy {
					if w.planDrafting {
						ui.Text(c, locales.RoundtablePlanDrafting()).FontSize(11.5).TextColor(p.muted)
					} else if ui.PrimaryButton(c, locales.RoundtablePlanAskChair()).Clicked() {
						w.askChairForPlan()
					}
					if actionButton(c.Key("draft-plan"), locales.RoundtablePlanDraftFromTemplate(), iconClipboardList).Clicked() {
						w.post(w.draftPlanFromMeeting)
					}
				}
				if w.err != "" {
					text, _ := agentVisibleText(w.err, 4096)
					ui.Text(c, text).FontSize(11.5).TextColor(p.dangerFg).Selectable()
				}
				return
			}
			head := ui.Row(c.Key("plan-head")).FillWidth().MinWidth(0).Gap(8).AlignItems(ui.Center)
			head.Children(func() {
				ui.Text(c, plan.Title).FontSize(14).FontWeight(600).TextColor(p.text).Grow(1).MinWidth(0)
				meetingChip(c, plan.Status, p.accent, p.accent.Alpha(0.09))
				meetingChip(c, locales.RoundtablePlanMode(planMode(plan)), p.muted, p.muted.Alpha(0.09))
			})
			if snapshot.Busy {
				ui.Text(c, locales.RoundtablePlanBusy()).FontSize(11.5).TextColor(p.muted)
			}
			if stale := roundtable.StaleSteps(*plan); len(stale) != 0 {
				ui.Text(c, locales.RoundtablePlanStale(len(stale))).FontSize(11.5).TextColor(p.modifiedFg)
				ui.Text(c, locales.RoundtablePlanStaleHint()).FontSize(10.5).TextColor(p.muted).LineHeight(1.35)
				if (plan.Status == roundtable.PlanDraft || plan.Status == roundtable.PlanFailed) && !w.meeting.readOnly && !snapshot.Busy {
					if actionButton(c.Key("refresh-versions"), locales.RoundtablePlanRefresh(), iconUndo).Clicked() {
						w.refreshPlanVersions()
					}
				}
			}
			if plan.Status == roundtable.PlanFailed || plan.Status == roundtable.PlanPaused {
				label := locales.RoundtablePlanFailedHint()
				if plan.Status == roundtable.PlanPaused {
					label = locales.RoundtablePlanPausedHint()
				}
				ui.Text(c, label).FontSize(11.5).TextColor(p.dangerFg).LineHeight(1.4)
				if plan.Quality != nil && !plan.Quality.Passed && len(plan.Quality.Errors) != 0 {
					ui.Text(c, locales.RoundtablePlanQualityErrors(strings.Join(plan.Quality.Errors, "；"))).
						FontSize(10.5).TextColor(p.muted).LineHeight(1.35)
				}
				if failed := failedPlanStep(*plan); failed != "" && !w.meeting.readOnly && !snapshot.Busy {
					if actionButton(c.Key("retry-failed-step"), locales.RoundtablePlanRetryFailed(), iconUndo).Clicked() {
						w.retryFailedStep(failed)
					}
				}
				if plan.Quality != nil && len(plan.Quality.Failures) != 0 && !w.meeting.readOnly && !snapshot.Busy {
					if actionButton(c.Key("reopen-quality-failures"), locales.RoundtablePlanRetryQualityFailures(), iconUndo).Clicked() {
						w.reopenQualityFailures()
					}
				}
				if plan.Quality != nil {
					board := roundtable.BuildBlackboard(snapshot)
					board.Conflicts = plan.Conflicts()
					if len(board.Conflicts) != 0 {
						w.planConflictEvidence(c, board)
					}
				}
				if w.seatCanary > 0 && !w.meeting.readOnly && !snapshot.Busy {
					if actionButton(c.Key("rollback-canary"), locales.RoundtablePlanRollbackCanary(strconv.Itoa(w.seatCanary)), iconUndo).Clicked() {
						w.rollbackCanarySeat()
					}
				}
				w.autoRollbackCanary(snapshot)
			}
			if plan.Review.Reviewer != "" {
				label := locales.RoundtableReviewPending(plan.Review.Reviewer)
				ink := p.muted
				if plan.Review.Text != "" {
					if plan.Review.Passed {
						label, ink = locales.RoundtableReviewPassed(plan.Review.Reviewer), p.addedFg
					} else {
						label, ink = locales.RoundtableReviewFailed(plan.Review.Reviewer), p.dangerFg
					}
				}
				ui.Text(c, label).FontSize(11).TextColor(ink).LineHeight(1.35)
				if plan.Review.Text != "" {
					ui.Text(c, plan.Review.Text).FillWidth().FontSize(10.5).TextColor(p.muted).MaxLines(3)
				}
				if len(plan.Review.Scores) != 0 {
					ui.Text(c, reviewScoreLine(plan.Review.Scores)).FontSize(10).TextColor(p.faint).SingleLine()
				}
			}
			if (plan.Status == roundtable.PlanDraft || plan.Status == roundtable.PlanFailed || plan.Status == roundtable.PlanPaused) && !w.meeting.readOnly && !snapshot.Busy {
				ui.Row(c).Gap(8).Children(func() {
					if plan.Status == roundtable.PlanFailed || plan.Status == roundtable.PlanPaused {
						if ui.PrimaryButton(c, locales.RoundtablePlanReopen()).Clicked() {
							w.post(w.reopenPlan)
						}
					} else if ui.PrimaryButton(c, locales.RoundtablePlanConfirm()).Clicked() {
						w.post(w.confirmPlan)
					}
					if plan.Status == roundtable.PlanDraft && !w.planDrafting && actionButton(c.Key("ask-chair-plan"), locales.RoundtablePlanAskChairAgain(), iconMessageText).Clicked() {
						w.askChairForPlan()
					}
					if actionButton(c.Key("edit-plan"), locales.RoundtablePlanEdit(), iconPencil).Clicked() {
						w.openPlanEditor(plan)
					}
					ui.Text(c, locales.RoundtablePlanConfirmHint()).FontSize(11.5).TextColor(p.muted).Grow(1).MinWidth(0)
				})
			}
			if plan.Source != "" {
				source := plan.Source
				if clipped, ok := agentVisibleText(source, 400); ok {
					source = clipped + "…"
				}
				ui.Text(c, locales.RoundtablePlanSource()).FontSize(10).TextColor(p.faint).SingleLine().Tooltip(source)
			}
			if w.planDraft != nil {
				w.planEditor(c, snapshot)
				return
			}
			for _, step := range plan.Steps {
				w.planStep(c, plan, step, snapshot)
			}
			if plan.Decision != "" {
				ui.Column(c.Key("plan-decision")).FillWidth().MinWidth(0).Gap(4).Padding(9, 10).Radius(7).
					Background(materialOf(c).insetColor(p.panel)).Border(1, p.border).Children(func() {
					ui.Text(c, locales.RoundtableBlackboardDecision()).FontSize(10.5).FontWeight(600).TextColor(p.muted)
					ui.Text(c, plan.Decision).FillWidth().FontSize(12.5).TextColor(p.text)
					if len(plan.DecisionOps) != 0 && len(plan.DecisionOps[len(plan.DecisionOps)-1].Evidence) != 0 {
						ui.Text(c, locales.RoundtablePlanDecisionEvidence(strings.Join(plan.DecisionOps[len(plan.DecisionOps)-1].Evidence, ", "))).
							FontSize(10).TextColor(p.faint).SingleLine()
					}
				})
			}
			if plan.Reflection != "" {
				ui.Column(c.Key("plan-reflection")).FillWidth().MinWidth(0).Gap(4).Padding(9, 10).Radius(7).
					Background(materialOf(c).insetColor(p.panel)).Border(1, p.border).Children(func() {
					ui.Text(c, locales.RoundtablePlanReflection()).FontSize(10.5).FontWeight(600).TextColor(p.muted)
					ui.Text(c, plan.Reflection).FillWidth().FontSize(11.5).TextColor(p.muted)
				})
			}
			if plan.Status != roundtable.PlanDraft && !w.meeting.readOnly && !snapshot.Busy {
				for _, suggestion := range roundtable.PlanReflectionSuggestions(*plan) {
					label := locales.RoundtablePlanSuggestion(roleDisplayName(suggestion.RoleID), strconv.Itoa(suggestion.Version), suggestion.Reason)
					if actionButton(c.Key("reflection-suggestion:"+suggestion.RoleID), label, iconPencil).Clicked() {
						w.openReflectionTemplate(suggestion)
					}
				}
			}
		})
	})
}

// autoRollbackCanary returns a canary seat to its stable version after the
// trial fails the plan. It never rolls back a normal seat or a passing plan.
func (w *roundtableWindow) autoRollbackCanary(snapshot roundtable.Snapshot) {
	if snapshot.Busy || snapshot.Plan == nil || (snapshot.Plan.Status != roundtable.PlanFailed && snapshot.Plan.Status != roundtable.PlanPaused) || w.autoRolledBack {
		return
	}
	failed := snapshot.Plan.Canary != 0 || slices.ContainsFunc(snapshot.Plan.Steps, func(step roundtable.PlanStep) bool {
		return step.CanaryPercent != 0 && step.CanaryStable != 0
	})
	if !failed {
		w.autoRolledBack = true
		return
	}
	w.autoRolledBack = true
	plan := roundtable.RollbackFailedCanaries(*snapshot.Plan)
	presets := maps.Clone(w.a.settings.AgentRolePresets)
	changed := false
	for _, step := range plan.Steps {
		id := presetIDForPlanOwner(step.Owner)
		if id == "" {
			continue
		}
		if binding := presets[id]; binding.CanaryPercent != 0 {
			presets[id] = settings.RollbackTrialVersion(binding)
			changed = true
		}
	}
	if !changed {
		return
	}
	raw, err := json.Marshal(presets)
	if err != nil {
		w.err = err.Error()
		return
	}
	prefs := w.a.settings.Prefs
	if err := prefs.Set("agentRolePresets", raw); err != nil {
		w.err = err.Error()
		return
	}
	w.a.settings.Prefs = prefs
	w.a.settings.AgentRolePresets = presets
	w.a.settings.Changed()
	w.seatCanary, w.templateCanary = 0, 0
	w.persistCanaryRollback(plan)
	w.a.invalidate()
}

// persistCanaryRollback updates the saved plan as well as the seat settings.
// Reopening the meeting must not resurrect a trial version that the failure
// path already retired.
func (w *roundtableWindow) persistCanaryRollback(plan roundtable.Plan) {
	meeting := w.meeting
	if meeting == nil || meeting.room == nil || plan.Status != roundtable.PlanDraft {
		return
	}
	current := meeting.room.Snapshot().Plan
	if current == nil || (current.Status != roundtable.PlanFailed && current.Status != roundtable.PlanPaused) {
		return
	}
	if _, err := meeting.room.SetPlan(plan); err != nil {
		w.err = err.Error()
	}
}

// openReflectionTemplate opens the target template as a new draft version.
// It never rewrites the prompt silently: the user still edits and saves.
func (w *roundtableWindow) openReflectionTemplate(suggestion roundtable.ReflectionSuggestion) {
	role, ok := roundtable.LookupRole(suggestion.RoleID)
	if !ok {
		w.err = locales.AgentRoleUnavailable()
		return
	}
	template, installed := w.a.settings.RoleTemplates[role.ID]
	if installed {
		draft := template.Clone()
		if desktop, ok := w.a.host.(*desktop); ok {
			desktop.m.showPrefs(settings.CatAgent, "roleTemplates", desktop)
			if prefs := desktop.m.prefs; prefs != nil {
				prefs.templatesOpen = true
				prefs.seatsOpen = 0
				prefs.templateSource = &template
				prefs.templateDraft = &draft
				prefs.invalidate()
			}
		} else {
			w.a.host.showSettings(settings.CatAgent, "roleTemplates")
		}
		return
	}
	w.err = locales.AgentRoleUnavailable()
}

func (w *roundtableWindow) rollbackCanarySeat() {
	meeting := w.meeting
	if meeting == nil || meeting.readOnly || w.seatCanary == 0 {
		return
	}
	presets := maps.Clone(w.a.settings.AgentRolePresets)
	changed := false
	plan := meeting.room.Snapshot().Plan
	if plan == nil {
		return
	}
	for _, step := range plan.Steps {
		id := presetIDForPlanOwner(step.Owner)
		if id == "" {
			continue
		}
		if binding := presets[id]; binding.CanaryPercent != 0 {
			presets[id] = settings.RollbackTrialVersion(binding)
			changed = true
		}
	}
	if !changed {
		return
	}
	raw, err := json.Marshal(presets)
	prefs := w.a.settings.Prefs
	if err == nil {
		err = prefs.Set("agentRolePresets", raw)
	}
	if err != nil {
		w.err = err.Error()
		return
	}
	w.a.settings.Prefs = prefs
	w.a.settings.AgentRolePresets = presets
	w.a.settings.Changed()
	w.seatCanary, w.templateCanary = 0, 0
	w.a.invalidate()
}

// askChairForPlan asks the moderator for an explicit JSON plan card. The
// answer is parsed and validated; malformed output stays an error instead of
// being turned into a silent fallback plan.
func (w *roundtableWindow) askChairForPlan() {
	meeting := w.meeting
	if meeting == nil || meeting.readOnly || w.planDrafting {
		return
	}
	speaker, ok := w.planChairSpeaker()
	if !ok || speaker.problem != "" {
		w.err = locales.RoundtableModeratorUnavailable()
		return
	}
	w.planDrafting, w.err = true, ""
	w.planReply = ""
	goal := strings.TrimSpace(w.draft)
	if goal == "" {
		goal = meeting.group.Topic
	}
	board := roundtable.BuildBlackboard(meeting.room.Snapshot())
	var roles []string
	for _, role := range currentRoundtableRoles() {
		seat := "unbound"
		for _, member := range meeting.speakers {
			if stableRoleForMember(member.ID) == role.ID {
				seat = fmt.Sprintf("%s (%s)", member.Name, member.detail())
				break
			}
		}
		roles = append(roles, fmt.Sprintf("- %s: phase=%s caps=%s expects=%s requires=%s output=%s",
			role.ID, role.Phase, strings.Join(role.Capabilities, ","), strings.Join(role.Expects, ","),
			strings.Join(role.Requires, ","), strings.Join(role.Output, ",")))
		roles[len(roles)-1] += "\n  seat=" + seat
	}
	prompt := fmt.Sprintf(`You are the roundtable moderator. Return one fenced JSON object and no other prose.

Schema:
{"title":"...","reviewer":"...","steps":[{"id":"step-1","title":"...","phase":"draft","capabilities":["diverge"],"task":"...","dependsOn":[],"deliverables":[{"id":"doc","path":"docs/plan.md","kind":"doc"}],"acceptance":[{"id":"check","check":"manual","text":"..."}]}]}

Rules:
- Prefer phase + capabilities over a role ID. The registry resolves the owner by tags.
- A step may set match=any to accept any one capability; the default is match=all.
- Allowed phase values: %s.
- Allowed capability values: %s.
- A role ID is only a fallback override; use one of: %s.
- requires lists inputs an upstream step must produce; do not name a role whose requirements cannot be met.
- Every step needs id, title, phase, task and at least one manual or command acceptance check.
- Dependencies name earlier step IDs and must not form a cycle.
- End with a phase: close step. Use at least one phase: review or verify capability before close.
- reviewer is optional but must be a verify-only role which does not own a step.
- Meeting board:
%s
- Available roles:
%s
- Goal: %s`, rolePhaseList(), roleCapabilityList(), roleOwnerList(),
		roundtable.BoardExcerpt(board, roundtable.PhaseGate, roundtable.ModeratorID, 8),
		strings.Join(roles, "\n"), boundedGoal(goal))
	adapter := speaker.adapter
	if adapter == nil {
		w.planDrafting = false
		w.err = locales.AgentRoleUnavailable()
		return
	}
	generation := w.viewGeneration
	timeout := max(90*time.Second, time.Duration(speaker.provider.config.ReplyTimeoutSeconds())*time.Second)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		message, err := adapter.Call(ctx, []roundtable.Message{{Role: "user", Text: prompt}})
		w.postWindow(func() {
			if w.closed || w.meeting != meeting || w.viewGeneration != generation {
				return
			}
			w.planDrafting = false
			if err != nil {
				w.err = err.Error()
				return
			}
			w.planReply = strings.TrimSpace(message.Text)
			proposal, err := roundtable.ParsePlanProposal(message.Text)
			if err != nil {
				w.err = err.Error()
				return
			}
			plan, err := roundtable.PlanFromProposal(proposal)
			if err != nil {
				w.err = err.Error()
				return
			}
			plan.Source = message.Text
			w.applySeatCanaries(&plan)
			plan.CanaryGroup = roundtable.CanaryGroupFor(w.a.root)
			w.changeMeeting(meetingMemoryChange, func(room *roundtable.Room) error {
				group, err := room.SetPlan(plan)
				if err == nil {
					meeting.group = group
				}
				return err
			}, func(meeting *agentMeeting, err error) {
				if err != nil && w.meeting == meeting {
					w.err = err.Error()
				}
			})
		})
	}()
}

// planChairSpeaker finds the moderator already invited to this meeting. It
// deliberately does not fall back to a different Agent when the chair is
// missing or unavailable.
func (w *roundtableWindow) planChairSpeaker() (meetingSpeaker, bool) {
	for _, member := range w.meeting.speakers {
		if member.ID == roundtable.ModeratorID {
			return member, member.problem == "" && member.adapter != nil
		}
	}
	return meetingSpeaker{}, false
}

func roleOwnerList() string {
	var ids []string
	for _, role := range currentRoundtableRoles() {
		ids = append(ids, role.ID)
	}
	return strings.Join(ids, ", ")
}

func rolePhaseList() string {
	return strings.Join([]string{
		roundtable.PhaseDraft, roundtable.PhaseAnalyze, roundtable.PhaseReview,
		roundtable.PhaseGate, roundtable.PhaseClose,
	}, ", ")
}

func roleCapabilityList() string {
	return strings.Join([]string{
		roundtable.CapDiverge, roundtable.CapResearch, roundtable.CapCritique,
		roundtable.CapVerify, roundtable.CapSynthesize, roundtable.CapModerate, roundtable.CapImplement,
	}, ", ")
}

func presetIDForPlanOwner(owner string) string {
	for _, preset := range agentRolePresets {
		if preset.roundtableRoleID() == owner {
			return preset.id
		}
	}
	return ""
}

// applySeatCanaries copies each seat's active trial version into the plan.
// It is shared by the chair card, the editor, and playbook drafts, so a trial
// cannot depend on which screen created the plan.
func (w *roundtableWindow) applySeatCanaries(plan *roundtable.Plan) {
	if plan == nil {
		return
	}
	for index := range plan.Steps {
		id := presetIDForPlanOwner(plan.Steps[index].Owner)
		if id == "" {
			continue
		}
		binding := w.a.settings.AgentRolePresets[id]
		plan.Steps[index].CanaryPercent = binding.CanaryPercent
		if binding.CanaryPercent == 0 {
			continue
		}
		stable := binding.Version
		if len(binding.VersionLog) != 0 {
			stable = binding.VersionLog[len(binding.VersionLog)-1].Version
		}
		if plan.CanaryStableVersion == 0 {
			plan.CanaryStableVersion = stable
		}
		if stablePrompt := versionPrompt(binding, stable); stablePrompt != "" {
			plan.Steps[index].Prompt = stablePrompt
		}
		if trialPrompt := versionPrompt(binding, binding.Version); trialPrompt != "" {
			plan.Steps[index].CanaryPrompt = trialPrompt
		}
		plan.Steps[index].OwnerVersion = stable
		plan.Steps[index].Canary = binding.Version
		plan.Steps[index].CanaryStable = stable
		w.templateCanary = binding.CanaryPercent
	}
}

func versionPrompt(binding settings.AgentRoleOverride, version int) string {
	for _, record := range binding.VersionLog {
		if record.Version == version && record.Prompt != nil {
			return *record.Prompt
		}
	}
	if binding.Version == version && binding.Prompt != nil {
		return *binding.Prompt
	}
	return ""
}

func boundedGoal(goal string) string {
	if len(goal) > 8<<10 {
		return goal[:8<<10]
	}
	return goal
}

func (w *roundtableWindow) draftPlanFromMeeting() {
	meeting := w.meeting
	if meeting == nil || meeting.group.Playbook == nil {
		return
	}
	plan := roundtable.DraftPlanFromPlaybook(meeting.group.Topic, *meeting.group.Playbook)
	plan.CanaryGroup = roundtable.CanaryGroupFor(w.a.root)
	w.applySeatCanaries(&plan)
	w.changeMeeting(meetingMemoryChange, func(room *roundtable.Room) error {
		group, err := room.SetPlan(plan)
		if err == nil {
			meeting.group = group
		}
		return err
	}, func(meeting *agentMeeting, err error) {
		if w.closed || w.meeting != meeting {
			return
		}
		if err != nil {
			w.err = err.Error()
		}
	})
}

func (w *roundtableWindow) planStep(c *ui.Context, plan *roundtable.Plan, step roundtable.PlanStep, snapshot roundtable.Snapshot) {
	p := w.pal
	result := planResult(plan, step.ID)
	active := ""
	if snapshot.ActiveTask.Task != nil {
		active = snapshot.ActiveTask.Task.PlanStep
	}
	status := roundtable.StepStatus(*plan, step.ID, active)
	ink := p.muted
	switch status {
	case roundtable.StepPassed:
		ink = p.addedFg
	case roundtable.StepFailed:
		ink = p.dangerFg
	case roundtable.StepRunning:
		ink = p.accent
	case roundtable.StepReady:
		ink = p.accent
	}
	ui.Column(c.Key("plan-step:"+step.ID)).FillWidth().MinWidth(0).Gap(4).Padding(9, 10).Radius(7).Border(1, p.border).Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			meetingChip(c, planStepStatusLabel(status), ink, ink.Alpha(0.09))
			ui.Text(c, step.Title).FontSize(12.5).FontWeight(600).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
			if step.Kind == roundtable.StepVerify {
				meetingChip(c, locales.RoundtablePlanVerifyStep(), p.muted, p.muted.Alpha(0.09))
			}
			if step.OwnerVersion > 0 {
				ui.Text(c, fmt.Sprintf("v%d", step.OwnerVersion)).FontSize(9.5).TextColor(p.faint).Shrink(0)
			}
			if weight := roundtable.StepWeight(step); weight < 1 {
				ui.Text(c, fmt.Sprintf("%.0f%%", weight*100)).FontSize(9.5).TextColor(p.faint).Shrink(0)
			}
			if step.Match != nil {
				tags := roleMatchTags(*step.Match)
				if tags != "" {
					ui.Text(c, tags).FontSize(9.5).TextColor(p.accent).SingleLine().Shrink(0).
						Tooltip(roleMatchQuery(*step.Match) + "\n" + roleMatchTooltip(*step.Match))
				}
			}
			ui.Text(c, step.Owner).FontSize(9.5).TextColor(p.muted).SingleLine().Shrink(0).Tooltip(step.Owner)
		})
		if step.Task != "" {
			ui.Text(c, step.Task).FillWidth().FontSize(12).TextColor(p.text).MaxLines(3)
		}
		if len(step.DependsOn) != 0 {
			ui.Text(c, locales.RoundtablePlanDepends(strings.Join(step.DependsOn, ", "))).FontSize(10.5).TextColor(p.muted)
		}
		for _, file := range step.Deliverables {
			ui.Text(c, locales.RoundtablePlanDeliverable(file.Path)).FontSize(10.5).TextColor(p.muted).SingleLine().Tooltip(file.Path)
		}
		for _, check := range step.Acceptance {
			ui.Text(c, locales.RoundtablePlanAcceptance(check.Text, check.Check)).FontSize(10.5).TextColor(p.muted).SingleLine()
		}
		if result != nil {
			for _, check := range result.Checks {
				ink := p.addedFg
				label := locales.RoundtablePlanCheckPassed()
				if !check.Passed {
					ink = p.dangerFg
					label = locales.RoundtablePlanCheckFailed()
				}
				ui.Row(c.Key("check:" + check.CheckID)).FillWidth().MinWidth(0).Gap(5).AlignItems(ui.Center).Children(func() {
					meetingChip(c, label, ink, ink.Alpha(0.09))
					ui.Text(c, check.Detail).FontSize(10.5).TextColor(p.muted).SingleLine().Grow(1).MinWidth(0).Tooltip(check.Detail)
				})
			}
		}
		if result != nil && result.Text != "" {
			ui.Text(c, result.Text).FillWidth().FontSize(12).TextColor(p.text).MaxLines(4)
		}
	})
}

func (w *roundtableWindow) planConflictEvidence(c *ui.Context, board roundtable.Blackboard) {
	p := w.pal
	ui.Column(c.Key("plan-conflicts")).FillWidth().MinWidth(0).Gap(4).Padding(9, 10).Radius(7).
		Background(p.modifiedFg.Alpha(0.06).Over(p.editor)).Border(1, p.border).Children(func() {
		ui.Text(c, locales.RoundtableBlackboardConflicts(len(board.Conflicts))).FontSize(10.5).FontWeight(600).TextColor(p.modifiedFg)
		for index, conflict := range board.Conflicts {
			ui.Row(c.Key(fmt.Sprintf("plan-conflict:%d", index))).FillWidth().MinWidth(0).Gap(6).AlignItems(ui.Center).Children(func() {
				meetingChip(c, conflictStatusLabel(conflict.Status), p.modifiedFg, p.modifiedFg.Alpha(0.10))
				ui.Text(c, conflict.Text).FillWidth().MinWidth(0).FontSize(11.5).TextColor(p.text).MaxLines(2)
			})
			for positionIndex, position := range conflict.Positions {
				evidence := position.Evidence
				if evidence == "" {
					evidence = locales.RoundtablePlanConflictMissingEvidence()
				}
				ui.Row(c.Key(fmt.Sprintf("plan-position:%d:%d", index, positionIndex))).FillWidth().MinWidth(0).Gap(6).Padding(0, 18).Children(func() {
					ui.Text(c, position.Instance).WidthPercent(30).MaxWidth(180).Shrink(0).FontSize(9.5).TextColor(p.faint).SingleLine().Tooltip(position.Instance)
					ui.Column(c).FillWidth().MinWidth(0).Children(func() {
						ui.Text(c, position.Claim).FillWidth().MinWidth(0).FontSize(11).TextColor(p.text)
						ui.Text(c, evidence).FillWidth().MinWidth(0).FontSize(10).TextColor(p.muted).MaxLines(2)
					})
				})
			}
		}
	})
}

func planResult(plan *roundtable.Plan, stepID string) *roundtable.PlanResult {
	for index := range plan.Results {
		if plan.Results[index].StepID == stepID {
			return &plan.Results[index]
		}
	}
	return nil
}

func planStepStatusLabel(status string) string {
	switch status {
	case roundtable.StepWaiting:
		return locales.RoundtablePlanStepStatusWaiting()
	case roundtable.StepReady:
		return locales.RoundtablePlanStepStatusReady()
	case roundtable.StepRunning:
		return locales.RoundtablePlanStepStatusRunning()
	case roundtable.StepPassed:
		return locales.RoundtablePlanStepStatusPassed()
	case roundtable.StepFailed:
		return locales.RoundtablePlanStepStatusFailed()
	}
	return status
}

func (w *roundtableWindow) openPlanEditor(plan *roundtable.Plan) {
	if plan == nil || w.meeting == nil || w.meeting.readOnly {
		return
	}
	copy := *plan
	copy.Steps = make([]roundtable.PlanStep, len(plan.Steps))
	for index, step := range plan.Steps {
		step.Deliverables = slices.Clone(step.Deliverables)
		step.Acceptance = slices.Clone(step.Acceptance)
		step.DependsOn = slices.Clone(step.DependsOn)
		copy.Steps[index] = step
	}
	w.planDraft = &copy
	w.planDraft.CanaryGroup = roundtable.CanaryGroupFor(w.a.root)
	w.inspector.planDepends = make([]string, len(copy.Steps))
	w.inspector.planDeliverables = make([]string, len(copy.Steps))
	w.inspector.planChecks = make([]string, len(copy.Steps))
	w.inspector.planCommands = make([]string, len(copy.Steps))
	w.inspector.planFiles = make([]string, len(copy.Steps))
	w.inspector.planChecksSeen = make([]string, len(copy.Steps))
	w.inspector.planCommandsSeen = make([]string, len(copy.Steps))
	w.inspector.planFilesSeen = make([]string, len(copy.Steps))
	for index, step := range copy.Steps {
		w.inspector.planDepends[index] = strings.Join(step.DependsOn, ", ")
		var files []string
		for _, file := range step.Deliverables {
			files = append(files, file.Path)
		}
		w.inspector.planDeliverables[index] = strings.Join(files, ", ")
		var checks, commands []string
		for _, check := range step.Acceptance {
			switch check.Check {
			case roundtable.CheckCommand:
				commands = append(commands, check.Command)
			case roundtable.CheckExists:
				// Shown in its own field so an exists check can bind a
				// deliverable without pretending to be free text.
			default:
				checks = append(checks, check.Text)
			}
		}
		var checkedFiles []string
		for _, check := range step.Acceptance {
			if check.Check == roundtable.CheckExists {
				for _, file := range step.Deliverables {
					if file.ID == check.Deliverable {
						checkedFiles = append(checkedFiles, file.Path)
					}
				}
			}
		}
		w.inspector.planChecks[index] = strings.Join(checks, "\n")
		w.inspector.planCommands[index] = strings.Join(commands, "\n")
		w.inspector.planFiles[index] = strings.Join(checkedFiles, ", ")
		w.inspector.planChecksSeen[index] = w.inspector.planChecks[index]
		w.inspector.planCommandsSeen[index] = w.inspector.planCommands[index]
		w.inspector.planFilesSeen[index] = w.inspector.planFiles[index]
	}
}

// addPlanStep appends a template role to the current draft, so a task can add
// a one-off viewpoint without installing a new role definition first.
func (w *roundtableWindow) addPlanStep(role roundtable.Role) {
	if w.planDraft == nil || len(w.planDraft.Steps) >= roundtable.MaxPlanSteps {
		return
	}
	if slices.ContainsFunc(w.planDraft.Steps, func(step roundtable.PlanStep) bool { return step.Owner == role.ID }) &&
		!role.CanFillSeat(2) {
		w.err = fmt.Sprintf("%s cannot fill another plan seat", role.Name)
		return
	}
	id := fmt.Sprintf("step-%d", len(w.planDraft.Steps)+1)
	for slices.ContainsFunc(w.planDraft.Steps, func(step roundtable.PlanStep) bool { return step.ID == id }) {
		id += "x"
	}
	step := roundtable.PlanStep{
		ID: id, Title: role.Name, Owner: role.ID, Instance: planStepInstance(w.planDraft, role.ID, id), OwnerVersion: role.Version,
		Task: role.Norms, Prompt: role.Norms, MaxFixRounds: 2,
		Kind: commandPlanStepKind(role.ID),
	}
	step.Acceptance = roundtable.DefaultAcceptanceFor(step)
	w.invitePlanRole(role.ID)
	w.planDraft.Steps = append(w.planDraft.Steps, step)
	w.inspector.planDepends = append(w.inspector.planDepends, "")
	w.inspector.planDeliverables = append(w.inspector.planDeliverables, "")
	w.inspector.planChecks = append(w.inspector.planChecks, "")
	w.inspector.planCommands = append(w.inspector.planCommands, "")
	w.inspector.planFiles = append(w.inspector.planFiles, "")
	w.inspector.planChecksSeen = append(w.inspector.planChecksSeen, "")
	w.inspector.planCommandsSeen = append(w.inspector.planCommandsSeen, "")
	w.inspector.planFilesSeen = append(w.inspector.planFilesSeen, "")
}

// addDynamicPlanStep turns a named Agent role into a one-off plan role. The
// prompt is snapshotted into the step so later edits to the named role do not
// rewrite this plan.
func (w *roundtableWindow) addDynamicPlanStep(name string) {
	role := w.a.settings.AgentRoles[name]
	if strings.TrimSpace(role.Prompt) == "" {
		return
	}
	phase := roundtable.PhaseReview
	if preset, ok := agentRolePresetsForName(name); ok {
		if roleID := preset.roundtableRoleID(); roleID != "" {
			if catalogRole, ok := roundtable.LookupRole(roleID); ok {
				phase = catalogRole.Phase
			}
		}
	}
	dynamic := roundtable.DynamicRole{
		ID:   "role_dynamic_" + dynamicRoleSlug(name) + "_v1",
		Name: name, Phase: phase, Norms: role.Prompt,
		Modes: []string{roundtable.ModeSerial}, Caps: []string{roundtable.CapCritique},
	}
	if w.planDraft == nil || len(w.planDraft.Steps) >= roundtable.MaxPlanSteps {
		return
	}
	id := fmt.Sprintf("step-%d", len(w.planDraft.Steps)+1)
	for slices.ContainsFunc(w.planDraft.Steps, func(step roundtable.PlanStep) bool { return step.ID == id }) {
		id += "x"
	}
	step := roundtable.PlanStep{
		ID: id, Title: name, Owner: dynamic.ID, Instance: planStepInstance(w.planDraft, dynamic.ID, id), OwnerVersion: 1,
		Task: dynamic.Norms, Prompt: dynamic.Norms, Dynamic: &dynamic, MaxFixRounds: 2,
	}
	w.planDraft.RememberDynamicRole(dynamic)
	step.Acceptance = roundtable.DefaultAcceptanceFor(step)
	w.invitePlanRoleName(name)
	w.planDraft.Steps = append(w.planDraft.Steps, step)
	w.inspector.planDepends = append(w.inspector.planDepends, "")
	w.inspector.planDeliverables = append(w.inspector.planDeliverables, "")
	w.inspector.planChecks = append(w.inspector.planChecks, "")
	w.inspector.planCommands = append(w.inspector.planCommands, "")
	w.inspector.planFiles = append(w.inspector.planFiles, "")
}

// dynamicRoleSlug keeps the dynamic role ID inside the stable role format, so
// arbitrary display names cannot create an unreadable or invalid owner.
func dynamicRoleSlug(name string) string {
	var slug strings.Builder
	for _, char := range strings.ToLower(name) {
		switch {
		case char >= 'a' && char <= 'z', char >= '0' && char <= '9':
			slug.WriteRune(char)
		case slug.Len() == 0:
			slug.WriteByte('r')
		default:
			slug.WriteByte('_')
		}
	}
	value := strings.Trim(slug.String(), "_")
	if value == "" || value[0] < 'a' || value[0] > 'z' {
		value = "r" + value
	}
	if len(value) > 40 {
		value = value[:40]
	}
	return value
}

func (w *roundtableWindow) invitePlanRole(roleID string) {
	w.invitePlanParticipant("roundtable:" + roleID)
}

func (w *roundtableWindow) invitePlanRoleName(name string) {
	w.invitePlanParticipant("role:" + name)
}

// invitePlanParticipant adds a role to the meeting and the live room together,
// so a plan can run immediately after a role is added in the plan editor.
func (w *roundtableWindow) invitePlanParticipant(id string) {
	if w.meeting == nil || slices.ContainsFunc(w.meeting.group.Members, func(member roundtable.Participant) bool { return member.ID == id }) {
		return
	}
	speaker, ok := invitationForRole(w.a.meetingInvitations(), id)
	if !ok || speaker.problem != "" {
		return
	}
	w.changeMeeting(meetingMemoryChange, func(room *roundtable.Room) error {
		group, err := room.InviteWithBinding(speaker.Participant, w.a.memberBinding(speaker.Participant, w.a.agentProviders()))
		if err == nil {
			w.meeting.group = group
			room.SetMembers(w.a.meetingMembers(w.meeting, w.a.agentProviders()))
		}
		return err
	}, func(meeting *agentMeeting, err error) {
		if err != nil && w.meeting == meeting {
			w.err = err.Error()
		}
	})
}

func agentRolePresetsForName(name string) (agentRolePreset, bool) {
	for _, preset := range agentRolePresets {
		if preset.name() == name {
			return preset, true
		}
	}
	return agentRolePreset{}, false
}

func invitationForRole(choices []meetingSpeaker, id string) (meetingSpeaker, bool) {
	for _, choice := range choices {
		if choice.ID == id {
			return choice, true
		}
	}
	return meetingSpeaker{}, false
}

func commandPlanStepKind(roleID string) string {
	role, ok := roundtable.LookupRole(roleID)
	if ok && role.HasCapability(roundtable.CapVerify) && !role.HasCapability(roundtable.CapImplement) {
		return roundtable.StepVerify
	}
	return ""
}

// planStepInstance names the seat a repeated owner occupies. The first owner
// stays #s1; later uses of the same template get #s2, #s3 and so on.
func planStepInstance(plan *roundtable.Plan, owner, stepID string) string {
	seat := 1
	if plan != nil {
		for _, step := range plan.Steps {
			if step.ID == stepID {
				continue
			}
			if step.Owner == owner {
				seat++
			}
		}
	}
	return roundtable.InstanceName(owner, 1, seat)
}

func (w *roundtableWindow) planEditor(c *ui.Context, snapshot roundtable.Snapshot) {
	p := w.pal
	plan := w.planDraft
	ui.Column(c.Key("plan-editor")).FillWidth().MinWidth(0).Gap(8).Padding(9, 10).Radius(8).Border(1, p.border).
		Background(materialOf(c).insetColor(p.panel)).Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.RoundtablePlanEdit()).FontSize(12.5).FontWeight(600).TextColor(p.text).Grow(1)
			if actionButton(c.Key("cancel-plan-edit"), locales.ButtonCancel(), nil).Clicked() {
				w.planDraft = nil
			}
			if ui.PrimaryButton(c, locales.ButtonSave()).Clicked() {
				w.post(w.savePlanDraft)
			}
		})
		for index := range plan.Steps {
			step := &plan.Steps[index]
			ui.Column(c.Key("edit-step:"+step.ID)).FillWidth().MinWidth(0).Gap(4).Padding(6, 0).Children(func() {
				ui.Text(c, step.ID).FontSize(9.5).TextColor(p.muted)
				ui.TextInput(c.Key("title"), &step.Title).FillWidth().FontSize(12).Label(locales.RoundtablePlanStepTitle())
				ui.TextArea(c.Key("task"), &step.Task).FillWidth().Height(56).FontSize(12).Label(locales.RoundtablePlanStepTask())
				verify := step.Kind == roundtable.StepVerify
				ui.Switch(c, &verify).Label(locales.RoundtablePlanVerifyStep())
				if verify {
					step.Kind = roundtable.StepVerify
				} else {
					step.Kind = ""
				}
				if index < len(w.inspector.planDepends) {
					ui.TextInput(c.Key("depends"), &w.inspector.planDepends[index]).FillWidth().FontSize(11).
						Label(locales.RoundtablePlanDepends(""))
					step.DependsOn = splitPlanKeys(w.inspector.planDepends[index])
				}
				if index < len(w.inspector.planDeliverables) {
					ui.TextInput(c.Key("deliverables"), &w.inspector.planDeliverables[index]).FillWidth().FontSize(11).
						Label(locales.RoundtablePlanDeliverables())
					before := slices.Clone(step.Deliverables)
					step.Deliverables = applyPlanDeliverables(step.Deliverables, w.inspector.planDeliverables[index])
					for checkIndex := range step.Acceptance {
						check := &step.Acceptance[checkIndex]
						if check.Check != roundtable.CheckExists {
							continue
						}
						for _, file := range before {
							if file.ID == check.Deliverable && !slices.ContainsFunc(step.Deliverables, func(next roundtable.Deliverable) bool { return next.ID == file.ID }) {
								check.Deliverable = ""
							}
						}
					}
				}
				if index < len(w.inspector.planChecks) {
					ui.TextArea(c.Key("checks"), &w.inspector.planChecks[index]).FillWidth().Height(48).FontSize(11).
						Label(locales.RoundtablePlanChecks())
				}
				if index < len(w.inspector.planCommands) {
					ui.TextArea(c.Key("commands"), &w.inspector.planCommands[index]).FillWidth().Height(48).FontSize(11).
						Label(locales.RoundtablePlanCommands())
				}
				if index < len(w.inspector.planFiles) {
					ui.TextInput(c.Key("file-checks"), &w.inspector.planFiles[index]).FillWidth().FontSize(11).
						Label(locales.RoundtablePlanFileChecks())
				}
				// Only rebuild acceptance when the editor text actually changed.
				// Rebuilding every frame would drop checks that the editor does
				// not show, such as a template's structured output contract.
				manual := w.inspector.planChecks[index]
				commands := w.inspector.planCommands[index]
				if w.inspector.planChecksSeen[index] != manual || w.inspector.planCommandsSeen[index] != commands {
					step.Acceptance = mergedPlanChecks(*step, manual, commands)
					w.inspector.planChecksSeen[index], w.inspector.planCommandsSeen[index] = manual, commands
				}
				if w.inspector.planFilesSeen[index] != w.inspector.planFiles[index] {
					step.Acceptance = slices.DeleteFunc(step.Acceptance, func(check roundtable.Acceptance) bool { return check.Check == roundtable.CheckExists })
					step.Acceptance = append(step.Acceptance, mergeFileChecks(*step, w.inspector.planFiles[index])...)
					w.inspector.planFilesSeen[index] = w.inspector.planFiles[index]
				}
				rounds := float64(step.MaxFixRounds)
				if ui.Stepper(c, &rounds, 0, roundtable.MaxFixRounds, 1).Label(locales.RoundtablePlanFixRounds()).Changed() {
					step.MaxFixRounds = int(rounds)
				}
				weight := roundtable.StepWeight(*step) * 100
				if ui.Stepper(c, &weight, 10, 100, 10).Label(locales.RoundtablePlanWeight()).Changed() {
					step.Weight = weight / 100
				}
			})
		}
		ui.Row(c.Key("add-plan-step")).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.RoundtablePlanAddStep()).FontSize(11.5).TextColor(p.text).Grow(1).MinWidth(0)
			actionButton(c.Key("add-plan-step-button"), locales.RoundtablePlanAddStep(), iconPlus).Menu(func(menu *ui.Menu) {
				for _, role := range currentRoundtableRoles() {
					role := role
					if menu.Item(role.Name).Chosen() {
						w.addPlanStep(role)
					}
				}
				for _, name := range w.a.agentRoleNames() {
					name := name
					if menu.Item(locales.RoundtablePlanDynamicRole(name)).Chosen() {
						w.addDynamicPlanStep(name)
					}
				}
			})
		})
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.RoundtablePlanParallel()).FontSize(11.5).TextColor(p.text).Grow(1).MinWidth(0)
			if ui.Switch(c, &plan.Parallel).Label(locales.RoundtablePlanParallel()).Changed() && plan.Parallel {
				plan.Debate = false
			}
		})
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.RoundtablePlanDebate()).FontSize(11.5).TextColor(p.text).Grow(1).MinWidth(0)
			if ui.Switch(c, &plan.Debate).Label(locales.RoundtablePlanDebate()).Changed() && plan.Debate {
				plan.Parallel = false
			}
		})
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			label := locales.RoundtablePlanNoReviewer()
			if plan.Reviewer != "" {
				label = locales.RoundtablePlanReviewer(roleDisplayName(plan.Reviewer))
			}
			picker := actionButton(c.Key("plan-reviewer"), label, iconCircleCheck)
			picker.Shrink(0)
			picker.Menu(func(menu *ui.Menu) {
				if menu.Item(locales.RoundtablePlanNoReviewer()).Checked(plan.Reviewer == "").Chosen() {
					plan.Reviewer = ""
					plan.Steps = slices.DeleteFunc(plan.Steps, func(step roundtable.PlanStep) bool {
						return step.Dynamic != nil && step.Kind == roundtable.StepVerify
					})
				}
				for _, role := range currentRoundtableRoles() {
					if !role.HasCapability(roundtable.CapVerify) || role.HasCapability(roundtable.CapImplement) {
						continue
					}
					if menu.Item(role.Name).Checked(plan.Reviewer == role.ID).Chosen() {
						plan.Steps = slices.DeleteFunc(plan.Steps, func(step roundtable.PlanStep) bool {
							return step.Dynamic != nil && step.Kind == roundtable.StepVerify
						})
						plan.Reviewer = role.ID
						w.invitePlanRole(role.ID)
					}
				}
				for _, name := range w.a.agentRoleNames() {
					dynamic := w.dynamicReviewer(name)
					if dynamic == nil || !roundtable.ValidRoleID(dynamic.ID) {
						continue
					}
					if menu.Item(locales.RoundtablePlanDynamicRole(name)).Checked(plan.Reviewer == dynamic.ID).Chosen() {
						setDynamicReviewer(plan, dynamic)
						w.invitePlanRoleName(name)
					}
				}
			})
			ui.Text(c, locales.RoundtablePlanReviewerHint()).FontSize(10.5).TextColor(p.muted).Grow(1).MinWidth(0)
		})
		if w.templateCanary > 0 {
			ui.Text(c, locales.RoundtablePlanCanary(strconv.Itoa(w.templateCanary))).FontSize(10.5).TextColor(p.faint)
		}
		if w.err != "" {
			ui.Text(c, w.err).FontSize(11.5).TextColor(p.dangerFg).Selectable()
		}
	})
}

// dynamicReviewer builds a review-only viewpoint for a named Agent role. The
// role must carry a prompt; its plan snapshot keeps that prompt unchanged.
func (w *roundtableWindow) dynamicReviewer(name string) *roundtable.DynamicRole {
	role, ok := w.a.settings.AgentRoles[name]
	if !ok || strings.TrimSpace(role.Prompt) == "" || role.FollowCurrentAgent {
		return nil
	}
	return &roundtable.DynamicRole{
		ID: "role_dynamic_" + dynamicRoleSlug(name) + "_v1", Name: name,
		Phase: roundtable.PhaseGate, Norms: role.Prompt,
		Modes: []string{roundtable.ModeSerial}, Caps: []string{roundtable.CapVerify},
	}
}

// setDynamicReviewer replaces a previous one-off reviewer with this one and
// keeps exactly one verification step for the review gate.
func setDynamicReviewer(plan *roundtable.Plan, dynamic *roundtable.DynamicRole) {
	previous := plan.Reviewer
	if previous != "" && previous != dynamic.ID {
		plan.Steps = slices.DeleteFunc(plan.Steps, func(step roundtable.PlanStep) bool {
			return step.Owner == previous && step.Dynamic != nil
		})
	}
	plan.Steps = slices.DeleteFunc(plan.Steps, func(step roundtable.PlanStep) bool {
		return step.Dynamic != nil && step.Kind == roundtable.StepVerify && step.Owner != dynamic.ID
	})
	plan.Reviewer = dynamic.ID
	plan.RememberDynamicRole(*dynamic)
	if slices.ContainsFunc(plan.Steps, func(step roundtable.PlanStep) bool {
		return step.Owner == dynamic.ID && step.Kind == roundtable.StepVerify
	}) {
		return
	}
	plan.Steps = append(plan.Steps, roundtable.PlanStep{
		ID: "review-" + strconv.Itoa(len(plan.Steps)+1), Title: dynamic.Name + " · 审核",
		Owner: dynamic.ID, Instance: planStepInstance(plan, dynamic.ID, "review-"+strconv.Itoa(len(plan.Steps)+1)), OwnerVersion: 1, Task: "独立审核全计划证据", Prompt: dynamic.Norms,
		Dynamic: dynamic, Kind: roundtable.StepVerify,
		Acceptance: roundtable.DefaultAcceptanceFor(roundtable.PlanStep{
			Owner: dynamic.ID, Task: "独立审核全计划证据", Kind: roundtable.StepVerify, Dynamic: dynamic,
		}),
	})
}

func roleDisplayName(id string) string {
	if role, ok := roundtable.LookupRole(id); ok {
		return role.Name
	}
	return id
}

func roleMatchTags(match roundtable.RoleMatch) string {
	var tags []string
	if match.Match == roundtable.MatchAny {
		tags = append(tags, "match:any")
	}
	if match.Phase != "" {
		tags = append(tags, "phase:"+match.Phase)
	}
	for _, capability := range match.Capabilities {
		tags = append(tags, "cap:"+capability)
	}
	if match.Mode != "" {
		tags = append(tags, "mode:"+match.Mode)
	}
	if match.Stance != "" {
		tags = append(tags, "stance:"+match.Stance)
	}
	return strings.Join(tags, " ")
}

func roleMatchTooltip(match roundtable.RoleMatch) string {
	if len(match.Candidates) == 0 {
		return match.Owner
	}
	return strings.Join(match.Candidates, " → ")
}

// roleMatchQuery is the exact closed-tag query saved with a plan step.
func roleMatchQuery(match roundtable.RoleMatch) string {
	var values []string
	if match.Match == roundtable.MatchAny {
		values = append(values, "match=any")
	}
	if match.Phase != "" {
		values = append(values, "phase="+match.Phase)
	}
	if len(match.Capabilities) != 0 {
		values = append(values, "cap="+strings.Join(match.Capabilities, "+"))
	}
	if match.Mode != "" {
		values = append(values, "mode="+match.Mode)
	}
	if match.Stance != "" {
		values = append(values, "stance="+match.Stance)
	}
	return strings.Join(values, " ")
}

func reviewScoreLine(scores map[string]float64) string {
	return fmt.Sprintf("completeness %.0f / evidence %.0f / executability %.0f",
		reviewScore(scores, "completeness", "完整", "完整性"),
		reviewScore(scores, "evidence", "证据"),
		reviewScore(scores, "executability", "可执行", "可执行性"))
}

func failedPlanStep(plan roundtable.Plan) string {
	if plan.Quality != nil {
		for _, failure := range plan.Quality.Failures {
			if failure.StepID != "" {
				return failure.StepID
			}
		}
	}
	for _, step := range plan.Steps {
		if result := planResult(&plan, step.ID); result != nil && result.Status == roundtable.StepFailed {
			return step.ID
		}
	}
	return ""
}

// retryFailedStep reopens one failed step, leaving passed steps and their
// evidence in place. The user can then start the plan again.
func (w *roundtableWindow) retryFailedStep(stepID string) {
	if w.meeting == nil || w.meeting.changing != nil {
		return
	}
	w.changeMeeting(meetingMemoryChange, func(room *roundtable.Room) error {
		snapshot := room.Snapshot()
		if snapshot.Plan == nil {
			return roundtable.ErrPlan
		}
		reopened := roundtable.RetryStepOnce(*snapshot.Plan, stepID)
		reopened = roundtable.RollbackCanaryStep(reopened, stepID)
		group, err := room.SetPlan(reopened)
		if err == nil {
			w.meeting.group = group
		}
		return err
	}, func(meeting *agentMeeting, err error) {
		if w.closed || w.meeting != meeting {
			return
		}
		if err != nil {
			w.err = err.Error()
		}
	})
}

// reopenQualityFailures reopens only the steps named by the failed quality
// gate. It does not touch passed steps or their evidence.
func (w *roundtableWindow) reopenQualityFailures() {
	if w.meeting == nil || w.meeting.changing != nil {
		return
	}
	w.changeMeeting(meetingMemoryChange, func(room *roundtable.Room) error {
		snapshot := room.Snapshot()
		if snapshot.Plan == nil {
			return roundtable.ErrPlan
		}
		reopened := roundtable.ReopenQualityFailures(*snapshot.Plan)
		group, err := room.SetPlan(reopened)
		if err == nil {
			w.meeting.group = group
		}
		return err
	}, func(meeting *agentMeeting, err error) {
		if w.closed || w.meeting != meeting {
			return
		}
		if err != nil {
			w.err = err.Error()
		}
	})
}

func reviewScore(scores map[string]float64, keys ...string) float64 {
	for _, key := range keys {
		if score, ok := scores[key]; ok {
			return score
		}
	}
	return 0
}

func planMode(plan *roundtable.Plan) string {
	if plan.Parallel {
		return locales.RoundtablePlanModeParallel()
	}
	if plan.Debate {
		return locales.RoundtablePlanModeDebate()
	}
	return locales.RoundtablePlanModeSerial()
}

func splitPlanKeys(text string) []string {
	var values []string
	for _, value := range strings.Split(text, ",") {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			values = append(values, trimmed)
		}
	}
	return values
}

// applyPlanDeliverables keeps stable IDs for unchanged paths so existing
// acceptance checks keep pointing at the same deliverable.
func applyPlanDeliverables(existing []roundtable.Deliverable, text string) []roundtable.Deliverable {
	paths := splitPlanKeys(text)
	result := make([]roundtable.Deliverable, 0, len(paths))
	for index, path := range paths {
		id := fmt.Sprintf("file-%d", index+1)
		for _, file := range existing {
			if strings.TrimSpace(file.Path) == path {
				id = file.ID
				break
			}
		}
		result = append(result, roundtable.Deliverable{ID: id, Path: path, Kind: deliverableKind(path)})
	}
	return result
}

func deliverableKind(path string) string {
	switch {
	case strings.HasSuffix(path, ".md") || strings.HasSuffix(path, ".txt"):
		return "doc"
	case strings.HasSuffix(path, ".png") || strings.HasSuffix(path, ".jpg") || strings.HasSuffix(path, ".jpeg") || strings.HasSuffix(path, ".webp"):
		return "image"
	default:
		return "code"
	}
}

// mergedPlanChecks rebuilds the acceptance list from the editor's manual and
// command sections. Existing command checks keep their IDs when unchanged.
func mergedPlanChecks(step roundtable.PlanStep, manual, commands string) []roundtable.Acceptance {
	var result []roundtable.Acceptance
	for index, text := range splitPlanLines(manual) {
		result = append(result, roundtable.Acceptance{ID: fmt.Sprintf("manual-%d", index+1), Check: roundtable.CheckManual, Text: text})
	}
	for index, command := range splitPlanLines(commands) {
		id := fmt.Sprintf("command-%d", index+1)
		for _, existing := range step.Acceptance {
			if existing.Check == roundtable.CheckCommand && existing.Command == command {
				id = existing.ID
				break
			}
		}
		result = append(result, roundtable.Acceptance{ID: id, Check: roundtable.CheckCommand, Command: command})
	}
	if len(result) == 0 {
		result = roundtable.DefaultAcceptanceFor(roundtable.PlanStep{})
	}
	return result
}

// mergeFileChecks rebuilds file-existence checks from the editor's paths.
// Each path must name one of the step's deliverables, so the plan can never
// check a file it does not require the owner to produce.
func mergeFileChecks(step roundtable.PlanStep, paths string) []roundtable.Acceptance {
	var result []roundtable.Acceptance
	for index, path := range splitPlanKeys(paths) {
		for _, file := range step.Deliverables {
			if file.Path == path {
				result = append(result, roundtable.Acceptance{
					ID: fmt.Sprintf("exists-%d", index+1), Check: roundtable.CheckExists,
					Deliverable: file.ID, Text: path,
				})
				break
			}
		}
	}
	return result
}

func splitPlanLines(text string) []string {
	var values []string
	for _, line := range strings.Split(text, "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			values = append(values, trimmed)
		}
	}
	return values
}

// splitPlanExamples keeps each example as one block, using a line with three
// dashes as the delimiter so multi-line input/output samples stay together.
func splitPlanExamples(text string) []string {
	var values []string
	for _, block := range strings.Split(text, "\n---\n") {
		if trimmed := strings.TrimSpace(block); trimmed != "" {
			values = append(values, trimmed)
		}
	}
	return values
}

func (w *roundtableWindow) savePlanDraft() {
	plan := w.planDraft
	if plan == nil || w.meeting == nil {
		return
	}
	if plan.CanaryGroup == "" {
		plan.CanaryGroup = roundtable.CanaryGroupFor(w.a.root)
	}
	w.applySeatCanaries(plan)
	w.changeMeeting(meetingMemoryChange, func(room *roundtable.Room) error {
		_, err := room.SetPlan(*plan)
		return err
	}, func(meeting *agentMeeting, err error) {
		if w.closed || w.meeting != meeting {
			return
		}
		if err != nil {
			w.err = err.Error()
			return
		}
		w.planDraft = nil
	})
}

func (w *roundtableWindow) confirmPlan() {
	if w.meeting == nil || w.meeting.changing != nil {
		return
	}
	w.changeMeeting(meetingMemoryChange, func(room *roundtable.Room) error {
		_, err := room.ConfirmPlan()
		if err == nil {
			_, err = room.StartConfirmedPlan()
		}
		return err
	}, func(meeting *agentMeeting, err error) {
		if w.closed || w.meeting != meeting {
			return
		}
		if err != nil {
			w.err = err.Error()
			return
		}
	})
}

func (w *roundtableWindow) reopenPlan() {
	if w.meeting == nil || w.meeting.changing != nil {
		return
	}
	w.changeMeeting(meetingMemoryChange, func(room *roundtable.Room) error {
		group, err := room.ReopenFailedPlan()
		if err == nil {
			w.meeting.group = group
		}
		return err
	}, func(meeting *agentMeeting, err error) {
		if w.closed || w.meeting != meeting {
			return
		}
		if err != nil {
			w.err = err.Error()
		}
	})
}

func (w *roundtableWindow) refreshPlanVersions() {
	if w.meeting == nil || w.meeting.changing != nil {
		return
	}
	w.changeMeeting(meetingMemoryChange, func(room *roundtable.Room) error {
		group, err := room.SetPlan(roundtable.RefreshVersions(*w.meeting.room.Snapshot().Plan))
		if err == nil {
			w.meeting.group = group
			if w.planDraft != nil && group.Plan != nil {
				w.openPlanEditor(group.Plan)
			}
		}
		return err
	}, func(meeting *agentMeeting, err error) {
		if w.closed || w.meeting != meeting {
			return
		}
		if err != nil {
			w.err = err.Error()
		}
	})
}

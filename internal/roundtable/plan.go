package roundtable

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"fiveleaf/internal/settings"
)

const (
	PlanDraft     = "draft"
	PlanConfirmed = "confirmed"
	PlanRunning   = "running"
	PlanPaused    = "paused"
	PlanDone      = "done"
	PlanFailed    = "failed"

	StepWaiting = "waiting"
	StepReady   = "ready"
	StepRunning = "running"
	StepPassed  = "passed"
	StepFailed  = "failed"

	StepVerify = "verify"

	CheckExists  = "exists"
	CheckManual  = "manual"
	CheckCommand = "command"

	MaxPlanSteps = 12
	MaxStepFiles = 10
	MaxChecks    = 20
	MaxFixRounds = 2

	reviewAssignment = "Review the whole plan using the evidence below. Start with `pass:` or `fail:`, " +
		"then score `completeness: 0-5`, `evidence: 0-5` and `executability: 0-5`. " +
		"A score below 3 or any vague reply fails the review."
)

var (
	ErrPlan        = errors.New("invalid roundtable plan")
	ErrPlanRunning = errors.New("the plan is already running")
)

var planKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

type Deliverable struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	Kind string `json:"kind,omitempty"`
}

type Acceptance struct {
	ID          string `json:"id"`
	Check       string `json:"check"`
	Deliverable string `json:"deliverable,omitempty"`
	Text        string `json:"text,omitempty"`
	Command     string `json:"command,omitempty"`
}

// PlanStep is one unit of delegated work. The owner is the role ID (the same
// stable ID used by the playbook); dependencies name other step IDs.
type PlanStep struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Owner string `json:"owner"`
	// Instance names one seat of a multi-seat owner. It is the third identity
	// layer: role, binding, then the meeting instance that ran it.
	Instance     string `json:"instance,omitempty"`
	OwnerVersion int    `json:"ownerVersion,omitempty"`
	// Match records the closed tag query that selected Owner. It is empty for
	// plans that named the owner directly.
	Match        *RoleMatch    `json:"match,omitempty"`
	Task         string        `json:"task"`
	Prompt       string        `json:"prompt,omitempty"`
	Kind         string        `json:"kind,omitempty"`
	DependsOn    []string      `json:"dependsOn,omitempty"`
	Deliverables []Deliverable `json:"deliverables,omitempty"`
	Acceptance   []Acceptance  `json:"acceptance,omitempty"`
	MaxFixRounds int           `json:"maxFixRounds,omitempty"`
	Fixes        int           `json:"fixes,omitempty"`
	Weight       float64       `json:"weight,omitempty"`
	Dynamic      *DynamicRole  `json:"dynamic,omitempty"`
	// Canary is the trial template version. OwnerVersion stays the stable
	// version, and CanaryPercent controls how many new plans switch to it.
	Canary        int `json:"canary,omitempty"`
	CanaryPercent int `json:"canaryPercent,omitempty"`
	// CanaryStable is the previous version to return to after a failed trial.
	CanaryStable int `json:"canaryStable,omitempty"`
	// CanaryPrompt is the trial version's prompt snapshot. Prompt remains
	// the stable snapshot so a rollback needs no second lookup.
	CanaryPrompt string `json:"canaryPrompt,omitempty"`
	// StanceStrength is the instance-level argument intensity. It changes
	// phrasing, not the evidence standard.
	StanceStrength string `json:"stanceStrength,omitempty"`
}

// RoleMatch is the auditable role lookup behind one plan step. Candidates
// stay in catalog order so a later replay can explain why the owner won.
type RoleMatch struct {
	Match        string   `json:"match,omitempty"`
	Phase        string   `json:"phase,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
	Mode         string   `json:"mode,omitempty"`
	Stance       string   `json:"stance,omitempty"`
	Candidates   []string `json:"candidates,omitempty"`
	Owner        string   `json:"owner"`
}

// Clone keeps the trace independent from the proposal that produced it.
func (match *RoleMatch) Clone() *RoleMatch {
	if match == nil {
		return nil
	}
	copy := *match
	copy.Capabilities = slices.Clone(match.Capabilities)
	copy.Candidates = slices.Clone(match.Candidates)
	return &copy
}

// QualityGate is the rule gate result for a completed plan. It is kept on the
// plan so reopening a meeting can explain why a plan was rejected.
type QualityGate struct {
	Passed   bool             `json:"passed"`
	Reason   string           `json:"reason,omitempty"`
	Errors   []string         `json:"errors,omitempty"`
	Failures []QualityFailure `json:"failures,omitempty"`
}

// QualityFailures returns the structured failures of the current gate, or nil
// when the plan has not run the gate.
func (plan Plan) QualityFailures() []QualityFailure {
	if plan.Quality == nil {
		return nil
	}
	return plan.Quality.Failures
}

// Conflicts returns the last conflict snapshot the rule gate evaluated.
func (plan Plan) Conflicts() []BlackboardConflict {
	if plan.Board == nil {
		return nil
	}
	return plan.Board.Conflicts
}

// StructuredOutput returns a fenced JSON object with every declared field.
// A template may attach a JSON object schema to each field; the schema is a
// small, deterministic subset of JSON Schema, not a general validator.
// It returns nil when the template did not ask for a structured result.
func StructuredOutput(step PlanStep, text string) (map[string]json.RawMessage, error) {
	role, ok := resolveRole(step)
	if (!ok || len(role.Output) == 0) && (step.Dynamic == nil || len(step.Dynamic.Output) == 0) {
		return nil, nil
	}
	fields := role.Output
	if step.Dynamic != nil && len(step.Dynamic.Output) != 0 {
		fields = step.Dynamic.Output
	}
	if len(fields) > MaxChecks {
		return nil, fmt.Errorf("the step declares too many output fields")
	}
	values := map[string]json.RawMessage{}
	found := false
	for _, line := range strings.Split(text, "\n") {
		if trimmed := strings.TrimSpace(line); strings.HasPrefix(trimmed, "{") {
			if err := json.Unmarshal([]byte(trimmed), &values); err == nil {
				found = true
				break
			}
		}
	}
	if !found {
		return nil, errors.New("the step did not return a JSON object")
	}
	for _, field := range fields {
		value, ok := values[field]
		if !ok || len(bytes.TrimSpace(value)) == 0 || string(bytes.TrimSpace(value)) == "null" {
			return nil, fmt.Errorf("the step did not return output field %q", field)
		}
	}
	role, _ = resolveRole(step)
	schema := role.OutputSchema
	if step.Dynamic != nil && strings.TrimSpace(step.Dynamic.OutputSchema) != "" {
		schema = step.Dynamic.OutputSchema
	}
	if strings.TrimSpace(schema) != "" {
		if err := validateOutputSchema(schema, values); err != nil {
			return nil, err
		}
	}
	return values, nil
}

// validateOutputSchema checks the declared output fields against a small
// schema subset. The supported keys are type, properties, required, items,
// enum, additionalProperties and nullable; every other key is ignored so a
// template may carry documentation without changing the contract.
func validateOutputSchema(raw string, values map[string]json.RawMessage) error {
	var schema map[string]any
	if err := json.Unmarshal([]byte(raw), &schema); err != nil {
		return fmt.Errorf("output schema is not valid JSON: %w", err)
	}
	if properties, ok := schema["properties"].(map[string]any); !ok || len(properties) == 0 {
		// A compact field map from an imported template is normalized here
		// when the app did not do it during catalog sync.
		if normalized, err := settings.ParseRoleOutputSchema(raw); err == nil {
			schema = normalized
		}
	}
	if len(schema) == 0 {
		return nil
	}
	combined, err := json.Marshal(values)
	if err != nil {
		return fmt.Errorf("output schema: %w", err)
	}
	var fields any
	if err := json.Unmarshal(combined, &fields); err != nil {
		return fmt.Errorf("output schema: %w", err)
	}
	if err := validateSchemaValue(schema, fields, ""); err != nil {
		return fmt.Errorf("output schema: %w", err)
	}
	return nil
}

func validateSchemaValue(schema map[string]any, value any, path string) error {
	if schema == nil {
		return nil
	}
	where := cmp.Or(path, "$")
	if nullable, _ := schema["nullable"].(bool); nullable && value == nil {
		return nil
	}
	if raw, ok := schema["enum"].([]any); ok && len(raw) != 0 {
		found := false
		for _, option := range raw {
			if schemaEqual(option, value) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("%s is not one of the allowed values", where)
		}
	}
	want, _ := schema["type"].(string)
	if want == "" {
		if properties, ok := schema["properties"].(map[string]any); ok {
			want = "object"
			_ = properties
		}
	}
	if want == "" {
		return nil
	}
	if !schemaTypeMatches(want, value) {
		return fmt.Errorf("%s must be %s", where, want)
	}
	switch want {
	case "object":
		object, _ := value.(map[string]any)
		properties, _ := schema["properties"].(map[string]any)
		for _, item := range schemaStrings(schema["required"]) {
			if _, ok := object[item]; !ok {
				return fmt.Errorf("%s is missing required field %q", where, item)
			}
		}
		if properties == nil {
			return nil
		}
		for key, child := range properties {
			childSchema, ok := child.(map[string]any)
			if !ok {
				continue
			}
			childValue, exists := object[key]
			if !exists {
				continue
			}
			if err := validateSchemaValue(childSchema, childValue, where+"."+key); err != nil {
				return err
			}
		}
	case "array":
		items, _ := schema["items"].(map[string]any)
		array, _ := value.([]any)
		for index, item := range array {
			if err := validateSchemaValue(items, item, fmt.Sprintf("%s[%d]", where, index)); err != nil {
				return err
			}
		}
	}
	return nil
}

func schemaStrings(value any) []string {
	items, _ := value.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func schemaTypeMatches(want string, value any) bool {
	switch want {
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "number":
		_, ok := value.(float64)
		return ok
	case "integer":
		number, ok := value.(float64)
		return ok && number == float64(int64(number))
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "null":
		return value == nil
	default:
		return true
	}
}

func schemaEqual(left, right any) bool {
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftJSON, rightJSON)
}

// QualityFailure points at the step and field that can be rerun or fixed.
type QualityFailure struct {
	StepID  string `json:"stepId,omitempty"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

// DynamicRole is a one-off viewpoint defined for this plan. It keeps the
// stable ID, display name and prompt together, so a plan can use a named
// Agent role without installing a new built-in role.
type DynamicRole struct {
	ID             string        `json:"id"`
	Name           string        `json:"name"`
	Identity       string        `json:"identity,omitempty"`
	Phase          string        `json:"phase"`
	Norms          string        `json:"norms"`
	Modes          []string      `json:"modes,omitempty"`
	Caps           []string      `json:"caps,omitempty"`
	Limits         []string      `json:"limits,omitempty"`
	Expects        []string      `json:"expects,omitempty"`
	Requires       []string      `json:"requires,omitempty"`
	Forbidden      []string      `json:"forbidden,omitempty"`
	Output         []string      `json:"output,omitempty"`
	OutputFormat   string        `json:"outputFormat,omitempty"`
	OutputSchema   string        `json:"outputSchema,omitempty"`
	Examples       []RoleExample `json:"examples,omitempty"`
	MultiSeat      bool          `json:"multiSeat,omitempty"`
	ClosesTurn     bool          `json:"closesTurn,omitempty"`
	Version        int           `json:"version,omitempty"`
	StanceStrength string        `json:"stanceStrength,omitempty"`
}

type Plan struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	// Reopened marks a failed plan returned to draft. Historical plans keep
	// their captured role versions and may run a template that is no longer
	// active, while a brand-new plan must still use an active template.
	Reopened    bool           `json:"reopened,omitempty"`
	Owner       string         `json:"owner,omitempty"`
	Parallel    bool           `json:"parallel,omitempty"`
	Debate      bool           `json:"debate,omitempty"`
	Reviewer    string         `json:"reviewer,omitempty"`
	Steps       []PlanStep     `json:"steps"`
	Results     []PlanResult   `json:"results,omitempty"`
	Decision    string         `json:"decision,omitempty"`
	DecisionOps []PlanDecision `json:"decisionOps,omitempty"`
	Reflection  string         `json:"reflection,omitempty"`
	Quality     *QualityGate   `json:"quality,omitempty"`
	Review      ReviewGate     `json:"review,omitzero"`
	Canary      int            `json:"canary,omitempty"`
	// Board is the conflict snapshot the rule gate evaluated. It is kept on
	// the plan so reopening a meeting explains why a conflict blocked it.
	Board *Blackboard `json:"board,omitempty"`
	// Source is the coordinator's plan card before validation. It is kept so
	// the parsed steps can be compared with what the moderator actually sent.
	Source string `json:"source,omitempty"`
	// CanaryStableVersion is the version the canary replaces. It is kept so
	// a failed trial can roll back to the exact previous version.
	CanaryStableVersion int `json:"canaryStableVersion,omitempty"`
	// CanaryGroup is the stable user or tenant bucket for canary selection.
	// Empty falls back to the meeting ID for older plans.
	CanaryGroup string `json:"canaryGroup,omitempty"`
	// DynamicRoles are plan-local viewpoints that are not installed in the
	// global role catalog. They travel with the plan so reopening the meeting
	// resolves the same owner without depending on the chair's temporary JSON.
	DynamicRoles []DynamicRole `json:"dynamicRoles,omitempty"`
}

func (plan *Plan) rememberDynamicRole(role DynamicRole) {
	if plan == nil || role.ID == "" {
		return
	}
	if len(plan.DynamicRoles) >= MaxPlanSteps*2 && !slices.ContainsFunc(plan.DynamicRoles, func(existing DynamicRole) bool { return existing.ID == role.ID }) {
		return
	}
	for index := range plan.DynamicRoles {
		if plan.DynamicRoles[index].ID == role.ID {
			plan.DynamicRoles[index] = role
			return
		}
	}
	plan.DynamicRoles = append(plan.DynamicRoles, role)
}

// StepVersion returns the template version a step runs with. A canary step
// names the previous version and the trial one; the plan hash decides which
// version this meeting uses, so one meeting never mixes versions.
func StepVersion(step PlanStep, seed string) int {
	if step.Canary == 0 || step.CanaryPercent == 0 || step.OwnerVersion == 0 {
		return step.OwnerVersion
	}
	percent := step.CanaryPercent
	if percent < 0 || percent > 100 {
		return step.OwnerVersion
	}
	return CanaryVersion(step.OwnerVersion, step.Canary, percent, seed, step.Owner)
}

// StepVersionForGroup uses the user or tenant bucket when the plan has one,
// so a rollout follows the same audience across meetings instead of re-rolling
// independently per meeting.
func StepVersionForGroup(step PlanStep, seed, group string) int {
	if group != "" {
		seed = group
	}
	return StepVersion(step, seed)
}

// CanaryGroupFor derives a stable user/tenant bucket from the local project
// identity. It is deliberately not a secret: the same user on the same
// machine keeps the rollout choice across meetings.
func CanaryGroupFor(projectRoot string) string {
	if strings.TrimSpace(projectRoot) == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(filepath.Clean(projectRoot)))
	return fmt.Sprintf("%x", sum[:16])
}

// CanaryVersion chooses a trial template version deterministically for one
// meeting. The old version stays the fallback, so a meeting never switches
// midway through its plan.
func CanaryVersion(oldVersion, newVersion, percent int, seed, roleID string) int {
	if percent <= 0 || newVersion <= oldVersion {
		return oldVersion
	}
	if percent >= 100 || hashPercent(seed+"|"+roleID) < percent {
		return newVersion
	}
	return oldVersion
}

func hashPercent(input string) int {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(input))
	return int(hash.Sum32() % 100)
}

type PlanDecisionOperation string

const (
	DecisionClose   PlanDecisionOperation = "close"
	DecisionRewrite PlanDecisionOperation = "rewrite"
)

// PlanDecision records who produced the current plan-level decision and
// whether it replaced an earlier one.
type PlanDecision struct {
	StepID    string                `json:"stepId,omitempty"`
	RoleID    string                `json:"roleId,omitempty"`
	Version   int                   `json:"version,omitempty"`
	Operation PlanDecisionOperation `json:"operation"`
	Text      string                `json:"text,omitempty"`
	Evidence  []string              `json:"evidence,omitempty"`
}

// ReviewGate is the independent verdict for the whole plan, separate from
// per-step acceptance.
type ReviewGate struct {
	Reviewer string             `json:"reviewer,omitempty"`
	Passed   bool               `json:"passed"`
	Text     string             `json:"text,omitempty"`
	Scores   map[string]float64 `json:"scores,omitempty"`
}

const ReviewPassScore = 3.0

// ReviewScore reads the review rubric. A zero in any dimension blocks the
// plan even when the total is high.
func ReviewScore(text string) map[string]float64 {
	scores := map[string]float64{}
	for _, line := range strings.Split(text, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(strings.TrimLeft(line, "-*• ")), ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		switch key {
		case "completeness", "完整", "完整性", "evidence", "证据", "executability", "可执行", "可执行性":
			value = strings.TrimSpace(value)
			value = strings.TrimSuffix(strings.TrimSuffix(value, "分"), "/5")
			if grade, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
				scores[key] = grade
			}
		}
	}
	return scores
}

// RunQualityGate applies deterministic checks before a plan may finish.
// It never invents evidence: a missing result, missing output, or a conflict
// with one-sided evidence is a failure.
func RunQualityGate(plan Plan) QualityGate {
	var errors []string
	var failures []QualityFailure
	reject := func(stepID, field, message string) {
		errors = append(errors, message)
		failures = append(failures, QualityFailure{StepID: stepID, Field: field, Message: message})
	}
	if plan.Board != nil {
		for _, conflict := range plan.Board.Conflicts {
			if conflict.Status == ConflictResolved {
				continue
			}
			evidence := 0
			for _, position := range conflict.Positions {
				if strings.TrimSpace(position.Evidence) != "" {
					evidence++
				}
			}
			if evidence < 2 {
				reject("", "conflict", fmt.Sprintf("conflict %q lacks evidence from both sides", boundedText(conflict.Text, 200)))
			}
		}
	}
	for _, step := range plan.Steps {
		result := planResult(plan, step.ID)
		if result == nil {
			reject(step.ID, "result", fmt.Sprintf("step %s has no result", step.ID))
			continue
		}
		if result.Status != StepPassed {
			reject(step.ID, "status", fmt.Sprintf("step %s did not pass", step.ID))
		}
		if strings.TrimSpace(result.Text) == "" {
			reject(step.ID, "evidence", fmt.Sprintf("step %s has no evidence", step.ID))
		}
		for _, reference := range append(slices.Clone(result.References), ExplicitEvidenceReferences(result.Text)...) {
			if !slices.ContainsFunc(plan.Steps, func(candidate PlanStep) bool { return candidate.ID == reference }) {
				reject(step.ID, "reference", fmt.Sprintf("step %s cites missing step %s", step.ID, reference))
			}
		}
		role, _ := planStepRole(plan, step)
		if (step.Kind == StepVerify || role.HasCapability(CapVerify) && !role.HasCapability(CapImplement)) && !hasExplicitVerdict(result.Text) {
			reject(step.ID, "verdict", fmt.Sprintf("step %s has no explicit pass or fail verdict", step.ID))
		}
		if _, err := StructuredOutput(step, result.Text); err != nil {
			reject(step.ID, "output", fmt.Sprintf("step %s output contract: %v", step.ID, err))
		}
		for _, check := range result.Checks {
			if !check.Passed {
				reject(step.ID, "check", fmt.Sprintf("step %s check %s failed", step.ID, check.CheckID))
			}
		}
	}
	if err := forbiddenViolation(plan); err != nil {
		reject("", "forbidden", err.Error())
	}
	if plan.Reviewer != "" && plan.Status != PlanDone {
		switch {
		case plan.Review.Reviewer != plan.Reviewer || strings.TrimSpace(plan.Review.Text) == "":
			reject("", "review", "independent review has no verdict")
		case !plan.Review.Passed:
			reject("", "review", "independent review did not pass")
		}
		for _, dimension := range []string{"completeness", "evidence", "executability"} {
			score, ok := scoreForDimension(plan.Review.Scores, dimension)
			if !ok {
				reject("", "review."+dimension, fmt.Sprintf("independent review has no %s score", dimension))
				continue
			}
			if score < ReviewPassScore {
				reject("", "review."+dimension, fmt.Sprintf("independent review %s scored below %.0f", dimension, ReviewPassScore))
			}
		}
	}
	if len(errors) != 0 {
		return QualityGate{Passed: false, Reason: "rule gate rejected the plan", Errors: errors, Failures: failures}
	}
	return QualityGate{Passed: true}
}

// forbiddenViolation turns the machine-checkable forbidden rules into gate
// failures. Prose-only guidance remains guidance; self-review and dangling
// references can be proven from the plan itself.
func forbiddenViolation(plan Plan) error {
	for _, step := range plan.Steps {
		role, _ := resolveRole(step)
		forbidden := slices.Clone(role.Forbidden)
		if step.Dynamic != nil {
			forbidden = append(forbidden, step.Dynamic.Forbidden...)
		}
		implemented := false
		for _, other := range plan.Steps {
			otherRole, _ := resolveRole(other)
			if other.ID != step.ID && other.Owner == step.Owner && (otherRole.HasCapability(CapImplement) || planStepKind(other.Owner) == "" && other.Kind != StepVerify) {
				implemented = true
				break
			}
		}
		for _, rule := range forbidden {
			switch strings.TrimSpace(rule) {
			case "不验收自己的改动", "不验收自己的实现", "不审查自己的实现", "do not self-verify", "do not self-review":
				if implemented && step.Kind == StepVerify {
					return fmt.Errorf("step %s both implemented and verified the change", step.ID)
				}
			}
		}
		// Self-review is already blocked while the plan is edited. The gate
		// only rejects evidence that a verification step did not actually run
		// after the implementation it checks.
		if step.Kind == StepVerify && implemented && planResult(plan, step.ID) == nil {
			return fmt.Errorf("step %s has no verification result", step.ID)
		}
	}
	return nil
}

func hasExplicitVerdict(text string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(text))
	for _, prefix := range []string{"pass", "fail", "通过", "不通过", "验收通过", "验收不通过", "失败"} {
		if strings.HasPrefix(trimmed, prefix) {
			return true
		}
	}
	return false
}

// ReviewVerdict parses the independent review gate. Unlike a work step, a
// vague answer is a failure: the reviewer must start with an explicit pass or
// fail so the plan cannot finish on a reassuring non-answer.
func ReviewVerdict(text string) (bool, string) {
	trimmed := strings.TrimSpace(text)
	for _, prefix := range []string{"fail", "不通过", "验收不通过", "失败", "拒绝"} {
		if strings.HasPrefix(trimmed, prefix) {
			return false, trimmed
		}
	}
	for _, prefix := range []string{"pass", "通过", "验收通过", "批准"} {
		if strings.HasPrefix(trimmed, prefix) {
			return true, ""
		}
	}
	return false, trimmed
}

func scoreForDimension(scores map[string]float64, dimension string) (float64, bool) {
	aliases := map[string][]string{
		"completeness":  {"completeness", "完整", "完整性"},
		"evidence":      {"evidence", "证据"},
		"executability": {"executability", "可执行", "可执行性"},
	}
	for _, key := range aliases[dimension] {
		if score, ok := scores[key]; ok {
			return score, true
		}
	}
	return 0, false
}

func planReflection(plan Plan) string {
	notes := PlanReflectionNotes(plan)
	if len(notes) == 0 {
		return ""
	}
	return strings.Join(notes, "；")
}

// RecordDecision stores the plan's close answer and its provenance. A second
// close is recorded as a rewrite of the earlier decision.
func (plan *Plan) RecordDecision(step PlanStep, role Role, version int, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	operation := DecisionClose
	if strings.TrimSpace(plan.Decision) != "" {
		operation = DecisionRewrite
	}
	plan.Decision = text
	plan.DecisionOps = append(slices.Clone(plan.DecisionOps), PlanDecision{
		StepID: step.ID, RoleID: role.ID, Version: version, Operation: operation, Text: text,
		Evidence: DecisionEvidence(*plan, text),
	})
}

// DecisionEvidence returns the plan steps a close answer actually references.
// A close that cites no evidence remains valid for compatibility, but the
// trace records that it cited none.
func DecisionEvidence(plan Plan, text string) []string {
	lower := strings.ToLower(text)
	var ids []string
	for _, step := range plan.Steps {
		if strings.Contains(lower, strings.ToLower(step.ID)) {
			ids = append(ids, step.ID)
		}
	}
	return ids
}

// ExplicitEvidenceReferences reads a line such as "Evidence: draft, verify".
// It is optional, but when present the quality gate validates every ID.
func ExplicitEvidenceReferences(text string) []string {
	var refs []string
	for _, line := range strings.Split(text, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(strings.TrimLeft(line, "-*• ")), ":")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		if key != "evidence" && key != "证据" && key != "依据" {
			continue
		}
		for _, item := range strings.FieldsFunc(value, func(r rune) bool {
			return r == ',' || r == '，' || r == ';' || r == '；' || unicode.IsSpace(r)
		}) {
			if item != "" {
				refs = append(refs, item)
			}
		}
	}
	return slices.Compact(refs)
}

// RetryStepOnce clears one failed result so a reopened plan reruns only that
// step. Earlier passed steps and their evidence stay intact.
func RetryStepOnce(plan Plan, stepID string) Plan {
	if plan.Status == PlanFailed || plan.Status == PlanPaused {
		plan.Status, plan.Reopened = PlanDraft, true
	}
	plan.Results = slices.DeleteFunc(plan.Results, func(result PlanResult) bool {
		return result.StepID == stepID && result.Status != StepPassed
	})
	plan.Quality = nil
	plan.Review = ReviewGate{}
	return plan
}

// RetryPlanFailures reopens every failed or paused step while keeping passed
// results and their evidence. It clears stale gate/review verdicts so "Start
// plan" cannot silently reuse the previous failure.
func RetryPlanFailures(plan Plan) Plan {
	if plan.Status == PlanFailed || plan.Status == PlanPaused {
		plan.Status, plan.Reopened = PlanDraft, true
	}
	failed := map[string]bool{}
	for _, result := range plan.Results {
		if result.Status != StepPassed {
			failed[result.StepID] = true
		}
	}
	plan.Results = slices.DeleteFunc(plan.Results, func(result PlanResult) bool {
		return failed[result.StepID]
	})
	for index := range plan.Steps {
		if failed[plan.Steps[index].ID] {
			plan.Steps[index].Fixes = 0
		}
	}
	plan.Quality = nil
	plan.Review = ReviewGate{}
	return plan
}

// RollbackCanaryStep returns one failed canary step to the plan's stable
// version. It is a plan-level operation, so a trial rolled back in one
// meeting does not silently change unrelated meetings.
func RollbackCanaryStep(plan Plan, stepID string) Plan {
	for index := range plan.Steps {
		step := &plan.Steps[index]
		if step.ID != stepID || step.CanaryPercent == 0 {
			continue
		}
		stable := step.CanaryStable
		if stable == 0 {
			stable = plan.CanaryStableVersion
		}
		if stable == 0 {
			return plan
		}
		step.OwnerVersion = stable
		step.Canary, step.CanaryPercent, step.CanaryStable, step.CanaryPrompt = 0, 0, 0, ""
		plan.Canary = 0
		break
	}
	return plan
}

// RollbackFailedCanaries returns every canary step to its stable version and
// reopens the failed plan. A failed trial must not keep running the retired
// prompt after the user retries the plan.
func RollbackFailedCanaries(plan Plan) Plan {
	plan = RetryPlanFailures(plan)
	for index := range plan.Steps {
		step := &plan.Steps[index]
		if step.CanaryPercent == 0 && step.Canary == 0 {
			continue
		}
		stable := step.CanaryStable
		if stable == 0 {
			stable = plan.CanaryStableVersion
		}
		if stable == 0 {
			continue
		}
		step.OwnerVersion = stable
		step.Canary, step.CanaryPercent, step.CanaryStable, step.CanaryPrompt = 0, 0, 0, ""
	}
	plan.Canary = 0
	return plan
}

// ReopenQualityFailures reopens only the steps named by a failed gate. A
// review-only failure without a step reopens the review gate and keeps every
// passed step's evidence.
func ReopenQualityFailures(plan Plan) Plan {
	if plan.Quality == nil {
		return plan
	}
	steps := map[string]bool{}
	review := false
	for _, failure := range plan.Quality.Failures {
		if failure.StepID != "" {
			steps[failure.StepID] = true
		} else if strings.HasPrefix(failure.Field, "review") {
			review = true
		}
	}
	if len(steps) == 0 && !review {
		return plan
	}
	if plan.Status == PlanFailed || plan.Status == PlanPaused {
		plan.Status, plan.Reopened = PlanDraft, true
	}
	if review {
		// A review-only failure reopens the injected review step, not just the
		// verdict text. Otherwise Start would keep the old review result and
		// immediately fail the gate again.
		if plan.Reviewer != "" {
			for _, step := range plan.Steps {
				if step.Owner == plan.Reviewer && step.Kind == StepVerify {
					steps[step.ID] = true
				}
			}
		}
		plan.Review = ReviewGate{}
	}
	plan.Results = slices.DeleteFunc(plan.Results, func(result PlanResult) bool {
		return steps[result.StepID]
	})
	plan.Quality = nil
	return plan
}

// PlanReflectionNotes turns a finished plan into concrete observations that
// point at the role or step which can be improved next time. It never changes
// a template automatically; it only records what the run showed.
func PlanReflectionNotes(plan Plan) []string {
	var notes []string
	var fixes, failed int
	var retried []string
	var weakest []string
	for _, step := range plan.Steps {
		fixes += step.Fixes
		if step.Fixes != 0 {
			retried = append(retried, fmt.Sprintf("%s×%d", step.ID, step.Fixes))
		}
		if result := planResult(plan, step.ID); result != nil && result.Status != StepPassed {
			failed++
			if len(weakest) < 3 {
				weakest = append(weakest, step.ID)
			}
		}
	}
	if fixes != 0 {
		notes = append(notes, fmt.Sprintf("%d retries (%s)", fixes, strings.Join(retried, ", ")))
	}
	if failed != 0 {
		notes = append(notes, fmt.Sprintf("%d unresolved steps (%s)", failed, strings.Join(weakest, ", ")))
	}
	if plan.Review.Reviewer != "" && plan.Review.Text != "" {
		state := "passed"
		if !plan.Review.Passed {
			state = "failed"
		}
		notes = append(notes, fmt.Sprintf("review %s · %s", plan.Review.Reviewer, state))
	}
	return notes
}

// ReflectionSuggestion turns a failing plan into a reviewable template patch
// proposal. It never applies the change; the user sees the target role and
// concrete observation before creating a new version.
type ReflectionSuggestion struct {
	RoleID  string `json:"roleId"`
	Version int    `json:"version"`
	Reason  string `json:"reason"`
}

func PlanReflectionSuggestions(plan Plan) []ReflectionSuggestion {
	var suggestions []ReflectionSuggestion
	for _, step := range plan.Steps {
		result := planResult(plan, step.ID)
		if result == nil || result.Status == StepPassed {
			continue
		}
		role, ok := planStepRole(plan, step)
		if !ok {
			continue
		}
		suggestions = append(suggestions, ReflectionSuggestion{
			RoleID: role.ID, Version: role.Version,
			Reason: "step " + step.ID + " did not pass; review its template instruction and acceptance.",
		})
	}
	if plan.Status == PlanDone {
		for _, step := range plan.Steps {
			if step.Fixes == 0 {
				continue
			}
			role, ok := planStepRole(plan, step)
			if !ok {
				continue
			}
			suggestions = append(suggestions, ReflectionSuggestion{
				RoleID: role.ID, Version: role.Version,
				Reason: "step " + step.ID + " passed after " + strconv.Itoa(step.Fixes) + " retry; review its instruction for a reusable improvement.",
			})
			if len(suggestions) == 3 {
				break
			}
		}
	}
	return suggestions
}

func resolveRole(step PlanStep) (Role, bool) {
	if step.Dynamic != nil {
		if !ValidRoleID(step.Dynamic.ID) || step.Dynamic.ID != step.Owner {
			return Role{}, false
		}
		role := Role{
			ID: step.Dynamic.ID, Name: step.Dynamic.Name, Identity: step.Dynamic.Identity,
			Version: max(1, step.Dynamic.Version), Status: RoleActive, Phase: step.Dynamic.Phase,
			Capabilities: slices.Clone(step.Dynamic.Caps), Modes: slices.Clone(step.Dynamic.Modes), Norms: step.Dynamic.Norms,
			// A plan-local viewpoint is reusable by default because the same
			// role often verifies and then reviews its own gate. A template
			// installed in the catalog can still set MultiSeat explicitly.
			MultiSeat:  step.Dynamic.MultiSeat || step.Dynamic.Version == 0,
			ClosesTurn: step.Dynamic.ClosesTurn,
			Limits:     slices.Clone(step.Dynamic.Limits),
			Expects:    slices.Clone(step.Dynamic.Expects), Requires: slices.Clone(step.Dynamic.Requires),
			Forbidden: slices.Clone(step.Dynamic.Forbidden),
			Output:    slices.Clone(step.Dynamic.Output), OutputFormat: step.Dynamic.OutputFormat,
			OutputSchema: step.Dynamic.OutputSchema, Examples: slices.Clone(step.Dynamic.Examples),
		}
		role.ParallelSafe = !role.HasCapability(CapImplement)
		if role.ID == "" || role.Name == "" || role.Phase == "" || strings.TrimSpace(role.Norms) == "" {
			return Role{}, false
		}
		return role, true
	}
	return LookupRoleExact(step.Owner)
}

func resolvePlanRole(plan Plan, roleID string) (Role, bool) {
	for index := range plan.DynamicRoles {
		role := plan.DynamicRoles[index]
		if role.ID == roleID {
			return resolveRole(PlanStep{Owner: roleID, Dynamic: &role})
		}
	}
	return LookupRoleExact(roleID)
}

func planStepRole(plan Plan, step PlanStep) (Role, bool) {
	if role, ok := resolveRole(step); ok {
		return role, true
	}
	return resolvePlanRole(plan, step.Owner)
}

// RememberDynamicRole records a plan-local viewpoint for later execution.
func (plan *Plan) RememberDynamicRole(role DynamicRole) {
	plan.rememberDynamicRole(role)
}

func planHasDynamicRole(plan Plan, roleID string) bool {
	for _, role := range plan.DynamicRoles {
		if role.ID == roleID {
			return true
		}
	}
	return false
}

// StepWeight is the relative share of effort a step gets inside its parallel
// batch. Values outside (0,1] fall back to 1 so one bad weight cannot stop the
// plan, and parallel steps are ordered by weight (highest first).
func StepWeight(step PlanStep) float64 {
	if step.Weight <= 0 || step.Weight > 1 {
		return 1
	}
	return step.Weight
}

// OrderParallelBatch orders one ready batch by configured weight. The order is
// stable for equal weights, so a plan without weights keeps its authored order.
func OrderParallelBatch(steps []PlanStep) []PlanStep {
	ordered := slices.Clone(steps)
	slices.SortStableFunc(ordered, func(left, right PlanStep) int {
		switch {
		case StepWeight(left) > StepWeight(right):
			return -1
		case StepWeight(left) < StepWeight(right):
			return 1
		default:
			return 0
		}
	})
	return ordered
}

type PlanResult struct {
	StepID string `json:"stepId"`
	Status string `json:"status"`
	Text   string `json:"text,omitempty"`
	// References are plan step IDs this result explicitly cites. A reference
	// to a missing step fails the quality gate instead of becoming prose.
	References    []string           `json:"references,omitempty"`
	Round         int                `json:"round,omitempty"`
	RetryStep     string             `json:"retryStep,omitempty"`
	Rewritten     bool               `json:"rewritten,omitempty"`
	NoNewEvidence bool               `json:"noNewEvidence,omitempty"`
	Checks        []AcceptanceResult `json:"checks,omitempty"`
	Attempts      []PlanAttempt      `json:"attempts,omitempty"`
}

// FindAttempt returns one recorded execution by its task message. Evidence
// uses this to join retries without relying on the latest result.
func (result PlanResult) FindAttempt(messageID string) (PlanAttempt, bool) {
	for _, attempt := range result.Attempts {
		if attempt.MessageID == messageID {
			return attempt, true
		}
	}
	return PlanAttempt{}, false
}

// PlanAttempt keeps one immutable execution record for a plan step. Results
// track the latest verdict used by gates; Attempts preserve each retry's input,
// output, checks and gate decision for replay.
type PlanAttempt struct {
	StepID         string             `json:"stepId"`
	MessageID      string             `json:"messageId,omitempty"`
	Instance       string             `json:"instance,omitempty"`
	Round          int                `json:"round,omitempty"`
	Seat           int                `json:"seat,omitempty"`
	RoleID         string             `json:"roleId,omitempty"`
	RoleName       string             `json:"roleName,omitempty"`
	RoleVersion    int                `json:"roleVersion,omitempty"`
	BindingID      string             `json:"bindingId,omitempty"`
	StanceStrength string             `json:"stanceStrength,omitempty"`
	Status         string             `json:"status"`
	Input          string             `json:"input,omitempty"`
	Text           string             `json:"text,omitempty"`
	Checks         []AcceptanceResult `json:"checks,omitempty"`
	RetryStep      string             `json:"retryStep,omitempty"`
	NoNewEvidence  bool               `json:"noNewEvidence,omitempty"`
	Gate           string             `json:"gate,omitempty"`
	Time           time.Time          `json:"time"`
}

// NewPlanAttempt captures one immutable step execution before it is reduced
// into the latest PlanResult that gates read.
func NewPlanAttempt(task Task, message Message, result PlanResult, gate string) PlanAttempt {
	attempt := PlanAttempt{
		StepID: result.StepID, MessageID: message.ID,
		Round: task.Round, Seat: task.Seat, RoleID: task.RoleID, RoleVersion: task.RoleVersion,
		RoleName:  message.Name,
		BindingID: task.BindingID, StanceStrength: task.StanceStrength,
		Status: result.Status, Input: task.Input, Text: result.Text, Checks: slices.Clone(result.Checks),
		RetryStep: result.RetryStep, NoNewEvidence: result.NoNewEvidence, Gate: gate, Time: message.Time,
	}
	if attempt.Seat <= 0 {
		attempt.Seat = 1
	}
	attempt.Instance = InstanceName(attempt.RoleID, max(1, attempt.Round), attempt.Seat)
	if task.Instance != "" {
		attempt.Instance = task.Instance
	}
	return attempt
}

// AddPlanAttempt appends one execution record and keeps attempts in task
// order. It does not change the latest verdict used by the quality gate.
func AddPlanAttempt(result PlanResult, attempt PlanAttempt) PlanResult {
	if attempt.StepID == "" {
		return result
	}
	result.Attempts = append(slices.Clone(result.Attempts), attempt)
	return result
}

// PlanVerdict reports whether a step passed and, on failure, the evidence the
// original owner needs to fix it.
func PlanVerdict(text string) (bool, string) {
	trimmed := strings.TrimSpace(text)
	lower := strings.ToLower(trimmed)
	pass := strings.HasPrefix(lower, "pass") || strings.HasPrefix(trimmed, "通过") || strings.HasPrefix(trimmed, "验收通过")
	fail := strings.HasPrefix(lower, "fail") || strings.HasPrefix(trimmed, "不通过") || strings.HasPrefix(trimmed, "验收不通过") || strings.HasPrefix(trimmed, "失败")
	if fail {
		return false, trimmed
	}
	if pass {
		return true, ""
	}
	return true, ""
}

// EvidenceFingerprint is the normalized evidence a result actually adds.
// Whitespace-only or identical retries are not progress even if they repeat a
// confident verdict.
func EvidenceFingerprint(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	cleaned := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.ToLower(strings.TrimSpace(strings.TrimLeft(line, "-*• ")))
		if line != "" {
			cleaned = append(cleaned, line)
		}
	}
	return strings.Join(cleaned, "\n")
}

func repeatedEvidence(previous, current string) bool {
	fingerprint := EvidenceFingerprint(current)
	return fingerprint != "" && fingerprint == EvidenceFingerprint(previous)
}

// ValidatePlan checks the graph and the acceptance contract before a plan is
// shown to the user for confirmation.
func ValidatePlan(plan Plan) error {
	if len(plan.Steps) == 0 || len(plan.Steps) > MaxPlanSteps {
		return fmt.Errorf("%w: between 1 and %d steps are required", ErrPlan, MaxPlanSteps)
	}
	seen := map[string]bool{}
	paths := map[string]bool{}
	owners := map[string]int{}
	instances := map[string]bool{}
	for _, step := range plan.Steps {
		if !planKeyPattern.MatchString(step.ID) || seen[step.ID] {
			return fmt.Errorf("%w: invalid or duplicate step %q", ErrPlan, step.ID)
		}
		seen[step.ID] = true
		role, ok := planStepRole(plan, step)
		if !ok {
			return fmt.Errorf("%w: step %q has unknown owner %q", ErrPlan, step.ID, step.Owner)
		}
		if plan.Status == PlanDraft && !plan.Reopened && !planHasDynamicRole(plan, step.Owner) && role.Status != RoleActive {
			return fmt.Errorf("%w: role %q is %s and cannot be used by a new plan", ErrPlan, step.Owner, role.Status)
		}
		owners[step.Owner]++
		if !role.CanFillSeat(owners[step.Owner]) {
			return fmt.Errorf("%w: role %q cannot fill another plan seat", ErrPlan, step.Owner)
		}
		if step.Instance != "" {
			key := strings.ToLower(step.Owner) + "\x00" + strings.ToLower(step.Instance)
			if instances[key] {
				return fmt.Errorf("%w: step %q reuses instance %q", ErrPlan, step.ID, step.Instance)
			}
			instances[key] = true
		}
		if step.OwnerVersion != 0 && step.OwnerVersion > role.Version && !planHasDynamicRole(plan, step.Owner) {
			return fmt.Errorf("%w: step %q names a template version that does not exist yet", ErrPlan, step.ID)
		}
		if step.Match != nil && !validRoleMatch(*step.Match, step.Owner) {
			return fmt.Errorf("%w: step %q has an invalid role match", ErrPlan, step.ID)
		}
		if strings.TrimSpace(step.Title) == "" || strings.TrimSpace(step.Task) == "" {
			return fmt.Errorf("%w: step %q needs a title and task", ErrPlan, step.ID)
		}
		if len(step.Prompt) > MaxStepPrompt || !utf8.ValidString(step.Prompt) {
			return fmt.Errorf("%w: step %q has an invalid prompt snapshot", ErrPlan, step.ID)
		}
		if step.Kind != "" && step.Kind != StepVerify {
			return fmt.Errorf("%w: step %q has an unknown kind", ErrPlan, step.ID)
		}
		if len(step.Deliverables) > MaxStepFiles {
			return fmt.Errorf("%w: step %q has too many deliverables", ErrPlan, step.ID)
		}
		for _, file := range step.Deliverables {
			if file.ID == "" || strings.TrimSpace(file.Path) == "" {
				return fmt.Errorf("%w: step %q has an empty deliverable", ErrPlan, step.ID)
			}
			path := strings.ToLower(strings.TrimSpace(file.Path))
			if paths[path] {
				return fmt.Errorf("%w: deliverable %q is written twice", ErrPlan, file.Path)
			}
			paths[path] = true
		}
		if len(step.Acceptance) > MaxChecks {
			return fmt.Errorf("%w: step %q has too many checks", ErrPlan, step.ID)
		}
		if step.MaxFixRounds < 0 || step.MaxFixRounds > MaxFixRounds {
			return fmt.Errorf("%w: step %q has an invalid fix-round limit", ErrPlan, step.ID)
		}
		if !validStanceStrength(step.StanceStrength) {
			return fmt.Errorf("%w: step %q has an unknown stance strength", ErrPlan, step.ID)
		}
		for _, check := range step.Acceptance {
			if check.ID == "" || (check.Check != CheckExists && check.Check != CheckManual && check.Check != CheckCommand) {
				return fmt.Errorf("%w: step %q has an invalid check", ErrPlan, step.ID)
			}
			if check.Check == CheckManual && strings.TrimSpace(check.Text) == "" {
				return fmt.Errorf("%w: step %q needs manual check text", ErrPlan, step.ID)
			}
			if check.Check == CheckCommand && strings.TrimSpace(check.Command) == "" {
				return fmt.Errorf("%w: step %q needs a command", ErrPlan, step.ID)
			}
			if check.Check == CheckExists && check.Deliverable == "" {
				return fmt.Errorf("%w: step %q needs a deliverable for an exists check", ErrPlan, step.ID)
			}
			if check.Deliverable != "" && !slices.ContainsFunc(step.Deliverables, func(file Deliverable) bool { return file.ID == check.Deliverable }) {
				return fmt.Errorf("%w: step %q checks a missing deliverable", ErrPlan, step.ID)
			}
		}
	}
	for _, step := range plan.Steps {
		for _, dependency := range step.DependsOn {
			if dependency == step.ID || !seen[dependency] {
				return fmt.Errorf("%w: step %q has a missing dependency", ErrPlan, step.ID)
			}
		}
	}
	if !acyclic(plan.Steps) {
		return fmt.Errorf("%w: dependency cycle", ErrPlan)
	}
	if plan.Parallel && plan.Debate {
		return fmt.Errorf("%w: a plan cannot be both parallel and debate", ErrPlan)
	}
	for index := range plan.Steps {
		step := &plan.Steps[index]
		if step.Dynamic != nil && step.Dynamic.StanceStrength != "" && step.StanceStrength == "" {
			step.StanceStrength = step.Dynamic.StanceStrength
		}
	}
	if plan.Debate && len(plan.Steps) < 3 {
		return fmt.Errorf("%w: debate needs at least two viewpoints and a close", ErrPlan)
	}
	closes := 0
	for _, step := range plan.Steps {
		role, ok := planStepRole(plan, step)
		if ok && role.ClosesTurn {
			closes++
		}
	}
	if closes > 1 {
		return fmt.Errorf("%w: a plan has more than one turn-closing role", ErrPlan)
	}
	if owner, ok := selfApproval(plan); ok && !plan.HasDynamicReviewer() {
		return fmt.Errorf("%w: %s both implements and verifies the change", ErrPlan, owner)
	}
	if plan.Reviewer != "" {
		reviewer, ok := resolvePlanRole(plan, plan.Reviewer)
		if !ok && !plan.HasDynamicReviewer() {
			return fmt.Errorf("%w: unknown reviewer %q", ErrPlan, plan.Reviewer)
		}
		if ok && !plan.HasDynamicReviewer() && (!reviewer.HasCapability(CapVerify) || reviewer.HasCapability(CapImplement)) {
			return fmt.Errorf("%w: reviewer %q must verify without implementing", ErrPlan, plan.Reviewer)
		}
		dynamicReviewer := plan.HasDynamicReviewer()
		for _, step := range plan.Steps {
			if step.Owner == plan.Reviewer && !dynamicReviewer {
				return fmt.Errorf("%w: reviewer %q also owns a plan step", ErrPlan, plan.Reviewer)
			}
		}
		if plan.Review.Reviewer != "" && plan.Review.Reviewer != plan.Reviewer {
			return fmt.Errorf("%w: review verdict names a different reviewer", ErrPlan)
		}
	}
	return nil
}

// validatePlanInputs rejects a new plan whose step declares an input that no
// earlier step can supply. Goal and constraints come from the meeting itself;
// proposal, evidence, decision, conflicts and upstream must have a producer.
// Running the check at plan time keeps a structurally valid but unrunnable
// plan from reaching a seat and failing halfway through a meeting.
func validatePlanInputs(plan Plan) error {
	produced := map[string]bool{"goal": true, "constraints": true}
	byID := make(map[string]PlanStep, len(plan.Steps))
	for _, step := range plan.Steps {
		byID[step.ID] = step
	}
	if plan.Status == PlanDraft {
		for _, step := range plan.Steps {
			if role, ok := planStepRole(plan, step); ok && moderatorOnly(role) {
				return fmt.Errorf("%w: the meeting chair is not a plan owner", ErrPlan)
			}
		}
	}
	pending := slices.Clone(plan.Steps)
	producedBy := make(map[string][]string, len(plan.Steps))
	for len(pending) != 0 {
		// Wait until every dependency has been validated so the producer set
		// is complete regardless of the order the plan author wrote steps in.
		index := slices.IndexFunc(pending, func(step PlanStep) bool {
			for _, dependency := range step.DependsOn {
				if _, ok := byID[dependency]; ok {
					if _, done := producedBy[dependency]; !done {
						return false
					}
				}
			}
			return true
		})
		if index < 0 {
			return nil // The cycle check reports this separately.
		}
		step := pending[index]
		pending = slices.Delete(pending, index, index+1)
		role, ok := planStepRole(plan, step)
		if !ok {
			continue
		}
		available := produced
		for _, dependency := range step.DependsOn {
			for _, output := range producedBy[dependency] {
				available[output] = true
			}
		}
		for _, input := range role.Requires {
			if available[input] || input == "upstream" && len(step.DependsOn) != 0 {
				continue
			}
			return fmt.Errorf("%w: step %q needs %s but no earlier step produces it", ErrPlan, step.ID, input)
		}
		producedBy[step.ID] = producedByStep(role)
		for _, output := range producedBy[step.ID] {
			produced[output] = true
		}
	}
	return nil
}

// producedByStep maps a role's output fields to the input classes the next
// step may ask for. A custom template can still declare its own output names;
// the canonical classes are inferred from its capabilities and phase.
func producedByStep(role Role) []string {
	var outputs []string
	switch {
	case role.HasCapability(CapImplement), role.HasCapability(CapDiverge):
		outputs = append(outputs, "proposal")
	case role.HasCapability(CapResearch), role.HasCapability(CapCritique), role.HasCapability(CapVerify):
		outputs = append(outputs, "evidence")
	}
	if role.HasCapability(CapSynthesize) || role.Phase == PhaseClose || role.ClosesTurn {
		outputs = append(outputs, "decision")
	}
	if role.Phase == PhaseReview || role.Phase == PhaseGate {
		outputs = append(outputs, "evidence")
	}
	if role.HasCapability(CapCritique) {
		outputs = append(outputs, "conflicts")
	}
	if len(role.Output) != 0 {
		outputs = append(outputs, role.Output...)
	}
	return outputs
}

func validRoleMatch(match RoleMatch, owner string) bool {
	if match.Owner != owner {
		return false
	}
	if match.Match != "" && match.Match != MatchAll && match.Match != MatchAny {
		return false
	}
	if match.Phase != "" && !slices.Contains([]string{PhaseDraft, PhaseAnalyze, PhaseReview, PhaseGate, PhaseClose}, match.Phase) {
		return false
	}
	if match.Mode != "" && !slices.Contains([]string{ModeSerial, ModeParallel, ModeDebate}, match.Mode) {
		return false
	}
	if match.Stance != "" && !slices.Contains([]string{StanceNeutral, StanceConservative, StanceContrarian, StanceGuardrail}, match.Stance) {
		return false
	}
	for _, capability := range match.Capabilities {
		if !slices.Contains([]string{CapDiverge, CapResearch, CapCritique, CapVerify, CapSynthesize, CapModerate, CapImplement}, capability) {
			return false
		}
	}
	return slices.Contains(match.Candidates, owner)
}

func validStanceStrength(strength string) bool {
	return ValidStanceStrength(strength)
}

// DynamicReviewer returns the review-only role carried by a plan, if any.
func (plan Plan) DynamicReviewer() (DynamicRole, bool) {
	for _, role := range plan.DynamicRoles {
		if role.ID == plan.Reviewer {
			return role, true
		}
	}
	for _, step := range plan.Steps {
		if step.Dynamic != nil && step.Dynamic.ID == plan.Reviewer {
			return *step.Dynamic, true
		}
	}
	return DynamicRole{}, false
}

// HasDynamicReviewer reports whether the reviewer is a one-off plan role
// rather than a catalog role.
func (plan Plan) HasDynamicReviewer() bool {
	role, ok := plan.DynamicReviewer()
	if !ok || !ValidRoleID(role.ID) || strings.TrimSpace(role.Name) == "" ||
		role.Phase != PhaseGate || !slices.Contains(role.Caps, CapVerify) || strings.TrimSpace(role.Norms) == "" {
		return false
	}
	verifySteps := 0
	for _, step := range plan.Steps {
		if step.Owner == plan.Reviewer && step.Kind == StepVerify {
			verifySteps++
		}
	}
	return verifySteps == 1
}

// RetryTarget maps a failed verification step to the implementation it
// checked. The runner sends the failure back to that step's owner.
func RetryTarget(plan Plan, stepID string) (PlanStep, bool) {
	step, ok := planStep(plan, stepID)
	if !ok {
		return PlanStep{}, false
	}
	verify := step.Kind == StepVerify
	if !verify {
		role, _ := resolveRole(step)
		verify = role.HasCapability(CapVerify) && !role.HasCapability(CapImplement)
	}
	if !verify {
		return PlanStep{}, false
	}
	for index := len(step.DependsOn) - 1; index >= 0; index-- {
		if target, ok := planStep(plan, step.DependsOn[index]); ok && target.Kind != StepVerify {
			return target, true
		}
	}
	var target PlanStep
	for _, candidate := range plan.Steps {
		if candidate.ID == step.ID || candidate.Kind == StepVerify {
			continue
		}
		if strings.TrimSpace(target.ID) == "" {
			target = candidate
			continue
		}
		return PlanStep{}, false
	}
	if target.ID == "" {
		return PlanStep{}, false
	}
	return target, true
}

func planStep(plan Plan, id string) (PlanStep, bool) {
	for _, step := range plan.Steps {
		if step.ID == id {
			return step, true
		}
	}
	return PlanStep{}, false
}

// selfApproval rejects a plan where the same owner writes a step and its
// verification. Review roles may inspect an implementation, but they cannot
// verify their own.
func selfApproval(plan Plan) (string, bool) {
	implemented := map[string]bool{}
	for _, step := range plan.Steps {
		if step.Kind != StepVerify {
			implemented[step.Owner] = true
			continue
		}
		if implemented[step.Owner] {
			return step.Owner, true
		}
	}
	return "", false
}

func acyclic(steps []PlanStep) bool {
	state := map[string]int{}
	byID := map[string]PlanStep{}
	for _, step := range steps {
		byID[step.ID] = step
	}
	var visit func(string) bool
	visit = func(id string) bool {
		switch state[id] {
		case 1:
			return false
		case 2:
			return true
		}
		state[id] = 1
		for _, dependency := range byID[id].DependsOn {
			if !visit(dependency) {
				return false
			}
		}
		state[id] = 2
		return true
	}
	for id := range byID {
		if !visit(id) {
			return false
		}
	}
	return true
}

// ReadySteps returns the steps whose dependencies have all passed.
func ReadySteps(plan Plan) []PlanStep {
	passed := map[string]bool{}
	for _, result := range plan.Results {
		if result.Status == StepPassed {
			passed[result.StepID] = true
		}
	}
	var ready []PlanStep
	for _, step := range plan.Steps {
		if slices.ContainsFunc(plan.Results, func(result PlanResult) bool { return result.StepID == step.ID }) {
			continue
		}
		ok := true
		for _, dependency := range step.DependsOn {
			if !passed[dependency] {
				ok = false
				break
			}
		}
		if ok {
			ready = append(ready, step)
		}
	}
	return ready
}

// allStepsPassed reports whether every step has a latest result that passed.
func allStepsPassed(plan Plan) bool {
	for _, step := range plan.Steps {
		result := planResult(plan, step.ID)
		if result == nil || result.Status != StepPassed {
			return false
		}
	}
	return true
}

func planResult(plan Plan, stepID string) *PlanResult {
	for index := len(plan.Results) - 1; index >= 0; index-- {
		if plan.Results[index].StepID == stepID {
			return &plan.Results[index]
		}
	}
	return nil
}

// PlanEvidenceBrief is the compact evidence package handed to an independent
// reviewer. It includes every plan step's latest result and check, never the
// full transcript or tool logs.
func PlanEvidenceBrief(plan Plan) string {
	var text strings.Builder
	for _, step := range plan.Steps {
		result := planResult(plan, step.ID)
		status, output := StepWaiting, ""
		if result != nil {
			status, output = result.Status, strings.TrimSpace(result.Text)
		}
		fmt.Fprintf(&text, "- %s · %s · %s\n", step.ID, step.Owner, status)
		if output != "" {
			fmt.Fprintf(&text, "  %s\n", boundedText(output, 2<<10))
		}
		for _, check := range resultChecks(result) {
			state := "failed"
			if check.Passed {
				state = "passed"
			}
			fmt.Fprintf(&text, "  check %s: %s · %s\n", check.CheckID, state, boundedText(check.Detail, 512))
		}
	}
	return boundedText(text.String(), 16<<10)
}

func resultChecks(result *PlanResult) []AcceptanceResult {
	if result == nil {
		return nil
	}
	return result.Checks
}

// StepStatus prefers an in-flight step over its last result so the plan view
// can show that a retry is running instead of repeating the previous failure.
func StepStatus(plan Plan, stepID, active string) string {
	if active == stepID {
		return StepRunning
	}
	if result := planResult(plan, stepID); result != nil {
		return result.Status
	}
	for _, ready := range ReadySteps(plan) {
		if ready.ID == stepID {
			return StepReady
		}
	}
	return StepWaiting
}

// StaleSteps lists plan steps whose owner template moved past the version the
// plan captured. A meeting keeps running the old prompt; the UI can offer a
// refresh instead of silently switching versions.
func StaleSteps(plan Plan) []PlanStep {
	var stale []PlanStep
	for _, step := range plan.Steps {
		role, ok := planStepRole(plan, step)
		if !ok {
			continue
		}
		if step.OwnerVersion == 0 {
			stale = append(stale, step)
			continue
		}
		if role.Version != step.OwnerVersion {
			stale = append(stale, step)
		}
	}
	return stale
}

// RefreshVersions moves stale steps to the installed template version and
// re-captures their prompt, leaving already passed steps untouched.
func RefreshVersions(plan Plan) Plan {
	for index := range plan.Steps {
		step := &plan.Steps[index]
		if result := planResult(plan, step.ID); result != nil && result.Status == StepPassed {
			continue
		}
		role, ok := resolveRole(*step)
		if !ok || step.OwnerVersion == role.Version {
			continue
		}
		step.OwnerVersion = role.Version
		step.Prompt = role.Norms
	}
	return plan
}

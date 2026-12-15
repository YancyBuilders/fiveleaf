package roundtable

import (
	"cmp"
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	PlaybookSerial   = "serial"
	PlaybookParallel = "parallel"
	PlaybookDebate   = "debate"

	PhaseDraft   = "draft"
	PhaseAnalyze = "analyze"
	PhaseReview  = "review"
	PhaseGate    = "gate"
	PhaseClose   = "close"

	CapDiverge    = "diverge"
	CapResearch   = "research"
	CapCritique   = "critique"
	CapVerify     = "verify"
	CapSynthesize = "synthesize"
	CapModerate   = "moderate"
	CapImplement  = "implement"
	CapDeploy     = "deploy"
	DeployRoleID  = "role_operations_deploy_guardrail_v1"

	ModeSerial   = "serial"
	ModeParallel = "parallel"
	ModeDebate   = "debate"

	StanceNeutral      = "neutral"
	StanceConservative = "conservative"
	StanceContrarian   = "contrarian"
	StanceGuardrail    = "guardrail"

	StrengthWeak   = "weak"
	StrengthMedium = "medium"
	StrengthStrong = "strong"

	MaxPlaybookSteps = MaxPlanSteps + 1
	MaxParallelSteps = 4
	MaxStepPrompt    = 64 << 10
	MaxStepAssign    = 4096
	// MaxDebateRounds bounds repeated debate turns on the same viewpoint.
	MaxDebateRounds = 2

	MatchAll = "all"
	MatchAny = "any"
)

var (
	ErrPlaybook            = errors.New("invalid roundtable playbook")
	ErrPlaybookUnavailable = errors.New("a playbook role is not available")
	ErrPlaybookStep        = errors.New("a playbook step returned no finding")
)

var roleIDPattern = regexp.MustCompile(`^role_[a-z][a-z0-9]*(?:_[a-z][a-z0-9]*)+_v[1-9][0-9]*$`)

// Role is the registry entry for one reusable viewpoint. Display names and
// prompts live with the preset that binds the role to an agent.
type Role struct {
	ID            string
	Name          string
	Identity      string
	Version       int
	Status        string
	Phase         string
	Capabilities  []string
	Modes         []string
	Stance        string
	StanceChoices []string
	ParallelSafe  bool
	MultiSeat     bool
	ClosesTurn    bool
	Norms         string
	Limits        []string
	Expects       []string
	Requires      []string
	Forbidden     []string
	MaxInput      int
	Output        []string
	OutputFormat  string
	OutputSchema  string
	Examples      []RoleExample
}

// RoleExample is the input/output pair carried with a template. The
// settings package owns the persistent form; this copy keeps the plan
// snapshot independent of that package once it is loaded.
type RoleExample struct {
	Input  string `json:"input"`
	Output string `json:"output"`
}

const (
	RoleDraft      = "draft"
	RoleActive     = "active"
	RoleDeprecated = "deprecated"
	RoleArchived   = "archived"
)

func seedRoleFor(key string) Role {
	builtin, ok := BuiltinRoleByKey(key)
	if !ok {
		panic("missing built-in role: " + key)
	}
	role := Role{ID: builtin.ID, Name: builtin.Name, Version: 1, Status: RoleActive,
		Identity: builtin.Description, Norms: builtin.Prompt}
	switch key {
	case "plan":
		role.Phase, role.Capabilities, role.Modes, role.Stance = PhaseDraft, []string{CapDiverge}, []string{ModeSerial, ModeParallel}, StanceNeutral
		role.ParallelSafe, role.MultiSeat = true, true
		role.Limits = []string{"只写产品方向与验收口径", "实现细节交给后续角色"}
		role.Expects = []string{"goal", "constraints"}
		role.Forbidden = []string{"不把未确认的产品决定写成需求", "不臆造用户原话"}
	case "explore":
		role.Phase, role.Capabilities, role.Modes, role.Stance = PhaseAnalyze, []string{CapResearch}, []string{ModeSerial, ModeParallel}, StanceNeutral
		role.ParallelSafe, role.MultiSeat = true, true
		role.Limits = []string{"证据必须可定位", "只读调研"}
		role.Expects = []string{"goal", "constraints", "upstream"}
		role.Forbidden = []string{"找不到证据时不补造", "不把推断写成事实"}
	case "implement":
		role.Phase, role.Capabilities, role.Modes, role.Stance = PhaseReview, []string{CapImplement}, []string{ModeSerial, ModeParallel}, StanceNeutral
		role.Limits = []string{"只改当前任务约定范围", "验证由独立角色完成"}
		role.Expects = []string{"goal", "proposal", "upstream"}
		role.Forbidden = []string{"不验收自己的改动", "不顺手重构无关代码"}
	case "review":
		role.Phase, role.Capabilities, role.Modes, role.Stance = PhaseReview, []string{CapCritique}, []string{ModeSerial, ModeDebate}, StanceContrarian
		role.ParallelSafe, role.MultiSeat = true, true
		role.Limits = []string{"只审本次改动影响面", "结论必须有触发场景"}
		role.Expects = []string{"goal", "proposal", "evidence"}
		role.Forbidden = []string{"不审查自己的实现", "不把猜测写成结论"}
	case "test":
		role.Phase, role.Capabilities, role.Modes, role.Stance = PhaseReview, []string{CapVerify}, []string{ModeSerial, ModeParallel}, StanceConservative
		role.ParallelSafe, role.MultiSeat = true, true
		role.Limits = []string{"只以可观察行为判定", "结论必须可复现"}
		role.Expects = []string{"goal", "proposal", "evidence"}
		role.Forbidden = []string{"不写模糊结论", "不验收自己的实现"}
	case "risk":
		role.Phase, role.Capabilities, role.Modes, role.Stance = PhaseGate, []string{CapVerify}, []string{ModeSerial}, StanceGuardrail
		role.Limits = []string{"只判断证据与回退路径", "不评价表达偏好"}
		role.Expects = []string{"decision", "evidence", "conflicts"}
		role.Forbidden = []string{"不重写决议", "不因偏好或风格不通过"}
	case "close":
		role.Phase, role.Capabilities, role.Modes, role.Stance = PhaseClose, []string{CapSynthesize}, []string{ModeSerial}, StanceNeutral
		role.ClosesTurn = true
		role.Limits = []string{"最多三条依据", "未决项单独列出"}
		role.Expects = []string{"goal", "evidence", "conflicts", "decision"}
		role.Forbidden = []string{"不平均折中真实分歧", "不臆造未提供的证据"}
	case "moderate":
		role.Phase, role.Capabilities, role.Modes, role.Stance = PhaseDraft, []string{CapModerate}, []string{ModeSerial}, StanceNeutral
		role.Limits = []string{"只输出调度与汇总", "不替成员产出业务结论"}
		role.Expects = []string{"goal", "constraints"}
		role.Forbidden = []string{"不写业务结论", "不验收自己的实现"}
	}
	return role
}

var seedRoles = func() []Role {
	roles := make([]Role, 0, len(builtinRoles)+1)
	for _, builtin := range builtinRoles {
		roles = append(roles, seedRoleFor(builtin.Key))
	}
	// Kept active for exact lookup by old plans and meetings, but not offered
	// as a built-in choice or used by new team templates.
	roles = append(roles, Role{ID: DeployRoleID, Name: "部署工程师", Version: 1, Status: RoleActive, Phase: PhaseGate,
		Capabilities: []string{CapDeploy}, Modes: []string{ModeSerial}, Stance: StanceGuardrail,
		Identity: "使用 xbuild 构建、部署和验证服务。", Limits: []string{"仅操作用户授权的服务、版本和目标"},
		Expects: []string{"goal", "evidence"}, Forbidden: []string{"不得跳过校验或自行扩大部署范围"},
		Norms: "先用 xbuild ai 确认服务，使用 xbuild d -s SERVICE -e TARGET --dry-run 预览。TARGET 为环境名、单个测试 Pod IP 或逗号分隔的测试 IP 列表。预览不验证 IP 归属。仅经授权且审查和测试通过后执行部署，逐目标报告校验结果并交给测试复验。"})
	return roles
}()

// moderatorOnly reports whether a role belongs to the fixed meeting chair
// rather than the selectable business catalog. The chair is a scheduling rule,
// not a viewpoint that should consume a close/seat slot in a plan.
func moderatorOnly(role Role) bool {
	return role.HasCapability(CapModerate)
}

// Roles returns the selectable catalog. Archived and deprecated templates
// stay resolvable by ID for old plans but are not offered for a new step.
func Roles() []Role {
	roles := installedRoles()
	return slices.DeleteFunc(roles, func(role Role) bool {
		return role.ID == DeployRoleID || moderatorOnly(role) || role.Status == RoleDraft || role.Status == RoleArchived || role.Status == RoleDeprecated
	})
}

// RolesIncludingDrafts is the settings view. Draft templates need a row so
// they can be reviewed and activated, while a new meeting only sees Roles().
func RolesIncludingDrafts() []Role {
	roles := installedRoles()
	return slices.DeleteFunc(roles, func(role Role) bool {
		return role.ID == DeployRoleID || moderatorOnly(role) || role.Status == RoleArchived || role.Status == RoleDeprecated
	})
}

func LookupRole(id string) (Role, bool) {
	id = roleTemplateCurrentID(id)
	return LookupRoleExact(id)
}

// LookupRoleExact resolves one exact template ID without upgrading it to the
// family's newest version. It exists for replaying a captured plan snapshot.
func LookupRoleExact(id string) (Role, bool) {
	for _, role := range installedRoles() {
		if role.ID == id {
			return role, true
		}
	}
	return Role{}, false
}

func roleTemplateFamily(id string) string {
	if index := strings.LastIndex(id, "_v"); index > 0 {
		return id[:index]
	}
	return id
}

// roleTemplateCurrentID resolves a role ID to the newest catalog version in
// the same family. Old plans still run the prompt snapshot they captured.
func roleTemplateCurrentID(id string) string {
	family := roleTemplateFamily(id)
	var current Role
	found := false
	installed := installedRoles()
	for _, role := range installed {
		if roleTemplateFamily(role.ID) != family {
			continue
		}
		if !found || role.Version > current.Version {
			current, found = role, true
		}
	}
	if found {
		return current.ID
	}
	return id
}

// MatchRoles is the registry's tag lookup. It matches only the closed enums;
// unknown tags return no roles instead of falling back to a guess.
func MatchRoles(phase string, capabilities []string, mode string, exclude []string) []Role {
	return MatchRolesWithMode(MatchAll, phase, capabilities, mode, exclude)
}

// MatchRolesWithMode applies the closed tag query with an explicit all/any
// rule. All is the default so a capability list is never silently relaxed.
func MatchRolesWithMode(matchMode, phase string, capabilities []string, mode string, exclude []string) []Role {
	index := roleIndexFor(Roles())
	ids := index.match(matchMode, phase, capabilities, mode)
	matches := make([]Role, 0, len(ids))
	for _, id := range ids {
		if slices.Contains(exclude, id) {
			continue
		}
		role, ok := index.roles[id]
		if ok {
			matches = append(matches, role)
		}
	}
	return matches
}

// MatchRolesByStance narrows a tag match to one stance. It is used by debate
// plans that ask for opposing viewpoints rather than concrete role IDs.
func MatchRolesByStance(phase string, capabilities []string, mode, stance string) []Role {
	index := roleIndexFor(Roles())
	ids := index.match(MatchAny, phase, capabilities, mode)
	var matches []Role
	for _, id := range ids {
		if role, ok := index.roles[id]; ok && role.Stance == stance {
			matches = append(matches, role)
		}
	}
	return matches
}

func RolesByStance(stance string) []Role {
	index := roleIndexFor(Roles())
	ids := slices.Clone(index.byStance[stance])
	slices.SortStableFunc(ids, func(left, right string) int {
		return roleOrder(left) - roleOrder(right)
	})
	matches := make([]Role, 0, len(ids))
	for _, id := range ids {
		if role, ok := index.roles[id]; ok {
			matches = append(matches, role)
		}
	}
	return matches
}

// roleCatalogIndex is the registry's reverse index. The scheduler queries it
// by closed tags; it never scans prompts or guesses a role from prose.
type roleCatalogIndex struct {
	roles    map[string]Role
	byPhase  map[string][]string
	byCap    map[string][]string
	byMode   map[string][]string
	byStance map[string][]string
	order    map[string]int
}

func roleIndexFor(roles []Role) roleCatalogIndex {
	index := roleCatalogIndex{
		roles: make(map[string]Role, len(roles)), byPhase: map[string][]string{},
		byCap: map[string][]string{}, byMode: map[string][]string{}, byStance: map[string][]string{},
		order: make(map[string]int, len(roles)),
	}
	for position, role := range roles {
		index.roles[role.ID] = role
		index.order[role.ID] = position
		index.byPhase[role.Phase] = append(index.byPhase[role.Phase], role.ID)
		for _, capability := range role.Capabilities {
			index.byCap[capability] = append(index.byCap[capability], role.ID)
		}
		for _, mode := range role.Modes {
			index.byMode[mode] = append(index.byMode[mode], role.ID)
		}
		if role.Stance != "" {
			index.byStance[role.Stance] = append(index.byStance[role.Stance], role.ID)
		}
	}
	return index
}

func (index roleCatalogIndex) match(matchMode, phase string, capabilities []string, mode string) []string {
	var candidates []string
	switch {
	case phase != "":
		candidates = index.byPhase[phase]
	case len(capabilities) != 0 && matchMode == MatchAny:
		seen := map[string]bool{}
		for _, capability := range capabilities {
			for _, id := range index.byCap[capability] {
				if !seen[id] {
					seen[id] = true
					candidates = append(candidates, id)
				}
			}
		}
	default:
		for _, id := range index.roles {
			candidates = append(candidates, id.ID)
		}
	}
	matches := make([]string, 0, len(candidates))
	for _, id := range candidates {
		role, ok := index.roles[id]
		if !ok || mode != "" && !role.SupportsMode(mode) {
			continue
		}
		if len(capabilities) != 0 && !matchesCapabilities(role, matchMode, capabilities) {
			continue
		}
		matches = append(matches, id)
	}
	slices.SortStableFunc(matches, func(left, right string) int {
		return index.order[left] - index.order[right]
	})
	return matches
}

func matchesCapabilities(role Role, matchMode string, capabilities []string) bool {
	if matchMode == MatchAny {
		return slices.ContainsFunc(capabilities, role.HasCapability)
	}
	for _, capability := range capabilities {
		if !role.HasCapability(capability) {
			return false
		}
	}
	return true
}

var (
	roleCatalogMu sync.RWMutex
	roleCatalog   = map[string]Role{}
)

// InstallRole registers a role template for this process. The catalog is
// in-memory; the settings layer persists the same definitions across launches.
func InstallRole(role Role) error {
	if !ValidRoleID(role.ID) || !validRoleDisplayName(role.Name) || strings.TrimSpace(role.Norms) == "" {
		return fmt.Errorf("%w: invalid role template", ErrPlaybook)
	}
	if role.Version < 1 {
		return fmt.Errorf("%w: role version must be positive", ErrPlaybook)
	}
	if role.Status == "" {
		role.Status = RoleActive
	}
	if !validRoleStatus(role.Status) {
		return fmt.Errorf("%w: unknown role status %q", ErrPlaybook, role.Status)
	}
	if !slices.Contains([]string{PhaseDraft, PhaseAnalyze, PhaseReview, PhaseGate, PhaseClose}, role.Phase) {
		return fmt.Errorf("%w: unknown role phase %q", ErrPlaybook, role.Phase)
	}
	if role.ClosesTurn && role.Phase != PhaseClose {
		return fmt.Errorf("%w: only a close role may close a turn", ErrPlaybook)
	}
	if len(role.Forbidden) == 0 {
		return fmt.Errorf("%w: a role template needs a forbidden rule", ErrPlaybook)
	}
	clone := role
	clone.Capabilities = slices.Clone(role.Capabilities)
	clone.Modes = slices.Clone(role.Modes)
	clone.MultiSeat = role.MultiSeat
	clone.ClosesTurn = role.ClosesTurn
	clone.ParallelSafe = role.ParallelSafe || !role.HasCapability(CapImplement)
	clone.StanceChoices = slices.Clone(role.StanceChoices)
	clone.Limits = slices.Clone(role.Limits)
	clone.Expects = slices.Clone(role.Expects)
	clone.Requires = slices.Clone(role.Requires)
	clone.Forbidden = slices.Clone(role.Forbidden)
	clone.Output = slices.Clone(role.Output)
	clone.Examples = slices.Clone(role.Examples)
	roleCatalogMu.Lock()
	defer roleCatalogMu.Unlock()
	if current, exists := roleCatalog[role.ID]; exists && current.Version > role.Version {
		return fmt.Errorf("%w: role %q is already at version %d", ErrPlaybook, role.ID, current.Version)
	}
	roleCatalog[role.ID] = clone
	return nil
}

func validRoleStatus(status string) bool {
	return status == RoleDraft || status == RoleActive || status == RoleDeprecated || status == RoleArchived
}

// SetInstalledRoles replaces the installed part of the catalog. Built-in roles
// stay available; a removed template disappears from new selections while
// plans that captured its prompt and version still run from their snapshots.
func SetInstalledRoles(roles []Role) {
	next := make(map[string]Role, len(roles))
	for _, role := range roles {
		if ValidRoleID(role.ID) && strings.TrimSpace(role.Norms) != "" && role.Version > 0 {
			role.Capabilities = slices.Clone(role.Capabilities)
			role.Modes = slices.Clone(role.Modes)
			role.StanceChoices = slices.Clone(role.StanceChoices)
			role.Limits = slices.Clone(role.Limits)
			role.Expects = slices.Clone(role.Expects)
			role.Requires = slices.Clone(role.Requires)
			role.Forbidden = slices.Clone(role.Forbidden)
			role.Output = slices.Clone(role.Output)
			role.Examples = slices.Clone(role.Examples)
			next[role.ID] = role
		}
	}
	roleCatalogMu.Lock()
	roleCatalog = next
	roleCatalogMu.Unlock()
}

func installedRoles() []Role {
	roleCatalogMu.RLock()
	defer roleCatalogMu.RUnlock()
	out := make([]Role, 0, len(seedRoles)+len(roleCatalog))
	seen := make(map[string]bool, len(seedRoles)+len(roleCatalog))
	for _, role := range seedRoles {
		if installed, ok := roleCatalog[role.ID]; ok {
			role = installed
		}
		out = append(out, role)
		seen[role.ID] = true
	}
	for id, role := range roleCatalog {
		if !seen[id] {
			out = append(out, role)
		}
	}
	slices.SortStableFunc(out, func(left, right Role) int {
		return roleOrder(left.ID) - roleOrder(right.ID)
	})
	return out
}

func roleOrder(id string) int {
	for index, role := range seedRoles {
		if role.ID == id {
			return index
		}
	}
	return len(seedRoles)
}

func ValidRoleID(id string) bool {
	return roleIDPattern.MatchString(id)
}

// validRoleDisplayName is the registry's copy of the settings rule: a
// localized three-part name is checked strictly, while imported legacy ASCII
// names keep working.
func validRoleDisplayName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
		return false
	}
	if !strings.Contains(name, "·") {
		return true
	}
	parts := strings.Split(name, "·")
	if len(parts) != 3 {
		return false
	}
	for _, part := range parts {
		if strings.TrimSpace(part) == "" {
			return false
		}
	}
	return true
}

// LegacyRole returns the seed role that replaces a built-in preset when a new
// playbook is built from an older meeting, and reports whether the preset has
// a match. Unmapped presets keep their original identity.
func LegacyRole(preset string) (string, bool) {
	switch preset {
	case "explore", "diagnose":
		return "role_research_analyze_neutral_v1", true
	case "plan", "requirements":
		return "role_product_draft_neutral_v1", true
	case "implement":
		return "role_engineering_implement_neutral_v1", true
	case "review":
		return "role_engineering_review_contrarian_v1", true
	case "test":
		return "role_qa_verify_conservative_v1", true
	case "risk":
		return "role_risk_gate_guardrail_v1", true
	case "close":
		return "role_writer_close_neutral_v1", true
	}
	return "", false
}

func (r Role) HasCapability(capability string) bool {
	for _, item := range r.Capabilities {
		if item == capability {
			return true
		}
	}
	return false
}

func (r Role) SupportsMode(mode string) bool {
	if len(r.Modes) == 0 {
		return true
	}
	for _, item := range r.Modes {
		if item == mode {
			return true
		}
	}
	return false
}

// CanFillSeat reports whether a new plan may create one or more instances of
// this role. A closing role is a single final seat, not a repeatable one.
func (r Role) CanFillSeat(seat int) bool {
	return seat <= 1 || r.MultiSeat && r.Phase != PhaseClose
}

// PlaybookStep binds one role to one phase. The prompt is a snapshot taken when
// the meeting starts, so editing a role later does not rewrite its history.
type PlaybookStep struct {
	RoleID        string        `json:"role"`
	Phase         string        `json:"phase"`
	Identity      string        `json:"identity,omitempty"`
	Version       int           `json:"version,omitempty"`
	PlanStep      string        `json:"planStep,omitempty"`
	Instance      string        `json:"instance,omitempty"`
	Review        bool          `json:"review,omitempty"`
	Evidence      string        `json:"evidence,omitempty"`
	Batch         int           `json:"batch,omitempty"`
	BatchSize     int           `json:"batchSize,omitempty"`
	Dynamic       *DynamicRole  `json:"dynamic,omitempty"`
	Assignment    string        `json:"assignment,omitempty"`
	Prompt        string        `json:"prompt,omitempty"`
	Expects       []string      `json:"expects,omitempty"`
	Requires      []string      `json:"requires,omitempty"`
	Limits        []string      `json:"limits,omitempty"`
	Forbidden     []string      `json:"forbidden,omitempty"`
	MaxInput      int           `json:"maxInput,omitempty"`
	Output        []string      `json:"output,omitempty"`
	OutputFormat  string        `json:"outputFormat,omitempty"`
	OutputSchema  string        `json:"outputSchema,omitempty"`
	Examples      []RoleExample `json:"examples,omitempty"`
	Canary        int           `json:"canary,omitempty"`
	CanaryPrompt  string        `json:"canaryPrompt,omitempty"`
	CanaryPercent int           `json:"canaryPercent,omitempty"`
	// NeedsUpstream preserves a declared upstream input through the plan
	// conversion and canary paths.
	NeedsUpstream  bool   `json:"needsUpstream,omitempty"`
	StanceStrength string `json:"stanceStrength,omitempty"`
	// InputShare is the share of the batch context this step may use. It is
	// applied while building the brief, not just described in prose.
	InputShare float64 `json:"inputShare,omitempty"`
}

type Playbook struct {
	Mode  string         `json:"mode"`
	Steps []PlaybookStep `json:"steps"`
}

func SerialPlaybook(steps ...PlaybookStep) *Playbook {
	return &Playbook{Mode: PlaybookSerial, Steps: steps}
}

func (p Playbook) Validate() error {
	if p.Mode != PlaybookSerial && p.Mode != PlaybookParallel && p.Mode != PlaybookDebate {
		return fmt.Errorf("%w: unsupported mode %q", ErrPlaybook, p.Mode)
	}
	if len(p.Steps) == 0 || len(p.Steps) > MaxPlaybookSteps {
		return fmt.Errorf("%w: between 1 and %d steps are required", ErrPlaybook, MaxPlaybookSteps)
	}
	counts := map[string]int{}
	for _, step := range p.Steps {
		role, ok := resolvePlaybookRole(step)
		if !ok || step.Phase != role.Phase {
			return fmt.Errorf("%w: unknown role %q for phase %q", ErrPlaybook, step.RoleID, step.Phase)
		}
		counts[step.RoleID]++
		if step.PlanStep == "" && !role.CanFillSeat(counts[step.RoleID]) {
			return fmt.Errorf("%w: role %q cannot repeat in one playbook", ErrPlaybook, step.RoleID)
		}
		if len(step.Assignment) > MaxStepAssign || !utf8.ValidString(step.Assignment) {
			return fmt.Errorf("%w: invalid assignment for %q", ErrPlaybook, step.RoleID)
		}
		if len(step.Prompt) > MaxStepPrompt || !utf8.ValidString(step.Prompt) || strings.TrimSpace(step.Prompt) == "" {
			return fmt.Errorf("%w: missing prompt for %q", ErrPlaybook, step.RoleID)
		}
		if p.Mode == PlaybookParallel && step.BatchSize > 1 && !role.SupportsMode(ModeParallel) {
			return fmt.Errorf("%w: role %q cannot run in parallel", ErrPlaybook, step.RoleID)
		}
		if p.Mode == PlaybookParallel && step.BatchSize > 1 && (!role.ParallelSafe || role.HasCapability(CapImplement)) {
			return fmt.Errorf("%w: role %q writes files and cannot run in parallel", ErrPlaybook, step.RoleID)
		}
	}
	last := p.Steps[len(p.Steps)-1]
	closing, _ := resolvePlaybookRole(last)
	if closing.Phase != PhaseClose {
		return fmt.Errorf("%w: the last step must be a close role", ErrPlaybook)
	}
	if p.Mode == PlaybookDebate && len(p.Steps) < 3 {
		return fmt.Errorf("%w: debate needs at least two viewpoints and a close", ErrPlaybook)
	}
	return nil
}

func (p Playbook) Clone() *Playbook {
	if p.Steps == nil {
		return &Playbook{Mode: p.Mode}
	}
	steps := append([]PlaybookStep(nil), p.Steps...)
	for index := range steps {
		steps[index].Expects = slices.Clone(steps[index].Expects)
		steps[index].Requires = slices.Clone(steps[index].Requires)
		steps[index].Limits = slices.Clone(steps[index].Limits)
		steps[index].Forbidden = slices.Clone(steps[index].Forbidden)
		steps[index].Output = slices.Clone(steps[index].Output)
		steps[index].Examples = slices.Clone(steps[index].Examples)
	}
	return &Playbook{Mode: p.Mode, Steps: steps}
}

func resolvePlaybookRole(step PlaybookStep) (Role, bool) {
	if step.Dynamic != nil {
		return resolveRole(PlanStep{Owner: step.RoleID, Dynamic: step.Dynamic})
	}
	return LookupRoleExact(step.RoleID)
}

// StepPrompt returns the prompt snapshot for the version this step runs.
// The stable prompt stays in Prompt and the trial one in CanaryPrompt, so a
// canary rollout never requires a later catalog lookup.
func StepPrompt(step PlaybookStep) string {
	if step.CanaryPrompt != "" && step.Canary != 0 && step.Version == step.Canary {
		return step.CanaryPrompt
	}
	return step.Prompt
}

func ValidStanceStrength(strength string) bool {
	return strength == "" || strength == StrengthWeak || strength == StrengthMedium || strength == StrengthStrong
}

func InstanceName(roleID string, round, seat int) string {
	round, seat = max(1, round), max(1, seat)
	return fmt.Sprintf("%s@r%d#s%d", roleID, round, seat)
}

// PresetForRole returns the built-in preset that supplies a role's default
// name and prompt, and the presets that share the same stable role. It is the
// compatibility bridge for meetings saved before roles had stable IDs.
func PresetForRole(id string) []string {
	var presets []string
	for _, preset := range []string{"explore", "plan", "requirements", "implement", "review", "test", "diagnose", "risk", "close", "moderate"} {
		if role, ok := LegacyRole(preset); ok && role == id {
			presets = append(presets, preset)
		}
	}
	return presets
}

type BlackboardRow struct {
	Phase, RoleID, Name, Instance, Assignment, Text string
	Time                                            time.Time
	Seat                                            int
}

// Blackboard is a projection of persisted task records. It never hides a
// finding that a member actually wrote; conflicts and open questions are
// surfaced only when the member marked them explicitly.
type Blackboard struct {
	Goal       string
	Rows       []BlackboardRow
	Conflicts  []BlackboardConflict
	Resolves   []BlackboardConflict
	Open       []string
	Decision   string
	DecisionBy string
	Persisted  bool
}

// BlackboardConflict is one explicit disagreement parsed from a member's
// output. It keeps the source so a close can defer it without losing it.
type BlackboardConflict struct {
	ID       string `json:"id,omitempty"`
	Text     string `json:"text"`
	Source   string `json:"source,omitempty"`
	Status   string `json:"status,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	Resolve  string `json:"resolve,omitempty"`
	// Positions keeps each side's claim and supporting evidence. Text remains
	// the one-line topic for old records and compact summaries.
	Positions []ConflictPosition `json:"positions,omitempty"`
}

// ConflictPosition is one party's stand in a disagreement. It is deliberately
// role-scoped, not person-scoped, so the record stays replayable after the
// meeting's seats change.
type ConflictPosition struct {
	Instance string `json:"instance,omitempty"`
	RoleID   string `json:"roleId,omitempty"`
	Stance   string `json:"stance,omitempty"`
	Claim    string `json:"claim,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

// BlackboardRecord is one immutable write to a meeting's blackboard. Task
// messages remain the transcript; records are the structured board state that
// can be replayed without re-parsing prose.
type BlackboardRecord struct {
	ID             string               `json:"id"`
	Kind           string               `json:"kind"`
	TurnID         string               `json:"turnId,omitempty"`
	PlanStep       string               `json:"planStep,omitempty"`
	Instance       string               `json:"instance,omitempty"`
	Template       string               `json:"template,omitempty"`
	RoleID         string               `json:"roleId,omitempty"`
	BindingID      string               `json:"bindingId,omitempty"`
	RoleName       string               `json:"roleName,omitempty"`
	Phase          string               `json:"phase,omitempty"`
	Version        int                  `json:"version,omitempty"`
	Round          int                  `json:"round,omitempty"`
	Seat           int                  `json:"seat,omitempty"`
	StanceStrength string               `json:"stanceStrength,omitempty"`
	Text           string               `json:"text,omitempty"`
	Decision       bool                 `json:"decision,omitempty"`
	Conflicts      []BlackboardConflict `json:"conflicts,omitempty"`
	Resolves       []BlackboardConflict `json:"resolves,omitempty"`
	Open           []string             `json:"open,omitempty"`
	Time           time.Time            `json:"time"`
}

const (
	BlackboardRecordFinding  = "finding"
	BlackboardRecordDecision = "decision"
)

const (
	ConflictOpen     = "open"
	ConflictResolved = "resolved"
	ConflictDeferred = "deferred"
)

// BuildBlackboard folds persisted records when present, and otherwise
// rebuilds equivalent rows from the visible transcript for old meetings.
func BuildBlackboard(snapshot Snapshot) Blackboard {
	if len(snapshot.Blackboard) != 0 {
		return buildPersistedBlackboard(snapshot)
	}
	var board Blackboard
	turnGoals := map[string]string{}
	turnRounds := map[string]int{}
	latestTurn := ""
	seats := map[string]int{}
	for _, message := range snapshot.Messages {
		if message.Role == "user" {
			board.Goal = message.Text
			turnGoals[message.ID] = message.Text
			turnRounds[message.ID] = len(turnRounds) + 1
			latestTurn = message.ID
		}
	}
	for _, message := range snapshot.Messages {
		task := message.Task
		if task == nil || task.PlaybookPhase == "" || task.Status != Completed || message.ToolOnly || task.NoAnswer {
			continue
		}
		if task.TurnID != latestTurn {
			// A playbook answer is one turn. Older turns remain in the
			// transcript but do not turn the blackboard into history.
			continue
		}
		if task.TurnID != "" {
			if goal, ok := turnGoals[task.TurnID]; ok {
				board.Goal = goal
			}
		}
		name := message.Name
		if name == "" {
			name = message.AgentID
		}
		key := task.RoleID + "\x00" + task.PlaybookPhase
		seats[key]++
		seat := seats[key]
		roleID := task.RoleID
		if roleID == "" {
			roleID = strings.TrimPrefix(message.AgentID, "preset:")
		}
		row := BlackboardRow{
			Phase: task.PlaybookPhase, RoleID: roleID,
			Name: name, Instance: InstanceName(roleID, max(1, turnRounds[task.TurnID]), seat),
			Assignment: task.Assignment, Text: message.Text, Time: message.Time, Seat: seat,
		}
		if task.Stage == Conclusion {
			board.Decision, board.DecisionBy = message.Text, name
			row.Phase = PhaseClose
		}
		board.Rows = append(board.Rows, row)
		if len(board.Rows) >= MaxPlaybookSteps*4 {
			break
		}
		collectBoardMarks(&board, message.Text, name)
	}
	for _, resolution := range board.Resolves {
		board.Conflicts = resolveBoardConflict(board.Conflicts, resolution.Resolve, resolution.Source, resolution.Status)
	}
	return board
}

// buildPersistedBlackboard folds the stored records in write order. A
// resolution record updates the conflict it names instead of appending a
// second line, so reopening a meeting shows one conflict with its final state.
func buildPersistedBlackboard(snapshot Snapshot) Blackboard {
	var board Blackboard
	board.Persisted = true
	for _, record := range snapshot.Blackboard {
		if record.Kind == "" {
			continue
		}
		if board.Goal == "" {
			board.Goal = snapshot.Goal
		}
		row := BlackboardRow{
			Phase: record.Phase, RoleID: cmp.Or(record.Template, record.RoleID), Name: record.RoleName,
			Instance: record.Instance, Text: record.Text, Time: record.Time, Seat: record.Seat,
		}
		board.Rows = append(board.Rows, row)
		for _, conflict := range record.Conflicts {
			if conflict.Status == "" {
				conflict.Status = ConflictOpen
			}
			if conflict.ID == "" {
				conflict.ID = rand.Text()
			}
			board.Conflicts = mergeBoardConflict(board.Conflicts, conflict)
		}
		for _, resolution := range record.Resolves {
			board.Conflicts = resolveBoardConflict(board.Conflicts, resolution.Resolve, resolution.Source, resolution.Status)
		}
		for _, open := range record.Open {
			if !slices.Contains(board.Open, open) {
				board.Open = append(board.Open, open)
			}
		}
		if record.Decision || record.Kind == BlackboardRecordDecision {
			board.Decision, board.DecisionBy = record.Text, record.RoleName
		}
	}
	return board
}

func collectBoardMarks(board *Blackboard, text, source string) {
	conflicts, resolves, open := parseBoardWrites(text, source)
	board.Conflicts = append(board.Conflicts, conflicts...)
	board.Resolves = append(board.Resolves, resolves...)
	board.Open = append(board.Open, open...)
}

func parseBoardWrites(text, source string) (conflicts, resolves []BlackboardConflict, open []string) {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(line, "-*• "))
		lower := strings.ToLower(line)
		if claim, evidence, ok := parseConflictPosition(line, lower); ok {
			if len(conflicts) != 0 {
				last := &conflicts[len(conflicts)-1]
				last.Positions = append(last.Positions, ConflictPosition{
					Instance: source, Claim: claim, Evidence: evidence,
				})
			}
			continue
		}
		for _, prefix := range []string{"conflict:", "conflict：", "冲突:", "冲突：", "分歧:", "分歧："} {
			if strings.HasPrefix(lower, prefix) && len(conflicts) < 8 {
				if value := strings.TrimSpace(line[len(prefix):]); value != "" {
					conflicts = append(conflicts, BlackboardConflict{Text: value, Source: source, Status: ConflictOpen})
				}
				break
			}
		}
		for _, prefix := range []string{"resolved:", "resolved：", "已解决:", "已解决：", "已解决 "} {
			if strings.HasPrefix(lower, prefix) {
				value := strings.TrimSpace(line[len(prefix):])
				if value != "" {
					resolves = append(resolves, BlackboardConflict{Text: value, Source: source, Status: ConflictResolved, Resolve: value})
				}
				break
			}
		}
		for _, prefix := range []string{"deferred:", "deferred：", "暂缓:", "暂缓：", "延后:", "延后："} {
			if strings.HasPrefix(lower, prefix) {
				value := strings.TrimSpace(line[len(prefix):])
				if value != "" {
					resolves = append(resolves, BlackboardConflict{Text: value, Source: source, Status: ConflictDeferred, Resolve: value})
				}
				break
			}
		}
		for _, prefix := range []string{"open question:", "open question：", "未决:", "未决：", "未决问题:", "未决问题："} {
			if strings.HasPrefix(lower, prefix) && len(open) < 8 {
				if value := strings.TrimSpace(line[len(prefix):]); value != "" {
					open = append(open, value)
				}
				break
			}
		}
	}
	return conflicts, resolves, open
}

// parseConflictPosition reads one side of a disagreement written directly
// after its conflict topic. Both English and Chinese markers are accepted so a
// role can preserve its stance without returning a JSON blob.
func parseConflictPosition(line, lower string) (claim, evidence string, ok bool) {
	for _, prefix := range []string{"position:", "position：", "立场:", "立场：", "side:", "side："} {
		if !strings.HasPrefix(lower, prefix) {
			continue
		}
		value := strings.TrimSpace(line[len(prefix):])
		if value == "" {
			return "", "", false
		}
		claim, evidence, _ = strings.Cut(value, "|")
		claim = strings.TrimSpace(claim)
		evidence = strings.TrimSpace(evidence)
		if strings.HasPrefix(strings.ToLower(evidence), "evidence:") {
			evidence = strings.TrimSpace(evidence[len("evidence:"):])
		}
		return claim, evidence, claim != ""
	}
	return "", "", false
}

func mergeBoardConflict(conflicts []BlackboardConflict, next BlackboardConflict) []BlackboardConflict {
	for index, conflict := range conflicts {
		if conflict.Text == next.Text && conflict.Status == ConflictOpen {
			conflicts[index].Source = next.Source
			for _, position := range next.Positions {
				if !slices.ContainsFunc(conflicts[index].Positions, func(saved ConflictPosition) bool {
					return saved.Instance == position.Instance && saved.Claim == position.Claim
				}) {
					conflicts[index].Positions = append(conflicts[index].Positions, position)
				}
			}
			return conflicts
		}
	}
	return append(conflicts, next)
}

func resolveBoardConflict(conflicts []BlackboardConflict, text, source, status string) []BlackboardConflict {
	if text == "" {
		return conflicts
	}
	target := -1
	for index, conflict := range conflicts {
		if conflict.ID == text {
			target = index
			break
		}
	}
	if target < 0 && text != "" {
		for index, conflict := range conflicts {
			if strings.Contains(conflict.Text, text) || strings.Contains(text, conflict.Text) {
				target = index
			}
		}
	}
	if target < 0 {
		// A resolution that names no existing conflict stays unapplied.
		// Guessing the latest open conflict could mark the wrong one.
		return conflicts
	}
	if target >= 0 {
		conflicts[target].Status = status
		conflicts[target].Source = source
	}
	return conflicts
}

// BoardExcerpt returns only the blackboard material that one phase may see.
// It never returns the whole transcript, and review peers do not see each
// other's drafts.
func BoardExcerpt(board Blackboard, phase, roleID string, limit int) string {
	return BoardExcerptForInstance(board, phase, roleID, "", limit)
}

// BoardExcerptForInstance keeps one review seat from reading another seat of
// the same template. An empty instance keeps the old role-only behavior for
// hand-built meetings and older records.
func BoardExcerptForInstance(board Blackboard, phase, roleID, instance string, limit int) string {
	if limit <= 0 {
		limit = 3
	}
	var text strings.Builder
	if board.Goal != "" {
		fmt.Fprintf(&text, "Goal: %s\n", boundedText(board.Goal, 2<<10))
	}
	include := func(row BlackboardRow) bool {
		switch phase {
		case PhaseDraft:
			return false
		case PhaseAnalyze:
			return row.Phase == PhaseDraft
		case PhaseReview:
			return row.Phase != PhaseReview || row.RoleID == roleID && (instance == "" || row.Instance == "" || row.Instance == instance)
		case PhaseGate:
			return true
		case PhaseClose:
			return true
		default:
			return false
		}
	}
	rows := slices.DeleteFunc(slices.Clone(board.Rows), func(row BlackboardRow) bool { return !include(row) })
	if len(rows) > limit {
		rows = rows[len(rows)-limit:]
	}
	for _, row := range rows {
		fmt.Fprintf(&text, "- %s · %s: %s\n", row.Phase, row.Name, boundedText(row.Text, 1<<10))
	}
	if phase == PhaseReview || phase == PhaseGate || phase == PhaseClose {
		for _, conflict := range board.Conflicts {
			fmt.Fprintf(&text, "Conflict (%s): %s\n", cmp.Or(conflict.Status, ConflictOpen), boundedText(conflict.Text, 512))
			for _, position := range conflict.Positions {
				fmt.Fprintf(&text, "Position (%s): %s", boundedText(position.Instance, 160), boundedText(position.Claim, 512))
				if position.Evidence != "" {
					fmt.Fprintf(&text, " | evidence: %s", boundedText(position.Evidence, 512))
				}
				text.WriteByte('\n')
			}
		}
		for _, open := range board.Open {
			fmt.Fprintf(&text, "Open question: %s\n", boundedText(open, 512))
		}
	}
	if phase == PhaseClose && board.Decision != "" {
		fmt.Fprintf(&text, "Current decision: %s\n", boundedText(board.Decision, 2<<10))
	}
	return boundedText(text.String(), 12<<10)
}

// ExtractBoardHandoff returns the most recent finding without its display
// prefix, so a role that asked for upstream work does not receive the whole
// blackboard header.
func ExtractBoardHandoff(excerpt string) string {
	lines := strings.Split(strings.TrimSpace(excerpt), "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		line := strings.TrimSpace(lines[index])
		if !strings.HasPrefix(line, "- ") {
			continue
		}
		if _, text, ok := strings.Cut(line, " · "); ok {
			if _, finding, ok := strings.Cut(text, ": "); ok {
				return finding
			}
		}
		if _, text, ok := strings.Cut(line, ": "); ok {
			return text
		}
	}
	return ""
}

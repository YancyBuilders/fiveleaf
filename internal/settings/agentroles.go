package settings

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	MaxAgentRoles           = 128
	MaxAgentRoleNameBytes   = 256
	MaxAgentRoleAgentBytes  = 256
	MaxAgentRoleModelBytes  = 1024
	MaxAgentRolePromptBytes = 64 << 10
	MaxRoleVersionLog       = 20
)

// AgentRole reuses an agent with a model and prompt. An empty model leaves
// the agent's default in place; the prompt may also be empty.
type AgentRole struct {
	Thinking           string `json:"thinking,omitempty"`
	ReadOnly           bool   `json:"readOnly,omitempty"`
	Description        string `json:"description,omitempty"`
	Agent              string `json:"agent"`
	Model              string `json:"model,omitempty"`
	Prompt             string `json:"prompt,omitempty"`
	FollowCurrentAgent bool   `json:"followCurrentAgent,omitempty"`
}

type CopilotConfig struct {
	Agent string `json:"agent,omitempty"`
	Model string `json:"model,omitempty"`
}

func (config CopilotConfig) Validate() error {
	if config == (CopilotConfig{}) {
		return nil
	}
	return (AgentRole{Agent: config.Agent, Model: config.Model}).Validate()
}

type AgentRoleOverride struct {
	Thinking   string              `json:"thinking,omitempty"`
	ReadOnly   bool                `json:"readOnly,omitempty"`
	Agent      string              `json:"agent,omitempty"`
	Model      string              `json:"model,omitempty"`
	Prompt     *string             `json:"prompt,omitempty"`
	Version    int                 `json:"version,omitempty"`
	VersionLog []RoleVersionRecord `json:"versionLog,omitempty"`
	// CanaryPercent sends this fraction of new plans to Version while the
	// rest keep the version recorded in Version. It is deterministic per
	// meeting, so one meeting never switches templates mid-run.
	CanaryPercent int `json:"canaryPercent,omitempty"`
}

// RoleVersionRecord keeps the prompt and binding that one template version
// ran with, so a later update can be rolled back without editing history.
type RoleVersionRecord struct {
	Version int     `json:"version"`
	Prompt  *string `json:"prompt,omitempty"`
	Agent   string  `json:"agent,omitempty"`
	Model   string  `json:"model,omitempty"`
}

// RollbackTrialVersion restores the last saved snapshot, clearing the canary
// flag. A failed canary must not keep sending new meetings to the same
// template version.
func RollbackTrialVersion(override AgentRoleOverride) AgentRoleOverride {
	if len(override.VersionLog) == 0 {
		return override
	}
	original := override
	record := override.VersionLog[len(override.VersionLog)-1]
	override.VersionLog = override.VersionLog[:len(override.VersionLog)-1]
	override.Version = record.Version
	override.Agent = record.Agent
	if override.Agent == "" {
		override.Agent = original.Agent
	}
	override.Model = record.Model
	override.Prompt = record.Prompt
	override.CanaryPercent = 0
	return override
}

// ApplyCanaryVersion selects a trial template version for one meeting and
// records the version it replaced, so a failed trial can be rolled back.
func ApplyCanaryVersion(override AgentRoleOverride, stableVersion, newVersion, percent int, seed, roleID string) AgentRoleOverride {
	if percent <= 0 || newVersion <= stableVersion {
		return override
	}
	chosen := stableVersion
	if percent >= 100 || canaryHashPercent(seed+"|"+roleID) < percent {
		chosen = newVersion
	}
	if chosen == stableVersion {
		return override
	}
	if len(override.VersionLog) == 0 || override.VersionLog[len(override.VersionLog)-1].Version != stableVersion {
		value := override.Prompt
		override.VersionLog = append(slices.Clone(override.VersionLog), RoleVersionRecord{
			Version: stableVersion, Agent: override.Agent, Model: override.Model, Prompt: value,
		})
	}
	override.Version = chosen
	override.CanaryPercent = percent
	return override
}

// CanaryRollbackNeeded reports whether a failed trial should return to the
// stable template. Only canary seats roll back; a normal seat keeps its saved
// failure for the user to inspect.
func CanaryRollbackNeeded(override AgentRoleOverride, planFailed bool) bool {
	return planFailed && override.CanaryPercent > 0 && len(override.VersionLog) != 0
}

func canaryHashPercent(input string) int {
	hash := fnv.New32a()
	_, _ = hash.Write([]byte(input))
	return int(hash.Sum32() % 100)
}

func (override AgentRoleOverride) Resolve(agent, prompt string) AgentRole {
	if override.Prompt != nil {
		prompt = *override.Prompt
	}
	return AgentRole{Agent: cmp.Or(override.Agent, agent), Model: override.Model, Prompt: prompt, Thinking: override.Thinking, ReadOnly: override.ReadOnly}
}

func (override AgentRoleOverride) Validate() error {
	if len(override.VersionLog) > MaxRoleVersionLog {
		return fmt.Errorf("a role keeps at most %d version snapshots", MaxRoleVersionLog)
	}
	if override.CanaryPercent < 0 || override.CanaryPercent > 100 {
		return fmt.Errorf("a role canary must be between 0 and 100 percent")
	}
	seen := map[int]bool{}
	for _, record := range override.VersionLog {
		if record.Version < 1 || record.Version > 1_000_000 || seen[record.Version] {
			return fmt.Errorf("role version snapshots must use unique positive versions")
		}
		seen[record.Version] = true
		if record.Prompt != nil && len(*record.Prompt) > MaxAgentRolePromptBytes {
			return fmt.Errorf("a role version prompt is too large")
		}
	}
	return override.Resolve("", "").validate(true)
}

// EmptyAgentRoleOverride reports whether an override carries no binding or
// prompt of its own. Version snapshots alone still count as a real override.
func EmptyAgentRoleOverride(override AgentRoleOverride) bool {
	return override.Thinking == "" && !override.ReadOnly && override.Agent == "" && override.Model == "" && override.Prompt == nil && override.Version == 0 &&
		len(override.VersionLog) == 0 && override.CanaryPercent == 0
}

// Validate checks syntax without requiring the agent to be installed. A role
// may refer to a plugin or an agent configured on another machine.
func (r AgentRole) Validate() error {
	if r.FollowCurrentAgent && r.Agent != "" {
		return fmt.Errorf("a role following the current agent cannot also assign an agent")
	}
	return r.validate(r.FollowCurrentAgent)
}

func (r AgentRole) ForAgent(id string) AgentRole {
	if r.FollowCurrentAgent && r.Agent == "" && r.Model == "" {
		r.Agent, r.FollowCurrentAgent = id, false
	}
	return r
}

func (r AgentRole) validate(followAgent bool) error {
	switch r.Thinking {
	case "", "auto", "off", "minimal", "low", "medium", "high", "xhigh", "max":
	default:
		return fmt.Errorf("invalid Bot thinking intensity %q", r.Thinking)
	}
	if len(r.Description) > 1024 || strings.ContainsAny(r.Description, "\r\n\x00") {
		return fmt.Errorf("role description must fit on one line within 1024 bytes")
	}
	if followAgent && r.Agent == "" && r.Model != "" {
		return fmt.Errorf("assign an agent before selecting a role model")
	}
	if !followAgent && r.Agent == "" || len(r.Agent) > MaxAgentRoleAgentBytes || !utf8.ValidString(r.Agent) ||
		strings.IndexFunc(r.Agent, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return fmt.Errorf("role agent must be nonempty, contain no whitespace or control characters, and fit in %d bytes", MaxAgentRoleAgentBytes)
	}
	if len(r.Model) > MaxAgentRoleModelBytes || !utf8.ValidString(r.Model) || r.Model != strings.TrimSpace(r.Model) ||
		strings.IndexFunc(r.Model, unicode.IsControl) >= 0 {
		return fmt.Errorf("role model must contain no control characters or surrounding whitespace and fit in %d bytes", MaxAgentRoleModelBytes)
	}
	if len(r.Prompt) > MaxAgentRolePromptBytes {
		return fmt.Errorf("role prompt must fit in %d bytes", MaxAgentRolePromptBytes)
	}
	if !utf8.ValidString(r.Prompt) {
		return fmt.Errorf("role prompt must be UTF-8 text")
	}
	return nil
}

func ValidateAgentRoleName(name string) error {
	if name == "" || name != strings.TrimSpace(name) || len(name) > MaxAgentRoleNameBytes || !utf8.ValidString(name) ||
		strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return fmt.Errorf("role name must be nonempty, contain no control characters or surrounding whitespace, and fit in %d bytes", MaxAgentRoleNameBytes)
	}
	return nil
}

func ValidateAgentRoles(roles map[string]AgentRole) error {
	if len(roles) > MaxAgentRoles {
		return fmt.Errorf("at most %d agent roles may be configured", MaxAgentRoles)
	}
	for name, role := range roles {
		if err := ValidateAgentRoleName(name); err != nil {
			return err
		}
		if err := role.Validate(); err != nil {
			return fmt.Errorf("role %q: %w", name, err)
		}
	}
	return nil
}

func decodeAgentRoles(raw []byte) (map[string]AgentRole, error) {
	return decodeRoleMap(raw, ValidateAgentRoles)
}

func ValidateAgentRolePresets(presets map[string]AgentRoleOverride) error {
	for id, override := range presets {
		if !IsInstalledRoleID(id) {
			switch id {
			case "explore", "plan", "implement", "test", "review", "diagnose", "document",
				"requirements", "interaction", "compatibility", "moderate", "risk", "close":
			case "deploy":
				// Legacy settings may still name the retired deployment preset.
			default:
				return fmt.Errorf("unknown built-in role %q", id)
			}
		}
		if err := override.Validate(); err != nil {
			return fmt.Errorf("role %q: %w", id, err)
		}
	}
	return nil
}

func decodeRoleMap[T any](raw []byte, validate func(map[string]T) error) (map[string]T, error) {
	if !utf8.Valid(raw) {
		return nil, fmt.Errorf("roles must be UTF-8 JSON")
	}
	if err := uniqueAgentJSONKeys(json.NewDecoder(bytes.NewReader(raw))); err != nil {
		return nil, err
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	var roles map[string]T
	if err := d.Decode(&roles); err != nil {
		return nil, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("roles must contain one JSON object")
	}
	if err := validate(roles); err != nil {
		return nil, err
	}
	return roles, nil
}

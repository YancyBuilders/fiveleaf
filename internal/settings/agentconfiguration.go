package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

const MaxAgentConfigurationSize = 1024 * 1024

type CopilotConfig struct {
	Agent string `json:"agent,omitempty"`
	Model string `json:"model,omitempty"`
}

func (config CopilotConfig) Validate() error {
	if config == (CopilotConfig{}) {
		return nil
	}
	if err := validAgentID(config.Agent); err != nil {
		return err
	}
	if err := validRoleModel(config.Model); err != nil {
		return err
	}
	return nil
}

func validAgentID(id string) error {
	if id == "" || !utf8.ValidString(id) || len(id) > 256 ||
		strings.IndexFunc(id, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return fmt.Errorf("copilot agent must be nonempty, contain no whitespace or control characters, and fit in 256 bytes")
	}
	return nil
}

func validRoleModel(model string) error {
	if len(model) > 1024 || !utf8.ValidString(model) || model != strings.TrimSpace(model) ||
		strings.IndexFunc(model, unicode.IsControl) >= 0 {
		return fmt.Errorf("copilot model must contain no control characters or surrounding whitespace and fit in 1024 bytes")
	}
	return nil
}

type agentConfiguration struct {
	Version      int                    `json:"version"`
	AgentServers map[string]AgentServer `json:"agentServers"`
}

// ExportAgents writes local registrations and their explicit environment
// values. Callers should write this file with private permissions.
func (p Prefs) ExportAgents() ([]byte, error) {
	if err := validateAgentServers(p.AgentServers); err != nil {
		return nil, err
	}
	servers := p.AgentServers
	if servers == nil {
		servers = map[string]AgentServer{}
	}
	raw, err := json.MarshalIndent(agentConfiguration{Version: 1, AgentServers: servers}, "", "  ")
	if err == nil && len(raw)+1 > MaxAgentConfigurationSize {
		return nil, errors.New("agent configuration is too large")
	}
	return append(raw, '\n'), err
}

// ImportAgents merges local registrations after the file passes validation.
// An occupied ID must have the same definition.
func (p *Prefs) ImportAgents(raw []byte) error {
	if len(raw) > MaxAgentConfigurationSize {
		return errors.New("agent configuration is too large")
	}
	if err := uniqueAgentJSONKeys(json.NewDecoder(bytes.NewReader(raw))); err != nil {
		return fmt.Errorf("invalid agent configuration: %w", err)
	}
	var config agentConfiguration
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&config); err != nil {
		return fmt.Errorf("invalid agent configuration: %w", err)
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return errors.New("agent configuration must contain one JSON object")
	}
	if config.Version != 1 {
		return fmt.Errorf("unsupported agent configuration version: %d", config.Version)
	}
	if config.AgentServers == nil {
		return errors.New("agent configuration requires an agentServers object")
	}
	if err := validateAgentServers(config.AgentServers); err != nil {
		return err
	}
	merged := maps.Clone(p.AgentServers)
	if merged == nil {
		merged = map[string]AgentServer{}
	}
	for _, id := range slices.Sorted(maps.Keys(config.AgentServers)) {
		server := config.AgentServers[id]
		if current, exists := merged[id]; exists {
			if !sameAgentDefinition(current, server) {
				return fmt.Errorf("agent %q already has a different configuration", id)
			}
			continue
		}
		merged[id] = server
	}
	if err := validateAgentServers(merged); err != nil {
		return err
	}
	p.AgentServers = merged
	return nil
}

func sameAgentDefinition(a, b AgentServer) bool {
	canonical := func(s AgentServer) []byte {
		s.Protocol = s.EffectiveProtocol()
		if s.Protocol == "cli" {
			s.TimeoutSeconds = s.ReplyTimeoutSeconds()
		}
		s.Capabilities = slices.Sorted(slices.Values(s.Capabilities))
		raw, _ := json.Marshal(s)
		return raw
	}
	return bytes.Equal(canonical(a), canonical(b))
}

// encoding/json otherwise silently keeps the last occurrence, which could
// hide a conflicting registration or environment entry inside one import.
func uniqueAgentJSONKeys(d *json.Decoder) error {
	token, err := d.Token()
	if err != nil {
		return err
	}
	switch token {
	case json.Delim('{'):
		seen := map[string]bool{}
		for d.More() {
			token, err := d.Token()
			if err != nil {
				return err
			}
			key, ok := token.(string)
			if !ok {
				return errors.New("object key is not a string")
			}
			if seen[key] {
				return fmt.Errorf("repeated JSON key %q", key)
			}
			seen[key] = true
			if err := uniqueAgentJSONKeys(d); err != nil {
				return err
			}
		}
		_, err = d.Token()
	case json.Delim('['):
		for d.More() {
			if err := uniqueAgentJSONKeys(d); err != nil {
				return err
			}
		}
		_, err = d.Token()
	}
	return err
}

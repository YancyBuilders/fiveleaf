package main

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"

	"fiveleaf/internal/acp"
	"fiveleaf/internal/agents"
	"fiveleaf/internal/settings"
	"fiveleaf/locales"
)

type codexLaunchProfile struct {
	home, userProfile, codexHome, executable string
}

func agentCodexLaunchProfile(config acp.Config) codexLaunchProfile {
	value := func(name string) string {
		if configured, ok := config.Env[name]; ok {
			return configured
		}
		return os.Getenv(name)
	}
	return codexLaunchProfile{home: value("HOME"), userProfile: value("USERPROFILE"), codexHome: value("CODEX_HOME"), executable: value("CODEX_PATH")}
}

func agentACPConfig(provider agentProvider) acp.Config {
	server := provider.config
	config := acp.Config{Name: provider.name, Command: server.Command, Args: server.Args,
		Env: server.Env, WorkingDirectory: server.WorkingDirectory}
	if !isCodexACP(server) {
		return config
	}
	if _, explicit := server.Env["CODEX_PATH"]; explicit {
		return config
	}
	if _, inherited := os.LookupEnv("CODEX_PATH"); inherited {
		return config
	}
	// npm can omit the adapter's optional Codex binary. Prefer the installed
	// CLI when available; otherwise let the adapter use its bundled version.
	if path, err := lookPath("codex"); err == nil && path != "" {
		config.Env = maps.Clone(config.Env)
		if config.Env == nil {
			config.Env = make(map[string]string)
		}
		config.Env["CODEX_PATH"] = path
	}
	return config
}

func chatPermissionConfig(config acp.Config, permission string) acp.Config {
	if permission != "read-only" && permission != "workspace-write" {
		return config
	}
	environment := make(map[string]string, len(config.Env)+1)
	maps.Copy(environment, config.Env)
	environment["FIVELEAF_AGENT_PERMISSION"] = permission
	config.Env = environment
	return config
}

func (s *agentChat) runtimePermission() string {
	if s.connectedRole != nil && s.connectedRole.ReadOnly {
		return "read-only"
	}
	return s.defaultPermission
}

func (s *agentChat) runtimeRole() *settings.AgentRole {
	if s.connectedRole == nil {
		return nil
	}
	role := *s.connectedRole
	role.ReadOnly = s.runtimePermission() == "read-only"
	return &role
}

func applyBotRuntime(ctx context.Context, client *acp.Client, id string, role *settings.AgentRole) error {
	if role == nil || !role.ReadOnly && role.Thinking == "" {
		return nil
	}
	unsupported := errors.New(locales.BotRuntimeUnsupported())
	state, _ := client.ModeState(id)
	if role.ReadOnly {
		current := state.Current
		if state.Thinking {
			current = state.GenericCurrent
		}
		if current != "read-only" {
			return unsupported
		}
	}
	if role.Thinking != "" {
		selected := ""
		for _, choice := range state.Available {
			name := strings.ToLower(strings.TrimSpace(choice.Name))
			if !state.Thinking && (role.ReadOnly || !(strings.HasPrefix(name, "thinking:") || strings.HasPrefix(name, "reasoning:"))) {
				continue
			}
			if choice.ID == role.Thinking || strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(name, "thinking:"), "reasoning:")) == role.Thinking {
				selected = choice.ID
				break
			}
		}
		if selected == "" {
			return unsupported
		}
		if state.Current != selected {
			if err := client.SetThinkingMode(ctx, id, selected); err != nil {
				return err
			}
			state, _ = client.ModeState(id)
			if state.Current != selected {
				return unsupported
			}
		}
	}
	if role.ReadOnly && (state.Thinking && state.GenericCurrent != "read-only" || !state.Thinking && state.Current != "read-only") {
		return unsupported
	}
	return nil
}

func applyChatPermission(ctx context.Context, client *acp.Client, session acp.Session, permission string) error {
	if permission == "" || session.Modes == nil || string(session.Modes.CurrentModeId) == permission {
		return nil
	}
	for _, mode := range session.Modes.AvailableModes {
		if string(mode.Id) == permission {
			return client.SetMode(ctx, string(session.SessionId), permission)
		}
	}
	return nil
}

func resumeACPConfig(provider agentProvider, source agents.Session) acp.Config {
	config := agentACPConfig(provider)
	if source.Root == "" {
		return config
	}
	var key string
	switch source.Harness {
	case agents.Codex:
		key = "CODEX_HOME"
	case agents.Claude:
		key = "CLAUDE_CONFIG_DIR"
	case agents.Pi:
		key = "PI_CODING_AGENT_DIR"
	default:
		return config
	}
	config.Env = maps.Clone(config.Env)
	if config.Env == nil {
		config.Env = make(map[string]string)
	}
	config.Env[key] = source.Root
	return config
}

func isCodexACP(server settings.AgentServer) bool {
	if server.EffectiveProtocol() != "acp" {
		return false
	}
	command := strings.TrimSuffix(strings.TrimSuffix(filepath.Base(server.Command), ".exe"), ".cmd")
	if command == "codex-acp" {
		return true
	}
	switch command {
	case "node", "npx", "npm", "pnpm", "yarn", "bun", "bunx":
	default:
		return false
	}
	for _, argument := range server.Args {
		for _, pkg := range []string{"@agentclientprotocol/codex-acp", "@zed-industries/codex-acp"} {
			if argument == pkg || strings.HasPrefix(argument, pkg+"@") ||
				strings.HasSuffix(filepath.ToSlash(argument), "/"+pkg+"/dist/index.js") {
				return true
			}
		}
	}
	return false
}

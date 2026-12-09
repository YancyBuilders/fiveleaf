package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"fiveleaf/internal/settings"
)

func requireDetailPaths(t *testing.T, chat *agentChat, want ...string) {
	t.Helper()
	var got []string
	for _, source := range chat.detailSources() {
		if source.label == "" {
			t.Fatal("source without a label")
		}
		got = append(got, source.path)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("source paths = %q, want %q", got, want)
	}
}

func agentRoleHarness(t *testing.T, scenario string) (*harness, string) {
	t.Helper()
	hs := newHarness(t, true)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "role-requests.jsonl")
	protocol := "acp"
	if scenario == "cli" {
		protocol = "cli"
	}
	hs.a.settings.AgentServers = map[string]settings.AgentServer{"backend": {
		Name: "Backend", Protocol: protocol, Command: executable, Args: []string{"-test.run=^TestAgentRoleRuntimeProcess$"}, TimeoutSeconds: 30,
		Env: map[string]string{"FIVELEAF_ROLE_RUNTIME": scenario, "FIVELEAF_ROLE_LOG": logPath},
	}}
	if strings.HasPrefix(scenario, "pi-") {
		server := hs.a.settings.AgentServers["backend"]
		server.Args = append(server.Args, "/pi-acp")
		hs.a.settings.AgentServers["backend"] = server
	}
	t.Cleanup(hs.a.closeAllAgents)
	return hs, logPath
}

func agentRoleEvents(t *testing.T, path string) []roleRuntimeEvent {
	t.Helper()
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(raw), "\n")
	var events []roleRuntimeEvent
	for _, line := range lines[:len(lines)-1] {
		var event roleRuntimeEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		events = append(events, event)
	}
	return events
}

func lifecycleHarness(t *testing.T, scenario string) (*harness, string, string) {
	t.Helper()
	hs := newHarness(t, true)
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	logPath, gatePath := filepath.Join(dir, "requests.jsonl"), filepath.Join(dir, "release-new-session")
	hs.a.settings.AgentServers = map[string]settings.AgentServer{"lifecycle": {
		Name: "Lifecycle Agent", Command: executable, Args: []string{"-test.run=^TestAgentACPLifecycleProcess$"}, TimeoutSeconds: 30,
		Env: map[string]string{"FIVELEAF_ACP_LIFECYCLE": scenario, "FIVELEAF_ACP_LIFECYCLE_LOG": logPath, "FIVELEAF_ACP_LIFECYCLE_GATE": gatePath},
	}}
	hs.a.selectAgent("lifecycle")
	return hs, logPath, gatePath
}

func lifecycleEvents(t *testing.T, path string) []lifecycleEvent {
	t.Helper()
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(raw), "\n")
	var events []lifecycleEvent
	for _, line := range lines[:len(lines)-1] {
		var event lifecycleEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		events = append(events, event)
	}
	return events
}

func lifecycleHas(events []lifecycleEvent, kind, session string) bool {
	return slices.ContainsFunc(events, func(e lifecycleEvent) bool { return e.Kind == kind && e.Session == session })
}

func lifecycleSend(t *testing.T, hs *harness, text string) {
	t.Helper()
	hs.a.agent.draft = text
	hs.a.sendAgent()
	hs.untilLong("lifecycle reply", func() bool { return !hs.a.agent.busy && !hs.a.agent.connecting })
}

func releaseLifecycleGate(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("release"), 0o600); err != nil {
		t.Fatal(err)
	}
}

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

type lifecycleEvent struct {
	Kind, Session, Mode string
	Text, Context       string
	Accepted            bool
	PID                 int
}

// This process fixture has independent session modes and can hold session/new
// before its response, exposing the cancellation gap without timing a prompt.
func TestAgentACPLifecycleProcess(t *testing.T) {
	scenario := os.Getenv("FIVELEAF_ACP_LIFECYCLE")
	if scenario == "" {
		return
	}
	reconnecting := strings.HasPrefix(scenario, "codex-reconnect-")
	retryingSetup := scenario == "retry-initialize" || scenario == "retry-session"
	logEvent := func(event lifecycleEvent) {
		event.PID = os.Getpid()
		raw, _ := json.Marshal(event)
		file, err := os.OpenFile(os.Getenv("FIVELEAF_ACP_LIFECYCLE_LOG"), os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
		if err != nil {
			os.Exit(2)
		}
		_, err = file.Write(append(raw, '\n'))
		closeErr := file.Close()
		if err != nil || closeErr != nil {
			os.Exit(2)
		}
	}
	waitForGate := func() {
		deadline := time.Now().Add(25 * time.Second)
		for {
			if _, err := os.Stat(os.Getenv("FIVELEAF_ACP_LIFECYCLE_GATE")); err == nil {
				return
			}
			if time.Now().After(deadline) {
				os.Exit(3)
			}
			time.Sleep(time.Millisecond)
		}
	}
	encoder := json.NewEncoder(os.Stdout)
	respond := func(id json.RawMessage, result any) {
		if err := encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": result}); err != nil {
			os.Exit(2)
		}
	}
	setupError := func(id json.RawMessage) {
		if err := encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "error": map[string]any{
			"code": -32603, "message": "Temporary setup failure",
		}}); err != nil {
			os.Exit(2)
		}
	}
	update := func(session string, fields map[string]any) {
		encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": session, "update": fields}})
	}
	textChunk := func(session, kind, id, text string) {
		update(session, map[string]any{"sessionUpdate": kind, "messageId": id, "content": map[string]string{"type": "text", "text": text}})
	}
	chunk := func(session, text string) {
		textChunk(session, "agent_message_chunk", "", text)
	}
	answer := func(id json.RawMessage, session, text string) {
		chunk(session, text)
		stopReason := "end_turn"
		switch scenario {
		case "cancelled", "refusal", "max_tokens", "max_turn_requests":
			stopReason = scenario
		}
		respond(id, map[string]string{"stopReason": stopReason})
	}
	count, root := 0, ""
	initializeAttempts := 0
	modes := map[string]string{}
	var pendingPrompt json.RawMessage
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var request struct {
			ID     json.RawMessage
			Method string
			Params struct {
				Cwd, SessionID, ModeID string
				Prompt                 []struct{ Text string }
			}
			Error json.RawMessage
		}
		if err := json.Unmarshal(scanner.Bytes(), &request); err != nil {
			os.Exit(2)
		}
		if request.Method == "" && string(request.ID) == `"obsolete-write"` {
			logEvent(lifecycleEvent{Kind: "obsolete-write", Session: "lifecycle-1", Accepted: len(request.Error) == 0 || string(request.Error) == "null"})
			answer(pendingPrompt, "lifecycle-2", "second reply")
			pendingPrompt = nil
			continue
		}
		switch request.Method {
		case "initialize":
			if retryingSetup {
				logEvent(lifecycleEvent{Kind: "initialize"})
				initializeAttempts++
				if scenario == "retry-initialize" && initializeAttempts == 1 {
					setupError(request.ID)
					continue
				}
			}
			capabilities := map[string]any{}
			if reconnecting {
				capabilities["loadSession"] = true
				if scenario != "codex-reconnect-load" {
					capabilities["sessionCapabilities"] = map[string]any{"resume": map[string]any{}}
				}
			}
			result := map[string]any{"protocolVersion": 1, "agentCapabilities": capabilities, "authMethods": []any{}}
			if strings.HasPrefix(scenario, "codex-") {
				result["agentInfo"] = map[string]string{"name": "@agentclientprotocol/codex-acp", "version": "2.7.0"}
			}
			respond(request.ID, result)
		case "session/new":
			count++
			root = request.Params.Cwd
			session := fmt.Sprintf("lifecycle-%d", count)
			if reconnecting {
				session = fmt.Sprintf("lifecycle-%d-%d", os.Getpid(), count)
			}
			logEvent(lifecycleEvent{Kind: "new", Session: session})
			if scenario == "retry-session" && count == 1 {
				setupError(request.ID)
				continue
			}
			modes[session] = "ask"
			if (scenario == "hold-first-new" && count == 1) || (scenario == "hold-new" && count == 2) {
				waitForGate()
			}
			available := []map[string]string{{"id": "ask", "name": "Ask"}, {"id": "plan", "name": "Plan"}}
			if scenario == "missing-mode" && count == 2 {
				available = available[:1]
			}
			respond(request.ID, map[string]any{"sessionId": session, "modes": map[string]any{"currentModeId": "ask", "availableModes": available}})
		case "session/load", "session/resume":
			session := request.Params.SessionID
			logEvent(lifecycleEvent{Kind: strings.TrimPrefix(request.Method, "session/"), Session: session})
			if scenario == "codex-reconnect-missing" {
				if err := encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": map[string]any{
					"code": -32002, "message": "Session not found", "data": map[string]string{"sessionId": session},
				}}); err != nil {
					os.Exit(2)
				}
				continue
			}
			modes[session] = "ask"
			if request.Method == "session/load" {
				textChunk(session, "user_message_chunk", "old-question", "first question")
				textChunk(session, "agent_message_chunk", "old-reply", "replayed reply")
			}
			respond(request.ID, map[string]any{})
		case "session/set_mode":
			modes[request.Params.SessionID] = request.Params.ModeID
			logEvent(lifecycleEvent{Kind: "mode", Session: request.Params.SessionID, Mode: request.Params.ModeID})
			respond(request.ID, map[string]any{})
		case "session/prompt":
			session := request.Params.SessionID
			event := lifecycleEvent{Kind: "prompt", Session: session, Mode: modes[session]}
			if blocks := request.Params.Prompt; len(blocks) > 0 {
				event.Text = blocks[len(blocks)-1].Text
				if len(blocks) > 1 {
					event.Context = blocks[0].Text
				}
			}
			logEvent(event)
			if reconnecting && event.Text == "drop adapter" {
				textChunk(session, "agent_message_chunk", "partial", "reply before exit")
				waitForGate()
				os.Exit(1)
			}
			if (scenario == "codex-stop-ack" || scenario == "codex-timeout-ack") && event.Text == "interrupt this question" {
				pendingPrompt = slices.Clone(request.ID)
				textChunk(session, "agent_message_chunk", "partial", "reply before cancellation")
				continue
			}
			if scenario == "codex-completed-tool-details" {
				textChunk(session, "agent_thought_chunk", "reasoning", "Compare both results.\n\nThe second result confirms the first.")
				update(session, map[string]any{
					"sessionUpdate": "tool_call", "toolCallId": "command-1", "title": "Run fixture", "kind": "execute", "status": "in_progress",
					"rawInput": map[string]any{"command": "printf fixture"}, "content": []any{map[string]any{"type": "terminal", "terminalId": "command-1"}},
				})
				for _, data := range []string{"command result: ", "检查通过\n"} {
					update(session, map[string]any{
						"sessionUpdate": "tool_call_update", "toolCallId": "command-1",
						"_meta": map[string]any{"terminal_output_delta": map[string]any{"terminal_id": "command-1", "data": data}},
					})
				}
				update(session, map[string]any{
					"sessionUpdate": "tool_call_update", "toolCallId": "command-1", "status": "completed", "rawOutput": map[string]int{"exit_code": 0},
				})
				update(session, map[string]any{
					"sessionUpdate": "tool_call", "toolCallId": "lookup-1", "title": "mcp.fixture.lookup", "kind": "execute", "status": "in_progress",
					"rawInput": map[string]any{"server": "fixture", "tool": "lookup", "arguments": map[string]string{"query": "fixture request", "ignored": "not a displayed parameter"}},
				})
				update(session, map[string]any{
					"sessionUpdate": "tool_call_update", "toolCallId": "lookup-1", "_meta": map[string]any{"mcp_output_delta": map[string]any{"data": "waiting for lookup"}},
				})
				update(session, map[string]any{
					"sessionUpdate": "tool_call_update", "toolCallId": "lookup-1", "status": "completed",
					"rawOutput": map[string]any{"result": map[string]any{"content": []any{map[string]string{"type": "text", "text": "MCP lookup returned a match"}}}, "error": nil},
				})
				textChunk(session, "agent_thought_chunk", "reasoning-2", "Check the final result.\n\nThe lookup is consistent with the command output.")
				textChunk(session, "agent_message_chunk", "final", strings.Repeat("The fixture completed.\n\n", 45)+"End of the answer.")
				respond(request.ID, map[string]string{"stopReason": "end_turn"})
				continue
			}
			if strings.HasPrefix(scenario, "codex-output-") {
				textChunk(session, "agent_thought_chunk", "placeholder", "\n\n")
				textChunk(session, "agent_message_chunk", "progress-1", "Checking the service.")
				textChunk(session, "agent_message_chunk", "progress-2", "Found the request.")
				textChunk(session, "agent_message_chunk", "progress-1", " More details.")
				textChunk(session, "agent_thought_chunk", "reasoning", "Comparing two results.")
				textChunk(session, "agent_thought_chunk", "reasoning", "\n\n")
				textChunk(session, "agent_thought_chunk", "reasoning", "One result matches.")
				update(session, map[string]any{"sessionUpdate": "tool_call", "toolCallId": "lookup", "title": "Read request logs", "kind": "search", "status": "in_progress"})
				if scenario == "codex-output-tool-update-tail" {
					textChunk(session, "agent_message_chunk", "progress-3", "The search is still running.")
				}
				update(session, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "lookup", "status": "completed"})
				if !strings.HasPrefix(scenario, "codex-output-tool-") {
					textChunk(session, "agent_message_chunk", "answer", "The routing label caused the failure.")
					chunk(session, "Additional adapter output.")
				}
				stopReason := "end_turn"
				if scenario == "codex-output-incomplete" {
					stopReason = "max_tokens"
				}
				respond(request.ID, map[string]string{"stopReason": stopReason})
				continue
			}
			if scenario == "slow-stream" || scenario == "stalled-after-progress" {
				for range 4 {
					chunk(session, "working ")
					time.Sleep(350 * time.Millisecond)
				}
				if scenario == "stalled-after-progress" {
					continue
				}
			}
			if scenario == "quiet-reply" {
				respond(request.ID, map[string]string{"stopReason": "end_turn"})
				continue
			}
			if scenario == "exit-before-reply" {
				os.Exit(1)
			}
			if scenario == "obsolete-write" && request.Params.SessionID == "lifecycle-2" {
				pendingPrompt = slices.Clone(request.ID)
				encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": "obsolete-write", "method": "fs/write_text_file", "params": map[string]any{
					"sessionId": "lifecycle-1", "path": filepath.Join(root, "lifecycle-target.txt"), "content": "obsolete session edit\n",
				}})
				continue
			}
			answer(request.ID, request.Params.SessionID, "reply in "+modes[request.Params.SessionID])
		case "session/cancel":
			logEvent(lifecycleEvent{Kind: "cancel", Session: request.Params.SessionID})
			if pendingPrompt != nil && (scenario == "codex-stop-ack" || scenario == "codex-timeout-ack") {
				if scenario == "codex-stop-ack" {
					waitForGate()
				}
				respond(pendingPrompt, map[string]string{"stopReason": "cancelled"})
				pendingPrompt = nil
			}
		default:
			if len(request.ID) > 0 {
				respond(request.ID, map[string]any{})
			}
		}
	}
	os.Exit(0)
}

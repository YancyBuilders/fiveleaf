package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

type roleRuntimeEvent struct {
	Kind, Session, Model, Mode, GenericMode, Text, Env string
	Args                                               []string
}

func TestAgentRoleRuntimeProcess(t *testing.T) {
	scenario := os.Getenv("FIVELEAF_ROLE_RUNTIME")
	if scenario == "" {
		return
	}
	logEvent := logRoleRuntimeEvent
	logEvent(roleRuntimeEvent{Kind: "start"})
	encoder := json.NewEncoder(os.Stdout)
	if scenario == "cli" {
		var text string
		if os.Getenv("FIVELEAF_ROLE_PROMPT_ARG") == "1" {
			text = os.Args[len(os.Args)-1]
		} else {
			raw, err := io.ReadAll(os.Stdin)
			if err != nil {
				os.Exit(2)
			}
			text = string(raw)
		}
		event := roleRuntimeEvent{Kind: "cli", Text: text, Args: os.Args[2:], Env: os.Getenv("FIVELEAF_ROLE_LITERAL")}
		logEvent(event)
		encoder.Encode(event)
		os.Exit(0)
	}
	respond := func(id json.RawMessage, value any) {
		encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": id, "result": value})
	}
	answer := func(id json.RawMessage, session, text string) {
		encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
			"sessionId": session, "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": text}},
		}})
		respond(id, map[string]string{"stopReason": "end_turn"})
	}
	options := func(current string) []any {
		return []any{map[string]any{"id": "engine", "category": "model", "type": "select", "name": "Model", "currentValue": current,
			"options": []any{map[string]string{"name": "Default", "value": "default"}, map[string]string{"name": "A", "value": "model-a"}, map[string]string{"name": "B", "value": "model-b"}}}}
	}
	thinkingLevels := func(model string) []string {
		if scenario == "thinking-empty" {
			return []string{"", "low", "medium", "high", "max"}
		}
		if model == "model-b" {
			return []string{"off", "low", "high"}
		}
		return []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}
	}
	thinkingOptions := func(model, mode string) []any {
		var values []any
		for _, level := range thinkingLevels(model) {
			name := level
			if level == "" {
				name = "Provider default"
			}
			values = append(values, map[string]string{"name": name, "value": level})
		}
		thought := map[string]any{"id": "thought_level", "category": "thought_level", "name": "Thinking", "type": "select", "currentValue": mode, "options": values}
		if scenario == "thinking-only" {
			return []any{thought}
		}
		return append(options(model), thought)
	}
	updatedOptions := func(current string) []any {
		return []any{map[string]any{"id": "engine", "category": "model", "type": "select", "name": "Model", "currentValue": current,
			"options": []any{map[string]string{"name": "A", "value": "model-a"}, map[string]string{"name": "C", "value": "model-c"}}}}
	}
	count := 0
	authenticated := false
	selected := map[string]string{}
	selectedModes := map[string]string{}
	selectedGenericModes := map[string]string{}
	thinking := strings.HasPrefix(scenario, "thinking")
	thinkingUpdate := func(session string) {
		encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
			"sessionId": session, "update": map[string]any{"sessionUpdate": "current_mode_update", "currentModeId": selectedModes[session]},
		}})
		encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
			"sessionId": session, "update": map[string]any{"sessionUpdate": "config_option_update", "configOptions": thinkingOptions(selected[session], selectedModes[session])},
		}})
	}
	var pendingID json.RawMessage
	var pendingSession, pendingText string
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 4096), 8<<20)
	for scanner.Scan() {
		var request struct {
			ID     json.RawMessage
			Method string
			Params struct {
				SessionID, ConfigID, Value, ModeID string
				Prompt                             []struct{ Type, Text string }
			}
		}
		if json.Unmarshal(scanner.Bytes(), &request) != nil {
			os.Exit(2)
		}
		if request.Method == "" && string(request.ID) == `"role-permission"` {
			answer(pendingID, pendingSession, pendingText)
			pendingID = nil
			continue
		}
		switch request.Method {
		case "initialize":
			auth := []any{}
			if scenario == "auth-model-unavailable" {
				auth = append(auth, map[string]string{"id": "login", "name": "Log in"})
			}
			respond(request.ID, map[string]any{"protocolVersion": 1, "agentCapabilities": map[string]any{}, "authMethods": auth})
		case "authenticate":
			authenticated = true
			respond(request.ID, map[string]any{})
		case "session/new":
			if scenario == "auth-model-unavailable" && !authenticated {
				encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": map[string]any{"code": -32000, "message": "authentication required"}})
				continue
			}
			count++
			id := fmt.Sprintf("role-%d", count)
			selected[id] = "default"
			selectedModes[id] = "ask"
			selectedGenericModes[id] = "ask"
			logEvent(roleRuntimeEvent{Kind: "new", Session: id})
			if scenario == "composer-commands" {
				encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
					"sessionId": id, "update": map[string]any{"sessionUpdate": "available_commands_update", "availableCommands": []any{
						map[string]string{"name": "status", "description": "Show session status"},
						map[string]any{"name": "skill:review", "description": "Review changes", "input": map[string]string{"hint": "file"}},
					}},
				}})
			}
			if scenario == "welcome-on-open" {
				encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
					"sessionId": id, "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "Adapter startup details marker"}},
				}})
			}
			result := map[string]any{"sessionId": id}
			if scenario == "late-startup" {
				result["_meta"] = map[string]any{"piAcp": map[string]string{"startupInfo": "Adapter startup details marker"}}
			}
			if scenario == "mode-resets-model" {
				result["modes"] = map[string]any{"currentModeId": "ask", "availableModes": []any{map[string]string{"id": "ask", "name": "Ask"}, map[string]string{"id": "plan", "name": "Plan"}}}
			}
			if scenario != "missing" && !(scenario == "second-missing" && count == 2) {
				result["configOptions"] = options("default")
				if thinking {
					selectedModes[id] = "medium"
					result["configOptions"] = thinkingOptions("default", "medium")
					var modes []any
					for _, level := range thinkingLevels("default") {
						modes = append(modes, map[string]string{"id": level, "name": "Thinking: " + level})
					}
					result["modes"] = map[string]any{"currentModeId": "medium", "availableModes": modes}
					if scenario == "thinking-mixed" || scenario == "thinking-empty" {
						result["modes"] = map[string]any{"currentModeId": "ask", "availableModes": []any{
							map[string]string{"id": "ask", "name": "Ask"}, map[string]string{"id": "plan", "name": "Plan"},
						}}
					}
				}
				if scenario == "second-model-removed" && count >= 2 {
					result["configOptions"] = []any{map[string]any{"id": "engine", "category": "model", "type": "select", "name": "Model", "currentValue": "model-a",
						"options": []any{map[string]string{"name": "A", "value": "model-a"}}}}
				}
				if scenario == "auth-model-unavailable" {
					result["configOptions"] = []any{map[string]any{"id": "engine", "category": "model", "type": "select", "name": "Model", "currentValue": "model-c",
						"options": []any{map[string]string{"name": "C", "value": "model-c"}}}}
				}
			}
			respond(request.ID, result)
			if scenario == "usage-after-new" {
				go func() {
					time.Sleep(20 * time.Millisecond)
					encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
						"sessionId": id, "update": map[string]any{"sessionUpdate": "usage_update", "used": 0, "size": 128000},
					}})
				}()
			}
		case "session/set_config_option":
			if thinking && request.Params.ConfigID == "thought_level" {
				if !slices.Contains(thinkingLevels(selected[request.Params.SessionID]), request.Params.Value) {
					os.Exit(3)
				}
				if scenario == "thinking-error" && request.Params.Value == "high" {
					encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": map[string]any{"code": -32603, "message": "thinking unavailable"}})
					continue
				}
				mode := request.Params.Value
				if scenario == "thinking-clamp" && mode == "max" {
					mode = "high"
				}
				selectedModes[request.Params.SessionID] = mode
				logEvent(roleRuntimeEvent{Kind: "mode", Session: request.Params.SessionID, Model: selected[request.Params.SessionID], Mode: mode})
				if scenario == "thinking-pending" {
					continue
				}
				thinkingUpdate(request.Params.SessionID)
				respond(request.ID, map[string]any{"configOptions": thinkingOptions(selected[request.Params.SessionID], mode)})
				continue
			}
			logEvent(roleRuntimeEvent{Kind: "model", Session: request.Params.SessionID, Model: request.Params.Value})
			if request.Params.ConfigID != "engine" {
				os.Exit(3)
			}
			if scenario == "setter-fails" || scenario == "second-fails" && count == 2 || scenario == "selection-fails" && request.Params.Value == "model-b" {
				encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "error": map[string]any{"code": -32603, "message": "model unavailable"}})
				continue
			}
			if scenario == "wrong-current-options" && request.Params.Value != "model-a" || scenario == "auth-model-unavailable" {
				current := request.Params.Value
				if current == "model-b" {
					current = "model-a"
				}
				selected[request.Params.SessionID] = current
				respond(request.ID, map[string]any{"configOptions": updatedOptions(current)})
				continue
			}
			selected[request.Params.SessionID] = request.Params.Value
			if scenario == "pi-usage-model" {
				model := request.Params.Value
				size := 960000
				if model == "model-b" {
					size = 1000000
				}
				encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
					"sessionId": request.Params.SessionID, "update": map[string]any{"sessionUpdate": "usage_update", "used": 12000, "size": size},
				}})
			}
			if thinking {
				selectedModes[request.Params.SessionID] = "medium"
				if request.Params.Value == "model-b" {
					selectedModes[request.Params.SessionID] = "low"
				}
				thinkingUpdate(request.Params.SessionID)
				respond(request.ID, map[string]any{"configOptions": thinkingOptions(request.Params.Value, selectedModes[request.Params.SessionID])})
				continue
			}
			respond(request.ID, map[string]any{"configOptions": options(request.Params.Value)})
		case "session/set_mode":
			selected[request.Params.SessionID] = "default"
			if scenario == "thinking-mixed" || scenario == "thinking-empty" {
				selectedGenericModes[request.Params.SessionID] = request.Params.ModeID
				selectedModes[request.Params.SessionID] = "medium"
				logEvent(roleRuntimeEvent{Kind: "generic-mode", Session: request.Params.SessionID, Model: "default", Mode: "medium", GenericMode: request.Params.ModeID})
				encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
					"sessionId": request.Params.SessionID, "update": map[string]any{"sessionUpdate": "current_mode_update", "currentModeId": request.Params.ModeID},
				}})
				thinkingUpdate(request.Params.SessionID)
				respond(request.ID, map[string]any{})
				continue
			}
			selectedModes[request.Params.SessionID] = request.Params.ModeID
			logEvent(roleRuntimeEvent{Kind: "mode", Session: request.Params.SessionID, Model: "default", Mode: request.Params.ModeID})
			respond(request.ID, map[string]any{})
		case "session/prompt":
			if scenario == "usage-cumulative-prompt" {
				encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
					"sessionId": request.Params.SessionID, "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "working"}},
				}})
				encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
					"sessionId": request.Params.SessionID, "update": map[string]any{"sessionUpdate": "usage_update", "used": 17234, "size": 128000},
				}})
				respond(request.ID, map[string]any{
					"stopReason": "end_turn",
					"usage":      map[string]any{"inputTokens": 90000, "outputTokens": 1000, "totalTokens": 91000},
				})
				continue
			}
			if scenario == "usage-after-reply" || scenario == "pi-usage-after-reply" {
				encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
					"sessionId": request.Params.SessionID, "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "reporting context"}},
				}})
				encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
					"sessionId": request.Params.SessionID, "update": map[string]any{"sessionUpdate": "usage_update", "used": 17234, "size": 128000},
				}})
			}
			if scenario == "copilot-tool-preamble" {
				for _, update := range []map[string]any{
					{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "Looking up the fallback"}},
					{"sessionUpdate": "tool_call", "toolCallId": "fixture-read", "title": "Read the requirement", "kind": "read", "status": "completed"},
				} {
					encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": request.Params.SessionID, "update": update}})
				}
				answer(request.ID, request.Params.SessionID, "120秒")
				continue
			}
			if scenario == "late-startup" {
				encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
					"sessionId": request.Params.SessionID, "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "Adapter startup details marker"}},
				}})
			}
			if scenario == "model-notify" {
				selected[request.Params.SessionID] = "model-b"
				encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
					"sessionId": request.Params.SessionID, "update": map[string]any{"sessionUpdate": "config_option_update", "configOptions": options("model-b")},
				}})
			}
			text := ""
			for _, block := range request.Params.Prompt {
				text += block.Text
			}
			logEvent(roleRuntimeEvent{Kind: "prompt", Session: request.Params.SessionID, Model: selected[request.Params.SessionID], Mode: selectedModes[request.Params.SessionID], GenericMode: selectedGenericModes[request.Params.SessionID], Text: text})
			if scenario == "composer-commands" && strings.HasPrefix(text, "/skill:review") {
				encoder.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
					"sessionId": request.Params.SessionID, "update": map[string]any{"sessionUpdate": "available_commands_update", "availableCommands": []any{}},
				}})
			}
			if scenario == "copilot-newline" {
				answer(request.ID, request.Params.SessionID, "\n")
				continue
			}
			if scenario == "copilot-inline" {
				answer(request.ID, request.Params.SessionID, os.Getenv("FIVELEAF_TEST_INLINE_REPLY"))
				continue
			}
			if scenario == "copilot" {
				reply := "Rollback is covered."
				if selected[request.Params.SessionID] == "model-a" {
					reply = "@Reviewer check the rollback plan"
				}
				answer(request.ID, request.Params.SessionID, reply)
				continue
			}
			if scenario == "permission" {
				pendingID, pendingSession, pendingText = slices.Clone(request.ID), request.Params.SessionID, selected[request.Params.SessionID]+" reply: "+text
				encoder.Encode(map[string]any{"jsonrpc": "2.0", "id": "role-permission", "method": "session/request_permission", "params": map[string]any{
					"sessionId": request.Params.SessionID, "toolCall": map[string]string{"toolCallId": "permission", "title": "Role permission"},
					"options": []any{map[string]string{"optionId": "allow", "name": "Allow", "kind": "allow_once"}},
				}})
				continue
			}
			answer(request.ID, request.Params.SessionID, text)
		}
	}
	os.Exit(0)
}

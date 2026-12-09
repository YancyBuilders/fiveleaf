package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"fiveleaf/internal/agents"
)

func TestAgentAppProcess(t *testing.T) {
	mode := os.Getenv("FIVELEAF_AGENT_TEST")
	if mode == "" {
		return
	}
	if mode == "cli" {
		text, _ := io.ReadAll(os.Stdin)
		time.Sleep(20 * time.Millisecond)
		fmt.Printf("%s reply\n%s", os.Getenv("ROUND_MEMBER"), text)
		os.Exit(0)
	}
	enc := json.NewEncoder(os.Stdout)
	scanner := bufio.NewScanner(os.Stdin)
	var count int
	var root string
	for scanner.Scan() {
		var req struct {
			ID     json.RawMessage
			Method string
			Params struct {
				Cwd, SessionID string
				Prompt         []struct{ Type, Text string }
			}
		}
		if json.Unmarshal(scanner.Bytes(), &req) != nil {
			os.Exit(2)
		}
		var result any = map[string]any{}
		switch req.Method {
		case "initialize":
			caps := map[string]any{}
			switch os.Getenv("FIVELEAF_TEST_RESTORE") {
			case "resume":
				caps["sessionCapabilities"] = map[string]any{"resume": map[string]any{}}
			case "load":
				caps["loadSession"] = true
			}
			result = map[string]any{"protocolVersion": 1, "agentCapabilities": caps, "authMethods": []any{}}
		case "session/resume", "session/load":
			if req.Method != "session/"+os.Getenv("FIVELEAF_TEST_RESTORE") || req.Params.SessionID != "source-id" {
				os.Exit(3)
			}
			root = req.Params.Cwd
			if req.Method == "session/load" {
				if os.Getenv("FIVELEAF_TEST_CODEX_REPLAY") == "1" {
					for index, text := range []string{agents.CodexContextHeader, "[user]\nKeep the literal role marker", "later message"} {
						messageID := "c23b010e-582a-4d48-bc7d-0f079528b7d1"
						if index == 2 {
							messageID = "f578a16d-7735-4a16-b9de-50ed99217c78"
						}
						enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{
							"sessionId": req.Params.SessionID, "update": map[string]any{"sessionUpdate": "user_message_chunk",
								"messageId": messageID, "content": map[string]string{"type": "text", "text": text}},
						}})
					}
				} else {
					enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": req.Params.SessionID, "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": "server replay"}}}})
				}
			}
		case "session/new":
			count++
			root = req.Params.Cwd
			result = map[string]string{"sessionId": fmt.Sprintf("test-%d", count)}
		case "session/prompt":
			cwd, _ := os.Getwd()
			text := fmt.Sprintf("session=%s\nprocess=%s\nworkspace=%s\n", req.Params.SessionID, cwd, root)
			for _, block := range req.Params.Prompt {
				text += block.Text
			}
			if strings.Contains(text, "idle-no-progress") {
				select {}
			}
			enc.Encode(map[string]any{"jsonrpc": "2.0", "method": "session/update", "params": map[string]any{"sessionId": req.Params.SessionID, "update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": text}}}})
			result = map[string]string{"stopReason": "end_turn"}
		}
		enc.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}
	os.Exit(0)
}

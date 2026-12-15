package main

import (
	"bufio"
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"fiveleaf/internal/agents"
	"fiveleaf/internal/bg"
)

type usageSnapshot struct {
	updated time.Time
	path    string
	turns   []insightTurn
}

func (history *insightHistory) combined() []insightTurn {
	tracked := make(map[string]bool)
	for _, turn := range history.turns {
		tracked[turn.Source] = true
	}
	result := slices.Clone(history.turns)
	for key, snapshot := range history.imported {
		if !tracked[key] {
			result = append(result, snapshot.turns...)
		}
	}
	return result
}

func (a *app) refreshTranscriptUsage() {
	history := &a.insightHistory
	if history.scanning || !a.sessions.loaded || history.imported != nil && history.scanned == a.sessions.version {
		return
	}
	history.scanning, history.scanned = true, a.sessions.version
	sources, previous := slices.Clone(a.sessions.sessions), history.imported
	bg.Go(func() {
		next := make(map[string]usageSnapshot)
		for _, source := range sources {
			if source.Transcript == "" || source.ID == "" || source.Harness == meetingHistorySource {
				continue
			}
			key := insightKey(string(source.Harness), source.Dir, source.ID)
			cached := previous[key]
			if cached.path != source.Transcript || !cached.updated.Equal(source.Updated) {
				cached = usageSnapshot{source.Updated, source.Transcript, transcriptTurns(source, key)}
			}
			next[key] = cached
		}
		a.post(func() {
			history.imported, history.scanning = next, false
			history.version++
		})
	})
}

type transcriptUsage struct {
	Input     int `json:"input_tokens"`
	Output    int `json:"output_tokens"`
	Cached    int `json:"cached_input_tokens"`
	Read      int `json:"cache_read_input_tokens"`
	Write     int `json:"cache_creation_input_tokens"`
	Reasoning int `json:"reasoning_output_tokens"`
	PiInput   int `json:"input"`
	PiOutput  int `json:"output"`
	PiRead    int `json:"cacheRead"`
	PiWrite   int `json:"cacheWrite"`
}

func (turn *insightTurn) addUsage(usage transcriptUsage) {
	read, write := usage.Read+usage.PiRead, usage.Write+usage.PiWrite
	input := usage.Input + usage.PiInput + read + write
	output := usage.Output + usage.PiOutput
	if input < 0 || output < 0 {
		return
	}
	turn.Input += input
	turn.Output += output
	turn.Tokens += input + output
	turn.Read += min(input, read+usage.Cached)
	turn.Write += write
	turn.CacheInput += input
	turn.Thought += min(output, usage.Reasoning)
}

func transcriptTurns(source agents.Session, key string) []insightTurn {
	info, err := os.Lstat(source.Transcript)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	file, err := os.Open(source.Transcript)
	if err != nil {
		return nil
	}
	defer file.Close()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(nil, 8<<20)
	var turns []insightTurn
	var turn *insightTurn
	var lastTotal int
	seen := make(map[string]bool)
	for scanner.Scan() {
		var entry struct {
			Type, Timestamp string
			Message         struct {
				ID, Role, Model string
				Usage           transcriptUsage
				Content         json.RawMessage
			}
			Payload struct {
				Type, Name, Arguments string
				Info                  struct {
					Last  transcriptUsage `json:"last_token_usage"`
					Total struct {
						Tokens int `json:"total_tokens"`
					} `json:"total_token_usage"`
				}
			}
		}
		if json.Unmarshal(scanner.Bytes(), &entry) != nil {
			continue
		}
		message, payload := entry.Message, entry.Payload
		var parts []struct {
			Type, Name       string
			Input, Arguments json.RawMessage
		}
		if len(message.Content) > 0 && message.Content[0] == '[' {
			_ = json.Unmarshal(message.Content, &parts)
		}
		user := message.Role == "user" && (len(parts) == 0 || parts[0].Type != "tool_result") || payload.Type == "user_message"
		if !user && message.Role != "assistant" && payload.Type != "token_count" && payload.Type != "function_call" {
			continue
		}
		stamp, err := time.Parse(time.RFC3339Nano, entry.Timestamp)
		if err != nil {
			stamp = source.Updated
		}
		if user || turn == nil {
			turns = append(turns, insightTurn{Chat: key, Source: key, Start: stamp, Project: filepath.Base(source.Dir), Provider: cmp.Or(source.Harness.Name(), string(source.Harness))})
			turn = &turns[len(turns)-1]
		}
		turn.Elapsed = max(turn.Elapsed, stamp.Sub(turn.Start))
		if payload.Type == "token_count" {
			total := payload.Info.Total.Tokens
			if total == 0 || total != lastTotal {
				turn.addUsage(payload.Info.Last)
				lastTotal = total
			}
		}
		if payload.Type == "function_call" {
			turn.importTool(payload.Name, json.RawMessage(payload.Arguments))
		}
		if message.Role == "assistant" {
			turn.Model = message.Model
			if message.ID == "" || !seen[message.ID] {
				turn.addUsage(message.Usage)
				seen[message.ID] = true
			}
			for _, part := range parts {
				if part.Type == "tool_use" || part.Type == "toolCall" {
					input := part.Input
					if len(input) == 0 {
						input = part.Arguments
					}
					turn.importTool(part.Name, input)
				}
			}
		}
	}
	return turns
}

func (turn *insightTurn) importTool(name string, input json.RawMessage) {
	switch strings.ToLower(name) {
	case "bash", "exec_command", "shell_command":
		var args struct{ Command, Cmd string }
		_ = json.Unmarshal(input, &args)
		turn.count(0, "Bash")
		if fields := strings.Fields(cmp.Or(args.Command, args.Cmd)); len(fields) > 0 {
			turn.count(2, filepath.Base(fields[0]))
		}
	case "read", "read_file", "skill":
		turn.recordTool(&agentTool{kind: strings.ToLower(name), title: name, rawInput: input})
	default:
		turn.count(0, name)
	}
}

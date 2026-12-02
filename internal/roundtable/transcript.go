package roundtable

import (
	"regexp"
	"strings"
)

var piBanner = regexp.MustCompile(`^pi v[0-9]+\.[0-9]+\.[0-9]+[^\s]*\r?\n---\r?\n`)

// piToolCallDump matches the model's serialized tool-call preamble, for
// example `<tool_calls:x><tool_call:x>read_paths<arg_key:x>paths</arg_key:x>
// ["docs/a.md"]</tool_call:x></tool_calls:x>`. A CLI agent configured without
// tools can echo that dump instead of answering. Treating it as a finding
// would put an unread file into the blackboard.
var piToolCallDump = regexp.MustCompile(`(?s)<tool_calls(?::[^<>]*)?>.*?</tool_calls(?::[^<>]*)?>|<tool_call(?::[^<>]*)?>.*?</tool_call(?::[^<>]*)?>`)

// leadingToolCallPreamble reports whether text starts with a serialized tool
// call and has no prose before it. A reply that narrates before the dump is
// still a reply; only a dump-only answer is discarded.
func leadingToolCallPreamble(text string) bool {
	trimmed := strings.TrimSpace(text)
	return trimmed != "" && piToolCallDump.MatchString(trimmed) && strings.HasPrefix(trimmed, "<tool_call")
}

// visibleAnswer removes a serialized tool-call dump that the model emitted
// instead of a real answer. It does not pretend the hidden tool ran.
func visibleAnswer(text string) string {
	if !leadingToolCallPreamble(text) {
		return text
	}
	cleaned := strings.TrimSpace(piToolCallDump.ReplaceAllString(text, ""))
	return cleaned
}

func legacyPiAnswer(text string) string {
	prefix := piBanner.FindString(text)
	if prefix == "" {
		return text
	}
	rest := strings.TrimLeft(text[len(prefix):], "\r\n")
	seen := false
	for {
		heading, body, _ := strings.Cut(rest, "\n")
		switch strings.TrimSuffix(heading, "\r") {
		case "## Context", "## Skills", "## Prompts", "## Extensions":
		default:
			if !seen {
				return text
			}
			return rest
		}
		items := 0
		for strings.HasPrefix(body, "- ") || strings.HasPrefix(body, "  - ") {
			line, tail, _ := strings.Cut(body, "\n")
			value := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "- "))
			if !piInventoryItem(strings.TrimSpace(heading), value) {
				break
			}
			items++
			body = tail
		}
		if items == 0 {
			return text
		}
		seen = true
		rest = strings.TrimLeft(body, "\r\n")
	}
}

func piInventoryItem(heading, value string) bool {
	path := strings.ReplaceAll(value, `\`, "/")
	switch heading {
	case "## Context":
		return strings.HasSuffix(path, "/AGENTS.md")
	case "## Skills":
		return strings.Contains(path, "/skills/") && strings.HasSuffix(path, ".md")
	case "## Prompts":
		command, ok := strings.CutPrefix(path, "/")
		return ok && command != "" && !strings.ContainsAny(command, "/ \t.")
	case "## Extensions":
		return strings.Contains(path, "/extensions/") && (strings.HasSuffix(path, ".ts") || strings.HasSuffix(path, ".js")) || strings.HasPrefix(path, "npm:") || path == "index.ts"
	}
	return false
}

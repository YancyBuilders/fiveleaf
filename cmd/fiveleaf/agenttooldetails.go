package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

var agentToolInputFields = []struct {
	keys  []string
	paths bool
}{
	{keys: []string{"command", "cmd", "argv", "args"}},
	{keys: []string{"query", "queries", "searchQuery", "search_query", "pattern", "regex", "keyword", "glob", "include"}},
	{keys: []string{"path", "file", "filepath", "file_path", "filePath", "filename", "fileName", "paths", "cwd", "directory", "dir"}, paths: true},
	{keys: []string{"url", "uri", "service", "serviceName", "service_name", "environment", "project", "namespace"}},
}

func agentToolInputScopes(raw json.RawMessage) []map[string]json.RawMessage {
	if len(raw) == 0 || len(raw) > 8*1024 {
		return nil
	}
	var input map[string]json.RawMessage
	if json.Unmarshal(raw, &input) != nil {
		return nil
	}
	scopes := []map[string]json.RawMessage{input}
	for _, key := range []string{"arguments", "action"} {
		var fields map[string]json.RawMessage
		if json.Unmarshal(input[key], &fields) == nil && fields != nil {
			scopes = append(scopes, fields)
		}
	}
	return scopes
}

// agentToolTarget picks the one fact worth reading at a glance. Tool titles
// often repeat the verb ("Run command"), while the command or file is what
// tells two calls apart.
func agentToolTarget(raw json.RawMessage) (string, string) {
	scopes := agentToolInputScopes(raw)
	for _, group := range []struct {
		kind string
		keys []string
	}{
		{"command", []string{"command", "cmd", "argv"}},
		{"query", []string{"pattern", "query", "searchQuery", "search_query", "regex", "keyword", "glob"}},
		{"path", []string{"path", "file", "filepath", "file_path", "filePath", "filename", "fileName"}},
		{"url", []string{"url", "uri"}},
	} {
		for _, fields := range scopes {
			for _, key := range group.keys {
				values := agentToolInputValues(fields[key])
				if len(values) == 0 || strings.TrimSpace(values[0]) == "" {
					continue
				}
				if group.kind == "command" {
					return strings.Join(values, " "), group.kind
				}
				return values[0], group.kind
			}
		}
	}
	return "", ""
}

func agentToolReadRange(raw json.RawMessage, line int) string {
	for _, fields := range agentToolInputScopes(raw) {
		positive := func(keys ...string) int {
			for _, key := range keys {
				value, err := strconv.Atoi(string(fields[key]))
				if err == nil && value > 0 {
					return value
				}
			}
			return 0
		}
		first := positive("start_line", "startLine", "line")
		last, limit := positive("end_line", "endLine"), positive("limit")
		if first == 0 && last == 0 && limit == 0 && len(fields["offset"]) == 0 {
			continue
		}
		if first == 0 {
			first = line
		}
		if first == 0 {
			first = positive("offset")
		}
		if first > 0 {
			if last == 0 && limit > 0 && limit-1 <= math.MaxInt-first {
				last = first + (limit - 1)
			}
			return agentLineRange(first, last)
		}
	}
	if line > 0 {
		return strconv.Itoa(line)
	}
	return ""
}

type agentToolHeading struct {
	summary, target, kind string
}

func (a *app) toolHeading(tool *agentTool, label, title string) agentToolHeading {
	heading := agentToolHeading{target: tool.target, kind: tool.targetKind}
	if heading.target == "" {
		heading.target, heading.kind = agentToolTarget(tool.rawInput)
	}
	if len(tool.changes) > 0 && label == "Edit" {
		heading.target, heading.kind = tool.changes[0].path, "path"
		heading.summary = tool.summarizeChanges().target
		if tool.target == "" && len(tool.changes) == 1 && strings.HasSuffix(title, " "+filepath.Base(heading.target)) && !strings.HasPrefix(title, label+" ") {
			heading.summary = strings.TrimSuffix(title, filepath.Base(heading.target)) + heading.summary
		}
		return heading
	}
	if heading.target == "" && len(tool.locations) > 0 {
		heading.target, heading.kind = tool.locations[0].Path, "path"
	}
	if heading.target == "" {
		heading.summary = strings.TrimSpace(title)
		if strings.EqualFold(heading.summary, label) {
			heading.summary = ""
		} else if strings.HasPrefix(strings.ToLower(heading.summary), strings.ToLower(label)+" ") {
			heading.summary = strings.TrimSpace(heading.summary[len(label):])
		}
		return heading
	}
	heading.summary = agentToolTargetLabel(heading.target, heading.kind)
	if heading.kind == "path" {
		line := 0
		for _, location := range tool.locations {
			if location.Line != nil && a.relPath(location.Path) == a.relPath(heading.target) {
				line = *location.Line
				break
			}
		}
		if label == "Read" {
			if span := agentToolReadRange(tool.rawInput, line); span != "" {
				heading.summary += ":" + span
			}
		} else if line > 0 {
			heading.summary += ":" + strconv.Itoa(line)
		}
	}
	return heading
}

func (a *app) agentToolInputSummary(tool *agentTool) string {
	return a.toolInputs(tool, agentToolHeading{})
}

func (a *app) toolInputs(tool *agentTool, heading agentToolHeading) string {
	const maxLines = 12
	var lines []string
	shownPath := func(path string) bool {
		if heading.kind != "path" {
			return false
		}
		if a.relPath(path) == a.relPath(heading.target) {
			return true
		}
		for _, change := range tool.changes {
			if a.relPath(path) == a.relPath(change.path) {
				return true
			}
		}
		return false
	}
	add := func(text string) {
		if text = strings.TrimSpace(text); text == "" || len(lines) == maxLines {
			return
		}
		line, clipped := agentVisibleText(text, 1024)
		if clipped {
			line += "…"
		}
		if !slices.Contains(lines, line) {
			lines = append(lines, line)
		}
	}
	for _, fields := range agentToolInputScopes(tool.rawInput) {
		for _, group := range agentToolInputFields {
			for _, key := range group.keys {
				values := agentToolInputValues(fields[key])
				if heading.kind == "command" && (key == "command" || key == "cmd" || key == "argv") && len(values) > 1 {
					values = []string{strings.Join(values, " ")}
				}
				for _, value := range values {
					if group.paths && value != "" {
						if shownPath(value) {
							continue
						}
						value = a.relPath(value)
					} else if value == heading.summary && len(value) <= 64 && !strings.ContainsAny(value, "\r\n") {
						continue
					}
					add(value)
				}
			}
		}
	}
	for _, location := range tool.locations[:min(len(tool.locations), maxLines)] {
		if location.Path == "" || shownPath(location.Path) {
			continue
		}
		label := a.relPath(location.Path)
		if location.Line != nil {
			label += ":" + strconv.Itoa(*location.Line)
		}
		add(label)
	}
	if len(lines) == 0 && heading.kind != "path" {
		for _, change := range tool.changes[:min(len(tool.changes), maxLines)] {
			if change.path != "" {
				add(a.relPath(change.path))
			}
		}
	}
	return strings.Join(lines, "\n")
}

func agentToolInputValues(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return []string{text}
	}
	var values []string
	if json.Unmarshal(raw, &values) == nil {
		return values
	}
	return nil
}

func (tool *agentTool) outputText() string {
	for _, text := range []string{tool.text, tool.terminalOutput.String(), tool.rawOutput, tool.progressOutput.String()} {
		if strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}

func formatAgentToolOutput(value any) string {
	if raw, ok := value.(json.RawMessage); ok {
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if decoder.Decode(&value) != nil {
			return ""
		}
	}
	var output bytes.Buffer
	appendAgentToolValue(&output, value, "", 0)
	return output.String()
}

func appendAgentToolValue(output *bytes.Buffer, value any, label string, depth int) {
	const maxDepth = 8
	if value == nil || output.Len() >= agentTextLimit || depth > maxDepth {
		return
	}
	prefix := strings.Repeat("  ", depth)
	if label != "" {
		prefix += label + ": "
	}
	write := func(text string) {
		writeAgentToolOutput(output, prefix, text)
	}
	children := func() int {
		if label == "" {
			return depth
		}
		writeAgentToolOutput(output, "", strings.TrimSuffix(prefix, " "))
		return depth + 1
	}
	switch value := value.(type) {
	case string:
		if strings.TrimSpace(value) != "" {
			write(value)
		}
	case bool:
		write(strconv.FormatBool(value))
	case float64:
		write(strconv.FormatFloat(value, 'g', -1, 64))
	case json.Number:
		write(value.String())
	case []any:
		if len(value) == 0 {
			return
		}
		start := output.Len()
		depth = children()
		contentStart := output.Len()
		for _, entry := range value {
			appendAgentToolValue(output, entry, "", depth)
		}
		if contentStart == output.Len() {
			output.Truncate(start)
		}
	case map[string]any:
		kind, _ := value["type"].(string)
		switch kind {
		case "text":
			appendAgentToolValue(output, value["text"], label, depth)
			return
		case "image", "audio", "resource_link":
			uri, _ := value["uri"].(string)
			name, _ := value["name"].(string)
			if resource := agentToolResourceLabel(uri, name); resource != "" {
				write(resource)
			} else if mime, _ := value["mimeType"].(string); mime != "" {
				write(mime)
			}
			return
		}
		if len(value) == 0 {
			return
		}
		start := output.Len()
		depth = children()
		contentStart := output.Len()
		_, imageResult := value["revisedPrompt"]
		for _, key := range slices.Sorted(maps.Keys(value)) {
			if key != "_meta" && key != "blob" && !(imageResult && key == "result") {
				appendAgentToolValue(output, value[key], key, depth)
			}
		}
		if contentStart == output.Len() {
			output.Truncate(start)
		}
	}
}

func writeAgentToolOutput(output *bytes.Buffer, prefix, text string) {
	if output.Len() > 0 {
		output.WriteByte('\n')
	}
	prefix, _ = agentVisibleText(prefix, min(1024, agentTextLimit-output.Len()))
	output.WriteString(prefix)
	text, _ = agentVisibleText(text, agentTextLimit-output.Len())
	output.WriteString(text)
}

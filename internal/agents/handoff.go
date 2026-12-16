package agents

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	handoffReadLimit    = 2 << 20
	handoffTextLimit    = 96 << 10
	handoffMessageText  = 24 << 10
	handoffMessageLimit = 96
)

type HandoffMessage struct {
	Role, Text, Phase string
}

type Handoff struct {
	Messages   []HandoffMessage
	Activities []HandoffActivity
	Truncated  bool
}

type HandoffActivity struct {
	Thought                  string
	After                    int
	ID, Name, Status, Output string
	Started, Finished        time.Time
}

type handoffEnvelope struct {
	CallID                           string `json:"call_id"`
	Name, Status                     string
	Output                           json.RawMessage
	Summary                          json.RawMessage
	Timestamp                        json.RawMessage
	ToolCallID                       string
	IsError                          bool
	Type, Role, Channel, Text, Phase string
	ID, ParentID                     string
	Content, Message, Payload        json.RawMessage
	Messages                         []json.RawMessage
	IsMeta, IsSidechain              bool
}

type handoffEntry struct {
	activity *HandoffActivity
	HandoffMessage
	origin           byte
	digest           [32]byte
	id               string
	dropped          bool
	firstCodexPrompt bool
}

type handoffReader struct {
	entries              []handoffEntry
	truncated            bool
	pi                   bool
	parents              map[string]string
	leaf                 string
	source               Session
	codexMetadataSeen    bool
	firstCodexPromptSeen bool
}

func ReadHandoff(session Session) (Handoff, error) {
	return readHistory(session, false)
}

func ReadHistory(session Session) (Handoff, error) {
	return readHistory(session, true)
}

func readHistory(session Session, display bool) (Handoff, error) {
	if session.Transcript == "" {
		return Handoff{}, errors.New("this session has no transcript")
	}
	info, err := os.Stat(session.Transcript)
	if err != nil {
		return Handoff{}, fmt.Errorf("read session transcript: %w", err)
	}
	if !info.Mode().IsRegular() {
		return Handoff{}, errors.New("the session transcript is not a regular file")
	}
	file, err := os.Open(session.Transcript)
	if err != nil {
		return Handoff{}, fmt.Errorf("open session transcript: %w", err)
	}
	defer file.Close()
	info, err = file.Stat()
	if err != nil {
		return Handoff{}, fmt.Errorf("read session transcript: %w", err)
	}
	if !info.Mode().IsRegular() {
		return Handoff{}, errors.New("the session transcript is not a regular file")
	}
	reader := handoffReader{pi: session.Harness == Pi || session.Harness == OMP, parents: map[string]string{}, source: session}
	if session.Harness == DSH {
		decoder, err := dshDecoder(file)
		if err != nil {
			return Handoff{}, err
		}
		defer decoder.Close()
		if err := reader.readLines(decoder); err != nil {
			return Handoff{}, err
		}
	} else if info.Size() <= handoffReadLimit {
		data, readErr := io.ReadAll(io.LimitReader(file, handoffReadLimit+1))
		if readErr != nil {
			return Handoff{}, fmt.Errorf("read session transcript: %w", readErr)
		}
		if len(data) > handoffReadLimit {
			data = data[:handoffReadLimit]
			reader.truncated = true
			data = handoffCompleteHead(data)
		}
		reader.read(data)
	} else if display && info.Size() <= historyReadLimit && (session.Harness == Codex || session.Harness == Claude || reader.pi) {
		if err := reader.readLines(file); err != nil {
			return Handoff{}, err
		}
	} else {
		reader.truncated = true
		head := make([]byte, handoffReadLimit/2-1)
		count, readErr := file.ReadAt(head, 0)
		if readErr != nil && readErr != io.EOF {
			return Handoff{}, fmt.Errorf("read session transcript: %w", readErr)
		}
		reader.read(handoffCompleteHead(head[:count]))
		reader.firstCodexPromptSeen = true
		tail := make([]byte, handoffReadLimit/2)
		tailOffset := info.Size() - int64(len(tail))
		count, readErr = file.ReadAt(tail, tailOffset)
		if readErr != nil && readErr != io.EOF {
			return Handoff{}, fmt.Errorf("read session transcript: %w", readErr)
		}
		tail = tail[:count]
		var boundary [1]byte
		_, readErr = file.ReadAt(boundary[:], tailOffset-1)
		if readErr != nil && readErr != io.EOF {
			return Handoff{}, fmt.Errorf("read session transcript: %w", readErr)
		}
		if boundary[0] == '\n' {
			reader.read(tail)
		} else if newline := bytes.IndexByte(tail, '\n'); newline >= 0 {
			reader.read(tail[newline+1:])
		}
	}
	result := reader.finish(display)
	if len(result.Messages) == 0 {
		return result, errors.New("the transcript contains no readable conversation messages")
	}
	return result, nil
}

const historyReadLimit = 32 << 20

func (reader *handoffReader) readLines(input io.Reader) error {
	limited := &io.LimitedReader{R: input, N: historyReadLimit + 1}
	stream := bufio.NewReader(limited)
	var line []byte
	for {
		part, err := stream.ReadSlice('\n')
		if len(line) <= handoffReadLimit {
			line = append(line, part...)
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if limited.N == 0 {
			reader.truncated = true
			break
		}
		if err != nil && err != io.EOF {
			return err
		}
		if len(line) > handoffReadLimit {
			reader.truncated = true
		} else if len(bytes.TrimSpace(line)) != 0 {
			if reader.source.Harness == DSH {
				reader.dshRecord(line)
			} else {
				reader.read(line)
			}
		}
		line = line[:0]
		if err == io.EOF {
			break
		}
	}
	return nil
}

func handoffCompleteHead(data []byte) []byte {
	if newline := bytes.LastIndexByte(data, '\n'); newline >= 0 {
		return data[:newline+1]
	}
	return nil
}

func (reader *handoffReader) read(data []byte) {
	data = bytes.TrimSpace(data)
	if len(data) == 0 {
		return
	}
	if json.Valid(data) {
		reader.record(data, 0)
		return
	}
	for line := range bytes.SplitSeq(data, []byte{'\n'}) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		if !json.Valid(line) {
			reader.truncated = true
			continue
		}
		reader.record(line, 0)
	}
}

func (reader *handoffReader) record(data []byte, depth int) {
	if depth > 8 {
		reader.truncated = true
		return
	}
	data = bytes.TrimSpace(data)
	if len(data) > 0 && data[0] == '[' {
		var messages []json.RawMessage
		if json.Unmarshal(data, &messages) == nil {
			for _, message := range messages {
				reader.record(message, depth+1)
			}
		}
		return
	}
	var envelope handoffEnvelope
	if json.Unmarshal(data, &envelope) != nil || envelope.IsMeta || envelope.IsSidechain {
		return
	}
	if reader.pi && envelope.ID != "" && envelope.Type != "session" {
		reader.parents[envelope.ID] = envelope.ParentID
		reader.leaf = envelope.ID
	}
	switch envelope.Type {
	case "session_meta":
		if reader.source.Harness == Codex && reader.source.Originator == "" && !reader.codexMetadataSeen {
			reader.codexMetadataSeen = true
			var metadata struct{ ID, Originator string }
			if json.Unmarshal(envelope.Payload, &metadata) == nil && metadata.ID != "" && (reader.source.ID == "" || reader.source.ID == metadata.ID) {
				reader.source.Originator = metadata.Originator
			}
		}
	case "response_item":
		var message handoffEnvelope
		if json.Unmarshal(envelope.Payload, &message) != nil {
			return
		}
		if message.Type == "message" {
			reader.message(message, 'r', "")
			return
		}
		if reader.source.Harness != Codex || message.Channel != "" || message.IsMeta || message.IsSidechain {
			return
		}
		var timestamp time.Time
		_ = json.Unmarshal(envelope.Timestamp, &timestamp)
		switch message.Type {
		case "function_call", "custom_tool_call":
			reader.startTool("", message.CallID, message.Name, timestamp)
		case "function_call_output", "custom_tool_call_output":
			output := handoffOutput(message.Output)
			failed := message.Status == "failed"
			for _, line := range strings.SplitN(output, "\n", 7) {
				if line == "Output:" {
					break
				}
				if code, ok := strings.CutPrefix(line, "Process exited with code "); ok {
					failed = code != "0"
					break
				}
			}
			reader.endTool("", message.CallID, output, failed, timestamp)
		case "reasoning":
			var summary []transcriptTextPart
			if json.Unmarshal(message.Summary, &summary) == nil {
				for _, part := range summary {
					if part.Type == "summary_text" {
						reader.addThought(part.Text, 'r', "")
					}
				}
			}
		}
	case "event_msg":
		var event struct{ Type, Message, Text string }
		if json.Unmarshal(envelope.Payload, &event) != nil {
			return
		}
		role := ""
		switch event.Type {
		case "agent_reasoning":
			if reader.source.Harness == Codex {
				reader.addThought(event.Text, 'e', "")
			}
		case "user_message":
			role = "user"
		case "agent_message":
			role = "assistant"
		}
		if role != "" {
			var decoded string
			if role == "user" {
				decoded = reader.source.decodedCodexPrompt(event.Message, 0)
			}
			reader.add(HandoffMessage{Role: role, Text: event.Message}, 'e', "", decoded)
		}
	case "", "message", "user", "assistant":
		if len(envelope.Message) > 0 {
			var message handoffEnvelope
			if json.Unmarshal(envelope.Message, &message) == nil {
				if message.Role == "" && (envelope.Type == "user" || envelope.Type == "assistant") {
					message.Role = envelope.Type
				}
				message.Timestamp = envelope.Timestamp
				reader.message(message, 0, envelope.ID)
			}
		} else {
			if envelope.Role == "" && (envelope.Type == "user" || envelope.Type == "assistant") {
				envelope.Role = envelope.Type
			}
			reader.message(envelope, 0, envelope.ID)
		}
		for _, message := range envelope.Messages {
			reader.record(message, depth+1)
		}
	}
}

func (reader *handoffReader) addThought(text string, origin byte, id string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if origin != 0 {
		for index := len(reader.entries) - 1; index >= 0; index-- {
			previous := &reader.entries[index]
			if previous.activity == nil {
				break
			}
			if previous.origin != 0 && previous.origin != origin && previous.activity.Thought == text {
				previous.origin = 0
				return
			}
		}
	}
	reader.entries = append(reader.entries, handoffEntry{id: id, origin: origin, activity: &HandoffActivity{Thought: text}})
}

func handoffOutput(content json.RawMessage) string {
	var text string
	if json.Unmarshal(content, &text) == nil {
		return text
	}
	var parts []transcriptTextPart
	if json.Unmarshal(content, &parts) != nil {
		return ""
	}
	var output []string
	for _, part := range parts {
		if part.Type == "text" || part.Type == "output_text" {
			output = append(output, part.Text)
		}
	}
	return strings.Join(output, "\n")
}

func (reader *handoffReader) startTool(id, callID, name string, timestamp time.Time) {
	if callID == "" || name == "" {
		return
	}
	call := &HandoffActivity{ID: callID, Name: name, Started: timestamp, Status: "incomplete"}
	reader.entries = append(reader.entries, handoffEntry{id: id, activity: call})
}

func (reader *handoffReader) endTool(id, callID, output string, failed bool, timestamp time.Time) {
	if callID == "" {
		return
	}
	result := &HandoffActivity{ID: callID, Finished: timestamp, Status: "completed", Output: output}
	if failed {
		result.Status = "failed"
	}
	reader.entries = append(reader.entries, handoffEntry{id: id, activity: result})
}

func (reader *handoffReader) activities(message handoffEnvelope, id string) bool {
	if message.Role != "assistant" && message.Role != "user" && message.Role != "toolResult" {
		return false
	}
	var timestamp time.Time
	_ = json.Unmarshal(message.Timestamp, &timestamp)
	if message.Role == "toolResult" {
		reader.endTool(id, message.ToolCallID, handoffOutput(message.Content), message.IsError, timestamp)
		return true
	}
	type activityPart struct {
		ToolUseID                      string `json:"tool_use_id"`
		IsError                        bool   `json:"is_error"`
		Content                        json.RawMessage
		Type, ID, Name, Text, Thinking string
		Redacted                       bool
	}
	var parts []activityPart
	if json.Unmarshal(message.Content, &parts) != nil {
		return false
	}
	if message.Role == "user" {
		for _, part := range parts {
			if part.Type == "tool_result" || part.Type == "advisor_tool_result" {
				reader.endTool(id, part.ToolUseID, handoffOutput(part.Content), part.IsError, timestamp)
			}
		}
		return false
	}
	if reader.source.Harness != DSH && !slices.ContainsFunc(parts, func(part activityPart) bool {
		return part.Type == "thinking" || part.Type == "toolCall" || part.Type == "tool_use" || part.Type == "server_tool_use"
	}) {
		return false
	}
	for _, part := range parts {
		switch part.Type {
		case "text", "input_text", "output_text":
			reader.add(HandoffMessage{Role: "assistant", Text: part.Text}, 0, id, "")
		case "thinking":
			if !part.Redacted {
				reader.addThought(part.Thinking, 0, id)
			}
		case "reasoning":
			if reader.source.Harness == DSH && !part.Redacted {
				reader.addThought(part.Text, 0, id)
			}
		case "toolCall", "tool_use", "server_tool_use":
			reader.startTool(id, part.ID, part.Name, timestamp)
		}
	}
	return true
}

func (reader *handoffReader) message(message handoffEnvelope, origin byte, id string) {
	if message.IsMeta || message.IsSidechain || message.Channel == "analysis" || message.Channel == "summary" {
		return
	}
	if origin == 0 && message.Channel == "" && reader.source.Harness != Codex && reader.activities(message, id) {
		return
	}
	if message.Role != "user" && message.Role != "assistant" {
		return
	}
	var text, decoded string
	var parts []transcriptTextPart
	if len(message.Content) > 0 {
		if json.Unmarshal(message.Content, &text) != nil {
			if json.Unmarshal(message.Content, &parts) != nil {
				return
			}
			var texts []string
			for _, part := range parts {
				if part.Type == "text" || part.Type == "input_text" || part.Type == "output_text" {
					if len(parts) == 1 && message.Role == "user" && reader.source.fiveLeafCodex() {
						text = part.Text
					} else if cleaned := handoffCleanText(part.Text); cleaned != "" {
						texts = append(texts, cleaned)
					}
				}
			}
			if len(texts) > 0 {
				text = strings.Join(texts, "\n\n")
			}
		}
	} else {
		text = message.Text
	}
	if origin == 'r' && message.Role == "user" {
		if len(parts) == 0 {
			decoded = reader.source.decodedCodexPrompt(text, 0)
		} else {
			decoded = reader.source.decodeCodexPromptParts(parts)
			if decoded != "" && len(parts) == 2 {
				text = parts[0].Text + parts[1].Text
			}
		}
	}
	public := HandoffMessage{Role: message.Role, Text: text}
	if reader.source.Harness == Codex && origin == 'r' && public.Role == "assistant" {
		switch message.Phase {
		case "commentary", "final_answer":
			public.Phase = message.Phase
		}
	}
	reader.add(public, origin, id, decoded)
}

func handoffCleanText(text string) string {
	text = strings.TrimSpace(strings.ToValidUTF8(text, ""))
	for _, prefix := range []string{
		"# AGENTS.md instructions", "<environment_context>", "<INSTRUCTIONS>",
		"<turn_aborted>", "<permissions instructions>", "<system-reminder>",
		"<system_reminder>", "<user_instructions>", "<ide_opened_file>",
		"<local-command-caveat>", "<local-command-stdout>", "<command-name>",
	} {
		if strings.HasPrefix(text, prefix) {
			return ""
		}
	}
	if strings.HasPrefix(text, "# Files mentioned by the user:") {
		if _, request, found := strings.Cut(text, "## My request:"); found {
			text = strings.TrimSpace(request)
		}
	}
	return text
}

func (reader *handoffReader) add(message HandoffMessage, origin byte, id, decoded string) {
	role, text := message.Role, message.Text
	if reader.source.Harness == Pi && role == "user" {
		text = piUserText(text)
	}
	cleaned := handoffCleanText(text)
	if cleaned == "" {
		return
	}
	fiveLeafUser := role == "user" && reader.source.fiveLeafCodex()
	firstCodexPrompt := fiveLeafUser && !reader.firstCodexPromptSeen
	if !fiveLeafUser || cleaned != strings.TrimSpace(text) {
		text = cleaned
	}
	digest := sha256.Sum256([]byte(cleaned))
	if origin != 0 {
		for previous := len(reader.entries) - 1; previous >= max(0, len(reader.entries)-8); previous-- {
			entry := &reader.entries[previous]
			if entry.dropped {
				continue
			}
			if entry.Role != role {
				break
			}
			if entry.origin == 0 || entry.origin == origin || entry.digest != digest {
				continue
			}
			if origin == 'e' {
				entry.origin = 0
				return
			}
			entry.dropped = true
			firstCodexPrompt = entry.firstCodexPrompt
			origin = 0
			break
		}
	}
	if firstCodexPrompt {
		reader.firstCodexPromptSeen = true
		if decoded != "" {
			text = decoded
		}
	}
	if len(text) > handoffMessageText {
		reader.truncated = true
		text = handoffShorten(text, handoffMessageText)
	}
	message.Text = text
	reader.entries = append(reader.entries, handoffEntry{
		HandoffMessage: message, origin: origin, digest: digest, id: id, firstCodexPrompt: firstCodexPrompt,
	})
}

func handoffShorten(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	const gap = "\n[…]\n"
	budget := limit - len(gap)
	start, end := budget/3, len(text)-(budget-budget/3)
	for start > 0 && !utf8.RuneStart(text[start]) {
		start--
	}
	for end < len(text) && !utf8.RuneStart(text[end]) {
		end++
	}
	return text[:start] + gap + text[end:]
}

func (reader *handoffReader) finish(display bool) Handoff {
	var active map[string]bool
	if reader.pi && reader.leaf != "" {
		active = map[string]bool{}
		for current := reader.leaf; current != "" && !active[current]; current = reader.parents[current] {
			active[current] = true
		}
	}
	var messages []HandoffMessage
	var activities []HandoffActivity
	pending := map[string]int{}
	for _, entry := range reader.entries {
		if entry.dropped {
			continue
		}
		if active != nil && entry.id != "" && !active[entry.id] {
			if !reader.truncated || len(messages) > 0 || entry.Role != "user" {
				continue
			}
		}
		if activity := entry.activity; activity != nil {
			if activity.Name != "" || activity.Thought != "" {
				activity.After = len(messages)
				if activity.Name != "" {
					pending[activity.ID] = len(activities)
				}
				activities = append(activities, *activity)
			} else if index, ok := pending[activity.ID]; ok {
				call := &activities[index]
				call.Output, call.Status, call.Finished = activity.Output, activity.Status, activity.Finished
				delete(pending, activity.ID)
			}
			continue
		}
		messages = append(messages, entry.HandoffMessage)
	}
	firstUser := slices.IndexFunc(messages, func(message HandoffMessage) bool { return message.Role == "user" })
	if display && firstUser >= 0 {
		result := Handoff{Messages: messages[firstUser:], Truncated: reader.truncated}
		for _, activity := range activities {
			if activity.After > firstUser {
				activity.After -= firstUser
				result.Activities = append(result.Activities, activity)
			}
		}
		return result
	}
	result := (Handoff{Messages: messages, Truncated: reader.truncated}).Context()
	removed := len(messages) - len(result.Messages)
	for _, activity := range activities {
		if activity.After <= removed {
			continue
		}
		activity.After -= removed
		result.Activities = append(result.Activities, activity)
	}
	return result
}

func (history Handoff) Context() Handoff {
	messages := history.Messages
	firstUser := slices.IndexFunc(messages, func(message HandoffMessage) bool { return message.Role == "user" })
	result := Handoff{Truncated: history.Truncated}
	remaining := handoffTextLimit
	if firstUser >= 0 {
		remaining -= len(messages[firstUser].Text)
	}
	var recent []HandoffMessage
	for index := len(messages) - 1; index >= 0; index-- {
		if index == firstUser {
			break
		}
		message := messages[index]
		if len(recent) >= handoffMessageLimit-1 || len(message.Text) > remaining {
			result.Truncated = true
			break
		}
		remaining -= len(message.Text)
		recent = append(recent, message)
	}
	if firstUser >= 0 {
		result.Messages = append(result.Messages, messages[firstUser])
	}
	slices.Reverse(recent)
	result.Messages = append(result.Messages, recent...)
	return result
}

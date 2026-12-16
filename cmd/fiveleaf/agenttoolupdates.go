package main

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"fiveleaf/internal/acp"
	sdk "github.com/coder/acp-go-sdk"
)

func (h *agentHandler) addAgentTool(session, childID string, call *sdk.SessionUpdateToolCall) {
	patch := &sdk.SessionToolCallUpdate{
		ToolCallId: call.ToolCallId, Title: &call.Title, Content: call.Content, Locations: call.Locations,
		RawInput: call.RawInput, RawOutput: call.RawOutput, Meta: call.Meta,
	}
	if call.Kind != "" {
		patch.Kind = &call.Kind
	}
	if call.Status != "" {
		patch.Status = &call.Status
	}
	h.patchAgentTool(session, childID, patch)
}

func agentUpdateMetaString(meta map[string]any, key string) string {
	if meta == nil {
		return ""
	}
	value, _ := meta[key].(string)
	return value
}

func (h *agentHandler) patchAgentTool(session, childID string, patch *sdk.SessionToolCallUpdate) {
	id := string(patch.ToolCallId)
	if id == "" {
		return
	}
	var input json.RawMessage
	if patch.RawInput != nil {
		input, _ = json.Marshal(patch.RawInput)
	}
	output := formatAgentToolOutput(patch.RawOutput)
	text, changes := agentToolContent(patch.Content)
	sources := chatToolSourcePatch(patch.Locations, patch.Content)
	terminal := agentToolOutputDelta(patch.Meta, "terminal_output_delta")
	if terminal == "" {
		terminal = agentToolOutputDelta(patch.Meta, "terminal_output")
	}
	progress := agentToolOutputDelta(patch.Meta, "mcp_output_delta")
	if patch.RawOutput == nil {
		if exit, ok := patch.Meta["terminal_exit"].(map[string]any); ok && exit["exit_code"] != nil {
			output = formatAgentToolOutput(map[string]any{"exit_code": exit["exit_code"]})
		}
	}
	h.post(func() {
		a, chat := h.workspace(), h.state()
		if chat.sessionID != "" && chat.sessionID != session {
			return
		}
		if childID == "" {
			chat.finishReasoning()
		}
		child := chat.ensureSubagent(cmp.Or(childID, agentUpdateMetaString(patch.Meta, "fiveleaf_subagent")))
		var tool *agentTool
		tools := chat.tools
		if child != nil {
			tools = child.tools
		}
		for _, previous := range tools {
			if previous != nil && previous.id == id && previous.sessionID == session && previous.generation == h.generation && previous.subagent == child {
				tool = previous
				break
			}
		}
		if tool == nil {
			tool = &agentTool{id: id, sessionID: session, generation: h.generation, turn: chat.turn, status: "pending", startedAt: time.Now(), subagent: child}
			chat.tools = append(chat.tools, tool)
			if child != nil {
				child.finishThought()
				child.tools = append(child.tools, tool)
			} else {
				chat.messages = append(chat.messages, &agentMessage{role: "tool", tool: tool})
			}
		}
		previousStatus, previousChanges := tool.status, tool.changes
		if patch.Title != nil {
			tool.title = *patch.Title
		}
		if patch.Kind != nil {
			tool.kind = string(*patch.Kind)
		}
		if patch.Status != nil {
			status := string(*patch.Status)
			if status != tool.status {
				tool.status = status
				if status != "pending" && status != "in_progress" && tool.finishedAt.IsZero() {
					tool.finishedAt = time.Now()
				}
				if status == "pending" || status == "in_progress" {
					tool.finishedAt = time.Time{}
				}
			}
		}
		if input != nil {
			tool.rawInput = input
			if child == nil && tool.kind == "other" && tool.title == "wait" && len(chat.subagents) > 0 {
				var routing struct {
					SenderThreadID    string          `json:"senderThreadId"`
					ReceiverThreadIDs []string        `json:"receiverThreadIds"`
					AgentStates       json.RawMessage `json:"agentsStates"`
				}
				if json.Unmarshal(input, &routing) == nil && routing.ReceiverThreadIDs != nil && routing.AgentStates != nil &&
					(routing.SenderThreadID != "" || len(routing.ReceiverThreadIDs) > 0) {
					tool.coordinatesChildren = slices.ContainsFunc(chat.subagents, func(worker *agentSubagent) bool {
						return worker != nil && worker.turn == tool.turn && worker.generation == tool.generation && worker.sessionID == session
					})
				}
			}
		}
		if patch.RawOutput != nil || output != "" {
			tool.rawOutput = output
		}
		if patch.Locations != nil {
			tool.locations = make([]agentLocation, len(patch.Locations))
			for index, location := range patch.Locations {
				tool.locations[index] = agentLocation{Path: location.Path, Line: location.Line}
			}
		}
		if input != nil || patch.Locations != nil {
			tool.target, tool.targetKind = agentToolTarget(tool.rawInput)
		}
		if patch.Content != nil {
			tool.text = text
			if !tool.editorWrite {
				tool.changes, tool.changeSummary = changes, nil
			}
		}
		if progress != "" && tool.progressOutput.Len() != 0 {
			tool.progressOutput.append("\n")
		}
		tool.progressOutput.append(progress)
		tool.terminalOutput.append(terminal)
		if session != "" && session == chat.sessionID {
			chat.sources.updateTool(tool, sources)
			if child == nil && !h.meeting && chat.busy {
				chat.replyBoundary = len(chat.messages)
			}
		}
		for _, permission := range chat.permissions {
			fillChatPermission(chat, permission)
		}
		if h.toolChanged != nil {
			h.toolChanged(tool)
		}
		if !tool.editorWrite && (previousStatus != tool.status || !slices.Equal(previousChanges, tool.changes)) {
			h.previewAgentEdits(tool)
		}
		a.gitChanged()
	})
}

func agentToolOutputDelta(meta map[string]any, key string) string {
	fields, _ := meta[key].(map[string]any)
	text, _ := fields["data"].(string)
	return text
}

func agentSubagentUpdate(update acp.Update) *agentSubagent {
	m := agentSubagentPayload(update)
	if kind, _ := m["sessionUpdate"].(string); kind != "subagent_update" {
		return nil
	}
	id, _ := m["sessionId"].(string)
	if id == "" {
		return nil
	}
	title, _ := m["title"].(string)
	description, _ := m["description"].(string)
	state, _ := m["state"].(map[string]any)
	status, _ := state["state"].(string)
	if status == "idle" {
		switch state["stopReason"] {
		case "cancelled":
			status = "cancelled"
		case "failed", "error", "refusal", "max_tokens", "max_turn_requests":
			status = "failed"
		}
	}
	meta, _ := m["_meta"].(map[string]any)
	field := func(key string) string {
		return strings.TrimSpace(cmp.Or(agentUpdateMetaString(m, key), agentUpdateMetaString(meta, key)))
	}
	return &agentSubagent{
		id: id, title: strings.TrimSpace(title), description: strings.TrimSpace(description), status: status,
		name: field("name"), model: cmp.Or(field("modelId"), field("model")), effort: field("reasoningEffort"),
	}
}

func agentSubagentPayload(update acp.Update) map[string]any {
	if update.Meta == nil {
		return nil
	}
	switch raw := update.Meta["update"].(type) {
	case json.RawMessage:
		var m map[string]any
		if json.Unmarshal(raw, &m) == nil {
			return m
		}
	case map[string]any:
		return raw
	}
	return nil
}

func (h *agentHandler) updateSubagent(session, parentID string, patch *agentSubagent) {
	h.post(func() {
		chat := h.state()
		if chat.sessionID != session {
			return
		}
		child := chat.ensureSubagent(patch.id)
		if parentID != "" && parentID != patch.id && child.parent == nil {
			child.parent = chat.subagentByID(parentID)
		}
		if patch.status == "" && patch.title != "" && len(child.messages) == 0 && len(chat.messages) > 0 {
			last := chat.messages[len(chat.messages)-1]
			streamKey := child.id[strings.LastIndex(child.id, ":")+1:]
			if last != nil && last.role == "thought" && streamKey != "" && strings.HasPrefix(last.streamID, streamKey+"-") {
				last.subagent = child
				child.startedAt = last.startedAt
				child.messages = append(child.messages, last)
				chat.messages = chat.messages[:len(chat.messages)-1]
			}
		}
		done := agentSubagentDone(child)
		restart := done && (patch.status == "running" || patch.status == "requires_action")
		if restart {
			child.previous = append(child.previous, child.currentTurn())
			child.messages, child.tools = nil, nil
			child.expanded, child.expansionSet = false, false
			child.startedAt, child.finishedAt, child.turn = time.Now(), time.Time{}, chat.turn
			child.description = ""
		}
		if patch.title != "" {
			child.title = patch.title
		}
		if patch.description != "" {
			child.description = patch.description
		}
		child.name = cmp.Or(patch.name, child.name)
		child.model = cmp.Or(patch.model, child.model)
		child.effort = cmp.Or(patch.effort, child.effort)
		if patch.status == "" || done && !restart {
			return
		}
		child.status = patch.status
		if agentSubagentDone(child) && child.finishedAt.IsZero() {
			child.finishThought()
			child.finishedAt = time.Now()
		}
	})
}

func (child *agentSubagent) currentTurn() *subagentTurn {
	description := child.description
	if description == agentSubagentLabel(child) {
		description = ""
	}
	return &subagentTurn{
		startedAt: child.startedAt, finishedAt: child.finishedAt, status: child.status, description: description,
		messages: child.messages, tools: child.tools, expanded: child.expanded, expansionSet: child.expansionSet,
	}
}

func (child *agentSubagent) toolAfter(message *agentMessage) bool {
	return len(child.tools) > 0 && child.tools[len(child.tools)-1].startedAt.After(message.startedAt)
}

func (child *agentSubagent) finishThought() {
	if len(child.messages) > 0 {
		last := child.messages[len(child.messages)-1]
		if last != nil && (last.role == "thought" || last.role == "thinking") && last.finishedAt.IsZero() {
			last.finishedAt = time.Now()
		}
	}
}

func (chat *agentChat) subagentByID(id string) *agentSubagent {
	for _, child := range chat.subagents {
		if child != nil && child.id == id && (child.sessionID == "" || child.sessionID == chat.sessionID && child.generation == chat.generation) {
			return child
		}
	}
	return nil
}

func agentSubagentDone(child *agentSubagent) bool {
	if child == nil {
		return false
	}
	return !child.finishedAt.IsZero() || child.status == "idle" || child.status == "completed" ||
		child.status == "cancelled" || child.status == "failed"
}

func (chat *agentChat) ensureSubagent(id string) *agentSubagent {
	if id == "" {
		return nil
	}
	if child := chat.subagentByID(id); child != nil {
		return child
	}
	child := &agentSubagent{id: id, avatar: len(chat.subagents), sessionID: chat.sessionID, generation: chat.generation, turn: chat.turn, status: "running", startedAt: time.Now()}
	chat.subagents = append(chat.subagents, child)
	return child
}

func (chat *agentChat) stopSubagents(status string) {
	for _, child := range chat.subagents {
		if child != nil && !agentSubagentDone(child) {
			child.finishThought()
			child.status, child.finishedAt = status, time.Now()
		}
	}
}

type agentToolOutputBuffer struct {
	strings.Builder
	clipped bool
}

func (output *agentToolOutputBuffer) append(text string) {
	if output.clipped || text == "" {
		return
	}
	prefix, clipped := agentVisibleText(text, agentTextLimit-output.Len())
	output.WriteString(prefix)
	output.clipped = clipped
}

func agentToolContent(contents []sdk.ToolCallContent) (string, []agentChange) {
	var text agentToolOutputBuffer
	var changes []agentChange
	for _, content := range contents {
		if diff := content.Diff; diff != nil {
			old := ""
			if diff.OldText != nil {
				old = *diff.OldText
			}
			if len(old) <= agentTextLimit && len(diff.NewText) <= agentTextLimit {
				changes = append(changes, agentChange{path: diff.Path, oldText: old, newText: diff.NewText, existed: diff.OldText != nil})
			}
		}
		if content.Content == nil {
			continue
		}
		block := content.Content.Content
		value := ""
		switch {
		case block.Text != nil:
			value = block.Text.Text
		case block.ResourceLink != nil:
			link := block.ResourceLink
			value = agentToolResourceLabel(link.Uri, link.Name)
			if value == "" && link.MimeType != nil {
				value = *link.MimeType
			}
		case block.Resource != nil && block.Resource.Resource.TextResourceContents != nil:
			value = block.Resource.Resource.TextResourceContents.Text
		}
		if value != "" {
			text.append(value)
			text.append("\n")
		}
	}
	return text.String(), changes
}

func agentToolDataURI(value string) bool {
	return len(value) >= len("data:") && strings.EqualFold(value[:len("data:")], "data:")
}

func agentToolResourceLabel(uri, name string) string {
	if agentToolDataURI(uri) {
		uri = ""
	}
	if agentToolDataURI(name) {
		name = ""
	}
	return cmp.Or(uri, name)
}

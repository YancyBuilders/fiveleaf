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

func (h *agentHandler) addAgentTool(session string, call *sdk.SessionUpdateToolCall) {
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
	h.patchAgentTool(session, patch)
}

func agentUpdateMetaString(meta map[string]any, key string) string {
	if meta == nil {
		return ""
	}
	value, _ := meta[key].(string)
	return value
}

func (h *agentHandler) patchAgentTool(session string, patch *sdk.SessionToolCallUpdate) {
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
		subagentID := agentUpdateMetaString(h.updateMeta, "fiveleaf_subagent")
		if subagentID == "" {
			subagentID = agentUpdateMetaString(patch.Meta, "fiveleaf_subagent")
		}
		var tool *agentTool
		for _, previous := range chat.tools {
			if previous != nil && previous.id == id && previous.sessionID == session && previous.generation == h.generation {
				tool = previous
				break
			}
		}
		if tool == nil {
			tool = &agentTool{id: id, sessionID: session, generation: h.generation, turn: chat.turn, status: "pending", startedAt: time.Now()}
			chat.tools = append(chat.tools, tool)
			chat.messages = append(chat.messages, &agentMessage{role: "tool", tool: tool})
		}
		if subagentID != "" {
			tool.subagent = chat.subagentByID(subagentID)
			if tool.subagent != nil && !slices.Contains(tool.subagent.tools, tool) {
				tool.subagent.tools = append(tool.subagent.tools, tool)
			}
		}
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
			tool.target, tool.targetKind = agentToolTarget(input)
			if tool.target == "" {
				if value, ok := agentToolInputValue(input, "command"); ok {
					tool.target, tool.targetKind = value, "command"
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
			if tool.target == "" && len(tool.locations) > 0 {
				tool.target, tool.targetKind = agentToolPathTarget(tool.locations)
			}
		}
		if patch.Content != nil {
			tool.text, tool.changes = text, changes
		}
		if progress != "" && tool.progressOutput.Len() != 0 {
			tool.progressOutput.append("\n")
		}
		tool.progressOutput.append(progress)
		tool.terminalOutput.append(terminal)
		if session != "" && session == chat.sessionID {
			chat.sources.updateTool(tool, sources)
			if !h.meeting && chat.busy {
				chat.replyBoundary = len(chat.messages)
			}
		}
		for _, permission := range chat.permissions {
			fillChatPermission(chat, permission)
		}
		if h.toolChanged != nil {
			h.toolChanged(tool)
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
	status := "running"
	if state, ok := m["state"].(map[string]any); ok {
		if value, _ := state["state"].(string); value != "" {
			status = value
		}
	}
	return &agentSubagent{id: id, title: title, description: description, status: status, startedAt: time.Now()}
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

func (h *agentHandler) updateSubagent(patch *agentSubagent) {
	session := h.state().sessionID
	orphan := h.orphanMessages
	h.post(func() {
		chat := h.state()
		if session != "" && chat.sessionID != session {
			return
		}
		var child *agentSubagent
		for _, previous := range chat.subagents {
			if previous != nil && previous.id == patch.id {
				child = previous
				break
			}
		}
		if child == nil {
			child = &agentSubagent{id: patch.id, startedAt: time.Now()}
			chat.subagents = append(chat.subagents, child)
		}
		for _, message := range orphan {
			if message != nil {
				chat.assignSubagentMessage(message, patch.id)
			}
		}
		if patch.title != "" {
			child.title = patch.title
		}
		if patch.description != "" {
			child.description = patch.description
		}
		switch patch.status {
		case "idle", "completed", "cancelled", "failed":
			if child.finishedAt.IsZero() {
				child.finishedAt = time.Now()
			}
			child.status = patch.status
		case "unknown":
			child.status = "unknown"
		case "", "running", "requires_action":
			child.status = cmp.Or(patch.status, "running")
		default:
			child.status = patch.status
		}
		if child.title == "" {
			child.title = child.description
		}
		if agentSubagentDone(child) {
			chat.keepLatestInView()
		}
	})
}

func (chat *agentChat) subagentByID(id string) *agentSubagent {
	for _, child := range chat.subagents {
		if child != nil && child.id == id {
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

func (chat *agentChat) assignSubagentMessage(message *agentMessage, id string) {
	child := chat.subagentByID(id)
	if child == nil {
		return
	}
	message.subagent = child
	if !slices.Contains(child.messages, message) {
		child.messages = append(child.messages, message)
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

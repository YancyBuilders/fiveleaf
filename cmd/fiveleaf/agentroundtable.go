package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"fiveleaf/internal/acp"
	"fiveleaf/internal/agents"
	"fiveleaf/internal/settings"
	"fiveleaf/locales"
)

func (a *app) allAgentChats() []*agentChat {
	chats := []*agentChat{a.agent}
	for _, col := range a.cols {
		for _, tab := range col.tabs {
			if tab.tool != nil && tab.tool.chat != nil && !slices.Contains(chats, tab.tool.chat) {
				chats = append(chats, tab.tool.chat)
			}
		}
	}
	for _, closed := range a.closed {
		if closed.chat != nil && !slices.Contains(chats, closed.chat) {
			chats = append(chats, closed.chat)
		}
	}
	for _, s := range a.agentChats {
		if s != nil && !slices.Contains(chats, s) {
			chats = append(chats, s)
		}
	}
	return chats
}

func (a *app) agentState(id string) *agentChat {
	return a.chatTargetState(a.agent, agentTarget{provider: id})
}

func (a *app) chatTargetState(chat *agentChat, target agentTarget) *agentChat {
	key := target.key(chat.group)
	if key == chat.agentTarget.key(chat.group) {
		return chat
	}
	return a.agentChats[key]
}

func (a *app) agentPermissionCount() int {
	count := 0
	for _, s := range a.allAgentChats() {
		count += len(s.permissions)
	}
	return count
}

func (a *app) closeAllAgents() {
	a.cancelCopilot()
	for _, s := range a.allAgentChats() {
		a.discardChat(s, false)
	}
	a.agentChats = nil
	a.agent = &agentChat{contextMessages: 10}
	for _, col := range a.cols {
		for _, tab := range col.tabs {
			if tab.tool != nil && tab.tool.chat != nil {
				chat := a.blankChat()
				chat.lastFocused = tab.tool.chat.lastFocused
				tab.tool.chat = chat
			}
		}
	}
	if chat := a.lastOpenChat(); chat != nil {
		a.agent = chat
	}
}

func (a *app) setAgentEnabled(id string, enabled bool) {
	for _, p := range a.agentProviders() {
		if p.id != id {
			continue
		}
		servers := maps.Clone(a.settings.AgentServers)
		if servers == nil {
			servers = map[string]settings.AgentServer{}
		}
		p.config.Disabled = !enabled
		servers[id] = p.config
		raw, err := json.Marshal(servers)
		if err == nil {
			err = a.settings.Prefs.Set("agentServers", raw)
		}
		if err != nil {
			a.agent.err = err.Error()
			return
		}
		a.settings.Changed()
		a.checkAgentConfig()
		a.invalidate()
		// Definitions are shared by all projects. Check them now: a hidden
		// project may have no frame to cancel a silent subprocess until later.
		for _, other := range a.host.everyProject() {
			if other != a {
				other.checkAgentConfig()
				other.invalidate()
			}
		}
		return
	}
}

func cloneAgentProviders(in []agentProvider) []agentProvider {
	out := slices.Clone(in)
	for i := range out {
		out[i].config = cloneAgentServer(out[i].config)
	}
	return out
}

func agentWorkingDirectory(root string, server settings.AgentServer) string {
	if server.WorkingDirectory == "" {
		return root
	}
	if filepath.IsAbs(server.WorkingDirectory) {
		return server.WorkingDirectory
	}
	return filepath.Join(root, server.WorkingDirectory)
}

func cliAgentAdapter(root string, provider agentProvider) *agents.CLIAdapter {
	server := provider.config
	return &agents.CLIAdapter{Command: server.Command, Args: slices.Clone(server.Args), Env: maps.Clone(server.Env),
		Dir: agentWorkingDirectory(root, server), Timeout: time.Duration(server.ReplyTimeoutSeconds()) * time.Second,
		PromptArgument: server.PromptArgument}
}

// adapterFor runs one CLI or ACP reply for the given provider, routing ACP
// updates through a temporary agentHandler.
func (a *app) adapterFor(p agentProvider, model string) func(context.Context, []agents.Message) (agents.Message, error) {
	if p.config.EffectiveProtocol() == "cli" {
		adapter := cliAgentAdapter(a.root, p)
		return adapter.Call
	}
	return func(ctx context.Context, messages []agents.Message) (agents.Message, error) {
		if err := p.config.Validate(); err != nil {
			return agents.Message{}, err
		}
		call, cancel := context.WithCancel(ctx)
		defer cancel()
		replyTimeout := p.config.ReplyTimeoutSeconds()
		s := &agentChat{agentTarget: agentTarget{provider: p.id}, generation: 1, busy: true, connected: &p}
		h := a.chatHandler(s)
		h.meeting = true
		h.meetingLife = call
		text := new(strings.Builder)
		h.replyText = text
		client, err := acp.Start(call, agentACPConfig(p), a.root, h)
		if err != nil {
			return agents.Message{}, err
		}
		defer client.Close()
		if _, err := client.Initialize(call); err != nil {
			return agents.Message{}, err
		}
		session, err := client.NewSession(call)
		if err != nil {
			return agents.Message{}, err
		}
		if model != "" {
			if err := client.SetModel(call, string(session.SessionId), model); err != nil {
				return agents.Message{}, err
			}
		}
		result, err := client.PromptWithIdleTimeout(call, string(session.SessionId), []acp.ContentBlock{acp.TextBlock(agents.FormatPrompt(messages))}, time.Duration(replyTimeout)*time.Second)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				return agents.Message{}, errors.New(locales.AgentReplyIdleTimeout(replyTimeout))
			}
			return agents.Message{}, err
		}
		if result.StopReason != "end_turn" {
			return agents.Message{}, fmt.Errorf("agent stopped: %s", result.StopReason)
		}
		return agents.Message{Role: "assistant", AgentID: p.id, Name: p.name, Text: text.String()}, nil
	}
}

func chatContext(s *agentChat) []agents.Message {
	var messages []agents.Message
	var previous *agentMessage
	failedTurn := false
	for _, msg := range s.messages {
		if msg == nil || msg.historical {
			continue
		}
		switch msg.role {
		case "tool", "thought", "thinking":
			continue
		case "user":
			failedTurn = msg.failure != nil
		}
		if failedTurn {
			continue
		}
		role := msg.role
		if role == "commentary" {
			role = "assistant"
		}
		if role == "user" || role == "assistant" {
			if role == "assistant" && previous != nil && (previous.role == "assistant" || previous.role == "commentary") {
				separator := ""
				newStream := previous.streamID != "" && msg.streamID != "" && previous.streamID != msg.streamID
				if msg.role == "commentary" || previous.role == "commentary" || newStream {
					separator = "\n\n"
				}
				last := &messages[len(messages)-1]
				last.Text = boundedAgentText(last.Text + separator + msg.text)
			} else {
				messages = append(messages, agents.Message{Role: role, Text: msg.text})
			}
		}
		previous = msg
	}
	n := s.contextMessages
	if n <= 0 {
		n = 10
	}
	handoff := ""
	if s.continuation != nil {
		handoff = s.continuation.context
	}
	limit := 100
	if handoff != "" {
		limit--
	}
	messages = messages[max(0, len(messages)-min(n, limit)):]
	// Also bound bytes: a handful of large code excerpts must not produce an
	// unbounded subprocess prompt. Keep complete newest messages in order.
	total, from := 0, len(messages)
	for from > 0 && total+len(messages[from-1].Text) <= agentTextLimit-len(handoff) {
		from--
		total += len(messages[from].Text)
	}
	messages = slices.Clone(messages[from:])
	if handoff != "" {
		messages = append([]agents.Message{{Role: "user", Text: handoff}}, messages...)
	}
	if systemPrompt := s.instructions(); systemPrompt != "" {
		messages = append([]agents.Message{{Role: "system", Text: boundedAgentText(systemPrompt)}}, messages...)
	}
	return messages
}

func (a *app) sendCLIChat(s *agentChat, p agentProvider, text string) {
	if err := p.config.Validate(); err != nil {
		s.err = err.Error()
		return
	}
	a.disconnectChat(s)
	s.connected, s.err = &p, ""
	if strings.TrimSpace(text) == "" {
		return
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.stageDetailSources()
	s.busy, s.draft = true, ""
	s.pendingPrompt = text
	s.turn++
	s.messages = append(s.messages, &agentMessage{role: "user", text: text})
	s.recordDetailSources()
	ctx, messages := s.ctx, chatContext(s)
	h := a.chatHandler(s)
	call := a.adapterFor(p, "")
	go func() {
		reply, err := call(ctx, messages)
		h.post(func() {
			s.busy = false
			s.pendingPrompt = ""
			switch {
			case errors.Is(err, context.Canceled):
				s.lastTask = agentTaskIdle
			case err != nil:
				s.lastTask = agentTaskFailed
				s.err = err.Error()
				restoreChatDraft(s, text)
			default:
				s.lastTask = agentTaskCompleted
				s.messages = append(s.messages, &agentMessage{role: "assistant", text: boundedAgentText(reply.Text)})
			}
			s.sources.pending = chatSourceDraft{}
			h.workspace().gitChanged()
		})
	}()
}

package main

import (
	"strconv"
)

type agentTarget struct {
	provider string
}

func (target agentTarget) key(group int) string {
	return chatTargetKey(group, "agent:"+target.provider)
}

func agentChatKey(s *agentChat) string {
	if s.historyKey != "" {
		return chatTargetKey(s.group, s.historyKey)
	}
	return s.agentTarget.key(s.group)
}

func chatTargetKey(group int, target string) string {
	if group != 0 {
		return "page:" + strconv.Itoa(group) + ":" + target
	}
	return target
}

func (a *app) selectAgentTarget(from *agentChat, target agentTarget) {
	key := target.key(from.group)
	if key == agentChatKey(from) {
		return
	}
	chat := a.agentChats[key]
	if chat == nil {
		chat = &agentChat{agentTarget: target, group: from.group, contextMessages: 10, focusNext: true}
	}
	a.selectChat(from, chat)
}

func (s *agentChat) model() string {
	if s.modelOverride != "" {
		return s.modelOverride
	}
	return s.currentModel
}

package main

import (
	"math"
	"strconv"
	"strings"
	"time"

	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

func (s *agentChat) followingOutput() bool {
	return s.readingPrompt == nil && s.scroll.Y >= s.scroll.MaxY-2
}

func (s *agentChat) keepLatestInView() {
	if s.followingOutput() {
		s.scroll.Y = math.MaxFloat32
	}
}

// Reading older content and opening details are independent of new output.
func (s *agentChat) observeOutput() bool {
	changed := s.observedMessages != len(s.messages) || s.observedTools != len(s.tools) || s.observedBusy != s.busy || len(s.permissions) > s.observedPermissions
	s.observedMessages, s.observedTools = len(s.messages), len(s.tools)
	s.observedPermissions = len(s.permissions)
	s.observedBusy = s.busy
	for _, message := range s.messages {
		if message != nil && message.observedText != message.text {
			message.observedText = message.text
			changed = true
		}
	}
	for _, tool := range s.tools {
		if tool == nil {
			continue
		}
		output := tool.outputText()
		if tool.observedText != output || tool.observedStatus != tool.status {
			tool.observedText, tool.observedStatus = output, tool.status
			changed = true
		}
	}
	for _, subagent := range s.subagents {
		if subagent == nil {
			continue
		}
		if subagent.observedState != subagent.status || subagent.observedTitle != subagent.title {
			subagent.observedState, subagent.observedTitle = subagent.status, subagent.title
			changed = true
		}
	}
	return changed
}

func (a *app) agentMessageContent(c *ui.Context, message *agentMessage, p *palette, streaming, thought bool) {
	text, clipped := agentVisibleText(message.text, 32*1024)
	if message.render.Text != text {
		message.render = viewNode{Type: "markdown", Text: text}
	}
	if thought {
		sharedAgentMarkdown(c, "message", &message.render, p, a.settings, streaming, agentThoughtMarkdown(p))
	} else {
		sharedAgentMarkdown(c, "message", &message.render, p, a.settings, streaming)
	}
	if clipped {
		ui.Text(c, locales.AgentMoreOutput()).FontSize(p.metricsOr().textSmall).TextColor(p.muted)
	}
}

func agentThoughtColor(p *palette) ui.Color {
	return p.muted
}

func agentMessageVisible(message *agentMessage) bool {
	if message == nil {
		return false
	}
	switch message.role {
	case "thought", "thinking", "commentary":
		return strings.TrimSpace(message.text) != ""
	}
	return true
}

func agentMessageElapsed(message *agentMessage) string {
	if message == nil || message.startedAt.IsZero() {
		return ""
	}
	end := message.finishedAt
	if end.IsZero() {
		end = time.Now()
	}
	elapsed := end.Sub(message.startedAt)
	if elapsed < time.Second || elapsed > 24*time.Hour {
		return ""
	}
	if elapsed < time.Minute {
		return strconv.FormatFloat(elapsed.Seconds(), 'f', 1, 64) + "s"
	}
	return strconv.Itoa(int(elapsed.Minutes())) + "m" + strconv.Itoa(int(elapsed.Seconds())%60) + "s"
}

func renderedSubagentMessages(chat *agentChat) map[*agentSubagent]bool {
	seen := make(map[*agentSubagent]bool)
	for _, message := range chat.messages {
		if message != nil && message.subagent != nil {
			seen[message.subagent] = true
		}
	}
	return seen
}

func unrenderedSubagents(chat *agentChat, seen map[*agentSubagent]bool) []*agentSubagent {
	var out []*agentSubagent
	for _, child := range chat.subagents {
		if child != nil && !seen[child] {
			out = append(out, child)
		}
	}
	return out
}

func (a *app) agentMessageView(c *ui.Context, chat *agentChat, message *agentMessage, streaming bool) {
	p, m := a.pal, a.pal.metricsOr()
	thought := message.role == "thought" || message.role == "thinking"
	if message.role == "system" {
		ui.Text(c, message.text).FontSize(m.textSmall).TextColor(p.muted).Selectable().
			Padding(m.gap, 0).BorderWidth(1, 0, 1, 0).BorderColor(p.border)
		return
	}
	if thought {
		ink := agentThoughtColor(p)
		ui.Column(c.Key("body")).FillWidth().MinWidth(0).Children(func() {
			open := streaming
			if message.expansionSet {
				open = message.expanded
			}
			label := locales.AgentThought()
			if elapsed := agentMessageElapsed(message); elapsed != "" {
				label += " " + elapsed
			}
			head := ui.Row(c.Key("thought-head")).FillWidth().MinWidth(0).Gap(m.gap).AlignItems(ui.Center).
				Padding(0, 2).Radius(m.radius)
			if chat.focusThought == message {
				chat.focusThought = nil
				head.ScrollIntoView()
			}
			if head.Hovered() {
				head.Background(p.hover)
			}
			head.Children(func() {
				toggle := ui.ButtonBase(c.Key("thought-toggle")).Shrink(0).Padding(0, 2).Radius(m.radius).
					Cursor(ui.CursorPointer).Label(label).Expanded(open)
				if toggle.Hovered() || toggle.FocusVisible() || toggle.Pressed() {
					toggle.Background(p.hover)
				}
				if toggle.Clicked() {
					message.expanded, message.expansionSet = !open, true
					a.invalidate()
				}
				toggle.Children(func() {
					ui.Text(c.Key("thought-label"), label).FontSize(m.textSmall).TextColor(ink).Shrink(0)
				})
				ui.Spacer(c).Grow(1)
				if !open {
					excerpt, clipped := agentVisibleText(strings.TrimSpace(message.text), 384)
					line, _, multiline := strings.Cut(excerpt, "\n")
					if clipped || multiline {
						line += "…"
					}
					ui.Text(c.Key("preview"), line).FontSize(m.textSmall).TextColor(ink).
						SingleLine().MinWidth(0).Shrink(1).AlignSelf(ui.Center)
				}
				icon := iconChevronRight
				if open {
					icon = iconChevronDown
				}
				ui.Icon(c.Key("thought-chevron"), icon).FontSize(m.textSmall + 1).TextColor(ink).Shrink(0)
			})
			if open {
				ui.Column(c.Key("message-content")).FillWidth().MinWidth(0).Padding(m.gap, m.gap*3, 0, 0).Children(func() {
					a.agentMessageContent(c, message, p, streaming, true)
				})
			}
		})
		return
	}
	outgoing := message.role == "user"
	progress := message.role == "commentary"
	row := ui.Row(c.Key("body")).MinWidth(0).Gap(m.gap).AlignItems(ui.Start).Role(ui.RoleGroup)
	if outgoing {
		row.AlignSelf(ui.End).MaxWidthPercent(86).Reverse().Description(locales.AgentYou())
	} else if progress {
		row.FillWidth().Label(locales.AgentReplyProgress())
	} else {
		author := chat.roleLabel()
		if author == "" {
			author = locales.AgentTitle()
		}
		row.FillWidth().Description(author)
	}
	row.Children(func() {
		body := ui.Column(c.Key("message-content")).MinWidth(0)
		if outgoing {
			body.Padding(m.pad, m.inset).Radius(m.radiusField).Background(p.hover)
			if chat.readingPrompt == message {
				body.Background(p.hover.Mix(p.accent, 0.18))
			}
		} else {
			body.Grow(1)
		}
		if progress {
			body.Gap(m.gap).BorderWidth(0, 0, 0, 2).BorderColor(p.border).Padding(0, 0, 0, m.inset)
		}
		body.Children(func() {
			if outgoing && message.failure != nil {
				a.agentTurnFailureView(c.Key("turn-failure"), chat, message.failure)
			}
			if progress {
				ui.Text(c.Key("progress-label"), locales.AgentReplyProgress()).FontSize(m.textSmall).
					FontWeight(m.weightMedium).TextColor(p.muted)
			}
			a.agentMessageContent(c, message, p, streaming, false)
		})
		copyButton := a.iconButton(c, iconCopy, locales.AgentCopyMessage(), false).Shrink(0)
		if !row.Hovered() && !row.FocusWithin() {
			copyButton.Opacity(0)
		}
		if copyButton.Clicked() {
			c.WriteClipboard(message.text)
		}
	})
}

func (a *app) agentLatestButton(c *ui.Context, s *agentChat) {
	p := a.pal
	if s.followingOutput() {
		return
	}
	m := p.metricsOr()
	b := ui.ButtonBase(c.Key("agent-jump-latest")).Label(locales.AgentJumpLatest()).
		AlignSelf(ui.Center).Padding(m.gap, m.inset).Gap(m.gap).AlignItems(ui.Center).
		Radius(m.radius).Background(p.surface).Border(1, p.border)
	b.Children(func() {
		ui.Icon(c, iconChevronDown).FontSize(m.textSmall).TextColor(p.text)
		ui.Text(c, locales.AgentJumpLatest()).FontSize(m.textSmall).TextColor(p.text)
	})
	if b.Clicked() {
		s.readingPrompt = nil
		s.scroll.Y = math.MaxFloat32
	}
}

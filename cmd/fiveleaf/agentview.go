package main

import (
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	uiicons "github.com/smallnest/uix/components/lucide"

	"fiveleaf/internal/remote"
	"fiveleaf/internal/settings"
	"fiveleaf/locales"
)

const (
	agentConversationWidth = 780
	agentTranscriptInset   = 12
)

func (a *app) agentConversation(c *ui.Context, r *agentChat) {
	if a.hasChatProject() {
		if len(r.permissions) > 0 || !a.settings.AgentCodeView && r.page == workspaceTrace {
			r.page = workspaceChat
		}
		a.workspaceTabs(c, r)
		if r.page != workspaceChat {
			a.workspacePage(c, r)
			if r.page == workspaceTeam {
				a.agentComposer(c, r)
			}
			return
		}
	}
	pane := ui.Row(c.Key(r)).FillWidth().Grow(1).MinWidth(0).MinHeight(0).AlignItems(ui.Stretch)
	pane.Children(func() {
		width := pane.LayoutBounds().W
		hasWork := len(r.subagents) > 0 || len(r.plan) > 0 || len(r.team.tasks) > 0 || a.settings.AgentCodeView && len(r.tools) > 0
		dockable := width >= 960 && (r.details.autoDocked || hasWork || len(r.messages) > 0)
		if dockable && !r.details.autoDocked && a.hasChatProject() && (hasWork || r.details.open) {
			r.details.autoDocked = true
			r.details.open = true
		}
		show := r.details.open && a.hasChatProject()
		if len(r.subagents) == 0 {
			r.details.showAgents = false
		}
		wide := show && r.details.showAgents && (width < 750 || r.details.maximized)
		if !wide {
			ui.Column(c.Key("conversation")).Grow(1).MinWidth(0).MinHeight(0).AlignSelf(ui.Stretch).Children(func() {
				a.agentConversationBody(c, r, a.pal, pane.Bounds().H)
			})
		}
		if show && r.details.showAgents {
			a.subagentPanel(c, r, width, wide)
		} else if show && dockable {
			a.workspaceDetails(c, r)
		} else if show {
			a.chatDetailsCard(c, r, pane.LayoutBounds())
		}
	})
}

func (a *app) agentConversationBody(c *ui.Context, r *agentChat, p *palette, height float32) {
	if a.hasChatProject() && r.showsAgentChoices() && !r.connecting && r.contextLoading == 0 && len(a.agentProviders()) == 0 {
		a.agentTaskWelcome(c, r, height)
		return
	}
	a.sessionContinuationBanner(c, r)
	micaChatViewport(c, &r.transcriptContent, p, &a.settings.Prefs, func() {
		switch {
		case a.root == "":
			a.noFolder(c)
		case remote.Is(a.root):
			ui.Text(c, locales.AgentRemoteUnavailable()).Bind(&r.transcriptContent).FillWidth().MaxWidth(agentConversationWidth).AlignSelf(ui.Center).
				FontSize(12).TextColor(p.muted).Padding(16, 12)
		default:
			a.agentTranscript(c, r, p)
		}
	})
	if a.hasChatProject() {
		m := p.metricsOr()
		a.agentLatestButton(c, r)
		if len(r.permissions) > 0 {
			a.agentPermissionDock(c, r, p, height < 10*m.control)
		}
		if len(r.plan) > 0 {
			ui.Column(c.Key("agent-plan-slot")).FillWidth().MaxWidth(agentConversationWidth).AlignSelf(ui.Center).
				MinWidth(0).MinHeight(0).MaxHeightPercent(30).Padding(0, m.inset).Clip().Children(func() {
				a.agentPlanView(c, r, height >= 10*m.control)
			})
		}
		a.agentComposer(c, r)
	}
}

func (a *app) agentTaskWelcome(c *ui.Context, chat *agentChat, height float32) {
	palette := a.pal
	project := filepath.Base(a.root)
	page := ui.Scroll(c.Key("agent-task-welcome")).Fill()
	expanded := ui.Local(page, "setup", func() bool { return false })
	page.Children(func() {
		ui.Column(c).FillWidth().MinHeight(height).Center().Padding(24, 0).Children(func() {
			body := ui.Column(c).Width(640).MaxWidthPercent(100).Gap(12)
			inset := agentContentInset(640)
			body.Children(func() {
				ui.Column(c).FillWidth().Padding(0, inset).Gap(16).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, iconSparkles).FontSize(24).TextColor(palette.accent)
						ui.Text(c, "FiveLeaf").FontSize(16).FontWeight(600).TextColor(palette.accent)
					})
					ui.Text(c, locales.AgentProjectQuestion()).FontSize(27).FontWeight(700).TextColor(palette.text).MaxWidthPercent(100)
					ui.Column(c).FillWidth().Radius(12).Background(palette.accent.Alpha(.06)).Children(func() {
						banner := ui.Row(c).FillWidth().Padding(16).Gap(12).AlignItems(ui.Center)
						if chat.composeBox.Bounds(c).W < 410 {
							banner.Column().AlignItems(ui.Start)
						}
						banner.Children(func() {
							ui.Column(c).Grow(1).MinWidth(0).MaxWidthPercent(100).Gap(6).Children(func() {
								ui.Text(c, locales.AgentProjectOffline(project)).FontSize(14).FontWeight(600).TextColor(palette.text).SingleLine().Ellipsis("…").Tooltip(project)
								ui.Text(c, locales.AgentProjectHint()).FontSize(14).TextColor(palette.muted)
							})
							if ui.PrimaryButton(c, locales.AgentChoose()).Height(36).Radius(8).Shrink(0).Clicked() {
								*expanded = !*expanded
							}
						})
						if *expanded {
							a.agentSetupLinks(c)
						}
					})
				})
				a.renderAgentComposer(c, chat, true)
				ui.Row(c).FillWidth().Padding(0, inset).Wrap().Gap(6).Children(func() {
					for _, task := range []struct {
						label string
						icon  *ui.SVG
					}{{locales.AgentTaskReview(), uiicons.GitBranch()}, {locales.AgentTaskStructure(), uiicons.Folder()}, {locales.AgentTaskTests(), uiicons.Code()}} {
						chip := ui.ButtonBase(c.Key(task.label)).Label(task.label).Height(36).MaxWidthPercent(100).Padding(0, 12).Gap(6).AlignItems(ui.Center).Radius(18).Border(1, palette.border)
						if chip.Hovered() || chip.FocusVisible() {
							chip.Background(palette.hover)
						}
						chip.Children(func() {
							ui.Icon(c, task.icon).FontSize(16).TextColor(palette.accent)
							ui.Text(c, task.label).FontSize(14).TextColor(palette.muted).SingleLine()
						})
						if chip.Clicked() {
							if chat.draft != "" {
								chat.draft += "\n"
							}
							chat.draft += task.label
							chat.focusNext = true
						}
					}
				})
			})
		})
	})
}

func (a *app) agentTranscript(c *ui.Context, r *agentChat, p *palette) {
	// New chunks follow the end while it is visible; reading older
	// messages keeps the user's scroll position.
	if r.readingPrompt != nil && r.scroll.Y != min(r.readingY, r.scroll.MaxY) {
		r.readingPrompt = nil
	}
	if r.observeOutput() {
		r.keepLatestInView()
	}
	reading := !r.followingOutput()
	last := len(r.messages) - 1
	for last >= 0 && !agentMessageVisible(r.messages[last]) {
		last--
	}
	empty := last < 0 && len(r.tools) == 0 && len(r.plan) == 0 && len(r.permissions) == 0 &&
		len(r.authMethods) == 0 && r.err == "" && !r.busy && !r.connecting && r.contextLoading == 0
	needsSetup := !r.hasRole() && len(a.agentProviders()) == 0
	transcript := ui.Scroll(c.Key("agent-transcript")).TrackScroll(&r.scroll).Grow(1).MinHeight(0).Padding(agentTranscriptInset, 0)
	previousEnd := ui.Local(transcript, "previous-end", func() float32 { return r.scroll.MaxY })
	if r.readingPrompt == nil && r.scroll.MaxY > *previousEnd && math.Abs(float64(r.scroll.Y-*previousEnd)) < 1 {
		r.scroll.Y = r.scroll.MaxY
	}
	*previousEnd = r.scroll.MaxY
	if empty && (needsSetup || a.agentTargetAvailable(r)) {
		transcript.Padding(0)
	}
	var turns []agentTurnAnchor
	transcript.Children(func() {
		if empty && needsSetup {
			a.agentSetupWelcome(c, transcript.Bounds().H, &r.transcriptContent)
			return
		}
		inset := agentContentInset(transcript.LayoutBounds().W)
		body := ui.Column(c).Bind(&r.transcriptContent).FillWidth().MaxWidth(agentConversationWidth).MinWidth(0).AlignSelf(ui.Center).
			Padding(inset-agentTranscriptInset, inset, 0, inset).Gap(20)
		bodyY := body.Bounds().Y
		body.Children(func() {
			if r.hasRole() && !a.agentTargetAvailable(r) {
				_, _, err := a.resolveAgentRole(r)
				if err != nil && r.err != err.Error() {
					ui.Text(c, err.Error()).FontSize(12).TextColor(p.dangerFg)
				}
				if actionButton(c.Key("configure-role"), locales.AgentRolesConfigure(), iconSettings).AlignSelf(ui.Start).Clicked() {
					a.post(func() { a.host.showSettings(settings.CatAgent, "agentRolePresets") })
				}
			} else if needsSetup {
				ui.Text(c, locales.AgentNoProviders()).FontSize(12).TextColor(p.muted)
				a.agentSetupActions(c, ui.Start)
			}
			codex := r.usesCodexThread()
			hasActivity := false
			var thought *agentMessage
			var tools []*agentTool
			var edits []*agentTool
			showChanges := func() {
				if a.settings.AgentCodeView && len(edits) > 0 {
					a.turnChangeCard(c, r, edits[0], changesFromTools(edits))
				}
				edits = edits[:0]
			}
			identityPending := false
			modelLabel := ""
			for i := 0; i <= last; {
				msg := r.messages[i]
				if !agentMessageVisible(msg) {
					i++
					continue
				}
				if msg.role == "user" {
					showChanges()
					thought = nil
					identityPending = !msg.historical
					modelLabel = msg.modelLabel
				} else if identityPending && msg.role != "system" && !msg.historical {
					identityPending = false
					provider := findChatProvider(r.provider, a.agentProviders())
					name := provider.name
					if r.hasRole() {
						name = r.roleLabel()
					}
					if name != "" {
						ui.Row(c.Key(&msg.startedAt)).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Box(c).Size(26, 26).Radius(9).Background(p.accent.Alpha(0.09)).Center().Children(func() {
								ui.Icon(c, provider.chatMark(p)).FontSize(15).TextColor(p.accent)
							})
							ui.Text(c, name).FontSize(15).FontWeight(600).TextColor(p.text).SingleLine().MinWidth(0)
							detail := modelLabel
							if r.hasRole() && provider.name != "" {
								detail = strings.TrimSuffix(provider.name+" · "+detail, " · ")
							}
							if detail != "" {
								ui.Text(c, detail).FontSize(13).TextColor(p.muted).SingleLine().Ellipsis("…").MinWidth(0).Tooltip(detail)
							}
							ui.Spacer(c).Grow(1)
							if !msg.startedAt.IsZero() {
								ui.Text(c, msg.startedAt.Format("15:04")).FontSize(12).TextColor(p.muted)
							}
						})
					}
				}
				if msg.tool != nil {
					hasActivity = hasActivity || codex
					tools = tools[:0]
					end := i
					for j := i; j <= last; j++ {
						next := r.messages[j]
						if !agentMessageVisible(next) {
							continue
						}
						if next.tool == nil {
							break
						}
						if next.tool != nil {
							tools = append(tools, next.tool)
							if len(next.tool.changes) > 0 {
								edits = append(edits, next.tool)
							}
							end = j
						}
					}
					i = end + 1
					a.agentToolRun(c, r, tools, p, r.busy && i > last, reading)
					continue
				}
				row := ui.Column(c.Key(msg)).FillWidth().MinWidth(0)
				finalLabel := false
				switch msg.role {
				case "user":
					hasActivity = false
					turns = append(turns, agentTurnAnchor{prompt: msg, offset: row.Bounds().Y - bodyY})
				case "commentary":
					hasActivity = true
				case "thought", "thinking":
					if thought == nil {
						thought = msg
					}
					hasActivity = hasActivity || codex
				case "assistant":
					if thought != nil && thought.finishedAt.IsZero() {
						thought.finishedAt = time.Now()
					}
					if strings.TrimSpace(msg.text) != "" {
						finalLabel, hasActivity = hasActivity, false
						if len(turns) > 0 {
							turns[len(turns)-1].reply = msg
						}
					}
				}
				row.Children(func() {
					if finalLabel {
						metrics := p.metricsOr()
						ui.Text(c.Key("final-reply"), locales.AgentFinalReply()).FontSize(metrics.textSmall).
							FontWeight(metrics.weightMedium).TextColor(p.text).Margin(0, 0, metrics.gap, 0)
					}
					a.agentMessageView(c, r, msg, r.busy && i == last && msg.role != "user")
				})
				i++
			}
			if !r.busy {
				if thought != nil && thought.finishedAt.IsZero() {
					thought.finishedAt = time.Now()
				}
			}
			shown := make(map[*agentTool]bool, len(r.tools))
			for _, message := range r.messages {
				if message != nil && message.tool != nil {
					shown[message.tool] = true
				}
			}
			tools = tools[:0]
			for _, tool := range r.tools {
				if tool != nil && tool.subagent == nil && !shown[tool] {
					tools = append(tools, tool)
					if tool.turn == r.turn && len(tool.changes) > 0 {
						edits = append(edits, tool)
					}
				}
			}
			a.agentToolRun(c, r, tools, p, r.busy, reading)
			showChanges()
			a.agentRecovery(c, r, p)
			if a.settings.AgentRecommendations && last >= 0 {
				a.agentRecommendation(c, r, r.messages[last])
			}
		})
		if a.settings.AgentCodeView && len(turns) > 1 {
			margin := max(0, (transcript.Bounds().W-agentConversationWidth)/2)
			body.Padding(0, inset, 0, max(inset, agentTurnRailWidth-margin))
		}
	})
	if a.settings.AgentCodeView && len(turns) > 1 {
		a.agentTurnRail(c, r, turns, transcript.Bounds())
	}
}

func (a *app) agentRecovery(c *ui.Context, chat *agentChat, p *palette) {
	authenticate := chat.authRequired && len(chat.authMethods) > 0
	if chat.err == "" && !authenticate {
		return
	}
	ui.Column(c.Key("agent-recovery")).MinWidth(0).Gap(p.metricsOr().pad).Children(func() {
		if chat.err != "" {
			m := p.metricsOr()
			ui.Column(c.Key("agent-error-card")).FillWidth().MinWidth(0).Gap(m.gap).
				Padding(m.inset, m.inset).Radius(m.radiusCard).
				Background(p.dangerFg.Alpha(0.07)).Border(1, p.dangerFg.Alpha(0.45)).Children(func() {
				ui.Row(c.Key("error-head")).Gap(m.gap).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, uiicons.TriangleAlert()).FontSize(14).TextColor(p.dangerFg).Shrink(0)
					ui.Text(c.Key("error-label"), locales.AgentConnectionFailed()).FontSize(m.textSmall).
						FontWeight(m.weightMedium).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
				})
				ui.Text(c.Key("agent-error"), chat.err).FontSize(m.textSmall).LineHeight(1.45).
					TextColor(p.muted).Selectable().MinWidth(0)
			})
		}
		if chat.sessionInUse {
			compactActionRow(c.Key("session-in-use-actions"), ui.Start).Children(func() {
				if retryButton(c.Key("new-thread"), locales.AgentContinueNewThread()).Clicked() {
					a.postChatAction(chat, func() { a.continueChatInNewThread(chat) })
				}
			})
		}
		if !authenticate {
			return
		}
		compactActionRow(c.Key("actions"), ui.Start).Children(func() {
			for _, method := range chat.authMethods {
				label := locales.AgentAuthenticate() + ": " + method.name
				action := actionButton(c.Key("auth:"+method.id), label, uiicons.KeyRound())
				if action.Disabled(chat.connecting).Tooltip(label).Clicked() {
					a.postChatAction(chat, func() { a.authenticateChat(chat, method.id) })
				}
			}
		})
	})
}

func (a *app) agentSetupWelcome(c *ui.Context, height float32, reading *ui.Handle) {
	p := a.pal
	m := p.metricsOr()
	ui.Column(c.Key("agent-setup")).FillWidth().MinHeight(height).Center().Padding(2*m.inset, m.inset).Children(func() {
		ui.Column(c).Bind(reading).Width(420).MaxWidthPercent(100).AlignItems(ui.Center).Gap(2 * m.gap).Children(func() {
			ui.Box(c).Size(52, 52).Radius(m.radiusCard+m.pad).Center().Background(p.surface).Border(1, p.border).
				Margin(0, 0, m.pad, 0).Children(func() { ui.Icon(c, iconAgent).FontSize(28).TextColor(p.text) })
			ui.Text(c, locales.AgentSetupTitle()).FontSize(m.textTitle * 1.7).FontWeight(m.weightBold).
				TextColor(p.text).TextAlign(ui.Center).MaxWidthPercent(100)
			ui.Text(c, locales.AgentSetupDetail()).FontSize(m.textBody).LineHeight(1.45).
				TextColor(p.muted).TextAlign(ui.Center).MaxWidthPercent(100)
			a.agentSetupActions(c, ui.Center)
		})
	})
}

func (a *app) agentSetupLinks(c *ui.Context) {
	palette := a.pal
	ui.Row(c).Height(1).Margin(0, 16).Background(palette.accent.Alpha(.14))
	compactActionRow(c.Key("agent-setup-actions"), ui.Start).Padding(2, 8).Gap(4).Children(func() {
		link := func(key, label string, icon *ui.SVG) bool {
			control := ui.ButtonBase(c.Key(key)).Label(label).Height(44).MaxWidthPercent(100).Padding(0, 8).Gap(6).AlignItems(ui.Center).Radius(8).Cursor(ui.CursorPointer).Transition(hoverFade)
			color := palette.muted
			if control.Hovered() || control.FocusVisible() {
				control.Background(palette.accent.Alpha(.09))
				color = palette.accent
			}
			control.Children(func() {
				ui.Icon(c, icon).FontSize(15).TextColor(palette.accent).Shrink(0)
				ui.Text(c, label).FontSize(13).TextColor(color).MinWidth(0).SingleLine().Ellipsis("…")
			})
			return control.Clicked()
		}
		if link("configure", locales.AgentConfigure(), uiicons.SlidersHorizontal()) {
			a.post(func() { a.host.showSettings(settings.CatAgent, "agentServers") })
		}
		if link("plugins", locales.CmdPluginsManage(), uiicons.Puzzle()) {
			a.post(func() { a.host.showSettings(settings.CatPlugins, "") })
		}
	})
}

func (a *app) agentSetupActions(c *ui.Context, align ui.Align) {
	m := a.pal.metricsOr()
	compactActionRow(c.Key("agent-setup-actions"), align).Gap(2*m.gap).Margin(m.gap, 0, 0, 0).Children(func() {
		configure := accentActionButton(c.Key("configure"), locales.AgentConfigure(), uiicons.SlidersHorizontal(), a.pal.accent)
		if configure.MinHeight(44).Padding(0, m.inset+m.gap).FontSize(m.textBody).Clicked() {
			a.post(func() { a.host.showSettings(settings.CatAgent, "agentServers") })
		}
		manage := actionButton(c.Key("plugins"), locales.CmdPluginsManage(), uiicons.Puzzle())
		if manage.MinHeight(44).Padding(0, m.inset+m.gap).FontSize(m.textBody).Clicked() {
			a.post(func() { a.host.showSettings(settings.CatPlugins, "") })
		}
	})
}

func agentConversationTitle(r *agentChat) string {
	if r != nil {
		if title := r.transcriptTitle(); title != "" {
			return title
		}
		if title := shortChatTitle(chatQuestionLine(r.pendingPrompt)); title != "" {
			return title
		}
	}
	return locales.AgentThreadTitle()
}

func (chat *agentChat) transcriptTitle() string {
	if chat.continuation != nil && chat.continuation.source.Title != "" {
		return shortChatTitle(chat.continuation.source.Title)
	}
	for _, message := range chat.messages {
		if message != nil && message.role == "user" {
			if title := message.questionTitle(); title != "" {
				return title
			}
		}
	}
	return ""
}

func (message *agentMessage) questionTitle() string {
	if message.title == "" {
		message.title = shortChatTitle(chatQuestionLine(message.text))
	}
	return message.title
}

func chatQuestionLine(text string) string {
	var fallback, fence string
	for text != "" {
		line, rest, _ := strings.Cut(text, "\n")
		line, text = strings.TrimSpace(line), rest
		if line == "" {
			continue
		}
		if fence != "" {
			if fenceCloses(line, fence[0], len(fence)) {
				fence = ""
			}
			continue
		}
		if fenceOpens(line) {
			fence = line[:fenceRun(line)]
			continue
		}
		if fallback == "" {
			fallback = line
		}
		next, _, _ := strings.Cut(rest, "\n")
		if (strings.ContainsAny(line, `/\`) || !strings.ContainsAny(line, " \t")) && fenceOpens(strings.TrimSpace(next)) {
			continue
		}
		return line
	}
	return fallback
}

func shortChatTitle(question string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(question), "\n")
	var title []rune
	space := false
	for _, char := range line {
		if unicode.IsSpace(char) {
			space = len(title) > 0
			continue
		}
		if space {
			title = append(title, ' ')
			space = false
		}
		title = append(title, char)
		if len(title) > 36 {
			return strings.TrimSpace(string(title[:36])) + "…"
		}
		if strings.ContainsRune("。！？!?", char) {
			break
		}
	}
	return string(title)
}

func (a *app) agentPlanView(c *ui.Context, chat *agentChat, open bool) {
	if chat.planExpansionSet {
		open = chat.planExpanded
	}
	p, m := a.pal, a.pal.metricsOr()
	completed, current := 0, ""
	for _, entry := range chat.plan {
		switch entry.status {
		case "completed":
			completed++
		case "in_progress":
			if current == "" {
				current = entry.content
			}
		}
	}
	done, total := strconv.Itoa(completed), strconv.Itoa(len(chat.plan))
	progress := locales.AgentPlanProgress(done, total)
	if current != "" {
		progress += "\n" + current
	}
	label := locales.AgentPlan()
	fraction := float32(0)
	if len(chat.plan) > 0 {
		fraction = float32(completed) / float32(len(chat.plan))
	}
	ui.Column(c.Key("agent-plan")).FillWidth().MinWidth(0).MinHeight(0).Shrink(0).Children(func() {
		toggle := ui.ButtonBase(c.Key("toggle")).FillWidth().MinWidth(0).Height(m.control).Shrink(0).
			Padding(0, m.pad).Gap(m.gap).Radius(m.radiusFull).AlignItems(ui.Center).
			Label(label).Description(progress).Tooltip(progress).
			Cursor(ui.CursorPointer).KeepFocus().Transition(hoverFade).Expanded(open)
		if toggle.Hovered() || toggle.FocusVisible() {
			toggle.Background(p.hover)
		}
		if toggle.Clicked() {
			open = !open
			chat.planExpanded, chat.planExpansionSet = open, true
			chat.keepLatestInView()
		}
		toggle.Children(func() {
			ink := p.accent
			if completed == len(chat.plan) {
				ink = p.addedFg
			}
			ui.Box(c.Key("ring")).Size(12, 12).MinWidth(12).MinHeight(12).Shrink(0).Draw(func(pt *ui.Painter, r ui.Rect) {
				paintAgentPlanRing(pt, r, fraction, p.border, ink)
			})
			ui.Text(c, label).FontSize(m.textSmall).TextColor(p.muted).SingleLine().Shrink(1)
			ui.Text(c, done+"/"+total).FontSize(m.textSmall).TextColor(p.faint).
				FontFeatures("tnum").SingleLine().Shrink(0)
			if current != "" {
				ui.Text(c, current).FontSize(m.textSmall).TextColor(p.text).SingleLine().
					Grow(1).MinWidth(0).Margin(0, 0, 0, m.gap).Tooltip(current)
			} else {
				ui.Spacer(c).Grow(1)
			}
			chevron := iconChevronDown
			if !open {
				chevron = iconChevronRight
			}
			ui.Icon(c, chevron).FontSize(12).TextColor(p.faint).Shrink(0)
		})
		if !open {
			return
		}
		ui.Scroll(c.Key("entries")).FillWidth().MinWidth(0).MinHeight(0).MaxHeight(5*m.control).
			Focusable().Label(label).Padding(m.gap/2, m.pad, m.gap, m.inset).Children(func() {
			for index, entry := range chat.plan {
				status := agentStatusLabel(entry.status)
				icon, ink, text := uiicons.Circle(), p.faint, p.muted
				switch entry.status {
				case "completed":
					icon, ink, text = iconCircleCheck, p.addedFg, p.faint
				case "in_progress":
					icon, ink, text = uiicons.CircleDot(), p.accent, p.text
				}
				ui.Row(c.Key(index)).FillWidth().MinWidth(0).Padding(m.gap/2, 0).Gap(m.pad).
					AlignItems(ui.Start).Role(ui.RoleGroup).Description(status).Tooltip(status).Children(func() {
					ui.Icon(c, icon).FontSize(14).TextColor(ink).Margin(1, 0, 0, 0).Shrink(0)
					ui.Text(c, entry.content).FontSize(m.textBody).TextColor(text).Grow(1).MinWidth(0)
				})
			}
		})
	})
}

// paintAgentPlanRing draws the plan's progress: a track circle with the done
// share inked over it, starting at the top and going clockwise.
func paintAgentPlanRing(pt *ui.Painter, r ui.Rect, fraction float32, track, ink ui.Color) {
	radius := min(r.W, r.H)/2 - 1
	if radius <= 0 {
		return
	}
	cx, cy := r.X+r.W/2, r.Y+r.H/2
	pt.Stroke(ui.Rect{X: cx - radius, Y: cy - radius, W: 2 * radius, H: 2 * radius}, track, radius, 1.5)
	share := max(0, min(fraction, 1))
	if share <= 0 {
		return
	}
	steps := max(2, int(share*40))
	var path ui.Path
	for index := 0; index <= steps; index++ {
		angle := -math.Pi/2 + 2*math.Pi*float64(share)*float64(index)/float64(steps)
		x := cx + radius*float32(math.Cos(angle))
		y := cy + radius*float32(math.Sin(angle))
		if index == 0 {
			path.MoveTo(x, y)
		} else {
			path.LineTo(x, y)
		}
	}
	pt.StrokePath(&path, 1.5, ink)
}

func agentStatusLabel(status string) string {
	switch status {
	case "in_progress", "running":
		return locales.AgentStatusRunning()
	case "completed":
		return locales.AgentStatusCompleted()
	case "failed":
		return locales.AgentStatusFailed()
	case "incomplete":
		return locales.AgentStatusIncomplete()
	case "cancelled":
		return locales.AgentStatusCancelled()
	default:
		return locales.AgentStatusPending()
	}
}

// Bound rich text work while preserving complete protocol messages in memory.
func agentVisibleText(text string, limit int) (string, bool) {
	if len(text) <= limit {
		return text, false
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit], true
}

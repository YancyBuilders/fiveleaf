package main

import (
	"path/filepath"
	"slices"

	"fiveleaf/internal/settings"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
	uiicons "github.com/smallnest/uix/components/lucide"
)

func agentContentInset(width float32) float32 {
	return min(42, max(agentTranscriptInset, (width-600)/4))
}

func (a *app) agentComposer(c *ui.Context, r *agentChat) {
	a.renderAgentComposer(c, r, false)
}

func (a *app) renderAgentComposer(c *ui.Context, r *agentChat, setup bool) {
	p := a.pal
	m := p.metricsOr()
	available := a.agentTargetAvailable(r)
	choices := a.newChatChoices(r)
	choosing := len(choices) > 0
	if choosing && r.provider == "" {
		available = false
	}
	material := materialOf(c)
	bottom := m.pad
	if material.mica() {
		bottom = 0
	}
	composer := ui.Column(c.Key("agent-composer")).FillWidth().MaxWidth(agentConversationWidth).AlignSelf(ui.Center)
	inset := agentContentInset(composer.Bounds().W)
	composer.Padding(m.gap, inset, bottom, inset).Gap(m.gap / 2).Shrink(0).Children(func() {
		a.agentReconnectBanner(c, r)
		a.agentActivityLine(c, r)
		a.agentQueueView(c.Key("queued-follow-up"), r)
		if choosing {
			a.agentChoiceCards(c, r, choices, composer.Bounds().W-2*inset)
		}
		box := a.chatComposeBox(c.Key("agent-compose-box")).Bind(&r.composeBox).Margin(m.row, 0, 0, 0)
		if item, over := a.dragOver(box); box.FileDragOver() || over && (item.file != nil || carriable(item.tab)) {
			box.BorderColor(p.accent)
		}
		paths := box.DroppedFiles()
		if item, dropped := ui.Drop[dragItem](box); dropped {
			switch {
			case item.file != nil:
				paths = item.file.paths()
			case carriable(item.tab):
				paths = []string{item.tab.path()}
			}
		}
		if len(paths) > 0 {
			files := slices.Clone(paths)
			a.postChatAction(r, func() { a.addChatDetailFiles(r, files) })
		}
		width := box.Bounds().W
		if width <= 0 {
			width = 300
		}
		narrow, wide := width < 280, width >= 620
		if setup {
			box.Margin(0).Radius(18).Border(1, p.accent.Alpha(.28))
			narrow = false
		}
		box.Children(func() {
			a.agentDraftFiles(c, r)
			a.agentPasteView(c, r)
			placeholder := locales.AgentPlaceholder()
			if width >= 460 || setup {
				placeholder = locales.WorkspaceDraftHint()
			}
			input := a.chatDraftInput(c.Key("agent-input"), &r.draft, &r.input, placeholder)
			if setup {
				input.FontSize(16).MinHeight(100)
			} else if wide {
				input.FontSize(15).Margin(0, 0, 32, 0)
			}
			input.OnPaste(func(text string) bool { return a.pasteChatDraft(r, text) })
			previous := r.draftState
			if previous.text == r.draft && (previous.selectionPending || previous.id != 0 && (previous.id != input.ID() || previous.build+1 < a.builds)) {
				input.SetTextSelection(previous.selection[0], previous.selection[1])
			}
			anchor, caret := input.TextAnchorCaret()
			r.draftState = agentDraftState{id: input.ID(), build: a.builds, text: r.draft, selection: [2]int{anchor, caret}}
			if r.focusNext {
				input.Focus()
				r.focusNext = false
			}
			if input.Focused() {
				a.setCurrentChat(r)
			}
			suggestionKey := a.chatSuggestions(c, r, input)
			canConnect := available && !r.requestInFlight() && r.continuationReady()
			interrupt := a.settings.AgentBusySend == "interrupt"
			ready := canConnect && r.contextLoading == 0 && r.hasDraft()
			root, tree, composing := a.root, a.tree, input.Composing()
			input.OnTextKey(func(key ui.TextKey) bool {
				if suggestionKey != nil && !composing && suggestionKey(key) {
					return true
				}
				if !chatSubmitKey(key) {
					return false
				}
				if composing || a.loadsClosed || a.root != root || a.tree != tree || !a.chatShown(r) {
					return true
				}
				if !available || len(r.permissions) > 0 || !canConnect && !r.busy {
					return true
				}
				text := key.Text()
				r.draft = text
				if r.busy {
					a.submitBusyDraft(r, interrupt != (key.Mods == ui.Cmd))
				} else {
					a.sendChat(r)
				}
				if r.draft != text {
					key.SetText(r.draft)
				}
				return true
			})
			var modelButton ui.Element
			var modePopover func(ui.Element)
			ui.Column(c.Key("agent-compose-footer")).FillWidth().MinWidth(0).Padding(0, m.inset, m.pad, m.inset).Gap(m.gap).Children(func() {
				if narrow {
					ui.Row(c.Key("model-line")).FillWidth().MinWidth(0).Gap(m.gap).AlignItems(ui.Center).Children(func() {
						a.agentAttachButton(c, r)
						if !choosing || available {
							modelButton = a.agentModelButton(c, r)
						}
					})
				}
				toolbar := ui.Row(c.Key("agent-send-toolbar")).FillWidth().MinWidth(0).Gap(m.gap).AlignItems(ui.Center)
				if narrow {
					toolbar.Justify(ui.End).Gap(m.gap / 2)
				}
				toolbar.Children(func() {
					if setup {
						ui.Icon(c, uiicons.Folder()).FontSize(18).TextColor(p.text)
						ui.Text(c, filepath.Base(a.root)).Grow(1).MinWidth(0).FontSize(14).SingleLine().Ellipsis("…").TextColor(p.text)
						a.agentSendButton(c, iconArrowUp, locales.AgentSend(), false).Disabled(true).Background(p.accent.Alpha(.4)).Tooltip(locales.AgentProjectHint())
						return
					}
					if !narrow {
						a.agentAttachButton(c, r)
						if !wide && (!choosing || available) {
							modelButton = a.agentModelButton(c, r)
						}
					}
					if wide {
						a.workspaceDirectoryButton(c, r)
						ui.Spacer(c).MinWidth(0)
					} else if !narrow {
						ui.Spacer(c).MinWidth(0)
					}
					if !choosing {
						a.agentTargetPicker(c, r, wide)
					}
					if wide && (!choosing || available) {
						if !choosing {
							ui.Box(c.Key("model-divider")).Width(1).Height(16).Background(p.border).Shrink(0)
						}
						modelButton = a.agentModelButton(c, r)
					}
					if modes := agentGenericModes(r); len(modes) > 0 {
						modePopover = a.agentModePicker(c, r, modes, width >= 420)
					}
					if r.stopping || canConnect && r.err != "" {
						a.agentReconnectButton(c.Key("reconnect"), r, wide)
					}
					if r.busy || r.connecting {
						if r.canQueueDraft() {
							icon, label, alternate := uiicons.ListPlus(), locales.AgentQueueFollowUp(), locales.AgentInterruptSend()
							if interrupt {
								icon, label, alternate = iconArrowUp, alternate, label
							}
							send := a.agentSendButton(c, icon, label, !composing).Disabled(composing)
							if len(r.permissions) == 0 {
								send.Tooltip(label + " (" + keyText("Enter") + ")\n" + alternate + " (" + keyText("CmdOrCtrl+Enter") + ")")
							}
							if send.Clicked() {
								turn, generation := r.turn, r.generation
								a.postChatAction(r, func() {
									if r.turn == turn && r.generation == generation {
										a.submitBusyDraft(r, interrupt)
									}
								})
							}
						}
						stop := a.agentStopButton(c, r.stopping)
						if stop.Clicked() {
							a.postChatAction(r, func() { a.stopChat(r) })
						}
					} else {
						send := a.agentSendButton(c, iconArrowUp, locales.AgentSend(), ready).Disabled(!ready).
							Tooltip(locales.AgentSend() + " (" + keyText("Enter") + ")")
						if send.Clicked() {
							a.postChatAction(r, func() { a.sendChat(r) })
						}
					}
				})
			})
			// Absolute children paint above the box; the track's two pixels
			// start on its top border without moving the keyed draft input.
			if setup {
				return
			}
			usage := a.agentContextUsage(c, r).Absolute().Top(1 - m.row).Left(0)
			if r.modelPicker.open {
				a.agentModelPopover(c, r, modelButton, usage)
			}
			if modePopover != nil {
				modePopover(usage)
			}
		})
		a.agentUsageFooter(c, r, width)
	})
	if choosing && !a.settings.MicaEnabled {
		ui.Spacer(c.Key("new-chat-bottom")).MinHeight(0)
	}
}

func (a *app) agentStopButton(c *ui.Context, stopping bool) ui.Element {
	p, m := a.pal, a.pal.metricsOr()
	label := locales.AgentStop()
	button := ui.ButtonBase(c.Key("agent-stop")).Size(32, 32).Shrink(0).Radius(m.radiusFull).
		Label(label).Tooltip(label).Description("").AlignItems(ui.Center).Justify(ui.Center).
		Border(1, p.border).Transition(hoverFade).Disabled(stopping)
	if stopping {
		button.Description(locales.AgentStopping())
	}
	ink := p.muted
	if button.Hovered() {
		button.BorderColor(p.dangerFg)
		ink = p.dangerFg
	}
	button.Children(func() {
		if stopping {
			ui.Spinner(c).Size(12, 12).TextColor(ink)
		} else {
			ui.Icon(c, iconStopSquare).FontSize(13).TextColor(ink)
		}
	})
	return button
}

func (a *app) agentReconnectButton(c *ui.Context, chat *agentChat, showLabel bool) {
	label := locales.AgentReconnect()
	metrics := a.pal.metricsOr()
	var retry ui.Element
	if showLabel {
		retry = retryButton(c, label).Height(28).Padding(0, metrics.inset)
	} else {
		retry = a.iconButtonBase(c, iconRefresh, label, false).Size(28, 28).Border(1, a.pal.border)
	}
	if retry.Radius(metrics.radiusFull).Shrink(0).KeepFocus().Tooltip(label).Cursor(ui.CursorPointer).Disabled(chat.reconnecting).Clicked() {
		a.postChatAction(chat, func() { a.reconnectChat(chat) })
	}
}

func (a *app) workspaceDirectoryButton(c *ui.Context, chat *agentChat) {
	pal := a.pal
	button := ui.ButtonBase(c.Key("workspace-directory")).Height(30).Gap(6).Padding(0, 6).Radius(8).AlignItems(ui.Center).
		Label(locales.AgentWorkspaceDirectory()).Tooltip(a.root).Cursor(ui.CursorPointer).KeepFocus()
	open := ui.Local(button, "open", func() bool { return false })
	if button.Clicked() {
		*open = !*open
	}
	if *open || button.Hovered() || button.FocusVisible() {
		button.Background(pal.hover)
	}
	button.Expanded(*open).Children(func() {
		ui.Icon(c, uiicons.Shield()).FontSize(14).TextColor(pal.muted)
		ui.Text(c, locales.SideWorkingTree()).FontSize(13).TextColor(pal.text).SingleLine()
		ui.Icon(c, iconChevronDown).FontSize(10).TextColor(pal.muted)
	})
	if *open {
		ui.PopoverBase(c.Key("workspace-path"), button, open, func(panel ui.Element) {
			a.floating(c, panel.Width(340).Radius(12).Padding(14).Gap(8), false).AttachTo(button, ui.AnchorTopStart, ui.AnchorBottomStart).Children(func() {
				ui.Text(c, locales.AgentWorkspaceDirectory()).FontSize(13).FontWeight(600).TextColor(pal.text)
				ui.Text(c, shortenHome(a.root)).FontSize(13).TextColor(pal.muted).FillWidth().Selectable()
				permission := chat.defaultPermission
				if !chat.permissionInitialized && chat.continuation == nil && chat.codexRecovery == nil {
					permission = a.settings.AgentDefaultPermission
				}
				label := locales.AgentSlashDefault()
				switch permission {
				case "read-only":
					label = locales.PrefOptAgentDefaultPermissionReadonly()
				case "workspace-write":
					label = locales.PrefOptAgentDefaultPermissionWorkspacewrite()
				}
				ui.Text(c, label).FontSize(13).TextColor(pal.text)
				if actionButton(c.Key("permissions"), locales.PrefTitleAgentDefaultPermission(), iconSettings).Clicked() {
					*open = false
					a.post(func() { a.host.showSettings(settings.CatAgent, "agentDefaultPermission") })
				}
			})
			if panel.OverlayShortcut(0, ui.KeyEscape) {
				*open = false
			}
		})
	}
}

func (a *app) agentAttachButton(c *ui.Context, chat *agentChat) {
	label := locales.AgentAttachFiles()
	button := a.iconButton(c.Key("attach"), iconPlus, label, false).Size(28, 28).Radius(a.pal.metricsOr().radiusFull).
		Shrink(0).KeepFocus().Cursor(ui.CursorPointer)
	if !button.Hovered() && !button.FocusVisible() {
		button.Background(a.pal.text.Alpha(0.045))
	}
	if button.Clicked() {
		a.postChatAction(chat, func() { a.chooseChatDetailFiles(chat) })
	}
}

func (a *app) agentDraftFiles(c *ui.Context, chat *agentChat) {
	draft := &chat.sources.draft
	if !draft.hasFiles() {
		return
	}
	palette := a.pal
	metrics := palette.metricsOr()
	const chipWidth, chipHeight, iconSize = 112, 24, 14
	strip := ui.ScrollHorizontal(c.Key("draft-files")).FillWidth().MinWidth(0).Height(chipHeight + 2*metrics.gap).Shrink(0)
	state := ui.Local(strip, "preview", func() attachmentHover { return attachmentHover{} })
	var active, hovered, focused attachmentAnchor
	strip.Children(func() {
		ui.Row(c).AlignItems(ui.Center).Gap(metrics.gap).Padding(metrics.gap, metrics.inset).Children(func() {
			for index := range draft.refs {
				ref := &draft.refs[index]
				if ref.file == "" {
					continue
				}
				chip := ui.Row(c.Key(ref.file)).Size(chipWidth, chipHeight).Shrink(0).AlignItems(ui.Center).Gap(metrics.gap).
					Padding(0, 2, 0, metrics.pad).Radius(metrics.radius).Background(palette.surfaceHover).Clip().Focusable().Label(ref.label).Description(shortenHome(ref.file))
				chip.Children(func() {
					if ref.preview != nil {
						ui.Image(c, ref.preview).Size(iconSize, iconSize).Fit(ui.Contain).Radius(metrics.radius / 2).Shrink(0)
					} else {
						icon, ink := a.fileIcon(ref.label)
						iconThemeView(c, palette, icon, ink, iconSize)
					}
					ui.Text(c, ref.label).FontSize(metrics.textSmall).TextColor(palette.text).SingleLine().Grow(1).MinWidth(0).Shrink(1)
					label := locales.AgentChatRemoveAttachment(ref.label)
					remove := a.iconButton(c.Key("remove"), iconX, label, false).Size(18, 18).Shrink(0).KeepFocus()
					if remove.Clicked() {
						name := ref.file
						a.postChatAction(chat, func() { chat.removeDraftFile(name) })
					}
					anchor := attachmentAnchor{chip, ref}
					if chip.Hovered() && !remove.Hovered() {
						hovered = anchor
					}
					if chip.FocusVisible() {
						focused = anchor
					}
					if state.file == ref.file {
						active = anchor
					}
				})
			}
		})
	})
	a.attachmentPreview(c, state, active, hovered, focused)
}

func (a *app) agentSendButton(c *ui.Context, icon *ui.SVG, label string, ready bool) ui.Element {
	p, m := a.pal, a.pal.metricsOr()
	button := ui.ButtonBase(c.Key(label)).Size(32, 32).Shrink(0).Radius(m.radiusFull).
		Label(label).Tooltip(label).AlignItems(ui.Center).Justify(ui.Center).Transition(hoverFade)
	background, foreground := p.surfaceHover, p.muted
	if ready {
		background, foreground = p.fill, p.fillText
	} else if button.Hovered() {
		background, foreground = p.hover, p.text
	}
	button.Background(background).Children(func() {
		ui.Icon(c, icon).FontSize(16).TextColor(foreground)
	})
	return button
}

func (a *app) agentTargetPicker(c *ui.Context, r *agentChat, showName bool) {
	p := a.pal
	m := p.metricsOr()
	providers := a.agentProviders()
	provider := findChatProvider(r.provider, providers)
	name := provider.name
	if name == "" {
		name = locales.AgentChoose()
	}
	if r.hasRole() {
		name = r.roleLabel()
	}
	pick := ui.ButtonBase(c.Key("agent-provider")).Label(locales.AgentChoose()).Tooltip(name).
		Height(28).Gap(m.gap).Radius(m.radius).AlignItems(ui.Center).Justify(ui.Center).Shrink(0).
		Disabled(len(providers) == 0)
	if showName {
		pick.MaxWidth(100).Padding(0, m.pad).Shrink(1).MinWidth(24)
	} else {
		pick.Width(24)
	}
	if pick.Hovered() {
		pick.Background(p.hover)
	}
	pick.Children(func() {
		ui.Icon(c, provider.chatMark(p)).FontSize(14).TextColor(p.muted).Shrink(0)
		if showName {
			ui.Text(c, name).FontSize(m.textSmall).TextColor(p.muted).SingleLine().Shrink(1).MinWidth(0)
		}
	})
	a.agentMenuButton(c, pick, r, false)
}

type agentStatusMark struct {
	label string
	icon  *ui.SVG
	color ui.Color
}

func agentTargetStatus(r *agentChat, disabled bool, p *palette) agentStatusMark {
	switch {
	case disabled:
		return agentStatusMark{locales.AgentDisabled(), uiicons.Ban(), p.muted}
	case r != nil && len(r.permissions) > 0:
		return agentStatusMark{locales.AgentPermission(), uiicons.LockKeyhole(), p.modifiedFg}
	case r != nil && r.stopping:
		return agentStatusMark{locales.AgentStopping(), uiicons.LoaderCircle(), p.modifiedFg}
	case r != nil && r.connecting:
		return agentStatusMark{locales.AgentConnecting(), uiicons.LoaderCircle(), p.modifiedFg}
	case r != nil && r.busy:
		return agentStatusMark{locales.AgentWorking(), uiicons.Activity(), p.accent}
	case r != nil && r.sessionID != "":
		return agentStatusMark{locales.AgentOnline(), uiicons.CircleCheck(), p.addedFg}
	case r != nil && r.err != "":
		return agentStatusMark{locales.AgentStatusFailed(), uiicons.TriangleAlert(), p.dangerFg}
	default:
		return agentStatusMark{locales.AgentOffline(), uiicons.Link2Off(), p.muted}
	}
}

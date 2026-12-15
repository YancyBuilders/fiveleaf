package main

import (
	"cmp"
	"slices"
	"strings"

	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

type agentModePickerState struct {
	open, keyed bool
	generation  uint64
	session     string
}

func agentModeGroupLabel(group string) string {
	switch group {
	case "Built-in":
		return locales.AgentModeBuiltIn()
	case "Plugins":
		return locales.AgentModePlugins()
	default:
		return group
	}
}

func groupedAgentModes(modes []agentChoice) []agentChoice {
	order := make(map[string]int)
	for _, mode := range modes {
		if _, seen := order[mode.group]; !seen {
			order[mode.group] = len(order)
		}
	}
	if len(order) < 2 {
		return modes
	}
	grouped := slices.Clone(modes)
	slices.SortStableFunc(grouped, func(left, right agentChoice) int {
		return order[left.group] - order[right.group]
	})
	return grouped
}

func (a *app) agentModePicker(ctx *ui.Context, chat *agentChat, modes []agentChoice, showName bool) func(ui.Element) {
	palette, metrics := a.pal, a.pal.metricsOr()
	current := agentGenericMode(chat)
	name := locales.AgentMode()
	for _, mode := range modes {
		if mode.id == current {
			name = cmp.Or(mode.name, mode.id, name)
			break
		}
	}
	disabled := chat.requestInFlight() || chat.client == nil || chat.sessionID == ""
	toggle := ui.ButtonBase(ctx.Key("agent-mode")).Label(locales.AgentMode()).Tooltip(name).
		Height(28).Gap(5).Radius(metrics.radiusFull).AlignItems(ui.Center).Justify(ui.Center).
		Border(1, palette.border).Disabled(disabled).Shrink(0).Clip()
	picker := ui.Local(toggle, "picker", func() agentModePickerState { return agentModePickerState{} })
	if disabled || picker.generation != chat.generation || picker.session != chat.sessionID {
		picker.open = false
	}
	keyed := toggle.Shortcut(0, ui.KeyDown) || toggle.Shortcut(0, ui.KeyUp)
	opening := !disabled && (toggle.Clicked() || keyed)
	if opening {
		*picker = agentModePickerState{open: !picker.open, keyed: keyed, generation: chat.generation, session: chat.sessionID}
	}
	if showName {
		toggle.MaxWidth(148).Padding(0, 9).Shrink(1).MinWidth(56)
	} else {
		toggle.Width(24)
	}
	if picker.open || toggle.FocusVisible() {
		toggle.Background(palette.active).BorderColor(palette.accent.Alpha(0.5))
	} else if toggle.Hovered() {
		toggle.Background(palette.hover)
	}
	toggle.Expanded(picker.open).Children(func() {
		ui.Icon(ctx, iconSparkles).FontSize(14).TextColor(palette.muted).Shrink(0)
		if showName {
			ui.Text(ctx, name).FontSize(metrics.textSmall).TextColor(palette.text).SingleLine().Shrink(1).MinWidth(0)
			ui.Icon(ctx, iconChevronDown).FontSize(10).TextColor(palette.muted).Shrink(0)
		}
	})
	if !picker.open {
		return nil
	}
	return func(anchor ui.Element) {
		if anchor.Pressed() || chat.modelPicker.open {
			picker.open = false
			return
		}
		ui.PopoverBase(ctx.Key("agent-mode-popover"), toggle, &picker.open, func(panel ui.Element) {
			bounds := anchor.Bounds()
			width, height := ctx.Size()
			width = min(352, max(0, width-24), max(224, bounds.W))
			height = min(388, max(0, max(bounds.Y, height-bounds.Y-bounds.H)-20))
			a.floating(ctx, panel.Width(width).MaxHeight(height).Radius(metrics.radiusCard), false).
				AttachTo(anchor, ui.AnchorTopEnd, ui.AnchorBottomEnd).Margin(0, 0, 8, 0).Clip().
				Role(ui.RoleMenu).Label(locales.AgentMode())
			if !picker.keyed {
				panel.Opacity(panel.Keyframes("show", []ui.Keyframe{{Value: 0}, {At: motionPopover, Value: 1, Ease: ui.EaseOut}}))
			}
			panel.Children(func() {
				modes := groupedAgentModes(modes)
				rows := make([]ui.Element, len(modes))
				focus := 0
				ui.Scroll(ctx.Key("mode-options")).FillWidth().MinHeight(0).MaxHeight(max(0, height-2)).Padding(6).Children(func() {
					for index, mode := range modes {
						if index == 0 || mode.group != modes[index-1].group {
							if index > 0 {
								ui.Box(ctx).Height(1).Margin(4, 8).Background(palette.border).Shrink(0)
							}
							if mode.group != "" {
								ui.Text(ctx, agentModeGroupLabel(mode.group)).FontSize(metrics.textSmall).TextColor(palette.muted).
									FontWeight(metrics.weightMedium).SingleLine().Padding(6, 10).Shrink(0)
							}
						}
						row := a.agentModeRow(ctx, mode, mode.id == current)
						rows[index] = row
						if opening && mode.id == current || row.Focused() {
							focus = index
						}
						if row.Clicked() {
							picker.open = false
							toggle.Focus()
							if mode.id != current {
								client, session, generation := chat.client, chat.sessionID, chat.generation
								a.postChatAction(chat, func() {
									if chat.client == client && chat.sessionID == session && chat.generation == generation {
										a.setChatGenericMode(chat, mode.id)
									}
								})
							}
						}
					}
				})
				switch {
				case panel.OverlayShortcut(0, ui.KeyEscape):
					picker.open = false
					toggle.Focus()
					return
				case panel.Shortcut(0, ui.KeyDown):
					focus = min(len(rows)-1, focus+1)
				case panel.Shortcut(0, ui.KeyUp):
					focus = max(0, focus-1)
				case panel.Shortcut(0, ui.KeyHome):
					focus = 0
				case panel.Shortcut(0, ui.KeyEnd):
					focus = len(rows) - 1
				case !opening:
					return
				}
				rows[focus].Focus().ScrollIntoView()
			})
		})
	}
}

func (a *app) agentModeRow(ctx *ui.Context, mode agentChoice, current bool) ui.Element {
	palette, metrics := a.pal, a.pal.metricsOr()
	name := cmp.Or(mode.name, mode.id, locales.AgentSlashDefault())
	detail := strings.TrimSpace(mode.description)
	row := ui.ButtonBase(ctx.Key("mode:"+mode.id)).FillWidth().MinWidth(0).MinHeight(36).Padding(7, 9).Gap(8).
		Radius(metrics.radius).Border(1, ui.Color{}).AlignItems(ui.Center).Justify(ui.Start).Shrink(0).
		Role(ui.RoleMenuItemRadio).Label(name).Checked(current).Description(detail).Tooltip(strings.TrimSpace(name + "\n" + detail))
	if row.FocusVisible() {
		row.Background(palette.active).BorderColor(palette.accent.Alpha(0.55))
	} else if row.Hovered() {
		row.Background(palette.hover)
	} else if current {
		row.Background(palette.accent.Alpha(0.08))
	}
	row.Children(func() {
		ui.Column(ctx).Gap(3).Grow(1).MinWidth(0).Children(func() {
			ui.Text(ctx, name).FontSize(metrics.textBody).FontWeight(metrics.weightMedium).TextColor(palette.text).SingleLine()
			if detail != "" {
				ui.Text(ctx, detail).FontSize(metrics.textSmall).TextColor(palette.muted).MaxLines(2)
			}
		})
		if current {
			ui.Icon(ctx, iconCheck).FontSize(15).TextColor(palette.accent).Shrink(0)
		}
	})
	return row
}

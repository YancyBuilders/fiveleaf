package main

import (
	"time"

	"github.com/egoist/mygo/ui"
	uiicons "github.com/smallnest/uix/components/lucide"

	"fiveleaf/locales"
)

const actionNoticeTimeout = 8 * time.Second

var toastMotion = ui.ElementTransition{Duration: motionMove, Colors: true, Enter: &ui.Motion{Y: -12}, Exit: &ui.Motion{Y: -6}}

func notificationViewport(c *ui.Context, palette *palette, topInset float32, historyOpen bool) {
	metrics := palette.metricsOr()
	margin := 3 * metrics.pad
	width, _ := c.Size()
	ui.ToastViewportBase(c, func(viewport ui.Element, notices []ui.Toast) {
		viewport.Padding(topInset+margin, margin, 0, margin).Justify(ui.Start).AlignItems(ui.End).Gap(2 * metrics.gap)
		for index := len(notices) - 1; index >= 0; index-- {
			notice := notices[index]
			receipt, _ := notice.Data.(notificationReceipt)
			if receipt.store != nil && receipt.store.NotificationIndex(receipt.id) < 0 {
				c.CloseToast(notice.ID)
			} else if !historyOpen {
				notificationCard(c, palette, notice, receipt, min(380, max(0, width-2*margin)))
			}
		}
	})
}

func notificationCard(c *ui.Context, palette *palette, notice ui.Toast, receipt notificationReceipt, width float32) {
	metrics := palette.metricsOr()
	surface := c.Theme().Surface
	parts := ui.ToastBase(c, notice)
	card := parts.Root.Row().Width(width).AlignItems(ui.Center).Gap(2*metrics.gap).
		Padding(metrics.inset).Radius(metrics.radiusCard).Background(surface).Border(1, palette.border)
	if material := materialOf(c); material.mica() {
		material.glassCard(card, palette, metrics.radiusCard+metrics.pad)
	} else {
		card.Shadow(0, 4, 16, 0, palette.shadow)
	}
	if !c.Preferences().ReduceMotion {
		card.Transition(toastMotion)
	}
	card.Children(func() {
		if notificationRemoveButton(c, parts.CloseButton(), palette, notice.Title) || card.Shortcut(0, ui.KeyEscape) {
			receipt.read()
		}
		icon, ink := notificationMark(notice.Type, palette)
		var mark ui.Element
		if notice.Type == "progress" && !c.Preferences().ReduceMotion {
			mark = ui.Spinner(c.Key("mark"))
		} else {
			mark = ui.Icon(c.Key("mark"), icon).FontSize(16)
		}
		mark.Size(16, 16).Shrink(0).TextColor(legible(ink, palette.dark, surface))
		message := ui.ButtonBase(c.Key("message")).Column().AlignItems(ui.Stretch).Grow(1).Shrink(1).MinWidth(0).Gap(metrics.gap).Label(notice.Title).Cursor(ui.CursorPointer)
		if message.Clicked() {
			receipt.read()
			c.CloseToast(notice.ID)
		}
		message.Children(func() {
			title := ui.Text(c, notice.Title).FontSize(metrics.textBody).TextColor(palette.text).MaxLines(3).Tooltip(notice.Title)
			if notice.Description != "" {
				title.FontWeight(metrics.weightBold)
				ui.Text(c, notice.Description).FontSize(metrics.textSmall).TextColor(legible(palette.muted, palette.dark, surface)).MaxLines(3).Tooltip(notice.Description)
			}
		})
		notificationCopyButton(c, palette, notice.Title, notice.Description)
		if notice.Action != "" {
			button := parts.ActionButton().Height(metrics.control).MaxWidth(width/3).Padding(0, metrics.pad).
				Radius(metrics.radius).Tooltip(notice.Action).Cursor(ui.CursorPointer).Transition(hoverFade)
			if button.Clicked() {
				receipt.read()
			}
			if button.Hovered() || button.FocusVisible() {
				button.Background(palette.hover)
			}
			button.Children(func() {
				ui.Text(c, notice.Action).FontSize(metrics.textBody).FontWeight(metrics.weightMedium).
					TextColor(legible(palette.accent, palette.dark, surface)).Shrink(1).MinWidth(0).SingleLine()
			})
		}
	})
}

func notificationCopyText(title, description string) string {
	if title != "" && description != "" {
		return title + "\n" + description
	}
	return title + description
}

func notificationCopyButton(c *ui.Context, palette *palette, title, description string) {
	button := ui.ButtonBase(c.Key("copy"))
	copiedUntil := ui.Local(button, "copied", func() time.Time { return time.Time{} })
	if button.Clicked() {
		c.WriteClipboard(notificationCopyText(title, description))
		*copiedUntil = c.Now().Add(motionCopyFeedback)
		c.Announce(locales.LogCopied())
	}
	icon, label := iconCopy, locales.CopyLabel()
	if remaining := copiedUntil.Sub(c.Now()); remaining > 0 {
		icon, label = iconCheck, locales.LogCopied()
		c.After(remaining)
	}
	notificationIconButton(c, button, palette, icon, label)
}

func notificationRemoveButton(c *ui.Context, button ui.Element, palette *palette, title string) bool {
	notificationIconButton(c, button, palette, uiicons.CircleX(), locales.NotificationRemove(title))
	return button.Clicked()
}

func notificationIconButton(c *ui.Context, button ui.Element, palette *palette, icon *ui.SVG, label string) {
	metrics := palette.metricsOr()
	button.Size(metrics.control, metrics.control).Shrink(0).Radius(metrics.radiusFull).AlignItems(ui.Center).Justify(ui.Center).
		Label(label).Tooltip(label).Cursor(ui.CursorPointer).Transition(hoverFade)
	ink := palette.muted
	if button.Hovered() || button.FocusVisible() {
		button.Background(palette.hover)
		ink = palette.text
	}
	button.Children(func() {
		ui.Icon(c, icon).FontSize(15).TextColor(legible(ink, palette.dark, c.Theme().Surface))
	})
}

func notificationMark(kind string, palette *palette) (*ui.SVG, ui.Color) {
	switch kind {
	case "progress":
		return iconActivity, palette.accent
	case "approval":
		return iconMessageAlert, palette.modifiedFg
	case "success":
		return iconCircleCheck, palette.addedFg
	case "warning":
		return iconTriangleAlert, palette.modifiedFg
	case "error":
		return iconOctagonAlert, palette.dangerFg
	case "idle":
		return iconMinus, palette.muted
	case "undo":
		return iconUndo, palette.accent
	default:
		return iconInfo, palette.accent
	}
}

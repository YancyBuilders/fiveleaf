package main

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"fiveleaf/internal/settings"
	"fiveleaf/locales"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/ui"
)

type islandNotice struct {
	copiedUntil                time.Time
	receipt                    notificationReceipt
	owner                      *app
	chat                       *agentChat
	title, detail, kind, stamp string
}

func islandHistoryTitle() string { return locales.NotificationHistory() }

func (island *agentIsland) noticeTarget(store *settings.Settings, id uint64) (*app, *agentChat) {
	for _, entry := range slices.Backward(island.notices) {
		if entry.receipt.store == store && entry.receipt.id == id && entry.owner != nil && !entry.owner.loadsClosed {
			return entry.owner, entry.chat
		}
	}
	return nil, nil
}

func islandReply(chat *agentChat) string {
	for _, message := range slices.Backward(chat.messages) {
		if message == nil {
			continue
		}
		if message.historical || message.role == "user" {
			break
		}
		if message.role == "assistant" && strings.TrimSpace(message.text) != "" {
			return strings.Join(strings.Fields(truncate(strings.TrimSpace(message.text), 120)), " ")
		}
	}
	return ""
}

func (island *agentIsland) notify(owner *app, chat *agentChat, toast ui.Toast, receipt notificationReceipt) bool {
	if island.panel == 0 && !island.create() {
		return false
	}
	if chat != nil && toast.Type == "success" && island.focused != nil && island.focused.active != nil && island.focused.active.a == owner && island.focused.win.IsFocused() && owner.chatShown(chat) {
		receipt.read()
		if island.change(owner, chat, agentTaskIdle, time.Now()) {
			island.render()
		}
		return true
	}
	island.enqueue(owner, chat, toast, receipt, time.Now())
	island.render()
	return true
}

func (island *agentIsland) enqueue(owner *app, chat *agentChat, toast ui.Toast, receipt notificationReceipt, now time.Time) {
	entry := islandNotice{owner: owner, chat: chat, receipt: receipt, title: toast.Title, detail: toast.Description, kind: toast.Type, stamp: now.Format("15:04")}
	duration := 3 * time.Second
	island.previewText = ""
	if toast.Type == "error" || toast.Type == "approval" {
		duration = actionNoticeTimeout
	}
	if chat != nil {
		entry.title = cmp.Or(chat.roleLabel(), chat.provider, "Agent") + " · " + toast.Title
		if toast.Type == "success" && !island.expanded {
			if reply := islandReply(chat); reply != "" {
				island.previewText, duration = reply, 5*time.Second
			}
		}
	}
	island.notices = append(island.notices, entry)
	island.hidden = false
	if !island.expanded {
		island.previewUntil = now.Add(duration)
	}
}

func (island *agentIsland) refreshNotices(now time.Time) bool {
	beforeTasks := len(island.tasks)
	island.tasks = slices.DeleteFunc(island.tasks, func(task islandTask) bool {
		return task.state == agentTaskCompleted && task.chat.taskReceipt.store != nil && !task.chat.taskReceipt.unread()
	})
	before := len(island.notices)
	changed := false
	for index := range island.notices {
		entry := &island.notices[index]
		if !entry.copiedUntil.IsZero() && !now.Before(entry.copiedUntil) {
			entry.copiedUntil = time.Time{}
			changed = true
		}
	}
	if before > 0 {
		latest := island.notices[before-1].receipt
		if latest.store.NotificationIndex(latest.id) < 0 {
			island.previewText = ""
			island.previewUntil = time.Time{}
		}
	}
	island.notices = slices.DeleteFunc(island.notices, func(entry islandNotice) bool {
		return entry.receipt.store.NotificationIndex(entry.receipt.id) < 0
	})
	if len(island.notices) == 0 {
		island.inbox = false
		island.previewUntil = time.Time{}
	} else if len(island.tasks) == 0 && island.expanded {
		island.inbox = true
	}
	if !island.previewUntil.IsZero() && !now.Before(island.previewUntil) {
		island.previewText = ""
		island.previewUntil = time.Time{}
		return true
	}
	return changed || before != len(island.notices) || beforeTasks != len(island.tasks)
}

func (island *agentIsland) rowCount() int {
	if island.inbox || len(island.tasks) == 0 {
		return len(island.notices)
	}
	return len(island.tasks)
}

func (island *agentIsland) noticeClick(tag int) {
	switch tag {
	case -1:
		if island.inbox && len(island.tasks) == 0 {
			island.collapse()
			return
		}
		island.inbox = !island.inbox
		island.expanded, island.page, island.previewUntil = true, 0, time.Time{}
		island.panel.Send(sel("makeKeyWindow"))
		island.render()
	case -2:
		for _, entry := range island.notices {
			entry.receipt.read()
		}
		island.collapse()
	default:
		action := -tag - 3
		index := action / 2
		if action < 0 || index >= len(island.notices) {
			return
		}
		entry := island.notices[index]
		if action%2 == 1 {
			if entry.owner == nil {
				return
			}
			entry.owner.services.WriteClipboard(notificationCopyText(entry.title, entry.detail))
			island.notices[index].copiedUntil = time.Now().Add(motionCopyFeedback)
			if island.panel != 0 {
				island.render()
			}
			return
		}
		entry.receipt.read()
		island.collapse()
		if entry.owner != nil && !entry.owner.loadsClosed {
			if entry.chat != nil {
				entry.owner.openNotifiedChat(entry.chat)
			} else {
				entry.owner.host.showApp(entry.owner)
			}
		}
	}
}

func (island *agentIsland) noticeHeader(view objc.ID, left, height float64) {
	icon := "bell.fill"
	if island.inbox && len(island.tasks) > 0 {
		icon = "list.bullet"
	}
	islandSymbol(view, icon, island.theme.accent, islandRect(left+4, height-29, 16, 16))
	count := strconv.Itoa(len(island.notices))
	islandLabel(view, count, island.theme.text, 13, islandRect(left+24, height-31, 34, 20), false)
	island.button(view, -1, islandHistoryTitle()+" "+count, islandRect(left, height-42, 58, 42))
}

func (island *agentIsland) noticeRow(view objc.ID, index int, width, bottom float64) {
	entry := island.notices[index]
	theme := island.theme
	if !island.expanded && island.previewText != "" {
		entry.detail = island.previewText
	}
	icon, color := "bell", theme.accent
	switch entry.kind {
	case "approval":
		icon, color = "lock", theme.modifiedFg
	case "error":
		icon, color = "exclamationmark.triangle", theme.dangerFg
	case "success":
		icon, color = "checkmark.circle", theme.addedFg
	}
	islandSymbol(view, icon, color, islandRect(14, bottom+18, 20, 20))
	islandLabel(view, entry.title, theme.text, 14, islandRect(42, bottom+27, width-118, 20), false)
	islandLabel(view, entry.stamp, theme.muted, 12, islandRect(width-70, bottom+27, 52, 20), true)
	rowWidth := width
	if island.expanded {
		rowWidth -= 44
		glyph, label, tint := "doc.on.doc", locales.CopyLabel(), theme.muted
		if !entry.copiedUntil.IsZero() {
			glyph, label, tint = "checkmark", locales.LogCopied(), theme.accent
		}
		islandSymbol(view, glyph, tint, islandRect(width-34, bottom+8, 16, 16))
		island.button(view, -4-2*index, label+" "+entry.title, islandRect(rowWidth, bottom, 40, 30))
	}
	islandLabel(view, entry.detail, theme.muted, 12, islandRect(42, bottom+7, rowWidth-60, 18), false)
	island.button(view, -3-2*index, entry.title+" "+entry.detail, islandRect(0, bottom, rowWidth, 56))
}

func (island *agentIsland) noticeFooter(view objc.ID, width float64) {
	label := locales.NotificationClearHistory()
	islandLabel(view, label, island.theme.accent, 12, islandRect(16, 10, width-34, 20), true)
	island.button(view, -2, label, islandRect(width-188, 4, 176, 32))
}

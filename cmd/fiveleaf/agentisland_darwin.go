package main

import (
	"cmp"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo/ui"
)

type islandTask struct {
	owner      *app
	chat       *agentChat
	state      agentTaskState
	start, end time.Time
}

type agentIsland struct {
	previewText      string
	notices          []islandNotice
	inbox            bool
	previewUntil     time.Time
	focused          *frame
	display          railRect
	theme            *palette
	tasks            []islandTask
	expanded, hidden bool
	page             int
	panel, timer     objc.ID
	anchor           railPoint
	frame            railRect
	clocks           []objc.ID
}

var islandOrder = []agentTaskState{agentTaskApproval, agentTaskFailed, agentTaskRunning, agentTaskCompleted}

func init() {
	if agentCapabilityEnabled {
		island := new(agentIsland)
		watchIslandWindow = island.watch
		islandNotification = island.notify
		islandNoticeTarget = island.noticeTarget
		updateAgentIsland = func(owner *app, chat *agentChat, state agentTaskState) {
			if island.change(owner, chat, state, time.Now()) {
				island.render()
			}
		}
	}
}

func (island *agentIsland) watch(window *frame) {
	follow := func() {
		if window.active == nil || window.win.IsDestroyed() {
			return
		}
		island.focused = window
		if len(island.tasks)+len(island.notices) != 0 && !island.hidden {
			island.rememberPosition()
			if island.followDisplay() || island.currentTheme() != island.theme {
				island.render()
			}
		}
	}
	whenFocused := func() {
		if window.win.IsFocused() {
			follow()
		}
	}
	window.win.OnFocus(follow)
	window.win.OnMove(whenFocused)
	window.win.OnClosed(func() {
		if island.focused == window {
			island.focused = nil
		}
	})
	whenFocused()
}

func (island *agentIsland) followDisplay() bool {
	window := island.focused
	var screen objc.ID
	if window != nil && !window.win.IsDestroyed() && window.win.IsFocused() {
		screen = objc.ID(window.win.NativeHandle()).Send(sel("screen"))
	}
	if screen == 0 {
		screen = islandFrontScreen()
	}
	if screen == 0 {
		return false
	}
	return island.moveToDisplay(objc.Send[railRect](screen, sel("frame")), objc.Send[railRect](screen, sel("visibleFrame")))
}

func (island *agentIsland) moveToDisplay(display, visible railRect) bool {
	if display == island.display {
		return false
	}
	first := island.display == (railRect{})
	island.display = display
	if first && island.anchor != (railPoint{}) && visible.containsIslandAnchor(island.anchor) {
		return false
	}
	island.anchor = visible.islandTop()
	return true
}

func (area railRect) containsIslandAnchor(anchor railPoint) bool {
	return anchor.X >= area.Origin.X && anchor.X < area.Origin.X+area.Size.Width && anchor.Y > area.Origin.Y && anchor.Y <= area.Origin.Y+area.Size.Height
}

func (area railRect) islandTop() railPoint {
	return railPoint{X: area.Origin.X + area.Size.Width/2, Y: area.Origin.Y + area.Size.Height - 6}
}

func (island *agentIsland) change(owner *app, chat *agentChat, state agentTaskState, now time.Time) bool {
	index := slices.IndexFunc(island.tasks, func(task islandTask) bool { return task.chat == chat })
	if state == agentTaskIdle {
		if index < 0 {
			return false
		}
		island.tasks = slices.Delete(island.tasks, index, index+1)
		return true
	}
	if index < 0 {
		index = len(island.tasks)
		island.tasks = append(island.tasks, islandTask{chat: chat, start: now})
	}
	task := &island.tasks[index]
	if !task.end.IsZero() {
		task.start = now
	}
	task.owner, task.state, task.end = owner, state, time.Time{}
	if state == agentTaskCompleted || state == agentTaskFailed {
		task.end = now
	}
	if task.start.Equal(now) || state == agentTaskApproval {
		island.hidden = false
	}
	return true
}

func (island *agentIsland) expire(now time.Time) bool {
	before := len(island.tasks)
	island.tasks = slices.DeleteFunc(island.tasks, func(task islandTask) bool {
		return !task.end.IsZero() && now.Sub(task.end) >= actionNoticeTimeout
	})
	return len(island.tasks) != before
}

func (island *agentIsland) summary() string {
	counts := map[agentTaskState]int{}
	for _, task := range island.tasks {
		counts[task.state]++
	}
	var parts []string
	for _, state := range islandOrder {
		if counts[state] > 0 {
			label, _ := state.notification()
			parts = append(parts, fmt.Sprintf("%d %s", counts[state], label))
		}
	}
	return strings.Join(parts, "  ·  ")
}

func islandClass(name string) objc.ID { return objc.ID(objc.GetClass(name)) }

func islandString(value string) objc.ID {
	return islandClass("NSString").Send(sel("stringWithUTF8String:"), strings.ReplaceAll(value, "\x00", ""))
}

func (island *agentIsland) create() bool {
	class, err := objc.RegisterClass("FiveLeafAgentPanel", objc.GetClass("NSPanel"), nil, nil, []objc.MethodDef{
		{Cmd: sel("canBecomeKeyWindow"), Fn: func(objc.ID, objc.SEL) bool { return true }},
		{Cmd: sel("cancelOperation:"), Fn: func(objc.ID, objc.SEL, objc.ID) { island.collapse() }},
		{Cmd: sel("islandClick:"), Fn: func(_ objc.ID, _ objc.SEL, sender objc.ID) {
			island.click(objc.Send[int](sender, sel("tag")))
		}},
		{Cmd: sel("islandTick:"), Fn: func(objc.ID, objc.SEL, objc.ID) { island.tick() }},
	})
	if err != nil {
		log.Printf("agent island: %v", err)
		return false
	}
	panel := objc.ID(class).Send(sel("alloc")).Send(sel("initWithContentRect:styleMask:backing:defer:"), railRect{}, 1<<7, 2, false)
	island.panel = panel
	panel.Send(sel("setTitle:"), islandString("FiveLeaf Agent"))
	panel.Send(sel("setLevel:"), 3)
	panel.Send(sel("setCollectionBehavior:"), 1|1<<4|1<<8)
	panel.Send(sel("setHidesOnDeactivate:"), false)
	panel.Send(sel("setMovableByWindowBackground:"), true)
	panel.Send(sel("setOpaque:"), false)
	panel.Send(sel("setBackgroundColor:"), islandClass("NSColor").Send(sel("clearColor")))
	panel.Send(sel("setHasShadow:"), true)
	panel.Send(sel("setAnimationBehavior:"), 2)
	defaults := islandClass("NSUserDefaults").Send(sel("standardUserDefaults"))
	island.anchor = railPoint{X: objc.Send[float64](defaults, sel("doubleForKey:"), islandString("IslandCenter")), Y: objc.Send[float64](defaults, sel("doubleForKey:"), islandString("IslandTop"))}
	return panel != 0
}

func (island *agentIsland) collapse() {
	island.inbox = false
	island.previewUntil = time.Time{}
	island.previewText = ""
	island.expanded = false
	if island.panel == 0 {
		return
	}
	island.panel.Send(sel("resignKeyWindow"))
	island.render()
}

const islandPageSize = 6

func (island *agentIsland) click(tag int) {
	if tag < 0 {
		island.noticeClick(tag)
		return
	}
	switch tag {
	case 0:
		if island.expanded {
			island.collapse()
			return
		}
		slices.SortStableFunc(island.tasks, func(left, right islandTask) int {
			return cmp.Compare(slices.Index(islandOrder, left.state), slices.Index(islandOrder, right.state))
		})
		island.expanded, island.page = true, 0
		island.previewUntil = time.Time{}
		island.inbox = len(island.tasks) == 0
		island.panel.Send(sel("makeKeyWindow"))
	case 1:
		island.hidden = true
	case 2:
		island.page = (island.page + 1) % max(1, (island.rowCount()+islandPageSize-1)/islandPageSize)
	default:
		index := tag - 3
		if index >= 0 && index < len(island.tasks) {
			island.showTask(index)
		}
		return
	}
	island.render()
}

func (island *agentIsland) showTask(index int) {
	if index < 0 || index >= len(island.tasks) {
		return
	}
	task := island.tasks[index]
	island.collapse()
	if task.owner != nil {
		task.owner.host.showApp(task.owner)
		task.owner.openNotifiedChat(task.chat)
	}
}

func (island *agentIsland) tick() {
	now := time.Now()
	if island.expire(now) || island.refreshNotices(now) {
		island.render()
		return
	}
	if island.hidden {
		return
	}
	island.rememberPosition()
	if island.followDisplay() || island.currentTheme() != island.theme || island.panel.Send(sel("screen")) == 0 {
		island.render()
		return
	}
	island.updateClocks(now)
}

func (island *agentIsland) updateClocks(now time.Time) {
	for offset, label := range island.clocks {
		task := island.tasks[island.page*islandPageSize+offset]
		end := task.end
		if end.IsZero() {
			end = now
		}
		seconds := int(end.Sub(task.start).Seconds())
		label.Send(sel("setStringValue:"), islandString(fmt.Sprintf("%02d:%02d", seconds/60, seconds%60)))
	}
}

func (island *agentIsland) rememberPosition() {
	frame := objc.Send[railRect](island.panel, sel("frame"))
	if island.frame.Size.Width == 0 || frame == island.frame {
		return
	}
	island.frame = frame
	island.anchor = railPoint{X: frame.Origin.X + frame.Size.Width/2, Y: frame.Origin.Y + frame.Size.Height}
	defaults := islandClass("NSUserDefaults").Send(sel("standardUserDefaults"))
	defaults.Send(sel("setDouble:forKey:"), island.anchor.X, islandString("IslandCenter"))
	defaults.Send(sel("setDouble:forKey:"), island.anchor.Y, islandString("IslandTop"))
}

func (island *agentIsland) layout(width, height float64) railRect {
	if island.anchor != (railPoint{}) {
		screens := islandClass("NSScreen").Send(sel("screens"))
		for index := range int(screens.Send(sel("count"))) {
			area := objc.Send[railRect](screens.Send(sel("objectAtIndex:"), index), sel("visibleFrame"))
			if area.containsIslandAnchor(island.anchor) {
				return islandFrame(area, island.anchor, width, height)
			}
		}
	}
	area := objc.Send[railRect](islandClass("NSScreen").Send(sel("mainScreen")), sel("visibleFrame"))
	island.anchor = area.islandTop()
	return islandFrame(area, island.anchor, width, height)
}

func islandFrame(area railRect, anchor railPoint, width, height float64) railRect {
	left := max(area.Origin.X, min(anchor.X-width/2, area.Origin.X+area.Size.Width-width))
	bottom := max(area.Origin.Y, min(anchor.Y-height, area.Origin.Y+area.Size.Height-height))
	return railRect{Origin: railPoint{X: left, Y: bottom}, Size: railSizeValue{Width: width, Height: height}}
}

func islandRect(left, bottom, width, height float64) railRect {
	return railRect{Origin: railPoint{X: left, Y: bottom}, Size: railSizeValue{Width: width, Height: height}}
}

func (island *agentIsland) currentTheme() *palette {
	var owner *app
	if window := island.focused; window != nil && window.active != nil {
		owner = window.active.a
	} else if len(island.tasks) != 0 {
		owner = island.tasks[0].owner
	}
	if owner != nil {
		if theme := cmp.Or(owner.fade.to, owner.pal); theme != nil {
			return theme
		}
	}
	return paletteFor("", false)
}

func islandColor(color ui.Color) objc.ID {
	return islandClass("NSColor").Send(sel("colorWithSRGBRed:green:blue:alpha:"), float64(color.R)/255, float64(color.G)/255, float64(color.B)/255, float64(color.A)/255)
}

func islandSymbol(view objc.ID, symbol string, color ui.Color, frame railRect) {
	image := islandClass("NSImage").Send(sel("imageWithSystemSymbolName:accessibilityDescription:"), islandString(symbol), 0)
	icon := islandClass("NSImageView").Send(sel("imageViewWithImage:"), image)
	icon.Send(sel("setContentTintColor:"), islandColor(color))
	icon.Send(sel("setFrame:"), frame)
	view.Send(sel("addSubview:"), icon)
}

func islandLabel(view objc.ID, text string, color ui.Color, size float64, frame railRect, right bool) objc.ID {
	label := islandClass("NSTextField").Send(sel("labelWithString:"), islandString(text))
	label.Send(sel("setFont:"), islandClass("NSFont").Send(sel("systemFontOfSize:"), size))
	label.Send(sel("setTextColor:"), islandColor(color))
	label.Send(sel("setLineBreakMode:"), 4)
	label.Send(sel("setFrame:"), frame)
	if right {
		label.Send(sel("setAlignment:"), 2)
	}
	view.Send(sel("addSubview:"), label)
	return label
}

func (island *agentIsland) button(view objc.ID, tag int, name string, frame railRect) {
	button := islandClass("NSButton").Send(sel("buttonWithTitle:target:action:"), islandString(""), island.panel, sel("islandClick:"))
	button.Send(sel("setBordered:"), false)
	button.Send(sel("setTag:"), tag)
	button.Send(sel("setAccessibilityLabel:"), islandString(name))
	button.Send(sel("setFrame:"), frame)
	view.Send(sel("addSubview:"), button)
}

func (island *agentIsland) render() {
	if island.expanded || island.hidden {
		island.previewText = ""
	}
	island.refreshNotices(time.Now())
	count := island.rowCount()
	island.clocks = nil
	if count == 0 || island.hidden {
		island.inbox = false
		island.previewUntil = time.Time{}
		island.expanded = false
		if island.panel != 0 {
			island.panel.Send(sel("orderOut:"), 0)
		}
		if count == 0 && island.timer != 0 {
			island.timer.Send(sel("invalidate"))
			island.timer = 0
		}
		return
	}
	if island.panel == 0 && !island.create() {
		return
	}
	if island.timer == 0 {
		island.timer = islandClass("NSTimer").Send(sel("scheduledTimerWithTimeInterval:target:selector:userInfo:repeats:"), 1.0, island.panel, sel("islandTick:"), 0, true)
	}
	island.rememberPosition()
	island.followDisplay()
	island.page = min(island.page, (count-1)/islandPageSize)
	start := island.page * islandPageSize
	summary := island.summary()
	if len(island.tasks) == 0 {
		summary = islandHistoryTitle()
	}
	width, height := 88.0+float64(len([]rune(summary)))*9, 42.0
	if len(island.notices) > 0 {
		width = max(width+62, 218)
	}
	preview := !island.expanded && !island.previewUntil.IsZero()
	if preview {
		width, height = max(width, 380), 106
	}
	if island.expanded {
		width = max(380, width+108)
		if count > islandPageSize {
			width += 56
		}
		height += 56*float64(min(count-start, islandPageSize)) + 8
		if island.inbox {
			height += 32
		}
	}
	island.frame = island.layout(width, height)
	view := islandClass("NSView").Send(sel("alloc")).Send(sel("initWithFrame:"), islandRect(0, 0, width, height))
	defer view.Send(sel("release"))
	view.Send(sel("setWantsLayer:"), true)
	layer := view.Send(sel("layer"))
	layer.Send(sel("setCornerRadius:"), 21.0)
	island.theme = island.currentTheme()
	theme := island.theme
	layer.Send(sel("setBackgroundColor:"), islandColor(theme.chrome).Send(sel("CGColor")))
	layer.Send(sel("setBorderWidth:"), 1.0)
	layer.Send(sel("setBorderColor:"), islandColor(theme.border).Send(sel("CGColor")))
	colors := [...]ui.Color{agentTaskRunning: theme.accent, agentTaskApproval: theme.modifiedFg, agentTaskFailed: theme.dangerFg, agentTaskCompleted: theme.addedFg}
	priority := agentTaskCompleted
	for _, task := range island.tasks {
		if slices.Index(islandOrder, task.state) < slices.Index(islandOrder, priority) {
			priority = task.state
		}
	}
	top := height - 31
	islandSymbol(view, "leaf.fill", theme.accent, islandRect(14, height-31, 20, 20))
	left, right := 40.0, width-36
	chevron := "chevron.down"
	if island.expanded {
		islandLabel(view, "FiveLeaf", theme.text, 14, islandRect(left, top, 70, 20), false)
		left += 70
		right -= 28
		chevron = "chevron.up"
		islandSymbol(view, "xmark", theme.muted, islandRect(width-30, height-28, 14, 14))
		island.button(view, 1, "×", islandRect(width-36, height-42, 36, 42))
	}
	if len(island.tasks) == 0 {
		colors[priority] = theme.text
	}
	end := right
	if len(island.notices) > 0 {
		end -= 60
	}
	islandLabel(view, summary, colors[priority], 13, islandRect(left, top, end-left, 20), false)
	islandSymbol(view, chevron, theme.muted, islandRect(right+4, height-29, 16, 16))
	island.button(view, 0, summary, islandRect(36, height-42, right-8, 42))
	if len(island.notices) > 0 {
		island.noticeHeader(view, end, height)
	}
	if preview {
		island.noticeRow(view, len(island.notices)-1, width, 8)
	}
	if island.expanded {
		if count > islandPageSize {
			page := fmt.Sprintf("%d/%d ›", island.page+1, (count-1)/islandPageSize+1)
			islandLabel(view, page, theme.text, 12, islandRect(end-54, top, 48, 20), true)
			island.button(view, 2, page, islandRect(end-54, height-42, 48, 42))
		}
		for index := start; index < min(count, start+islandPageSize); index++ {
			if island.inbox {
				island.noticeRow(view, count-index-1, width, height-42-56*float64(index-start+1))
				continue
			}
			task := island.tasks[index]
			chat := task.chat
			name := cmp.Or(chat.roleLabel(), chat.provider, "Agent")
			if chat.connected != nil && chat.roleLabel() == "" {
				name = cmp.Or(chat.connected.name, name)
			}
			detail := filepath.Base(task.owner.root) + " · " + agentConversationTitle(chat)
			label, _ := task.state.notification()
			bottom := height - 42 - 56*float64(index-start+1)
			color := colors[task.state]
			icon := [...]string{"", "waveform", "lock", "checkmark.circle", "exclamationmark.triangle"}[task.state]
			islandSymbol(view, icon, color, islandRect(14, bottom+18, 20, 20))
			islandLabel(view, name, theme.text, 14, islandRect(42, bottom+27, width-186, 20), false)
			islandLabel(view, detail, theme.muted, 12, islandRect(42, bottom+7, width-148, 18), false)
			islandLabel(view, label, color, 13, islandRect(width-146, bottom+27, 110, 20), true)
			clock := islandLabel(view, "", theme.muted, 12, islandRect(width-110, bottom+7, 74, 18), true)
			island.clocks = append(island.clocks, clock)
			islandSymbol(view, "chevron.right", theme.muted, islandRect(width-26, bottom+21, 14, 14))
			island.button(view, index+3, name+" "+detail+" "+label, islandRect(0, bottom, width, 56))
		}
		island.updateClocks(time.Now())
		if island.inbox {
			island.noticeFooter(view, width)
		}
	}
	island.panel.Send(sel("setContentView:"), view)
	island.panel.Send(sel("setFrame:display:"), island.frame, true)
	island.frame = objc.Send[railRect](island.panel, sel("frame"))
	island.panel.Send(sel("orderFrontRegardless"))
}

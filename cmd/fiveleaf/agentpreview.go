package main

import (
	"path/filepath"
	"slices"
	"strings"

	"fiveleaf/internal/bg"
	"fiveleaf/locales"
)

type agentEditPreview struct {
	group         *tabGroup
	tabID         int
	turn, paused  uint64
	issued, shown uint64
}

func (a *app) previewChatColumn(chat *agentChat) *column {
	if a.agent != chat || chat.turn == 0 || chat.preview.paused == chat.turn || chat.stopping ||
		a.loadsClosed || a.blurred || a.window.Detached || a.review.ctx == nil ||
		a.rail != nil && (a.rail.active == nil || a.rail.active.a != a) {
		return nil
	}
	col, index := a.chatTab(chat)
	if col == nil || col.active != index || a.col < 0 || a.col >= len(a.cols) || a.cols[a.col] != col {
		return nil
	}
	return col
}

func (h *agentHandler) previewAgentEdits(tool *agentTool) {
	if h.meeting || tool.status != "completed" || len(tool.changes) == 0 || tool.kind != "" && tool.kind != "edit" && tool.kind != "move" {
		return
	}
	chat := h.state()
	if !chat.busy || chat.stopping || tool.turn != chat.turn || tool.sessionID == "" || tool.sessionID != chat.sessionID {
		return
	}
	workspace := h.workspace()
	if !workspace.settings.AgentFilePreview || workspace.previewChatColumn(chat) == nil && chat.preview.group == nil {
		return
	}
	chat.preview.issued++
	serial := chat.preview.issued
	workspaceRoot := h.root
	written := tool.editorWrite
	changes := tool.changes
	bg.Go(func() {
		var files []agentSourceEdit
		for _, change := range changes {
			if change.path == "" || isImage(change.path) || change.existed && change.oldText == change.newText {
				continue
			}
			if !written {
				if !filepath.IsAbs(change.path) && !filepath.IsLocal(change.path) {
					continue
				}
				if filepath.IsLocal(change.path) {
					change.path = filepath.Join(workspaceRoot, change.path)
				}
				path, err := filepath.EvalSymlinks(change.path)
				if err != nil {
					continue
				}
				change.path = path
				if text, err := readAgentFile(workspaceRoot, path); err != nil || text != change.newText || hasLongLine([]byte(text)) {
					continue
				}
			}
			files = append(files, prepareAgentSource(change))
		}
		if len(files) == 0 {
			return
		}
		h.post(func() {
			if h.workspace() != workspace || tool.turn != chat.turn || tool.sessionID != chat.sessionID ||
				tool.status != "completed" || !slices.Equal(changes, tool.changes) {
				return
			}
			workspace.showAgentEdits(chat, files, serial)
		})
	})
}

func (a *app) showAgentEdits(chat *agentChat, files []agentSourceEdit, serial uint64) {
	if !a.settings.AgentFilePreview {
		return
	}
	col := a.previewChatColumn(chat)
	preview := &chat.preview
	var side *column
	if preview.group != nil {
		for _, candidate := range a.cols {
			if slices.ContainsFunc(candidate.tabs, func(tab *colTab) bool { return tab.group == preview.group }) {
				side = candidate
				break
			}
		}
	}
	collect := col != nil
	if side != nil && (side.locked || side == col || side.tab() == nil || side.tab().id != preview.tabID && preview.turn == chat.turn) {
		collect = false
	}
	if collect && side == nil {
		side = a.sideColumn(col)
		if side == nil && (len(a.cols) != 1 || col.body.Bounds(a.review.ctx).W < 4*minColumnW) {
			return
		}
	}
	if collect && side != nil {
		current := side.tab()
		width := side.body.Bounds(a.review.ctx).W
		if width > 0 && width < diffLeast || current != nil && (current.group == nil || !current.group.agent) && (current.ed == nil || current.ed.dirty() || current.ed.locked()) {
			collect = false
		}
	}
	follow := collect && (preview.group == nil || !preview.group.collapsed)
	for _, edit := range files {
		if doc := a.agentDocument(edit.change.path); doc != nil && (doc.dirty() || doc.sync != syncIdle) {
			continue
		}
		if side == nil {
			if !collect {
				return
			}
			side = a.splitColumn(col, true)
		}
		if !collect && preview.group == nil {
			return
		}
		if preview.group == nil {
			name := locales.PrefSectionAgent()
			if chat.connected != nil && strings.TrimSpace(chat.connected.name) != "" {
				name = chat.connected.name
			}
			preview.group = &tabGroup{name: name, agent: true}
		}
		at := len(side.tabs)
		var tab *colTab
		for index, candidate := range side.tabs {
			if candidate.group != preview.group {
				continue
			}
			if candidate.tool.source.change.path == edit.change.path {
				tab, at = candidate, index
				break
			}
			at = index + 1
		}
		if tab == nil {
			if !collect {
				continue
			}
			source := a.newAgentSource(preview.group, edit.change.path)
			tab = &colTab{group: preview.group, tool: &toolView{kind: toolAgentSource, source: source}}
			a.addTab(side, at, tab)
		}
		source := tab.tool.source
		if serial < source.serial {
			continue
		}
		source.serial = serial
		if source.change == edit.change {
			continue
		}
		source.update(edit, follow || side.tab() != tab)
		if follow && serial >= preview.shown {
			side.active = at
			preview.tabID, preview.turn, preview.shown = tab.id, chat.turn, serial
		}
	}
}

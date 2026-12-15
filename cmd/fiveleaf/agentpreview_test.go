package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

func previewChat(t *testing.T) *harness {
	t.Helper()
	hs := agentWorkspaceHarness(t)
	chat := hs.a.agent
	chat.sessionID, chat.turn, chat.busy = "preview", 1, true
	hs.settle()
	return hs
}

func previewEdit(t *testing.T, hs *harness, id, status string, changes ...agentChange) {
	t.Helper()
	var contents []any
	for _, change := range changes {
		diff := map[string]any{"type": "diff", "path": change.path, "newText": change.newText}
		if change.existed {
			diff["oldText"] = change.oldText
		}
		contents = append(contents, diff)
	}
	agentOutputUpdate(t, hs, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "kind": "edit", "status": status, "content": contents})
}

func previewFile(t *testing.T, hs *harness, name, before, after string) agentChange {
	t.Helper()
	path := hs.path(name)
	if err := os.WriteFile(path, []byte(after), 0o644); err != nil {
		t.Fatal(err)
	}
	canonical, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return agentChange{path: canonical, oldText: before, newText: after, existed: before != ""}
}

func TestAgentPreviewFollowsConfirmedChanges(t *testing.T) {
	hs := previewChat(t)
	workspace := hs.a
	chatTab, chatCol := workspace.activeTab(), workspace.column()
	hs.tt.Type("draft text")
	hs.settle()
	hs.key(ui.Shift, ui.KeyLeft)
	selection := workspace.agent.draftState.selection
	first := previewFile(t, hs, "first.go", "", "package first\n")
	second := previewFile(t, hs, "second.go", "package old\n", "package second\n")
	previewEdit(t, hs, "create", "in_progress", first)
	if len(workspace.cols) != 1 {
		t.Fatal("an in-progress proposal opened a tab")
	}
	agentOutputUpdate(t, hs, map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "create", "status": "completed"})
	if len(workspace.cols) != 2 || workspace.activeTab() != chatTab || workspace.fileCol != chatCol {
		t.Fatal("a status-only completion did not open a preview beside the chat")
	}
	side := workspace.cols[1]
	tab := side.tab()
	if tab == nil || tab.tool == nil || tab.tool.source == nil || tab.group == nil || !tab.group.agent || tab.tool.source.change != first {
		t.Fatal("a new file was not shown in a read-only source group")
	}
	initial := tab.tool.source.buf.Version()
	previewEdit(t, hs, "create", "completed", first)
	if tab.tool.source.buf.Version() != initial {
		t.Fatal("repeated notification replaced the preview")
	}
	updated := previewFile(t, hs, "first.go", first.newText, "package first\n\nfunc greeting() string {\n\treturn \"你好\"\n}\n")
	previewEdit(t, hs, "edit", "completed", updated, second)
	if len(workspace.cols) != 2 || len(side.tabs) != 2 || side.tabs[0] != tab || side.tab().group != tab.group || tab.tool.source.change != updated || side.tab().tool.source.change != second {
		t.Fatal("the batch did not reuse the first file and add the second to its group")
	}
	if !hs.tt.Focused(locales.AgentDraft()) || selection[0] == selection[1] || workspace.agent.draftState.selection != selection || workspace.agent.draft != "draft text" {
		t.Fatal("the preview stole focus or changed the draft selection")
	}
	workspace.closeTabs([]*colTab{tab, side.tab()}, nil, nil)
	hs.settle()
	previewEdit(t, hs, "closed", "completed", second)
	if len(workspace.cols) != 1 {
		t.Fatal("a closed preview reopened in the same turn")
	}
	workspace.agent.turn++
	previewEdit(t, hs, "next", "completed", second)
	if len(workspace.cols) != 2 {
		t.Fatal("the next turn did not resume following edits")
	}
}

func TestAgentPreviewReplay(t *testing.T) {
	source := &agentSource{buf: ui.NewTextBuffer("")}
	change := agentChange{oldText: "aXz", newText: "a你好世界z", existed: true}
	source.update(prepareAgentSource(change), true)
	now := time.Now()
	source.frame(now, false)
	buffer, at := source.frame(now.Add(motionMove/2), false)
	if buffer.String() != "a你好z" || at != 3 || source.buf.String() != change.newText {
		t.Fatalf("partial write %q at %d", buffer.String(), at)
	}
	buffer, at = source.frame(now.Add(motionRailFlash), false)
	if buffer != source.buf || at != 5 {
		t.Fatal("replay did not finish")
	}
}

func TestAgentPreviewReadOnlyAndCaret(t *testing.T) {
	hs := previewChat(t)
	workspace := hs.a
	first := previewFile(t, hs, "greeting.go", "package demo\n", "package demo\nvar greeting = \"你好\"\n")
	previewEdit(t, hs, "one", "completed", first)
	if len(workspace.cols) != 2 {
		t.Fatal("no preview")
	}
	side := workspace.cols[1]
	tab := side.tab()
	source := tab.tool.source
	hs.tt.Image()
	origin := source.caret.glide.to
	second := previewFile(t, hs, "greeting.go", first.newText, first.newText+strings.Repeat("\n", 8)+"var other = \"访客\"\n")
	previewEdit(t, hs, "two", "completed", second)
	hs.tt.Image()
	if side.tab() != tab || len(side.tabs) != 1 || source.caret.glide.to.Y <= origin.Y || !source.caret.glide.glide || source.at != source.buf.Snapshot().Len()-1 {
		t.Fatalf("the same file did not track its next edit: %+v -> %+v at %d", origin, source.caret.glide, source.at)
	}
	if workspace.canDetachTab(tab) || tab.canSplit() || workspace.agentDocument(second.path) != nil {
		t.Fatal("the source could escape into a writable tab")
	}
	if err := hs.tt.Click(locales.EditorLabel(workspace.relPath(second.path)) + " · " + locales.TabGroupReadOnly(tab.group.name)); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	hs.tt.Type("must not write")
	hs.key(0, ui.KeyBackspace)
	hs.settle()
	if data, err := os.ReadFile(second.path); err != nil || string(data) != second.newText || source.buf.String() != second.newText || workspace.activeEditor() != nil {
		t.Fatal("typing in the read-only tab changed the preview or file")
	}
	workspace.openAgentPage()
	hs.settle()
	previewEdit(t, hs, "three", "completed", previewFile(t, hs, "else.go", "before", "after"))
	if side.tab() != tab || len(side.tabs) != 1 {
		t.Fatal("manual reading did not pause this turn")
	}
	workspace.agent.turn++
	previewEdit(t, hs, "four", "completed", previewFile(t, hs, "greeting.go", second.newText, second.newText+strings.Repeat("\n", 100)+"// end\n"))
	if source.scroll.Y <= 0 || source.buf.Snapshot().LineAt(source.at) < 100 {
		t.Fatal("an off-screen change was not revealed")
	}
}

func TestAgentPreviewLeavesOtherPanesAlone(t *testing.T) {
	for _, test := range []string{"narrow", "locked", "dirty", "hidden", "background", "detached", "other chat"} {
		t.Run(test, func(t *testing.T) {
			hs := previewChat(t)
			workspace := hs.a
			change := previewFile(t, hs, "changed.go", "before", "after")
			switch test {
			case "narrow":
				sizeChatWorkspace(hs, 390)
			case "locked":
				workspace.splitColumn(workspace.column(), true).locked = true
			case "dirty":
				workspace.settings.AutoSave = false
				workspace.openFileToSide(hs.path("main.go"))
				hs.settle()
				hs.tt.Type("unsaved")
				hs.settle()
				workspace.openAgentPage()
				workspace.agent.turn++
			case "hidden":
				workspace.blurred = true
			case "background":
				workspace.rail = &frame{active: &desktop{a: &app{}}}
				defer func() { workspace.rail = nil }()
			case "detached":
				workspace.window.Detached = true
			case "other chat":
				workspace.newChatPage()
			}
			if test != "background" {
				hs.settle()
			}
			before := len(workspace.cols)
			if test == "background" {
				if workspace.previewChatColumn(workspace.agent) != nil {
					t.Fatal("a background project can follow edits")
				}
				return
			}
			previewEdit(t, hs, "edit", "completed", change)
			if len(workspace.cols) != before || workspace.agent.preview.group != nil {
				t.Fatal("the preview took over a protected pane")
			}
		})
	}
}

func TestAgentPreviewSkipsUnconfirmedEdits(t *testing.T) {
	hs := previewChat(t)
	change := previewFile(t, hs, "real.go", "before", "after")
	proposal := change
	proposal.newText = "proposal"
	previewEdit(t, hs, "proposal", "completed", proposal)
	previewEdit(t, hs, "failed", "failed", change)
	previewEdit(t, hs, "same", "completed", agentChange{path: change.path, existed: true, oldText: "after", newText: "after"})
	outside := filepath.Join(t.TempDir(), "outside.go")
	if err := os.WriteFile(outside, []byte("after"), 0o644); err != nil {
		t.Fatal(err)
	}
	previewEdit(t, hs, "outside", "completed", agentChange{path: outside, newText: "after"})
	hs.a.agent.busy = false
	previewEdit(t, hs, "history", "completed", change)
	if len(hs.a.cols) != 1 {
		t.Fatal("a proposal, failed edit, unchanged file, external path or replay opened a preview")
	}
}

func TestAgentPreviewFoldedGroupCollectsEdits(t *testing.T) {
	hs := previewChat(t)
	workspace := hs.a
	previewEdit(t, hs, "first", "completed", previewFile(t, hs, "one.go", "", "one"))
	side := workspace.cols[1]
	first := side.tab()
	group := first.group
	if err := hs.tt.Click(group.name + " · 1"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	previewEdit(t, hs, "second", "completed", previewFile(t, hs, "two.go", "", "two"))
	if !group.collapsed || side.tab() != first || len(side.tabs) != 2 || side.tabs[1].group != group || !hs.tt.Focused(locales.AgentDraft()) {
		t.Fatal("the collapsed group must collect writes without switching or taking focus")
	}
	if _, visible := hs.tt.Find(locales.CloseName("two.go")); visible {
		t.Fatal("the collapsed group exposed the inactive file")
	}
	workspace.closeTabs([]*colTab{first, side.tabs[1]}, nil, nil)
	hs.settle()
	if workspace.agent.preview.group != nil {
		t.Fatal("the last tab closed but the group survived")
	}
	workspace.agent.turn++
	previewEdit(t, hs, "third", "completed", previewFile(t, hs, "new.go", "", "new"))
	if len(workspace.cols) != 2 || workspace.cols[1].tab().group == group || workspace.cols[1].tab().group.collapsed {
		t.Fatal("the next turn did not get a fresh group")
	}
}

func TestAgentPreviewWriteWithoutFinalStatus(t *testing.T) {
	tool := &agentTool{kind: "edit", editorWrite: true, turn: 1, status: "in_progress", startedAt: time.Now()}
	chat := &agentChat{turn: 1, tools: []*agentTool{tool}}
	chat.finishPendingTask(agentTaskCompleted, "")
	if tool.status != "completed" || tool.finishedAt.IsZero() {
		t.Fatal("a committed editor write kept running after a successful turn")
	}
}

func TestAgentPreviewIsolatesChatsAndLateResults(t *testing.T) {
	hs := previewChat(t)
	workspace := hs.a
	first := workspace.agent
	change := previewFile(t, hs, "shared.go", "original", "first")
	previewEdit(t, hs, "first", "completed", change)
	if len(workspace.cols) != 2 {
		t.Fatal("missing source column")
	}
	side := workspace.cols[1]
	firstTab := side.tab()
	workspace.newChatPage()
	second := workspace.agent
	second.sessionID, second.turn, second.busy = "second", 1, true
	hs.settle()
	updated := previewFile(t, hs, "shared.go", "first", "second")
	previewEdit(t, hs, "second", "completed", updated)
	secondTab := side.tab()
	if len(side.tabs) != 2 || firstTab.group == secondTab.group || firstTab.tool.source.change != change || secondTab.tool.source.change != updated {
		t.Fatal("two chats shared their source group or file contents")
	}
	workspace.showAgentEdits(first, []agentSourceEdit{prepareAgentSource(change)}, 2)
	workspace.showAgentEdits(second, []agentSourceEdit{prepareAgentSource(change)}, 0)
	if workspace.agent != second || side.tab() != secondTab || secondTab.tool.source.buf.String() != "second" {
		t.Fatal("a background chat or late result replaced the current source")
	}
	workspace.activate(side, side.active, true)
	workspace.moveTabBy(-1)
	if col, _ := workspace.locate(secondTab); col != side {
		t.Fatal("a keyboard command moved a read-only file out of its group")
	}
}

func TestAgentPreviewPreservesUserDocument(t *testing.T) {
	hs := previewChat(t)
	workspace := hs.a
	workspace.settings.AutoSave = false
	change := previewFile(t, hs, "unsaved.go", "before", "after")
	workspace.openFile(change.path, true)
	hs.settle()
	editor := workspace.activeEditor()
	hs.tt.Type("unsaved ")
	hs.settle()
	if !editor.dirty() {
		t.Fatal("missing unsaved user change")
	}
	want := editor.buf.String()
	workspace.openAgentPage()
	workspace.agent.turn++
	hs.settle()
	previewEdit(t, hs, "external", "completed", change)
	if len(workspace.cols) != 1 || editor.buf.String() != want || !editor.dirty() {
		t.Fatal("a matching disk report interfered with the user's buffer")
	}
}

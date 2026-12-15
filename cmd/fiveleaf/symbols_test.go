package main

import (
	"os"
	"slices"
	"strings"
	"testing"

	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

func TestOutlineSidebarNavigation(test *testing.T) {
	fixture, doc := editHarness(test, "guide.md", "# Guide\n\n## Setup\n\n### Options\n\n## Deploy\n\n### Options\n")
	fixture.a.showExplorer()
	fixture.settle()
	click := func(label string) {
		test.Helper()
		if err := fixture.tt.Click(label); err != nil {
			test.Fatalf("%s: %v, %v", label, err, fixture.tt.Texts())
		}
		fixture.settle()
	}
	if doc.outline == nil || doc.outline.tree.Rows() != 5 {
		test.Fatalf("missing outline: %v", fixture.tt.Texts())
	}
	click("Deploy › Options")
	if doc.sel[0] != doc.sel[1] || doc.buf.Snapshot().LineAt(doc.sel[0]) != 8 {
		test.Fatalf("outline jumped to %v", doc.sel)
	}
	click(locales.OutlineCollapse())
	if doc.outline.tree.Rows() != 1 {
		test.Fatal("did not collapse headings")
	}
	click(locales.OutlineExpand())
	click(locales.OutlineSearch())
	fixture.tt.Type("Setup")
	fixture.settle()
	fixture.key(0, ui.KeyEnter)
	fixture.settle()
	if doc.buf.Snapshot().LineAt(doc.sel[0]) != 2 {
		test.Fatalf("filter did not navigate: %v %v", doc.sel, fixture.tt.Texts())
	}
	click(locales.FileOutline())
	if !fixture.a.window.OutlineClosed {
		test.Fatal("header did not close outline")
	}
	click(locales.OutlineToggle())
	if fixture.a.window.OutlineClosed {
		test.Fatal("breadcrumb did not restore outline")
	}
	click(locales.OutlineMaximize())
	fixture.a.showExplorer()
	fixture.settle()
	if doc.outline.maximized {
		test.Fatal("show explorer did not restore the file tree")
	}
}

func TestOutlineFollowsSplit(test *testing.T) {
	fixture, guide := editHarness(test, "guide.md", "# Introduction\n\n## Install\n")
	fixture.a.showExplorer()
	fixture.settle()
	left := fixture.a.column()
	fixture.a.splitRight()
	file := fixture.path("client.ts")
	if err := os.WriteFile(file, []byte("export class Client {}"), 0o644); err != nil {
		test.Fatal(err)
	}
	fixture.a.openFile(file, true)
	fixture.settle()
	right := fixture.a.activeEditor()
	if right.outline == nil || right.outline.tree.Rows() != 1 || !fixture.tt.HasText("Client") {
		test.Fatalf("missing code symbols: %q", fixture.tt.Texts())
	}
	fixture.a.activate(left, 0, true)
	fixture.settle()
	if fixture.a.activeEditor() != guide || !fixture.tt.HasText("Install") || guide.outline.tree.Rows() != 2 {
		test.Fatalf("outline did not follow the active editor: %q", fixture.tt.Texts())
	}
}

func TestOutlineMarkdownFormatting(test *testing.T) {
	source := "---\ntitle: metadata\n---\n\n  ## **中文** `go` 🎉 ##\n\n### [下一节](#next)\n"
	fixture, _ := editHarness(test, "guide.md", source)
	items, names := fixture.a.documentSymbols()
	if !slices.Equal(names, []string{"中文 go 🎉", "下一节"}) || items[0].Line != 4 || items[0].Col != 5 || items[1].Line != 6 {
		test.Fatalf("headings with markup: %+v", items)
	}
}

func TestOutlineReadingView(test *testing.T) {
	fixture, doc := editHarness(test, "guide.md", "# First\n\n"+strings.Repeat("Paragraph.\n\n", 80)+"## Last\n\nFinished.\n")
	fixture.a.setPreview(doc, true)
	fixture.a.showExplorer()
	fixture.until("preview", func() bool { return doc.preview != nil && doc.preview.loaded })
	fixture.settle()
	if err := fixture.tt.Click("Last"); err != nil {
		test.Fatal(err)
	}
	fixture.settle()
	if doc.preview == nil || doc.preview.markdown.scroll.Y <= 0 || !fixture.tt.HasText("Finished.") || doc.outline.current != 1 {
		test.Fatalf("outline did not scroll the reading view: %q", fixture.tt.Texts())
	}
	fixture.a.openQuick("@First")
	fixture.settle()
	fixture.key(0, ui.KeyEnter)
	fixture.settle()
	if doc.preview == nil || doc.preview.markdown.scroll.Y > 1 || doc.outline.current != 0 {
		test.Fatal("quick navigation did not keep the reading view at the first heading")
	}
}

func TestOutlineScrollSync(test *testing.T) {
	fixture, source := editHarness(test, "sync.md", markdownSyncDoc())
	fixture.a.showExplorer()
	fixture.a.splitRight()
	fixture.settle()
	reading := fixture.a.activeEditor()
	fixture.a.setPreview(reading, true)
	fixture.until("reading view", func() bool { return reading.preview.loaded })
	fixture.a.openQuick("@Section 60")
	fixture.settle()
	fixture.key(0, ui.KeyEnter)
	for range 6 {
		fixture.settle()
	}
	line := source.symbols.symbols[60].Line
	if source.preview != nil || reading.preview == nil || reading.outline.current != 60 ||
		fixture.a.geometry(source, source.buf.LineCount()).at(source.vscroll.Y-editorPadY) != line {
		test.Fatalf("active section %d, source at %v, expected line %d", reading.outline.current, source.vscroll.Y, line)
	}
}

func TestOutlineDeclarationColumns(test *testing.T) {
	fixture, _ := editHarness(test, "types.go", "type t struct{}\nfunc (value *t) f() {}\n")
	items, _ := fixture.a.documentSymbols()
	if len(items) != 2 || items[0].Col != 5 || items[1].Col != 16 {
		test.Fatalf("declaration columns: %+v", items)
	}
	fixture, _ = editHarness(test, "client.ts", "/*\nclass Example {\n}\n*/\ninterface API {\n  connect();\n}\nclass Client {\n  async connect() {\n    send();\n  }\n}\nconst c = () => 1")
	items, names := fixture.a.documentSymbols()
	if !slices.Equal(names, []string{"API", "connect", "Client", "connect", "c"}) || items[4].Col != 6 {
		test.Fatalf("script declarations: %+v", items)
	}
}

func TestOutlineMarkdownSymbols(test *testing.T) {
	source := "# 说明\n\n## 安装\n\n### 注意事项\n\n## 更新\n\n### 注意事项\n\n回滚指南\n--------\n\n  ### 两格缩进标题\n\n~~~sh\n# 脚本注释\n~~~\n\n## 总结\n"
	fixture, doc := editHarness(test, "guide.md", source)
	_, names := fixture.a.documentSymbols()
	if !slices.Equal(names, []string{"说明", "安装", "注意事项", "更新", "注意事项", "回滚指南", "两格缩进标题", "总结"}) {
		test.Errorf("unexpected headings %q", names)
	}
	fixture.a.openQuick("@注意事项")
	fixture.settle()
	fixture.key(0, ui.KeyDown)
	fixture.key(0, ui.KeyEnter)
	fixture.settle()
	fixture.tt.Type("新")
	fixture.settle()
	if !strings.Contains(doc.buf.String(), "## 更新\n\n### 新注意事项") {
		test.Fatalf("jumping to a heading selected hidden markup: %q", doc.buf.String())
	}
}

func TestOutlineTypeScriptSymbols(test *testing.T) {
	source := "export interface Transport {\n  connect(): Promise<void>\n}\nexport class LocalClient implements Transport {\n  async connect() {\n    return\n  }\n}\nexport class RemoteClient {\n  async connect() {}\n}\nexport const createClient = () => new LocalClient()\nexport function openClient() {\n  return createClient().connect()\n}"
	fixture, _ := editHarness(test, "client.ts", source)
	_, names := fixture.a.documentSymbols()
	if !slices.Equal(names, []string{"Transport", "connect", "LocalClient", "connect", "RemoteClient", "connect", "createClient", "openClient"}) {
		test.Errorf("unexpected symbols %q", names)
	}
}

func TestGoToSymbol(t *testing.T) {
	hs, d := editHarness(t, "a.go", "package a\n\nfunc first() {}\n\ntype second struct{}\n\nfunc (s second) third() {}\n")
	hs.a.openQuick("@thi")
	hs.settle()
	if !hs.tt.HasText("third") {
		t.Fatalf("symbols: %q", hs.tt.Texts())
	}
	hs.key(0, ui.KeyEnter)
	if d.sel != [2]int{66, 71} { // "third" on the line at 50
		t.Fatalf("selection %v", d.sel)
	}
}

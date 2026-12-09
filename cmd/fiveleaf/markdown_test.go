package main

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"fiveleaf/internal/highlight"
	"fiveleaf/internal/settings"
	"fiveleaf/locales"
	east "github.com/yuin/goldmark/extension/ast"
)

const markdownFixture = `---
title: hidden front matter
---
# Markdown preview

[![CI](https://example.com/ci.svg)](https://example.com) [![npm](https://example.com/npm.svg)](https://example.org)
<!-- hidden block
comment -->
Inline <!-- hidden inline -->comment<br>hard break.<br/>Again<br />Done.
![SVG logo](logo.svg)

A paragraph with **bold**, *italic*, ***both***, ~~deleted~~, ` + "`inline code`" + ` and [a link](https://example.com). Visit https://example.com.
Soft
break and a hard  
break. <em>HTML is styled</em>

中文段落含 **中文粗体**、*中文斜体*、~~中文删除线~~、` + "`行内代码`" + `，以及 ~~[删除链接](https://example.com)~~。

## Lists and quotes

- Compact bullet
  - Nested compact bullet
    1. Nested compact number
- Next compact item

  Continuation paragraph.

  ~~~go
  println("continuation code")
  ~~~

1. One
2. Two
3. Three
4. Four
5. Five
6. Six
7. Seven
8. Eight
9. Nine
10. Ten
11. Eleven

1. Loose first item

2. Loose second item

- [x] Finished
- [ ] Pending
  - Nested bullet
    1. Nested number

> A quoted paragraph.
> > A nested quote.

` + "```go\npackage main\n\nfunc main() { println(\"Hello\") }\n```" + `

` + "```\nplain code\n```" + `

| Left | Center | Right |
| :--- | :---: | ---: |
| one | **two** | three |

---

![Local art](art.png)
![Remote alt](https://example.com/image.png)
![Missing alt](missing.png)

### Heading three
#### Heading four
##### Heading five
###### Heading six

<div>HTML block is shown as its text.</div>
`

func TestMarkdownBlocks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "docs", "readme.md")
	blocks := parseMarkdown([]byte(markdownFixture), path, "", nil)
	kinds := map[markdownKind]int{}
	levels := map[int]bool{}
	var bold, italic, both, strike, code, link, nested, task, quote, language, table, image, raw bool
	for _, b := range blocks {
		kinds[b.kind]++
		if b.kind == markdownHeading {
			levels[b.level] = true
		}
		nested = nested || b.indent >= 3
		quote = quote || b.quote == 2
		language = language || b.language == "go"
		if b.kind == markdownTableHeader {
			table = len(b.aligns) == 3 && b.aligns[0] == east.AlignLeft && b.aligns[1] == east.AlignCenter && b.aligns[2] == east.AlignRight && b.cells[0][0].bold
		}
		for _, r := range b.runs {
			bold = bold || r.bold
			italic = italic || r.italic
			both = both || (r.bold && r.italic)
			strike = strike || r.strike
			code = code || r.code
			link = link || r.link == "https://example.com"
			task = task || b.marker == "☑" || strings.Contains(r.text, "☑")
			raw = raw || r.raw
			image = image || (r.image == "art.png" && markdownPath("", path, r.image) == filepath.Join(filepath.Dir(path), "art.png"))
		}
	}
	if len(levels) != 6 || !bold || !italic || !both || !strike || !code || !link || !nested || !task || !quote || !language || !table || !image || !raw || kinds[markdownRule] != 1 {
		t.Fatalf("conversion: levels %v, styles %v %v %v %v %v, link %v nested %v task %v quote %v language %v table %v image %v raw %v kinds %v", levels, bold, italic, both, strike, code, link, nested, task, quote, language, table, image, raw, kinds)
	}
	for _, ending := range []string{"---", "..."} {
		bs := parseMarkdown([]byte("---\ntitle: hidden\n"+ending+"\nVisible <!-- hidden\ncomment -->text<br>next<br/>last<br />end"), path, "", nil)
		if len(bs) != 1 || markdownRunsText(bs[0].runs) != "Visible text\nnext\nlast\nend" {
			t.Fatalf("front matter/comments/br: %+v", bs)
		}
	}
	if bs := parseMarkdown([]byte("---\nIntro text.\n\n---\nAfter"), path, "", nil); len(bs) != 4 {
		t.Fatalf("rules taken for front matter: %+v", bs)
	}
	badges := parseMarkdown([]byte("[![CI](https://example.com/ci)](https://example.com) [![npm](missing)](https://example.org)"), path, "", nil)
	if len(badges) != 1 || badges[0].kind != markdownParagraph || badges[0].runs[0].link == "" || !badges[0].runs[0].raw {
		t.Fatal("badges not inline muted links")
	}
	bs := parseMarkdown([]byte("99. first\n\n    continuation\n\n    ~~~\n    code\n    ~~~\n\n    > quote\n\n    - nested\n\n100. second\n\n- literal ☑ text\n- [x] task"), path, "", nil)
	if bs[0].markerWidth < 2.5 || bs[0].marker != "99." {
		t.Fatalf("ordered width: %+v", bs)
	}
	for _, b := range bs[1:5] {
		if b.offset != bs[0].markerWidth+0.5 {
			t.Fatalf("continuation indent: %+v", bs)
		}
	}
	if bs[len(bs)-2].marker != "•" || bs[len(bs)-1].marker != "☑" {
		t.Fatal("task checkbox detection")
	}
	if markdownPath("", path, "https://example.com/a.png") != "" || markdownPath("", path, "//example.com/a.png") != "" || markdownPath("", path, "/tmp/a%20b.png") != filepath.FromSlash("/tmp/a b.png") {
		t.Fatal("destination resolution")
	}
	// A leading slash is of the root on Windows too, and a whole path of
	// a disk is that path.
	if got := markdownPath(filepath.FromSlash("/r"), path, "/docs/a.png"); got != filepath.FromSlash("/r/docs/a.png") {
		t.Errorf("root-relative destination: %q", got)
	}
	if runtime.GOOS == "windows" {
		for _, dest := range []string{`C:\x\a.png`, "C:/x/a.png"} {
			if got := markdownPath("", path, dest); got != `C:\x\a.png` {
				t.Errorf("markdownPath(%q) = %q", dest, got)
			}
		}
	}
}

func TestMarkdownLinkifyAfterPunctuation(t *testing.T) {
	for _, c := range []struct{ source, want string }{
		{"- 反思：https://x.com/a/status/1", "反思：[https://x.com/a/status/1]"},
		{"a:https://x.com/b", "a:[https://x.com/b]"},
		{"见https://x.com/c 。", "见[https://x.com/c] 。"},
		{"1https://x.com/d", "1[https://x.com/d]"},
		{"a：https://x.com/a_b_c，后", "a：[https://x.com/a_b_c]，后"},
		{"a（https://x.com/e）and (https://x.com/(f))", "a（[https://x.com/e]）and ([https://x.com/(f)])"},
		{"a：https://x.com/g?x=1&amp; done.", "a：[https://x.com/g?x=1]& done."},
		{"a：https://x.com/h. b：https://x.com/i", "a：[https://x.com/h]. b：[https://x.com/i]"},
		{"foohttps://x.com/j", "foohttps://x.com/j"},
		{"a：www.example.com", "a：www.example.com"},
		{"`a：https://x.com/k`", "a：https://x.com/k"},
		{"[a：https://x.com/l](https://y.com)", "[a：https://x.com/l](https://y.com)"},
	} {
		var got strings.Builder
		for _, r := range parseMarkdown([]byte(c.source), "", "", nil)[0].runs {
			if r.link != "" && r.link == r.text {
				got.WriteString("[" + r.text + "]")
			} else if r.link != "" {
				got.WriteString("[" + r.text + "](" + r.link + ")")
			} else {
				got.WriteString(r.text)
			}
		}
		if got.String() != c.want {
			t.Errorf("%q: got %q, want %q", c.source, got.String(), c.want)
		}
	}
}

func TestMarkdownCJKEmphasis(t *testing.T) {
	for _, c := range []struct{ source, want string }{
		{`**京东/淘宝上的港版"准新机"**标着"仅海外 eSIM"`, `[b:京东/淘宝上的港版"准新机"]标着"仅海外 eSIM"`},
		{"**「准新机」**标着", "[b:「准新机」]标着"},
		{`中文**"引号"**中文`, `中文[b:"引号"]中文`},
		{"*（斜体）*后", "[i:（斜体）]后"},
		{"价格**很高**，除非", "价格[b:很高]，除非"},
		{"**同步调用。**qodercli", "[b:同步调用。]qodercli"},
		{"**一句话：没做 Tasks。**opencode", "[b:一句话：没做 Tasks。]opencode"},
		{"abc**「准新机」**", "abc[b:「准新机」]"},
		{`~~"旧价"~~现价`, `[s:"旧价"]现价`},
		{`a**"b"**c`, `a**"b"**c`},
		{"snake_case_word", "snake_case_word"},
		{"**bold** and ~~gone~~", "[b:bold] and [s:gone]"},
		{"a ~~~b~~~ c", "a ~~~b~~~ c"},
		{"these ==very important words==.", "these [m:very important words]."},
		{"a == b and c = d", "a == b and c = d"},
		{"a ===b=== c", "a ===b=== c"},
		{"重要的==内容==吧", "重要的[m:内容]吧"},
		{"==「重点」==后", "[m:「重点」]后"},
		{"**==both==**", "[b:both]"},
		{"<mark>marked</mark> text", "[m:marked] text"},
	} {
		var got strings.Builder
		for _, r := range parseMarkdown([]byte(c.source), "", "", nil)[0].runs {
			switch {
			case r.bold:
				got.WriteString("[b:" + r.text + "]")
			case r.italic:
				got.WriteString("[i:" + r.text + "]")
			case r.strike:
				got.WriteString("[s:" + r.text + "]")
			case r.mark:
				got.WriteString("[m:" + r.text + "]")
			default:
				got.WriteString(r.text)
			}
		}
		if got.String() != c.want {
			t.Errorf("%q: got %q, want %q", c.source, got.String(), c.want)
		}
	}
}

func TestMarkdownFootnotes(t *testing.T) {
	source := "## 数据[^11]\n\nA[^1] b[^1] c[^note].\n\n## 参考链接\n\n" +
		"[^1]: 第 4 次尝试 https://x.com/a/status/1\n[^note]: 锁定：https://x.com/a/status/2\n[^11]: Eleven.\n[^unused]: Never referenced.\n\n" +
		"After.\n"
	blocks := parseMarkdown([]byte(source), "", "", nil)
	text := func(b markdownBlock) string {
		var s strings.Builder
		for _, r := range b.runs {
			if r.link != "" {
				s.WriteString("[" + r.text + "](" + r.link + ")")
			} else {
				s.WriteString(r.text)
			}
		}
		return s.String()
	}
	var got []string
	for _, b := range blocks {
		got = append(got, fmt.Sprintf("%d %s %v %v %s", b.kind, b.marker, b.footnote, b.anchors, text(b)))
	}
	want := []string{
		"1  false [user-content-fnref-1] 数据[¹](#user-content-fn-1)",
		"0  false [user-content-fnref-2 user-content-fnref-2-2 user-content-fnref-3] A[²](#user-content-fn-2) b[²](#user-content-fn-2) c[³](#user-content-fn-3).",
		"1  false [] 参考链接",
		"0  false [] After.",
		"2  false [] ",
		"0 1. true [user-content-fn-1] Eleven.[ ↩](#user-content-fnref-1)",
		"0 2. true [user-content-fn-2] 第 4 次尝试 [https://x.com/a/status/1](https://x.com/a/status/1)[ ↩](#user-content-fnref-2)[ ↩²](#user-content-fnref-2-2)",
		"0 3. true [user-content-fn-3] 锁定：[https://x.com/a/status/2](https://x.com/a/status/2)[ ↩](#user-content-fnref-3)",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("blocks\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestMarkdownFootnoteLinks(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	var body strings.Builder
	body.WriteString("The start[^1].\n\n")
	for i := range 80 {
		body.WriteString("Paragraph " + strconv.Itoa(i) + ".\n\n")
	}
	body.WriteString("[^1]: The note.\n")
	os.WriteFile(hs.path("notes.md"), []byte(body.String()), 0o644)
	a.openFile(hs.path("notes.md"), true)
	d := a.activeEditor()
	a.setPreview(d, true)
	hs.until("preview", func() bool { return d.preview != nil && d.preview.loaded })
	hs.settle()
	if hs.tt.HasText("The note.") {
		t.Fatal("the note shows already")
	}
	if err := hs.tt.Click("Open link #user-content-fn-1"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if !hs.tt.HasText("The note.") || hs.tt.HasText("Paragraph 0.") {
		t.Fatal("the reference did not scroll to its note")
	}
	if err := hs.tt.Click("Open link #user-content-fnref-1"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if !hs.tt.HasText("Paragraph 0.") {
		t.Fatal("the back link did not scroll to the reference")
	}
}

// markdownMdx drops an .mdx file's top-level ESM blocks, keeping its
// line count and ends, and leaves code fences and mid-paragraph text
// alone.
func TestMarkdownMdx(t *testing.T) {
	for _, c := range []struct {
		name string
		in   string
		want string
	}{
		{"import", "import a from 'a'\n\n# T\n", "\n\n# T\n"},
		{"multiline import", "import {\n  A,\n  B\n} from 'x'\n\n# T\n", "\n\n\n\n\n# T\n"},
		{"multiline export object", "export default {\n  a: 1\n}\n\nText.\n", "\n\n\n\nText.\n"},
		{"blocks split by a blank", "import a\n\nexport b\n\n# T\n", "\n\n\n\n# T\n"},
		{"runs until a blank", "import a\n# T\n", "\n\n"},
		{"paragraph continuation", "Text.\nexport const x = 1\nimport y\n\n# T\n", "Text.\nexport const x = 1\nimport y\n\n# T\n"},
		{"first line blank", "\nimport x\n", "\n\n"},
		{"a blank separator keeps its blanks", "import a\n   \n# T\n", "\n   \n# T\n"},
		{"last line without a newline", "import a\nexport b", "\n"},
		{"only line without a newline", "export x", ""},
		{"crlf ends", "import a\r\nexport b\r\n\r\n# T\r\n", "\r\n\r\n\r\n# T\r\n"},
		{"backtick fence", "```\nimport x\n```\n\nimport y\n", "```\nimport x\n```\n\n\n"},
		{"tilde fence", "~~~\nexport z\n~~~\n\nexport w\n", "~~~\nexport z\n~~~\n\n\n"},
		{"four hold three", "````\n```\nimport x\n```\n````\n\nimport y\n", "````\n```\nimport x\n```\n````\n\n\n"},
		{"nested", "````md\n```js\n\nimport x from 'y'\n```\n\nimport z from 'w'\n````\n\nimport end\n", "````md\n```js\n\nimport x from 'y'\n```\n\nimport z from 'w'\n````\n\n\n"},
		{"info close invalid", "```js\n```oops\n\nimport x\n", "```js\n```oops\n\nimport x\n"},
		{"wrong char close invalid", "```\n~~~\n\nexport x\n", "```\n~~~\n\nexport x\n"},
		{"overindented close invalid", "```\n    ```\n\nimport x\n", "```\n    ```\n\nimport x\n"},
		{"tab-indented close invalid", "```\n\t```\n\nimport x\n", "```\n\t```\n\nimport x\n"},
		{"info never closes", "```\nimport x\n``` js\nimport y\n", "```\nimport x\n``` js\nimport y\n"},
		{"the other mark stays open", "```\nx\n~~~\nimport y\n", "```\nx\n~~~\nimport y\n"},
		{"a longer close closes", "```\nx\n````\n\nimport y\n", "```\nx\n````\n\n\n"},
		{"indented is code", "    import x\n\texport y\n\n    ```\n    import z\n    ```\n", "    import x\n\texport y\n\n    ```\n    import z\n    ```\n"},
		{"fences in ESM mean nothing", "import a\n```\ncode\n```\nconst y = 1\n\n# T\n", "\n\n\n\n\n\n# T\n"},
		{"spaces may indent", "   import x\n", "\n"},
		{"backtick info holds no backtick", "``` `x`\nimport y\n\n```\n", "``` `x`\nimport y\n\n```\n"},
		{"tilde info may hold one", "~~~ `x`\nimport y\n~~~\n", "~~~ `x`\nimport y\n~~~\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := markdownMdx([]byte(c.in))
			if string(got) != c.want {
				t.Errorf("markdownMdx(%q)\n= %q\nwant %q", c.in, got, c.want)
			}
			if n, m := strings.Count(string(got), "\n"), strings.Count(c.in, "\n"); n != m {
				t.Errorf("newlines %d, want the source's %d", n, m)
			}
		})
	}
}

// An .mdx file's parse drops its ESM blocks but keeps the lines they
// stood on, a heading keeping its source line; the same text in a .md
// file parses as it is.
func TestMarkdownMdxParse(t *testing.T) {
	src := "import {\n  Chart\n} from './x'\nexport const y = 1\n\n# Title\n\nSome text.\n"
	path := filepath.Join(t.TempDir(), "page")
	blocks := parseMarkdown([]byte(src), path+".mdx", "", nil)
	var title *markdownBlock
	for i := range blocks {
		for _, r := range blocks[i].runs {
			if strings.Contains(r.text, "import") || strings.Contains(r.text, "export") ||
				strings.Contains(r.text, "Chart") || strings.Contains(r.text, "./x") {
				t.Fatalf("ESM text shows: %+v", blocks[i])
			}
		}
		if blocks[i].kind == markdownHeading {
			title = &blocks[i]
		}
	}
	if title == nil || title.line != 5 || markdownRunsText(title.runs) != "Title" {
		t.Fatalf("the heading after the ESM: %+v", title)
	}
	found := false
	for _, b := range parseMarkdown([]byte(src), path+".md", "", nil) {
		for _, r := range b.runs {
			found = found || strings.Contains(r.text, "import")
		}
	}
	if !found {
		t.Fatal("a .md file lost its import text")
	}
}

func TestMarkdownModes(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	a.openFile(hs.path("README.md"), true)
	hs.settle()
	d := a.activeEditor()
	showPreview := a.withKey(locales.ShowPreview(), "view.toggleLivePreview")
	showSource := a.withKey(locales.ShowSource(), "view.toggleLivePreview")
	if d.preview != nil || d.live || hs.tt.HasText(showSource) || !hs.tt.HasText(locales.PreviewWord()) {
		t.Fatal("the source editor should offer one button to show the preview")
	}
	before := hs.detailBounds(showPreview)
	if err := hs.tt.Click(showPreview); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if !a.livePreview(d) || hs.tt.HasText(showPreview) || !hs.tt.HasText(locales.MarkdownModeSource()) {
		t.Fatal("the live editor should offer one button to show the source")
	}
	if after := hs.detailBounds(showSource); before != after {
		t.Fatalf("the Markdown switch moved: %+v to %+v", before, after)
	}
	if err := hs.tt.Click(showSource); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if d.preview != nil || d.live {
		t.Fatal("the Source button did not show the source")
	}
	a.run("view.togglePreview")
	hs.settle()
	if !a.livePreview(d) || !hs.tt.Focused(locales.EditorLabel(d.name())) {
		t.Fatal("Toggle Preview did not return the keyboard to the editable preview")
	}
	a.run("view.toggleLivePreview")
	hs.settle()
	if d.preview != nil || d.live {
		t.Fatal("Toggle Live Preview did not return to source")
	}
	path := hs.path("notes.MARKDOWN")
	os.WriteFile(path, []byte("# Notes\n"), 0o644)
	a.openFile(path, true)
	if !isMarkdown(a.activeEditor().document) {
		t.Fatal("the long extension is not Markdown")
	}
}

func TestMarkdownLiveOnOpen(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	a.settings.MarkdownMode = settings.Default().MarkdownMode
	a.openFile(hs.path("README.md"), true)
	if !a.window.Columns[a.col].Tabs[a.column().active].Live {
		t.Fatal("opening a fresh preview saved it as source before the file loaded")
	}
	hs.settle()
	if d := a.activeEditor(); d == nil || !a.livePreview(d) {
		t.Fatal("Markdown did not open as Live Preview")
	}
	a.run("view.toggleLivePreview")
	hs.settle()
	if a.activeEditor().live {
		t.Fatal("source toggle failed")
	}
	// .mdx opens the same way.
	path := hs.path("page.mdx")
	os.WriteFile(path, []byte("import { Chart } from './x'\n\n# Page\n\n<Chart />\n\nText {expr}.\n"), 0o644)
	a.openFile(path, true)
	hs.settle()
	if !a.livePreview(a.activeEditor()) {
		t.Fatal("MDX did not open as Live Preview")
	}
	// The setting off opens the text.
	a.settings.MarkdownMode = ""
	path = hs.path("plain.md")
	os.WriteFile(path, []byte("# Plain\n"), 0o644)
	a.openFile(path, true)
	hs.settle()
	if a.activeEditor().live {
		t.Fatal("source setting opened Live Preview")
	}
}

func TestNewMarkdownFileUsesOpenMode(t *testing.T) {
	for _, mode := range []string{"live", ""} {
		hs := newHarness(t, false)
		a := hs.a
		a.settings.MarkdownMode = mode
		a.newFile()
		hs.settle()
		ed := a.activeEditor()
		hs.tt.Type("# 新文档")
		hs.settle()
		hs.h.saveTo = hs.path("new.md")
		a.saveDoc(ed.document, nil)
		hs.settle()
		if ed.path != hs.h.saveTo || a.livePreview(ed) != (mode == "live") {
			t.Fatalf("saving a new Markdown document with preference %q left %q, live=%v", mode, ed.path, ed.live)
		}
		a.toggleLivePreview()
		a.saveDocAs(ed.document, hs.path("copy.markdown"))
		hs.settle()
		if a.livePreview(ed) == (mode == "live") {
			t.Fatalf("Save As reset the tab's choice to %q", mode)
		}
		for _, name := range []string{"plain.txt", "renamed.md"} {
			from, to := ed.path, hs.path(name)
			if err := os.Rename(from, to); err != nil {
				t.Fatal(err)
			}
			a.renamed(from, to)
			if want := name == "renamed.md" && mode == "live"; a.livePreview(ed) != want {
				t.Fatalf("rename to %q left live=%v, want %v", name, ed.live, want)
			}
		}
	}
}

func TestMarkdownReopenKeepsLive(t *testing.T) {
	hs := newHarness(t, false)
	a := hs.a
	a.openFile(hs.path("README.md"), true)
	hs.settle()
	a.setMarkdownMode("live")
	a.run("file.close")
	a.run("file.reopenClosed")
	if !a.window.Columns[a.col].Tabs[a.column().active].Live {
		t.Fatal("reopening saved the preview as source before the file loaded")
	}
	hs.settle()
	if ed := a.activeEditor(); ed == nil || !a.livePreview(ed) {
		t.Fatal("reopening a closed preview used the default Source preference")
	}
}

func TestMarkdownRestoreChoiceWhileLoading(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		hs := newHarness(t, false)
		a := hs.a
		path := hs.path("README.md")
		a.openFile(path, true)
		hs.settle()
		ed := a.activeEditor()
		saved := settings.Tab{File: path, Sel: [2]int{1, 3}, ScrollY: 24, Live: !legacy, Preview: legacy}
		ed.sync = syncLoading
		a.restoreTab(a.activeTab(), saved)
		if !a.livePreview(ed) {
			t.Fatal("the saved preview was not restored before the file loaded")
		}
		a.toggleLivePreview()
		stored := a.window.Columns[a.col].Tabs[a.column().active]
		if stored.Live || stored.Preview || stored.Sel != saved.Sel || stored.ScrollY != saved.ScrollY {
			t.Fatalf("a pending load overwrote the current mode or lost the saved position: %+v", stored)
		}
		ed.sync, ed.restoreTab = syncIdle, nil
		a.restoreEditor(ed, saved)
		if ed.live {
			t.Fatal("finishing the read discarded the switch to source")
		}
	}
}

func TestSavePreviewAsMarkdown(t *testing.T) {
	for _, mode := range []string{"live", ""} {
		hs, first := editHarness(t, "image.svg", testSVG)
		a := hs.a
		a.settings.MarkdownMode = mode
		a.setPreview(first, true)
		a.run("view.splitRight")
		hs.settle()
		second := a.activeEditor()
		a.setPreview(second, true)
		if first == second || first.preview == nil || second.preview == nil {
			t.Fatal("two SVG previews were not opened")
		}
		a.saveDocAs(second.document, hs.path("image.md"))
		hs.settle()
		for _, ed := range []*editor{first, second} {
			if ed.preview != nil || a.livePreview(ed) != (mode == "live") {
				t.Fatalf("Save As left an SVG viewer or lost the Markdown preference %q", mode)
			}
		}
		a.toggleLivePreview()
		if a.livePreview(second) == (mode == "live") || a.livePreview(first) != (mode == "live") {
			t.Fatal("switching the converted tab did not change exactly one Markdown editor")
		}
	}
}

// A Markdown tab left showing its source restores and reopens as its
// source, the markdownMode setting saying Live Preview notwithstanding.
func TestMarkdownLiveKeepsSource(t *testing.T) {
	hs := newHarness(t, false)
	a := hs.a
	a.settings.MarkdownMode = "live"
	a.openFile(hs.path("README.md"), true)
	hs.settle()
	if !a.activeEditor().live {
		t.Fatal("Live Preview did not open")
	}
	a.run("view.toggleLivePreview")
	hs.settle()
	if a.activeEditor().live {
		t.Fatal("toggle to source failed")
	}
	a.rememberTabs()
	if a.window.Columns[0].Tabs[0].Live {
		t.Fatal("source tab was saved as Live Preview")
	}

	b := newApp(&fakeHost{folder: hs.root}, a.settings, a.window)
	t.Cleanup(b.shutdown)
	hs = &harness{t: t, a: b, root: hs.root, tt: ui.NewTester(b.view, 1200, 760)}
	a = b
	hs.until("the tab restored", func() bool {
		return len(a.cols) > 0 && a.cols[0].tab() != nil && a.cols[0].tab().ed != nil
	})
	if a.cols[0].tab().ed.live {
		t.Fatal("restore showed a tab left as source in Live Preview")
	}
	a.run("file.close")
	a.run("file.reopenClosed")
	hs.settle()
	if a.activeEditor() == nil || a.activeEditor().live {
		t.Fatal("reopen showed a tab closed as source in Live Preview")
	}
}

func TestMarkdownOpensForText(t *testing.T) {
	const source = "# Title\n\nTarget needle here.\n\nTail\n"
	for _, existing := range []bool{false, true} {
		for _, action := range []string{"line", "search", "transient search", "select match", "go to line"} {
			if !existing && (action == "select match" || action == "go to line") {
				continue
			}
			t.Run(fmt.Sprintf("existing=%v/%s", existing, action), func(t *testing.T) {
				hs := newHarness(t, true)
				a := hs.a
				a.settings.MarkdownMode = "live"
				path := hs.path("target.md")
				if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
					t.Fatal(err)
				}
				if existing {
					a.openFile(path, true)
					hs.settle()
					if d := a.activeEditor(); d == nil || !a.livePreview(d) {
						t.Fatal("the existing target did not open as Live Preview")
					}
				}
				m := searchMatch{line: 2, col: 7, text: "needle"}
				start, end := strings.Index(source, "needle"), strings.Index(source, "needle")+len("needle")
				switch action {
				case "line":
					a.openFileAt(path, 2, true)
					start, end = strings.Index(source, "Target"), strings.Index(source, "Target")
				case "search":
					a.openMatch(&searchFile{path: path}, m, true)
				case "transient search":
					a.openMatch(&searchFile{path: path}, m, false)
				case "select match":
					a.selectMatch(path, m)
				case "go to line":
					a.goToLine(3, 8)
					end = start
				}
				hs.settle()
				d := a.activeEditor()
				if d == nil || d.path != path || d.live {
					t.Fatal("target did not open as source text")
				}
				if d.sel != [2]int{start, end} || d.caret != end {
					t.Fatalf("selection %v caret %d, want [%d %d]", d.sel, d.caret, start, end)
				}
				if action == "transient search" && !existing && !a.activeTab().transient {
					t.Fatal("search preview was kept as a permanent tab")
				}
				a.openFile(hs.path("README.md"), true)
				if d := a.activeEditor(); d == nil || !a.livePreview(d) {
					t.Fatal("positioned open disabled Live Preview for subsequent ordinary opens")
				}
			})
		}
	}
}

func TestMarkdownReopenKeepsExistingMode(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	a.settings.MarkdownMode = "live"
	path := hs.path("README.md")
	a.openFile(path, true)
	hs.settle()
	a.run("file.close")
	a.openFile(path, true)
	hs.settle()
	d := a.activeEditor()
	n := len(a.column().tabs)
	a.run("file.reopenClosed")
	hs.settle()
	if a.activeEditor() != d || !d.live || len(a.column().tabs) != n {
		t.Fatal("reopening an existing tab changed its mode or duplicated it")
	}
}

func TestMarkdownPreviewRestoresPlace(t *testing.T) {
	for _, previewOnOpen := range []bool{false, true} {
		for _, reopen := range []bool{false, true} {
			t.Run(fmt.Sprintf("previewOnOpen=%v/reopen=%v", previewOnOpen, reopen), func(t *testing.T) {
				hs := newHarness(t, false)
				a := hs.a
				a.settings.MarkdownMode = ""
				path := hs.path("sync.md")
				if err := os.WriteFile(path, []byte(markdownSyncDoc()), 0o644); err != nil {
					t.Fatal(err)
				}
				a.openFileAt(path, 240, true)
				hs.settle()
				d := a.activeEditor()
				d.vscroll.Y = editorPadY + 240*a.font.lineH
				hs.settle()
				wantLine := a.geometry(d, d.buf.Snapshot().LineCount()).at(d.vscroll.Y - editorPadY)
				if reopen {
					a.run("file.close")
					a.run("file.reopenClosed")
				} else {
					a.rememberTabs()
					b := newApp(&fakeHost{folder: hs.root}, a.settings, a.window)
					t.Cleanup(b.shutdown)
					hs = &harness{t: t, a: b, root: hs.root, tt: ui.NewTester(b.view, 1200, 760)}
					a = b
				}
				hs.until("restored document", func() bool {
					d = a.activeEditor()
					return d != nil
				})
				hs.settle()
				got := a.geometry(d, d.buf.Snapshot().LineCount()).at(d.vscroll.Y - editorPadY)
				if got < wantLine-4 || got > wantLine+4 {
					t.Fatalf("restored at line %d, want %d", got, wantLine)
				}
			})
		}
	}
}

func TestMarkdownLiveSplitAndScroll(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	os.WriteFile(hs.path("README.md"), []byte(strings.Repeat("A paragraph.\n\n", 3000)), 0o644)
	a.openFile(hs.path("README.md"), true)
	a.run("view.splitRight")
	source := a.cols[0].tab().ed
	d := a.activeEditor()
	side := a.cols[1].tab().ed
	a.setPreview(side, true)
	hs.until("preview", func() bool { return side.preview != nil && side.preview.loaded })
	a.activate(a.cols[0], 0, true)
	hs.settle()
	if a.activeEditor() != source {
		t.Fatalf("the keyboard is in %p, not the text %p", a.activeEditor(), source)
	}
	m := side.preview.markdown
	if side.document != source.document {
		t.Fatal("split did not share the document")
	}
	// The preview follows the text as it is scrolled: its first rows are
	// what the text at the top says.
	textTop := func() int {
		return a.geometry(source, source.buf.Snapshot().LineCount()).at(source.vscroll.Y - editorPadY)
	}
	hs.settle()
	v := side.preview
	if source.document != side.document || d != side || d.preview == nil {
		t.Fatal("split did not keep separate views of the same document")
	}
	// The preview follows the text, which the edit above leaves where it
	// is, with its caret.
	at := 100 * len("A paragraph.\n\n")
	hs.place(source, at, at)
	source.vscroll.Focus()
	hs.settle()
	source.vscroll.Y = editorPadY + 200*a.font.lineH
	hs.settle()
	hs.settle()
	before := textTop()
	textY := source.vscroll.Y
	if before < 90 || m.scroll.Y <= 0 {
		t.Fatalf("scroll position %d, %v", before, m.scroll.Y)
	}
	source.edit(source.sel, textEdit{0, len("A paragraph."), "Updated paragraph."})
	hs.until("updated preview", func() bool {
		return v.version == source.buf.Version() && markdownRunsText(v.markdown.blocks[0].runs) == "Updated paragraph."
	})
	hs.settle()
	// Where the text is, the preview shows, the same as before the edit.
	source.vscroll.Y = textY
	hs.settle()
	hs.settle()
	if after := textTop(); after != before {
		t.Fatalf("scroll moved from %d to %d, the text at %v", before, after, source.vscroll.Y)
	}
	// A newer edit wins even if an older parse has already started.
	source.edit(source.sel, textEdit{0, len("Updated paragraph."), "Newest paragraph."})
	hs.until("newest preview", func() bool {
		return v.version == source.buf.Version() && markdownRunsText(v.markdown.blocks[0].runs) == "Newest paragraph."
	})
	if side.preview == nil {
		t.Fatal("editing source changed its preview state")
	}
}

func TestMarkdownPreviewRestoreAndReopenDoesNotShowMarkdownRendered(t *testing.T) {
	hs := newHarness(t, false)
	a := hs.a
	a.openFile(hs.path("README.md"), true)
	a.run("view.splitRight")
	d := a.activeEditor()
	a.setPreview(d, true)
	hs.until("preview", func() bool { return d.preview != nil && d.preview.loaded })
	a.rememberTabs()
	if a.window.Columns[0].Tabs[0].Preview || a.window.Columns[1].Tabs[0].Preview {
		t.Fatal("Markdown was saved as a rendered preview")
	}
	b := newApp(&fakeHost{folder: hs.root}, a.settings, a.window)
	t.Cleanup(b.shutdown)
	bt := ui.NewTester(b.view, 1200, 760)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		step(bt)
		if b.activeEditor() != nil && b.activeEditor().preview != nil && b.activeEditor().preview.loaded {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if len(b.cols) != 2 || b.cols[0].tab().ed.preview != nil || b.activeEditor() == nil || b.activeEditor().preview != nil {
		t.Fatal("Markdown was restored as a rendered preview")
	}
}

func TestShotMarkdown(t *testing.T) {
	if os.Getenv("SHOTS") == "" {
		t.Skip("set SHOTS to an output directory")
	}
	withAppearancePlugins(t)
	for _, theme := range []struct {
		name, theme string
		dark        bool
	}{
		{"light", "", false}, {"dark", "", true}, {"matrix", themeMatrix, true}, {"claude", themeClaude, true}, {"qoder", themeQoder, false},
		{"grokbot", themeGrokBot, true}, {"cursor", themeCursor, false}, {"purplegold", themePurpleGold, true},
		{"pumpkin", themePumpkin, true}, {"witchsbrew", themeWitchsBrew, true}, {"bloodmoon", themeBloodMoon, true},
	} {
		hs := newHarness(t, theme.dark)
		hs.a.settings.Theme = theme.theme
		// A taller headless viewport includes every supported element in one image.
		hs.tt = ui.NewTester(hs.a.view, 1200, 2200)
		hs.tt.SetDark(theme.dark)
		writePNG(t, hs.path("art.png"), 160, 60)
		os.WriteFile(hs.path("logo.svg"), []byte(testSVG), 0o644)
		os.WriteFile(hs.path("sample.md"), []byte(markdownFixture), 0o644)
		hs.a.openFile(hs.path("sample.md"), true)
		d := hs.a.activeEditor()
		hs.a.setPreview(d, true)
		hs.until("preview", func() bool { return d.preview != nil && d.preview.loaded })
		hs.settle()
		hs.shot("fiveleaf-md-" + theme.name)
	}
	// Render the actual Markdown inline builder at two device pixels per
	// point, with enough space for italic overhangs and no editor chrome.
	hs := newHarness(t, false)
	blocks := parseMarkdown([]byte("中文斜体 *中文斜体* italic *italic*"), "", "", nil)
	img := ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Background(hs.a.pal.editor).Padding(16).Children(func() {
			hs.a.markdownText(c, nil, "", blocks[0].runs, 24, hs.a.pal.text, false, nil)
		})
	}, 640, 72, 2)
	f, err := os.Create(filepath.Join(os.Getenv("SHOTS"), "fiveleaf-md-italic.png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}

func TestMarkdownLocalImagesAndLinks(t *testing.T) {
	hs := newHarness(t, false)
	dir := hs.path("docs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "readme.md")
	art := filepath.Join(dir, "art.png")
	writePNG(t, art, 80, 40)
	os.WriteFile(filepath.Join(dir, "logo.svg"), []byte(testSVG), 0o644)
	c := &markdownCache{}
	imageSource := []byte("![art](art.png) ![logo](logo.svg)")
	first := parseMarkdown(imageSource, path, "", nil, c)
	second := parseMarkdown(imageSource, path, "", nil, c)
	// Pictures of a paragraph next to each other share a row.
	if len(first) != 1 || len(first[0].runs) != 2 || first[0].runs[0].bitmap != second[0].runs[0].bitmap || first[0].runs[1].w != 64 || first[0].runs[1].h != 32 {
		t.Fatal("image cache or SVG")
	}
	// A reused pointer proves a second bitmap was not decoded.
	future := time.Now().Add(time.Second)
	os.Chtimes(art, future, future)
	third := parseMarkdown(imageSource, path, "", nil, c)
	if third[0].runs[0].bitmap == first[0].runs[0].bitmap || len(c.images) != 2 {
		t.Fatal("mtime did not invalidate/prune cache")
	}
	parseMarkdown([]byte("no images"), path, "", nil, c)
	if len(c.images) != 0 {
		t.Fatal("unused images retained")
	}
	// A superseded parse skips images but leaves them cached for the next.
	parseMarkdown(imageSource, path, "", nil, c)
	parseMarkdown(imageSource, path, "", func() bool { return false }, c)
	if len(c.images) != 2 {
		t.Fatal("superseded parse pruned the cache")
	}
	// Code highlighted once is reused as long as the document has it.
	code := []byte("```go\nfunc main() {}\n```\n")
	first = parseMarkdown(code, path, "", nil, c)
	second = parseMarkdown(append([]byte("Edited.\n\n"), code...), path, "", nil, c)
	if &first[0].runs[0] != &second[1].runs[0] || len(c.code) != 1 {
		t.Fatal("code highlighted again")
	}
	parseMarkdown([]byte("no code"), path, "", nil, c)
	if len(c.code) != 0 {
		t.Fatal("unused code retained")
	}
	// A leading / resolves against the repository's root.
	os.Mkdir(filepath.Join(hs.root, ".git"), 0o755)
	root := markdownRoot(path, "")
	if root != hs.root || markdownPath(root, path, "/docs/art.png") != art {
		t.Fatalf("root-relative: %q", root)
	}
	rooted := parseMarkdown([]byte("![art](/docs/art.png)"), path, root, nil)
	if len(rooted) != 1 || rooted[0].runs[0].bitmap == nil {
		t.Fatal("root-relative image not decoded")
	}
	src := "[![Relative](art.png)](../main.go)\n\n![Absolute](" + art + ")\n\n[Open local](../main.go#text)\n\n[![Remote](https://example.com/art.png)](https://example.com)\n\n![Missing](missing.png)\n\n| Picture |\n| --- |\n| [![Cell](art.png)](../main.go) |\n| [![Cell remote](https://example.com/art.png)](https://example.org) |\n"
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	blocks := parseMarkdown([]byte(src), path, "", nil)
	images := 0
	for _, b := range blocks {
		if b.kind == markdownTable && b.cells[0][0].text == "Cell" && b.cells[0][0].bitmap == nil {
			t.Fatal("table image not decoded")
		}
		if b.kind != markdownImageBlock {
			continue
		}
		r := b.runs[0]
		images++
		if r.text == "Relative" || r.text == "Absolute" {
			if r.bitmap == nil || r.w != 80 || r.h != 40 {
				t.Fatalf("local image: %+v", r)
			}
		} else if r.bitmap != nil {
			t.Fatal("remote or missing image loaded")
		}
	}
	for _, b := range parseMarkdown([]byte(src), path, "", func() bool { return false }) {
		for _, r := range b.runs {
			if r.bitmap != nil {
				t.Fatal("stale parse decoded an image")
			}
		}
	}
	if images != 2 {
		t.Fatalf("%d images", images)
	}
	hs.a.openFile(path, true)
	d := hs.a.activeEditor()
	hs.a.setPreview(d, true)
	hs.until("preview", func() bool { return d.preview != nil && d.preview.loaded })
	hs.settle()
	r, ok := hs.tt.Find("Open link ../main.go")
	if !ok {
		t.Fatal("missing linked image")
	}
	hs.tt.Press(r.X+r.W/2, r.Y+r.H/2)
	hs.tt.Move(0, 0)
	hs.tt.Release(0, 0)
	if hs.a.activeEditor().path != path {
		t.Fatal("dragging out opened local link")
	}
	if err := hs.tt.Click("Open link https://example.com"); err != nil {
		t.Fatal(err)
	}
	if len(hs.tt.OpenedURLs()) != 1 {
		t.Fatal("linked remote image did not open browser")
	}
	if !hs.tt.HasText("Cell remote") {
		t.Fatal("missing table image placeholder")
	}
	r, ok = hs.tt.Find("Open link ../main.go#text")
	if !ok {
		t.Fatal("missing text link")
	}
	hs.tt.Press(r.X+r.W/2, r.Y+r.H/2)
	hs.tt.Move(0, 0)
	hs.tt.Release(0, 0)
	if hs.a.activeEditor().path != path {
		t.Fatal("dragging out opened text link")
	}
	if err := hs.tt.Click("Open link ../main.go"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if hs.a.activeEditor().path != hs.path("main.go") {
		t.Fatal("relative link did not open in FiveLeaf")
	}

}

func TestMarkdownDebounceAndClosedResult(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	special := specialFiles(t, hs.root)
	for _, path := range special {
		done := make(chan error, 1)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		go func() { _, _, _, _, err := decodeImage(path); done <- err }()
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("special file accepted")
			}
		case <-time.After(time.Second):
			t.Fatal("special file blocked")
		}
		runtime.ReadMemStats(&after)
		if after.TotalAlloc-before.TotalAlloc > 1<<20 {
			t.Fatal("special file allocated too much")
		}
	}
	md := "Special files:"
	for _, path := range special {
		md += " ![x](" + filepath.ToSlash(path) + ")"
	}
	os.WriteFile(hs.path("README.md"), []byte(md), 0o644)
	a.openFile(hs.path("README.md"), true)
	ed := a.activeEditor()
	a.setPreview(ed, true)
	hs.until("special-file preview", func() bool { return ed.preview != nil && ed.preview.loaded })
	ed.edit(ed.sel, textEdit{0, ed.buf.Len(), "Updated after special files"})
	hs.until("special-file edit", func() bool { return ed.preview.version == ed.buf.Version() })
	a.setPreview(ed, false)
	a.openFile(hs.path("README.md"), true)
	d := a.activeEditor()
	a.setPreview(d, true)
	v := d.preview
	a.followMarkdown(v)
	generation := v.markdown.generation.Load()
	d.edit(d.sel, textEdit{0, d.buf.Len(), "# During first parse\n"})
	a.followMarkdown(v)
	if !v.markdown.running || v.wait != nil || v.markdown.generation.Load() != generation+1 {
		t.Fatal("edit during first parse started another worker")
	}
	for deadline := time.Now().Add(5 * time.Second); v.markdown.running && time.Now().Before(deadline); {
		a.drain()
		time.Sleep(time.Millisecond)
	}
	if v.loaded || v.wait == nil {
		t.Fatal("first stale result did not debounce")
	}
	hs.until("preview", func() bool { return d.preview.loaded })
	old := v.version
	d.edit(d.sel, textEdit{0, d.buf.Len(), "# First edit\n"})
	a.followMarkdown(v)
	if v.wait == nil || v.version != old {
		t.Fatal("edit did not debounce")
	}
	d.edit(d.sel, textEdit{0, d.buf.Len(), "# Latest edit\n"})
	a.followMarkdown(v)
	hs.until("latest edit", func() bool { return v.version == d.buf.Version() })
	if markdownRunsText(v.markdown.blocks[0].runs) != "Latest edit" {
		t.Fatal("stale text won")
	}
	// A result started before switching back to source cannot change the old viewer.
	d.edit(d.sel, textEdit{0, d.buf.Len(), "# Discarded\n"})
	v.loaded = false
	a.followMarkdown(v)
	a.setPreview(d, false)
	hs.settle()
	if markdownRunsText(v.markdown.blocks[0].runs) != "Latest edit" || d.preview != nil {
		t.Fatal("closed preview received a result")
	}
}

func TestMarkdownInlineStyles(t *testing.T) {
	withAppearancePlugins(t)
	hs := newHarness(t, false)
	a := hs.a
	a.settings.FontWeight = 500
	a.settings.FontFeatures = []string{"calt=0", "ss01"}
	for _, theme := range []string{"", themeMatrix, themeClaude, themeQoder, themeGrokBot, themeCursor, themePurpleGold, themePumpkin, themeWitchsBrew, themeBloodMoon} {
		for _, dark := range []bool{false, true} {
			a.pal = paletteFor(theme, dark)
			p := a.pal
			for _, run := range []markdownInline{{text: "deleted", strike: true}, {text: "deleted link", strike: true, link: "https://example.com"}} {
				span := a.markdownSpan(run, p.text, 13, false)
				if span.DecorationColor.A == 0 || span.DecorationColor != span.Color {
					t.Fatalf("decoration: %+v", span)
				}
			}
			code := a.markdownSpan(markdownInline{text: "code", code: true}, p.text, 13, false)
			if code.Background.A == 0 || code.Background == p.editor || code.Color.A == 0 {
				t.Fatalf("inline code: %+v", code)
			}
			if code.Font != a.settings.FontFamily || code.Weight != 500 || code.Features != "calt=0,ss01" || code.Text != "\u2009code\u2009" || code.Radius == 0 || code.Size != 13*0.9 {
				t.Fatalf("code font/padding: %+v", code)
			}
			latin := a.markdownSpan(markdownInline{text: "italic", italic: true}, p.text, 13, false)
			cjk := a.markdownSpan(markdownInline{text: "中文斜体", italic: true}, p.text, 13, false)
			if !latin.Italic || !cjk.Italic || latin.Color != p.text || cjk.Color != p.text {
				t.Fatalf("italic styles: %+v / %+v", latin, cjk)
			}
			block := a.markdownSpan(markdownInline{text: "code", code: true}, p.text, 13, true)
			if block.Background.A != 0 || block.Text != "code" {
				t.Fatalf("block code: %+v", block)
			}
		}
	}
}

// TestMarkdownHeadingsTakeTheThemeColor: a heading of the preview is
// drawn in the theme's color for headings, as the editor colors its line.
func TestMarkdownHeadingsTakeTheThemeColor(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	a.openFile(hs.path("README.md"), true)
	d := a.activeEditor()
	a.setPreview(d, true)
	hs.until("preview", func() bool { return d.preview != nil && d.preview.loaded })
	hs.settle()
	want := a.pal.syntax[highlight.Heading]
	img := hs.tt.Image()
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if c := img.RGBAAt(x, y); c.R == want.R && c.G == want.G && c.B == want.B {
				return
			}
		}
	}
	t.Fatal("no heading drawn in the theme's heading color")
}

func TestMarkdownFontAndZoom(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	a.openFile(hs.path("README.md"), true)
	d := a.activeEditor()
	a.setPreview(d, true)
	hs.until("preview", func() bool { return d.preview != nil && d.preview.loaded })
	v := d.preview
	for _, size := range []float32{13, 18} {
		a.settings.FontSize = size
		tt := ui.NewTester(func(c *ui.Context) {
			a.markdownText(c, nil, "", []markdownInline{{text: "link", bold: true, italic: true, strike: true, code: true, link: "https://example.com"}}, size, a.pal.text, false, nil)
		}, 300, 80)
		link, ok := tt.Find("Open link https://example.com")
		if !ok || link.H < size {
			t.Fatal("link did not inherit font size")
		}
		before := bytes.Clone(tt.Image().Pix)
		tt.Move(link.X+link.W/2, link.Y+link.H/2)
		if bytes.Equal(before, tt.Image().Pix) {
			t.Fatal("hover underline did not change link rendering")
		}
		if a.markdownSize(markdownBlock{kind: markdownParagraph}) != size || a.markdownSize(markdownBlock{kind: markdownHeading, level: 1}) != size*2 {
			t.Fatal("preview font does not follow settings")
		}
	}
	a.zoom(1)
	if a.settings.ZoomLevel != 1 || a.settings.FontSize != 18 || v.zoom != 0 {
		t.Fatal("window zoom changed the preview's base font or image zoom")
	}
	a.zoom(0)
	a.fontZoom(1)
	if a.settings.FontSize != 19 || v.zoom != 0 {
		t.Fatalf("font %v, viewer zoom %v", a.settings.FontSize, v.zoom)
	}
	a.fontZoom(-1)
	if a.settings.FontSize != 18 || v.zoom != 0 {
		t.Fatal("zoom out")
	}
	a.fontZoom(0)
	if a.settings.FontSize != 13 || v.zoom != 0 {
		t.Fatal("zoom reset")
	}
}

func TestMarkdownListSpacing(t *testing.T) {
	hs := newHarness(t, false)
	blocks := parseMarkdown([]byte("- tight one\n  - nested\n- tight two\n\nParagraph.\n\n1. loose one\n\n2. loose two\n"), "test.md", "", nil)
	var tight, loose bool
	for _, b := range blocks {
		if b.indent == 0 {
			continue
		}
		_, bottom := hs.a.markdownSpacing(b)
		if b.tight {
			tight = true
			if bottom != 0 {
				t.Fatal("tight list has paragraph spacing")
			}
		} else {
			loose = true
			if bottom != hs.a.settings.FontSize*hs.a.settings.LineHeight*0.75 {
				t.Fatal("loose list spacing")
			}
		}
	}
	if !tight || !loose {
		t.Fatalf("tight %v loose %v", tight, loose)
	}
}

func TestMarkdownImageSpacing(t *testing.T) {
	blocks := parseMarkdown([]byte("![remote](https://example.com/a.png)\n![missing](missing.png)\n![missing too](missing2.png)\n"), "test.md", "", nil)
	if len(blocks) != 1 {
		t.Fatalf("images gained empty paragraphs: %+v", blocks)
	}
	for _, b := range blocks {
		if b.kind != markdownParagraph {
			t.Fatalf("unexpected image separator: %+v", b)
		}
	}
	for _, source := range []string{"- ![one](a.png) ![two](b.png) text", "1. text ![one](a.png) ![two](b.png) tail"} {
		blocks = parseMarkdown([]byte(source), "test.md", "", nil)
		for i, b := range blocks {
			if (b.marker != "") != (i == 0) {
				t.Fatalf("repeated or missing marker: %+v", blocks)
			}
		}
	}
}

// A shot of a long document, to look at the preview's parts.
func TestShotMarkdownParts(t *testing.T) {
	if os.Getenv("SHOTS") == "" {
		t.Skip("SHOTS is not set")
	}
	for _, dark := range []bool{true, false} {
		hs := newHarness(t, dark)
		a := hs.a
		os.WriteFile(hs.path("parts.md"), []byte(markdownPartsFixture), 0o644)
		a.openFile(hs.path("parts.md"), true)
		d := a.activeEditor()
		a.setPreview(d, true)
		hs.until("preview", func() bool { return d.preview != nil && d.preview.loaded })
		hs.settle()
		name := "markdown-parts-light"
		if dark {
			name = "markdown-parts-dark"
		}
		hs.shot(name)
	}
}

const markdownPartsFixture = "## Alerts\n\n" +
	"> [!NOTE]\n> Useful information that users should know.\n\n" +
	"> [!IMPORTANT]\n> Key information users need to know.\n\n" +
	"> [!WARNING]\n> Urgent info that needs immediate attention.\n\n" +
	"> [!CAUTION]\n> Advises about risks of certain actions.\n\n" +
	"### Contents\n\n1. [Alerts](#alerts)\n2. [Tables](#tables)\n\n" +
	"## Tables\n\n| Key | Command | Notes |\n|:--|:--|--:|\n| `⌘P` | Quick open | 1 |\n| `⇧⌘F` | Find in files, with include and exclude globs | 2 |\n| `⌘\\\\` | Split right | 3 |\n| `⇧⌘V` | Toggle preview | 4 |\n\n" +
	"---\n\n```js\nconst a = 1 // a comment\n```\n\n```\nplain\n```\n"

func TestMarkdownAlerts(t *testing.T) {
	src := "> [!NOTE]\n> Read this.\n\n> [!warning]\n> Careful **now**.\n> > Nested quote.\n\n> [!no such]\n> Not an alert.\n\n> [!TIP]\n\n> Plain.\n"
	blocks := parseMarkdown([]byte(src), "test.md", "", nil)
	var got []string
	for _, b := range blocks {
		switch b.kind {
		case markdownAlertTitle:
			got = append(got, "title:"+strconv.Itoa(int(b.alert)))
		default:
			got = append(got, strconv.Itoa(int(b.alert))+"@"+strconv.Itoa(b.alertAt)+"/"+strconv.Itoa(b.quote)+":"+markdownRunsText(b.runs))
		}
	}
	want := []string{
		"title:1", "1@1/1:Read this.",
		"title:4", "4@1/1:Careful now.", "4@1/2:Nested quote.",
		"0@0/1:[!no such] Not an alert.",
		"title:2",
		"0@0/1:Plain.",
	}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("alerts:\n got %q\nwant %q", got, want)
	}
}

func TestMarkdownSlugsAndWidths(t *testing.T) {
	blocks := parseMarkdown([]byte("# Hello, World!\n## Hello, World!\n### `Code` and 中文 _x_\n\n| a | a much longer column |\n|---|---|\n| 1 | 2 |\n"), "test.md", "", nil)
	var slugs []string
	var rows []markdownBlock
	for i, b := range blocks {
		if b.slug != "" {
			slugs = append(slugs, b.slug)
		}
		if b.kind == markdownTable || b.kind == markdownTableHeader {
			rows = append(rows, b)
			if b.table != 3 || b.kind == markdownTable && (b.row != 1 || !b.last) {
				t.Fatalf("row %d: table %d, row %d, last %v", i, b.table, b.row, b.last)
			}
		}
	}
	// A character 10 wide, a cell's padding 1.5 times the size and 2.
	widths := markdownColumns(rows, 10, func(r markdownInline, head bool) float32 { return float32(len(r.text)) * 10 })
	if strings.Join(slugs, " ") != "hello-world hello-world-1 code-and-中文-x" {
		t.Fatalf("slugs %q", slugs)
	}
	if len(widths) != 2 || widths[0] != 20+17 || widths[1] != 200+17 {
		t.Fatalf("widths %v", widths)
	}
}

func TestMarkdownAnchorAndCopy(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	var body strings.Builder
	body.WriteString("[Go to the end](#the-end)\n\n")
	for i := range 80 {
		body.WriteString("Paragraph " + strconv.Itoa(i) + ".\n\n")
	}
	body.WriteString("## The End\n\n```go\nfunc main() {}\n```\n")
	os.WriteFile(hs.path("long.md"), []byte(body.String()), 0o644)
	a.openFile(hs.path("long.md"), true)
	d := a.activeEditor()
	a.setPreview(d, true)
	hs.until("preview", func() bool { return d.preview != nil && d.preview.loaded })
	hs.settle()
	if hs.tt.HasText("The End") {
		t.Fatal("the end shows already")
	}
	if err := hs.tt.Click("Open link #the-end"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if !hs.tt.HasText("The End") {
		t.Fatal("the anchor did not scroll to its heading")
	}
	code, ok := hs.tt.Find("func main() {}")
	if !ok {
		t.Fatal("no code")
	}
	if hs.tt.HasText("Copy Code") {
		t.Fatal("copy shows without the pointer")
	}
	hs.tt.Move(code.X+code.W/2, code.Y+code.H/2)
	hs.settle()
	if err := hs.tt.Click("Copy Code"); err != nil {
		t.Fatal(err)
	}
	hs.settle()
	if got := a.services.ReadClipboard(); got != "func main() {}" {
		t.Fatalf("clipboard %q", got)
	}
}

func TestMarkdownPreviewToSideOnlyForNonMarkdown(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	a.openFile(hs.path("README.md"), true)
	hs.settle()
	src := a.activeEditor()
	a.run("view.previewToSide")
	hs.settle()
	if len(a.cols) != 1 || a.activeEditor() != src || src.preview != nil {
		t.Fatal("Markdown opened a rendered preview beside")
	}
	a.openFile(hs.path("logo.svg"), true)
	hs.settle()
	a.run("view.previewToSide")
	hs.settle()
	if len(a.cols) != 2 || a.activeEditor().path != hs.path("logo.svg") {
		t.Fatal("an SVG did not preview beside")
	}
}

func TestMarkdownEmpty(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	os.WriteFile(hs.path("empty.md"), nil, 0o644)
	a.openFile(hs.path("empty.md"), true)
	d := a.activeEditor()
	a.setPreview(d, true)
	hs.until("preview", func() bool { return d.preview != nil && d.preview.loaded })
	hs.settle()
	if !hs.tt.HasText("Nothing to preview") {
		t.Fatal("no word of an empty document")
	}
}

func TestMarkdownBlockLines(t *testing.T) {
	src := "---\ntitle: x\n---\n# Title\n\npara one\nstill one\n\n- a\n- b\n\n> [!NOTE]\n> noted\n\n```go\nx := 1\n```\n\n| h | i |\n|---|---|\n| 1 | 2 |\n\n---\n\ntail\n"
	blocks := parseMarkdown([]byte(src), "/x.md", "", nil)
	var got []string
	for _, b := range blocks {
		got = append(got, strconv.Itoa(b.line))
	}
	// Title, para, a, b, alert title, noted, code, header, row, rule (where
	// the row is, as goldmark keeps no place for it), tail.
	if want := "3 5 8 9 11 11 14 18 20 20 24"; strings.Join(got, " ") != want {
		t.Fatalf("lines %s, want %s", strings.Join(got, " "), want)
	}
}

// markdownSyncDoc is a document of many sections, long enough to scroll
// both its text and its preview.
func markdownSyncDoc() string {
	var b strings.Builder
	for i := range 120 {
		fmt.Fprintf(&b, "## Section %d\n\nSome text of section %d, long enough to take a line or two of the preview as it wraps.\n\n", i, i)
		if i%10 == 3 {
			b.WriteString("```go\nfunc f() {\n\treturn\n}\n```\n\n")
		}
	}
	return b.String()
}

func TestMarkdownScrollSync(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	os.WriteFile(hs.path("sync.md"), []byte(markdownSyncDoc()), 0o644)
	a.openFile(hs.path("sync.md"), true)
	hs.settle()
	a.run("view.splitRight")
	hs.settle()
	source := a.cols[0].tab().ed
	src := source
	side := a.cols[1].tab().ed
	a.setPreview(side, true)
	a.activate(a.cols[0], 0, true)
	hs.settle()
	hs.until("preview", func() bool { return side.preview.loaded })
	hs.settle()
	m := side.preview.markdown
	// The heading at the top of the preview, as the last frame showed it.
	pane, ok := hs.tt.Find(locales.PreviewLabel("sync.md"))
	if !ok {
		t.Fatal("no preview")
	}
	topHeading := func() string {
		for i := range len(m.blocks) {
			if m.blocks[i].kind != markdownHeading {
				continue
			}
			h := markdownRunsText(m.blocks[i].runs)
			if r, ok := hs.tt.Find(h); ok && r.H > 0 && r.Y >= pane.Y+3 && r.Y < pane.Y+pane.H {
				return h
			}
		}
		return ""
	}
	// Scrolling the text, with the keyboard in it, scrolls the preview.
	line := strings.Count(markdownSyncDoc()[:strings.Index(markdownSyncDoc(), "## Section 60\n")], "\n")
	src.vscroll.Y = editorPadY + float32(line)*a.font.lineH
	for range 4 {
		hs.settle()
	}
	if h := topHeading(); h != "Section 60" && h != "Section 59" {
		t.Fatalf("the preview shows %q at its top, not section 60", h)
	}
	// The end of the text is the end of the preview.
	src.vscroll.Y = src.vscroll.MaxY
	for range 4 {
		hs.settle()
	}
	if !m.list.AtEnd() {
		t.Fatal("the preview is not at its end with the text")
	}
	// Scrolling the preview scrolls the text.
	src.vscroll.Y = 0
	for range 4 {
		hs.settle()
	}
	if m.scroll.Y != 0 {
		t.Fatalf("the preview is at %v with the text at its top", m.scroll.Y)
	}
	for range 30 {
		hs.tt.Scroll(pane.X+pane.W/2, pane.Y+pane.H/2, 0, 120)
		hs.settle()
	}
	if src.vscroll.Y <= 0 {
		t.Fatal("the text did not follow the preview")
	}
	top := a.geometry(src, src.buf.Snapshot().LineCount()).at(src.vscroll.Y - editorPadY)
	heading := topHeading()
	n, _ := strconv.Atoi(strings.TrimPrefix(heading, "Section "))
	want := strings.Count(markdownSyncDoc()[:strings.Index(markdownSyncDoc(), "## "+heading+"\n")], "\n")
	if top < want-6 || top > want+6 {
		t.Fatalf("the text is at line %d, the preview at %q (line %d, %d)", top, heading, want, n)
	}
}

func TestMarkdownToggleKeepsPlace(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	doc := markdownSyncDoc()
	os.WriteFile(hs.path("sync.md"), []byte(doc), 0o644)
	a.openFile(hs.path("sync.md"), true)
	hs.settle()
	d := a.activeEditor()
	d.vscroll.Focus()
	hs.settle()
	lineOf := func(heading string) int {
		return strings.Count(doc[:strings.Index(doc, "## "+heading+"\n")], "\n")
	}
	d.vscroll.Y = editorPadY + float32(lineOf("Section 60"))*a.font.lineH
	hs.settle()
	// The preview opens where the text was.
	a.setPreview(d, true)
	hs.until("preview", func() bool { return d.preview != nil && d.preview.loaded })
	for range 6 {
		hs.settle()
	}
	m := d.preview.markdown
	pane, ok := hs.tt.Find(locales.PreviewLabel("sync.md"))
	if !ok {
		t.Fatal("no preview")
	}
	topHeading := func() string {
		for i := range len(m.blocks) {
			if m.blocks[i].kind != markdownHeading {
				continue
			}
			h := markdownRunsText(m.blocks[i].runs)
			if r, ok := hs.tt.Find(h); ok && r.Y >= pane.Y+3 && r.Y < pane.Y+pane.H {
				return h
			}
		}
		return ""
	}
	// Its rows measure as they show, over some frames: where it settles.
	opened := ""
	for range 20 {
		if opened = topHeading(); opened == "Section 60" {
			break
		}
		hs.tt.Advance(16 * time.Millisecond)
		hs.settle()
	}
	if opened != "Section 60" {
		t.Fatalf("the preview opened at %q, not section 60", opened)
	}
	// The text opens where the preview was.
	for range 20 {
		hs.tt.Scroll(pane.X+pane.W/2, pane.Y+pane.H/2, 0, 120)
		hs.settle()
	}
	heading := topHeading()
	a.setPreview(d, false)
	want := lineOf(heading)
	top := -1
	for range 20 {
		hs.settle()
		if top = a.geometry(d, d.buf.Snapshot().LineCount()).at(d.vscroll.Y - editorPadY); top >= want-4 && top <= want+4 {
			break
		}
	}
	if top < want-4 || top > want+4 {
		t.Fatalf("the text opened at line %d, the preview was at %q, line %d", top, heading, want)
	}
}

func TestMarkdownPreviewFind(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	var sb strings.Builder
	sb.WriteString("# Title\n\nSome **bold foo** and foo.\n\n```go\nfoo := 1\n```\n\n| a | b |\n|---|---|\n| foo | x |\n\n")
	for i := range 80 {
		fmt.Fprintf(&sb, "Filler paragraph %d.\n\n", i)
	}
	sb.WriteString("The last foo.\n")
	os.WriteFile(hs.path("README.md"), []byte(sb.String()), 0o644)
	a.openFile(hs.path("README.md"), true)
	d := a.activeEditor()
	a.setPreview(d, true)
	hs.until("preview", func() bool { return d.preview != nil && d.preview.loaded })
	hs.settle()

	a.run("edit.find")
	hs.settle()
	if d.preview == nil || !a.find.open {
		t.Fatal("find left the preview")
	}
	a.find.query = "foo"
	hs.settle()
	m := d.preview.markdown
	// Two in the paragraph, across its bold run, and one each in the
	// code, the table and the last paragraph.
	if len(m.found) != 5 {
		t.Fatalf("found %d matches, want 5: %+v", len(m.found), m.found)
	}
	if !hs.tt.HasText(locales.FindCount(1, 5)) {
		t.Fatal("count not shown")
	}
	for range 4 {
		a.run("edit.findNext")
		hs.settle()
	}
	if m.findCur != 4 || !hs.tt.HasText(locales.FindCount(5, 5)) {
		t.Fatalf("current match %d, want 4", m.findCur)
	}
	if _, last := m.list.Visible(); last < m.found[4].block {
		t.Fatal("did not scroll to the last match")
	}
	a.run("edit.findPrev")
	hs.settle()
	if m.findCur != 3 {
		t.Fatalf("current match %d, want 3", m.findCur)
	}

	hs.tt.Key(0, ui.KeyEscape)
	hs.settle()
	if a.find.open || d.preview == nil {
		t.Fatal("Escape did not close find over the preview")
	}
	// Replace works on the text, which it opens.
	a.run("edit.replace")
	hs.settle()
	if d.preview != nil {
		t.Fatal("replace kept the preview")
	}
}

func TestMarkdownSpansHighlight(t *testing.T) {
	hs := newHarness(t, true)
	a, p := hs.a, hs.a.pal
	runs := []markdownInline{{text: "say "}, {text: "foo", code: true}, {text: "bar"}}
	hits := []markdownHit{{start: 5, end: 8, cur: true}}
	var got []string
	at := 0
	for _, r := range runs {
		for _, s := range a.markdownSpans(r, p.text, 14, false, hits, at) {
			mark := ""
			if s.Background == p.matchNow {
				mark = "*"
			}
			got = append(got, mark+s.Text)
		}
		at += len(markdownFindRun(r))
	}
	want := []string{"say ", " f", "*oo", " ", "*b", "ar"}
	if !slices.Equal(got, want) {
		t.Fatalf("spans %q, want %q", got, want)
	}
}

func TestMarkdownSplitKeepsPreviewPlace(t *testing.T) {
	for _, side := range []bool{false, true} {
		name := "in place"
		if side {
			name = "to the side"
		}
		t.Run(name, func(t *testing.T) {
			hs := newHarness(t, true)
			a := hs.a
			os.WriteFile(hs.path("sync.md"), []byte(markdownSyncDoc()), 0o644)
			a.openFile(hs.path("sync.md"), true)
			hs.settle()
			d := a.activeEditor()
			if side {
				a.run("view.splitRight")
				d = a.activeEditor()
				a.setPreview(d, true)
			} else {
				a.setPreview(d, true)
			}
			hs.until("preview", func() bool { return d.preview != nil && d.preview.loaded })
			hs.settle()
			pane, ok := hs.tt.Find(locales.PreviewLabel("sync.md"))
			if !ok {
				t.Fatal("no preview")
			}
			for range 20 {
				hs.tt.Scroll(pane.X+pane.W/2, pane.Y+pane.H/2, 0, 120)
				hs.settle()
			}
			for range 4 {
				hs.settle()
			}
			top := d.preview.markdown.sync.top
			if top < 10 {
				t.Fatalf("the preview is at %v, not scrolled", top)
			}
			a.run("view.splitRight")
			split := a.activeEditor()
			if split == d || split.preview == nil {
				t.Fatal("the split shows the text, not the preview")
			}
			hs.until("split preview", func() bool { return split.preview.loaded })
			for range 8 {
				hs.settle()
			}
			// The same place, within the line or two the column's width rewraps.
			if got := split.preview.markdown.sync.top; got < top-3 || got > top+3 {
				t.Fatalf("the split preview is at %v, the preview at %v", got, top)
			}
		})
	}
}

// Obsidian's callouts are alerts: by their own names, with a title of
// their own, folded or not.
func TestMarkdownCallouts(t *testing.T) {
	src := "> [!tip]- Own *title*\n> Body.\n\n> [!danger]\n> Risky.\n\n> [!NOTE]x\n> Not one.\n"
	blocks := parseMarkdown([]byte(src), "test.md", "", nil)
	var got []string
	for _, b := range blocks {
		if b.kind == markdownAlertTitle {
			got = append(got, "title:"+strconv.Itoa(int(b.alert))+":"+b.title)
		} else {
			got = append(got, strconv.Itoa(int(b.alert))+":"+markdownRunsText(b.runs))
		}
	}
	danger := strconv.Itoa(int(alertDanger))
	want := []string{"title:2:Own title", "2:Body.", "title:" + danger + ":", danger + ":Risky.", "0:[!NOTE]x Not one."}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("callouts:\n got %q\nwant %q", got, want)
	}
}

// Each of Obsidian's callouts has its own kind, by its name and its
// aliases, a name of no kind known being a note, titled as typed.
func TestMarkdownCalloutKinds(t *testing.T) {
	for _, c := range []struct {
		line  string
		kind  markdownAlert
		title string
	}{
		{"[!NOTE]", alertNote, "Note"},
		{"[!tip]", alertTip, "Tip"},
		{"[!summary]", alertAbstract, "Summary"},
		{"[!info]", alertInfo, "Info"},
		{"[!todo]", alertTodo, "Todo"},
		{"[!done]+", alertSuccess, "Done"},
		{"[!FAQ]-", alertQuestion, "Faq"},
		{"[!missing]", alertFailure, "Missing"},
		{"[!error]", alertDanger, "Error"},
		{"[!bug]", alertBug, "Bug"},
		{"[!example]", alertExample, "Example"},
		{"[!cite]", alertQuote, "Cite"},
		{"[!my-kind]", alertNote, "My-kind"},
	} {
		k, n := markdownAlertMarker(c.line + " Title")
		if k != c.kind || n != len(c.line) {
			t.Errorf("%s: kind %d, %d bytes; want %d, %d", c.line, k, n, c.kind, len(c.line))
		}
		word, _ := markdownAlertType(c.line)
		if _, title := markdownAlertHead(k, word); title != c.title {
			t.Errorf("%s: titled %q, want %q", c.line, title, c.title)
		}
	}
	for _, line := range []string{"[!two words]", "[!]", "[!note]x", "[note]"} {
		if k, _ := markdownAlertMarker(line); k != alertNone {
			t.Errorf("%s is a callout", line)
		}
	}
}

// A callout of - shows its title alone until a click opens it, one of +
// all until a click folds it, and the blocks in it hide with it.
func TestMarkdownCalloutFolds(t *testing.T) {
	src := "> [!faq]- Why?\n> Because.\n> > [!note]+ Inner\n> > Deep.\n\nAfter.\n"
	blocks := parseMarkdown([]byte(src), "test.md", "", nil)
	doc := &document{}
	shown := func() string {
		var got []string
		for _, b := range blocks {
			if !calloutHidden(doc, b.folds) {
				got = append(got, b.title+markdownRunsText(b.runs))
			}
		}
		return strings.Join(got, "|")
	}
	if b := blocks[0]; b.kind != markdownAlertTitle || b.fold != '-' || b.foldKey != "[!faq]- Why?" || b.word != "faq" {
		t.Fatalf("title %+v", b)
	}
	if got := shown(); got != "Why?|After." {
		t.Fatalf("folded shows %q", got)
	}
	a := &app{}
	a.toggleCallout(doc, "[!faq]- Why?", '-')
	if got := shown(); got != "Why?|Because.|Inner|Deep.|After." {
		t.Fatalf("opened shows %q", got)
	}
	a.toggleCallout(doc, "[!note]+ Inner", '+')
	if got := shown(); got != "Why?|Because.|Inner|After." {
		t.Fatalf("inner folded shows %q", got)
	}
}

// A note embedded alone in its paragraph shows in place, after a line
// naming it, or the part of it under a heading; one embedded in it, a
// note not found is a link; one in a list or a quote stands where the
// item's text or the quote's does.
func TestMarkdownEmbeds(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "other.md"), []byte("---\ntags: x\n---\n# Other\n\nHello **there**.\n\n## Part\n\nIn part.\n\n### Deeper\n\nStill in.\n\n## Next\n\nOut.\n\n![[third]]\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "third.md"), []byte("Third.\n"), 0o644)
	src := "Before.\n\n![[other]]\n\n![[other#Part]]\n\n![[missing]]\n\n- ![[third]]\n\n> ![[third]]\n"
	blocks := parseMarkdown([]byte(src), filepath.Join(dir, "note.md"), dir, nil)
	var got []string
	for _, b := range blocks {
		text := markdownRunsText(b.runs)
		if b.kind == markdownEmbedTitle {
			text = "[" + b.title + "]"
		}
		got = append(got, strconv.Itoa(b.embed)+":"+text)
	}
	want := []string{"0:Before.",
		"1:[other]", "1:Other", "1:Hello there.", "1:Part", "1:In part.", "1:Deeper", "1:Still in.", "1:Next", "1:Out.", "1:third",
		"1:[other › Part]", "1:Part", "1:In part.", "1:Deeper", "1:Still in.",
		"0:missing", "1:[third]", "1:Third.", "1:[third]", "1:Third."}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("embeds:\n got %q\nwant %q", got, want)
	}
	n := len(blocks)
	if item, text := blocks[n-4], blocks[n-3]; item.marker == "" || item.indent != 1 || text.marker != "" || text.offset < item.markerWidth {
		t.Errorf("in a list, the title's marker %q indent %d, the text's offset %v", item.marker, item.indent, text.offset)
	}
	if title, text := blocks[n-2], blocks[n-1]; title.quote != 1 || text.quote != 1 || text.embedAt != 1 {
		t.Errorf("in a quote, the title's quotes %d, the text's %d, %d of them around the note", title.quote, text.quote, text.embedAt)
	}
	for _, b := range blocks {
		if b.embed > 0 && b.slug != "" {
			t.Errorf("an embedded heading %q has an anchor", b.slug)
		}
	}
}

// A link to the web ends in its icon in the Reading view, as in Live
// Preview: after its last run, not after a link within the note.
func TestMarkdownExternalEnds(t *testing.T) {
	runs := []markdownInline{{text: "a "}, {text: "web", link: "https://x.dev"}, {text: " bold", link: "https://x.dev", bold: true},
		{text: " and "}, {text: "note", link: "other.md"}, {text: "pic", link: "https://y.dev", image: "p.png"}}
	got := markdownExternalEnds(runs)
	if fmt.Sprint(got) != "[false false true false false false]" {
		t.Errorf("icons after %v", got)
	}
	if markdownExternalEnds(runs[:1]) != nil {
		t.Error("text without links has icons")
	}
}

func TestMarkdownImageHoverActions(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	dir := hs.path("pictures")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	art := filepath.Join(dir, "art.png")
	writePNG(t, art, 120, 60)
	path := filepath.Join(dir, "note.md")
	source := "# Picture\n\nAbove.\n\n![art](art.png)\n\nBelow.\n"
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	a.openFile(path, true)
	d := a.activeEditor()
	a.setPreview(d, true)
	hs.until("preview", func() bool { return d.preview != nil && d.preview.loaded })
	hs.settle()
	image, ok := hs.tt.Find("art")
	if !ok {
		t.Fatal("no picture in the preview")
	}
	hs.tt.Move(image.X+image.W/2, image.Y+image.H/2)
	hs.settle()
	if err := hs.tt.Click(locales.CmdImageZoomReset()); err != nil {
		t.Fatal(err)
	}
	hs.until("the picture viewer", func() bool { return a.markdownPicture != nil && a.markdownPicture.view.src != nil })
	hs.until("a small picture enlarges to fit the viewer", func() bool {
		v := &a.markdownPicture.view
		return v.fitScale(v.paneW, v.paneH) > 1
	})
	hs.tt.Key(0, ui.KeyEscape)
	hs.settle()
	if a.markdownPicture != nil || d.preview == nil {
		t.Fatal("closing the picture viewer did not return to the preview")
	}
	image, ok = hs.tt.Find("art")
	if !ok {
		t.Fatal("the picture did not come back in the preview")
	}
	above := hs.detailBounds("Above.")
	below := hs.detailBounds("Below.")
	if gap := image.Y - (above.Y + above.H); gap < 0 || gap > 3*float32(a.settings.FontSize) {
		t.Fatalf("the picture stands %.1f below the paragraph before it", gap)
	}
	if gap := below.Y - (image.Y + image.H); gap < 0 || gap > 3*float32(a.settings.FontSize) {
		t.Fatalf("the picture stands %.1f above the paragraph after it", gap)
	}
	hs.tt.ClickAt(image.X+image.W/2, image.Y+image.H*0.75)
	hs.until("the picture opens on click", func() bool { return a.markdownPicture != nil })
	hs.tt.Key(0, ui.KeyEscape)
	hs.settle()

	// Edit shows the line of the source that writes the picture.
	a.openFile(path, true)
	d = a.activeEditor()
	a.setPreview(d, true)
	hs.until("preview again", func() bool { return d.preview != nil && d.preview.loaded })
	hs.settle()
	image, ok = hs.tt.Find("art")
	if !ok {
		t.Fatal("the picture did not come back")
	}
	hs.tt.Move(image.X+image.W/2, image.Y+image.H/2)
	hs.settle()
	if err := hs.tt.Click(locales.MarkdownEdit()); err != nil {
		t.Fatal(err)
	}
	hs.until("the source", func() bool { return d.preview == nil })
	hs.settle()
	if line := a.activeEditor().buf.Snapshot().LineAt(a.activeEditor().sel[1]); line != 4 {
		t.Fatalf("Edit landed on line %d, not the picture's", line+1)
	}
}

func TestLivePreviewImageHoverActions(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	writePNG(t, hs.path("art.png"), 120, 60)
	source := "# Picture\n\nAbove.\n\n![art](art.png)\n\nBelow.\n\n" + strings.Repeat("More text.\n\n", 50)
	d := openLive(t, hs, "picture.md", source, 0)
	var picture ui.Rect
	hs.until("the picture in Live Preview", func() bool {
		for _, hit := range d.liveHits {
			if hit.picture != nil {
				picture = hit.r
				picture.X += d.liveAt.X
				picture.Y += d.liveAt.Y
				return true
			}
		}
		return false
	})
	snap := d.buf.Snapshot()
	_, aboveBottom := snap.LineRange(snap.LineAt(strings.Index(d.buf.String(), "Above.")))
	_, y, h, ok := d.lines.Caret(aboveBottom)
	if !ok {
		t.Fatal("no line of the text before the picture")
	}
	aboveEnd := d.liveAt.Y + editorPadY + y + h - d.vscroll.Y
	if gap := picture.Y - aboveEnd; gap > 3*float32(a.settings.FontSize) {
		t.Fatalf("the picture stands %.1f below the line before it", gap)
	}

	x, y := picture.X+picture.W/2, picture.Y+picture.H*0.75
	hs.tt.Move(x, y)
	hs.settle()
	edit, ok := hs.tt.Find(locales.MarkdownEdit())
	if !ok || edit.X < picture.X+picture.W/2 || edit.Y < picture.Y || edit.Y+edit.H > picture.Y+picture.H {
		t.Fatalf("no Edit action in the picture's upper-right corner: %+v within %+v", edit, picture)
	}
	before, selection := d.vscroll.Y, d.sel
	hs.tt.Wheel(x, y, 0, 20)
	hs.until("the note scrolls over the picture", func() bool { return d.vscroll.Y > before })
	y -= d.vscroll.Y - before
	hs.tt.Move(x, y)
	hs.settle()
	edit, ok = hs.tt.Find(locales.MarkdownEdit())
	if !ok {
		t.Fatal("the Edit action disappeared after scrolling over the picture")
	}
	before = d.vscroll.Y
	hs.tt.Wheel(edit.X+edit.W/2, edit.Y+edit.H/2, 0, 30)
	hs.until("the note scrolls over the picture's Edit action", func() bool { return d.vscroll.Y > before })
	if d.sel != selection {
		t.Fatal("scrolling the picture moved the caret")
	}
	y -= d.vscroll.Y - before
	hs.tt.Move(x, y)
	hs.settle()
	hs.tt.ClickAt(x, y)
	hs.until("the picture opens enlarged", func() bool { _, ok := hs.tt.Find(locales.CmdImageZoomIn()); return ok })
	hs.tt.Key(0, ui.KeyEscape)
	hs.settle()
	if !a.livePreview(d) || d.sel != selection {
		t.Fatal("looking at the picture changed the editor mode or caret")
	}
	hs.tt.Move(x, y)
	hs.settle()
	if err := hs.tt.Click(locales.MarkdownEdit()); err != nil {
		t.Fatal(err)
	}
	hs.until("Edit opens the picture's source", func() bool {
		return !a.livePreview(d) && d.buf.Snapshot().LineAt(d.sel[1]) == 4
	})
}

// Shot of a picture in Live Preview.
func TestShotLivePreviewPicture(t *testing.T) {
	if os.Getenv("SHOTS") == "" {
		t.Skip("SHOTS is not set")
	}
	hs := newHarness(t, true)
	writePNG(t, hs.path("art.png"), 240, 120)
	source := "# Picture\n\nAbove.\n\n![art](art.png)\n\nBelow.\n"
	if err := os.WriteFile(hs.path("picture.md"), []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	openLive(t, hs, "picture.md", source, 0)
	hs.shot("live-preview-picture")
}

// A wheel over a drawn diagram scrolls the preview around it: the
// diagram takes no scrolling of its own.
func TestMarkdownDiagramWheelScrollsPreview(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	var source strings.Builder
	source.WriteString("# Diagrams\n\n")
	for range 20 {
		source.WriteString("Text above.\n\n")
	}
	source.WriteString("```mermaid\nflowchart LR\n  A[Start] --> B[Done]\n```\n\n")
	for range 20 {
		source.WriteString("Text below.\n\n")
	}
	path := hs.path("wheel.md")
	if err := os.WriteFile(path, []byte(source.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	a.openFile(path, true)
	d := a.activeEditor()
	a.setPreview(d, true)
	hs.until("diagrams", func() bool { return d.preview != nil && d.preview.loaded })
	hs.settle()
	diagram, ok := hs.tt.Find("mermaid")
	for i := 0; i < 40 && !ok; i++ {
		d.preview.markdown.scroll.Y += 120
		hs.settle()
		diagram, ok = hs.tt.Find("mermaid")
	}
	if !ok {
		t.Fatal("no diagram shows")
	}
	// The diagram's card is in view, which the wheel must leave the
	// preview to scroll as its text does.
	hs.tt.Move(600, 400)
	hs.settle()
	d.preview.markdown.scroll.Y += 120
	hs.settle()
	diagram, ok = hs.tt.Find("mermaid")
	if !ok {
		t.Fatal("the diagram left the view before the wheel")
	}
	before := d.preview.markdown.scroll.Y
	x, y := diagram.X+diagram.W/2, diagram.Y+diagram.H/2
	hs.tt.Move(x, y)
	hs.settle()
	hs.tt.Wheel(x, y, 0, 80)
	hs.tt.Advance(200 * time.Millisecond)
	hs.settle()
	if d.preview.markdown.scroll.Y <= before {
		t.Fatalf("the wheel over the diagram left the preview at %v, from %v", d.preview.markdown.scroll.Y, before)
	}
}

// A table's rows share one outer border and one inner grid, its header
// stays put as its rows scroll, and the text after it clears its border.
func TestMarkdownTableBordersAndSpacing(t *testing.T) {
	hs := newHarness(t, true)
	a := hs.a
	source := "# Table\n\n| Name | Value |\n| --- | ---: |\n| One | 1 |\n| Two | 2 |\n\nAfter.\n"
	path := hs.path("table.md")
	if err := os.WriteFile(path, []byte(source), 0o644); err != nil {
		t.Fatal(err)
	}
	a.openFile(path, true)
	d := a.activeEditor()
	a.setPreview(d, true)
	hs.until("preview", func() bool { return d.preview != nil && d.preview.loaded })
	hs.settle()
	header := hs.detailBounds("Name")
	body := hs.detailBounds("One")
	after := hs.detailBounds("After.")
	if header.Y >= body.Y || body.Y+body.H > after.Y {
		t.Fatalf("rows overlap: header %+v body %+v after %+v", header, body, after)
	}
	if blocks := d.preview.markdown.blocks; blocks[0].table != 0 || blocks[1].kind != markdownTableHeader || blocks[3].kind != markdownTable || !blocks[3].last {
		t.Fatalf("table blocks %+v", blocks)
	}
}

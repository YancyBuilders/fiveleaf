package main

import (
	"context"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"fiveleaf/internal/lsp"
)

func TestOutlineLanguageSymbols(test *testing.T) {
	snap := ui.NewTextBuffer("class 圆 {\n  /*🌳*/ read() {}\n}\nfunction finish() {}\n").Snapshot()
	uri := "file:///tmp/example.ts"
	entries := []lsp.DocumentSymbol{
		{Name: "finish", Kind: 12, Location: &lsp.Location{URI: uri, Range: lsp.Range{Start: lsp.Position{Line: 3}, End: lsp.Position{Line: 4}}}},
		{Name: "other", Location: &lsp.Location{URI: "file:///tmp/other.ts"}},
		{Name: "圆", Kind: 5, Range: lsp.Range{End: lsp.Position{Line: 2, Character: 1}}, SelectionRange: &lsp.Range{Start: lsp.Position{Character: 6}},
			Children: []lsp.DocumentSymbol{{Name: "read", Kind: 6, Range: lsp.Range{Start: lsp.Position{Line: 1}, End: lsp.Position{Line: 2}}, SelectionRange: &lsp.Range{Start: lsp.Position{Line: 1, Character: 9}}}}},
	}
	var cache symbolCache
	cache.set(languageSymbols(snap, uri, entries))
	if !slices.Equal(cache.names, []string{"圆", "read", "finish"}) || !slices.Equal(cache.parents, []int{-1, 0, -1}) ||
		cache.symbols[1].Col != 8 || cache.symbols[2].Col != 9 || cache.symbols[0].End != 3 {
		test.Fatalf("language symbols: %+v, parents %v", cache.symbols, cache.parents)
	}
}

func TestOutlineLargeFileRevisions(test *testing.T) {
	fixture, doc := editHarness(test, "reader.go", "package demo\n")
	text := strings.Repeat("// line of text\n", 10000)
	doc.buf.Replace(0, doc.buf.Len(), text+"func first() {}")
	fixture.a.symbolsFor(doc)
	doc.buf.Replace(len(text), doc.buf.Len(), "func second() {}")
	fixture.a.symbolsFor(doc)
	fixture.untilLong("latest revision", func() bool {
		_, names := fixture.a.symbolsFor(doc)
		return slices.Equal(names, []string{"second"})
	})
}

func TestOutlineGopls(test *testing.T) {
	if os.Getenv("FIVELEAF_TEST_GOPLS") != "1" {
		test.Skip("set FIVELEAF_TEST_GOPLS=1 to run the installed Go language server")
	}
	text := "package demo\n\ntype LocalReader struct { Value int }\nfunc (reader LocalReader) Open() {}\ntype RemoteReader struct{}\nfunc (reader *RemoteReader) Open() {}\n"
	fixture, doc := editHarness(test, "reader.go", text)
	ctx, cancel := context.WithTimeout(test.Context(), 20*time.Second)
	defer cancel()
	command := exec.Command("gopls", "serve")
	command.Dir = fixture.root
	client, err := lsp.Start(ctx, lsp.Options{Cmd: command, RootURI: serverURI(fixture.root)})
	if err != nil {
		test.Fatal(err)
	}
	test.Cleanup(func() {
		select {
		case <-client.Done():
		default:
			client.Close()
		}
	})
	if !client.SupportsDocumentSymbols() {
		test.Fatal("gopls did not advertise document symbols")
	}
	doc.syncLanguageDocument(client)
	fixture.a.symbolsFor(doc)
	doc.buf.Replace(doc.buf.Len(), doc.buf.Len(), "func Changed() {}\n")
	doc.syncLanguageDocument(client)
	fixture.untilLong("gopls outline", func() bool {
		fixture.a.symbolsFor(doc)
		return doc.symbols.remote
	})
	test.Logf("gopls: %+v", doc.symbols.symbols)
	for _, label := range []string{"LocalReader › Open", "RemoteReader › Open", "Value", "Changed"} {
		if !slices.Contains(doc.symbols.labels, label) {
			test.Fatalf("missing %q, got %q", label, doc.symbols.labels)
		}
	}
	method := doc.symbols.symbols[slices.Index(doc.symbols.labels, "RemoteReader › Open")]
	fixture.a.queueEdit(doc, func(target *editor) { fixture.a.jumpToSymbol(target, method) })
	fixture.settle()
	if snap := doc.buf.Snapshot(); snap.LineAt(doc.sel[0]) != 5 || snap.Slice(doc.sel[0], doc.sel[1]) != "Open" {
		test.Fatalf("wrong method selected: %v", doc.sel)
	}
	selection := doc.sel
	client.Close()
	fixture.until("local outline after shutdown", func() bool {
		fixture.a.symbolsFor(doc)
		return !doc.symbols.remote
	})
	if !slices.Contains(doc.symbols.labels, "RemoteReader › Open") || doc.sel != selection {
		test.Fatalf("local fallback: %q at %v", doc.symbols.labels, doc.sel)
	}
}

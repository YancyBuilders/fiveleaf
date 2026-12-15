package main

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"fiveleaf/internal/lsp"
	"fiveleaf/internal/symbols"
)

type symbolSource struct {
	client  *lsp.Client
	synced  <-chan error
	path    string
	version uint64
	cancel  context.CancelFunc
}

func (doc *document) cancelSymbols() {
	if source := doc.symbolsLSP; source != nil && source.cancel != nil {
		source.cancel()
	}
	doc.symbolsLSP = nil
	if doc.symbols.remote {
		doc.symbols = symbolCache{revision: doc.symbols.revision + 1, running: doc.symbols.running}
	}
}

func (doc *document) syncLanguageDocument(client *lsp.Client) {
	doc.cancelSymbols()
	snap := doc.buf.Snapshot()
	synced := client.OpenAsync(context.Background(), serverURI(doc.path), languageOf(doc), snap.String())
	if client.SupportsDocumentSymbols() && !isMarkdown(doc) && snap.LineCount() <= symbols.MaxLines {
		doc.symbolsLSP = &symbolSource{client: client, synced: synced, path: doc.path, version: snap.Version()}
	}
}

func (a *app) requestSymbols(doc *document, source *symbolSource) {
	select {
	case <-source.client.Done():
		doc.cancelSymbols()
		return
	default:
	}
	if source.cancel != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	source.cancel = cancel
	uri, snap := serverURI(source.path), doc.buf.Snapshot()
	go func() {
		defer cancel()
		select {
		case <-ctx.Done():
			return
		case err := <-source.synced:
			if err != nil {
				return
			}
		}
		entries, err := source.client.DocumentSymbols(ctx, uri)
		if err != nil || len(entries) == 0 {
			return
		}
		items := languageSymbols(snap, uri, entries)
		if len(items) == 0 || ctx.Err() != nil {
			return
		}
		a.post(func() {
			if doc.symbolsLSP != source || doc.path != source.path || doc.buf.Version() != source.version {
				return
			}
			doc.symbols.set(items)
			doc.symbols.remote = true
			a.quick.stale = true
			a.invalidate()
		})
	}()
}

func languageSymbols(snap ui.TextSnapshot, uri string, entries []lsp.DocumentSymbol) []symbols.Symbol {
	kinds := map[int]string{5: "class", 6: "method", 9: "method", 10: "enum", 11: "interface", 12: "function", 23: "class", 26: "type"}
	var items []symbols.Symbol
	var visit func([]lsp.DocumentSymbol, string, int)
	visit = func(group []lsp.DocumentSymbol, owner string, depth int) {
		for index := range group {
			if location := group[index].Location; location != nil {
				group[index].Range = location.Range
			}
		}
		slices.SortStableFunc(group, func(left, right lsp.DocumentSymbol) int {
			return cmp.Or(cmp.Compare(left.Range.Start.Line, right.Range.Start.Line), cmp.Compare(left.Range.Start.Character, right.Range.Start.Character))
		})
		for _, entry := range group {
			if entry.Location != nil && entry.Location.URI != uri {
				continue
			}
			pos := entry.Range.Start
			if entry.SelectionRange != nil {
				pos = entry.SelectionRange.Start
			}
			name := strings.TrimSpace(entry.Name)
			if name == "" || pos.Line < 0 || pos.Line >= snap.LineCount() || pos.Character < 0 {
				continue
			}
			container := cmp.Or(owner, entry.ContainerName)
			if entry.Kind == 6 && strings.HasPrefix(name, "(") {
				if receiver, method, ok := strings.Cut(name, ")."); ok && method != "" {
					container, name = strings.TrimPrefix(receiver[1:], "*"), method
				}
			}
			start, end := snap.LineRange(pos.Line)
			at := posRune(snap, position(pos))
			if entry.SelectionRange == nil {
				if prefix, _, found := strings.Cut(snap.Slice(at, end), name); found {
					at += utf8.RuneCountInString(prefix)
				}
			}
			last := entry.Range.End.Line
			if entry.Range.End.Character > 0 {
				last++
			}
			item := symbols.Symbol{Name: name, Line: pos.Line, Col: at - start, End: max(pos.Line+1, last),
				Owner: container, Depth: depth, Kind: cmp.Or(kinds[entry.Kind], "symbol"), Detail: entry.Detail}
			items = append(items, item)
			visit(entry.Children, name, depth+2)
		}
	}
	visit(entries, "", 0)
	return items
}

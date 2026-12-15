package main

import (
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"

	"fiveleaf/internal/highlight"
	"fiveleaf/internal/symbols"
)

type symbolCache struct {
	path     string
	version  uint64
	symbols  []symbols.Symbol
	names    []string
	parents  []int
	labels   []string
	pending  bool
	running  bool
	limited  bool
	remote   bool
	revision uint64
}

// documentSymbols returns the symbols of the document shown.
func (a *app) documentSymbols() ([]symbols.Symbol, []string) {
	return a.symbolsFor(a.activeEditor())
}

// symbolsFor lists the symbols of an editor, including one in another column.
func (a *app) symbolsFor(d *editor) ([]symbols.Symbol, []string) {
	if d == nil || d.unread() {
		return nil, nil
	}
	doc := d.document
	sc := &doc.symbols
	if source := doc.symbolsLSP; source != nil {
		if source.path != doc.path || source.version != doc.buf.Version() {
			doc.cancelSymbols()
		} else {
			a.requestSymbols(doc, source)
		}
	}
	if sc.path == d.path && sc.version == d.buf.Version() && (sc.symbols != nil || sc.pending) {
		return sc.symbols, sc.names
	}
	snap, path := d.buf.Snapshot(), d.path
	*sc = symbolCache{path: path, version: snap.Version(), revision: sc.revision + 1, running: sc.running}
	markdown := isMarkdown(doc)
	parse := func() []symbols.Symbol {
		if markdown {
			source, skip := markdownSkipFrontMatter([]byte(snap.String()))
			return symbols.Headings(source, skip, markdownParser(false))
		}
		switch strings.ToLower(filepath.Ext(path)) {
		case ".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".mts", ".cts":
			return symbols.Script(snap)
		}
		return symbols.Find(snap, false)
	}
	switch {
	case snap.LineCount() > symbols.MaxLines:
		sc.limited = true
		sc.set(nil)
	case snap.ByteLen() > 128<<10:
		sc.pending = true
		if sc.running {
			return nil, nil
		}
		sc.running = true
		generation := sc.revision
		go func() {
			items := parse()
			a.post(func() {
				sc.running = false
				if generation == sc.revision && path == doc.path && doc.buf.Version() == snap.Version() {
					sc.set(items)
					a.quick.stale = true
				} else {
					sc.pending = false
				}
				a.invalidate()
			})
		}()
	default:
		sc.set(parse())
	}
	return sc.symbols, sc.names
}

func (sc *symbolCache) set(items []symbols.Symbol) {
	sc.pending = false
	sc.revision++
	sc.symbols = slices.Clip(items)
	if sc.symbols == nil {
		sc.symbols = []symbols.Symbol{}
	}
	sc.names = make([]string, len(items))
	sc.labels = make([]string, len(items))
	sc.parents = make([]int, len(items))
	types := make(map[string]int)
	counts := make(map[string]int)
	for index, item := range items {
		counts[item.Name]++
		if item.Kind == "class" || item.Kind == "interface" || item.Kind == "type" || item.Kind == "enum" {
			types[item.Name] = index
		}
	}
	var stack []int
	for index, item := range items {
		for len(stack) > 0 && items[stack[len(stack)-1]].Depth >= item.Depth {
			stack = stack[:len(stack)-1]
		}
		parent := -1
		if len(stack) > 0 {
			parent = stack[len(stack)-1]
		}
		if owner, ok := types[item.Owner]; parent < 0 && item.Kind == "method" && ok && items[owner].Depth == 0 {
			parent = owner
		}
		sc.parents[index] = parent
		stack = append(stack, index)
		sc.names[index], sc.labels[index] = item.Name, item.Name
		if counts[item.Name] > 1 {
			owner := item.Owner
			if parent >= 0 {
				owner = items[parent].Name
			}
			if owner != "" {
				sc.labels[index] = owner + " › " + item.Name
			}
		}
	}
}

func (a *app) navigateSymbol(doc *editor, item symbols.Symbol) {
	if doc.preview != nil && doc.preview.markdown != nil {
		preview := doc.preview.markdown
		preview.sync.want, preview.sync.placing, preview.sync.tries = float32(item.Line), true, 0
		preview.sync.userAt = time.Time{}
		if source := a.markdownSource(doc.preview); source != nil {
			source.vscroll.Y = a.textY(source, float32(item.Line))
		}
		a.invalidate()
		return
	}
	if doc.preview != nil {
		a.setPreview(doc, false)
	}
	a.queueEdit(doc, func(target *editor) { a.jumpToSymbol(target, item) })
}

func (a *app) jumpToSymbol(doc *editor, item symbols.Symbol) {
	snap := doc.buf.Snapshot()
	if item.Line < 0 || item.Line >= snap.LineCount() {
		return
	}
	a.jumpToScope(doc, item.Line)
	start, end := snap.LineRange(item.Line)
	position := min(end, start+max(0, item.Col))
	limit := min(end, position+utf8.RuneCountInString(item.Name))
	if item.Kind == "heading" || snap.Slice(position, limit) != item.Name {
		limit = position
	}
	doc.selectRange(position, limit, false)
}

// symbolIcon is the mark of a kind of symbol, and its color.
func (a *app) symbolIcon(kind string) (*ui.SVG, ui.Color) {
	p := a.pal
	switch kind {
	case "function", "method":
		return iconFunction, p.syntax[highlight.Function]
	case "class":
		return iconBox, p.syntax[highlight.Type]
	case "interface":
		return iconBraces, p.syntax[highlight.Type]
	case "type", "enum":
		return iconType, p.syntax[highlight.Type]
	case "heading":
		return iconHash, p.syntax[highlight.Heading]
	}
	return iconHash, p.muted
}

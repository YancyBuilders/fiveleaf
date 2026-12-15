package main

import (
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"

	"fiveleaf/internal/workspace"
	"fiveleaf/locales"
)

type fileOutline struct {
	tree        ui.OutlineState[int]
	scroll      ui.ScrollState
	selected    int
	current     int
	caret       int
	viewTop     float32
	reading     bool
	revision    uint64
	roots       []int
	children    map[int][]int
	labels      []string
	filter      string
	filtered    []int
	query       string
	searching   bool
	maximized   bool
	focusSearch bool
}

func (a *app) outlineEditor() *editor {
	doc := a.activeEditor()
	if doc == nil || doc.unread() || a.activeTab().diff != nil || doc.preview != nil && doc.preview.markdown == nil {
		return nil
	}
	return doc
}

func outlineEmpty(doc *editor) string {
	switch {
	case doc == nil:
		return locales.SymbolNoFile()
	case doc.symbols.pending || doc.unread():
		return locales.Loading()
	case doc.symbols.limited:
		return locales.OutlineLimited()
	case isMarkdown(doc.document):
		return locales.OutlineNoHeadings()
	default:
		return locales.OutlineNoSymbols()
	}
}

func (outline *fileOutline) refresh(cache *symbolCache) {
	if cache.revision != outline.revision && !cache.pending {
		closed := make(map[string]bool)
		for parent := range outline.children {
			if !outline.tree.Open.Has(parent) {
				closed[outline.labels[parent]] = true
			}
		}
		outline.tree.Open.Clear()
		outline.labels = cache.labels
		outline.roots = outline.roots[:0]
		outline.children = make(map[int][]int)
		for index, parent := range cache.parents {
			if parent < 0 {
				outline.roots = append(outline.roots, index)
			} else {
				outline.children[parent] = append(outline.children[parent], index)
				if !closed[cache.labels[parent]] {
					outline.tree.Open.Add(parent)
				}
			}
		}
		outline.revision, outline.current, outline.selected, outline.caret = cache.revision, -1, -1, -1
		outline.filter = "\x00"
	}
	if cache.pending {
		outline.filtered = nil
		return
	}
	if query := strings.TrimSpace(outline.query); query != outline.filter {
		outline.filter, outline.filtered = query, nil
		outline.selected = -1
		if query != "" {
			for _, match := range workspace.Fuzzy(cache.labels, query, 200) {
				outline.filtered = append(outline.filtered, match.Index)
			}
			if len(outline.filtered) != 0 {
				outline.selected = 0
			}
		}
	}
}

func (outline *fileOutline) follow(application *app, doc *editor) bool {
	reading := doc.preview != nil && doc.preview.markdown != nil
	top := doc.vscroll.Y
	if reading {
		top = doc.preview.markdown.sync.top
	}
	if doc.sel[1] == outline.caret && outline.viewTop == top && outline.reading == reading {
		return false
	}
	snap := doc.buf.Snapshot()
	line := snap.LineAt(min(doc.sel[1], snap.Len()))
	if reading {
		line = int(min(top, float32(snap.LineCount()-1)))
	} else if doc.sel[1] == outline.caret && doc.lastView.H > 0 {
		layout := application.geometry(doc, snap.LineCount())
		if layout.top(line+1) <= top || layout.top(line) >= top+doc.lastView.H {
			line = layout.at(top + 1)
		}
	}
	outline.caret, outline.viewTop, outline.reading = doc.sel[1], top, reading
	items := doc.symbols.symbols
	index := sort.Search(len(items), func(index int) bool { return items[index].Line > line }) - 1
	for index >= 0 && items[index].End > 0 && items[index].End <= line {
		index = doc.symbols.parents[index]
	}
	changed := outline.current != index
	outline.current = index
	return changed
}

func (a *app) outlineCrumb(context *ui.Context, column *column, tab *colTab, width float32, showCurrent bool) {
	doc := tab.ed
	if showCurrent && width > 440 && doc.outline != nil && doc.outline.revision == doc.symbols.revision && doc.symbols.version == doc.buf.Version() {
		doc.outline.follow(a, doc)
		if index := doc.outline.current; index >= 0 && index < len(doc.symbols.labels) {
			ui.Icon(context, iconChevronRight).FontSize(11).TextColor(a.pal.faint).Shrink(0)
			label := doc.symbols.labels[index]
			if parent := doc.symbols.parents[index]; parent >= 0 && label == doc.symbols.names[index] {
				label = doc.symbols.names[parent] + " › " + label
			}
			button := ui.ButtonBase(context.Key("outline-current")).MinWidth(0).Shrink(1).MaxWidth(width*0.36).Height(crumbsH-6).
				Label(locales.GoToScope(label)).Tooltip(label).Cursor(ui.CursorPointer).Radius(4).Padding(0, 4)
			if button.Hovered() || button.FocusVisible() {
				button.Background(a.pal.hover)
			}
			button.Children(func() {
				ui.Text(context, label).MinWidth(0).SingleLine().FontSize(a.pal.metricsOr().textBody).TextColor(a.pal.muted)
			})
			if button.Clicked() {
				a.activate(column, slices.Index(column.tabs, tab), true)
				a.navigateSymbol(doc, doc.symbols.symbols[index])
			}
		}
	}
	visible := a.root != "" && !a.window.SidebarClosed && a.window.SidebarView == "" && a.pluginSidebarView() == ""
	label := locales.OutlineToggle()
	if !visible {
		label = a.withKey(locales.SymbolLabel(), "go.symbol")
	}
	if a.iconButton(context.Key("outline-toggle"), iconListTree, label, visible && !a.window.OutlineClosed).Clicked() {
		a.activate(column, slices.Index(column.tabs, tab), true)
		if !visible {
			a.openQuick("@")
		} else {
			a.toggleOutline(doc)
		}
	}
}

func (a *app) toggleOutline(doc *editor) {
	a.window.OutlineClosed = !a.window.OutlineClosed
	if doc.outline != nil {
		doc.outline.maximized = false
	}
	a.settings.Changed()
}

func (a *app) fileOutline(context *ui.Context, doc *editor, available, width float32) {
	if doc.outline == nil {
		doc.outline = &fileOutline{current: -1, caret: -1, selected: -1}
	}
	outline := doc.outline
	palette := a.pal
	metrics := palette.metricsOr()
	headerHeight := metrics.row + 2*metrics.gap
	opened := !a.window.OutlineClosed
	maximum := max(headerHeight, available-100)
	height := a.window.OutlineHeight
	if height == 0 {
		height = min(320, available*0.42)
	}
	height = min(maximum, max(height, 112))
	panel := ui.Column(context.Key("file-outline").Key(doc.id)).FillWidth().MinWidth(0).MinHeight(0).Clip().BorderWidth(1, 0, 0, 0).BorderColor(palette.border)
	switch {
	case !opened:
		panel.Height(headerHeight).Shrink(0)
	case outline.maximized:
		panel.Grow(1)
	default:
		panel.Height(height).Shrink(0)
	}
	if opened {
		a.symbolsFor(doc)
		outline.refresh(&doc.symbols)
	}
	panel.Children(func() {
		ui.Row(context.Key("outline-bar")).FillWidth().MinWidth(0).Height(headerHeight).Shrink(0).Padding(2, metrics.inset, 0, metrics.inset).
			AlignItems(ui.Center).Gap(2).Children(func() {
			toggle := ui.ButtonBase(context.Key("heading")).Label(locales.FileOutline()).Expanded(opened).Grow(1).MinWidth(0).
				Height(headerHeight - 4).Justify(ui.Start).AlignItems(ui.Center).Gap(5).Cursor(ui.CursorPointer).KeepFocus()
			if opened && !doc.symbols.remote && !isMarkdown(doc.document) && !doc.symbols.limited {
				toggle.Tooltip(locales.OutlineLocal())
			}
			toggle.Children(func() {
				arrow := iconChevronRight
				if opened {
					arrow = iconChevronDown
				}
				ui.Icon(context, arrow).FontSize(12).TextColor(palette.muted).Shrink(0)
				a.sidebarHeading(context, locales.FileOutline()).MinWidth(0)
				if opened && doc.symbols.pending {
					ui.Spinner(context).Size(10, 10)
				} else if opened && width > 192 && len(doc.symbols.symbols) > 0 {
					ui.Text(context, strconv.Itoa(len(doc.symbols.symbols))).FontSize(10).FontFeatures("tnum").TextColor(palette.muted).SingleLine()
				}
			})
			if toggle.Clicked() {
				a.toggleOutline(doc)
			}
			if !opened {
				return
			}
			if a.iconButton(context, iconSearch, locales.OutlineSearch(), outline.searching).Clicked() {
				outline.searching = !outline.searching
				outline.focusSearch, outline.query = outline.searching, ""
			}
			if len(outline.children) > 0 && !outline.searching {
				expanded := outline.tree.Open.Len() > 0
				label, icon := locales.OutlineExpand(), iconChevronsRight
				if expanded {
					label, icon = locales.OutlineCollapse(), iconCollapse
				}
				if a.iconButton(context, icon, label, false).Clicked() {
					if expanded {
						outline.tree.Open.Clear()
					} else {
						for parent := range outline.children {
							outline.tree.Open.Add(parent)
						}
					}
				}
			}
			icon, label := iconMaximize, locales.OutlineMaximize()
			if outline.maximized {
				icon, label = iconMinimize, locales.OutlineRestore()
			}
			if a.iconButton(context, icon, label, false).Clicked() {
				outline.maximized = !outline.maximized
			}
		})
		if !opened {
			return
		}
		if !outline.maximized {
			a.splitter(context, edgeTop, func(delta float32) {
				a.window.OutlineHeight = clamp(height-delta, 112, max(112, maximum))
			})
		}
		a.outlineRows(context, doc, outline)
	})
}

func (a *app) outlineRows(context *ui.Context, doc *editor, outline *fileOutline) {
	palette := a.pal
	cache := &doc.symbols
	selected := -1
	if outline.searching {
		field := ui.TextInput(context.Key("filter"), &outline.query).Label(locales.OutlineSearch()).Placeholder(locales.OutlineSearch()).
			Margin(1, 9, 5, 9).MinWidth(0).Height(32).Radius(8).Shrink(0).FontSize(13)
		if outline.focusSearch {
			field.Focus()
			outline.focusSearch = false
		}
		if field.Shortcut(0, ui.KeyEscape) {
			outline.searching, outline.query = false, ""
			doc.focusNext = true
		}
		outline.refresh(cache)
		if len(outline.filtered) > 0 {
			moved := false
			pickerNavigate(field, &outline.selected, &moved, len(outline.filtered))
			if moved {
				outline.tree.List.ScrollIntoView(outline.selected)
			}
			if field.Submitted() {
				selected = outline.filtered[min(max(outline.selected, 0), len(outline.filtered)-1)]
			}
		}
	}
	changed := outline.follow(a, doc)
	roots := outline.roots
	if cache.pending {
		roots = nil
	} else if outline.filter != "" {
		roots = outline.filtered
	}
	if len(roots) == 0 {
		label := outlineEmpty(doc)
		if outline.filter != "" && len(cache.symbols) > 0 && !cache.pending {
			label = locales.SymbolNoMatches()
		}
		if label == locales.OutlineNoSymbols() {
			ui.Icon(context, iconListTree).FontSize(18).AlignSelf(ui.Center).Margin(14, 0, 0, 0).TextColor(palette.faint)
		}
		ui.Text(context, label).MinWidth(0).FillWidth().Padding(9, 14).FontSize(11.5).TextColor(palette.muted).TextAlign(ui.Center)
		return
	}
	tree := &outline.tree
	tree.List.Selected, tree.List.RoundRows, tree.Indent = &outline.selected, true, 13
	tree.List.Label = func(row int) string {
		if row >= 0 && row < tree.Rows() {
			if index := tree.Item(row); index >= 0 && index < len(cache.labels) {
				return cache.labels[index]
			}
		}
		return ""
	}
	children := func(index int) []int {
		if outline.filter != "" {
			return nil
		}
		return outline.children[index]
	}
	base := context.Theme()
	quiet := *base
	quiet.Accent, quiet.AccentText, quiet.SurfaceHover = sidebarTeal(palette).Alpha(0.10), palette.text, palette.hover
	context.SetTheme(&quiet)
	view := ui.Outline(context.Key("symbols"), tree, roots, children, func(index int) {
		symbol := cache.symbols[index]
		label := symbol.Name
		if outline.filter != "" {
			label = cache.labels[index]
		}
		row := ui.Row(context).Height(explorerRowH+3).Grow(1).MinWidth(0).AlignItems(ui.Center).Gap(6).Padding(0, 7, 0, 4).Radius(5).
			Label(cache.labels[index]).Tooltip(strings.TrimSpace(cache.labels[index] + " " + symbol.Detail)).Cursor(ui.CursorPointer)
		ink := palette.text
		if index == outline.current && outline.filter == "" {
			ink = legible(sidebarTeal(palette), palette.dark, palette.sidebarSurface())
			row.Background(ink.Alpha(0.12))
		}
		row.Children(func() {
			icon, color := a.symbolIcon(symbol.Kind)
			if symbol.Kind == "heading" {
				ui.Text(context, "H"+strconv.Itoa(len(symbol.Detail))).FontSize(10).FontWeight(600).TextColor(color).Shrink(0)
			} else {
				ui.Icon(context, icon).FontSize(13).TextColor(color).Shrink(0)
			}
			ui.Text(context, label).FontSize(12).MinWidth(0).Grow(1).SingleLine().TextColor(ink)
			ui.Text(context, strconv.Itoa(symbol.Line+1)).FontFeatures("tnum").FontSize(10).SingleLine().TextColor(palette.muted).Shrink(0)
		})
		if row.Clicked() {
			selected = index
		}
	}).Grow(1).MinHeight(0).MinWidth(0).Padding(0, 5, 6, 5).Gap(0).TrackScroll(&outline.scroll)
	context.SetTheme(base)
	if (view.Submitted() || view.Changed() && !view.FocusVisible()) && outline.selected >= 0 && outline.selected < tree.Rows() {
		selected = tree.Item(outline.selected)
	}
	if selected >= 0 {
		item := cache.symbols[selected]
		outline.selected = -1
		a.navigateSymbol(doc, item)
	} else if changed && outline.filter == "" && !tree.List.FocusWithin(context) {
		outline.selected = -1
		for row := range tree.Rows() {
			if tree.Item(row) == outline.current {
				tree.List.ScrollIntoView(row)
				break
			}
		}
	}
}

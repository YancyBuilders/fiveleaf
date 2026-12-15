package main

import (
	"encoding/json"
	"strings"

	"fiveleaf/internal/highlight"
	"fiveleaf/locales"
	"github.com/egoist/mygo/ui"
)

func inferLanguage(sample string) string {
	text := strings.TrimSpace(strings.TrimPrefix(sample, "\ufeff"))
	first, _, _ := strings.Cut(text, "\n")
	lower := strings.ToLower(text)
	switch {
	case strings.HasPrefix(text, "{") || strings.HasPrefix(text, "["):
		if json.Valid([]byte(text)) || strings.HasPrefix(strings.TrimSpace(text[1:]), `"`) && strings.Contains(text, `":`) {
			return "JSON"
		}
	case strings.HasPrefix(text, "#!"):
		for _, name := range []string{"python", "ruby", "node", "sh"} {
			if strings.Contains(first, name) {
				return map[string]string{"python": "Python", "ruby": "Ruby", "node": "JavaScript", "sh": "Bash"}[name]
			}
		}
	case strings.HasPrefix(lower, "<!doctype html"), strings.HasPrefix(lower, "<html"), strings.HasPrefix(lower, "<div"):
		return "HTML"
	case strings.HasPrefix(text, "<?xml"):
		return "XML"
	case strings.HasPrefix(text, "<?php"):
		return "PHP"
	case strings.HasPrefix(text, "package ") && !strings.Contains(first, ";"), strings.HasPrefix(text, "func "):
		return "Go"
	case strings.HasPrefix(text, "def "), strings.HasPrefix(text, "from ") && strings.Contains(first, " import "), strings.HasPrefix(text, "import ") && !strings.ContainsAny(first, "\"';{}") && !strings.Contains(first, " from "):
		return "Python"
	case strings.HasPrefix(text, "public class "), strings.HasPrefix(text, "import java."):
		return "Java"
	case strings.HasPrefix(text, "#include"):
		if strings.Contains(text, "std::") || strings.Contains(text, "<iostream>") {
			return "C++"
		}
		return "C"
	case strings.HasPrefix(text, "fn "), strings.HasPrefix(text, "use std::"):
		return "Rust"
	case strings.HasPrefix(text, "interface "), strings.HasPrefix(text, "export interface "):
		return "TypeScript"
	case strings.HasPrefix(text, "const "), strings.HasPrefix(text, "let "), strings.HasPrefix(text, "function "), strings.HasPrefix(text, "console.log("), strings.Contains(first, " from ") && strings.HasPrefix(text, "import "):
		return "JavaScript"
	case strings.HasPrefix(lower, "select ") && strings.Contains(lower, " from "), strings.HasPrefix(lower, "create table "), strings.HasPrefix(lower, "insert into "):
		return "SQL"
	case strings.HasPrefix(text, "# "), strings.HasPrefix(text, "## "), strings.HasPrefix(text, "```"):
		return "markdown"
	case strings.Contains(first, ":") && (strings.Contains(text, "\n  ") || strings.Contains(text, "\n- ")):
		return "YAML"
	}
	return ""
}

func (a *app) refreshLanguage(doc *document) {
	name := doc.languageOverride
	path := doc.path
	if path == "" {
		path = doc.title
	}
	lexer := highlight.Lexer(path)
	if name == "" && doc.path == "" {
		snap := doc.buf.Snapshot()
		doc.languageVersion = snap.Version()
		if lexer == nil {
			name = inferLanguage(snap.Slice(0, min(8192, snap.Len())))
		}
	}
	if name != "" {
		lexer = highlight.ByName(name)
	}
	if doc.hl != nil {
		if highlight.Name(doc.hl.Lexer()) == highlight.Name(lexer) {
			return
		}
		doc.hl.Close()
	}
	notify := a.invalidate
	if doc.shared != nil {
		notify = doc.shared.invalidate
	}
	doc.hl = highlight.New(lexer, notify)
	for _, view := range doc.views {
		view.colors = colorCache{}
	}
}

func (a *app) languageMenu(menu *ui.Menu, doc *document) {
	choose := func(label, name string) {
		if menu.Item(label).Checked(doc.languageOverride == name).Chosen() {
			doc.languageOverride = name
			a.refreshLanguage(doc)
			a.invalidate()
		}
	}
	choose(locales.RailColorAuto(), "")
	choose("Plain Text", "Plain Text")
	menu.Separator()
	for _, name := range []string{"Go", "Python", "JavaScript", "TypeScript", "JSON", "YAML", "TOML", "Markdown", "HTML", "XML", "CSS", "SQL", "Bash", "Java", "C", "C++", "Rust", "Ruby", "PHP", "Swift", "Kotlin", "Lua", "Vue"} {
		choose(name, name)
	}
}

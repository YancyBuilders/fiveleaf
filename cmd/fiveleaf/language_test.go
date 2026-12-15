package main

import (
	"testing"

	"fiveleaf/internal/highlight"
	"fiveleaf/locales"
)

func TestUntitledLanguageSelection(t *testing.T) {
	hs := newHarness(t, true)
	hs.a.newFile()
	hs.settle()
	doc := hs.a.activeEditor()
	doc.buf.Set(`{"name":"你好"}`)
	check := func(want string) {
		t.Helper()
		hs.settle()
		if got := highlight.DisplayName(doc.hl.Lexer()); got != want {
			t.Fatalf("language %q, want %q", got, want)
		}
	}
	selectMode := func(name string) {
		t.Helper()
		if err := hs.tt.Click(locales.FileProperties()); err != nil {
			t.Fatal(err)
		}
		if err := hs.tt.ChooseMenuItem(locales.MenuLanguage(), name); err != nil {
			t.Fatal(err)
		}
	}
	check("JSON")
	doc.buf.Set("def hello():\n    pass")
	check("Python")
	selectMode("Go")
	check("Go")
	doc.buf.Set("# Heading")
	check("Go")
	selectMode("Plain Text")
	check("Plain Text")
	selectMode(locales.RailColorAuto())
	check("Markdown")
}

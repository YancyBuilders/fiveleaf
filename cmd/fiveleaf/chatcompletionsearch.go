package main

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"fiveleaf/internal/workspace"
)

type projectFileSearch struct {
	query, matched string
	index          int
	moved          bool
	files          []string
	results        []workspace.Match
}

func (picker *projectFileSearch) filter(files []string) {
	if picker.matched == picker.query && len(files) == len(picker.files) && (len(files) == 0 || &files[0] == &picker.files[0]) {
		return
	}
	picker.files, picker.matched = files, picker.query
	picker.results = workspace.Fuzzy(files, picker.query, 60)
	picker.index, picker.moved = 0, true
}

func completionAliasRune(char rune) bool {
	return unicode.IsLetter(char) || unicode.IsNumber(char) || strings.ContainsRune("_:-.", char)
}

func meetingAtBoundary(before rune) bool {
	return !(before < utf8.RuneSelf && (completionAliasRune(before) || before == '+' || before == '@'))
}

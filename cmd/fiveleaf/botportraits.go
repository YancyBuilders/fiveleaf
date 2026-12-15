package main

import (
	"embed"
	"strings"

	"github.com/egoist/mygo/ui"
)

//go:embed botportraits/*.svg
var portraitFiles embed.FS

var botPortraits = func() map[string]*ui.SVG {
	entries, err := portraitFiles.ReadDir("botportraits")
	if err != nil {
		panic(err)
	}
	portraits := make(map[string]*ui.SVG, len(entries))
	for _, entry := range entries {
		data, err := portraitFiles.ReadFile("botportraits/" + entry.Name())
		if err != nil {
			panic(err)
		}
		portraits[strings.TrimSuffix(entry.Name(), ".svg")] = ui.MustParseSVG(data)
	}
	return portraits
}()

func builtinPortrait(key string) *ui.SVG {
	key = strings.TrimPrefix(key, "preset:")
	key = strings.TrimPrefix(key, "roundtable:")
	return botPortraits[key]
}

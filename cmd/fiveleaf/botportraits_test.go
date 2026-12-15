package main

import (
	"strings"
	"testing"

	"fiveleaf/internal/roundtable"
	"fiveleaf/internal/settings"
	"github.com/egoist/mygo/ui"
)

func TestBuiltinBotPortraitsMatchSharedRoles(t *testing.T) {
	if len(botPortraits) != 8 {
		t.Fatalf("portraits = %d, want 8", len(botPortraits))
	}
	for _, builtin := range roundtable.BuiltinRoles() {
		portrait := botPortraits[builtin.Key]
		if portrait == nil {
			t.Fatalf("missing portrait for %s", builtin.Key)
		}
		if width, height := portrait.Size(); width != 64 || height != 64 {
			t.Fatalf("%s portrait is %gx%g", builtin.Key, width, height)
		}
		key := portraitKeyForRole(builtin.ID)
		if botPortraits[strings.TrimPrefix(key, "preset:")] == nil {
			t.Fatalf("%s roundtable identity does not resolve to its portrait", builtin.ID)
		}
	}
	for _, preset := range agentRolePresets {
		if builtin, ok := roundtable.BuiltinRoleByKey(preset.id); ok {
			if preset.prompt() != builtin.Prompt || preset.name() == "" {
				t.Fatalf("preset %s does not share its canonical prompt and name", preset.id)
			}
			if collaborationPreset(preset).prompt() != builtin.Prompt {
				t.Fatalf("roundtable %s appended a divergent prompt", preset.id)
			}
		}
	}
	for _, preset := range agentRolePresets {
		if preset.id == "deploy" {
			t.Fatal("deployment preset is still offered")
		}
	}
}

func TestBotPromptOverrideKeepsAvatarAndDoesNotChangeDefaults(t *testing.T) {
	custom := "My saved role prompt"
	override := settings.AgentRoleOverride{Prompt: &custom}
	if got := override.Resolve("local", builtinPrompt("plan")); got.Prompt != custom {
		t.Fatalf("saved prompt was overwritten: %q", got.Prompt)
	}
	if botPortraits["plan"] == nil || botPortraits["plan"] == botPortraits["review"] {
		t.Fatal("saved override replaced the role portrait")
	}
}

func TestBuiltinPortraitRendersOriginalColors(t *testing.T) {
	const size = 64
	view := func(c *ui.Context) {
		botPortrait(c, darkPal, iconComment, "preset:plan", size)
	}
	tt := ui.NewTester(view, size, size)
	tt.Frame()
	image := tt.Image()
	colors := map[[3]uint8]bool{}
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			r, g, b, a := image.At(x, y).RGBA()
			if a >= 0xffff {
				colors[[3]uint8{uint8(r >> 8), uint8(g >> 8), uint8(b >> 8)}] = true
			}
		}
	}
	if len(colors) < 4 {
		t.Fatalf("portrait rendered in %d colors; expected the colored illustration", len(colors))
	}
}

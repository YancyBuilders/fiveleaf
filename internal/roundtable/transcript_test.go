package roundtable

import "testing"

func TestLegacyPiAnswer(t *testing.T) {
	banner := "pi v1.5.2\n---\n\n## Skills\n- /example/.agents/skills/review/SKILL.md\n\n## Extensions\n- /example/.pi/agent/extensions/topic.ts\n"
	for input, want := range map[string]string{
		banner + "- /repo/main.go\n- /repo/plan.md": "- /repo/main.go\n- /repo/plan.md",
		banner + "@Reviewer review the plan":        "@Reviewer review the plan",
		banner:                                      "", "## Skills\n- Keep this list": "## Skills\n- Keep this list",
		"pi v1.5.2\n---\n\n## Skills\n- This is my answer": "pi v1.5.2\n---\n\n## Skills\n- This is my answer",
		"pi v1.5.2 was released":                           "pi v1.5.2 was released",
	} {
		if got := legacyPiAnswer(input); got != want {
			t.Errorf("clean %q = %q, want %q", input, got, want)
		}
	}
}

func TestVisibleAnswerDropsToolCallDump(t *testing.T) {
	dump := `<tool_calls:1><tool_call:1>read_paths<arg_key:1>paths</arg_key:1>["docs/a.md"]</tool_call:1></tool_calls:1>`
	if got := visibleAnswer(dump); got != "" {
		t.Fatalf("tool dump = %q, want empty", got)
	}
	if got := visibleAnswer(`<tool_calls><tool_call>read_paths<arg_key>paths</arg_key>["docs/a.md"]</tool_call></tool_calls>`); got != "" {
		t.Fatalf("unqualified tool dump = %q, want empty", got)
	}
	if got := visibleAnswer("  \n" + dump + "\n"); got != "" {
		t.Fatalf("padded tool dump = %q, want empty", got)
	}
	if got := visibleAnswer("The heading is alpha.\n" + dump); got == "" {
		t.Fatal("prose before a tool dump was discarded")
	}
	if got := visibleAnswer("Plain answer"); got != "Plain answer" {
		t.Fatalf("plain answer = %q", got)
	}
}

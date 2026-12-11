package roundtable

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAcceptanceRunsExistsAndCommand(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "report.md"), []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	checks := []Acceptance{
		{ID: "exists", Check: CheckExists, Deliverable: "report"},
		{ID: "true", Check: CheckCommand, Command: "true"},
		{ID: "false", Check: CheckCommand, Command: "false"},
	}
	results := RunAcceptance(t.Context(), root, checks, []Deliverable{{ID: "report", Path: "report.md"}})
	if len(results) != 3 || !results[0].Passed || !results[1].Passed || results[2].Passed {
		t.Fatalf("results = %+v", results)
	}
}

func TestAcceptanceMissingFileFails(t *testing.T) {
	results := RunAcceptance(t.Context(), t.TempDir(), []Acceptance{
		{ID: "exists", Check: CheckExists, Deliverable: "missing"},
	}, []Deliverable{{ID: "missing", Path: "missing.md"}})
	if len(results) != 1 || results[0].Passed {
		t.Fatalf("results = %+v", results)
	}
}

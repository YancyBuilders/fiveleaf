package roundtable

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"fiveleaf/internal/procgroup"
)

// AcceptanceResult is the evidence for one check. stdout/stderr are bounded so
// a failing command cannot flood the plan view.
type AcceptanceResult struct {
	CheckID string `json:"checkId"`
	Passed  bool   `json:"passed"`
	Detail  string `json:"detail,omitempty"`
}

const (
	AcceptanceCommandTimeout = 2 * time.Minute
	AcceptanceOutputBytes    = 16 << 10
)

// RunAcceptance executes exists, command and manual checks. Manual checks
// always pass here; they are the reviewer's stated conclusion, not a command.
func RunAcceptance(ctx context.Context, root string, checks []Acceptance, files []Deliverable) []AcceptanceResult {
	byID := map[string]Deliverable{}
	for _, file := range files {
		byID[file.ID] = file
	}
	results := make([]AcceptanceResult, 0, len(checks))
	for _, check := range checks {
		switch check.Check {
		case CheckExists:
			target := check.Deliverable
			if file, ok := byID[target]; ok {
				target = file.Path
			}
			path := target
			if !filepath.IsAbs(path) {
				path = filepath.Join(root, path)
			}
			info, err := os.Stat(path)
			if err != nil {
				results = append(results, AcceptanceResult{CheckID: check.ID, Detail: err.Error()})
			} else if info.IsDir() {
				results = append(results, AcceptanceResult{CheckID: check.ID, Detail: "path is a directory"})
			} else {
				results = append(results, AcceptanceResult{CheckID: check.ID, Passed: true, Detail: filepath.ToSlash(target)})
			}
		case CheckCommand:
			results = append(results, runAcceptanceCommand(ctx, root, check))
		default:
			results = append(results, AcceptanceResult{CheckID: check.ID, Passed: true, Detail: check.Text})
		}
	}
	return results
}

func runAcceptanceCommand(ctx context.Context, root string, check Acceptance) AcceptanceResult {
	command := strings.TrimSpace(check.Command)
	if command == "" {
		return AcceptanceResult{CheckID: check.ID, Detail: "command is empty"}
	}
	call, cancel := context.WithTimeout(ctx, AcceptanceCommandTimeout)
	defer cancel()
	cmd := exec.CommandContext(call, "/bin/sh", "-c", command)
	cmd.Dir = root
	procgroup.Prepare(cmd)
	cmd.Cancel = func() error { return procgroup.Stop(cmd) }
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	_ = procgroup.Stop(cmd)
	detail := strings.TrimSpace(string(out))
	if len(detail) > AcceptanceOutputBytes {
		detail = detail[len(detail)-AcceptanceOutputBytes:]
	}
	result := AcceptanceResult{CheckID: check.ID, Passed: err == nil, Detail: detail}
	if err != nil {
		if errors.Is(call.Err(), context.DeadlineExceeded) {
			result.Detail = fmt.Sprintf("timed out: %s", command)
		} else if result.Detail == "" {
			result.Detail = err.Error()
		}
	}
	return result
}

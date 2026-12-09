//go:build !windows

package main

import (
	"os/exec"

	"fiveleaf/internal/procgroup"
)

func stopProgramProcess(cmd *exec.Cmd) { _ = procgroup.Stop(cmd) }

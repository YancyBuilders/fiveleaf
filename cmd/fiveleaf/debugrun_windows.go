package main

import (
	"context"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

func stopProgramProcess(cmd *exec.Cmd) {
	// A tool such as go run can be waiting on the real program to exit.
	if dir, err := windows.GetSystemDirectory(); err == nil {
		var stopped bool
		// Hold the handle so the PID cannot be recycled if the program exits on its own.
		_ = cmd.Process.WithHandle(func(uintptr) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			kill := exec.CommandContext(ctx, filepath.Join(dir, "taskkill.exe"), "/PID", strconv.Itoa(cmd.Process.Pid), "/T", "/F")
			kill.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			stopped = kill.Run() == nil
		})
		if stopped {
			return
		}
	}
	_ = cmd.Process.Kill()
}

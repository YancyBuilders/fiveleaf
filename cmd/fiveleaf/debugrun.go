package main

import (
	"cmp"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"fiveleaf/internal/procgroup"
	"fiveleaf/internal/remote"
	"fiveleaf/internal/vfs"
	"fiveleaf/locales"
)

type programRun struct {
	debug  *debugState
	ctx    context.Context
	cancel context.CancelFunc
}

func (a *app) programRoot(file string) string {
	if a.root == "" || remote.HostOf(a.root) != remote.HostOf(file) {
		return filepath.Dir(file)
	}
	return a.root
}

func resolvedProgramRoot(root string) string {
	if !remote.Is(root) {
		if resolved, err := filepath.EvalSymlinks(root); err == nil {
			return resolved
		}
	}
	return root
}

func (a *app) runProgram() {
	doc := a.activeEditor()
	if a.debug.busy() {
		return
	}
	if doc == nil || doc.path == "" {
		a.fail("%s", locales.DebugRunNeedsFile())
		return
	}
	file, language := doc.path, languageOf(doc.document)
	if remote.Is(file) {
		a.fail("%s", locales.DebugRunRemote())
		return
	}
	root := a.programRoot(file)
	workspace := debugWorkspace{root: root, file: file}
	if plugins != nil && (language == "c" || language == "cpp" || language == "c++") {
		if provider := plugins.reg.Plugin(xmakePluginName); provider != nil {
			workspace.settings = plugins.commandSettings(provider)
		}
	}
	d := &a.debug
	ctx, cancel := context.WithCancel(context.Background())
	run := &programRun{debug: d, ctx: ctx, cancel: cancel}
	d.mu.Lock()
	d.program, d.status, d.output = run, locales.DebugStarting(), ""
	d.beginConsole(file)
	d.mu.Unlock()
	a.showDebug()
	a.invalidate()
	go func() {
		resolved := resolvedProgramRoot(root)
		workspace.root, workspace.file = resolved, debugRebasePath(file, root, resolved)
		err := run.execute(workspace, language)
		a.post(func() { a.endProgramRun(run, err) })
	}()
}

func (w debugWorkspace) programCommand(ctx context.Context, language string) (*exec.Cmd, error) {
	file, dir := w.file, filepath.Dir(w.file)
	switch language {
	case "c", "cpp", "c++":
		target, err := w.buildXMakeTarget(ctx)
		if err != nil {
			return nil, err
		}
		dir := cmp.Or(target.Cwd, w.root)
		return vfs.Command(dir, envList(target.Env), nil, target.Program, target.Args...)
	case "go":
		return vfs.Command(dir, nil, nil, "go", "run", goRunTarget(w.file))
	case "python":
		python := "python3"
		if runtime.GOOS == "windows" {
			python = "python"
		}
		return vfs.Command(dir, nil, nil, python, "-u", file)
	case "javascript", "typescript":
		return vfs.Command(dir, nil, nil, "node", file)
	case "rust":
		return vfs.Command(dir, nil, nil, "cargo", "run")
	default:
		return nil, errors.New(locales.DebugRunUnsupported(language))
	}
}

func goRunTarget(file string) string {
	for dir := filepath.Dir(file); ; dir = filepath.Dir(dir) {
		if info, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && info.Mode().IsRegular() {
			return "."
		}
		if filepath.Dir(dir) == dir {
			return file
		}
	}
}

func (run *programRun) execute(workspace debugWorkspace, language string) error {
	cmd, err := workspace.programCommand(run.ctx, language)
	if err != nil {
		return err
	}
	if err := run.ctx.Err(); err != nil {
		return err
	}
	procgroup.Prepare(cmd)
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = run, run, time.Second
	if err := cmd.Start(); err != nil {
		return err
	}
	stopped := make(chan struct{})
	stop := context.AfterFunc(run.ctx, func() {
		stopProgramProcess(cmd)
		close(stopped)
	})
	d := run.debug
	d.mu.Lock()
	if d.program == run && run.ctx.Err() == nil {
		d.status = locales.DebugRunning()
	}
	d.mu.Unlock()
	d.app.invalidate()
	err = cmd.Wait()
	if !stop() {
		<-stopped
	}
	if errors.Is(err, exec.ErrWaitDelay) && cmd.ProcessState.Success() {
		return nil
	}
	return err
}

func (run *programRun) Write(p []byte) (int, error) {
	const outputLimit = 64 << 10
	d := run.debug
	d.mu.Lock()
	current := d.program == run
	if current {
		d.output += string(p)
		if start := len(d.output) - outputLimit; start > 0 {
			for start < len(d.output) && !utf8.RuneStart(d.output[start]) {
				start++
			}
			d.output = strings.Clone(d.output[start:])
		}
	}
	d.mu.Unlock()
	if current {
		d.app.invalidate()
	}
	return len(p), nil
}

func (a *app) endProgramRun(run *programRun, err error) {
	defer run.cancel()
	d := &a.debug
	d.mu.Lock()
	if d.program != run {
		d.mu.Unlock()
		return
	}
	var status, failure string
	var exited *exec.ExitError
	switch {
	case run.ctx.Err() != nil:
		status = locales.DebugStopped()
	case err == nil:
		status = locales.DebugRunExited("0")
	case errors.As(err, &exited) && exited.ExitCode() >= 0:
		status = locales.DebugRunExited(strconv.Itoa(exited.ExitCode()))
	default:
		failure = locales.DebugRunFailed(err.Error())
		status = failure
	}
	if d.output != "" && !strings.HasSuffix(d.output, "\n") {
		d.output += "\n"
	}
	d.program, d.status = nil, locales.DebugStopped()
	d.ended = time.Now()
	d.output += status
	d.mu.Unlock()
	if failure != "" {
		a.fail("%s", failure)
	}
	a.invalidate()
}

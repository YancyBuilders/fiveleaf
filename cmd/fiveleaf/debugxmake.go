package main

import (
	"bytes"
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"fiveleaf/internal/plugin"
	"fiveleaf/internal/procgroup"
	"fiveleaf/internal/remote"
	"fiveleaf/internal/vfs"
)

//go:embed debugxmake.lua
var xmakeTargetScript string

const (
	xmakePluginName   = "debug-cpp"
	xmakeTargetPrefix = "FIVELEAF_XMAKE_TARGET="
)

type xmakeDebugTarget struct {
	Name    string            `json:"name"`
	Program string            `json:"program"`
	Cwd     string            `json:"cwd"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
}

func isXMakeAdapter(provider *plugin.Plugin, adapter *plugin.DebugAdapterContrib) bool {
	return provider != nil && adapter != nil && provider.Bundled && provider.Name == xmakePluginName && adapter.ID == "debug-cpp.lldb"
}

func (w debugWorkspace) xmakeSetting(key string) (string, error) {
	var value string
	if raw := w.settings.value(key); len(raw) > 0 && json.Unmarshal(raw, &value) != nil {
		return "", fmt.Errorf("C and C++ Debugger setting %q must be a string", key)
	}
	return strings.TrimSpace(value), nil
}

func (w debugWorkspace) resolveXMake(ctx context.Context, launch *debugLaunch) error {
	lldb, err := w.xmakeSetting("lldb")
	if err != nil {
		return err
	}
	launch.Command, err = xmakeDebugTool(ctx, w.root, cmp.Or(lldb, "lldb-dap"))
	if err != nil {
		return err
	}
	chosen, err := w.buildXMakeTarget(ctx)
	if err != nil {
		return err
	}
	launch.Launch["program"] = chosen.Program
	if chosen.Cwd != "" {
		launch.Launch["cwd"] = chosen.Cwd
	}
	if len(chosen.Args) > 0 {
		launch.Launch["args"] = chosen.Args
	}
	if len(chosen.Env) > 0 {
		launch.Launch["env"] = chosen.Env
	}
	return nil
}

func (w debugWorkspace) buildXMakeTarget(ctx context.Context) (xmakeDebugTarget, error) {
	var chosen xmakeDebugTarget
	var xmake, target, program string
	for key, value := range map[string]*string{"xmake": &xmake, "target": &target, "program": &program} {
		setting, err := w.xmakeSetting(key)
		if err != nil {
			return chosen, err
		}
		*value = setting
	}
	if program != "" {
		if remote.Is(w.root) {
			if !path.IsAbs(program) {
				program = path.Join(hostPath(w.root), program)
			}
		} else if !filepath.IsAbs(program) {
			program = filepath.Join(w.root, program)
		}
		return xmakeDebugTarget{Program: program}, checkXMakeProgram(w.root, program)
	}

	root, err := w.xmakeRoot()
	if err != nil {
		return chosen, err
	}
	xmake, err = xmakeDebugTool(ctx, root, cmp.Or(xmake, "xmake"))
	if err != nil {
		return chosen, err
	}
	if _, err := runXMake(ctx, root, xmake, nil, "f", "-m", "debug", "-y"); err != nil {
		return chosen, err
	}
	input, err := json.Marshal(map[string]string{"file": hostPath(w.file), "target": target})
	if err != nil {
		return chosen, err
	}
	output, err := runXMake(ctx, root, xmake, input, "lua", "-y", "-c", xmakeTargetScript)
	if err != nil {
		return chosen, err
	}
	var payload string
	for line := range strings.Lines(output) {
		if data, ok := strings.CutPrefix(line, xmakeTargetPrefix); ok {
			payload = data
		}
	}
	if payload != "" {
		if err := json.Unmarshal([]byte(payload), &chosen); err != nil {
			return chosen, fmt.Errorf("read XMake target: %w", err)
		}
	}
	if chosen.Name == "" || chosen.Program == "" {
		return chosen, errors.New("XMake did not report a runnable target")
	}
	if _, err := runXMake(ctx, root, xmake, nil, "build", "-y", "--", chosen.Name); err != nil {
		return chosen, err
	}
	return chosen, checkXMakeProgram(root, chosen.Program)
}

func (w debugWorkspace) xmakeRoot() (string, error) {
	root, dir := filepath.Clean(w.root), filepath.Dir(w.file)
	if relative, err := filepath.Rel(root, dir); err != nil || !filepath.IsLocal(relative) {
		dir = root
	}
	for {
		file := filepath.Join(dir, "xmake.lua")
		info, err := vfs.Stat(file)
		if err == nil && info.Mode().IsRegular() {
			return dir, nil
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if dir == root {
			return "", errors.New("open a folder with xmake.lua or set program in the C and C++ Debugger settings")
		}
		dir = filepath.Dir(dir)
	}
}

func checkXMakeProgram(root, program string) error {
	info, err := vfs.Stat(remote.On(root, program))
	if err != nil {
		return fmt.Errorf("open executable %q: %w", program, err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("the executable %q must be a file", program)
	}
	return nil
}

func xmakeDebugTool(ctx context.Context, root, command string) (string, error) {
	if remote.Is(root) {
		if strings.Contains(command, "/") && !path.IsAbs(command) {
			command = path.Join(hostPath(root), command)
		}
		return command, nil
	}
	if strings.ContainsAny(command, `/\`) && !filepath.IsAbs(command) {
		command = filepath.Join(root, command)
	}
	if found, err := exec.LookPath(command); err == nil {
		return found, nil
	}
	if command == "lldb-dap" && runtime.GOOS == "darwin" {
		probe, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if output, err := exec.CommandContext(probe, "/usr/bin/xcrun", "--find", command).Output(); err == nil {
			if found, err := exec.LookPath(strings.TrimSpace(string(output))); err == nil {
				return found, nil
			}
		}
	}
	if command == "xmake" {
		var candidates []string
		if home, err := os.UserHomeDir(); err == nil {
			candidates = append(candidates, filepath.Join(home, ".local", "bin", command))
		}
		if runtime.GOOS == "darwin" {
			candidates = append(candidates, "/opt/homebrew/bin/xmake", "/usr/local/bin/xmake")
		}
		for _, candidate := range candidates {
			if found, err := exec.LookPath(candidate); err == nil {
				return found, nil
			}
		}
	}
	return "", fmt.Errorf("cannot find %q on this machine. Install it or set its path in the C and C++ Debugger settings", command)
}

func runXMake(ctx context.Context, root, executable string, input []byte, args ...string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	cmd, err := vfs.Command(root, []string{"COLORTERM=nocolor"}, bytes.NewReader(input), executable, args...)
	if err != nil {
		return "", err
	}
	procgroup.Prepare(cmd)
	var output limitedBuffer
	cmd.Stdout, cmd.Stderr = &output, &output
	cmd.WaitDelay = time.Second
	if err := cmd.Start(); err != nil {
		return "", err
	}
	stop := context.AfterFunc(ctx, func() { _ = procgroup.Stop(cmd) })
	err = cmd.Wait()
	stop()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	// XMake can exit successfully before a background helper closes the output pipes.
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return "", fmt.Errorf("xmake %s: %w\n%s", args[0], err, strings.TrimSpace(output.String()))
	}
	return output.String(), nil
}

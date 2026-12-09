package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"fiveleaf/internal/dap"
	"fiveleaf/internal/plugin"
	"fiveleaf/internal/remote"
	"fiveleaf/locales"
)

func TestDebugDelveRepeatedBreakpoint(t *testing.T) {
	if _, err := exec.LookPath("dlv"); err != nil || testing.Short() {
		t.Skip("requires a real Delve adapter")
	}
	h := newHarness(t, false)
	a, d := h.a, &h.a.debug
	host := withPlugins(h, nil)
	a.settings.Plugins = map[string]json.RawMessage{"debug-go": json.RawMessage(`{"enabled":true}`)}
	host.syncPrefs()
	installCatalogFixtures(h, host, "debug-go")
	file := writeLayoutFile(t, h.root, "main.go", "package main\nfunc fib(n int) int {\nif n < 2 {\nreturn n\n}\nreturn fib(n-1) + fib(n-2)\n}\nfunc main() { for i := range 3 { println(fib(i)) } }\n")
	writeLayoutFile(t, h.root, "go.mod", "module debugrepeat\n\ngo 1.24\n")
	a.openFile(file, true)
	h.settle()
	a.toggleBreakpointAt(file, 2)
	a.showDebug()
	h.settle()
	click := func(label string) {
		t.Helper()
		if err := h.tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	click(locales.DebugStart())
	t.Cleanup(a.debugStop)
	h.untilLong("the first breakpoint", func() bool {
		return d.stopped != nil && d.pausedLine(file) == 2 && d.variablesFor.stop == d.stopped &&
			slices.ContainsFunc(d.vars, func(v dapVariable) bool { return v.Name == "n" && v.Value == "0" })
	})
	resume := func(label string, line int, n string) {
		t.Helper()
		before := d.stopped
		click(label)
		h.untilLong("new source frame and locals", func() bool {
			return d.stopped != before && d.pausedLine(file) == line-1 && d.variablesFor.stop == d.stopped &&
				slices.ContainsFunc(d.vars, func(v dapVariable) bool { return v.Name == "n" && v.Value == n })
		})
		if slices.ContainsFunc(d.vars, func(v dapVariable) bool { return v.Name == "~r0" }) {
			t.Errorf("compiler-generated ~r0 was visible on line %d", line)
		}
	}
	resume(locales.DebugNextBreakpoint(), 3, "1")
	h.settle()
	if _, ok := h.tt.Find(locales.DebugBreakpointHits(2)); !ok {
		t.Error("the second hit on the same source line was not shown")
	}
	a.window.SidebarWidth = 160
	h.settle()
	hit, seen := h.tt.Find(locales.DebugBreakpointHits(2))
	finish, finishSeen := h.tt.Find(locales.DebugFinish())
	if !seen || !finishSeen || hit.X < finish.X+finish.W || hit.Y < finish.Y || hit.Y+hit.H > finish.Y+finish.H || hit.W < 20 {
		t.Errorf("the hit count %v did not fit beside the finish button %v", hit, finish)
	}
	resume(locales.DebugStepOver(), 4, "1")
	h.settle()
	if ed := a.activeEditor(); ed == nil || ed.buf.Snapshot().LineAt(ed.sel[1]) != 3 {
		t.Error("the caret did not follow the stepped frame to line 4")
	}
	click(locales.DebugFinish())
	h.untilLong("the finished program's output and natural exit", func() bool {
		d.mu.Lock()
		output := d.output
		d.mu.Unlock()
		return !d.active() && strings.Contains(output, "0\n1\n1\n")
	})
	if !d.hasBreakpoint(file, 2) {
		t.Error("running to end removed the editor's breakpoint")
	}
	if len(a.errors) > 0 {
		t.Errorf("finishing raised errors: %v", a.errors)
	}
	click(locales.DebugStart())
	h.untilLong("the next session to stop at the saved breakpoint", func() bool {
		return d.stopped != nil && d.pausedLine(file) == 2
	})
}

func TestDebugDelveRunsToEndWithoutBreakpoints(t *testing.T) {
	if _, err := exec.LookPath("dlv"); err != nil || testing.Short() {
		t.Skip("requires a real Delve adapter")
	}
	h := newHarness(t, false)
	a, d := h.a, &h.a.debug
	host := withPlugins(h, nil)
	a.settings.Plugins = map[string]json.RawMessage{"debug-go": json.RawMessage(`{"enabled":true}`)}
	host.syncPrefs()
	installCatalogFixtures(h, host, "debug-go")
	file := writeLayoutFile(t, h.root, "main.go", "package main\nfunc main() { for i := range 3 { println(i) } }\n")
	writeLayoutFile(t, h.root, "go.mod", "module debugfinish\n\ngo 1.24\n")
	a.openFile(file, true)
	h.settle()
	a.showDebug()
	h.settle()
	if err := h.tt.Click(locales.DebugStart()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.debugStop)
	h.untilLong("the program to finish without an entry pause", func() bool {
		d.mu.Lock()
		output := d.output
		d.mu.Unlock()
		return !d.active() && strings.Contains(output, "0\n1\n2\n")
	})
	if len(a.errors) > 0 {
		t.Errorf("auto-continue raised errors: %v", a.errors)
	}
}

func TestDebugRunGoPackageWithoutAdapter(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("requires Go")
	}
	h := newHarness(t, false)
	a, d := h.a, &h.a.debug
	withPlugins(h, nil)
	module := filepath.Join(h.root, "go module")
	packageDir := filepath.Join(module, "cmd", "app")
	writeLayoutFile(t, module, "go.mod", "module example.org/debugrun\n\ngo 1.24\n")
	writeLayoutFile(t, packageDir, "message.go", "package main\nfunc message() string { return \"from sibling file\" }\n")
	source := writeLayoutFile(t, packageDir, "main.go", `package main
import ("fmt"; "os"; "time")
func main() {
    fmt.Println("run stdout", message())
    fmt.Fprintln(os.Stderr, "run stderr")
    deadline := time.Now().Add(25*time.Second)
    for time.Now().Before(deadline) {
        if _, err := os.Stat("allow-exit"); err == nil { return }
        time.Sleep(10*time.Millisecond)
    }
    os.Exit(2)
}
`)
	a.openFile(source, true)
	h.settle()
	a.toggleBreakpointAt(source, 3)
	a.showDebug()
	h.settle()
	click := func(label string) {
		t.Helper()
		if err := h.tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	output := func() string {
		d.mu.Lock()
		defer d.mu.Unlock()
		return d.output
	}
	waitRunning := func() {
		t.Helper()
		h.untilLong("both streams from the running Go package", func() bool {
			if d.active() || d.pausedLine(source) != -1 {
				t.Fatal("running a Go package started a debugger")
			}
			out := output()
			return strings.Contains(out, "run stdout from sibling file") && strings.Contains(out, "run stderr")
		})
		if !d.busy() {
			t.Fatal("the Go process is running but the Run action is idle")
		}
	}
	finish := func() {
		t.Helper()
		h.untilLong("the Go process to exit", func() bool { return !d.busy() })
		if out := output(); !strings.HasSuffix(strings.TrimSpace(out), locales.DebugRunExited("0")) {
			t.Fatalf("Go run output did not end in a successful exit: %q", out)
		}
		if !d.hasBreakpoint(source, 3) {
			t.Fatal("running removed the editor's breakpoint")
		}
	}
	click(locales.DebugRun())
	waitRunning()
	gate := writeLayoutFile(t, packageDir, "allow-exit", "")
	finish()
	if err := os.Remove(gate); err != nil {
		t.Fatal(err)
	}
	click(locales.DebugRun())
	waitRunning()
	h.settle()
	click(locales.DebugRunStop())
	h.untilLong("the Run Program button after cancellation", func() bool {
		_, shown := h.tt.Find(locales.DebugRun())
		return shown && !d.busy()
	})
	a.run("debug.run")
	waitRunning()
	writeLayoutFile(t, packageDir, "allow-exit", "")
	finish()
}

func TestDebugRunShowsConsoleWithoutWorkspace(t *testing.T) {
	h := newHarness(t, false)
	a := h.a
	a.closeFolder()
	file := writeLayoutFile(t, t.TempDir(), "main.go", "package main\nfunc main() { println(\"standalone-run-output\") }\n")
	a.openFile(file, true)
	h.settle()
	for _, label := range []string{a.withKey(locales.DebugShow(), "view.debug"), locales.DebugRun()} {
		if err := h.tt.Click(label); err != nil {
			t.Fatal(err)
		}
	}
	h.untilLong("the standalone program's output in the sidebar", func() bool {
		return !a.debug.busy() && slices.ContainsFunc(h.tt.Texts(), func(text string) bool {
			return strings.Contains(text, "standalone-run-output\n"+locales.DebugRunExited("0"))
		})
	})
}

func TestDebugXMakeBuildsAndStops(t *testing.T) {
	if _, err := exec.LookPath("xmake"); err != nil || testing.Short() {
		t.Skip("requires XMake")
	}
	if _, err := exec.LookPath("lldb-dap"); err != nil {
		if err := exec.CommandContext(t.Context(), "xcrun", "--find", "lldb-dap").Run(); err != nil {
			t.Skip("requires lldb-dap")
		}
	}
	for _, ext := range []string{"c", "cpp"} {
		t.Run(ext, func(t *testing.T) {
			h := newHarness(t, false)
			a, d := h.a, &h.a.debug
			host := withPlugins(h, nil)
			host.reg.Dirs.Bundled = plugin.UserDirs().Bundled
			host.reg.Load()
			root := filepath.Join(h.root, "nested project")
			source := writeLayoutFile(t, root, "src/main."+ext, `#include <stdio.h>
#include <stdlib.h>
int fib(int n) {
    if (n < 2) {
        return n;
    }
    return fib(n - 1) + fib(n - 2);
}
int main(int argc, char **argv) {
    if (argc != 2 || !fopen("marker.txt", "r")) return 1;
    printf("xmake %d %s %s\n", fib(5), argv[1], getenv("FIVELEAF_XMAKE_TEST"));
    fprintf(stderr, "xmake stderr\n");
    return 7;
}
`)
			writeLayoutFile(t, root, "other.c", "int main(void) { return 0; }\n")
			writeLayoutFile(t, root, "run here/marker.txt", "cwd\n")
			writeLayoutFile(t, root, "xmake.lua", fmt.Sprintf(`set_project("different_from_target")
add_rules("mode.debug", "mode.release")
target("aaa_other")
    set_kind("binary")
    add_files("other.c")
namespace("example", function()
    target("source_target")
        set_kind("binary")
        set_enabled(is_mode("debug"))
        add_files(%q)
        set_targetdir("custom output")
        set_rundir("run here")
        set_runargs("one argument ${HOME}")
        set_runenv("FIVELEAF_XMAKE_TEST", "from target")
        on_config(function (target)
            target:set("basename", "custom-name")
        end)
end)
`, "src/main."+ext))
			a.openFile(source, true)
			h.settle()
			a.toggleBreakpointAt(source, 3)
			a.showDebug()
			h.settle()
			click := func(label string) {
				t.Helper()
				if err := h.tt.Click(label); err != nil {
					t.Fatal(err)
				}
			}
			a.settings.Plugins = map[string]json.RawMessage{"debug-cpp": json.RawMessage(`{"lldb":"fiveleaf-missing-test-lldb-dap"}`)}
			host.syncPrefs()
			click(locales.DebugRun())
			h.untilLong("the XMake program to finish without LLDB", func() bool {
				if d.active() || d.pausedLine(source) != -1 {
					t.Fatal("running an XMake target started a debugger")
				}
				if d.busy() {
					return false
				}
				d.mu.Lock()
				defer d.mu.Unlock()
				return strings.HasSuffix(strings.TrimSpace(d.output), locales.DebugRunExited("7"))
			})
			if !strings.Contains(d.output, "xmake 5 one argument ${HOME} from target") || !strings.Contains(d.output, "xmake stderr") {
				t.Fatalf("XMake run did not use target arguments, environment, cwd and both output streams: %q", d.output)
			}
			if !d.hasBreakpoint(source, 3) {
				t.Fatal("running an XMake target removed the editor's breakpoint")
			}
			delete(a.settings.Plugins, "debug-cpp")
			host.syncPrefs()
			h.settle()
			click(locales.DebugStart())
			t.Cleanup(a.debugStop)
			h.untilLong("the breakpoint and C/C++ local variables", func() bool {
				if !d.active() {
					t.Fatalf("XMake session ended before the breakpoint: %q (language %q)", h.tt.Texts(), languageOf(a.activeEditor().document))
				}
				return d.stopped != nil && d.pausedLine(source) == 3 && d.variablesFor.stop == d.stopped &&
					slices.ContainsFunc(d.vars, func(v dapVariable) bool { return v.Name == "n" && v.Value == "5" })
			})
			artifacts, err := filepath.Glob(filepath.Join(root, "custom output", "custom-name*"))
			if err != nil || len(artifacts) == 0 {
				t.Fatalf("XMake did not build the target in its configured directory: %v, %v", artifacts, err)
			}
			click(locales.DebugFinish())
			waitForOutput := func() {
				t.Helper()
				h.untilLong("the XMake program to print its configured arguments and exit", func() bool { return !d.active() })
				if !strings.Contains(d.output, "xmake 5 one argument ${HOME} from target") {
					t.Fatalf("XMake output: %q", d.output)
				}
			}
			waitForOutput()
			a.toggleBreakpointAt(source, 3)
			h.settle()
			click(locales.DebugStart())
			waitForOutput()
		})
	}
}

func TestDebugXMakeAcceptsSuccessfulBuildWithOpenOutput(t *testing.T) {
	shell, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("requires a POSIX shell")
	}
	output, err := runXMake(t.Context(), t.TempDir(), shell, nil, "-c", "sleep 2 & printf 'build ok\\n'")
	if err != nil || output != "build ok\n" {
		t.Fatalf("successful build with inherited output = %q, %v", output, err)
	}
}

type debugStepFrameAdapter struct {
	requests chan string
	frames   chan []map[string]any
}

func startDebugStepFrameAdapter(t *testing.T, session *debugSession) *debugStepFrameAdapter {
	t.Helper()
	adapter := &debugStepFrameAdapter{requests: make(chan string, 16), frames: make(chan []map[string]any, 1)}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			go adapter.serve(conn)
		}
	}()
	client, err := dap.Start(t.Context(), dap.Options{
		Address: listener.Addr().String(),
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	session.client = client
	return adapter
}

func (adapter *debugStepFrameAdapter) serve(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	for {
		length := -1
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			if line == "\r\n" {
				break
			}
			if _, err := fmt.Sscanf(line, "Content-Length: %d\r\n", &length); err != nil {
				return
			}
		}
		if length < 0 {
			return
		}
		data := make([]byte, length)
		if _, err := io.ReadFull(reader, data); err != nil {
			return
		}
		var request dap.Request
		if json.Unmarshal(data, &request) != nil {
			return
		}
		select {
		case adapter.requests <- request.Command:
		default:
		}
		body := any(struct{}{})
		switch request.Command {
		case "threads":
			body = map[string]any{"threads": []map[string]any{{"id": 1, "name": "Thread 1"}}}
		case "stackTrace":
			frames := []map[string]any{{"id": 1, "name": "main", "line": 2,
				"source": map[string]any{"name": "main.c", "path": "/source/main.c"}}}
			select {
			case frames = <-adapter.frames:
			default:
			}
			body = map[string]any{"stackFrames": frames}
		case "scopes":
			body = map[string]any{"scopes": []map[string]any{{"name": "Locals", "variablesReference": 1}}}
		}
		response := dap.Response{Seq: request.Seq + 1000, Type: "response", RequestSeq: request.Seq,
			Success: true, Command: request.Command}
		response.Body, _ = json.Marshal(body)
		message, _ := json.Marshal(response)
		if _, err := fmt.Fprintf(conn, "Content-Length: %d\r\n\r\n%s", len(message), message); err != nil {
			return
		}
	}
}

func (adapter *debugStepFrameAdapter) next(t *testing.T) string {
	t.Helper()
	select {
	case command := <-adapter.requests:
		return command
	case <-time.After(3 * time.Second):
		t.Fatal("no DAP request arrived")
		return ""
	}
}

func TestDebugStepPastSystemFrame(t *testing.T) {
	h := newHarness(t, false)
	d := &h.a.debug
	session := d.newSession(nil, h.root)
	session.ready = true
	thread := 1
	stop := &stoppedEvent{Reason: "step", ThreadID: &thread}
	session.stopped = stop
	d.session = session
	d.focusTarget(session)
	t.Cleanup(d.stop)
	adapter := startDebugStepFrameAdapter(t, session)

	adapter.frames <- []map[string]any{{"id": 2, "name": "start", "line": 1749,
		"source": map[string]any{"name": "start", "path": "/usr/lib/dyld`start", "sourceReference": 1}}}
	d.refreshFrames(session, stop, thread)
	h.untilLong("the adapter-supplied frame to be auto-continued", func() bool {
		select {
		case command := <-adapter.requests:
			return command == "continue"
		default:
			return false
		}
	})
	if len(adapter.requests) != 0 {
		commands := []string{}
		for len(adapter.requests) > 0 {
			commands = append(commands, adapter.next(t))
		}
		t.Fatalf("unexpected DAP requests after the system frame: %v", commands)
	}
	if d.stopped != nil && d.framesFor == stop {
		d.mu.Lock()
		current, shown := d.stopped, d.framesFor
		d.mu.Unlock()
		if current == stop && shown == stop {
			t.Fatal("the adapter-supplied frame stayed paused")
		}
	}
	if !slices.ContainsFunc(d.frames, func(frame dapFrame) bool { return frame.Source.Reference > 0 }) {
		t.Fatal("the system frame was not kept in the call stack")
	}

	stop = &stoppedEvent{Reason: "breakpoint", ThreadID: &thread}
	session.stopped = stop
	d.focusTarget(session)
	adapter.frames <- []map[string]any{{"id": 3, "name": "main", "line": 2,
		"source": map[string]any{"name": "main.c", "path": "/source/main.c"}}}
	d.refreshFrames(session, stop, thread)
	var commands []string
	h.untilLong("the source frame's variables", func() bool {
		for len(adapter.requests) > 0 {
			commands = append(commands, <-adapter.requests)
		}
		return slices.Contains(commands, "variables")
	})
	if slices.Contains(commands, "continue") {
		t.Fatalf("stepping into a system frame did not continue: %v", commands)
	}
}

func TestDebugAdapterSourceKeepsEditor(t *testing.T) {
	h := newHarness(t, false)
	a, d := h.a, &h.a.debug
	program := writeLayoutFile(t, h.root, "main.c", "int main(void) {\n    return 0;\n}\n")
	other := writeLayoutFile(t, h.root, "other.c", "int other(void) {\n    return 1;\n}\n")
	a.openFileAt(program, 1, true)
	h.settle()
	stop := &stoppedEvent{Reason: "step"}
	session := d.newSession(nil, h.root)
	session.stopped = stop
	d.session = session
	d.focusTarget(session)
	t.Cleanup(d.stop)

	selectFrame := func(source string) {
		t.Helper()
		var frame dapFrame
		if err := json.Unmarshal([]byte(source), &frame); err != nil {
			t.Fatal(err)
		}
		d.frames, d.framesFor = []dapFrame{frame}, stop
		d.openFrame(frame)
		h.settle()
		if d.frame != frame.ID {
			t.Fatalf("selected frame = %d, want %d", d.frame, frame.ID)
		}
	}
	// A source reference takes precedence even when its display path exists.
	selectFrame(fmt.Sprintf(`{"id":10,"name":"start","line":1749,"source":{"path":%q,"sourceReference":1}}`, other))
	if ed := a.activeEditor(); ed == nil || ed.path != program || ed.buf.Snapshot().LineAt(ed.sel[1]) != 1 {
		t.Fatal("adapter-supplied source moved the editor away from return 0")
	}
	if got := d.pausedLine(other); got != -1 || a.docIndex(other) >= 0 {
		t.Fatalf("adapter-supplied source was treated as a file (paused line %d)", got)
	}

	selectFrame(fmt.Sprintf(`{"id":11,"name":"other","line":2,"source":{"path":%q,"sourceReference":0}}`, other))
	if ed := a.activeEditor(); ed == nil || ed.path != other || d.pausedLine(other) != 1 {
		t.Fatal("a file-backed frame did not open at its source line")
	}
}

func TestDebugAdapterSelectionAndBreakpointChanges(t *testing.T) {
	harness := newHarness(t, false)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	manifest := fmt.Sprintf(`{"name":"acme","contributes":{"languages":[{"id":"acme","extensions":[".acme"]}],"debugAdapters":[
		{"id":"acme.other","name":"Other adapter","languages":["acme"],"command":"unselected"},
		{"id":"acme.tcp","name":"Acme debugger","languages":["acme"],"transport":{"kind":"tcp","address":%q},"attach":{"session":42}}
	]}}`, listener.Addr().String())
	withPlugins(harness, map[string]map[string]string{"acme": {"plugin.json": manifest}})
	file := harness.path("program.acme")
	if err := os.WriteFile(file, []byte("first\nsecond\nthird\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	physicalFile, err := filepath.EvalSymlinks(file)
	if err != nil {
		t.Fatal(err)
	}
	received := make(chan []int, 16)
	firstChange := make(chan struct{})
	finished := make(chan error, 1)
	go func() {
		conn, err := listener.Accept()
		if err == nil {
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(12 * time.Second))
			err = breakpointTestAdapter(conn, physicalFile, received, firstChange)
		}
		finished <- err
	}()
	app := harness.a
	app.openFile(file, true)
	harness.settle()
	app.toggleBreakpointAt(file, 1)
	app.run("debug.start")
	if !app.pluginPick.open || len(app.pluginPick.items) != 2 || app.pluginPick.items[1].Label != "Acme debugger" {
		t.Fatalf("adapter choices: %v", app.pluginPick.items)
	}
	app.closePluginPicker(-1)
	if app.debug.active() {
		t.Fatal("cancelled adapter selection started a session")
	}
	app.run("debug.start")
	app.closePluginPicker(1)
	t.Cleanup(app.debugStop)
	waitFor := func(want []int) {
		t.Helper()
		select {
		case got := <-received:
			if !slices.Equal(got, want) {
				t.Fatalf("setBreakpoints = %v, want %v", got, want)
			}
		case err := <-finished:
			t.Fatalf("adapter quit before receiving breakpoints: %v", err)
		case <-time.After(4 * time.Second):
			t.Fatal("adapter did not receive setBreakpoints")
		}
	}
	waitFor([]int{2})
	app.toggleBreakpointAt(file, 2)
	close(firstChange)
	waitFor([]int{2, 3})
	harness.until("the adapter's breakpoint confirmation", func() bool {
		list := app.debug.at(file)
		return len(list) == 2 && list[0].verified && list[1].verified && app.debug.statusText() == locales.DebugRunning()
	})
	app.removeDebugBreakpoint(file, 1)
	waitFor([]int{3})
	app.toggleBreakpointAt(file, 2)
	waitFor([]int{})
	app.run("debug.pause")
	harness.until("pause of the target thread", func() bool { return app.debug.statusText() == locales.DebugPaused() })
	app.run("debug.stepOver")
	harness.until("step response from an adapter that supplies no frames", func() bool { return app.debug.statusText() == locales.DebugRunning() })
	app.run("debug.pause")
	harness.until("second pause of the target thread", func() bool { return app.debug.statusText() == locales.DebugPaused() })
	app.run("debug.continue")
	harness.until("continue response without a continued event", func() bool { return app.debug.statusText() == locales.DebugRunning() })
	app.debugStop()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("adapter did not receive disconnect")
	}
}

func breakpointTestAdapter(conn net.Conn, file string, received chan<- []int, changed <-chan struct{}) error {
	reader := textproto.NewReader(bufio.NewReader(conn))
	write := func(message any) error {
		body, err := json.Marshal(message)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(conn, "Content-Length: %d\r\n\r\n%s", len(body), body)
		return err
	}
	var attachSeq, updates int
	for {
		header, err := reader.ReadMIMEHeader()
		if err != nil {
			return err
		}
		length, err := strconv.Atoi(header.Get("Content-Length"))
		if err != nil || length < 0 || length > 1<<20 {
			return fmt.Errorf("unexpected DAP frame %v", header)
		}
		body := make([]byte, length)
		if _, err := io.ReadFull(reader.R, body); err != nil {
			return err
		}
		var request struct {
			Seq       int
			Command   string
			Arguments struct {
				Source      struct{ Path string }
				Breakpoints []struct{ Line int }
				Session     int
				ThreadID    int
			}
		}
		if err := json.Unmarshal(body, &request); err != nil {
			return err
		}
		response := dap.Response{Type: "response", RequestSeq: request.Seq, Command: request.Command, Success: true}
		switch request.Command {
		case "initialize":
			response.Body = json.RawMessage(`{"supportsConfigurationDoneRequest":true}`)
		case "attach":
			if request.Arguments.Session != 42 {
				return fmt.Errorf("attach arguments: %s", body)
			}
			attachSeq = request.Seq
			if err := write(dap.Event{Type: "event", Event: "initialized"}); err != nil {
				return err
			}
			continue
		case "setBreakpoints":
			if request.Arguments.Source.Path != file || request.Arguments.Breakpoints == nil {
				return fmt.Errorf("breakpoint arguments: %s", body)
			}
			lines := make([]int, len(request.Arguments.Breakpoints))
			verified := make([]map[string]any, len(lines))
			for index, bp := range request.Arguments.Breakpoints {
				lines[index] = bp.Line
				verified[index] = map[string]any{"id": bp.Line, "verified": true, "line": bp.Line}
			}
			response.Body, _ = json.Marshal(map[string]any{"breakpoints": verified})
			received <- lines
			updates++
			if updates == 1 {
				select {
				case <-changed:
				case <-time.After(4 * time.Second):
					return fmt.Errorf("missing second edit during launch")
				}
			}
		case "configurationDone":
			if attachSeq == 0 || updates != 2 {
				return fmt.Errorf("configurationDone before synchronizing the second edit")
			}
			if err := write(dap.Response{Type: "response", RequestSeq: attachSeq, Command: "attach", Success: true}); err != nil {
				return err
			}
		case "threads":
			response.Body = json.RawMessage(`{"threads":[{"id":17,"name":"main"}]}`)
		case "pause", "continue", "next":
			if request.Arguments.ThreadID != 17 {
				return fmt.Errorf("invalid thread for %s: %s", request.Command, body)
			}
			if request.Command == "pause" {
				if err := write(dap.Event{Type: "event", Event: "stopped", Body: json.RawMessage(`{"reason":"pause","threadId":17}`)}); err != nil {
					return err
				}
			}
		case "stackTrace":
			response.Body = json.RawMessage(`{"stackFrames":[]}`)
		case "disconnect":
			return write(response)
		default:
			return fmt.Errorf("unexpected client request: %s", request.Command)
		}
		if err := write(response); err != nil {
			return err
		}
	}
}

func TestDebugLaunchExpansion(t *testing.T) {
	workspace := debugWorkspace{
		root: t.TempDir(), provider: &plugin.Plugin{Dir: filepath.Join(t.TempDir(), "plugin dir")},
		settings: pluginCommandSettings{explicit: map[string]json.RawMessage{"runtime": json.RawMessage(`"plain-runtime"`)}},
	}
	workspace.file = filepath.Join(workspace.root, "${settings.untouched}.sample")
	adapter := &plugin.DebugAdapterContrib{Command: "${settings.runtime}", Args: []string{"${pluginDir}/adapter.js"},
		Launch: json.RawMessage(`{"args":["${file}", {"path":"${workspaceFolder}"}], "handle":9007199254740993}`)}
	launch, err := workspace.resolve(t.Context(), adapter)
	if err != nil {
		t.Fatal(err)
	}
	args := launch.Launch["args"].([]any)
	if launch.Command != "plain-runtime" || launch.Args[0] != workspace.provider.Dir+"/adapter.js" || args[0] != workspace.file || args[1].(map[string]any)["path"] != workspace.root || launch.Launch["handle"] != json.Number("9007199254740993") {
		t.Fatalf("expanded configuration: %+v", launch)
	}
	workspace.root, workspace.file = remote.Path("test-host", "/project"), remote.Path("test-host", "/project/test.sample")
	if _, err := workspace.resolve(t.Context(), adapter); err == nil {
		t.Fatal("used a client plugin folder on SSH")
	}
	adapter.Args = nil
	launch, err = workspace.resolve(t.Context(), adapter)
	if err != nil || launch.Launch["cwd"] != "/project" || launch.Launch["program"] != "/project/test.sample" {
		t.Fatalf("host paths = %+v, %v", launch, err)
	}
}

func TestDebugGoLaunchConsoleOutput(t *testing.T) {
	tests := []struct {
		name, pluginName, adapterID, configuration string
		wantOutputMode                             any
	}{
		{"Delve debug", "debug-go", "debug-go.dlv", `{"mode":"debug","stopOnEntry":true}`, "remote"},
		{"Delve default mode", "debug-go", "debug-go.dlv", `{}`, "remote"},
		{"explicit local output", "debug-go", "debug-go.dlv", `{"mode":"debug","outputMode":"local"}`, "local"},
		{"explicit empty output mode", "debug-go", "debug-go.dlv", `{"mode":"debug","outputMode":""}`, ""},
		{"redirected stdout", "debug-go", "debug-go.dlv", `{"mode":"debug","stdoutTo":"out.log"}`, nil},
		{"redirected stderr", "debug-go", "debug-go.dlv", `{"mode":"debug","stderrTo":"err.log"}`, nil},
		{"attach", "debug-go", "debug-go.dlv", `{"request":"attach","mode":"local"}`, nil},
		{"prebuilt program", "debug-go", "debug-go.dlv", `{"mode":"exec"}`, nil},
		{"Go tests", "debug-go", "debug-go.dlv", `{"mode":"test"}`, nil},
		{"core", "debug-go", "debug-go.dlv", `{"mode":"core"}`, nil},
		{"replay", "debug-go", "debug-go.dlv", `{"mode":"replay"}`, nil},
		{"different Go debugger", "debug-go", "debug-go.other", `{"mode":"debug"}`, nil},
		{"third-party Delve", "other", "debug-go.dlv", `{"mode":"debug"}`, nil},
		{"Python", "debug-python", "debug-python.debugpy", `{"mode":"debug"}`, nil},
		{"JavaScript", "debug-js", "debug-js.js-debug", `{"mode":"debug"}`, nil},
	}
	root := t.TempDir()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			workspace := debugWorkspace{
				root: root, file: filepath.Join(root, "main.go"),
				provider: &plugin.Plugin{Manifest: plugin.Manifest{Name: test.pluginName}},
			}
			launch, err := workspace.resolve(t.Context(), &plugin.DebugAdapterContrib{
				ID: test.adapterID, Command: "adapter", Launch: json.RawMessage(test.configuration),
			})
			if err != nil {
				t.Fatal(err)
			}
			mode, set := launch.Launch["outputMode"]
			if mode != test.wantOutputMode || set != (test.wantOutputMode != nil) {
				t.Fatalf("resolved outputMode = %v (present: %t), want %v", mode, set, test.wantOutputMode)
			}
		})
	}
}

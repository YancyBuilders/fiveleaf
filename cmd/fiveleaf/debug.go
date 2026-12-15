package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"fiveleaf/internal/dap"
	"fiveleaf/internal/plugin"
	"fiveleaf/internal/remote"
	"fiveleaf/internal/vfs"
	"fiveleaf/locales"
)

// breakpoint is a line of a file where a debugger stops, counted from 0
// as the editor counts.
type breakpoint struct {
	line int
	// verified is what the adapter said of it, once it was told.
	verified bool
	message  string
}

type fileBreakpoint struct {
	path string
	breakpoint
}

// debugState is the app's debugger: its session, the breakpoints, and
// what the Debug view shows of them.
type debugState struct {
	app     *app
	mu      sync.Mutex
	session *debugSession
	target  *debugSession
	program *programRun
	// shown is the session the frames, threads, scopes and variables on
	// screen belong to, which stays put through a stop of the same session.
	shown        *debugSession
	sessions     []*debugSession
	status       string
	stopped      *stoppedEvent
	threads      []dapThread
	frames       []dapFrame
	framesFor    *stoppedEvent
	scopes       []dapScope
	vars         []dapVariable
	variablesFor debugFrameKey
	// variableTrail holds the levels of variables shown, root first, with
	// the rows of each parent cached so going back needs no adapter reply.
	variableTrail    []debugVariableLevel
	variableTrailFor debugFrameKey
	variableRequest  uint64
	variablePending  bool
	variableLevel    uint64
	variableScroll   ui.ScrollState
	output           string
	started, ended   time.Time
	launchFile       string
	consoleMax       bool
	consoleClosed    bool
	consoleScroll    ui.ScrollState
	consoleTick      time.Time
	thread           *int
	frame            int

	// breakpoints are by path, latest first, for the Debug view.
	breakpoints map[string][]breakpoint
	// closed are the sections of the view closed, by their key.
	closed map[string]bool
	// framesScroll is the call stack's own scroll container, and
	// groupOpen holds the consecutive frame groups shown as a tree.
	framesScroll ui.ScrollState
	groupOpen    map[string]bool
	// sectionScroll keeps the fixed-height cards' own scroll containers.
	sectionScroll map[string]*ui.ScrollState
	// scrolled is the Debug view's list.
	scroll ui.ScrollState
}

type stoppedEvent struct {
	ThreadID *int   `json:"threadId"`
	Reason   string `json:"reason"`
	Text     string `json:"text"`
	// delveEntry stays set until Delve reports a real goroutine at entry.
	delveEntry bool
	hits       int
}

type debugFrameKey struct {
	stop *stoppedEvent
	id   int
}

// debugVariableLevel is one level of the Variables card: the name of its
// parent and the rows it showed.
type debugVariableLevel struct {
	name string
	vars []dapVariable
}

type debugFrameGroup struct {
	key    string
	name   string
	frames []dapFrame
}

func groupDebugFrames(frames []dapFrame) []debugFrameGroup {
	var groups []debugFrameGroup
	names := make(map[string]int)
	for _, frame := range frames {
		name := frame.Name
		if name == "" {
			name = filepath.Base(frame.Source.Path)
		}
		if name == "" {
			name = strconv.Itoa(frame.ID)
		}
		if len(groups) > 0 && groups[len(groups)-1].name == name {
			groups[len(groups)-1].frames = append(groups[len(groups)-1].frames, frame)
			continue
		}
		names[name]++
		groups = append(groups, debugFrameGroup{key: name + ":" + strconv.Itoa(names[name]),
			name: name, frames: []dapFrame{frame}})
	}
	return groups
}

type debugSourceLine struct {
	path string
	line int
}

type dapThread struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type dapFrame struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Source struct {
		Name      string `json:"name"`
		Path      string `json:"path"`
		Reference int    `json:"sourceReference"`
	} `json:"source"`
	Line   int `json:"line"`
	Column int `json:"column"`
}

func (f dapFrame) sourceFile() string {
	// A positive reference identifies content supplied by the adapter.
	if f.Source.Reference > 0 {
		return ""
	}
	return f.Source.Path
}

type dapScope struct {
	Name               string `json:"name"`
	VariablesReference int    `json:"variablesReference"`
	Expensive          bool   `json:"expensive"`
}

type dapVariable struct {
	Name               string `json:"name"`
	EvaluateName       string `json:"evaluateName"`
	Value              string `json:"value"`
	Type               string `json:"type"`
	VariablesReference int    `json:"variablesReference"`
}

// debugSession is one adapter, launched for one file.
type debugSession struct {
	ctx            context.Context
	client         *dap.Client
	cancel         context.CancelFunc
	root           string
	adapterRoot    string
	pending        map[string]bool
	changes        chan struct{}
	parent         *debugSession
	stopped        *stoppedEvent
	ready          bool
	delve          bool
	delveBuild     string
	xmakeStarting  bool
	confirmed      map[string]map[int]dapBreakpoint
	knownSources   map[string]bool
	finishing      bool
	finishCleared  bool
	finishSent     bool
	finishResuming bool
	finish         chan struct{}
	entryResumed   bool
	breakpointHits map[debugSourceLine]int
}

// at is the breakpoint store's view of a path.
func (d *debugState) at(path string) []breakpoint {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.breakpointsForDisplay(path)
}

func (d *debugState) breakpointsForDisplay(path string) []breakpoint {
	list := slices.Clone(d.breakpoints[path])
	if d.target != nil {
		for index, bp := range list {
			state := d.target.confirmed[path][bp.line]
			list[index].verified, list[index].message = state.Verified, state.Message
		}
	}
	return list
}

// toggle turns the breakpoint at a line of a path on or off, and returns
// whether one is there now.
func (d *debugState) toggle(path string, line int) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.breakpoints == nil {
		d.breakpoints = map[string][]breakpoint{}
	}
	list := d.breakpoints[path]
	for i, bp := range list {
		if bp.line == line {
			d.breakpoints[path] = append(list[:i], list[i+1:]...)
			if len(d.breakpoints[path]) == 0 {
				delete(d.breakpoints, path)
			}
			return false
		}
	}
	d.breakpoints[path] = append(list, breakpoint{line: line})
	sort.Slice(d.breakpoints[path], func(i, j int) bool { return d.breakpoints[path][i].line < d.breakpoints[path][j].line })
	return true
}

// hasBreakpoint reports whether path stops at line.
func (d *debugState) hasBreakpoint(path string, line int) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, bp := range d.breakpoints[path] {
		if bp.line == line {
			return true
		}
	}
	return false
}

// pausedLine is the line of path the session stopped at, -1 for none.
func (d *debugState) pausedLine(path string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.session == nil || d.stopped == nil || d.framesFor != d.stopped || len(d.frames) == 0 {
		return -1
	}
	top := d.frames[0]
	for _, frame := range d.frames {
		if frame.ID == d.frame {
			top = frame
			break
		}
	}
	if source := top.sourceFile(); source != "" && filepath.Clean(source) == filepath.Clean(path) {
		return top.Line - 1
	}
	return -1
}

// active reports whether an adapter is running.
func (d *debugState) active() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.session != nil
}

func (d *debugState) busy() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.session != nil || d.program != nil
}

// statusText is what the view and the status bar say of the session.
func (d *debugState) statusText() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.status
}

// showDebug opens the Debug view in the sidebar.
func (a *app) showDebug() {
	a.window.SidebarClosed, a.window.SidebarView = false, "debug"
	a.settings.Changed()
}

type debugAdapterChoice struct {
	provider *plugin.Plugin
	adapter  *plugin.DebugAdapterContrib
}

// startDebug launches the adapter of the active file's language.
func (a *app) startDebug() {
	if a.debug.busy() {
		a.debugContinue()
		return
	}
	d := a.activeEditor()
	if d == nil || d.path == "" {
		a.fail("%s", locales.DebugNeedsFile())
		return
	}
	file, language := d.path, languageOf(d.document)
	var choices []debugAdapterChoice
	for _, provider := range plugins.enabled() {
		for index := range provider.Contributes.DebugAdapters {
			adapter := &provider.Contributes.DebugAdapters[index]
			if slices.Contains(adapter.Languages, language) {
				choices = append(choices, debugAdapterChoice{provider, adapter})
			}
		}
	}
	switch len(choices) {
	case 0:
		a.fail("%s", locales.DebugNoAdapter(language))
	case 1:
		a.startDebugAdapter(choices[0], file)
	default:
		items := make([]pickItem, len(choices))
		for index, choice := range choices {
			items[index] = pickItem{Label: cmp.Or(choice.adapter.Name, choice.provider.Title()), Description: choice.adapter.ID}
		}
		a.openPluginPicker(items, locales.PluginsDebugAdapters(), func(index int) {
			if index >= 0 && slices.Contains(plugins.enabled(), choices[index].provider) {
				a.startDebugAdapter(choices[index], file)
			}
		})
	}
}

func (a *app) startDebugAdapter(choice debugAdapterChoice, file string) {
	root := a.programRoot(file)
	settings := plugins.commandSettings(choice.provider)
	debug := &a.debug
	debug.mu.Lock()
	if debug.session != nil || debug.program != nil {
		debug.mu.Unlock()
		return
	}
	session := debug.newSession(nil, root)
	session.delve = isDelveAdapter(choice.provider, choice.adapter)
	session.xmakeStarting = isXMakeAdapter(choice.provider, choice.adapter)
	debug.session, debug.target, debug.status, debug.output = session, session, locales.DebugStarting(), ""
	debug.beginConsole(file)
	debug.mu.Unlock()
	a.showDebug()
	a.invalidate()
	go func() {
		err := a.runDebugSession(session, choice, file, settings)
		a.post(func() { a.endDebugTarget(session, err) })
	}()
}

func (a *app) runDebugSession(session *debugSession, choice debugAdapterChoice, file string, settings pluginCommandSettings) error {
	adapterRoot := resolvedProgramRoot(session.root)
	a.debug.mu.Lock()
	session.adapterRoot = adapterRoot
	a.debug.mu.Unlock()
	workspace := debugWorkspace{root: adapterRoot, file: debugRebasePath(file, session.root, adapterRoot), provider: choice.provider, settings: settings}
	xmake := isXMakeAdapter(choice.provider, choice.adapter)
	startup := session.ctx
	if !xmake {
		var cancel context.CancelFunc
		startup, cancel = context.WithTimeout(session.ctx, 30*time.Second)
		defer cancel()
	}
	launch, err := workspace.resolve(startup, choice.adapter)
	if err != nil {
		if xmake && !errors.Is(err, context.Canceled) {
			a.debug.mu.Lock()
			if a.debug.session == session {
				a.debug.output = err.Error() + "\n"
			}
			a.debug.mu.Unlock()
		}
		return err
	}
	if xmake {
		a.debug.mu.Lock()
		session.xmakeStarting = false
		a.debug.mu.Unlock()
		a.post(a.invalidate)
		var cancel context.CancelFunc
		startup, cancel = context.WithTimeout(session.ctx, 30*time.Second)
		defer cancel()
	}
	if program, ok := launch.Launch["program"].(string); session.delve && ok {
		switch launch.Launch["mode"] {
		case "debug", "", nil:
			session.delveBuild = "Building " + program + "\n"
		case "test":
			session.delveBuild = "Building tests of " + program + "\n"
		}
	}
	options := dap.Options{AdapterID: cmp.Or(choice.adapter.AdapterID, choice.adapter.ID), InitializationOptions: launch.Options,
		Handlers: dap.Handlers{Log: choice.provider.Log}}
	var input io.Reader
	connection, _, isRemote := remote.Lookup(session.root)
	if launch.Transport != nil && launch.Transport.Kind == "tcp" {
		options.Address, options.Ready, options.Host = launch.Transport.Address, launch.Transport.Ready, "127.0.0.1"
		if isRemote {
			options.DialContext = connection.DialContext
		}
	} else if isRemote {
		reader, writer := io.Pipe()
		defer reader.Close()
		defer writer.Close()
		input, options.Stdin = reader, writer
	}
	if launch.Command != "" {
		options.Cmd, err = vfs.Command(session.root, envList(launch.Env), input, launch.Command, launch.Args...)
		if err != nil {
			return err
		}
	}
	return a.runDebugTarget(startup, session, options, launch.Launch["request"].(string), launch.Launch)
}

func (a *app) runDebugTarget(startup context.Context, session *debugSession, options dap.Options, request string, launch map[string]any) error {
	options.Handlers.Event = func(event dap.Event) { a.debugEvent(session, event) }
	if options.Ready != "" || options.Address != "" {
		options.Handlers.StartDebugging = func(childRequest string, config map[string]any) error {
			return a.startChildDebugger(session, options, childRequest, config)
		}
	}
	client, err := dap.Start(startup, options)
	if err != nil {
		return err
	}
	defer client.Close()
	debug := &a.debug
	debug.mu.Lock()
	if !slices.Contains(debug.sessions, session) || session.ctx.Err() != nil {
		debug.mu.Unlock()
		return context.Canceled
	}
	session.client = client
	debug.mu.Unlock()
	if err := client.Launch(startup, request, launch, func(ctx context.Context) error {
		for {
			if err := debug.syncBreakpoints(ctx, session); err != nil {
				return err
			}
			debug.mu.Lock()
			pending := len(session.pending)
			debug.mu.Unlock()
			if pending == 0 {
				return nil
			}
		}
	}); err != nil {
		return err
	}
	a.post(func() {
		if !debug.owns(session) {
			return
		}
		session.ready = true
		if debug.stopped == nil && (debug.target == session || debug.target == session.parent) {
			debug.focusTarget(session)
		}
		a.debugResumeEntry(session)
		a.invalidate()
	})
	for {
		select {
		case <-session.ctx.Done():
			return nil
		case <-client.Done():
			return client.Err()
		case <-session.changes:
			ctx, cancel := context.WithTimeout(session.ctx, 10*time.Second)
			err := debug.syncBreakpoints(ctx, session)
			cancel()
			if err != nil {
				a.post(func() {
					if debug.owns(session) {
						a.fail("%s", locales.DebugCommandFailed("setBreakpoints", err.Error()))
					}
				})
			}
		case <-session.finish:
			ctx, cancel := context.WithTimeout(session.ctx, 10*time.Second)
			err := debug.finishWithoutBreakpoints(ctx, session)
			cancel()
			if err != nil {
				a.post(func() {
					if debug.owns(session) {
						a.fail("%s", locales.DebugCommandFailed("continue", err.Error()))
					}
				})
			}
		}
	}
}

func envList(env map[string]string) []string {
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, key := range keys {
		out = append(out, key+"="+env[key])
	}
	return out
}

// stop ends the session, and the process it started.
func (d *debugState) stop() {
	d.mu.Lock()
	s, program := d.session, d.program
	if s != nil || program != nil {
		d.ended = time.Now()
	}
	d.session, d.status, d.stopped = nil, locales.DebugStopped(), nil
	d.program = nil
	d.target, d.sessions, d.shown = nil, nil, nil
	d.threads, d.frames, d.scopes, d.vars = nil, nil, nil, nil
	d.thread, d.frame = nil, 0
	d.framesFor, d.variablesFor = nil, debugFrameKey{}
	d.resetVariableTrail()
	d.mu.Unlock()
	if s != nil {
		s.cancel()
	}
	if program != nil {
		program.cancel()
	}
}

func (d *debugState) owns(session *debugSession) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Contains(d.sessions, session) && session.ctx.Err() == nil
}

func (d *debugState) sessionNow() *debugSession {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.target == nil || d.target.client == nil {
		return nil
	}
	return d.target
}

// debugEvent takes an event of the adapter.
func (a *app) debugEvent(session *debugSession, event dap.Event) {
	debug := &a.debug
	a.post(func() {
		if !debug.owns(session) {
			return
		}
		switch event.Event {
		case "stopped":
			var stopped stoppedEvent
			if json.Unmarshal(event.Body, &stopped) != nil {
				return
			}
			stopped.delveEntry = session.delve && stopped.Reason == "entry"
			debug.mu.Lock()
			session.stopped = &stopped
			debug.mu.Unlock()
			debug.focusTarget(session)
			debug.mu.Lock()
			finishing, cleared, sent, resuming := session.finishing, session.finishCleared, session.finishSent, session.finishResuming
			entry := stopped.Reason == "entry" && !session.entryResumed
			thread := 0
			if stopped.ThreadID != nil {
				thread = *stopped.ThreadID
			}
			debug.mu.Unlock()
			if entry {
				a.debugResumeEntry(session)
			} else if finishing && !cleared && !sent {
				debug.mu.Lock()
				session.finishSent = true
				debug.mu.Unlock()
				select {
				case session.finish <- struct{}{}:
				default:
				}
			} else if finishing && cleared && !resuming && (stopped.Reason == "step" || stopped.Reason == "pause" || stopped.Reason == "breakpoint") && thread != 0 {
				debug.mu.Lock()
				session.finishResuming = true
				debug.mu.Unlock()
				go func() {
					ctx, cancel := context.WithTimeout(session.ctx, 10*time.Second)
					defer cancel()
					if _, err := session.client.Call(ctx, "continue", map[string]int{"threadId": thread}); err != nil {
						a.post(func() {
							if debug.owns(session) {
								a.fail("%s", locales.DebugCommandFailed("continue", err.Error()))
							}
						})
					}
				}()
			}
		case "continued":
			debug.continued(session)
		case "output":
			var body struct{ Category, Output string }
			if json.Unmarshal(event.Body, &body) != nil || body.Output == "" {
				return
			}
			if session.delve && !session.ready && (body.Category == "stdout" && body.Output == session.delveBuild ||
				body.Category == "console" && body.Output == "Type 'dlv help' for list of commands.\n") {
				return
			}
			debug.mu.Lock()
			debug.output += body.Output
			debug.mu.Unlock()
		case "breakpoint":
			var body struct {
				Reason     string
				Breakpoint dapBreakpoint
			}
			if json.Unmarshal(event.Body, &body) == nil && body.Breakpoint.ID != nil {
				debug.mu.Lock()
				for _, list := range session.confirmed {
					for line, bp := range list {
						if bp.ID != nil && *bp.ID == *body.Breakpoint.ID {
							body.Breakpoint.Verified = body.Reason != "removed" && body.Breakpoint.Verified
							list[line] = body.Breakpoint
						}
					}
				}
				debug.mu.Unlock()
			}
		case "terminated":
			a.endDebugTarget(session, nil)
		default:
			return
		}
		a.invalidate()
	})
}

// debugResumeEntry continues past an adapter's launch pause to the first
// real breakpoint, or to the end when no breakpoint is set.
func (a *app) debugResumeEntry(session *debugSession) {
	debug := &a.debug
	debug.mu.Lock()
	if !session.ready || session.ctx.Err() != nil || session.client == nil || session.entryResumed ||
		session.stopped == nil || session.stopped.Reason != "entry" || session.stopped.ThreadID == nil ||
		debug.session != session || debug.target != session {
		debug.mu.Unlock()
		return
	}
	thread := *session.stopped.ThreadID
	session.entryResumed = true
	debug.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(session.ctx, 10*time.Second)
		defer cancel()
		if _, err := session.client.Call(ctx, "continue", map[string]int{"threadId": thread}); err != nil {
			a.post(func() {
				if debug.owns(session) && session.client != nil && session.client.Err() == nil {
					a.fail("%s", locales.DebugCommandFailed("continue", err.Error()))
				}
			})
		}
	}()
}

// call runs a request of the adapter, and calls fn on the main thread
// with its body.
func (d *debugState) call(a *app, command string, args any, fn func(json.RawMessage)) {
	s := d.sessionNow()
	if s == nil {
		return
	}
	stopped := d.stopped
	request := uint64(0)
	if command == "variables" {
		d.mu.Lock()
		request = d.variableRequest
		d.mu.Unlock()
	}
	go func() {
		ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
		defer cancel()
		body, err := s.client.Call(ctx, command, args)
		a.post(func() {
			if d.sessionNow() != s || d.stopped != stopped {
				return
			}
			if err != nil {
				if s.client == nil || s.client.Err() == nil && (command != "variables" || d.variableRequest == request) {
					a.fail("%s", locales.DebugCommandFailed(command, err.Error()))
				}
			} else if fn != nil {
				fn(body)
			}
			if command == "variables" && err != nil {
				d.clearVariableRequest(request)
			}
			a.invalidate()
		})
	}()
}

func (d *debugState) refreshThreads() {
	s, stopped := d.sessionNow(), d.stopped
	if s == nil || stopped == nil {
		return
	}
	d.call(d.app, "threads", nil, func(body json.RawMessage) {
		var out struct {
			Threads []dapThread `json:"threads"`
		}
		if json.Unmarshal(body, &out) != nil {
			return
		}
		d.mu.Lock()
		d.threads = out.Threads
		if d.thread == nil && len(out.Threads) > 0 {
			d.thread = &out.Threads[0].ID
		}
		thread := d.thread
		if stopped.delveEntry && len(out.Threads) > 0 {
			stopped.delveEntry = len(out.Threads) == 1 && out.Threads[0].Name == "Dummy"
		}
		d.mu.Unlock()
		// Delve can pause before Go has started its first goroutine. Its
		// placeholder thread can continue, but it has no stack to step in.
		if thread == nil || stopped.delveEntry {
			return
		}
		d.refreshFrames(s, stopped, *thread)
	})
}

func (d *debugState) refreshFrames(s *debugSession, stopped *stoppedEvent, thread int) {
	d.call(d.app, "stackTrace", map[string]any{"threadId": thread, "startFrame": 0, "levels": 30}, func(body json.RawMessage) {
		var out struct {
			StackFrames []dapFrame `json:"stackFrames"`
		}
		if json.Unmarshal(body, &out) != nil {
			return
		}
		for index := range out.StackFrames {
			frame := &out.StackFrames[index]
			if file := frame.sourceFile(); file != "" {
				frame.Source.Path = remote.On(s.root, debugRebasePath(file, s.adapterRoot, s.root))
			}
		}
		d.mu.Lock()
		d.frames, d.framesFor = out.StackFrames, stopped
		if len(out.StackFrames) > 0 {
			top := out.StackFrames[0]
			d.frame = top.ID
			s.recordBreakpointHit(stopped, top)
			if stopped.Reason == "step" && top.Source.Reference > 0 {
				d.mu.Unlock()
				d.call(d.app, "continue", map[string]int{"threadId": thread}, func(json.RawMessage) {
					if d.sessionNow() == s && s.stopped == stopped {
						d.continued(s)
					}
				})
				return
			}
		} else {
			d.scopes, d.vars, d.variablesFor = nil, nil, debugFrameKey{}
			d.resetVariableTrail()
		}
		d.mu.Unlock()
		if len(out.StackFrames) > 0 {
			d.openFrame(out.StackFrames[0])
		}
	})
}

func (s *debugSession) recordBreakpointHit(stopped *stoppedEvent, top dapFrame) {
	// Revisiting a paused target can request the same stack again.
	file := top.sourceFile()
	if stopped.Reason != "breakpoint" || stopped.hits != 0 || file == "" || top.Line < 1 {
		return
	}
	if s.breakpointHits == nil {
		s.breakpointHits = make(map[debugSourceLine]int)
	}
	location := debugSourceLine{filepath.Clean(file), top.Line}
	s.breakpointHits[location]++
	stopped.hits = s.breakpointHits[location]
}

// openFrame shows a frame in the editor, and its scopes.
func (d *debugState) openFrame(frame dapFrame) {
	stopped := d.stopped
	if stopped == nil || d.framesFor != stopped {
		return
	}
	d.mu.Lock()
	d.frame = frame.ID
	d.variablesFor = debugFrameKey{}
	d.resetVariableTrail()
	selection := d.variableRequest
	d.mu.Unlock()
	if path := frame.sourceFile(); path != "" && frame.Line > 0 {
		a := d.app
		ed, tab := a.activeEditor(), a.activeTab()
		if ed != nil && ed.path == path && ed.preview == nil && !ed.live && !tab.transient && a.review.ed != ed {
			ed.whenRead(func(ed *editor) {
				if d.stopped != stopped || d.frame != frame.ID {
					return
				}
				text := ed.buf.Snapshot()
				start, _ := text.LineRange(min(frame.Line, text.LineCount()) - 1)
				ed.selectRange(start, start, false)
			})
			ed.vscroll.Focus()
		} else {
			a.openFileAt(path, frame.Line-1, true)
		}
	}
	d.call(d.app, "scopes", map[string]any{"frameId": frame.ID}, func(body json.RawMessage) {
		var out struct {
			Scopes []dapScope `json:"scopes"`
		}
		d.mu.Lock()
		current := d.variableRequest == selection && d.frame == frame.ID && d.stopped == stopped
		d.mu.Unlock()
		if !current || json.Unmarshal(body, &out) != nil {
			return
		}
		d.mu.Lock()
		d.scopes, d.variablesFor = out.Scopes, debugFrameKey{}
		if len(out.Scopes) == 0 || out.Scopes[0].VariablesReference <= 0 {
			d.vars = nil
		}
		d.mu.Unlock()
		if len(out.Scopes) > 0 && out.Scopes[0].VariablesReference > 0 {
			d.refreshVariables(out.Scopes[0].VariablesReference, out.Scopes)
		}
	})
}

func (d *debugState) refreshVariables(ref int, scopes []dapScope) {
	frame := debugFrameKey{d.stopped, d.frame}
	s := d.sessionNow()
	goLocals := s != nil && s.delve && len(scopes) > 0 && scopes[0].VariablesReference == ref &&
		(scopes[0].Name == "Locals" || scopes[0].Name == "Locals (warning: optimized function)")
	d.mu.Lock()
	d.variableRequest++
	request := d.variableRequest
	d.variablePending = true
	d.mu.Unlock()
	if s == nil {
		d.clearVariableRequest(request)
		return
	}
	clear := func() { d.clearVariableRequest(request) }
	d.call(d.app, "variables", map[string]any{"variablesReference": ref}, func(body json.RawMessage) {
		var out struct {
			Variables []dapVariable `json:"variables"`
		}
		if json.Unmarshal(body, &out) != nil {
			clear()
			return
		}
		if goLocals {
			out.Variables = slices.DeleteFunc(out.Variables, func(v dapVariable) bool {
				// Go names its anonymous return slots ~r0, ~r1, and so on.
				number, ok := strings.CutPrefix(v.Name, "~r")
				return ok && number != "" && strings.Trim(number, "0123456789") == "" && v.EvaluateName == ""
			})
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.target != s || d.variableRequest != request ||
			d.variableTrailFor != frame && len(d.variableTrail) > 0 || d.stopped != frame.stop || d.frame != frame.id {
			return
		}
		d.scopes, d.vars, d.variablesFor = scopes, out.Variables, frame
		d.variablePending = false
		root := ""
		if len(scopes) > 0 {
			root = scopes[0].Name
		}
		d.variableLevels(frame, scopes)[0] = debugVariableLevel{name: root, vars: out.Variables}
		if len(d.variableTrail) == 1 {
			d.variableLevel++
		}
	})
}

// clearVariableRequest leaves the view usable when a request never got a
// usable reply, without clearing a newer request's pending state.
func (d *debugState) clearVariableRequest(request uint64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.variableRequest == request {
		d.variablePending = false
	}
}

// resetVariableTrail drops the levels of a frame whose scope the view
// asks for anew. Call with mu held.
func (d *debugState) resetVariableTrail() {
	d.variableTrail, d.variableTrailFor = nil, debugFrameKey{}
	d.variableRequest++
	d.variableLevel++
	d.variablePending = false
	d.variableScroll.Y = 0
}

// variableLevels returns the levels shown for the frame, starting one at
// its root scope when its trail has not been made yet. Call with mu held.
func (d *debugState) variableLevels(frame debugFrameKey, scopes []dapScope) []debugVariableLevel {
	if d.variableTrailFor != frame || len(d.variableTrail) == 0 {
		name := ""
		if len(scopes) > 0 {
			name = scopes[0].Name
		}
		d.variableTrail = []debugVariableLevel{{name: name, vars: slices.Clone(d.vars)}}
		d.variableTrailFor = frame
	}
	return d.variableTrail
}

// enterVariable opens the children of one variable. The rows of its
// parent stay in the trail, so Back needs no adapter request.
func (d *debugState) enterVariable(v dapVariable) {
	d.mu.Lock()
	frame := debugFrameKey{d.stopped, d.frame}
	if d.variableTrailFor != frame || len(d.variableTrail) == 0 {
		d.mu.Unlock()
		return
	}
	d.variableTrail[len(d.variableTrail)-1].vars = slices.Clone(d.vars)
	d.variableRequest++
	request := d.variableRequest
	level := len(d.variableTrail)
	d.variablePending = true
	d.mu.Unlock()
	s := d.sessionNow()
	if s == nil {
		d.clearVariableRequest(request)
		return
	}
	clear := func() { d.clearVariableRequest(request) }
	d.call(d.app, "variables", map[string]any{"variablesReference": v.VariablesReference}, func(body json.RawMessage) {
		var out struct {
			Variables []dapVariable `json:"variables"`
		}
		if json.Unmarshal(body, &out) != nil {
			clear()
			return
		}
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.target != s || d.variableRequest != request ||
			d.variableTrailFor != frame || len(d.variableTrail) != level {
			return
		}
		d.variableTrail = append(d.variableTrail, debugVariableLevel{name: v.Name, vars: out.Variables})
		d.vars = slices.Clone(out.Variables)
		d.variablePending = false
		d.variableLevel++
		d.variableScroll.Y = 0
	})
}

// backVariable restores the parent of the level shown, from the trail's
// cached rows. It reports whether a level was left.
func (d *debugState) backVariable() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.variableTrail) < 2 {
		return false
	}
	d.variableRequest++
	d.variableLevel++
	d.variablePending = false
	d.variableScroll.Y = 0
	d.variableTrail = d.variableTrail[:len(d.variableTrail)-1]
	d.vars = slices.Clone(d.variableTrail[len(d.variableTrail)-1].vars)
	return true
}

func (d *debugState) queueBreakpoints(path string, line int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, session := range d.sessions {
		if remote.HostOf(path) != remote.HostOf(session.root) {
			continue
		}
		session.knownSources[path] = true
		if session.finishing {
			continue
		}
		session.pending[path] = true
		delete(session.confirmed[path], line)
		select {
		case session.changes <- struct{}{}:
		default:
		}
	}
}

type dapBreakpoint struct {
	ID       *int   `json:"id"`
	Verified bool   `json:"verified"`
	Message  string `json:"message"`
}

func (d *debugState) syncBreakpoints(ctx context.Context, session *debugSession) error {
	d.mu.Lock()
	if session.finishing {
		d.mu.Unlock()
		return nil
	}
	pending := make(map[string][]breakpoint, len(session.pending))
	for path := range session.pending {
		pending[path] = slices.Clone(d.breakpoints[path])
		session.knownSources[path] = true
	}
	clear(session.pending)
	d.mu.Unlock()
	var failures []error
	for _, path := range slices.Sorted(maps.Keys(pending)) {
		list := pending[path]
		requested := make([]map[string]int, len(list))
		for index, bp := range list {
			requested[index] = map[string]int{"line": bp.line + 1}
		}
		args := map[string]any{"source": map[string]string{"path": hostPath(debugRebasePath(path, session.root, session.adapterRoot))}, "breakpoints": requested}
		body, err := d.setAdapterBreakpoints(ctx, session, args, path)
		var response struct{ Breakpoints []dapBreakpoint }
		if err == nil {
			err = json.Unmarshal(body, &response)
		}
		if err != nil {
			d.mu.Lock()
			if !session.finishing && !session.pending[path] {
				session.pending[path] = true
			}
			d.mu.Unlock()
			failures = append(failures, err)
			continue
		}
		d.mu.Lock()
		if !session.pending[path] {
			results := make(map[int]dapBreakpoint, len(list))
			for index := range min(len(response.Breakpoints), len(list)) {
				results[list[index].line] = response.Breakpoints[index]
			}
			if len(results) == 0 {
				delete(session.confirmed, path)
			} else {
				session.confirmed[path] = results
			}
		}
		d.mu.Unlock()
	}
	if len(pending) > 0 {
		d.app.invalidate()
	}
	return errors.Join(failures...)
}

func (d *debugState) setAdapterBreakpoints(ctx context.Context, session *debugSession, args map[string]any, path string) (json.RawMessage, error) {
	d.mu.Lock()
	if !session.finishing {
		session.knownSources[path] = true
	}
	d.mu.Unlock()
	return session.client.Call(ctx, "setBreakpoints", args)
}

func (d *debugState) finishWithoutBreakpoints(ctx context.Context, session *debugSession) error {
	d.mu.Lock()
	if session.ctx.Err() != nil || session.client == nil {
		d.mu.Unlock()
		return nil
	}
	paths := slices.Sorted(maps.Keys(session.knownSources))
	stopped := session.stopped
	thread := d.thread
	session.finishing, session.finishCleared = true, false
	clear(session.pending)
	d.mu.Unlock()
	for _, path := range paths {
		args := map[string]any{"source": map[string]string{"path": hostPath(debugRebasePath(path, session.root, session.adapterRoot))},
			"breakpoints": []map[string]int{}}
		if _, err := session.client.Call(ctx, "setBreakpoints", args); err != nil {
			d.mu.Lock()
			session.finishing, session.finishSent = false, false
			for _, pending := range paths {
				session.pending[pending] = true
			}
			d.mu.Unlock()
			return err
		}
	}
	d.mu.Lock()
	session.finishCleared = true
	if stopped == nil {
		session.stopped = nil
		d.mu.Unlock()
		return nil
	}
	if thread == nil {
		if stopped.ThreadID != nil {
			thread = stopped.ThreadID
		} else if len(d.threads) > 0 {
			thread = &d.threads[0].ID
		}
	}
	d.mu.Unlock()
	if thread == nil {
		return nil
	}
	_, err := session.client.Call(ctx, "continue", map[string]int{"threadId": *thread})
	if err == nil {
		d.continued(session)
	}
	return err
}

func (a *app) debugFinish() {
	d := &a.debug
	d.mu.Lock()
	session := d.target
	if session == nil {
		d.mu.Unlock()
		return
	}
	if d.status == locales.DebugRunning() && d.stopped == nil {
		session.finishing, session.finishSent = true, false
		d.mu.Unlock()
		a.debugPause()
		return
	}
	d.mu.Unlock()
	select {
	case session.finish <- struct{}{}:
	default:
	}
}

// toggleBreakpoint turns the breakpoint at the caret on or off.
func (a *app) toggleBreakpoint() {
	d := a.activeEditor()
	if d == nil || d.path == "" {
		return
	}
	line := d.buf.Snapshot().LineAt(d.sel[1])
	a.toggleBreakpointAt(d.path, line)
}

// toggleBreakpointAt is the gutter's way in.
func (a *app) toggleBreakpointAt(path string, line int) {
	a.debug.toggle(path, line)
	a.debug.queueBreakpoints(path, line)
	a.invalidate()
}

// removeBreakpointAt removes the breakpoint of a line, without adding one.
func (d *debugState) removeBreakpointAt(path string, line int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	list := d.breakpoints[path]
	for i, bp := range list {
		if bp.line == line {
			d.breakpoints[path] = append(list[:i], list[i+1:]...)
			if len(d.breakpoints[path]) == 0 {
				delete(d.breakpoints, path)
			}
			return
		}
	}
}

func (a *app) debugContinue() {
	a.debugStep("continue")
}

func (a *app) debugPause() {
	debug := &a.debug
	if debug.status != locales.DebugRunning() {
		return
	}
	debug.call(a, "threads", nil, func(body json.RawMessage) {
		var result struct{ Threads []dapThread }
		if debug.stopped == nil && json.Unmarshal(body, &result) == nil && len(result.Threads) > 0 {
			debug.call(a, "pause", map[string]int{"threadId": result.Threads[0].ID}, nil)
		}
	})
}

func (a *app) debugStep(command string) {
	debug := &a.debug
	stopped := debug.stopped
	if stopped != nil && debug.thread != nil && (command == "continue" || !stopped.delveEntry) {
		if command != "continue" {
			debug.mu.Lock()
			adapterFrame := debug.framesFor == stopped && len(debug.frames) > 0 && debug.frames[0].Source.Reference > 0
			debug.mu.Unlock()
			if adapterFrame {
				command = "continue"
			}
		}
		debug.call(a, command, map[string]int{"threadId": *debug.thread}, func(json.RawMessage) {
			if s := debug.sessionNow(); s != nil && s.stopped == stopped {
				debug.continued(s)
			}
		})
	}
}

func (d *debugState) continued(session *debugSession) {
	if session.stopped == nil {
		return
	}
	session.stopped = nil
	d.mu.Lock()
	if d.target == session {
		d.stopped, d.thread = nil, nil
		d.status = locales.DebugRunning()
	}
	d.mu.Unlock()
	if d.target == session {
		d.focusOtherTarget(session)
	}
}

func (a *app) debugStepOver() { a.debugStep("next") }
func (a *app) debugStepInto() { a.debugStep("stepIn") }
func (a *app) debugStepOut()  { a.debugStep("stepOut") }

// debugBreakpoints stops at the lines of a file, from the editor's
// margin and the Debug view alike.
func (a *app) debugBreakpoints(path string) []int {
	var lines []int
	for _, bp := range a.debug.at(path) {
		lines = append(lines, bp.line)
	}
	return lines
}

// removeDebugBreakpoint removes the breakpoint the Debug view shows.
func (a *app) removeDebugBreakpoint(path string, line int) {
	a.debug.removeBreakpointAt(path, line)
	a.debug.queueBreakpoints(path, line)
	a.invalidate()
}

// openDebugBreakpoint shows a file at a breakpoint's line.
func (a *app) openDebugBreakpoint(path string, line int) {
	a.openFileAt(path, max(line, 0), true)
}

func (a *app) debugStop() {
	d := &a.debug
	d.mu.Lock()
	program := d.program
	d.mu.Unlock()
	if program != nil {
		program.cancel()
	} else {
		d.stop()
	}
	a.invalidate()
}

// debugView shows the session status and the four debugging cards.
func (a *app) debugView(c *ui.Context, available float32) {
	m := a.pal.metricsOr()
	d := &a.debug
	d.mu.Lock()
	stopped, frames, scopes, output := d.stopped, slices.Clone(d.frames), slices.Clone(d.scopes), d.output
	active := d.session != nil
	frame := d.frame
	idle := !active && d.program == nil
	status, started, ended, file := d.status, d.started, d.ended, d.launchFile
	canContinue := stopped != nil && d.thread != nil && d.target != nil && !d.target.finishing
	canInspect := stopped != nil && d.framesFor == stopped
	canExpand := canInspect && d.variablesFor == (debugFrameKey{stopped, frame})
	var vars []dapVariable
	var variableTrail []debugVariableLevel
	if canExpand {
		variableTrail = slices.Clone(d.variableLevels(debugFrameKey{stopped, frame}, scopes))
		if !d.variablePending {
			vars = slices.Clone(d.vars)
		} else {
			vars = slices.Clone(variableTrail[len(variableTrail)-1].vars)
		}
	} else {
		vars = slices.Clone(d.vars)
	}
	variablePending := d.variablePending
	groupOpen := make(map[string]bool, len(d.groupOpen))
	for key, open := range d.groupOpen {
		groupOpen[key] = open
	}
	var bps []fileBreakpoint
	for _, path := range slices.Sorted(maps.Keys(d.breakpoints)) {
		for _, bp := range d.breakpointsForDisplay(path) {
			bps = append(bps, fileBreakpoint{path, bp})
		}
	}
	d.mu.Unlock()
	if d.consoleMax {
		a.debugConsole(c, available, output, status, started, ended)
		return
	}
	a.debugLaunchBar(c, file, idle, active, canContinue, status)
	ui.Scroll(c.Key("debug-scroll")).Grow(1).MinHeight(0).TrackScroll(&d.scroll).Children(func() {
		ui.Column(c).Padding(m.pad, m.pad, m.pad, m.pad).Gap(m.pad).Children(func() {
			groups := groupDebugFrames(frames)
			a.debugSection(c, "debug-frames", locales.DebugCallStack(), iconListTree, len(frames), 3, func() {
				if len(frames) == 0 {
					a.debugSectionEmpty(c, "debug-no-frames", locales.DebugNoFrames())
					return
				}
				for i, group := range groups {
					location := ""
					if path := group.frames[0].Source.Path; path != "" {
						location = filepath.Base(path) + ":" + strconv.Itoa(group.frames[0].Line)
					}
					count := len(group.frames)
					label := group.name
					if count > 1 {
						label += " ×" + strconv.Itoa(count)
					}
					open := groupOpen[group.key]
					selected := slices.ContainsFunc(group.frames, func(fr dapFrame) bool { return fr.ID == frame })
					a.debugFrameRow(c.Key("group-"+strconv.Itoa(i)), label, location, selected, open, func() {
						if canInspect {
							d.openFrame(group.frames[0])
						}
					}, func() {
						if d.groupOpen == nil {
							d.groupOpen = make(map[string]bool)
						}
						d.groupOpen[group.key] = !open
						a.invalidate()
					})
					if open {
						a.debugFrameTree(c.Key(i), group.frames, frame, canInspect, d)
					}
				}
			})
			a.debugSectionWithHeader(c, "debug-vars", locales.DebugVariables(), iconBraces, len(vars), 3, func() {
				if len(vars) == 0 {
					a.debugSectionEmpty(c, "debug-no-vars", locales.DebugNoVariables())
					return
				}
				for i, variable := range vars {
					a.debugVariableRow(c, "var-"+strconv.Itoa(i), variable, func() {
						if canExpand && !variablePending && variable.VariablesReference > 0 {
							d.enterVariable(variable)
						}
					})
				}
			}, func() {
				if len(variableTrail) > 0 {
					a.debugVariableTrail(c, variableTrail)
				}
			})
			a.debugSection(c, "debug-breakpoints", locales.DebugBreakpoints(), iconBug, len(bps), 0, func() {
				if len(bps) == 0 {
					a.debugSectionEmpty(c, "debug-no-bps", locales.DebugNoBreakpoints())
					return
				}
				for _, bp := range bps {
					a.debugBreakpointRow(c, bp.path, bp.breakpoint, active)
				}
			})
		})
	})
	a.debugConsole(c, available, output, status, started, ended)
}

const (
	debugToolbarButtons           = 6
	debugControlWidth     float32 = 28
	debugHitsWidth        float32 = 44
	debugToolbarBaseWidth         = debugControlWidth*debugToolbarButtons + 10
	debugToolbarHitsWidth         = debugToolbarBaseWidth + debugHitsWidth
)

func (a *app) debugToolbar(c *ui.Context, controlWidth float32) {
	p, m := a.pal, a.pal.metricsOr()
	d := &a.debug
	d.mu.Lock()
	session := d.target
	program := d.program
	active, stopped := d.session != nil, d.stopped
	finishing := session != nil && session.finishing
	xmakeStarting := session != nil && session.xmakeStarting
	canContinue := stopped != nil && d.thread != nil
	canStep := canContinue && !stopped.delveEntry && !finishing
	var hitLabel, hitTip string
	if shown := d.framesFor; shown != nil && shown.hits > 0 && len(d.frames) > 0 {
		hitLabel = locales.DebugBreakpointHits(shown.hits)
		top := d.frames[0]
		hitTip = filepath.Base(top.Source.Path) + ":" + strconv.Itoa(top.Line) + " · " + hitLabel
	}
	d.mu.Unlock()

	playLabel, playCommand, playIcon, play := locales.DebugRun(), "debug.run", iconPlay, a.runProgram
	playEnabled := !active
	if program != nil {
		playLabel, playCommand, playIcon, play = locales.DebugRunStop(), "debug.stop", iconStopSquare, a.debugStop
		playEnabled = program.ctx.Err() == nil
	}
	label, command, icon, run := locales.DebugStart(), "debug.start", iconBug, a.startDebug
	enabled := program == nil
	if active {
		label, command, icon, run, enabled = locales.DebugFinish(), "debug.finish", iconStopSquare, a.debugFinish, session != nil && !finishing
		if session == nil {
			label, command, enabled = locales.DebugStarting(), "", false
		} else if xmakeStarting {
			label, command, run = locales.DebugStop(), "debug.stop", a.debugStop
		} else if finishing {
			label = locales.DebugRunning()
		}
	}
	control := func(key, command, label string, icon *ui.SVG, enabled bool, run func()) {
		primary := key == "run" && !active || key == "debug" && active
		button := a.iconButtonBase(c.Key(key), icon, label, primary).Width(controlWidth).Shrink(0).KeepFocus().
			Tooltip(a.withKey(label, command))
		if !enabled {
			button.Opacity(0.4)
			return
		}
		if primary && !button.Hovered() && !button.Pressed() {
			button.Background(p.accentDim.Over(p.surface))
		}
		if button.Clicked() {
			a.post(run)
		}
	}
	ui.Row(c).Height(28).Gap(0).Padding(0, m.gap/2).AlignItems(ui.Center).MinWidth(0).Shrink(0).
		Radius(m.radius).Border(1, p.border).Background(p.surface).PassThrough().Children(func() {
		control("run", playCommand, playLabel, playIcon, playEnabled, play)
		control("debug", command, label, icon, enabled, run)
		ui.Box(c.Key("separator")).Width(1).Height(16).Shrink(0).Background(p.border)
		nextCommand := "debug.nextBreakpoint"
		if a.keyHint("debug.continue") != "" {
			nextCommand = "debug.continue"
		}
		control("next", nextCommand, locales.DebugNextBreakpoint(), iconNextBreakpoint, canContinue && !finishing, a.debugContinue)
		control("over", "debug.stepOver", locales.DebugStepOver(), iconStepOver, canStep, a.debugStepOver)
		control("into", "debug.stepInto", locales.DebugStepInto(), iconStepInto, canStep, a.debugStepInto)
		control("out", "debug.stepOut", locales.DebugStepOut(), iconStepOut, canStep, a.debugStepOut)
		if hitLabel != "" {
			ui.Row(c.Key("breakpoint-hits")).Width(debugHitsWidth).Shrink(0).Justify(ui.Center).Children(func() {
				ui.Text(c, hitLabel).FontSize(m.textMicro).FontFeatures("tnum").TextColor(p.muted).
					SingleLine().MinWidth(0).Shrink(1).Tooltip(hitTip)
			})
		}
	})
}

// debugSection is a card of the Debug view, open unless its head was
// clicked closed. Its count stays visible as the session changes state.
func (a *app) debugSection(c *ui.Context, key, title string, icon *ui.SVG, count, rows int, body func()) {
	a.debugSectionWithHeader(c, key, title, icon, count, rows, body, nil)
}

// debugSectionWithHeader builds a card whose optional header stays above
// its fixed-height scrolling body.
func (a *app) debugSectionWithHeader(c *ui.Context, key, title string, icon *ui.SVG, count, rows int, body, header func()) {
	p, m := a.pal, a.pal.metricsOr()
	label := p.title(title)
	card := ui.Column(c.Key(key)).FillWidth().MinWidth(0).Radius(10).Border(1, p.border).Background(p.surface).Clip()
	card.Children(func() {
		closed, explicit := a.debug.closed[key]
		open := !closed && (explicit || rows == 0 || count > 0 || a.debug.active())
		head := ui.ButtonBase(c.Key("head")).Row().FillWidth().MinWidth(0).Height(32).Padding(0, 9, 0, 9).Gap(7).
			AlignItems(ui.Center).Label(label).Expanded(open).Cursor(ui.CursorPointer)
		if head.Hovered() || head.FocusVisible() {
			head.Background(p.hover)
		}
		if head.Clicked() || head.Shortcut(0, ui.KeyEnter) {
			if a.debug.closed == nil {
				a.debug.closed = make(map[string]bool)
			}
			a.debug.closed[key] = open
		}
		head.Children(func() {
			ui.Icon(c, icon).FontSize(14).TextColor(p.muted).Shrink(0)
			ui.Text(c, label).FontSize(12).FontWeight(600).TextColor(p.text).SingleLine().Grow(1).MinWidth(0).Ellipsis("…")
			if count > 0 {
				ui.Box(c).Padding(1, 5, 1, 5).Radius(5).Background(p.text.Alpha(0.06)).Shrink(0).Children(func() {
					ui.Text(c, strconv.Itoa(count)).FontSize(m.textMicro).FontFeatures("tnum").TextColor(p.muted).SingleLine()
				})
			}
			chevron(c, open).FontSize(12).TextColor(p.muted).Shrink(0)
		})
		if open {
			if header != nil {
				header()
			}
			if rows > 0 && (count > 0 || a.debug.busy()) {
				if a.debug.sectionScroll == nil {
					a.debug.sectionScroll = make(map[string]*ui.ScrollState)
				}
				bodyScroll := a.debug.sectionScroll[key]
				if bodyScroll == nil {
					bodyScroll = &ui.ScrollState{}
					a.debug.sectionScroll[key] = bodyScroll
					if key == "debug-frames" {
						a.debug.framesScroll = *bodyScroll
					}
				}
				if key == "debug-frames" {
					bodyScroll = &a.debug.framesScroll
				} else if key == "debug-vars" {
					bodyScroll = &a.debug.variableScroll
				}
				scroll := ui.Scroll(c.Key("body")).FillWidth().MinWidth(0).Height(float32(rows) * (scmRowHeight + m.gap)).Shrink(0).
					TrackScroll(bodyScroll)
				if key == "debug-frames" {
					scroll.ScrollbarInsets(0, m.gap, 0, 0)
				}
				if key == "debug-frames" {
					scroll.DrawOver(func(pt *ui.Painter, r ui.Rect) {
						state := bodyScroll
						content := state.MaxY + r.H
						if content <= r.H {
							return
						}
						const width, trackInset float32 = 3, 3
						travel := r.H - 2*trackInset
						thumb := max(20, travel*r.H/content)
						at := (travel - thumb) * state.Y / max(state.MaxY, 1)
						pt.Fill(ui.Rect{X: r.X + r.W - m.gap - width, Y: r.Y + trackInset + at, W: width, H: thumb}, c.Theme().Scrollbar, width/2)
					})
				}
				scroll.Children(func() {
					ui.Column(c).FillWidth().MinWidth(0).Padding(0, 6, 0, 3).Children(body)
				})
			} else {
				ui.Column(c.Key("body")).FillWidth().MinWidth(0).Padding(0, 4, 5, 4).Children(body)
			}
		}
	})
}

func (a *app) debugSectionEmpty(c *ui.Context, key, text string) {
	p, m := a.pal, a.pal.metricsOr()
	ui.Row(c.Key(key)).FillWidth().MinWidth(0).Padding(0, 10, 10, 30).Children(func() {
		ui.Text(c, text).FontSize(m.textSmall).LineHeight(1.4).TextColor(p.muted).Grow(1).MinWidth(0)
	})
}

// debugFrameRow is one call-stack frame: its function, its source and its
// language tag, with the chosen frame marked by an accent bar.
func (a *app) debugFrameRow(c *ui.Context, name, location string, selected, open bool, run, toggle func()) {
	p, m := a.pal, a.pal.metricsOr()
	row := ui.Row(c).Height(scmRowHeight+m.gap).Gap(m.gap).AlignItems(ui.Center).Padding(0, m.pad).Label(name).Tooltip(location)
	if selected {
		row.Background(p.accent.Alpha(0.12)).Radius(m.radiusField)
	} else if row.Hovered() {
		row.Background(p.hover)
	}
	row.Children(func() {
		arrow := ui.ButtonBase(c.Key("tree")).Size(m.control/2, m.control/2).Radius(m.radius / 2).Shrink(0).
			AlignItems(ui.Center).Justify(ui.Center).Label(name + " " + locales.DebugCallStack()).Expanded(open).KeepFocus()
		arrow.Children(func() { chevron(c, open).FontSize(11).TextColor(p.faint) })
		if arrow.Clicked() {
			toggle()
		}
		mark := ui.Box(c.Key("mark")).Size(2, scmRowHeight-4).Radius(1).Shrink(0)
		if selected {
			mark.Background(p.accent)
		}
		tint := p.text
		if selected {
			tint = p.accent
		}
		ui.Text(c, name).FontSize(m.textSmall).TextColor(tint).SingleLine().Grow(1).Shrink(1).MinWidth(0).Ellipsis("…")
		if location != "" {
			ui.Text(c, location).FontSize(m.textMicro).TextColor(p.muted).SingleLine().Shrink(1).MinWidth(0)
		}
	})
	if row.Clicked() {
		run()
	}
}

// debugFrameTree shows each frame of a grouped call stack as a child.
func (a *app) debugFrameTree(c *ui.Context, frames []dapFrame, frame int, canInspect bool, d *debugState) {
	p, m := a.pal, a.pal.metricsOr()
	ui.Column(c).FillWidth().MinWidth(0).Draw(func(pt *ui.Painter, r ui.Rect) {
		pt.Fill(ui.Rect{X: r.X + m.pad*3, Y: r.Y, W: 1, H: r.H}, p.border, 0)
	}).Children(func() {
		for i, fr := range frames {
			location := "frame #" + strconv.Itoa(fr.ID)
			if fr.Source.Path != "" {
				location = filepath.Base(fr.Source.Path) + ":" + strconv.Itoa(fr.Line)
			}
			if fr.Column > 0 {
				location += ":" + strconv.Itoa(fr.Column)
			}
			row := ui.Row(c.Key("frame").Key(i)).FillWidth().Height(scmRowHeight).Padding(0, m.pad*5, 0, m.pad*5).Gap(m.gap).
				AlignItems(ui.Center).Label(fr.Name + " " + location).Tooltip(fr.Source.Path).
				Draw(func(pt *ui.Painter, r ui.Rect) {
					pt.Fill(ui.Rect{X: r.X + m.pad*3, Y: r.Y, W: m.pad * 2, H: 1}, p.border, 0)
				})
			if fr.ID == frame {
				row.Background(p.accentDim.Alpha(0.25))
			} else if row.Hovered() {
				row.Background(p.hover)
			}
			row.Children(func() {
				ui.Text(c, "#"+strconv.Itoa(fr.ID)).FontSize(m.textMicro).Font(a.settings.FontFamily).TextColor(p.accent).SingleLine().Shrink(0)
				ui.Text(c, location).FontSize(m.textMicro).TextColor(p.muted).SingleLine().Shrink(1).MinWidth(0)
			})
			if canInspect && row.Clicked() {
				d.openFrame(fr)
			}
		}
	})
}

// debugVariableTrail is the Variables card's single navigator: the path
// from the root scope to the level shown, and one control to its parent.
func (a *app) debugVariableTrail(c *ui.Context, levels []debugVariableLevel) {
	p, m := a.pal, a.pal.metricsOr()
	root := p.title(levels[0].name)
	if root == "" {
		root = p.title(locales.DebugVariables())
	}
	path := []string{root}
	for _, level := range levels[1:] {
		path = append(path, cmp.Or(level.name, p.title(locales.DebugVariables())))
	}
	label := strings.Join(path, " / ")
	back := locales.LeaderBack()
	if len(levels) > 1 {
		back = locales.DebugVariablesBack(cmp.Or(levels[len(levels)-2].name, root))
	}
	ui.Row(c.Key("variables-trail")).FillWidth().MinWidth(0).Height(m.control).Gap(m.gap).AlignItems(ui.Center).
		Padding(0, m.pad).Label(label).Children(func() {
		if len(levels) > 1 {
			button := ui.ButtonBase(c.Key("back")).Size(m.control/2, m.control/2).Radius(m.radius / 2).Shrink(0).
				AlignItems(ui.Center).Justify(ui.Center).Label(back).Tooltip(back).Cursor(ui.CursorPointer).KeepFocus()
			if button.Hovered() {
				button.Background(p.hover)
			}
			button.Children(func() { ui.Icon(c, iconChevronLeft).FontSize(11).TextColor(p.muted) })
			if button.Clicked() && a.debug.backVariable() {
				a.invalidate()
			}
		}
		ui.Text(c, label).FontSize(m.textMicro).FontWeight(m.weightBold).LetterSpacing(0.4).
			TextColor(p.faint).SingleLine().Grow(1).Shrink(1).MinWidth(0).Tooltip(label)
	})
}

// debugVariableRow is a name, its value and its type in three columns.
func (a *app) debugVariableRow(c *ui.Context, key string, v dapVariable, run func()) {
	p, m := a.pal, a.pal.metricsOr()
	row := ui.Row(c.Key(key)).Height(scmRowHeight+m.gap).Gap(m.pad).AlignItems(ui.Center).Padding(m.gap/2, m.pad).
		Label(v.Name + " = " + v.Value)
	if row.Hovered() {
		row.Background(p.hover)
	}
	row.Children(func() {
		ui.Text(c, v.Name).FontSize(m.textSmall).TextColor(p.text).SingleLine().Shrink(1).MinWidth(0).Basis(0).Grow(1)
		tint := p.text
		switch {
		case v.Value == "true" || v.Value == "false":
			tint = p.accent
		case strings.HasPrefix(v.Value, `"`) || v.Type == "string":
			tint = p.addedFg
		case len(v.Value) > 0 && strings.IndexByte("0123456789-", v.Value[0]) >= 0:
			tint = p.accent.Mix(p.text, 0.25)
		}
		ui.Text(c, v.Value).FontSize(m.textSmall).Font(a.settings.FontFamily).TextColor(tint).SingleLine().MinWidth(0).Basis(0).Grow(1.2).Ellipsis("…").Tooltip(strings.TrimSpace(v.Type + " " + v.Value))
	})
	if row.Clicked() {
		run()
	}
}

// debugBreakpointRow is a breakpoint in the Debug view: its file and line
// open, and its own button removes it.
func (a *app) debugBreakpointRow(c *ui.Context, path string, bp breakpoint, active bool) {
	p, m := a.pal, a.pal.metricsOr()
	name := filepath.Base(path)
	line := strconv.Itoa(bp.line + 1)
	label := name + ":" + line
	row := ui.Row(c.Key(path).Key(bp.line)).Height(scmRowHeight+m.gap).Gap(m.gap).AlignItems(ui.Center).
		Padding(0, m.pad).Label(label).Tooltip(cmp.Or(bp.message, path)).Radius(m.radius)
	if row.Hovered() {
		row.Background(p.hover)
	}
	row.Children(func() {
		dot := ui.Box(c.Key("dot")).Size(9, 9).Radius(m.radiusFull).Shrink(0).Border(1, p.dangerFg)
		if !active || bp.verified {
			dot.Background(p.dangerFg)
		}
		ui.Text(c, name).FontSize(m.textSmall).TextColor(p.text).SingleLine().Grow(1).Shrink(1).MinWidth(0)
		ui.Text(c, ":"+line).FontSize(m.textSmall).FontFeatures("tnum").TextColor(p.muted).SingleLine().Shrink(0)
		if row.Hovered() {
			if a.iconButton(c, iconX, locales.DebugRemoveBreakpoint(), false).Clicked() {
				a.removeDebugBreakpoint(path, bp.line)
			}
		}
	})
	if row.Clicked() {
		a.openDebugBreakpoint(path, bp.line)
	}
}

// debugStatus is the session in the status bar: its state, and a click
// opens the Debug view.
func (a *app) debugStatus(c *ui.Context) {
	if !a.debug.busy() {
		return
	}
	icon := iconPlay
	if a.debug.active() {
		icon = iconBug
	}
	p := a.pal
	status := a.debug.statusText()
	b := ui.ButtonBase(c.Key("status:debug")).Height(statusBarH-6).Padding(0, p.metricsOr().pad).Gap(5).
		Radius(p.metricsOr().radius).AlignItems(ui.Center).Label(locales.DebugShow()).Tooltip(status)
	if b.Hovered() {
		b.Background(p.hover)
	}
	b.Transition(hoverFade)
	b.Children(func() {
		ui.Icon(c, icon).FontSize(12).TextColor(p.accent)
		ui.Text(c, status).FontSize(p.metricsOr().textSmall).TextColor(p.statusFg).SingleLine()
	})
	if b.Clicked() {
		a.showDebug()
	}
}

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"fiveleaf/internal/dap"
	"fiveleaf/locales"
)

// debugVariablesFixture pauses a frame with a nested sample whose children
// come from a DAP adapter fixture, as the C++ QA fixture does.
func debugVariablesFixture(t *testing.T) (*harness, *debugState, *stoppedEvent, *debugVariablesAdapter) {
	t.Helper()
	h := newHarness(t, false)
	a, d := h.a, &h.a.debug
	session := d.newSession(nil, h.root)
	session.ready = true
	thread := 1
	stop := &stoppedEvent{Reason: "breakpoint", ThreadID: &thread}
	session.stopped = stop
	d.session = session
	d.focusTarget(session)
	adapter := startDebugVariablesAdapter(t, session)
	d.frames = []dapFrame{{ID: 1, Name: "main", Line: 8}}
	d.framesFor = stop
	d.frame = 1
	d.scopes = []dapScope{{Name: "Locals", VariablesReference: 1}}
	d.vars = []dapVariable{
		{Name: "sample", Value: "{...}", VariablesReference: 2},
		{Name: "count", Value: "5", Type: "int"},
	}
	d.variablesFor = debugFrameKey{stop, 1}
	a.showDebug()
	h.settle()
	return h, d, stop, adapter
}

func TestDebugVariablesNavigateBackFromCachedParents(t *testing.T) {
	h, d, stop, adapter := debugVariablesFixture(t)
	root := d.app.pal.title("Locals")
	back := locales.DebugVariablesBack("Locals")
	if _, ok := h.tt.Find(root); !ok {
		t.Fatalf("the root scope is not shown: %q", h.tt.Texts())
	}
	if err := h.tt.Click("sample = {...}"); err != nil {
		t.Fatal(err)
	}
	h.untilLong("the children of sample", func() bool {
		return len(d.variableTrail) == 2 && len(d.vars) == 2
	})
	if got := d.vars[0].Name; got != "position" {
		t.Fatalf("the first child = %q", got)
	}
	if _, ok := h.tt.Find(root + " / sample"); !ok {
		t.Fatalf("the child level did not show its path: %q", h.tt.Texts())
	}
	if _, ok := h.tt.Find(back); !ok {
		t.Fatalf("the back control is missing: %q", h.tt.Texts())
	}
	if calls := adapter.variableCalls(); calls != 1 {
		t.Fatalf("entering made %d DAP calls", calls)
	}
	if err := h.tt.Click("position = {...}"); err != nil {
		t.Fatal(err)
	}
	h.untilLong("the children of position", func() bool {
		return len(d.variableTrail) == 3 && len(d.vars) == 1 && d.vars[0].Value == "7"
	})
	if _, ok := h.tt.Find(root + " / sample / position"); !ok {
		t.Fatalf("the nested level did not show its path: %q", h.tt.Texts())
	}
	for _, parent := range []string{"sample", "Locals"} {
		if err := h.tt.Click(locales.DebugVariablesBack(parent)); err != nil {
			t.Fatal(err)
		}
		h.settle()
	}
	if len(d.variableTrail) != 1 || len(d.vars) != 2 || d.vars[0].Name != "sample" {
		t.Fatalf("two back clicks did not restore the cached root: %+v / %+v", d.variableTrail, d.vars)
	}
	if calls := adapter.variableCalls(); calls != 2 {
		t.Fatalf("going back made DAP calls: %d", calls)
	}
	if _, ok := h.tt.Find(back); ok {
		t.Fatal("the root level still shows a back control")
	}
	if err := h.tt.Click("sample = {...}"); err != nil {
		t.Fatal(err)
	}
	h.untilLong("the sample children again", func() bool { return len(d.variableTrail) == 2 })
	next := &stoppedEvent{Reason: "step", ThreadID: stop.ThreadID}
	d.target.stopped = next
	d.focusTarget(d.target)
	if len(d.variableTrail) != 0 || d.variableTrailFor != (debugFrameKey{}) {
		t.Fatalf("the new pause kept the old trail: %+v", d.variableTrail)
	}
}

func TestDebugVariablesBackStaysVisibleOnEmptyAndPendingLevels(t *testing.T) {
	h, d, _, adapter := debugVariablesFixture(t)
	adapter.hold.Store(true)
	if err := h.tt.Click("sample = {...}"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !d.variablePending || len(d.variableTrail) != 1 {
		t.Fatalf("the child request is not pending: %+v / %v", d.variableTrail, d.variablePending)
	}
	if err := h.tt.Click("count = 5"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !d.variablePending || len(d.variableTrail) != 1 {
		t.Fatal("clicking another row started a conflicting child request")
	}
	adapter.hold.Store(false)
	adapter.release()
	h.untilLong("the child level", func() bool { return len(d.variableTrail) == 2 })
	d.mu.Lock()
	d.variableTrail = append(d.variableTrail, debugVariableLevel{name: "empty", vars: nil})
	d.vars = nil
	d.mu.Unlock()
	h.settle()
	root := d.app.pal.title("Locals")
	back := locales.DebugVariablesBack("sample")
	if _, ok := h.tt.Find(root + " / sample / empty"); !ok {
		t.Fatalf("the empty level lost its path: %q", h.tt.Texts())
	}
	if _, ok := h.tt.Find(back); !ok {
		t.Fatalf("the empty level lost its back control: %q", h.tt.Texts())
	}
	if err := h.tt.Click(back); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if len(d.variableTrail) != 2 || len(d.vars) != 2 {
		t.Fatal("back from an empty level did not restore the cached sample")
	}
}

func TestDebugVariablesStaleReplyDoesNotReplaceLevel(t *testing.T) {
	h, d, stop, adapter := debugVariablesFixture(t)
	adapter.hold.Store(true)
	if err := h.tt.Click("sample = {...}"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	request := d.variableRequest
	session := d.target
	next := &stoppedEvent{Reason: "step", ThreadID: stop.ThreadID}
	session.stopped = next
	d.focusTarget(session)
	adapter.hold.Store(false)
	adapter.release()
	h.untilLong("the new stop's stack", func() bool { return d.framesFor == next })
	if d.variableRequest == request {
		t.Fatal("the new pause did not invalidate the pending child request")
	}
	if len(d.variableTrail) != 0 || len(d.vars) != 0 {
		t.Fatalf("a stale reply entered a child level: %+v / %+v", d.variableTrail, d.vars)
	}
}

func TestDebugVariablesBackCancelsPendingChild(t *testing.T) {
	h, d, _, adapter := debugVariablesFixture(t)
	if err := h.tt.Click("sample = {...}"); err != nil {
		t.Fatal(err)
	}
	h.untilLong("the sample level", func() bool { return len(d.variableTrail) == 2 })
	adapter.hold.Store(true)
	if err := h.tt.Click("position = {...}"); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if !d.variablePending {
		t.Fatal("the nested child request is not pending")
	}
	if err := h.tt.Click(locales.DebugVariablesBack("Locals")); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if d.variablePending || len(d.variableTrail) != 1 || d.vars[0].Name != "sample" {
		t.Fatalf("back did not restore the root: %+v / %+v", d.variableTrail, d.vars)
	}
	adapter.hold.Store(false)
	adapter.release()
	h.settle()
	if len(d.variableTrail) != 1 || d.vars[0].Name != "sample" {
		t.Fatal("the stale child reply entered a level after back")
	}
}

// debugVariablesAdapter answers the parts of DAP the Variables card asks
// for, with an in-memory TCP transport and an optional held reply.
type debugVariablesAdapter struct {
	calls   atomic.Int32
	hold    atomic.Bool
	replies chan struct{}
}

func (a *debugVariablesAdapter) variableCalls() int { return int(a.calls.Load()) }
func (a *debugVariablesAdapter) release()           { a.replies <- struct{}{} }

func startDebugVariablesAdapter(t *testing.T, session *debugSession) *debugVariablesAdapter {
	t.Helper()
	adapter := &debugVariablesAdapter{replies: make(chan struct{}, 4)}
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

// serve answers initialize, scopes and variables requests of the DAP
// client, keeping the nested sample of the C++ QA fixture.
func (a *debugVariablesAdapter) serve(conn net.Conn) {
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
		if _, err := reader.Read(data); err != nil {
			return
		}
		var request dap.Request
		if json.Unmarshal(data, &request) != nil {
			return
		}
		var arguments struct {
			VariablesReference int `json:"variablesReference"`
		}
		if request.Arguments != nil {
			body, _ := json.Marshal(request.Arguments)
			_ = json.Unmarshal(body, &arguments)
		}
		body := any(struct{}{})
		switch request.Command {
		case "variables":
			a.calls.Add(1)
			for a.hold.Load() {
				select {
				case <-a.replies:
				case <-time.After(10 * time.Millisecond):
				}
			}
			body = a.variables(arguments.VariablesReference)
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

func (a *debugVariablesAdapter) variables(ref int) map[string]any {
	rows := []map[string]any{}
	switch ref {
	case 1:
		rows = append(rows,
			map[string]any{"name": "sample", "value": "{...}", "variablesReference": 2},
			map[string]any{"name": "count", "value": "5", "type": "int"})
	case 2:
		rows = append(rows,
			map[string]any{"name": "position", "value": "{...}", "variablesReference": 3},
			map[string]any{"name": "count", "value": "5", "type": "int"})
	case 3:
		rows = append(rows, map[string]any{"name": "x", "value": "7", "type": "int"})
	}
	return map[string]any{"variables": rows}
}

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amackera/lazersword/internal/client"
	"github.com/amackera/lazersword/internal/model"
	"github.com/amackera/lazersword/internal/proto"
)

// fakeSup is a supervisor that knows one agent: it answers agent.get with
// the agent as it stands (not_found once it is nil), and pushes an event
// when a test changes it, if the client subscribed and events are on.
type fakeSup struct {
	mu          sync.Mutex
	agent       *proto.AgentView
	enc         *json.Encoder
	subscribed  chan struct{}
	noSubscribe bool // answer events.subscribe with an error
	gets        int
}

func agentIn(act model.Activity) *proto.AgentView {
	a := &proto.AgentView{Activity: act, Workspace: "stack"}
	a.ID, a.Name, a.Lifecycle = "ag_1", "fix/claude", model.LifecycleLive
	return a
}

func startFakeSup(t *testing.T, f *fakeSup) *client.Client {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "s")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	f.subscribed = make(chan struct{})
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		f.mu.Lock()
		f.enc = json.NewEncoder(conn)
		f.mu.Unlock()
		sc := bufio.NewScanner(conn)
		for sc.Scan() {
			var req proto.Request
			if json.Unmarshal(sc.Bytes(), &req) != nil {
				return
			}
			resp := proto.Response{V: 1, ID: req.ID}
			f.mu.Lock()
			switch req.Method {
			case "events.subscribe":
				if f.noSubscribe {
					resp.Error = &proto.Error{Code: proto.ErrBadRequest, Message: "no events here"}
				} else {
					resp.Result, _ = json.Marshal(proto.SubscribeResult{})
					close(f.subscribed)
				}
			case "agent.get":
				f.gets++
				if f.agent == nil {
					resp.Error = &proto.Error{Code: proto.ErrNotFound, Message: `no agent "fix/claude"; ` + "`lzr ls` shows them"}
				} else {
					resp.Result, _ = json.Marshal(f.agent)
				}
			}
			_ = f.enc.Encode(resp)
			f.mu.Unlock()
		}
	}()
	c, err := client.Dial(sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// set changes the agent; with push, subscribers hear of it.
func (f *fakeSup) set(a *proto.AgentView, push bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	was := f.agent
	f.agent = a
	if !push {
		return
	}
	ev := proto.Event{Seq: 1, Type: "agent.changed", Agent: a}
	if a == nil {
		ev.Type, ev.Agent = "agent.removed", was
	}
	_ = f.enc.Encode(proto.Push{V: 1, Event: &ev})
}

// runWait runs lzr wait and gives what it printed and its exit status.
func runWait(t *testing.T, c *client.Client, args ...string) (string, int, error) {
	t.Helper()
	var buf bytes.Buffer
	was := stdout
	stdout = &buf
	defer func() { stdout = was }()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err := cmdWait(ctx, c, args)
	code := 0
	var ee *exitError
	switch {
	case errors.As(err, &ee):
		code = ee.code
	case err != nil:
		code = 1
	}
	return buf.String(), code, err
}

// slowRecheck keeps the periodic agent.get out of a test about events.
func slowRecheck(t *testing.T, recheck, poll time.Duration) {
	t.Helper()
	wasR, wasP := waitRecheck, waitPoll
	waitRecheck, waitPoll = recheck, poll
	t.Cleanup(func() { waitRecheck, waitPoll = wasR, wasP })
}

func TestWaitReturnsAtOnceWhenAlreadyThere(t *testing.T) {
	f := &fakeSup{agent: agentIn(model.ActivityIdle)}
	c := startFakeSup(t, f)
	out, code, err := runWait(t, c, "fix/claude")
	if out != "idle\n" || code != 0 {
		t.Fatalf("got %q, exit %d, %v", out, code, err)
	}
}

// The state arrives as an event; the recheck is too far off to be what
// returned. A working agent with subagents is still working.
func TestWaitHearsTheEvent(t *testing.T) {
	slowRecheck(t, time.Hour, time.Hour)
	working := agentIn(model.ActivityWorking)
	working.Children = model.Children{Running: 2}
	f := &fakeSup{agent: working}
	c := startFakeSup(t, f)
	go func() {
		<-f.subscribed
		time.Sleep(50 * time.Millisecond)
		// Another agent's news, and this one's that is not a state, change nothing.
		other := agentIn(model.ActivityIdle)
		other.ID = "ag_2"
		f.mu.Lock()
		_ = f.enc.Encode(proto.Push{V: 1, Event: &proto.Event{Type: "agent.changed", Agent: other}})
		_ = f.enc.Encode(proto.Push{V: 1, Event: &proto.Event{Type: "transcript", Agent: agentIn(model.ActivityIdle)}})
		f.mu.Unlock()
		still := agentIn(model.ActivityWorking)
		still.Children = model.Children{Running: 1}
		f.set(still, true)
		time.Sleep(50 * time.Millisecond)
		f.set(agentIn(model.ActivityWaiting), true)
	}()
	out, code, err := runWait(t, c, "fix/claude")
	if out != "waiting\n" || code != 0 {
		t.Fatalf("got %q, exit %d, %v", out, code, err)
	}
	if f.gets != 1 {
		t.Fatalf("asked agent.get %d times; the events should have been enough", f.gets)
	}
}

// --until names the states: idle is passed over on the way to failed.
func TestWaitUntil(t *testing.T) {
	slowRecheck(t, time.Hour, time.Hour)
	f := &fakeSup{agent: agentIn(model.ActivityIdle)}
	c := startFakeSup(t, f)
	go func() {
		<-f.subscribed
		time.Sleep(50 * time.Millisecond)
		f.set(agentIn(model.ActivityWorking), true)
		f.set(agentIn(model.ActivityFailed), true)
	}()
	out, code, err := runWait(t, c, "fix/claude", "--until", "waiting,failed")
	if out != "failed\n" || code != 0 {
		t.Fatalf("got %q, exit %d, %v", out, code, err)
	}
	if _, _, err := runWait(t, c, "fix/claude", "--until", "asleep"); err == nil || !strings.Contains(err.Error(), "not a state") {
		t.Fatalf("a made-up state: %v", err)
	}
	if _, _, err := runWait(t, c); err == nil || !strings.Contains(err.Error(), "usage: lzr wait AGENT") {
		t.Fatalf("no agent: %v", err)
	}
}

// With no event stream it polls agent.get, and a change nobody announced is
// found the same way when there is one.
func TestWaitPolls(t *testing.T) {
	for _, noSub := range []bool{true, false} {
		slowRecheck(t, 20*time.Millisecond, 20*time.Millisecond)
		f := &fakeSup{agent: agentIn(model.ActivityWorking), noSubscribe: noSub}
		c := startFakeSup(t, f)
		go func() {
			time.Sleep(100 * time.Millisecond)
			f.set(agentIn(model.ActivityDone), false)
		}()
		out, code, err := runWait(t, c, "fix/claude")
		if out != "done\n" || code != 0 {
			t.Fatalf("no subscription %v: got %q, exit %d, %v", noSub, out, code, err)
		}
	}
}

func TestWaitTimesOut(t *testing.T) {
	f := &fakeSup{agent: agentIn(model.ActivityWorking)}
	c := startFakeSup(t, f)
	out, code, err := runWait(t, c, "fix/claude", "--timeout", "100ms")
	if out != "working\n" || code != exitTimeout {
		t.Fatalf("got %q, exit %d, %v", out, code, err)
	}
	if !strings.Contains(err.Error(), "did not reach idle, waiting, failed, done, interrupted within 100ms") {
		t.Fatalf("message: %v", err)
	}
}

func TestWaitGone(t *testing.T) {
	slowRecheck(t, time.Hour, time.Hour)
	// No such agent.
	f := &fakeSup{}
	c := startFakeSup(t, f)
	out, code, err := runWait(t, c, "fix/claude")
	if out != "" || code != exitGone || !strings.Contains(err.Error(), "no agent") {
		t.Fatalf("never there: got %q, exit %d, %v", out, code, err)
	}
	// Its record is dropped while we wait.
	f = &fakeSup{agent: agentIn(model.ActivityWorking)}
	c = startFakeSup(t, f)
	go func() {
		<-f.subscribed
		time.Sleep(50 * time.Millisecond)
		f.set(nil, true)
	}()
	out, code, err = runWait(t, c, "fix/claude")
	if out != "gone\n" || code != exitGone {
		t.Fatalf("removed: got %q, exit %d, %v", out, code, err)
	}
	// Its window closes, or its agent exits cleanly to the shell.
	for _, lc := range []model.Lifecycle{model.LifecycleGone, model.LifecycleShell} {
		f = &fakeSup{agent: agentIn(model.ActivityWorking)}
		c = startFakeSup(t, f)
		go func() {
			<-f.subscribed
			time.Sleep(50 * time.Millisecond)
			a := agentIn(model.ActivityUnknown)
			a.Lifecycle = lc
			f.set(a, true)
		}()
		out, code, err = runWait(t, c, "fix/claude")
		if out != "gone\n" || code != exitGone {
			t.Fatalf("%s: got %q, exit %d, %v", lc, out, code, err)
		}
	}
	// A turn that died with its process is failed, which was waited for.
	a := agentIn(model.ActivityFailed)
	a.Lifecycle = model.LifecycleShell
	f = &fakeSup{agent: a}
	c = startFakeSup(t, f)
	if out, code, err = runWait(t, c, "fix/claude"); out != "failed\n" || code != 0 {
		t.Fatalf("failed in a shell: got %q, exit %d, %v", out, code, err)
	}
}

func TestWaitJSON(t *testing.T) {
	f := &fakeSup{agent: agentIn(model.ActivityWaiting)}
	f.agent.Ask = &proto.Ask{Kind: "permission", Tool: "Bash"}
	c := startFakeSup(t, f)
	out, code, err := runWait(t, c, "fix/claude", "--json")
	if code != 0 {
		t.Fatalf("exit %d, %v", code, err)
	}
	var got proto.AgentView
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v in %q", err, out)
	}
	if got.ID != "ag_1" || got.Activity != model.ActivityWaiting || got.Ask == nil || got.Ask.Tool != "Bash" {
		t.Fatalf("record: %+v", got)
	}
}

func TestWaitIsDocumented(t *testing.T) {
	for name, text := range map[string]string{"usage": usage, "agent guide": agentGuide} {
		if !strings.Contains(text, "lzr wait AGENT [--until STATE[,STATE...]] [--timeout DUR]") {
			t.Errorf("%s lacks lzr wait", name)
		}
	}
}

package supervisor

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amackera/lazersword/internal/config"
	"github.com/amackera/lazersword/internal/proto"
	"github.com/amackera/lazersword/internal/updates"
)

// The TUI uses one connection for both maintenance and the desk. A slow
// update must leave that connection free to answer the next request.
func TestHarnessUpdateDoesNotBlockClient(t *testing.T) {
	s := New(config.Default(), nil, nil)
	release := make(chan struct{})
	s.harnesses.check = func(ctx context.Context, name, command string) updates.Result {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return updates.Result{Profile: name, Method: "unmanaged"}
	}
	conn, server := net.Pipe()
	defer conn.Close()
	defer close(release)
	go NewDaemon(s, "").serveConn(t.Context(), server)
	if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatal(err)
	}
	enc := json.NewEncoder(conn)
	for _, req := range []proto.Request{
		{V: proto.Version, ID: "1", Method: "harness.update", Params: json.RawMessage(`{"profile":"claude"}`)},
		{V: proto.Version, ID: "2", Method: "ping"},
	} {
		if err := enc.Encode(req); err != nil {
			t.Fatal(err)
		}
	}
	var resp proto.Response
	if err := json.NewDecoder(conn).Decode(&resp); err != nil || resp.ID != "2" || resp.Error != nil {
		t.Fatalf("expected ping before update, got %+v (%v)", resp, err)
	}
}

func TestHarnessReadingsAreSharedAndExpire(t *testing.T) {
	s := New(config.Default(), nil, nil)
	now := time.Unix(100, 0)
	s.now = func() time.Time { return now }
	var checks atomic.Int32
	s.harnesses.check = func(ctx context.Context, name, command string) updates.Result {
		checks.Add(1)
		if _, ok := ctx.Deadline(); !ok || command != name {
			t.Errorf("expected a bounded check of %q, got %q", name, command)
		}
		r := updates.Result{Profile: name}
		if name == "codex" {
			r.Available = "1.2.3"
		}
		return r
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			r := s.HarnessUpdates(t.Context(), proto.UpdatesParams{})
			if len(r.Updates) != 2 || r.Updates[0].Profile != "claude" || r.Updates[1].Profile != "codex" {
				t.Errorf("readings: %+v", r)
			}
		})
	}
	wg.Wait()
	if checks.Load() != 2 {
		t.Fatalf("checks for eight desks: %d", checks.Load())
	}
	now = now.Add(15 * time.Minute)
	s.HarnessUpdates(t.Context(), proto.UpdatesParams{})
	if checks.Load() != 3 {
		t.Fatal("expected only the unavailable release to retry")
	}
	now = now.Add(6 * time.Hour)
	s.HarnessUpdates(t.Context(), proto.UpdatesParams{})
	s.HarnessUpdates(t.Context(), proto.UpdatesParams{Refresh: true})
	if checks.Load() != 7 {
		t.Fatalf("checks after expiry and explicit refresh: %d", checks.Load())
	}
}

// Only the fake binaries exist on PATH. Each installer can run once, with
// exactly one argument, in the host home and without input from an agent.
func updateFixture(t *testing.T) *Service {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("PATH", dir)
	t.Setenv("FAIL", "")
	t.Setenv("INSTALL", "")
	s := New(config.Default(), nil, nil)
	for _, name := range []string{"claude", "codex"} {
		script := `#!/bin/sh
[ "$PWD" -ef "$HOME" ] && [ "$#" = 1 ] && [ "$1" = update ] || exit 1
if read answer; then exit 2; fi
name=${0##*/}
[ ! -f "$name.ran" ] || exit 3
echo ran > "$name.ran"
[ "$name" != "$FAIL" ] || exit 4
echo "${INSTALL:-1.1.0}" > "$name.version"
`
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0755); err != nil {
			t.Fatal(err)
		}
	}
	s.harnesses.check = func(_ context.Context, name, command string) updates.Result {
		r := updates.Result{Profile: name, Installed: "1.0.0", Available: "1.1.0", Method: "codex update"}
		if name == "claude" {
			r.Method = "automatic"
		}
		if b, err := os.ReadFile(filepath.Join(dir, name+".version")); err == nil {
			r.Installed = strings.TrimSpace(string(b))
		}
		r.Outdated = r.Installed != r.Available
		return r
	}
	return s
}

func TestHarnessUpdateRPC(t *testing.T) {
	s := updateFixture(t)
	d := NewDaemon(s, "")
	for _, params := range []string{`{}`, `{"profile":"shell"}`, `{"all":true,"profile":"codex"}`, `{"profile":"codex; echo bad"}`} {
		if _, err := d.dispatch(t.Context(), proto.Request{Method: "harness.update", Params: []byte(params)}); err == nil || err.Code != proto.ErrBadRequest {
			t.Fatalf("accepted %s", params)
		}
	}
	check := func(claude, codex bool) {
		t.Helper()
		res, err := d.dispatch(t.Context(), proto.Request{Method: "harness.updates"})
		if err != nil {
			t.Fatal(err)
		}
		rows := res.(proto.UpdatesResult).Updates
		if rows[0].Outdated != claude || rows[1].Outdated != codex {
			t.Fatalf("unexpected cache: %+v", rows)
		}
	}
	check(true, true)
	res, err := d.dispatch(t.Context(), proto.Request{Method: "harness.update", Params: []byte(`{"profile":"codex"}`)})
	if err != nil || res.([]proto.UpdateOutcome)[0].Failed {
		t.Fatalf("%v %v", res, err)
	}
	check(true, false)
	out, err := s.UpdateHarness(t.Context(), proto.UpdateParams{All: true})
	if err != nil || len(out) != 2 || out[0].Failed || out[1].Failed || !strings.Contains(out[1].Message, "current") {
		t.Fatalf("update all: %+v %v", out, err)
	}
	check(false, false)
}

func TestHarnessUpdateFailures(t *testing.T) {
	s := updateFixture(t)
	t.Setenv("FAIL", "claude")
	out, err := s.UpdateHarness(t.Context(), proto.UpdateParams{All: true})
	if err != nil || !out[0].Failed || out[1].Failed {
		t.Fatalf("independent outcomes: %+v %v", out, err)
	}
	for _, version := range []string{"1.0.0", "0.9.0", "1.0.1"} {
		s := updateFixture(t)
		t.Setenv("INSTALL", version)
		out, err := s.UpdateHarness(t.Context(), proto.UpdateParams{Profile: "codex"})
		if err != nil || !out[0].Failed {
			t.Fatalf("accepted %s: %+v %v", version, out, err)
		}
	}
}

func TestHarnessUnmanagedAndBusy(t *testing.T) {
	s := updateFixture(t)
	s.cfg.Profiles["codex"] = config.Profile{Shell: true, Command: []string{"codex"}}
	s.cfg.Profiles["claude"] = config.Profile{Command: []string{"wrapper", "claude"}}
	s.harnesses.check = func(context.Context, string, string) updates.Result {
		t.Error("ran a custom command")
		return updates.Result{}
	}
	out, err := s.UpdateHarness(t.Context(), proto.UpdateParams{All: true})
	if err != nil || out[0].Failed || out[1].Failed {
		t.Fatalf("skip: %+v %v", out, err)
	}
	out, err = s.UpdateHarness(t.Context(), proto.UpdateParams{Profile: "claude"})
	if err != nil || !out[0].Failed {
		t.Fatalf("named profile: %+v %v", out, err)
	}
	s.harnesses.applying.Lock()
	defer s.harnesses.applying.Unlock()
	if _, err := s.UpdateHarness(t.Context(), proto.UpdateParams{All: true}); err == nil || err.Code != proto.ErrUnavailable {
		t.Fatalf("parallel update: %v", err)
	}
}

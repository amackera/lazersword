package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amackera/lazersword/internal/client"
	"github.com/amackera/lazersword/internal/proto"
	"github.com/amackera/lazersword/internal/updates"
)

func TestUpdateNotices(t *testing.T) {
	m, f := testModel(mixedState())
	e := m.envs[0]
	e.Client = &client.Client{}
	results := []updates.Result{
		{Profile: "codex", Installed: "0.1.0", Available: "0.2.0", Outdated: true, Method: "codex update"},
		{Profile: "claude", Installed: "2.0.0", Available: "2.1.0", Outdated: true, Method: "automatic"},
		{Profile: "current", Installed: "1.0.0", Available: "1.0.0"},
	}
	f.replies["harness.updates"] = func(params, out any) error {
		if params != (proto.UpdatesParams{}) {
			t.Fatalf("the TUI should take the cached reading: %+v", params)
		}
		out.(*proto.UpdatesResult).Updates = results
		return nil
	}
	now := time.Now()
	cmd := m.pollUpdates(now)
	if cmd == nil || len(f.calls) != 0 {
		t.Fatal("polling should schedule a read without waiting for it")
	}
	selected := m.selKey
	run(m, cmd)
	if got := footerLine(m); !strings.Contains(got, "! 2 updates") {
		t.Fatalf("footer %q", got)
	}
	if m.unread != 0 || m.flash != "" || m.mode != modeNav || m.selKey != selected {
		t.Fatal("the update notice interrupted the desk")
	}
	m.fail("oops")
	if got := footerLine(m); !strings.Contains(got, "! 3 notices") {
		t.Fatalf("mixed footer %q", got)
	}
	press(m, "m")
	msgs := ansi.Strip(strings.Join(m.messageLines(120), "\n"))
	for _, want := range []string{"codex 0.1.0 → 0.2.0", "claude 2.0.0 → 2.1.0 (automatic)", "LZR_HOST='box' lzr update codex", "LZR_HOST='box' lzr update claude"} {
		if !strings.Contains(msgs, want) {
			t.Fatalf("messages missing %q: %q", want, msgs)
		}
	}
	press(m, "esc")
	if got := footerLine(m); !strings.Contains(got, "! 2 updates") {
		t.Fatalf("reading messages hid an outstanding update: %q", got)
	}
	if m.pollUpdates(now.Add(time.Second)) != nil {
		t.Fatal("every tick polls the supervisor")
	}
	e.Name = "box'$(cmd)"
	results = results[:1]
	results[0].Method = "unmanaged"
	run(m, m.pollUpdates(now.Add(5*time.Minute)))
	if got := strings.Join(m.updateNotices(), "\n"); !strings.Contains(got, `LZR_HOST='box'\''$(cmd)' lzr updates`) {
		t.Fatalf("unmanaged installation should point to the quoted host's instructions: %q", got)
	}
	results = nil
	run(m, m.pollUpdates(now.Add(10*time.Minute)))
	if got := footerLine(m); strings.Contains(got, "!") {
		t.Fatalf("stale update notice: %q", got)
	}
}

func TestUpdatePollConnections(t *testing.T) {
	m, f := testModel(proto.State{})
	e := m.envs[0]
	now := time.Now()
	if m.pollUpdates(now) != nil {
		t.Fatal("polled a disconnected host")
	}
	e.Client = &client.Client{}
	e.Off = true
	if m.pollUpdates(now) != nil {
		t.Fatal("polled a disabled host")
	}
	e.Off = false
	f.replies["harness.updates"] = func(params, out any) error {
		return errors.New("unknown method")
	}
	run(m, m.pollUpdates(now))
	if m.unread != 0 || m.flash != "" || footerLine(m) != "" {
		t.Fatal("a legacy supervisor should be quiet")
	}
	old := e.Client
	m.Update(redialed{env: 0, c: &client.Client{}})
	m.Update(updatesMsg{host: e, client: old, notices: []string{"stale"}})
	if len(m.updateNotices()) > 0 || m.pollUpdates(now.Add(time.Second)) == nil {
		t.Fatal("the new connection should get a fresh reading")
	}
}

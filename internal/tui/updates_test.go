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
	m.Update(updatesMsg{host: e, client: old, seq: e.updateSeq, result: proto.UpdatesResult{Updates: []updates.Result{{Profile: "codex", Outdated: true}}}})
	if len(m.updateNotices()) > 0 || m.pollUpdates(now.Add(time.Second)) == nil {
		t.Fatal("the new connection should get a fresh reading")
	}
}

func pendingReleases() []updates.Result {
	return []updates.Result{
		{Profile: "claude", Method: "automatic", Installed: "2.0.0", Available: "2.1.0", Outdated: true},
		{Profile: "codex", Method: "codex update", Installed: "0.1.0", Available: "0.2.0", Outdated: true},
	}
}

func TestUpdatePalettePopup(t *testing.T) {
	step := 0
	m, f := popupModel(t, func(p *modal) {
		step++
		switch step {
		case 1:
			popupType(p, "update agent cli")
			if len(p.shown) == 0 || p.shown[0].ID != "harness.update" {
				t.Fatalf("palette: %+v", p.shown)
			}
			popupPress(p, "enter")
		case 2:
			if len(p.shown) != 2 || !strings.Contains(p.req.Prompt, "box") {
				t.Fatalf("picker: %+v", p.req)
			}
			popupType(p, "codex")
			popupPress(p, "enter")
		case 3:
			screen := strings.Join(popupScreen(p), "\n")
			if p.req.Kind != popupConfirm || !strings.Contains(screen, "box") || !strings.Contains(screen, "codex 0.1.0 → 0.2.0") || strings.Contains(screen, "claude") {
				t.Fatalf("wrong confirmation: %q", screen)
			}
			popupPress(p, "y")
		default:
			t.Fatal("unexpected popup")
		}
	})
	m.envs[0].Client = &client.Client{}
	results := pendingReleases()
	f.replies["harness.updates"] = func(params, out any) error {
		if params.(proto.UpdatesParams).Refresh != (len(results) == 2) {
			t.Fatal("refresh before confirmation, cached read after install")
		}
		out.(*proto.UpdatesResult).Updates = results
		return nil
	}
	f.replies["harness.update"] = func(params, out any) error {
		if step != 3 || params != (proto.UpdateParams{Profile: "codex"}) {
			t.Fatalf("update at step %d: %+v", step, params)
		}
		results = results[:1]
		*out.(*[]proto.UpdateOutcome) = []proto.UpdateOutcome{{Profile: "codex", Message: "0.1.0 → 0.2.0"}}
		return nil
	}
	press(m, ":")
	if got := strings.Join(f.methods(), " "); got != "harness.updates harness.update harness.updates" {
		t.Fatalf("unexpected calls: %s", got)
	}
	if m.mode != modeNav || len(m.updateNotices()) != 1 || !strings.Contains(m.updateNotices()[0], "claude") || !strings.Contains(m.flash, "box: codex") {
		t.Fatalf("after update: %v %q %q", m.mode, m.updateNotices(), m.flash)
	}
}

func TestUpdateAllConfirmationAndBackgroundResult(t *testing.T) {
	m, f := testModel(mixedState())
	e := m.envs[0]
	e.Client = &client.Client{}
	m.dial = func(target *env) caller {
		if target != e {
			t.Fatal("selection change retargeted the request")
		}
		return f.dial(target)
	}
	results := pendingReleases()
	f.replies["harness.updates"] = func(params, out any) error {
		out.(*proto.UpdatesResult).Updates = results
		return nil
	}
	f.replies["harness.update"] = func(params, out any) error {
		if params != (proto.UpdateParams{All: true}) {
			t.Fatalf("wrong scope: %+v", params)
		}
		results = results[1:]
		*out.(*[]proto.UpdateOutcome) = []proto.UpdateOutcome{
			{Profile: "claude", Message: "2.0.0 → 2.1.0"},
			{Profile: "codex", Message: "installer failed", Failed: true},
		}
		return nil
	}
	act(m, "harness.update_all")
	for _, want := range []string{"box", "claude 2.0.0 → 2.1.0", "codex 0.1.0 → 0.2.0"} {
		if m.mode != modePrompt || !strings.Contains(m.input.Prompt, want) {
			t.Fatalf("confirmation missing %q: %q", want, m.input.Prompt)
		}
	}
	press(m, "enter")
	if _, ok := f.last("harness.update"); ok {
		t.Fatal("Enter alone installed updates")
	}
	act(m, "harness.update_all")
	press(m, "y")
	// A rebuild can move the cursor while the question is on the screen.
	m.rows[m.cursor].env = &env{Host: Host{Name: "other", Client: &client.Client{}}}
	_, cmd := m.Update(keyMsg("enter"))
	if _, ok := f.last("harness.update"); ok || !e.updating || m.mode != modeNav || cmd == nil {
		t.Fatal("installer should be scheduled in the background")
	}
	m.rows[m.cursor].env = e
	if ok, _ := needsUpdateHost(m); ok {
		t.Fatal("allowed another install on the same host")
	}
	run(m, cmd)
	if e.updating || len(m.updateNotices()) != 1 || !strings.Contains(m.lastError(), "box codex: installer failed") || !strings.Contains(m.flash, "claude") {
		t.Fatalf("partial failure: %q %q %v", m.lastError(), m.flash, m.updateNotices())
	}
}

func TestUpdateChecksAndCancellation(t *testing.T) {
	m, f := testModel(mixedState())
	e := m.envs[0]
	e.Client = &client.Client{}
	results := pendingReleases()
	results[0].Method, results[0].Detail = "unmanaged", "use package manager"
	f.replies["harness.updates"] = func(params, out any) error {
		if !params.(proto.UpdatesParams).Refresh {
			t.Fatal("manual check used cache")
		}
		out.(*proto.UpdatesResult).Updates = results
		return nil
	}
	act(m, "harness.check")
	if !strings.Contains(m.flash, "use package manager") || !strings.Contains(m.flash, "codex") || m.mode != modeNav {
		t.Fatalf("check: %q", m.flash)
	}
	late := m.checkUpdates(updateOne)
	press(m, ":")
	run(m, late)
	if m.mode != modePalette || m.choices != nil {
		t.Fatal("late response replaced an open palette")
	}
	press(m, "esc")
	act(m, "harness.update_all")
	if m.mode != modePrompt || m.updatePlan.params != (proto.UpdateParams{Profile: "codex"}) || strings.Contains(m.input.Prompt, "claude") {
		t.Fatal("all must only authorize eligible profiles")
	}
	press(m, "esc")
	act(m, "harness.update_all")
	e.Client = &client.Client{}
	press(m, "y")
	press(m, "enter")
	if m.lastError() == "" {
		t.Fatal("confirmation survived a reconnect")
	}
	results = results[:1]
	act(m, "harness.update")
	if m.mode != modeNav || !strings.Contains(m.flash, "use package manager") {
		t.Fatal("offered an unmanaged CLI")
	}
	if _, ok := f.last("harness.update"); ok {
		t.Fatal("installer ran without confirmation")
	}
}

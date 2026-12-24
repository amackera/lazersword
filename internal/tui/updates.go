package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amackera/lazersword/internal/client"
	"github.com/amackera/lazersword/internal/proto"
	"github.com/amackera/lazersword/internal/tmux"
	"github.com/amackera/lazersword/internal/updates"
)

type updateAction int

const (
	pollOnly updateAction = iota
	checkOnly
	updateOne
	updateAll
)

type updatesMsg struct {
	host   *env
	client *client.Client
	seq    uint64
	action updateAction
	result proto.UpdatesResult
	err    error
}

// Keep the target through the picker, confirmation and installation. A desk
// refresh can move the selection to a different host during any of them.
type updatePlan struct {
	host     *env
	client   *client.Client
	params   proto.UpdateParams
	versions string
}

type updateDone struct {
	plan     updatePlan
	outcomes []proto.UpdateOutcome
	err      error
}

func needsUpdateHost(m *Model) (bool, string) {
	e := m.env()
	switch {
	case e == nil || e.Off || e.Err != "" || e.Client == nil:
		return false, "select a connected host"
	case e.updating:
		return false, "update already running on " + e.Name
	}
	return true, ""
}

// The supervisor caches the release checks. Ask for its reading on the first
// tick after connecting and periodically so a CLI update clears the notice.
func (m *Model) pollUpdates(now time.Time) tea.Cmd {
	var cmds []tea.Cmd
	for _, e := range m.envs {
		if e.Off || e.Err != "" || e.Client == nil || e.updating || now.Before(e.updatesAfter) {
			continue
		}
		cmds = append(cmds, m.readUpdates(e, pollOnly, now))
	}
	return tea.Batch(cmds...)
}

func (m *Model) checkUpdates(action updateAction) tea.Cmd {
	e := m.env()
	m.waitingUpdates = e
	m.setFlash("Checking for updates on " + e.Name + "…")
	return m.readUpdates(e, action, time.Now())
}

func (m *Model) readUpdates(e *env, action updateAction, now time.Time) tea.Cmd {
	e.updatesAfter = now.Add(5 * time.Minute)
	e.updateSeq++
	call := m.dial(e)
	msg := updatesMsg{host: e, client: e.Client, seq: e.updateSeq, action: action}
	return func() tea.Msg {
		msg.err = call("harness.updates", proto.UpdatesParams{Refresh: action != pollOnly}, &msg.result)
		return msg
	}
}

func (m *Model) gotUpdates(msg updatesMsg) tea.Cmd {
	e := msg.host
	if e.Off || e.Err != "" || e.Client != msg.client || e.updateSeq != msg.seq {
		return nil
	}
	// A slow response must not open a popup over the user's next action.
	waiting := m.waitingUpdates == e && m.env() == e && m.mode == modeNav && m.popupDir == ""
	if msg.action != pollOnly && m.waitingUpdates == e {
		m.waitingUpdates = nil
	}
	if msg.err != nil {
		if msg.action != pollOnly { // older supervisors stay quiet on the background poll
			m.setFlash("")
			m.fail(e.Name + ": " + msg.err.Error())
		}
		return nil
	}
	e.updates = nil
	var eligible []updates.Result
	var summary []string
	for _, u := range msg.result.Updates {
		label := u.Profile + " " + u.Installed
		switch {
		case u.Outdated:
			label = versionChange(u)
			action := "lzr updates"
			if u.CanUpdate() {
				eligible = append(eligible, u)
				action = "lzr update " + u.Profile
			}
			if u.Method == "automatic" {
				label += " (automatic)"
			}
			e.updates = append(e.updates, label+"  LZR_HOST="+tmux.Quote([]string{e.Name})+" "+action)
		case u.Available != "":
			label += " current"
		default:
			label = strings.TrimSpace(label)
		}
		if u.Detail != "" {
			label += " · " + u.Detail
		}
		summary = append(summary, label)
	}
	if msg.action == pollOnly {
		return nil
	}
	if msg.action == checkOnly || !waiting || len(eligible) == 0 {
		m.setFlash(e.Name + ": " + strings.Join(summary, " · "))
		return nil
	}
	m.setFlash("")
	plan := updatePlan{host: e, client: msg.client}
	if msg.action == updateAll {
		return m.confirmUpdate(plan, eligible)
	}
	var choices []Action
	for _, u := range eligible {
		choices = append(choices, Action{ID: "update." + u.Profile, Title: versionChange(u), Enabled: always, Run: func(m *Model) tea.Cmd {
			return m.confirmUpdate(plan, []updates.Result{u})
		}})
	}
	return m.openChoice("update on "+e.Name+" › ", choices)
}

func versionChange(u updates.Result) string {
	return fmt.Sprintf("%s %s → %s", u.Profile, u.Installed, u.Available)
}

func (m *Model) confirmUpdate(plan updatePlan, targets []updates.Result) tea.Cmd {
	// If only one CLI is eligible, even "all" must not authorize another
	// installation that wasn't in the preview.
	plan.params.Profile = targets[0].Profile
	plan.versions = versionChange(targets[0])
	if len(targets) == 2 {
		plan.params = proto.UpdateParams{All: true}
		plan.versions += " · " + versionChange(targets[1])
	}
	m.updatePlan = &plan
	return m.openPrompt(promptUpdate)
}

func (m *Model) applyUpdate(plan updatePlan) tea.Cmd {
	e := plan.host
	if e.Off || e.Err != "" || e.Client != plan.client || e.updating {
		m.fail("Check updates on " + e.Name + " again before installing")
		return nil
	}
	e.updating = true
	e.updateSeq++
	m.setFlash("Updating on " + e.Name + " · " + plan.versions)
	call := m.dial(e)
	return func() tea.Msg {
		msg := updateDone{plan: plan}
		msg.err = call("harness.update", plan.params, &msg.outcomes)
		return msg
	}
}

func (m *Model) updated(msg updateDone) tea.Cmd {
	e := msg.plan.host
	if e.Client != msg.plan.client || e.Off || e.Err != "" {
		return nil
	}
	e.updating = false
	var completed []string
	if msg.err != nil {
		m.fail(e.Name + ": " + msg.err.Error())
	}
	for _, o := range msg.outcomes {
		if o.Failed {
			m.fail(e.Name + " " + o.Profile + ": " + o.Message)
		} else {
			completed = append(completed, o.Profile+" "+o.Message)
		}
	}
	m.setFlash("")
	if len(completed) > 0 {
		m.setFlash(e.Name + ": " + strings.Join(completed, " · "))
	}
	// The supervisor refreshed its cache after running each installer.
	return m.readUpdates(e, pollOnly, time.Now())
}

func (m *Model) updateNotices() []string {
	var out []string
	for _, e := range m.envs {
		if !e.Off && e.Err == "" {
			out = append(out, e.updates...)
		}
	}
	return out
}

package tui

// workspace.list in the palette: visible workspaces on every host, running or
// stopped, with how many open threads it has. Picking one narrows the list
// to its threads; "every workspace" at the top of the same list widens it
// again.

import (
	"fmt"
	"sort"

	tea "charm.land/bubbletea/v2"

	"github.com/amackera/lazersword/internal/model"
	"github.com/amackera/lazersword/internal/proto"
)

// inScope says whether the list shows workspace w of host e.
func (m *Model) inScope(e *env, w model.Workspace) bool {
	return !w.Hidden && (m.scope == nil || (m.scope.env == e && m.scope.id == w.ID))
}

// listWorkspaces offers visible workspaces to narrow the list to.
func (m *Model) listWorkspaces() tea.Cmd {
	var choices []Action
	if m.scope != nil {
		choices = append(choices, Action{ID: "scope:all", Title: "every workspace", Enabled: always, Run: func(m *Model) tea.Cmd {
			m.scope = nil
			m.rebuild()
			return nil
		}})
	}
	choices = append(choices, m.workspaceChoices("scope", false, (*Model).scopeTo)...)
	if len(choices) == 0 {
		return func() tea.Msg {
			return errMsg{fmt.Errorf("no visible workspaces; use workspace.unhide or workspace.new")}
		}
	}
	return m.openChoice("workspace › ", choices)
}

// workspaceChoices keeps the host with the choice, even when two hosts
// have a workspace of the same name.
func (m *Model) workspaceChoices(action string, hidden bool, pick func(*Model, *env, model.Workspace) tea.Cmd) []Action {
	var choices []Action
	for _, e := range m.envs {
		if e.Off {
			continue
		}
		ws := append([]model.Workspace(nil), e.state.Workspaces...)
		sort.SliceStable(ws, func(i, j int) bool { return ws[i].Name < ws[j].Name })
		for _, w := range ws {
			if w.Hidden != hidden {
				continue
			}
			title := w.Name + "  · " + workspaceSummary(e, w)
			if len(m.envs) >= 2 {
				title += " · " + e.Name
			}
			choices = append(choices, Action{ID: action + ":" + e.Name + "/" + w.ID, Title: title, Enabled: always, Run: func(m *Model) tea.Cmd {
				return pick(m, e, w)
			}})
		}
	}
	return choices
}

func (m *Model) pickVisibility(hide bool) tea.Cmd {
	action, empty := "hide", "no visible workspaces"
	if !hide {
		action, empty = "unhide", "no hidden workspaces"
	}
	choices := m.workspaceChoices(action, !hide, func(m *Model, e *env, w model.Workspace) tea.Cmd {
		message := w.Name + " visible"
		if hide {
			message = w.Name + " hidden · workspace.unhide to bring it back"
		}
		return m.call(e, "workspace."+action, proto.WorkspaceRef{Workspace: w.ID}, nil, message)
	})
	if len(choices) == 0 {
		return func() tea.Msg { return flashMsg(empty) }
	}
	return m.openChoice(action+" workspace › ", choices)
}

// workspaceSummary is a workspace's state and open threads, as the list says them.
func workspaceSummary(e *env, w model.Workspace) string {
	state := "running"
	if stopped(w) {
		state = "stopped"
	}
	n := 0
	for _, th := range e.state.Threads {
		if th.WorkspaceID == w.ID && th.Open() && !th.Settled() {
			n++
		}
	}
	switch n {
	case 0:
		return state
	case 1:
		return state + " · 1 thread"
	}
	return fmt.Sprintf("%s · %d threads", state, n)
}

// scopeTo narrows the list to w.
func (m *Model) scopeTo(e *env, w model.Workspace) tea.Cmd {
	m.scope = &stackID{env: e, id: w.ID, name: w.Name}
	m.rebuild()
	return nil
}

// forgetTarget is the workspace workspace.rm picked and asks about.
type forgetTarget struct {
	e *env
	w model.Workspace
}

// pickForget offers visible workspaces to forget; the one picked is asked about.
func (m *Model) pickForget() tea.Cmd {
	choices := m.workspaceChoices("forget", false, func(m *Model, e *env, w model.Workspace) tea.Cmd {
		m.forgetting = &forgetTarget{e, w}
		return m.openPrompt(promptRmWorkspace)
	})
	if len(choices) == 0 {
		return func() tea.Msg { return errMsg{fmt.Errorf("no workspaces to forget")} }
	}
	return m.openChoice("forget workspace › ", choices)
}

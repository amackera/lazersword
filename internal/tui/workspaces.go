package tui

// workspace.list in the palette: every workspace on every host, running or
// stopped, with how many open threads it has. Picking one narrows the list
// to its threads; "every workspace" at the top of the same list widens it
// again.

import (
	"fmt"
	"sort"

	tea "charm.land/bubbletea/v2"

	"github.com/amackera/lazersword/internal/model"
)

// workspaceScope is the one workspace the list is narrowed to.
type workspaceScope struct {
	host, id, name string
}

// inScope says whether the list shows workspace w of host e.
func (m *Model) inScope(e *env, w model.Workspace) bool {
	return m.scope == nil || (m.scope.host == e.Name && m.scope.id == w.ID)
}

// listWorkspaces offers every workspace to narrow the list to.
func (m *Model) listWorkspaces() tea.Cmd {
	many := len(m.envs) >= 2
	var choices []Action
	if m.scope != nil {
		choices = append(choices, Action{ID: "scope:all", Title: "every workspace", Enabled: always, Run: func(m *Model) tea.Cmd {
			m.scope = nil
			m.rebuild()
			return nil
		}})
	}
	for _, e := range m.envs {
		if e.Off {
			continue
		}
		ws := append([]model.Workspace(nil), e.state.Workspaces...)
		sort.SliceStable(ws, func(i, j int) bool { return ws[i].Name < ws[j].Name })
		for _, w := range ws {
			e, w := e, w
			title := w.Name + "  · " + workspaceSummary(e, w)
			if many {
				title += " · " + e.Name
			}
			choices = append(choices, Action{ID: "scope:" + e.Name + "/" + w.ID, Title: title, Enabled: always, Run: func(m *Model) tea.Cmd {
				return m.scopeTo(e, w)
			}})
		}
	}
	if len(choices) == 0 {
		return func() tea.Msg { return errMsg{fmt.Errorf("no workspaces; workspace.new in the palette makes one")} }
	}
	return m.openChoice("workspace › ", choices)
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
	m.scope = &workspaceScope{host: e.Name, id: w.ID, name: w.Name}
	m.rebuild()
	return nil
}

// forgetTarget is the workspace workspace.rm picked and asks about.
type forgetTarget struct {
	e *env
	w model.Workspace
}

// pickForget offers every workspace to forget; the one picked is asked about.
func (m *Model) pickForget() tea.Cmd {
	many := len(m.envs) >= 2
	var choices []Action
	for _, e := range m.envs {
		if e.Off {
			continue
		}
		ws := append([]model.Workspace(nil), e.state.Workspaces...)
		sort.SliceStable(ws, func(i, j int) bool { return ws[i].Name < ws[j].Name })
		for _, w := range ws {
			e, w := e, w
			title := w.Name + "  · " + workspaceSummary(e, w)
			if many {
				title += " · " + e.Name
			}
			choices = append(choices, Action{ID: "forget:" + e.Name + "/" + w.ID, Title: title, Enabled: always, Run: func(m *Model) tea.Cmd {
				m.forgetting = &forgetTarget{e, w}
				return m.openPrompt(promptRmWorkspace)
			}})
		}
	}
	if len(choices) == 0 {
		return func() tea.Msg { return errMsg{fmt.Errorf("no workspaces to forget")} }
	}
	return m.openChoice("forget workspace › ", choices)
}

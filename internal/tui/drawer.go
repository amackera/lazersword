package tui

// The drawer: the selected thread's shell, live, in a pane under the
// stage's column (drawershell.go). Folded there is nothing; open, the
// shell's pane is there while the selected thread has a shell that is not
// on the desk already. _ folds or opens it, remembered; s puts the keys in
// the shell, and prefix g brings them back.

import (
	tea "charm.land/bubbletea/v2"

	"github.com/amackera/lazersword/internal/model"
	"github.com/amackera/lazersword/internal/proto"
)

// drawerOpen is the shell's height, in rows.
const drawerOpen = 10

// ensureSides opens what goes beside the stage: the panel. The drawer's
// shell follows the selection (syncShell).
func (m *Model) ensureSides() tea.Cmd { return m.ensurePanel() }

// closeDrawer takes the shell's pane away and gives its viewer back.
func (m *Model) closeDrawer() {
	if m.shellPane != "" && m.killPane != nil {
		_ = m.killPane(m.shellPane)
	}
	m.shellPane, m.shellKey, m.shellBusy = "", "", false
	if release := m.releaseShellViewer(); release != nil {
		release()
	}
}

// toggleDrawer folds or opens the drawer, and remembers which. Opened on a
// thread with no shell, it says so, and stays open for the next thread
// that has one.
func (m *Model) toggleDrawer() tea.Cmd {
	m.drawerUp = !m.drawerUp
	p := readPrefs(m.prefsPath)
	p.DrawerOpen = m.drawerUp
	writePrefs(m.prefsPath, p)
	if m.drawerUp {
		if _, a := m.drawerShell(); a == nil {
			m.setFlash("no shell in this thread; " + m.keysFor("shell.new") + " opens one")
		}
	}
	return nil
}

// isEditor says whether a window is its thread's editor, <thread>/editor
// (docs/editor.md). It is a shell to lzr everywhere but in the drawer,
// which shows the thread's shell and nothing else.
func isEditor(a *proto.AgentView, th *proto.ThreadView) bool {
	return a.Name == th.Name+"/editor"
}

// drawerShell is the selected thread's first shell, never its editor.
func (m *Model) drawerShell() (*env, *proto.AgentView) {
	e, th := m.panelThread()
	if th == nil {
		return nil, nil
	}
	for i := range e.state.Agents {
		a := &e.state.Agents[i]
		if a.ThreadID == th.ID && a.Lifecycle != model.LifecycleGone && m.shellKind(e, a) && !isEditor(a, th) {
			return e, a
		}
	}
	return e, nil
}

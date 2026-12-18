package tui

// The overview folded to a strip (docs/desk.md, slice F): on the desk,
// lzr's pane narrows to a few cells, a thread a line with its state's mark
// and its name's start, for a narrow screen; one key brings it back, and
// the choice outlives the TUI. tmux does the resizing; lzr only says how
// wide its own pane is.

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	tea "charm.land/bubbletea/v2"
)

// prefs is what the TUI remembers between runs.
type prefs struct {
	Column bool `json:"column,omitempty"`
	Wide   int  `json:"wide,omitempty"` // lzr's width before it folded
	// PanelOpen opens the panel at the right of the desk; folded to a strip
	// is the default (panel.go).
	PanelOpen bool `json:"panel_open,omitempty"`
	// DrawerOpen opens the drawer, the thread's shell under the stage (drawer.go).
	DrawerOpen bool `json:"drawer_open,omitempty"`
	// ByWorkspace groups the list by workspace, in stacks (stacks.go).
	ByWorkspace bool `json:"by_workspace,omitempty"`
}

func readPrefs(path string) prefs {
	var p prefs
	if path == "" {
		return p
	}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &p)
	}
	return p
}

func writePrefs(path string, p prefs) {
	if path == "" {
		return
	}
	data, _ := json.Marshal(p)
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, append(data, '\n'), 0o644)
}

// resizeTmux sets a pane's width on lzr's tmux server.
func resizeTmux(socket string) func(pane string, width int) error {
	return func(pane string, width int) error {
		args := []string{}
		if socket != "" {
			args = append(args, "-L", socket)
		}
		return exec.Command("tmux", append(args, "resize-pane", "-t", pane, "-x", fmt.Sprint(width))...).Run()
	}
}

// columnWidth is the strip's width.
func (m *Model) columnWidth() int { return miniWidth }

// toggleColumn folds lzr's pane to its column, or back to the width it had.
func (m *Model) toggleColumn() tea.Cmd {
	d := m.deskEnv()
	if d == nil {
		return nil
	}
	if !m.column {
		m.wide = m.width
	}
	m.column = !m.column
	p := readPrefs(m.prefsPath)
	p.Column, p.Wide = m.column, m.wide
	writePrefs(m.prefsPath, p)
	m.rebuild() // folded, a thread is one line
	if !m.onDesk() && m.stage == "" {
		state := "back to its width"
		if m.column {
			state = "a strip"
		}
		m.setFlash("lzr is " + state + " once a pane is beside it")
		return nil
	}
	return m.applyColumn()
}

// applyColumn sets lzr's pane to the width the fold says.
func (m *Model) applyColumn() tea.Cmd {
	d := m.deskEnv()
	if d == nil || m.resizePane == nil {
		return nil
	}
	width := m.columnWidth()
	if !m.column {
		width = max(m.wide, m.deskWidth())
	}
	pane, resize := d.client.Pane, m.resizePane
	return func() tea.Msg {
		if err := resize(pane, width); err != nil {
			return errMsg{fmt.Errorf("resize lzr's pane: %v", err)}
		}
		return nil
	}
}

// deskChanged folds lzr again when the desk gets its first pane, since
// tmux sized lzr to the desk's width then; after that the layout is yours.
// With a stage nothing resized lzr, so there is nothing to fold again.
func (m *Model) deskChanged(before bool) tea.Cmd {
	if m.column && m.stage == "" && !before && m.onDesk() {
		return m.applyColumn()
	}
	return nil
}

// keepDeskWidth puts lzr back at its width when tmux hands it a share of a
// window resize (a client attaching at another size): with a stage beside
// it, lzr is always desk_width, or its column when folded.
func (m *Model) keepDeskWidth() tea.Cmd {
	if m.stage == "" || m.resizePane == nil {
		return nil
	}
	want := m.deskWidth()
	if m.column {
		want = m.columnWidth()
	}
	if m.width == want || want <= 0 {
		return nil
	}
	d := m.deskEnv()
	if d == nil {
		return nil
	}
	pane, resize := d.client.Pane, m.resizePane
	return func() tea.Msg { _ = resize(pane, want); return nil }
}

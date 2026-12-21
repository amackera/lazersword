package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// A file dropped on lzr's pane goes to the agent on the desk, and the keys
// stay with lzr.
func TestPasteGoesToTheAgentOnTheDesk(t *testing.T) {
	m := mixedModel()
	type pasted struct{ pane, text string }
	var got []pasted
	m.pastePane = func(pane, text string) error { got = append(got, pasted{pane, text}); return nil }
	agents := m.envs[0].state.Agents
	agents[0].PaneID, agents[2].PaneID = "%1", "%3"
	paste := func() {
		m2, cmd := m.Update(tea.PasteMsg{Content: "/tmp/Screen\\ Shot.png"})
		run(m2.(*Model), cmd)
	}
	selectAgent := func(id string) {
		for i, r := range m.rows {
			if (r.agent != nil && r.agent.ID == id) || (r.thread != nil && m.threadAgent(r.env, r.thread).ID == id) {
				m.cursor = i
				return
			}
		}
		t.Fatalf("no row for %s", id)
	}

	// Nothing on the desk: it says so.
	selectAgent("a1")
	paste()
	if len(got) != 0 || !strings.Contains(m.flash, "nothing on the desk") {
		t.Fatalf("empty desk: got %v flash %q", got, m.flash)
	}

	// One on the desk, another selected: the paste goes to the one there.
	agents[2].Desk = "@1"
	m.rebuild()
	selectAgent("a1")
	paste()
	if len(got) != 1 || got[0] != (pasted{"%3", "/tmp/Screen\\ Shot.png"}) {
		t.Fatalf("one on the desk: %v", got)
	}

	// Two on the desk: the selected one gets it, else lzr asks which.
	agents[0].Desk = "@1"
	m.rebuild()
	selectAgent("a1")
	paste()
	if len(got) != 2 || got[1].pane != "%1" {
		t.Fatalf("selected on the desk: %v", got)
	}
	selectAgent("a4")
	paste()
	if len(got) != 2 || !strings.Contains(m.flash, "several agents") {
		t.Fatalf("two on the desk, none selected: got %v flash %q", got, m.flash)
	}
}

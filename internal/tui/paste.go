package tui

import (
	"context"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amackera/lazersword/internal/model"
	"github.com/amackera/lazersword/internal/proto"
	"github.com/amackera/lazersword/internal/tmux"
)

// A paste that lands in lzr's pane, such as a screenshot dragged onto the
// terminal while the list had the keys, goes on to the agent on the desk:
// the selected one when it is there, else the only one there. The keys stay
// with lzr, and nothing is pressed after it.

// forwardPaste passes text to the desk's agent, or says why it cannot.
func (m *Model) forwardPaste(text string) tea.Cmd {
	if text == "" || m.pastePane == nil || m.mode != modeNav {
		return nil
	}
	a, why := m.pasteTarget()
	if a == nil {
		return func() tea.Msg { return flashMsg(why) }
	}
	paste, pane, name := m.pastePane, a.PaneID, a.Name
	return func() tea.Msg {
		if err := paste(pane, text); err != nil {
			return errMsg{fmt.Errorf("paste into %s: %w", name, err)}
		}
		return flashMsg("pasted into " + name)
	}
}

// pasteTarget is the agent a paste goes to: the selection's when it is on the desk, or
// the only one there. Box agents are left out; a path on this machine means
// nothing there.
func (m *Model) pasteTarget() (*proto.AgentView, string) {
	if a := m.target(); a != nil && m.atDesk(a) {
		if a.Desk == "" {
			return nil, a.Name + " is on a box; a paste goes only to an agent on this machine"
		}
		return a, ""
	}
	var on []*proto.AgentView
	for _, e := range m.envs {
		if e.Box != nil {
			continue
		}
		for i := range e.state.Agents {
			a := &e.state.Agents[i]
			if a.Desk != "" && a.PaneID != "" && a.Lifecycle != model.LifecycleGone {
				on = append(on, a)
			}
		}
	}
	switch len(on) {
	case 1:
		return on[0], ""
	case 0:
		return nil, "nothing on the desk to paste into"
	}
	return nil, "several agents on the desk; select the one to paste into"
}

// pasteTmux pastes on lzr's tmux server.
func pasteTmux(socket string) func(pane, text string) error {
	return func(pane, text string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return tmux.Server{SocketName: socket}.Paste(ctx, pane, text)
	}
}

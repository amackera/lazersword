package tui

// The stage (docs/desk.md, "The stage: nothing moves"): lzr's window always
// holds lzr and, to its right, the stage, so lzr's width does not change with
// the first pull or the last release. From a plain terminal lzr's window
// opens with the stage already there; inside a window of its own, lzr asks
// for it once, when the list first has rows to size a column by. A window
// lzr shares with panes it did not make is left as it is.

import (
	tea "charm.land/bubbletea/v2"

	"github.com/nornscode/lazersword/internal/proto"
)

// stagedMsg answers the request: the stage's pane, "" in a shared window;
// made when this request made it at the width asked.
type stagedMsg struct {
	pane string
	made bool
}

// askStage asks this machine's supervisor for the stage, once.
func (m *Model) askStage() tea.Cmd {
	d := m.deskEnv()
	if m.stageAsked || d == nil {
		return nil
	}
	c := m.dial(d)
	if c == nil {
		return nil
	}
	m.stageAsked = true
	width := m.deskWidth()
	if m.column {
		width = m.columnWidth()
	}
	params := proto.DeskStageParams{Client: d.client, Width: width}
	return func() tea.Msg {
		var res proto.DeskResult
		if err := c("desk.stage", params, &res); err != nil {
			// Too narrow a window, or a supervisor away: lzr works without a
			// stage, and an error nobody asked for is not worth the screen.
			return stagedMsg{}
		}
		return stagedMsg{pane: res.Target, made: res.Pulled}
	}
}

// staged keeps the answer. A stage that was already there was made at
// desk_width, so a folded lzr folds now. Otherwise lzr takes its width
// again: a window that grew before the answer came (lzr's window opening
// smaller than the client that attaches to it) gave lzr a share of it.
func (m *Model) staged(msg stagedMsg) tea.Cmd {
	m.stage = msg.pane
	if m.stage != "" && m.column && !msg.made {
		return m.applyColumn()
	}
	return m.keepDeskWidth()
}

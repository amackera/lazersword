package tui

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/amackera/lazersword/internal/client"
	"github.com/amackera/lazersword/internal/proto"
	"github.com/amackera/lazersword/internal/tmux"
)

type updatesMsg struct {
	host    *env
	client  *client.Client // ignore a reply from a previous connection
	notices []string
}

// The supervisor caches the release checks. Ask for its reading on the first
// tick after connecting and periodically so a CLI update clears the notice.
func (m *Model) pollUpdates(now time.Time) tea.Cmd {
	var cmds []tea.Cmd
	for _, e := range m.envs {
		if e.Off || e.Err != "" || e.Client == nil || now.Before(e.updatesAfter) {
			continue
		}
		e.updatesAfter = now.Add(5 * time.Minute)
		call, conn, name := m.dial(e), e.Client, e.Name
		cmds = append(cmds, func() tea.Msg {
			msg := updatesMsg{host: e, client: conn}
			var res proto.UpdatesResult
			if err := call("harness.updates", proto.UpdatesParams{}, &res); err != nil {
				return msg // older supervisors do not have this method
			}
			for _, u := range res.Updates {
				if !u.Outdated {
					continue
				}
				action := "lzr updates"
				if u.CanUpdate() {
					action = "lzr update " + u.Profile // CanUpdate accepts only codex and claude
				}
				label := fmt.Sprintf("%s %s → %s", u.Profile, u.Installed, u.Available)
				if u.Method == "automatic" {
					label += " (automatic)"
				}
				msg.notices = append(msg.notices, label+"  LZR_HOST="+tmux.Quote([]string{name})+" "+action)
			}
			return msg
		})
	}
	return tea.Batch(cmds...)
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

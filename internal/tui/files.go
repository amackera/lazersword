package tui

// `e` is a quick way into a thread's files: a list of the ones its agents
// touched, the last on top, then the rest of its diff, and the one picked
// opens in the editor in a popup over the desk, rooted at its repository in
// the thread's worktree, on the thread's host (over ssh for a box). Quitting
// the editor closes the popup and the keys are back in lzr. Every open is a
// fresh editor: nothing lingers to keep track of across worktrees.

import (
	"fmt"
	"os/exec"
	"path"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nornscode/lazersword/internal/config"
	"github.com/nornscode/lazersword/internal/model"
	"github.com/nornscode/lazersword/internal/proto"
	"github.com/nornscode/lazersword/internal/tmux"
)

// filesMsg is a thread's files, listed for e.
type filesMsg struct {
	env  int
	name string
	res  proto.ThreadFilesResult
}

// editDone is an editor closed; err when it could not run.
type editDone struct{ err error }

// filesable says whether e can list the files of th.
func (m *Model) filesable(th *proto.ThreadView) (bool, string) {
	e := m.env()
	switch {
	case th == nil:
		return false, "no thread selected"
	case e == nil:
		return false, "no host"
	case th.Planned:
		return false, th.Name + " is planned and has no worktrees yet"
	case m.workspaceKind(e, th.WorkspaceID) == "managed":
		return false, th.Name + " lives inside a container; nothing outside it can open its files"
	}
	return true, ""
}

// listFiles asks the thread's host for its files.
func (m *Model) listFiles(th *proto.ThreadView) tea.Cmd {
	e := m.env()
	c := m.dial(e)
	if c == nil {
		return func() tea.Msg { return errMsg{fmt.Errorf("%s is unreachable", e.Name)} }
	}
	idx, id, name := e.idx, th.ID, th.Name
	return func() tea.Msg {
		var res proto.ThreadFilesResult
		if err := c("thread.files", proto.ThreadRef{Thread: id}, &res); err != nil {
			return errMsg{err}
		}
		return filesMsg{env: idx, name: name, res: res}
	}
}

// gotFiles offers the files to pick one to open.
func (m *Model) gotFiles(msg filesMsg) tea.Cmd {
	if len(msg.res.Files) == 0 {
		m.setFlash(msg.name + " has no files its agents touched or changed")
		return nil
	}
	if msg.env < 0 || msg.env >= len(m.envs) {
		return nil
	}
	e := m.envs[msg.env]
	now := time.Now()
	choices := make([]Action, len(msg.res.Files))
	for i, f := range msg.res.Files {
		f := f
		choices[i] = Action{
			ID:      "file:" + f.Path,
			Title:   fileTitle(f, now),
			Enabled: always,
			Run:     func(m *Model) tea.Cmd { return m.editFile(e, msg.res.Dir, f.Path) },
		}
	}
	return m.openChoice("open "+msg.name+" › ", choices)
}

// fileTitle is a file as the list shows it: its path, then what an agent
// did to it and when, and git's letter for it against main.
func fileTitle(f proto.ThreadFile, now time.Time) string {
	var tags []string
	if f.Touch != "" {
		tags = append(tags, f.Touch)
	}
	if !f.At.IsZero() {
		tags = append(tags, model.FormatAge(now.Sub(f.At))+" ago")
	}
	if f.Status != "" {
		tags = append(tags, f.Status)
	}
	if len(tags) == 0 {
		return f.Path
	}
	return f.Path + "  · " + strings.Join(tags, " · ")
}

// editorArgv opens rel, a path under the thread's dir whose first element is
// the repository, in the editor, from the repository's worktree: the
// configured editor, else $VISUAL, else $EDITOR, else vi, as the file's host
// knows them.
func editorArgv(cfg config.Config, dir, rel string) []string {
	repo, file, ok := strings.Cut(rel, "/")
	if !ok {
		repo, file = ".", rel
	}
	// eval, as git does, so an $EDITOR with its own quoting works.
	editor := `eval "exec ${VISUAL:-${EDITOR:-vi}}" '"$2"'`
	if t := strings.TrimSpace(cfg.Defaults.Editor); t != "" {
		if strings.Contains(t, "{file}") {
			editor = "exec " + strings.ReplaceAll(t, "{file}", `"$2"`)
		} else {
			editor = "exec " + t + ` "$2"`
		}
	}
	return []string{"sh", "-c", `cd "$1" && ` + editor, "eg-edit", path.Join(dir, repo), file}
}

// editFile opens the file in a popup over the desk, or, where none can open,
// in lzr's own terminal until the editor quits.
func (m *Model) editFile(e *env, dir, rel string) tea.Cmd {
	argv := editorArgv(m.cfg, dir, rel)
	if e.Box != nil {
		argv = e.Box.Wrap(argv)
	}
	if d := m.deskEnv(); d != nil && d.client.Pane != "" && m.editor != nil {
		client, open := d.client, m.editor
		return func() tea.Msg { return editDone{open(client, argv)} }
	}
	return tea.ExecProcess(exec.Command(argv[0], argv[1:]...), func(err error) tea.Msg { return editDone{err} })
}

func (m *Model) editClosed(msg editDone) {
	if msg.err != nil {
		m.setFlash("editor: " + msg.err.Error())
	}
}

// editorTmux opens argv in a popup nearly the size of the client.
func editorTmux(socket string) func(client proto.ClientInfo, argv []string) error {
	return func(client proto.ClientInfo, argv []string) error {
		big := func(n int) int { return max(20, n*9/10) }
		return displayPopup(socket, client, big, big, tmux.Quote(argv))
	}
}

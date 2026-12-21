package supervisor

// A thread's editor (docs/editor.md): one window, <thread>/editor, running
// the person's own Neovim in the thread's first worktree, opened on demand
// and found again after that, like the thread's shell. lzr starts it
// listening on a socket it keeps per thread, which is how a file is shown in
// the one already running (thread.editor with a file, `lzr open`), and with
// the plugin of internal/editor sourced after the person's config, which is
// how a note comes back from it (thread.note, `lzr note`).
//
// lzr owns the state on both sides: which thread a file belongs to, where
// its editor listens, and which agent a note goes to and in what words. The
// editor knows a file and two line numbers.
//
// The window is a shell to lzr, not an agent: it runs no profile, reports
// nothing, and is never what a thread's name means where an agent is asked
// for. Quitting the editor closes its pane.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	pathpkg "path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/amackera/lazersword/internal/editor"
	"github.com/amackera/lazersword/internal/model"
	"github.com/amackera/lazersword/internal/proto"
	"github.com/amackera/lazersword/internal/tmux"
)

// How lzr reaches a running editor; a test without Neovim replaces them.
var (
	editorOpen  = editor.Open
	editorAlive = editor.Alive
	editorFind  = exec.LookPath
)

// editorStartup is how long a window that was just opened may take to
// listen: a config with many plugins is not instant.
var editorStartup = 10 * time.Second

// threadEditorName is the window of a thread's editor.
func threadEditorName(thread string) string { return threadWindowName(thread, "editor") }

// isThreadEditor says whether an agent's name is the editor of thread.
func isThreadEditor(name, thread string) bool { return name == threadEditorName(thread) }

// editorCommand is the Neovim a thread's editor runs: [defaults] nvim, a
// name or a path with any arguments of its own, else nvim.
func (s *Service) editorCommand() []string {
	if f := strings.Fields(s.cfg.Defaults.Nvim); len(f) > 0 {
		return f
	}
	return []string{"nvim"}
}

// editorSocket is where a thread's editor listens. The thread's id names
// it, so a rename moves nothing.
func (s *Service) editorSocket(threadID string) string {
	return filepath.Join(filepath.Dir(s.cfg.Paths.Socket), "editors", threadID+".sock")
}

// threadOfPath is the open thread whose folder holds path, or nil. Call
// with s.mu held.
func (s *Service) threadOfPath(path string) *model.Thread {
	paths := []string{filepath.Clean(path)}
	if real, err := filepath.EvalSymlinks(path); err == nil && real != paths[0] {
		paths = append(paths, real)
	}
	var found *model.Thread
	for _, t := range s.threads {
		if !t.Open() || t.Dir == "" {
			continue
		}
		for _, p := range paths {
			if (p == t.Dir || strings.HasPrefix(p, t.Dir+"/")) && (found == nil || len(t.Dir) > len(found.Dir)) {
				found = t
			}
		}
	}
	return found
}

// editorThread is the thread an editor request is about: the one ref names,
// else the open one whose folder holds file.
func (s *Service) editorThread(ref, file string) (model.Workspace, model.Thread, *proto.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var t *model.Thread
	switch {
	case ref != "":
		var perr *proto.Error
		if t, perr = s.resolveThread(ref); perr != nil {
			return model.Workspace{}, model.Thread{}, perr
		}
	case filepath.IsAbs(file):
		if t = s.threadOfPath(file); t == nil {
			return model.Workspace{}, model.Thread{}, &proto.Error{Code: proto.ErrNotFound, Message: file + " is in no open thread's folder; -t THREAD says which thread"}
		}
	default:
		return model.Workspace{}, model.Thread{}, &proto.Error{Code: proto.ErrBadRequest, Message: "no thread given: -t THREAD, or a file inside a thread's folder"}
	}
	switch {
	case !t.Open():
		return model.Workspace{}, model.Thread{}, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("thread %s is closed", t.Name)}
	case t.Planned:
		return model.Workspace{}, model.Thread{}, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("thread %s is planned; lzr thread start %s first", t.Name, t.Name)}
	case len(t.Components) == 0:
		return model.Workspace{}, model.Thread{}, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("thread %s has no worktrees", t.Name)}
	}
	w := s.workspaces[t.WorkspaceID]
	if w == nil {
		return model.Workspace{}, model.Thread{}, &proto.Error{Code: proto.ErrNotFound, Message: "workspace of thread " + t.Name + " is gone"}
	}
	return *w, *t, nil
}

// editorFile is file as a path on the thread's host: itself when absolute,
// else under the thread's folder (repo/path, as thread.files lists them) or
// under one of its worktrees, whichever is there. ok is false when nothing
// is.
func editorFile(t model.Thread, file string) (string, bool) {
	if filepath.IsAbs(file) {
		_, err := os.Stat(file)
		return filepath.Clean(file), err == nil
	}
	candidates := []string{filepath.Join(t.Dir, file)}
	for _, c := range t.Components {
		candidates = append(candidates, filepath.Join(t.Dir, c, file))
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c, true
		}
	}
	return file, false
}

// runningEditor is the thread's editor window while lzr sees it running.
func (s *Service) runningEditor(wsID, thread string) *proto.AgentView {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.agents {
		if a.WorkspaceID == wsID && isThreadEditor(a.Name, thread) && a.Lifecycle == model.LifecycleLive {
			v := s.view(a)
			return &v
		}
	}
	return nil
}

// ThreadEditor opens the thread's editor if it has none running, shows
// p.File in it when one is named, and returns its window either way.
func (s *Service) ThreadEditor(ctx context.Context, p proto.ThreadEditorParams) (proto.AgentView, *proto.Error) {
	w, t, perr := s.editorThread(p.Thread, p.File)
	if perr != nil {
		return proto.AgentView{}, perr
	}
	if w.Kind == "managed" {
		return proto.AgentView{}, &proto.Error{Code: proto.ErrUnavailable, Message: t.Name + " lives inside a container; an editor outside it cannot open its files"}
	}
	file := ""
	if p.File != "" {
		f, ok := editorFile(t, p.File)
		if !ok {
			return proto.AgentView{}, &proto.Error{Code: proto.ErrNotFound, Message: fmt.Sprintf("no file %s in thread %s", p.File, t.Name)}
		}
		file = f
	}
	nvim, socket := s.editorCommand(), s.editorSocket(t.ID)

	running := s.runningEditor(w.ID, t.Name)
	if running != nil && !editorAlive(socket) {
		// The record may be behind tmux (the editor was quit a moment ago),
		// or the window may be one that just opened and is not listening yet.
		s.Reconcile(ctx)
		if running = s.runningEditor(w.ID, t.Name); running != nil && !waitFor(ctx, editorStartup, func() bool { return editorAlive(socket) }) {
			return *running, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("%s is open but no editor of lzr's listens in it; close that window (lzr kill %s) and try again", running.Name, running.Name)}
		}
	}
	if running != nil {
		if file != "" {
			if err := editorOpen(ctx, nvim, socket, file, p.Line); err != nil {
				return *running, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("the editor of %s did not open %s: %v", t.Name, file, err)}
			}
		}
		return *running, nil
	}

	if _, err := editorFind(nvim[0]); err != nil {
		return proto.AgentView{}, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("%s is not installed on this host: a thread's editor is Neovim, and [defaults] nvim names where it is", nvim[0])}
	}
	plugin, err := editor.Install(filepath.Join(filepath.Dir(s.cfg.Paths.Socket), "nvim"))
	if err != nil {
		return proto.AgentView{}, &proto.Error{Code: proto.ErrInternal, Message: "the editor's plugin: " + err.Error()}
	}
	if err := os.MkdirAll(filepath.Dir(socket), 0o700); err != nil {
		return proto.AgentView{}, &proto.Error{Code: proto.ErrInternal, Message: err.Error()}
	}
	_ = os.Remove(socket) // one left by an editor that was killed
	profile, perr := s.shellProfile()
	if perr != nil {
		return proto.AgentView{}, perr
	}
	// What the plugin's `lzr note` needs to come back to this supervisor:
	// the thread, this lzr, and this host whatever [defaults] host says.
	env := map[string]string{"LAZERSWORD_THREAD": t.ID}
	if exe, err := os.Executable(); err == nil {
		env["LZR"] = exe
	}
	if h, ok := s.cfg.LocalHost(); ok {
		env["LZR_HOST"] = h.Name
	}
	// The shell profile runs no command of its own, so the window runs the
	// editor and stays a shell to lzr: no profile, no state, no agent.
	a, perr := s.Launch(ctx, proto.LaunchParams{Workspace: w.ID, Name: threadEditorName(t.Name), Profile: profile,
		Dir: pathpkg.Join(t.Dir, t.Components[0]), Env: env, Extra: editor.Argv(nvim, socket, plugin, file, p.Line)})
	if perr != nil {
		return a, perr
	}
	// Launch keeps a window whose command exits, so a dead agent's last
	// screen can be read. A quit editor has nothing to read: its pane goes.
	if a.WindowID != "" {
		s.mu.Lock()
		var server tmux.Server
		if ws := s.workspaces[w.ID]; ws != nil {
			server = s.server(ws)
		}
		s.mu.Unlock()
		if err := server.SetWindowOption(ctx, a.WindowID, "remain-on-exit", "off"); err != nil {
			s.log.Printf("remain-on-exit off on %s: %v", a.Name, err)
		}
	}
	return a, nil
}

// waitFor polls ok until it holds, for at most limit.
func waitFor(ctx context.Context, limit time.Duration, ok func() bool) bool {
	deadline := time.Now().Add(limit)
	for {
		if ok() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// notePlace is a file as the agent in agentDir reads it: relative to its
// own directory when the file is under it, else to the thread's folder,
// else as it is.
func notePlace(file, agentDir, threadDir string) string {
	if !filepath.IsAbs(file) {
		return file
	}
	for _, base := range []string{agentDir, threadDir} {
		if base == "" {
			continue
		}
		if rel, err := filepath.Rel(base, file); err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, "../") {
			return rel
		}
	}
	return file
}

// noteQuote is a line of code as a note carries it: on one line, and short.
func noteQuote(q string) string {
	q = strings.Join(strings.Fields(q), " ")
	const limit = 80
	if utf8.RuneCountInString(q) > limit {
		q = string([]rune(q)[:limit]) + "…"
	}
	return q
}

// noteText is what the agent reads: where, the line it starts at so the
// place is found again after the file has moved, then what. One line, as an
// agent's prompt takes.
func noteText(place string, p proto.ThreadNoteParams) string {
	text := strings.Join(strings.Fields(p.Text), " ")
	where := place
	switch {
	case p.Line > 0 && p.End > p.Line:
		where += fmt.Sprintf(":%d-%d", p.Line, p.End)
	case p.Line > 0:
		where += fmt.Sprintf(":%d", p.Line)
	}
	if q := noteQuote(p.Quote); q != "" {
		verb := "reads"
		if p.End > p.Line {
			verb = "starts"
		}
		return fmt.Sprintf("Note on %s, which %s `%s`: %s", where, verb, q, text)
	}
	return fmt.Sprintf("Note on %s: %s", where, text)
}

// ThreadNote sends a note about a place in a file to the thread's agent
// through its prompt line. The review mark stays where it is.
func (s *Service) ThreadNote(ctx context.Context, p proto.ThreadNoteParams) (proto.ThreadNoteResult, *proto.Error) {
	if strings.TrimSpace(p.Text) == "" {
		return proto.ThreadNoteResult{}, &proto.Error{Code: proto.ErrBadRequest, Message: "nothing to say"}
	}
	if p.File == "" {
		return proto.ThreadNoteResult{}, &proto.Error{Code: proto.ErrBadRequest, Message: "a note is about a file: FILE[:LINE[-END]] TEXT"}
	}
	w, t, perr := s.editorThread(p.Thread, p.File)
	if perr != nil {
		return proto.ThreadNoteResult{}, perr
	}
	file := p.File
	if w.Kind != "managed" {
		if f, ok := editorFile(t, p.File); ok {
			file = f
		}
	}
	s.mu.Lock()
	a := s.threadAgent(t)
	var server tmux.Server
	var pane, name, dir string
	if a != nil {
		server, pane, perr = s.liveTarget(a)
		name, dir = w.Name+"/"+a.Name, a.Dir
	}
	s.mu.Unlock()
	if a == nil {
		return proto.ThreadNoteResult{}, &proto.Error{Code: proto.ErrUnavailable, Message: t.Name + " has no live agent to send a note to; lzr thread resume " + t.Name}
	}
	if perr != nil {
		return proto.ThreadNoteResult{}, perr
	}
	text := noteText(notePlace(file, dir, t.Dir), p)
	if err := server.SendText(ctx, pane, text); err != nil {
		return proto.ThreadNoteResult{}, &proto.Error{Code: proto.ErrTmux, Message: err.Error()}
	}
	return proto.ThreadNoteResult{Agent: name, Text: text}, nil
}

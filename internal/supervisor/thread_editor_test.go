package supervisor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amackera/lazersword/internal/model"
	"github.com/amackera/lazersword/internal/proto"
	"github.com/amackera/lazersword/internal/tmux"
)

// fakeEditor is an editor for a host with no Neovim: it listens where
// --listen says, as Neovim does, and stays up.
const fakeEditor = `
import socket, sys, time
s = socket.socket(socket.AF_UNIX)
s.bind(sys.argv[sys.argv.index("--listen") + 1])
s.listen(8)
while True:
    time.sleep(60)
`

// opened is what a test's editorOpen was asked to show.
type opened struct {
	socket, file string
	line         int
}

// editorFixture is threadFixture with the fake editor as [defaults] nvim
// and editorOpen recorded instead of run.
func editorFixture(t *testing.T) (tmux.Server, *Service, string, *[]opened) {
	t.Helper()
	srv, svc, st, dir := threadFixture(t)
	t.Cleanup(func() { st.Close() })
	script := filepath.Join(dir, "fake-editor.py")
	if err := os.WriteFile(script, []byte(fakeEditor), 0o644); err != nil {
		t.Fatal(err)
	}
	svc.cfg.Defaults.Nvim = "python3 " + script
	// A unix socket's path is at most about 100 bytes, and t.TempDir on
	// macOS is longer than that before the test's name is added to it.
	state, err := os.MkdirTemp("/tmp", "lzr")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(state) })
	svc.cfg.Paths.Socket = filepath.Join(state, "lzr.sock")
	var calls []opened
	was := editorOpen
	editorOpen = func(_ context.Context, _ []string, socket, file string, line int) error {
		calls = append(calls, opened{socket, file, line})
		return nil
	}
	t.Cleanup(func() { editorOpen = was })
	return srv, svc, dir, &calls
}

// captured waits until the pane shows want.
func captured(t *testing.T, srv tmux.Server, pane, want string) {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(5 * time.Second)
	for {
		out, _ := srv.Capture(ctx, pane, 30)
		if strings.Contains(strings.ReplaceAll(out, "\n", ""), want) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the pane does not show %q:\n%s", want, out)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// v on a thread: its editor opens once in the first worktree, listening on
// the thread's socket, and is found again after that; a file asked for is
// shown in the one running. It is a shell to lzr and never the thread's
// agent, and quitting it closes its window.
func TestThreadEditorOpensOnceAndShowsFiles(t *testing.T) {
	srv, svc, dir, calls := editorFixture(t)
	ctx := context.Background()
	wt := filepath.Join(dir, "threads", "fix", "demo")
	v, perr := svc.ThreadNew(ctx, proto.ThreadNewParams{Name: "fix", Projects: []string{"demo"}, Profile: "agent"})
	if perr != nil {
		t.Fatal(perr)
	}
	if err := os.WriteFile(filepath.Join(wt, "new.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ed, perr := svc.ThreadEditor(ctx, proto.ThreadEditorParams{ThreadRef: proto.ThreadRef{Thread: "fix"}})
	if perr != nil {
		t.Fatal(perr)
	}
	if ed.Name != "fix/editor" || ed.Dir != wt || ed.ThreadID != v.ID || ed.Profile != "" {
		t.Fatalf("editor: %+v", ed)
	}
	socket := svc.editorSocket(v.ID)
	if !waitFor(ctx, 10*time.Second, func() bool { return editorAlive(socket) }) {
		t.Fatalf("nothing listens on %s", socket)
	}
	if roe, _ := srv.Display(ctx, ed.PaneID, "#{remain-on-exit}"); roe == "on" {
		t.Fatalf("a quit editor would leave a dead pane: remain-on-exit %q", roe)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(svc.cfg.Paths.Socket), "nvim", "lzr.lua")); err != nil {
		t.Fatalf("the plugin was not installed beside the socket: %v", err)
	}
	svc.Reconcile(ctx)

	// Found again, and nothing was asked of it.
	again, perr := svc.ThreadEditor(ctx, proto.ThreadEditorParams{ThreadRef: proto.ThreadRef{Thread: "main/fix"}})
	if perr != nil || again.ID != ed.ID || len(*calls) != 0 {
		t.Fatalf("v again should find the same window: %v %+v %v", perr, again, *calls)
	}

	// A file is shown in the one running: by a path in the thread, by one in
	// its worktree, and by an absolute one that names no thread at all.
	for _, p := range []proto.ThreadEditorParams{
		{ThreadRef: proto.ThreadRef{Thread: "fix"}, File: "demo/new.txt", Line: 1},
		{ThreadRef: proto.ThreadRef{Thread: "fix"}, File: "new.txt"},
		{File: filepath.Join(wt, "new.txt"), Line: 7},
	} {
		if got, perr := svc.ThreadEditor(ctx, p); perr != nil || got.ID != ed.ID {
			t.Fatalf("%+v: %v %+v", p, perr, got)
		}
	}
	want := []opened{{socket, filepath.Join(wt, "new.txt"), 1}, {socket, filepath.Join(wt, "new.txt"), 0}, {socket, filepath.Join(wt, "new.txt"), 7}}
	if len(*calls) != len(want) {
		t.Fatalf("opened: %+v", *calls)
	}
	for i, w := range want {
		if (*calls)[i] != w {
			t.Fatalf("open %d: %+v, want %+v", i, (*calls)[i], w)
		}
	}

	// What is not there is said, and so is a file outside every thread.
	if _, perr := svc.ThreadEditor(ctx, proto.ThreadEditorParams{ThreadRef: proto.ThreadRef{Thread: "fix"}, File: "nope.txt"}); perr == nil || !strings.Contains(perr.Message, "no file nope.txt in thread fix") {
		t.Fatalf("a missing file: %v", perr)
	}
	if _, perr := svc.ThreadEditor(ctx, proto.ThreadEditorParams{File: filepath.Join(dir, "projects", "demo", "x")}); perr == nil || !strings.Contains(perr.Message, "in no open thread's folder") {
		t.Fatalf("a file outside every thread: %v", perr)
	}
	if _, perr := svc.ThreadEditor(ctx, proto.ThreadEditorParams{File: "new.txt"}); perr == nil || !strings.Contains(perr.Message, "no thread given") {
		t.Fatalf("a bare name and no thread: %v", perr)
	}

	// The editor is not an agent: a thread's name still means its agent, and
	// the thread's state is its agent's.
	svc.mu.Lock()
	th := *svc.threads[v.ID]
	agent, agents := svc.threadAgent(th), svc.agentsOfThread("fix")
	svc.mu.Unlock()
	if agent == nil || agent.Name != "fix/agent" || len(agents) != 1 || agents[0].Name != "fix/agent" {
		t.Fatalf("the thread's agent: %+v of %d", agent, len(agents))
	}

	// Quitting the editor closes its window, and v opens a fresh one at once,
	// before a poll has noticed the old one went.
	if err := srv.KillPane(ctx, ed.PaneID); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(socket); err != nil {
		t.Fatal(err)
	}
	fresh, perr := svc.ThreadEditor(ctx, proto.ThreadEditorParams{ThreadRef: proto.ThreadRef{Thread: "fix"}, File: "new.txt", Line: 3})
	if perr != nil || fresh.PaneID == ed.PaneID || fresh.Lifecycle != model.LifecycleLive {
		t.Fatalf("v after a quit: %v %+v", perr, fresh)
	}
	if len(*calls) != len(want) {
		t.Fatalf("a fresh editor starts on the file and is asked nothing: %+v", (*calls)[len(want):])
	}
	if got, _ := srv.Display(ctx, fresh.PaneID, "#{pane_start_command}"); !strings.Contains(got, "'+3'") || !strings.Contains(got, filepath.Join(wt, "new.txt")) || !strings.Contains(got, "luafile") {
		t.Fatalf("its command: %s", got)
	}
}

// A host with no Neovim says so before any window opens.
func TestThreadEditorNeedsNeovim(t *testing.T) {
	_, svc, _, _ := editorFixture(t)
	ctx := context.Background()
	if _, perr := svc.ThreadNew(ctx, proto.ThreadNewParams{Name: "fix", Projects: []string{"demo"}}); perr != nil {
		t.Fatal(perr)
	}
	svc.cfg.Defaults.Nvim = "no-such-neovim"
	_, perr := svc.ThreadEditor(ctx, proto.ThreadEditorParams{ThreadRef: proto.ThreadRef{Thread: "fix"}})
	if perr == nil || !strings.Contains(perr.Message, "no-such-neovim is not installed") {
		t.Fatalf("no neovim: %v", perr)
	}
	if _, perr := svc.Agent("main/fix/editor"); perr == nil {
		t.Fatal("a window opened for an editor that is not installed")
	}
}

// A note from the editor goes to the thread's agent on one line, with the
// file as the agent reads it and the lines; the thread is found from the
// file, and the review mark does not move.
func TestThreadNoteGoesToTheAgent(t *testing.T) {
	srv, svc, dir, _ := editorFixture(t)
	ctx := context.Background()
	wt := filepath.Join(dir, "threads", "fix", "demo")
	v, perr := svc.ThreadNew(ctx, proto.ThreadNewParams{Name: "fix", Projects: []string{"demo"}})
	if perr != nil {
		t.Fatal(perr)
	}
	file := filepath.Join(wt, "new.txt")
	if err := os.WriteFile(file, []byte("hello\nworld\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	note := proto.ThreadNoteParams{File: file, Line: 1, End: 2, Quote: "  hello ", Text: "say goodbye\ntoo"}

	// With only its shell and its editor, the thread has nobody to tell.
	if _, perr := svc.ThreadEditor(ctx, proto.ThreadEditorParams{ThreadRef: proto.ThreadRef{Thread: "fix"}}); perr != nil {
		t.Fatal(perr)
	}
	if _, perr := svc.ThreadNote(ctx, note); perr == nil || !strings.Contains(perr.Message, "fix has no live agent") {
		t.Fatalf("a note with no agent: %v", perr)
	}

	agent, perr := svc.launchInThread(ctx, proto.LaunchParams{Thread: "fix", Profile: "agent"})
	if perr != nil {
		t.Fatal(perr)
	}
	waitCommand(t, srv, agent.PaneID, "python3")
	svc.Reconcile(ctx)
	res, perr := svc.ThreadNote(ctx, note)
	if perr != nil {
		t.Fatal(perr)
	}
	want := "Note on new.txt:1-2, which starts `hello`: say goodbye too"
	if res.Agent != "main/fix/agent" || res.Text != want {
		t.Fatalf("note: %+v", res)
	}
	captured(t, srv, agent.PaneID, want)
	if th := threadNamed(t, svc, "fix"); len(th.Reviewed) != 0 || th.ID != v.ID {
		t.Fatalf("a note moved the review mark: %+v", th.Reviewed)
	}

	// By thread and a path in it; with nothing to say, nothing is sent.
	res, perr = svc.ThreadNote(ctx, proto.ThreadNoteParams{ThreadRef: proto.ThreadRef{Thread: "fix"}, File: "demo/new.txt", Line: 2, Text: "why?"})
	if perr != nil || res.Text != "Note on new.txt:2: why?" {
		t.Fatalf("by thread: %v %+v", perr, res)
	}
	if _, perr := svc.ThreadNote(ctx, proto.ThreadNoteParams{File: file, Text: " "}); perr == nil {
		t.Fatal("an empty note was sent")
	}
	if _, perr := svc.ThreadNote(ctx, proto.ThreadNoteParams{ThreadRef: proto.ThreadRef{Thread: "fix"}, Text: "no place"}); perr == nil {
		t.Fatal("a note about no file was sent")
	}
}

func TestNoteText(t *testing.T) {
	long := strings.Repeat("x", 100)
	for _, c := range []struct {
		place string
		p     proto.ThreadNoteParams
		want  string
	}{
		{"a.go", proto.ThreadNoteParams{Text: "look"}, "Note on a.go: look"},
		{"a.go", proto.ThreadNoteParams{Line: 3, Text: "look"}, "Note on a.go:3: look"},
		{"a.go", proto.ThreadNoteParams{Line: 3, End: 3, Text: "look"}, "Note on a.go:3: look"},
		{"a.go", proto.ThreadNoteParams{Line: 3, End: 9, Text: " look \n here "}, "Note on a.go:3-9: look here"},
		{"a.go", proto.ThreadNoteParams{Line: 3, Quote: "\tfunc A() {", Text: "look"}, "Note on a.go:3, which reads `func A() {`: look"},
		{"a.go", proto.ThreadNoteParams{Line: 3, End: 9, Quote: long, Text: "look"}, "Note on a.go:3-9, which starts `" + long[:80] + "…`: look"},
	} {
		if got := noteText(c.place, c.p); got != c.want {
			t.Errorf("%+v:\n got %q\nwant %q", c.p, got, c.want)
		}
	}
	for _, c := range []struct{ file, agent, thread, want string }{
		{"/t/fix/demo/a/b.go", "/t/fix/demo", "/t/fix", "a/b.go"},
		{"/t/fix/api/b.go", "/t/fix/demo", "/t/fix", "api/b.go"},
		{"/etc/hosts", "/t/fix/demo", "/t/fix", "/etc/hosts"},
		{"demo/b.go", "/t/fix/demo", "/t/fix", "demo/b.go"},
		{"/t/fix/demo/b.go", "", "/t/fix", "demo/b.go"},
	} {
		if got := notePlace(c.file, c.agent, c.thread); got != c.want {
			t.Errorf("notePlace(%q, %q, %q) = %q, want %q", c.file, c.agent, c.thread, got, c.want)
		}
	}
}

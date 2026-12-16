package supervisor

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amackera/lazersword/internal/config"
	"github.com/amackera/lazersword/internal/proto"
	"github.com/amackera/lazersword/internal/transcript"
)

// A stopped workspace renamed moves its folder, the repository named after
// it, and that repository's worktree in each thread; git's links, the
// records, the recipe, and Claude's project folders follow, and the thread
// is still open after the workspace starts again.
func TestWorkspaceRename(t *testing.T) {
	srv := testServer(t)
	ctx := context.Background()
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	home := filepath.Join(dir, "home")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	oldHome := userHome
	userHome = func() (string, error) { return home, nil }
	t.Cleanup(func() { userHome = oldHome })
	if _, err := srv.NewSession(ctx, "main", "home", dir, "sleep 300"); err != nil {
		t.Fatal(err)
	}
	svc, st := testService(t, srv, dir)
	defer st.Close()
	svc.cfg.Paths.Work = filepath.Join(dir, "work")
	svc.cfg.Paths.Events = filepath.Join(dir, "state", "events")
	svc.cfg.Profiles["agent"] = config.Profile{Command: []string{"sleep", "300"}}
	svc.Reconcile(ctx)

	alpha := bareRepo(t, dir, "alpha")
	if _, perr := svc.NewWorkspace(ctx, proto.WorkspaceNewParams{Name: "stack", Repos: []string{alpha}}); perr != nil {
		t.Fatal(perr)
	}
	old := filepath.Join(dir, "work", "stack")
	// A repository named after the workspace, beside alpha.
	gitIn(t, dir, "clone", "-q", alpha, filepath.Join(old, "stack"))
	recipe := `{"version": 1, "name": "stack", "components": {"stack": {}, "alpha": {}}}`
	if err := os.WriteFile(filepath.Join(old, RecipeFile), []byte(recipe), 0o644); err != nil {
		t.Fatal(err)
	}
	tv, perr := svc.ThreadNew(ctx, proto.ThreadNewParams{Workspace: "stack", Name: "fix", Profile: "agent"})
	if perr != nil {
		t.Fatal(perr)
	}
	oldWorktree := filepath.Join(old, "threads", "fix", "stack")
	projects := filepath.Join(home, ".claude", "projects")
	if err := os.WriteFile(filepath.Join(projects, transcript.Encode(oldWorktree), "s1.jsonl"), []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Running, main, and a taken name are refused.
	if _, perr := svc.WorkspaceRename(ctx, proto.WorkspaceRenameParams{WorkspaceRef: proto.WorkspaceRef{Workspace: "stack"}, Name: "heap"}); perr == nil || !strings.Contains(perr.Message, "stop") {
		t.Fatalf("renamed a running workspace: %v", perr)
	}
	if _, perr := svc.WorkspaceRename(ctx, proto.WorkspaceRenameParams{WorkspaceRef: proto.WorkspaceRef{Workspace: "main"}, Name: "heap"}); perr == nil {
		t.Fatal("renamed main")
	}
	if _, perr := svc.StopWorkspace(ctx, proto.WorkspaceRef{Workspace: "stack"}); perr != nil {
		t.Fatal(perr)
	}
	if _, perr := svc.WorkspaceRename(ctx, proto.WorkspaceRenameParams{WorkspaceRef: proto.WorkspaceRef{Workspace: "stack"}, Name: "main"}); perr == nil {
		t.Fatal("took main's name")
	}

	w, perr := svc.WorkspaceRename(ctx, proto.WorkspaceRenameParams{WorkspaceRef: proto.WorkspaceRef{Workspace: "stack"}, Name: "heap"})
	if perr != nil {
		t.Fatal(perr)
	}
	folder := filepath.Join(dir, "work", "heap")
	if w.ID != "host:heap" || w.Name != "heap" || w.Session != "heap" || w.Location != folder || w.Running {
		t.Fatalf("renamed: %+v", w)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("the old folder is still there: %v", err)
	}
	noWorkspaceNamed(t, svc, "stack")
	for _, repo := range []string{"heap", "alpha"} {
		if !isRepository(filepath.Join(folder, repo)) {
			t.Fatalf("%s is not a checkout in the new folder", repo)
		}
	}
	worktree := filepath.Join(folder, "threads", "fix", "heap")
	if out := gitIn(t, worktree, "rev-parse", "--abbrev-ref", "HEAD"); out != "fix" {
		t.Fatalf("worktree branch %q", out)
	}
	if out := gitIn(t, filepath.Join(folder, "heap"), "worktree", "list"); !strings.Contains(out, worktree) {
		t.Fatalf("git does not know the moved worktree: %s", out)
	}
	if out := gitIn(t, filepath.Join(folder, "threads", "fix", "alpha"), "status", "--short"); out != "" {
		t.Fatalf("alpha's worktree: %q", out)
	}

	th := threadNamed(t, svc, "fix")
	if th.ID != tv.ID || th.WorkspaceID != "host:heap" || th.Dir != filepath.Join(folder, "threads", "fix") || strings.Join(th.Components, ",") != "alpha,heap" || !th.Open() {
		t.Fatalf("thread: %+v", th)
	}
	for _, a := range svc.State().Agents {
		if a.WorkspaceID == "host:stack" || strings.Contains(a.Dir, old) {
			t.Fatalf("agent left behind: %+v", a)
		}
	}

	var doc struct {
		Name       string                     `json:"name"`
		Components map[string]json.RawMessage `json:"components"`
	}
	b, _ := os.ReadFile(filepath.Join(folder, RecipeFile))
	if err := json.Unmarshal(b, &doc); err != nil || doc.Name != "heap" || doc.Components["heap"] == nil || doc.Components["stack"] != nil || doc.Components["alpha"] == nil {
		t.Fatalf("recipe: %s %v", b, err)
	}

	if _, err := os.Stat(filepath.Join(projects, transcript.Encode(worktree), "s1.jsonl")); err != nil {
		t.Fatalf("transcript did not move: %v", err)
	}
	link, err := os.Readlink(filepath.Join(projects, transcript.Encode(worktree), "memory"))
	if want := filepath.Join(projects, transcript.Encode(filepath.Join(folder, "heap")), "memory"); err != nil || link != want {
		t.Fatalf("memory link %q %v, want %q", link, err, want)
	}

	// Starting it again opens a session of the new name, and the thread stays open.
	if _, perr := svc.StartWorkspace(ctx, proto.WorkspaceRef{Workspace: "heap"}); perr != nil {
		t.Fatal(perr)
	}
	if !srv.HasSession(ctx, "heap") {
		t.Fatal("no heap session")
	}
	time.Sleep(100 * time.Millisecond)
	svc.Reconcile(ctx)
	if th := threadNamed(t, svc, "fix"); !th.Open() || th.WorkspaceID != "host:heap" {
		t.Fatalf("thread after start: %+v", th)
	}
}

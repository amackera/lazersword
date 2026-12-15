package supervisor

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nornscode/lazersword/internal/proto"
)

// A thread's files: what its agent touched comes first, the last on top,
// then the rest of its diff; a file outside its worktrees or gone is left out.
func TestThreadFilesTouchedThenDiff(t *testing.T) {
	_, svc, st, _ := threadFixture(t)
	defer st.Close()
	ctx := context.Background()
	th, perr := svc.ThreadNew(ctx, proto.ThreadNewParams{Name: "fix", Projects: []string{"demo"}, Profile: "agent"})
	if perr != nil {
		t.Fatal(perr)
	}
	wt := filepath.Join(th.Dir, "demo")
	for _, f := range []string{"changed.txt", "read.go", "edited.go"} {
		if err := os.WriteFile(filepath.Join(wt, f), []byte(f+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	gitIn(t, wt, "add", "read.go")
	gitIn(t, wt, "-c", "user.email=t@t", "-c", "user.name=t", "commit", "-qm", "read.go")

	var agentID string
	svc.mu.Lock()
	for _, a := range svc.agents {
		if a.ThreadID == th.ID {
			agentID = a.ID
		}
	}
	svc.mu.Unlock()
	if agentID == "" {
		t.Fatal("no agent in the thread")
	}
	t0 := time.Now().Add(-time.Hour)
	tl := svc.tails()
	tl.mu.Lock()
	tl.states[agentID] = &tailState{ring: []proto.Entry{
		{Role: "tool", Tool: "Edit", Arg: filepath.Join(wt, "edited.go"), At: t0},
		{Role: "tool", Tool: "Read", Arg: filepath.Join(wt, "read.go"), At: t0.Add(time.Minute)},
		{Role: "tool", Tool: "Read", Arg: filepath.Join(wt, "edited.go"), At: t0.Add(2 * time.Minute)},
		{Role: "tool", Tool: "Read", Arg: "/etc/hosts", At: t0.Add(3 * time.Minute)},
		{Role: "tool", Tool: "Write", Arg: filepath.Join(wt, "gone.go"), At: t0.Add(4 * time.Minute)},
		{Role: "tool", Tool: "Bash", Arg: "ls", At: t0.Add(5 * time.Minute)},
	}}
	tl.mu.Unlock()

	res, perr := svc.ThreadFiles(ctx, proto.ThreadRef{Thread: "fix"})
	if perr != nil {
		t.Fatal(perr)
	}
	if res.Dir != th.Dir {
		t.Fatalf("dir %q, want %q", res.Dir, th.Dir)
	}
	var got []string
	for _, f := range res.Files {
		got = append(got, f.Path+" "+f.Touch+" "+f.Status)
	}
	want := []string{"demo/edited.go edit A", "demo/read.go read A", "demo/changed.txt  A"}
	if len(got) != len(want) {
		t.Fatalf("files %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("files %q, want %q", got, want)
		}
	}
	if res.Files[0].Repo != "demo" {
		t.Fatalf("repo %q", res.Files[0].Repo)
	}
}

func TestRelUnder(t *testing.T) {
	roots := []string{"/h/threads/fix", "/real/threads/fix"}
	for in, want := range map[string]string{
		"/h/threads/fix/demo/a.go":    "demo/a.go",
		"/real/threads/fix/demo/b.go": "demo/b.go",
		"/h/threads/fixed/a.go":       "",
		"/h/threads/fix":              "",
		"demo/a.go":                   "",
		"/h/threads/fix/demo/long…":   "",
	} {
		if got := relUnder(roots, in); got != want {
			t.Errorf("relUnder(%q) = %q, want %q", in, got, want)
		}
	}
}

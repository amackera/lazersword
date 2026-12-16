package supervisor

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nornscode/lazersword/internal/proto"
)

// A rename changes the thread's name and its windows' prefix; the branch
// and directory stay, and a reconcile does not take the directory for a
// new thread.
func TestThreadRename(t *testing.T) {
	_, svc, st, dir := threadFixture(t)
	defer st.Close()
	ctx := context.Background()

	v, perr := svc.ThreadNew(ctx, proto.ThreadNewParams{Name: "fix-login", Projects: []string{"demo"}, Profile: "agent", Message: "fix the login"})
	if perr != nil {
		t.Fatal(perr)
	}
	if _, perr := svc.ThreadNew(ctx, proto.ThreadNewParams{Name: "other", Projects: []string{"demo"}}); perr != nil {
		t.Fatal(perr)
	}
	if _, perr := svc.ThreadRename(ctx, proto.ThreadRenameParams{ThreadRef: proto.ThreadRef{Thread: "fix-login"}, Name: "other"}); perr == nil {
		t.Fatal("renamed onto another thread's name")
	}
	if _, perr := svc.ThreadRename(ctx, proto.ThreadRenameParams{ThreadRef: proto.ThreadRef{Thread: "fix-login"}, Name: "a/b"}); perr == nil {
		t.Fatal("took a name with a slash")
	}
	r, perr := svc.ThreadRename(ctx, proto.ThreadRenameParams{ThreadRef: proto.ThreadRef{Thread: "fix-login"}, Name: "auth-flow"})
	if perr != nil {
		t.Fatal(perr)
	}
	if r.ID != v.ID || r.Name != "auth-flow" || r.Branch != "fix-login" || r.Dir != v.Dir {
		t.Fatalf("renamed: %+v", r)
	}
	if _, err := os.Stat(filepath.Join(dir, "state", "threads", "fix-login.json")); !os.IsNotExist(err) {
		t.Fatalf("old state file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "state", "threads", "auth-flow.json")); err != nil {
		t.Fatalf("new state file: %v", err)
	}
	// The window is renamed in tmux, and a reconcile reads that name back.
	var a proto.AgentView
	for i := 0; i < 30; i++ {
		svc.Reconcile(ctx)
		if a, perr = svc.Agent("main/auth-flow/agent"); perr == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if perr != nil || a.ThreadID != v.ID || a.Name != "auth-flow/agent" {
		t.Fatalf("agent: %v %+v", perr, a)
	}
	if _, perr := svc.Agent("main/fix-login/agent"); perr == nil {
		t.Fatal("old window name still resolves")
	}
	ids := map[string]int{}
	for _, th := range svc.State().Threads {
		if th.Open() {
			ids[th.Name]++
		}
	}
	if ids["auth-flow"] != 1 || ids["fix-login"] != 0 {
		t.Fatalf("open threads after reconcile: %v", ids)
	}
	// The new name resolves; the old one does not.
	if _, perr := svc.ThreadStat(ctx, proto.ThreadRef{Thread: "fix-login"}); perr == nil {
		t.Fatal("old name still resolves")
	}
}

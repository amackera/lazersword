package supervisor

import (
	"context"
	"testing"
	"time"

	"github.com/amackera/lazersword/internal/proto"
)

// A thread says when it came to its state, not when it was opened: a turn
// that ended a minute ago is a minute old, however long the thread ran, and
// a heartbeat does not move it.
func TestThreadSinceIsWhenItsStateBegan(t *testing.T) {
	_, svc, st, _ := threadFixture(t)
	defer st.Close()
	ctx := context.Background()
	v, perr := svc.ThreadNew(ctx, proto.ThreadNewParams{Name: "fix", Projects: []string{"demo"}, Profile: "agent"})
	if perr != nil {
		t.Fatal(perr)
	}
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	_ = svc.Report(ctx, proto.ReportParams{Window: "fix/agent", Thread: v.ID, Event: "UserPromptSubmit", At: start})
	_ = svc.Report(ctx, proto.ReportParams{Window: "fix/agent", Event: "PostToolUse", At: start.Add(10 * time.Minute)})
	if th := threadNamed(t, svc, "fix"); !th.Since.Equal(start) {
		t.Fatalf("working since %v, want the prompt at %v", th.Since, start)
	}
	stop := time.Now().Add(-time.Minute).Truncate(time.Second)
	_ = svc.Report(ctx, proto.ReportParams{Window: "fix/agent", Event: "Stop", At: stop})
	if th := threadNamed(t, svc, "fix"); !th.Since.Equal(stop) {
		t.Fatalf("idle since %v, want the stop at %v", th.Since, stop)
	}
}

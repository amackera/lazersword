package supervisor

import (
	"context"
	"testing"
	"time"

	"github.com/amackera/lazersword/internal/model"
	"github.com/amackera/lazersword/internal/proto"
)

// A pane discovery misses for one tick, as a desk pull or release can make
// it, comes back as the same process: its turn is still running, and its
// thread is not in review.
func TestSameProcessBackKeepsItsState(t *testing.T) {
	_, svc, st, _ := threadFixture(t)
	defer st.Close()
	ctx := context.Background()
	v, perr := svc.ThreadNew(ctx, proto.ThreadNewParams{Name: "fix", Projects: []string{"demo"}, Profile: "agent"})
	if perr != nil {
		t.Fatal(perr)
	}
	_ = svc.Report(ctx, proto.ReportParams{Window: "fix/agent", Thread: v.ID, Event: "UserPromptSubmit", At: time.Now().Truncate(time.Second)})
	svc.Reconcile(ctx)
	a, _ := svc.Agent("main/fix/agent")
	if a.Activity != model.ActivityWorking {
		t.Fatalf("not working: %+v", a)
	}

	svc.mu.Lock()
	svc.agents[a.ID].Lifecycle = model.LifecycleGone
	svc.mu.Unlock()
	svc.Reconcile(ctx)
	if a, _ = svc.Agent("main/fix/agent"); a.Lifecycle != model.LifecycleLive || a.Activity != model.ActivityWorking {
		t.Fatalf("the same process lost its turn: %+v", a)
	}

	// Another process behind the same pane is new, and starts over.
	svc.mu.Lock()
	svc.agents[a.ID].Lifecycle = model.LifecycleGone
	svc.panePIDs[a.ID] = -1
	svc.mu.Unlock()
	svc.Reconcile(ctx)
	if a, _ = svc.Agent("main/fix/agent"); a.Activity != model.ActivityUnknown {
		t.Fatalf("a new process kept the old turn: %+v", a)
	}
}

// When lzr only guessed, a tool that ran after the guess says the agent
// works.
func TestHeartbeatAfterAGuessIsWorking(t *testing.T) {
	_, svc, st, _ := threadFixture(t)
	defer st.Close()
	ctx := context.Background()
	v, perr := svc.ThreadNew(ctx, proto.ThreadNewParams{Name: "fix", Projects: []string{"demo"}, Profile: "agent"})
	if perr != nil {
		t.Fatal(perr)
	}
	at := time.Now().Add(-time.Minute).Truncate(time.Second)
	_ = svc.Report(ctx, proto.ReportParams{Window: "fix/agent", Thread: v.ID, Event: "UserPromptSubmit", At: at})
	a, _ := svc.Agent("main/fix/agent")
	svc.mu.Lock()
	svc.agents[a.ID].Observation = model.Observation{Activity: model.ActivityUnknown, Source: model.SourceTmux, At: at.Add(time.Second), Event: "pane.started"}
	svc.mu.Unlock()

	// A beat from before the guess says nothing.
	_ = svc.Report(ctx, proto.ReportParams{Window: "fix/agent", Event: "PostToolUse", At: at})
	if a, _ = svc.Agent("main/fix/agent"); a.Activity != model.ActivityUnknown {
		t.Fatalf("an old beat moved the guess: %+v", a)
	}
	_ = svc.Report(ctx, proto.ReportParams{Window: "fix/agent", Event: "PostToolUse", At: at.Add(5 * time.Second)})
	if a, _ = svc.Agent("main/fix/agent"); a.Activity != model.ActivityWorking {
		t.Fatalf("a beat after the guess: %+v", a)
	}
	if th := threadNamed(t, svc, "fix"); th.Activity != model.ActivityWorking || th.Review {
		t.Fatalf("thread: %+v", th)
	}
}

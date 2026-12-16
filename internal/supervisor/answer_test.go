package supervisor

import (
	"context"
	"testing"
	"time"

	"github.com/nornscode/lazersword/internal/model"
	"github.com/nornscode/lazersword/internal/proto"
)

// A tool that finishes after the agent asked to run one says the ask was
// answered, wherever it was: the agent works on and the ask is gone.
func TestHeartbeatAfterAnAskEndsIt(t *testing.T) {
	_, svc, st, _ := threadFixture(t)
	defer st.Close()
	ctx := context.Background()
	v, perr := svc.ThreadNew(ctx, proto.ThreadNewParams{Name: "fix", Projects: []string{"demo"}, Profile: "agent"})
	if perr != nil {
		t.Fatal(perr)
	}
	at := time.Now().Truncate(time.Second)
	_ = svc.Report(ctx, proto.ReportParams{Window: "fix/agent", Thread: v.ID, Event: "PermissionRequest", Tool: "Bash", ToolInput: "go test", At: at})
	// A beat from the same second may be a tool from before the ask.
	_ = svc.Report(ctx, proto.ReportParams{Window: "fix/agent", Event: "PostToolUse", At: at})
	if a, _ := svc.Agent("main/fix/agent"); a.Ask == nil || a.Activity != model.ActivityWaiting {
		t.Fatalf("a beat from the ask's own second ended it: %+v", a)
	}
	_ = svc.Report(ctx, proto.ReportParams{Window: "fix/agent", Event: "PostToolUse", At: at.Add(3 * time.Second)})
	a, _ := svc.Agent("main/fix/agent")
	if a.Ask != nil || a.Activity != model.ActivityWorking {
		t.Fatalf("the ask outlived its tool: %+v", a)
	}
	if th := threadNamed(t, svc, "fix"); th.Ask != nil {
		t.Fatalf("the thread keeps the ask: %+v", th.Ask)
	}
}

// lzr answers a permission ask by name, and the ask is over at once.
func TestAnswerEndsTheAsk(t *testing.T) {
	_, svc, st, _ := threadFixture(t)
	defer st.Close()
	ctx := context.Background()
	v, perr := svc.ThreadNew(ctx, proto.ThreadNewParams{Name: "fix", Projects: []string{"demo"}, Profile: "agent"})
	if perr != nil {
		t.Fatal(perr)
	}
	at := time.Now().Add(-time.Minute).Truncate(time.Second)
	ask := func() {
		at = at.Add(time.Second) // each its own report; the same one twice is one
		_ = svc.Report(ctx, proto.ReportParams{Window: "fix/agent", Thread: v.ID, Event: "PermissionRequest", Tool: "Bash", ToolInput: "go test", At: at})
	}
	send := func(answer string) *proto.Error {
		return svc.Send(ctx, proto.SendParams{AgentRef: proto.AgentRef{Agent: "main/fix/agent"}, Answer: answer})
	}
	if perr := send("allow"); perr == nil {
		t.Fatal("an answer with no ask open was sent")
	}
	ask()
	if perr := send("maybe"); perr == nil || perr.Code != proto.ErrBadRequest {
		t.Fatalf("an unknown answer: %v", perr)
	}
	if perr := send("allow"); perr != nil {
		t.Fatal(perr)
	}
	a, _ := svc.Agent("main/fix/agent")
	if a.Ask != nil || a.Activity != model.ActivityWorking || a.Attention != model.AttentionNone {
		t.Fatalf("after allow: %+v", a)
	}
	ask()
	if perr := send("deny"); perr != nil {
		t.Fatal(perr)
	}
	if a, _ = svc.Agent("main/fix/agent"); a.Ask != nil || a.Activity != model.ActivityInterrupted || a.Attention != model.AttentionNone {
		t.Fatalf("after deny: %+v", a)
	}
}

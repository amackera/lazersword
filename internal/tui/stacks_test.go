package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amackera/lazersword/internal/model"
	"github.com/amackera/lazersword/internal/proto"
)

// Grouped by workspace, stacks stay in name order. Inside a stack
// what needs you comes first.
// Space folds the selected thread's stack to what needs you, and W goes
// back to the list by state.
func TestStacksByWorkspace(t *testing.T) {
	st := mixedState()
	now := time.Now()
	st.Threads = append(st.Threads,
		proto.ThreadView{Thread: model.Thread{ID: "th3", WorkspaceID: "main", Name: "quiet", CreatedAt: now.Add(-time.Hour)}, Workspace: "main", Activity: model.ActivityIdle},
		proto.ThreadView{Thread: model.Thread{ID: "th4", WorkspaceID: "main", Name: "asks", CreatedAt: now.Add(-time.Minute)}, Workspace: "main", Activity: model.ActivityWaiting, Attention: model.AttentionWaiting},
		proto.ThreadView{Thread: model.Thread{ID: "th5", WorkspaceID: "ws1", Name: "busy", CreatedAt: now.Add(-time.Minute)}, Workspace: "orion-dev", Activity: model.ActivityWorking})
	// orion's lone waiting window is gone: only main has a card that needs you.
	st.Agents = st.Agents[:3]
	m, _ := testModel(st)
	m.opened = nil
	press(m, "W")
	if !m.byWorkspace {
		t.Fatal("W did not group by workspace")
	}
	order := func() string {
		var out []string
		for _, r := range m.rows {
			switch {
			case r.head != nil:
				out = append(out, "["+r.head.id.name+"]")
			case r.thread != nil:
				out = append(out, r.thread.Name)
			case r.agent != nil:
				out = append(out, r.agent.Name)
			}
		}
		return strings.Join(out, " ")
	}
	want := "[main] asks lazersword fix-login quiet [orion-dev] busy"
	if got := order(); got != want {
		t.Fatalf("stacks\n got %s\nwant %s", got, want)
	}
	for _, r := range m.rows {
		if r.head != nil && r.selectable() {
			t.Fatal("the cursor can rest on a stack's heading")
		}
	}
	head := ansi.Strip(m.renderStackHead(m.rows[0], 40))
	for _, w := range []string{"main", "◆1", "●2", "○1"} {
		if !strings.Contains(head, w) {
			t.Fatalf("heading %q has no %q", head, w)
		}
	}
	// Folding main from its idle card leaves what needs you, and the cursor on it.
	selectRow(t, m, "thread:box/th3")
	press(m, "space")
	if got := order(); got != "[main] asks [orion-dev] busy" {
		t.Fatalf("folded main shows %s", got)
	}
	if th := m.selectedThread(); th == nil || th.Name != "asks" {
		t.Fatalf("after folding the cursor is on %+v", m.rows[m.cursor])
	}
	press(m, "space")
	if got := order(); got != want {
		t.Fatalf("space did not open the stack: %s", got)
	}
	// J and K jump from stack to stack; K inside a stack goes to its top first.
	selectRow(t, m, "thread:box/th3")
	press(m, "J")
	if th := m.selectedThread(); th == nil || th.Name != "busy" {
		t.Fatalf("J lands on %+v", m.rows[m.cursor])
	}
	press(m, "K")
	if th := m.selectedThread(); th == nil || th.Name != "asks" {
		t.Fatalf("K lands on %+v", m.rows[m.cursor])
	}
	press(m, "K")
	if th := m.selectedThread(); th == nil || th.Name != "asks" {
		t.Fatalf("K above the first stack moved to %+v", m.rows[m.cursor])
	}
	// orion-dev folded has nothing that needs you: its heading takes the
	// cursor, J reaches it, and Enter opens the stack again.
	press(m, "J")
	press(m, "space")
	if got := order(); got != "[main] asks lazersword fix-login quiet [orion-dev]" {
		t.Fatalf("folded orion-dev shows %s", got)
	}
	if r := m.rows[m.cursor]; r.head == nil || r.head.id.name != "orion-dev" {
		t.Fatalf("after folding orion-dev the cursor is on %+v", r)
	}
	press(m, "K")
	press(m, "J")
	if r := m.rows[m.cursor]; r.head == nil {
		t.Fatalf("J does not reach a folded stack's heading: %+v", r)
	}
	press(m, "enter")
	if got := order(); got != want {
		t.Fatalf("enter did not open the stack: %s", got)
	}
	if th := m.selectedThread(); th == nil || th.Name != "busy" {
		t.Fatalf("after opening the cursor is on %+v", m.rows[m.cursor])
	}
	// Only orion-dev needs attention now. Its heading stays below main.
	for _, th := range m.envs[0].state.Threads {
		if th.Name != "busy" && th.Name != "asks" {
			continue
		}
		th.Activity, th.Attention = model.ActivityIdle, model.AttentionNone
		if th.Name == "busy" {
			th.Activity, th.Attention = model.ActivityWaiting, model.AttentionWaiting
		}
		m.applyEvent(m.envs[0], proto.Event{Type: "thread.changed", Thread: &th})
	}
	if got := order(); !strings.HasPrefix(got, "[main]") || !strings.HasSuffix(got, "[orion-dev] busy") {
		t.Fatalf("attention reordered the stacks: %s", got)
	}
	press(m, "W")
	if m.byWorkspace || strings.Contains(order(), "[") {
		t.Fatalf("W did not go back to the list by state: %s", order())
	}
}

// Folded to its strip and grouped by workspace, the list lays out at the
// strip's own width: no line is cut with an ellipsis, and a stack's heading
// sits at the edge with a rule.
func TestStripStacks(t *testing.T) {
	m, _ := testModel(mixedState())
	m.opened = nil
	press(m, "W")
	m.column, m.width = true, miniWidth
	m.rebuild()
	out := m.viewMain(m.bodyHeight())
	t.Log("\n" + ansi.Strip(out))
	for i, l := range strings.Split(ansi.Strip(out), "\n") {
		if strings.Contains(l, "…") {
			t.Fatalf("line %d is cut: %q", i, l)
		}
		if w := ansi.StringWidth(l); w != miniWidth {
			t.Fatalf("line %d is %d wide: %q", i, w, l)
		}
	}
	if head := ansi.Strip(strings.Split(out, "\n")[0]); head != "main───" {
		t.Fatalf("the heading is %q", head)
	}
}

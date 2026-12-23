package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/amackera/lazersword/internal/model"
	"github.com/amackera/lazersword/internal/proto"
)

// workspace.list offers every workspace, stopped ones too, and picking one
// shows only its threads until "every workspace" widens the list again.
func TestWorkspaceListScopes(t *testing.T) {
	st := mixedState()
	st.Workspaces = append(st.Workspaces, model.Workspace{ID: "web", Name: "web", Kind: "host", Location: "/home/u/web"})
	st.Threads = append(st.Threads, proto.ThreadView{Thread: model.Thread{ID: "th9", WorkspaceID: "web", Name: "landing", CreatedAt: time.Now()}, Workspace: "web", Activity: model.ActivityIdle})
	m, _ := testModel(st)
	if indexOfThread(m, "th1") < 0 || indexOfThread(m, "th9") < 0 {
		t.Fatalf("both threads should show before scoping")
	}

	act(m, "workspace.list")
	var titles []string
	for _, a := range m.choices {
		titles = append(titles, a.Title)
	}
	got := strings.Join(titles, "\n")
	for _, want := range []string{"main  · running · 1 thread", "orion-dev  · running", "web  · stopped · 1 thread"} {
		if !strings.Contains(got, want) {
			t.Fatalf("choices %q, want %q", got, want)
		}
	}
	typeText(m, "web")
	press(m, "enter")
	if m.scope == nil || m.scope.id != "web" {
		t.Fatalf("scope %+v, want web", m.scope)
	}
	if indexOfThread(m, "th1") >= 0 || indexOfThread(m, "th9") < 0 {
		t.Fatalf("only web's thread should show")
	}
	if f := ansi.Strip(m.viewFooter()); !strings.Contains(f, "only web") {
		t.Fatalf("footer %q should say the scope", f)
	}

	act(m, "workspace.list")
	if m.choices[0].Title != "every workspace" {
		t.Fatalf("first choice %q, want every workspace", m.choices[0].Title)
	}
	press(m, "enter")
	if m.scope != nil || indexOfThread(m, "th1") < 0 {
		t.Fatalf("every workspace should widen the list again")
	}
}

func TestHideAndUnhideWorkspace(t *testing.T) {
	st := mixedState()
	st.Threads = append(st.Threads, proto.ThreadView{Thread: model.Thread{ID: "th2", WorkspaceID: "ws1", Name: "review-me"}, Review: true})
	m, f := testModel(st)
	e := m.envs[0]
	w := st.Workspaces[1]
	m.scopeTo(e, w)
	if m.attentionCount() != 1 || len(m.reviewHits()) != 1 {
		t.Fatal("expected both queues to have a hit")
	}
	act(m, "workspace.hide")
	typeText(m, "orion")
	press(m, "enter")
	if c, ok := f.last("workspace.hide"); !ok || c.params != (proto.WorkspaceRef{Workspace: w.ID}) {
		t.Fatalf("hide: %+v", c)
	}
	w.Hidden = true
	m.applyEvent(e, proto.Event{Type: "workspace.changed", Workspace: &w})
	if m.scope != nil || indexOfThread(m, "th1") < 0 || indexOfThread(m, "th2") >= 0 || m.attentionCount() != 0 || len(m.reviewHits()) != 0 {
		t.Fatal("hiding the scoped workspace should leave only main in the list and queues")
	}
	press(m, "W")
	if strings.Contains(m.viewMain(m.bodyHeight()), "orion") {
		t.Fatal("hidden stack still listed")
	}
	act(m, "workspace.list")
	if len(m.choices) != 1 || m.choices[0].ID != "scope:box/main" {
		t.Fatalf("visible choices: %+v", m.choices)
	}
	press(m, "esc")
	act(m, "workspace.unhide")
	if len(m.choices) != 1 || m.choices[0].ID != "unhide:box/ws1" {
		t.Fatalf("hidden choices: %+v", m.choices)
	}
	press(m, "enter")
	if c, ok := f.last("workspace.unhide"); !ok || c.params != (proto.WorkspaceRef{Workspace: w.ID}) {
		t.Fatalf("unhide: %+v", c)
	}
	w.Hidden = false
	m.applyEvent(e, proto.Event{Type: "workspace.changed", Workspace: &w})
	if indexOfThread(m, "th2") < 0 || m.attentionCount() != 1 || len(m.reviewHits()) != 1 {
		t.Fatal("unhide did not restore the workspace and both queues")
	}
}

func TestHiddenWorkspaceIsNotANewThreadChoice(t *testing.T) {
	m, _ := popupModel(t, func(p *modal) {
		for _, field := range p.req.Fields {
			if field.Key == stepWorkspace {
				if len(field.Choices) != 1 || field.Choices[0].ID != "box/main" {
					t.Fatalf("thread workspaces: %+v", field.Choices)
				}
				popupPress(p, "esc")
				return
			}
		}
		t.Fatal("missing workspace field")
	})
	st := &m.envs[0].state
	st.Workspaces = append(st.Workspaces, model.Workspace{ID: "web", Name: "web", Kind: "host", Running: true, Hidden: true})
	press(m, "t")
}

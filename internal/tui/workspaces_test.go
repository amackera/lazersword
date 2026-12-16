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

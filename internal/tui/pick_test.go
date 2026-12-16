package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nornscode/lazersword/internal/model"
	"github.com/nornscode/lazersword/internal/proto"
)

// fieldValue is what the form's field of key reads now, "" when hidden.
func fieldValue(p *modal, key string) (string, bool) {
	for _, i := range p.shownFields() {
		if p.req.Fields[i].Key == key {
			return p.tf.answers[key], true
		}
	}
	return "", false
}

// t opens one form: the prompt, and under it the selected thread's
// workspace with its projects, the model, the thinking level and plan mode,
// each filled in. Tab and the arrows change them; enter starts the thread.
func TestTOpensTheThreadForm(t *testing.T) {
	var screen string
	m, f := popupModel(t, func(p *modal) {
		if p.req.Kind != popupThread {
			t.Fatalf("t opened %s, not the thread form", p.req.Kind)
		}
		for key, want := range map[string]string{stepWorkspace: "box/main", stepModel: "claude/claude-opus-5-5", stepEffort: "", stepPlan: ""} {
			if got, shown := fieldValue(p, key); !shown || got != want {
				t.Fatalf("%s opens on %q (shown %v), want %q", key, got, shown, want)
			}
		}
		if _, shown := fieldValue(p, stepProjects); !shown {
			t.Fatal("a thread on main asks for its projects")
		}
		popupType(p, "sign in")
		popupPress(p, "tab") // workspace
		popupPress(p, "right")
		if _, shown := fieldValue(p, stepProjects); shown {
			t.Fatal("projects are main's alone")
		}
		popupPress(p, "tab") // model
		popupPress(p, "right")
		popupPress(p, "tab") // thinking
		popupPress(p, "right")
		popupPress(p, "tab") // plan mode
		popupPress(p, "space")
		screen = strings.Join(popupScreen(p), "\n")
		popupPress(p, "enter")
	})
	st := &m.envs[0].state
	st.Workspaces = append(st.Workspaces, model.Workspace{ID: "web", Name: "web", Kind: "host", Location: "/home/u/web", Running: true})
	m.rebuild()
	m.moveTo(indexOfThread(m, "th1"))
	press(m, "esc")
	press(m, "t")
	for _, want := range []string{"new thread · sign-in", "workspace", "web", "claude-fable-5-2", "thinking", "low", "plan mode", "on"} {
		if !strings.Contains(screen, want) {
			t.Fatalf("the form should show %q:\n%s", want, screen)
		}
	}
	c, ok := f.last("thread.new")
	if !ok {
		t.Fatalf("no thread.new: %v", f.methods())
	}
	p := c.params.(proto.ThreadNewParams)
	if p.Workspace != "web" || p.Name != "sign-in" || p.Message != "sign in" || p.Profile != "claude" || p.Model != "claude-fable-5-2" || p.Effort != "low" || !p.Plan {
		t.Fatalf("thread.new %+v", p)
	}
}

// The next form opens on the model and thinking level chosen last, with
// plan mode off; a profile with no thinking levels or plan mode hides them,
// and alt+m changes the model from the prompt.
func TestTheThreadFormRemembersAndHides(t *testing.T) {
	popups := 0
	m, f := popupModel(t, func(p *modal) {
		popups++
		switch popups {
		case 1:
			popupType(p, "one")
			popupPress(p, "tab") // workspace
			popupPress(p, "tab") // main's projects
			popupPress(p, "tab") // model
			popupPress(p, "tab") // thinking, from the default back round to max
			popupPress(p, "left")
			popupPress(p, "enter")
		case 2:
			if got, _ := fieldValue(p, stepEffort); got != "max" {
				t.Fatalf("thinking opens on %q, want the last one, max", got)
			}
			popupType(p, "two")
			// From the prompt, alt+m back past the first model wraps to codex.
			for range 4 {
				p.Update(tea.KeyPressMsg{Code: 'm', Mod: tea.ModAlt})
			}
			if got, _ := fieldValue(p, stepModel); !strings.HasPrefix(got, "codex/") {
				t.Fatalf("alt+m four times: %q", got)
			}
			if _, shown := fieldValue(p, stepEffort); shown {
				t.Fatal("codex takes no thinking level here")
			}
			if _, shown := fieldValue(p, stepPlan); shown {
				t.Fatal("codex has no plan mode here")
			}
			popupPress(p, "enter")
		}
	})
	m.moveTo(indexOfThread(m, "th1"))
	press(m, "esc")
	press(m, "t")
	c, _ := f.last("thread.new")
	if p := c.params.(proto.ThreadNewParams); p.Effort != "max" || p.Plan {
		t.Fatalf("first thread %+v", p)
	}
	press(m, "t")
	c, _ = f.last("thread.new")
	if p := c.params.(proto.ThreadNewParams); p.Profile != "codex" || p.Effort != "" || p.Plan || p.Message != "two" {
		t.Fatalf("second thread %+v", p)
	}
}

// Enter with no prompt says one is needed and starts nothing; esc closes.
func TestTheThreadFormNeedsAPrompt(t *testing.T) {
	m, f := popupModel(t, func(p *modal) {
		popupPress(p, "tab")
		popupPress(p, "enter")
		if p.closed || p.tf.focus != -1 || !strings.Contains(strings.Join(popupScreen(p), "\n"), "a prompt is needed") {
			t.Fatalf("enter with no prompt: closed %v focus %d", p.closed, p.tf.focus)
		}
		popupPress(p, "esc")
		if !p.closed {
			t.Fatal("esc on the prompt closes the form")
		}
	})
	m.moveTo(indexOfThread(m, "th1"))
	press(m, "esc")
	press(m, "t")
	if _, ok := f.last("thread.new"); ok || m.launch != nil {
		t.Fatalf("no thread: %v", f.methods())
	}
}

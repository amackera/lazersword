package tui

import (
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amackera/lazersword/internal/model"
	"github.com/amackera/lazersword/internal/proto"
)

// The list is threads as cards, and a window outside any thread as a row
// of its own only while it needs you or works; an idle thread is in Idle,
// and one you settled in Settled, folded to its count on the footer until it is opened.
func TestSidebarByState(t *testing.T) {
	st := mixedState()
	st.Threads = append(st.Threads,
		proto.ThreadView{Thread: model.Thread{ID: "th2", WorkspaceID: "main", Name: "old", CreatedAt: time.Now().Add(-time.Hour), SettledAt: time.Now()}, Workspace: "main", Activity: model.ActivityDone},
		proto.ThreadView{Thread: model.Thread{ID: "th3", WorkspaceID: "main", Name: "quiet", CreatedAt: time.Now().Add(-time.Minute)}, Workspace: "main", Activity: model.ActivityIdle})
	st.Agents = append(st.Agents, proto.AgentView{Agent: model.Agent{ID: "a9", WorkspaceID: "main", Name: "quiet", Profile: "claude", Lifecycle: model.LifecycleLive}, Workspace: "main", Activity: model.ActivityIdle})
	m, _ := testModel(st)
	m.opened = nil
	m.rebuild()
	keys := func() string {
		var out []string
		for _, r := range m.rows {
			k := rowKey(r)
			switch {
			case r.card != nil:
				k = "card:" + r.part
			case r.spacer:
				k = "spacer"
			}
			out = append(out, k)
		}
		return strings.Join(out, " ")
	}
	want := "agent:a4 spacer spacer agent:a3 spacer thread:box/th1 card:name card:meta spacer spacer thread:box/th3 card:name card:meta spacer"
	if got := keys(); got != want {
		t.Fatalf("rows\n got %s\nwant %s", got, want)
	}
	for _, r := range m.rows {
		if r.group != "" && r.selectable() {
			t.Fatalf("the cursor can rest on the heading %q", r.group)
		}
	}
	// z shows the settled threads from wherever the cursor is, and hides
	// them again; one under the cursor gives it to the thread above.
	press(m, "z")
	if got := keys(); got != want+" spacer group:settled thread:box/th2 card:name card:meta spacer" {
		t.Fatalf("settled did not open to its threads alone: %s", got)
	}
	selectRow(t, m, "thread:box/th2")
	press(m, "z")
	if got := keys(); got != want {
		t.Fatalf("settled did not fold: %s", got)
	}
	if got := rowKey(m.rows[m.cursor]); got != "thread:box/th3" {
		t.Fatalf("after folding settled the cursor is on %s", got)
	}
}

// The panel shows the selected thread's windows; l moves the cursor into
// it, j moves within it, the selection and the desk follow it there, and h
// comes back to the card.
func TestPanelCursor(t *testing.T) {
	m := mixedModel()
	m.panelPane = "%99" // as if lzr panel were up beside the stage
	for i, r := range m.rows {
		if r.thread != nil {
			m.cursor = i
		}
	}
	m.stats = map[string]statEntry{"box/th1": {at: time.Now(), repos: []proto.RepoStat{{Name: "lazersword", Added: 12, Removed: 3}}, ok: true}}
	m.rows[m.cursor].thread.Components = []string{"lazersword"}
	text := m.panelText(panelWidth - 1)
	for _, want := range []string{"fix-login", "repositories", "+12", "agents", "shells"} {
		if !strings.Contains(text, want) {
			t.Fatalf("panel has no %q:\n%s", want, text)
		}
	}
	press(m, "l")
	if a := m.target(); a == nil || a.ID != "a1" {
		t.Fatalf("l lands on the thread's agent: %+v", a)
	}
	press(m, "j")
	if a := m.selected(); a == nil || a.ID != "a2" {
		t.Fatalf("j moves to its shell: %+v", a)
	}
	if m.restKey() != "panel:agent:a2" {
		t.Fatalf("the desk follows the panel's cursor: %q", m.restKey())
	}
	press(m, "h")
	if m.inPanel || m.selectedThread() == nil {
		t.Fatal("h goes back to the card")
	}
}

// A question too long for the narrow list wraps above the line the answer
// is typed on, hint and all, instead of running off its edge.
func TestNarrowQuestion(t *testing.T) {
	m := mixedModel()
	m.width, m.height = stateWidth, 30
	for i, r := range m.rows {
		if r.thread != nil {
			m.cursor = i
		}
	}
	m.openPrompt(promptArchiveThread)
	lines := strings.Split(m.View().Content, "\n")
	text := strings.Join(lines, " ")
	for _, want := range []string{"branch stays", "y to archive"} {
		if !strings.Contains(strings.Join(strings.Fields(ansi.Strip(text)), " "), want) {
			t.Fatalf("no %q in\n%s", want, strings.Join(lines, "\n"))
		}
	}
	for _, l := range lines {
		if ansi.StringWidth(l) > stateWidth {
			t.Fatalf("line wider than %d: %q", stateWidth, ansi.Strip(l))
		}
	}
	if len(lines) != m.height {
		t.Fatalf("%d lines for a height of %d", len(lines), m.height)
	}
}

// A card that needs you shows its state and a rail. The request stays
// in the agent's pane so the card ends after the metadata.
func TestWaitingCard(t *testing.T) {
	st := mixedState()
	st.Threads[0].Activity = model.ActivityWaiting
	st.Threads[0].Attention = model.AttentionWaiting
	st.Threads[0].Waiting = "run make migrate?"
	st.Agents[0].Model, st.Agents[0].Context = "claude-opus-5-5", 142_300
	m, _ := testModel(st)
	m.width, m.height = stateWidth, 30
	m.stats = map[string]statEntry{"box/th1": {at: time.Now(), repos: []proto.RepoStat{{Name: "lazersword", Added: 12, Removed: 3}}, ok: true}}
	for i, r := range m.rows {
		if r.thread != nil {
			m.cursor = i
		}
		if r.part == partNote {
			t.Fatal("waiting card has an extra note row")
		}
	}
	text := ansi.Strip(m.View().Content)
	if strings.Contains(text, "Needs you") {
		t.Fatalf("a group has no heading:\n%s", text)
	}
	for _, want := range []string{"◆ waiting", "fix-login", "opus 5.5 · 142k", "+12 −3", "✳❯", "▎"} {
		if !strings.Contains(text, want) {
			t.Fatalf("no %q in\n%s", want, text)
		}
	}
	lift := strings.TrimSuffix(lipgloss.NewStyle().Background(cLift).Render("x"), "x\x1b[m")
	if !strings.Contains(m.View().Content, lift) {
		t.Fatal("the selected card is not filled")
	}
}

// stripPlain is the border strip without tmux's style markup.
func stripPlain(s string) string {
	return strings.ReplaceAll(regexp.MustCompile(`#\[[^]]*\]`).ReplaceAllString(s, ""), "##", "#")
}

// The panel starts folded: no pane, its marks on the window's top border.
// l opens it with the cursor inside, its pane taking the border's place,
// and | folds it again, closing the pane and putting the marks back.
func TestPanelFolds(t *testing.T) {
	m, _ := deskModel()
	m.prefsPath = t.TempDir() + "/prefs.json"
	m.stage = "%50"
	m.panelOff, m.panelPane = true, ""
	var opened, killed []string
	m.openPanel = func(pane, command string, width int) (string, error) {
		opened = append(opened, pane)
		return "%99", nil
	}
	m.killPane = func(pane string) error { killed = append(killed, pane); return nil }
	var strips []string
	m.borderStrip = func(pane, text string) error {
		if pane != "%1" {
			t.Fatalf("strip on %s, not lzr's window", pane)
		}
		strips = append(strips, text)
		return nil
	}
	selectRow(t, m, "thread:box/th1")
	m.stats = map[string]statEntry{"box/th1": {at: time.Now(), repos: []proto.RepoStat{{Name: "lazersword", Added: 1534, Removed: 134}}, ok: true}}
	run(m, m.ensureSides())
	if len(opened) != 0 || m.panelPane != "" || len(strips) == 0 {
		t.Fatalf("folded panel is not on the border: opened %v strips %q", opened, strips)
	}
	strip := stripPlain(strips[len(strips)-1])
	// the diff in lines, short; the agent by its state; the shells counted
	for _, want := range []string{"± 1k", "✳ ●", "❯ 1", "‹ "} {
		if !strings.Contains(strip, want) {
			t.Fatalf("strip has no %q: %q", want, strip)
		}
	}
	press(m, "l")
	if m.panelOff || !m.inPanel || len(opened) != 1 || m.panelPane != "%99" || strips[len(strips)-1] != "" {
		t.Fatalf("l did not open it: off %v in %v opened %v strips %q", m.panelOff, m.inPanel, opened, strips)
	}
	press(m, "|")
	if !m.panelOff || m.panelPane != "" || len(killed) == 0 || killed[len(killed)-1] != "%99" || strips[len(strips)-1] == "" {
		t.Fatalf("| did not fold it: off %v pane %q killed %v strips %q", m.panelOff, m.panelPane, killed, strips)
	}
}

// The cursor's edge is a coloured first cell that keeps what was in it, so
// a selected row still shows whether its pane is on the desk.
func TestSelectionKeepsTheDeskBar(t *testing.T) {
	for _, lead := range []string{" ", "▌", "▏", "┆"} {
		row := selRow(lead + "! ● fix-login")
		if got := ansi.Strip(row); got != lead+"! ● fix-login" {
			t.Fatalf("lead %q: %q", lead, got)
		}
	}
}

// The panel shows the thread's pull requests as GitHub said: state, checks,
// and review; the repository gets its ↗, and the strip says how the checks
// stand. Pull request lines are not stops for the cursor.
func TestPanelPullRequests(t *testing.T) {
	m := mixedModel()
	m.panelPane = "%99"
	for i, r := range m.rows {
		if r.thread != nil {
			m.cursor = i
		}
	}
	m.rows[m.cursor].thread.Components = []string{"lazersword"}
	n := m.panelCount()
	m.prs = map[string]prEntry{"box/th1": {at: time.Now(), prs: []proto.PRStatus{{Repo: "lazersword", Number: 16, State: "open", Review: "approved", Passed: 4, Failed: 1}}}}
	text := ansi.Strip(m.panelText(panelWidth - 1))
	for _, want := range []string{"pull requests", "lazersword #16", "open", "✓4 ✗1", "approved", "↗"} {
		if !strings.Contains(text, want) {
			t.Fatalf("panel has no %q:\n%s", want, text)
		}
	}
	for _, l := range strings.Split(text, "\n") {
		if ansi.StringWidth(l) > panelWidth-1 {
			t.Fatalf("line wider than the panel: %q", l)
		}
	}
	if m.panelCount() != n {
		t.Fatal("pull request lines took the cursor")
	}
	if strip := stripPlain(m.stripText()); !strings.Contains(strip, "↗ ✗") {
		t.Fatalf("strip has no failing ↗:\n%s", strip)
	}
}

// A Stop has the thread's diff read again without blanking it, and the
// same Stop sent again (an idle pane's output moving its activity) leaves
// the reading alone.
func TestStopKeepsDiffWhileReread(t *testing.T) {
	m := mixedModel()
	e := m.envs[0]
	m.stats = map[string]statEntry{"box/th1": {at: time.Now(), repos: []proto.RepoStat{{Name: "lazersword", Added: 12, Removed: 3}}, ok: true}}
	var ag proto.AgentView
	for _, a := range e.state.Agents {
		if a.ThreadID == "th1" {
			ag = a
		}
	}
	if ag.ID == "" {
		t.Fatal("no agent in th1")
	}
	ag.Observation.Event, ag.Observation.At = "Stop", time.Now()
	m.applyEvent(e, proto.Event{Type: "agent.changed", Agent: &ag})
	st := m.stats["box/th1"]
	if !st.ok || !st.stale || len(st.repos) != 1 {
		t.Fatalf("a new Stop: %+v", st)
	}
	m.stats["box/th1"] = statEntry{at: time.Now(), repos: st.repos, ok: true}
	ag.LastActivityAt = time.Now()
	m.applyEvent(e, proto.Event{Type: "agent.changed", Agent: &ag})
	if st := m.stats["box/th1"]; st.stale {
		t.Fatal("the same Stop again made the reading stale")
	}
	if d := m.cardDiff(e, &e.state.Threads[0]); !strings.Contains(d, "+12") {
		t.Fatalf("card diff %q", d)
	}
}

// Folded, the settled count is on the footer line, and a click on it opens
// the group; open, its heading sits at the bottom of the list, below the
// space the other groups leave, and a click on it folds the group again.
func TestSettledAtBottom(t *testing.T) {
	st := mixedState()
	st.Threads = append(st.Threads,
		proto.ThreadView{Thread: model.Thread{ID: "th2", WorkspaceID: "main", Name: "old", CreatedAt: time.Now().Add(-time.Hour), SettledAt: time.Now()}, Workspace: "main", Activity: model.ActivityDone})
	m, _ := testModel(st)
	m.opened = nil
	m.rebuild()
	foot := ansi.Strip(m.viewFooter())
	if !strings.HasSuffix(foot, "1 settled ›") {
		t.Fatalf("the footer is %q, without the settled count", foot)
	}
	m.click(tea.Mouse{Button: tea.MouseLeft, X: len([]rune(foot)) - 2, Y: m.height - 1})
	if !m.settledOpen() {
		t.Fatal("a click on the settled count did not open it")
	}
	if foot := ansi.Strip(m.viewFooter()); strings.Contains(foot, "settled") {
		t.Fatalf("open, the footer still counts settled: %q", foot)
	}
	h := m.bodyHeight()
	if len(m.rows) >= h {
		t.Skip("the list is too tall to leave a gap")
	}
	lines := strings.Split(m.viewList(m.listWidth(), h), "\n")
	at, gap := m.settledGap(h)
	if got := ansi.Strip(lines[at+gap]); !strings.Contains(got, "1 settled") {
		t.Fatalf("the settled heading is not below the gap: %q", got)
	}
	m.click(tea.Mouse{Button: tea.MouseLeft, Y: at + gap})
	if m.settledOpen() {
		t.Fatal("a click on the settled heading did not fold it")
	}
}

// Folded to its strip, a thread is one line: its state's mark and the start
// of its name, a few cells wide, for a narrow screen.
func TestStripFoldsThreadsToMarks(t *testing.T) {
	st := mixedState()
	st.Threads = append(st.Threads,
		proto.ThreadView{Thread: model.Thread{ID: "th2", WorkspaceID: "main", Name: "review-me", CreatedAt: time.Now()}, Workspace: "main", Activity: model.ActivityIdle, Review: true})
	m, _ := testModel(st)
	m.column = true
	m.rebuild()
	var threads []string
	for _, r := range m.rows {
		if r.card != nil {
			t.Fatalf("a card's line in the strip: %+v", r)
		}
		if r.thread != nil {
			threads = append(threads, r.thread.Name)
		}
	}
	if len(threads) != 2 {
		t.Fatalf("threads in the strip: %v", threads)
	}
	w := m.columnWidth()
	m.width = w
	text := ansi.Strip(m.viewMain(m.bodyHeight()))
	if strings.Contains(text, "…") {
		t.Fatalf("the strip cuts its lines:\n%s", text)
	}
	for _, want := range []string{"» rev", "● fix"} {
		if !strings.Contains(text, want) {
			t.Fatalf("the strip lacks %q:\n%s", want, text)
		}
	}
	for _, l := range strings.Split(text, "\n") {
		if ansi.StringWidth(l) > w {
			t.Fatalf("line %q is wider than %d", l, w)
		}
	}
}

// A model id is said short, and a context size in thousands or millions.
func TestCardUsageWords(t *testing.T) {
	for id, want := range map[string]string{"claude-opus-5-5": "opus 5.5", "claude-sonnet-4-5-20250929": "sonnet 4.5", "claude-fable-5-2": "fable 5.2", "opus": "opus"} {
		if got := modelName(id); got != want {
			t.Errorf("modelName(%q) = %q, want %q", id, got, want)
		}
	}
	for n, want := range map[int]string{800: "1k", 142_300: "142k", 1_260_000: "1.3M"} {
		if got := tokens(n); got != want {
			t.Errorf("tokens(%d) = %q, want %q", n, got, want)
		}
	}
}

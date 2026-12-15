package tui

// The list by state: an alternative to host > workspace > thread. It holds
// threads and nothing else, in four groups, what needs you, what is
// working, what sits idle, and what you settled (folded behind its count),
// each a card:
// its workspace and its state, the thread, its branch with how far it has
// moved and who works in it, and for one that needs you, what it waits on.
// Only the selected card is filled; one that needs you has a rail in its
// state's colour. Cards never animate; one moves only when its group does. A
// thread's shells, services, and repositories belong to a panel on the
// right, not to this list. L switches; [tmux]
// sidebar = "state" starts here.

import (
	"fmt"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nornscode/egdir/internal/model"
	"github.com/nornscode/egdir/internal/proto"
)

// stateWidth is eg's width beside the stage in the list by state: a thread
// card needs less room than the tree, and the panel takes the right.
const stateWidth = 32

// deskWidth is the width eg keeps beside the stage.
func (m *Model) deskWidth() int { return min(stateWidth, m.cfg.Tmux.DeskWidth) }

const (
	groupNeeds   = "needs you"
	groupWorking = "working"
	groupIdle    = "idle"
	groupSettled = "settled"
)

// settledOpen says whether the settled group's threads are shown. It
// starts folded behind its count; the other groups are always open. The
// headings are never selected, so the cursor only ever rests on threads.
func (m *Model) settledOpen() bool { return m.opened["group:"+groupSettled] }

// toggleSettled shows or hides the settled threads. Hiding them with the
// cursor on one moves it to the nearest thread above.
func (m *Model) toggleSettled() tea.Cmd {
	if m.opened == nil {
		m.opened = map[string]bool{}
	}
	m.opened["group:"+groupSettled] = !m.opened["group:"+groupSettled]
	if th := m.selectedThread(); th != nil && th.Settled() && !m.settledOpen() {
		m.selKey = ""
		m.rebuild()
		m.snap(-1)
		m.afterMove()
		return nil
	}
	m.rebuild()
	return nil
}

// settledGap is where the settled group starts in the rows and how many
// blank lines push it to the bottom of a list h lines tall, so it sits
// below the space the other groups leave. With no settled group, or rows
// that do not fit, there is no gap.
func (m *Model) settledGap(h int) (at, gap int) {
	at = -1
	for i, r := range m.rows {
		if r.group == groupSettled {
			at = i
			break
		}
	}
	if at < 0 || m.scroll() > 0 || len(m.rows) >= h {
		return -1, 0
	}
	return at, h - len(m.rows)
}

// stateRows is every host's open threads in the three groups.
func (m *Model) stateRows(q string) []row {
	type unit struct {
		at   time.Time
		rows []row
	}
	groups := map[string][]unit{}
	put := func(g string, at time.Time, rows ...row) { groups[g] = append(groups[g], unit{at, rows}) }
	many := len(m.envs) >= 2
	for _, e := range m.envs {
		for _, w := range e.state.Workspaces {
			body, _, _ := m.workspaceRows(e, w, q)
			// workspaceRows lays a thread out with its windows beneath it;
			// a card takes the thread alone. A window outside any thread is
			// a row of its own while it needs you or works; quiet, it and
			// the workspace's services are not listed: the groups are threads.
			for _, r := range body {
				switch {
				case r.thread != nil:
					th := r.thread
					r.many = many
					rows := []row{r, {env: e, card: th, part: partName}, {env: e, card: th, part: partMeta}}
					if threadGroup(th) == groupNeeds && cardNote(th) != "" {
						rows = append(rows, row{env: e, card: th, part: partNote})
					}
					rows = append(rows, row{spacer: true})
					put(threadGroup(th), th.CreatedAt, rows...)
				case r.indent:
					// a thread's window or service: the panel's
				case r.agent != nil && r.agent.Attention != model.AttentionNone:
					put(groupNeeds, r.agent.CreatedAt, r, row{spacer: true})
				case r.agent != nil && r.agent.Activity == model.ActivityWorking:
					put(groupWorking, r.agent.CreatedAt, r, row{spacer: true})
				}
			}
		}
	}
	var rows []row
	for _, g := range []string{groupNeeds, groupWorking, groupIdle, groupSettled} {
		us := groups[g]
		if len(us) == 0 {
			continue
		}
		sort.SliceStable(us, func(i, j int) bool { return us[i].at.Before(us[j].at) })
		if len(rows) > 0 && !rows[len(rows)-1].spacer {
			rows = append(rows, row{spacer: true})
		}
		rows = append(rows, row{group: g, count: len(us)})
		if g == groupSettled && !m.settledOpen() && q == "" {
			continue
		}
		for _, u := range us {
			rows = append(rows, u.rows...)
		}
	}
	return rows
}

func threadGroup(th *proto.ThreadView) string {
	switch {
	case th.Settled():
		return groupSettled
	case th.Opening:
		return groupWorking
	case th.Attention != model.AttentionNone || th.Review:
		return groupNeeds
	case th.Activity == model.ActivityWorking:
		return groupWorking
	}
	return groupIdle
}

// renderGroup is a group's heading: its name and how many it holds, the
// count with › when the group is folded.
func (m *Model) renderGroup(r row, w int) string {
	label := strings.ToUpper(r.group[:1]) + r.group[1:]
	count := fmt.Sprint(r.count)
	if r.group == groupSettled && !m.settledOpen() {
		count += " ›"
	}
	gap := strings.Repeat(" ", max(1, w-1-ansi.StringWidth(label)-ansi.StringWidth(count)))
	st := map[string]lipgloss.Style{groupNeeds: attnSt, groupWorking: bold, groupIdle: dim, groupSettled: dim}[r.group]
	return " " + st.Render(label) + gap + dim.Render(count)
}

// The lines of a card after its first.
const (
	partName = "name" // the thread's name
	partMeta = "meta" // its branch, how far it moved, who works in it
	partNote = "note" // what it waits on, for one that needs you
)

const markReview, markPlanned, markOpening = "»", "◌", "…"

// cardState is a card's state in a mark and a word, and its colour: a
// state that needs you in its own colour, working in cyan, the rest dim.
func cardState(th *proto.ThreadView) (string, lipgloss.Style) {
	switch {
	case th.Planned:
		return markPlanned + " planned", dim
	case th.Opening:
		// Its worktrees and first window are still being made: say so, or
		// the row looks like a thread whose agent never came.
		return markOpening + " opening", colors[model.ActivityWorking]
	case th.Settled():
		return glyphs[model.ActivityDone] + " settled", dim
	case th.Review && th.Held:
		return markReview + " held", reviewSt
	case th.Review:
		return markReview + " review", reviewSt
	}
	r, ok := glyphs[th.Activity]
	if !ok {
		return "· " + string(th.Activity), dim
	}
	st := dim
	switch {
	case threadGroup(th) == groupNeeds:
		st = colors[th.Activity]
		if th.Attention != model.AttentionNone && th.Activity != model.ActivityFailed {
			st = attnSt
		}
	case th.Activity == model.ActivityWorking:
		st = colors[th.Activity]
	}
	if count := th.Children.String(); th.Activity == model.ActivityWorking && count != "" {
		return r + " working · " + count, st
	}
	return r + " " + string(th.Activity), st
}

// cardNote is what a card that needs you says on its last line.
func cardNote(th *proto.ThreadView) string {
	what := threadWhat(th)
	switch what {
	case string(th.Activity), "review":
		return "" // a card in review says so with its mark
	}
	return what
}

// cardSelected says whether a card's lines are the selected card's.
func (m *Model) cardSelected(th *proto.ThreadView) bool {
	return th != nil && m.cursor >= 0 && m.cursor < len(m.rows) && m.rows[m.cursor].thread == th
}

// cardRail is the column left of a card: the desk's mark when its agent is
// on the stage, else a rail in its state's colour when it needs you.
func (m *Model) cardRail(e *env, th *proto.ThreadView) string {
	_, st := cardState(th)
	lead := m.deskLead(m.threadAgent(e, th))
	needs := threadGroup(th) == groupNeeds
	switch {
	case lead != " " && needs:
		return st.Render(lead)
	case lead != " ":
		return keySt.Render(lead)
	case needs:
		return st.Render("▎")
	}
	return " "
}

// cardLine lays out one line of a card: its rail, then l and r at the two
// ends, filled when the card is selected.
func (m *Model) cardLine(e *env, th *proto.ThreadView, l, r string, w int) string {
	inner := w - 1
	gap := inner - ansi.StringWidth(l) - ansi.StringWidth(r)
	if gap < 1 {
		l = ansi.Truncate(l, max(0, inner-ansi.StringWidth(r)-1), "…")
		gap = max(1, inner-ansi.StringWidth(l)-ansi.StringWidth(r))
	}
	line := l + strings.Repeat(" ", gap) + r
	rail := m.cardRail(e, th)
	if m.cardSelected(th) {
		return rail + onLift(line)
	}
	return rail + line
}

// renderCard is a card's first line: its workspace, and its state with how
// long the thread has been open.
func (m *Model) renderCard(r row, w int, _ bool) string {
	th := r.thread
	where := th.Workspace
	if r.many {
		where += " · " + r.env.Name
	}
	state, st := cardState(th)
	if !th.CreatedAt.IsZero() {
		state += " " + model.FormatAge(time.Since(th.CreatedAt))
	}
	if r.dim {
		st = dim
	}
	return m.cardLine(r.env, th, " "+dim.Render(where), st.Render(state)+" ", w)
}

// renderCardPart is one of a card's lines after its first.
func (m *Model) renderCardPart(r row, w int) string {
	th := r.card
	switch r.part {
	case partName:
		name := th.Name
		if len(th.PRs) > 0 {
			name += " ↗"
		}
		st := bold
		if r.dim {
			st = dim
		}
		return m.cardLine(r.env, th, " "+st.Render(name), "", w)
	case partMeta:
		branch := ""
		if th.Branch != "" {
			branch = "⑂ " + th.Branch
		}
		right := strings.TrimSpace(m.cardDiff(r.env, th) + " " + m.cardAgents(r.env, th))
		if right != "" {
			right += " "
		}
		return m.cardLine(r.env, th, " "+dim.Render(ansi.Truncate(branch, max(4, w/2), "…")), right, w)
	case partNote:
		_, st := cardState(th)
		return m.cardLine(r.env, th, " "+st.UnsetBold().Render(cardNote(th)), "", w)
	}
	return ""
}

// cardDiff is how far a thread has moved from main, over its repositories,
// once it has been read.
func (m *Model) cardDiff(e *env, th *proto.ThreadView) string {
	st, ok := m.stats[statKey(e, th)]
	if !ok || !st.ok {
		return ""
	}
	add, del := 0, 0
	for _, r := range st.repos {
		add, del = add+r.Added, del+r.Removed
	}
	if add == 0 && del == 0 {
		return ""
	}
	return addSt.Render(fmt.Sprintf("+%d", add)) + " " + delSt.Render(fmt.Sprintf("−%d", del))
}

// cardAgents is a mark for each window in the thread: ✳ Claude, ◈ Codex,
// ❯ a shell, ◆ any other agent.
func (m *Model) cardAgents(e *env, th *proto.ThreadView) string {
	var b strings.Builder
	for i := range e.state.Agents {
		a := &e.state.Agents[i]
		if a.ThreadID != th.ID || a.Lifecycle == model.LifecycleGone {
			continue
		}
		switch {
		case m.shellKind(e, a):
			b.WriteString(dim.Render("❯"))
		case strings.HasPrefix(a.Profile, "claude"):
			b.WriteString(claudeSt.Render("✳"))
		case strings.HasPrefix(a.Profile, "codex"):
			b.WriteString(codexSt.Render("◈"))
		default:
			b.WriteString(dim.Render("◆"))
		}
	}
	return b.String()
}

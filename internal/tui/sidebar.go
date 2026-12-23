package tui

// The list by state: an alternative to host > workspace > thread. It holds
// threads and nothing else, in four groups with no headings, what needs
// you, what is working, what sits idle, and what you settled (folded
// behind one line with its count), each a card:
// its workspace and its state, the thread, its branch with how far it has
// moved and who works in it, and a note for a held review.
// Only the selected card is filled; one that needs you has a rail in its
// state's colour. Cards never animate; one moves only when its group does. A
// thread's shells, services, and repositories belong to a panel on the
// right, not to this list. W groups it by workspace instead (stacks.go).

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amackera/lazersword/internal/model"
	"github.com/amackera/lazersword/internal/proto"
)

// stateWidth is lzr's width beside the stage in the list by state: a thread
// card needs less room than the tree, and the panel takes the right.
const stateWidth = 40

// deskWidth is the width lzr keeps beside the stage.
func (m *Model) deskWidth() int { return min(stateWidth, m.cfg.Tmux.DeskWidth) }

const (
	groupNeeds   = "needs you"
	groupWorking = "working"
	groupIdle    = "idle"
	groupSettled = "settled"
)

// settledOpen says whether the settled group's threads are shown. It
// starts folded, its count on the footer line; open, it keeps a line of its
// own at the bottom of the list, which folds it again. The other groups have
// no line of their own. That line is never selected, so the cursor only ever
// rests on threads.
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

// stateRows is every host's open threads in the three groups, or, grouped
// by workspace, in a stack per workspace (stacks.go), with settled last.
func (m *Model) stateRows(q string) []row {
	groups := map[string][]unit{}
	put := func(g string, at time.Time, st stackID, rows ...row) {
		groups[g] = append(groups[g], unit{at: at, group: g, stack: st, rows: rows})
	}
	many := len(m.envs) >= 2
	for _, e := range m.envs {
		for _, w := range e.state.Workspaces {
			if !m.inScope(e, w) {
				continue
			}
			sid := stackID{env: e, id: w.ID, name: w.Name}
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
					if m.column {
						// Folded, a thread is one line: its mark and its name's start.
						put(threadGroup(th), th.CreatedAt, sid, r)
						continue
					}
					rows := []row{r, {env: e, card: th, part: partName}, {env: e, card: th, part: partMeta}}
					if threadGroup(th) == groupNeeds && cardNote(th) != "" {
						rows = append(rows, row{env: e, card: th, part: partNote})
					}
					rows = append(rows, row{spacer: true})
					put(threadGroup(th), th.CreatedAt, sid, rows...)
				case r.indent:
					// a thread's window or service: the panel's
				case r.agent != nil && r.agent.Attention != model.AttentionNone:
					put(groupNeeds, r.agent.CreatedAt, sid, m.lone(r)...)
				case r.agent != nil && r.agent.Activity == model.ActivityWorking:
					put(groupWorking, r.agent.CreatedAt, sid, m.lone(r)...)
				}
			}
		}
	}
	var rows []row
	m.settledFolded = 0
	open := []string{groupNeeds, groupWorking, groupIdle}
	if m.byWorkspace {
		var us []unit
		for _, g := range open {
			us = append(us, groups[g]...)
		}
		rows = m.stackRows(us, q, many)
		open = nil
	}
	for _, g := range append(open, groupSettled) {
		us := groups[g]
		if len(us) == 0 {
			continue
		}
		if g == groupSettled && !m.settledOpen() && q == "" {
			// Folded, settled is only its count, on the footer line.
			m.settledFolded = len(us)
			continue
		}
		sort.SliceStable(us, func(i, j int) bool { return us[i].at.Before(us[j].at) })
		// A group has no heading: each card says its state, and a blank
		// line more than between cards sets one group off from the next.
		if len(rows) > 0 {
			rows = append(rows, row{spacer: true})
		}
		if g == groupSettled {
			// Open, settled keeps one line, its count, to fold behind.
			rows = append(rows, row{group: g, count: len(us)})
		}
		for _, u := range us {
			rows = append(rows, u.rows...)
		}
	}
	return rows
}

// unit is one card's rows, or a lone window's, with what places it: its
// group, its workspace, and when it was made.
type unit struct {
	at    time.Time
	group string
	stack stackID
	rows  []row
}

// lone is a window outside any thread as rows: itself, and a blank line
// after it unless the list is folded to its strip.
func (m *Model) lone(r row) []row {
	if m.column {
		return []row{r}
	}
	return []row{r, {spacer: true}}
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

// renderGroup is the settled threads' one line: how many there are, with
// › when they are folded.
func (m *Model) renderGroup(r row, w int) string {
	label := fmt.Sprintf("%d %s", r.count, r.group)
	if !m.settledOpen() {
		label += " ›"
	}
	return " " + dim.Render(ansi.Truncate(label, max(0, w-1), "…"))
}

// miniWidth is lzr's pane folded to its strip, for a narrow screen: the
// gutter, the rail, a thread's mark, and the first three cells of its name.
const miniWidth = 7

// renderMini is a thread folded to one line of the strip: its rail, its
// state's mark in its colour, and the start of its name.
func (m *Model) renderMini(r row, w int) string {
	th := r.thread
	state, st := cardState(th)
	mark, _, _ := strings.Cut(state, " ")
	if r.dim {
		st = dim
	}
	name := ansi.Truncate(th.Name, max(0, w-3), "")
	line := st.Render(mark) + " " + name
	line += strings.Repeat(" ", max(0, w-1-ansi.StringWidth(line)))
	rail := m.cardRail(r.env, th)
	if m.cardSelected(th) {
		return rail + onLift(line)
	}
	return rail + line
}

// renderMiniGroup is the settled line folded: its count, with › when folded.
func (m *Model) renderMiniGroup(r row, w int) string {
	label := fmt.Sprintf("%d", r.count)
	if !m.settledOpen() {
		label += "›"
	}
	return " " + dim.Render(ansi.Truncate(label, max(0, w-1), ""))
}

// The lines of a card after its first.
const (
	partName = "name" // the thread's name
	partMeta = "meta" // its model and context, how far it moved, who works in it
	partNote = "note" // a held review or plan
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

// Waiting cards show only their state and age. The agent's pane has the ask.
func cardNote(th *proto.ThreadView) string {
	var note string
	switch {
	case th.Review && th.Held:
		note = "held"
		if th.Note != "" {
			note += ": " + th.Note
		}
	case th.Planned:
		note = th.Prompt
	}
	return strings.Join(strings.Fields(note), " ")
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
// long it has been in it, or, when nothing says, how long the thread has
// been open. Grouped by workspace, its stack's heading names the workspace
// and the card leaves it out.
func (m *Model) renderCard(r row, w int, _ bool) string {
	th := r.thread
	where := th.Workspace
	if r.many {
		where += " · " + r.env.Name
	}
	if m.byWorkspace {
		where = ""
	}
	state, st := cardState(th)
	if since := cardSince(th); !since.IsZero() {
		state += " " + model.FormatAge(time.Since(since))
	}
	if r.dim {
		st = dim
	}
	return m.cardLine(r.env, th, " "+dim.Render(where), st.Render(state)+" ", w)
}

// cardSince is when a card's state began, for its age: a planned or opening
// thread counts from when it was made.
func cardSince(th *proto.ThreadView) time.Time {
	if th.Since.IsZero() || th.Planned || th.Opening {
		return th.CreatedAt
	}
	return th.Since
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
		right := strings.TrimSpace(m.cardDiff(r.env, th) + " " + m.cardAgents(r.env, th))
		if right != "" {
			right += " "
		}
		left := ""
		if u := cardUsage(r.env, th); u != "" {
			left = " " + dim.Render(ansi.Truncate(u, max(4, w/2), "…"))
		}
		return m.cardLine(r.env, th, left, right, w)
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

// cardUsage is the model and context size of the thread's agent with the
// most context, as its transcript last said them: "opus 5.5 · 142k".
func cardUsage(e *env, th *proto.ThreadView) string {
	var top *proto.AgentView
	for i := range e.state.Agents {
		a := &e.state.Agents[i]
		if a.ThreadID != th.ID || a.Lifecycle == model.LifecycleGone || a.Context <= 0 {
			continue
		}
		if top == nil || a.Context > top.Context {
			top = a
		}
	}
	if top == nil {
		return ""
	}
	return modelName(top.Model) + " · " + tokens(top.Context)
}

// modelName is a model id said short: claude-opus-5-5 is "opus 5.5", and
// a dated id drops its date.
func modelName(id string) string {
	parts := strings.Split(strings.TrimPrefix(id, "claude-"), "-")
	if n := len(parts); n > 1 && len(parts[n-1]) == 8 {
		if _, err := strconv.Atoi(parts[n-1]); err == nil {
			parts = parts[:n-1]
		}
	}
	if len(parts) < 2 {
		return strings.Join(parts, "-")
	}
	return parts[0] + " " + strings.Join(parts[1:], ".")
}

// tokens is a token count in thousands, or millions from a million up.
func tokens(n int) string {
	if n >= 1_000_000 {
		return strconv.FormatFloat(float64(n)/1e6, 'f', 1, 64) + "M"
	}
	return strconv.Itoa((n+500)/1000) + "k"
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

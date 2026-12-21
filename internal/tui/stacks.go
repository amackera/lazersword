package tui

// The list grouped by workspace: an optional view over the list by state
// (W switches, and the choice outlives the TUI). Each workspace is a stack
// under a heading that names it and counts its threads by state; inside a
// stack the cards keep the list's order, what needs you first, then what
// works, then what sits idle, and the stacks are ordered the same way, by
// the most pressing card in each. Space folds the selected thread's stack
// to the cards that need you; a click on its heading does the same. A
// folded stack's heading takes the cursor, and space or Enter there opens
// it. J and K jump from stack to stack. Settled
// threads stay in one group at the bottom, as in the list by state.

import (
	"fmt"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/amackera/lazersword/internal/model"
)

// stackID is one workspace on one host.
type stackID struct {
	env  *env
	id   string
	name string
}

func (s stackID) key() string {
	host := ""
	if s.env != nil {
		host = s.env.Name
	}
	return host + "/" + s.id
}

// stackHead is a stack's heading: its workspace, how many of its cards are
// in each group, and whether it is folded. Never selected.
type stackHead struct {
	id     stackID
	needs  int
	work   int
	idle   int
	folded bool
	many   bool // several hosts: the heading names its host
}

var groupRank = map[string]int{groupNeeds: 0, groupWorking: 1, groupIdle: 2}

// stackFolded says whether a workspace's stack shows only what needs you.
func (m *Model) stackFolded(key string) bool { return m.opened["fold:stack:"+key] }

// stackRows lays the open threads out as stacks, one per workspace.
func (m *Model) stackRows(us []unit, q string, many bool) []row {
	type stack struct {
		head  stackHead
		rank  int
		units []unit
	}
	byKey := map[string]*stack{}
	var stacks []*stack
	for _, u := range us {
		k := u.stack.key()
		s := byKey[k]
		if s == nil {
			s = &stack{head: stackHead{id: u.stack, many: many}, rank: len(groupRank)}
			byKey[k] = s
			stacks = append(stacks, s)
		}
		s.units = append(s.units, u)
		s.rank = min(s.rank, groupRank[u.group])
		switch u.group {
		case groupNeeds:
			s.head.needs++
		case groupWorking:
			s.head.work++
		default:
			s.head.idle++
		}
	}
	sort.SliceStable(stacks, func(i, j int) bool {
		a, b := stacks[i], stacks[j]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		if a.head.id.name != b.head.id.name {
			return a.head.id.name < b.head.id.name
		}
		return a.head.id.key() < b.head.id.key()
	})
	var rows []row
	for _, s := range stacks {
		sort.SliceStable(s.units, func(i, j int) bool {
			a, b := s.units[i], s.units[j]
			if a.group != b.group {
				return groupRank[a.group] < groupRank[b.group]
			}
			return a.at.Before(b.at)
		})
		// A filter shows every match, folded or not.
		s.head.folded = m.stackFolded(s.head.id.key()) && q == ""
		if len(rows) > 0 {
			rows = append(rows, row{spacer: true})
		}
		head := s.head
		rows = append(rows, row{env: s.head.id.env, head: &head})
		for _, u := range s.units {
			if head.folded && u.group != groupNeeds {
				continue
			}
			rows = append(rows, u.rows...)
		}
	}
	return rows
}

// toggleGroup switches the list between by state and by workspace, and
// remembers the choice.
func (m *Model) toggleGroup() tea.Cmd {
	m.byWorkspace = !m.byWorkspace
	p := readPrefs(m.prefsPath)
	p.ByWorkspace = m.byWorkspace
	writePrefs(m.prefsPath, p)
	m.rebuild()
	say := "grouped by state"
	if m.byWorkspace {
		say = "grouped by workspace"
	}
	return func() tea.Msg { return flashMsg(say) }
}

// toggleStack folds the selected thread's stack to what needs you, or opens
// it. With the cursor on a card the fold hides, the cursor moves to the
// first card left in the stack, else to its heading.
func (m *Model) toggleStack() tea.Cmd {
	key := m.selectedStack()
	if key == "" {
		return nil
	}
	return m.foldStack(key)
}

func (m *Model) foldStack(key string) tea.Cmd {
	if m.opened == nil {
		m.opened = map[string]bool{}
	}
	k := "fold:stack:" + key
	m.opened[k] = !m.opened[k]
	m.rebuild()
	if m.cursor >= 0 && m.cursor < len(m.rows) && m.stackOf(m.cursor) == key && m.rows[m.cursor].selectable() {
		return nil
	}
	for i, r := range m.rows {
		if r.head != nil && r.head.id.key() == key {
			// The first card left in the stack, else its heading, folded.
			m.cursor = i
			for j := i + 1; j < len(m.rows) && m.rows[j].head == nil; j++ {
				if m.rows[j].selectable() {
					m.cursor = j
					break
				}
			}
			m.snap(1)
			m.afterMove()
			break
		}
	}
	return nil
}

// selectedStack is the key of the stack the cursor is in, or "".
func (m *Model) selectedStack() string {
	if !m.byWorkspace || m.cursor < 0 || m.cursor >= len(m.rows) {
		return ""
	}
	return m.stackOf(m.cursor)
}

// stackOf is the key of the stack row i is in: the nearest heading above it.
func (m *Model) stackOf(i int) string {
	for ; i >= 0; i-- {
		if r := m.rows[i]; r.head != nil {
			return r.head.id.key()
		}
		if m.rows[i].group != "" {
			return "" // the settled group is no stack
		}
	}
	return ""
}

// needsStacks enables the stack jumps: the list must be grouped by workspace.
func needsStacks(m *Model) (bool, string) {
	if !m.byWorkspace {
		return false, "the list is not grouped by workspace (view.group)"
	}
	return true, ""
}

// jumpStack moves the cursor to the first thread of the next stack (dir 1)
// or of the previous one (-1), or to its heading when it is folded. From
// inside a stack, -1 first goes back to the top of the stack it is in.
func (m *Model) jumpStack(dir int) {
	m.inPanel = false
	var heads []int
	cur := -1
	for i, r := range m.rows {
		if r.head == nil {
			continue
		}
		if i <= m.cursor {
			cur = len(heads)
		}
		heads = append(heads, i)
	}
	if len(heads) == 0 {
		return
	}
	first := func(h int) int {
		for i := h; i < len(m.rows) && (i == h || m.rows[i].head == nil); i++ {
			if m.rows[i].selectable() {
				return i
			}
		}
		return -1
	}
	target := -1
	switch {
	case dir > 0:
		for n := cur + 1; n < len(heads) && target < 0; n++ {
			target = first(heads[n])
		}
	case cur >= 0 && first(heads[cur]) >= 0 && first(heads[cur]) < m.cursor:
		target = first(heads[cur])
	default:
		for n := cur - 1; n >= 0 && target < 0; n-- {
			target = first(heads[n])
		}
	}
	if target >= 0 {
		m.cursor = target
		m.afterMove()
	}
}

// renderStackHead is a stack's heading, w wide from the list's left edge:
// its workspace's name, with › when folded, a rule, and at the right how
// many of its cards need you, work, and idle.
func (m *Model) renderStackHead(r row, w int) string {
	h := r.head
	name := h.id.name
	if h.many && h.id.env != nil {
		name += " · " + h.id.env.Name
	}
	if h.folded {
		name += " ›"
	}
	var counts []string
	if h.needs > 0 {
		counts = append(counts, attnSt.Render(fmt.Sprintf("%s%d", glyphs[model.ActivityWaiting], h.needs)))
	}
	if h.work > 0 {
		counts = append(counts, colors[model.ActivityWorking].Render(fmt.Sprintf("%s%d", glyphs[model.ActivityWorking], h.work)))
	}
	if h.idle > 0 {
		counts = append(counts, dim.Render(fmt.Sprintf("%s%d", glyphs[model.ActivityIdle], h.idle)))
	}
	right := " " + strings.Join(counts, " ") + " "
	if len(counts) == 0 {
		right = " "
	}
	room := max(0, w-ansi.StringWidth(right)-3)
	left := bold.Render(ansi.Truncate(name, room, "…")) + " "
	rule := max(1, w-ansi.StringWidth(left)-ansi.StringWidth(right))
	line := left + dim.Render(strings.Repeat("─", rule)) + right
	if m.headSelected(r) {
		return onLift(line)
	}
	return line
}

// renderMiniHead is a stack's heading in the strip, w wide from the
// list's left edge: its name's start, with › when folded, and a rule.
func (m *Model) renderMiniHead(r row, w int) string {
	name := ansi.Truncate(r.head.id.name, max(0, w-1), "")
	if r.head.folded {
		name = ansi.Truncate(r.head.id.name, max(0, w-2), "") + "›"
	}
	rule := max(0, w-ansi.StringWidth(name))
	line := bold.Render(name) + dim.Render(strings.Repeat("─", rule))
	if m.headSelected(r) {
		return onLift(line)
	}
	return line
}

// headSelected says whether the cursor is on this stack's heading.
func (m *Model) headSelected(r row) bool {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return false
	}
	c := m.rows[m.cursor]
	return c.head != nil && c.head.id.key() == r.head.id.key()
}

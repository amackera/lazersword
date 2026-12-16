package tui

// The new-thread form: t opens one popup with the prompt on top and, under
// it, every choice the thread starts with, each filled in already: the
// workspace (the selected thread's), on main its projects, the model, the
// thinking level, and plan mode. Enter starts it from anywhere in the form;
// tab moves to the choices and ←/→ change one. Where no popup can open, t
// asks the same things one step at a time in lzr's pane (launcher.go).

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const popupThread = "thread"

// The keys of the form's answers, besides stepMessage, stepProjects and stepModel.
const (
	stepWorkspace = "workspace"
	stepEffort    = "effort"
	stepPlan      = "plan"
)

// formField is one line under the form's prompt: a choice to cycle through,
// or with Text a line to type. A field with By depends on the answer to the
// field of that key: a choice offers ByChoice of it, a text field shows only
// for the values ByText has, opening with that text and ByHint's hint. A
// choice with nothing to offer is not shown.
type formField struct {
	Key      string
	Label    string
	Text     bool                   `json:",omitempty"`
	Choices  []popupItem            `json:",omitempty"`
	Value    string                 `json:",omitempty"` // the choice it opens on, when offered; else the first
	By       string                 `json:",omitempty"`
	ByChoice map[string][]popupItem `json:",omitempty"`
	ByText   map[string]string      `json:",omitempty"`
	ByHint   map[string]string      `json:",omitempty"`
}

// threadForm is the form's state inside the popup.
type threadForm struct {
	focus   int               // -1 the prompt, else an index into the fields
	answers map[string]string // the choices made and the text typed
	typed   map[string]bool   // text fields typed into, which keep their text when By changes
	line    textinput.Model   // the focused text field
	missing bool              // enter with no prompt: say so
}

func (f formField) choicesFor(answers map[string]string) []popupItem {
	if f.By != "" {
		return f.ByChoice[answers[f.By]]
	}
	return f.Choices
}

// startThreadForm readies the popup on its prompt, with what was typed
// before it opened.
func (p *modal) startThreadForm(ahead string) {
	p.tf = &threadForm{focus: -1, answers: map[string]string{}, typed: map[string]bool{}}
	p.area = newPromptArea()
	p.area.Placeholder = "what should the agent work on?"
	p.area.SetValue(ahead)
	p.area.CursorEnd()
	p.area.Focus()
	p.tf.line = textinput.New()
	p.tf.line.Prompt = ""
	p.tf.line.SetStyles(inputStyles())
	p.tf.line.SetVirtualCursor(false)
	p.settleForm()
}

// settleForm makes every shown field's answer one it offers, the field's
// own default where the last answer no longer is, after any change.
func (p *modal) settleForm() {
	tf := p.tf
	for _, f := range p.req.Fields {
		if f.Text {
			if !tf.typed[f.Key] {
				tf.answers[f.Key] = f.ByText[tf.answers[f.By]]
			}
			continue
		}
		c := f.choicesFor(tf.answers)
		if len(c) == 0 {
			delete(tf.answers, f.Key)
			continue
		}
		if a, ok := tf.answers[f.Key]; ok && has(c, a) {
			continue
		}
		if has(c, f.Value) {
			tf.answers[f.Key] = f.Value
		} else {
			tf.answers[f.Key] = c[0].ID
		}
	}
}

func has(items []popupItem, id string) bool {
	for _, it := range items {
		if it.ID == id {
			return true
		}
	}
	return false
}

// shownFields are the indexes of the fields the form shows now.
func (p *modal) shownFields() []int {
	var out []int
	for i, f := range p.req.Fields {
		if f.Text {
			if _, ok := f.ByText[p.tf.answers[f.By]]; f.By == "" || ok {
				out = append(out, i)
			}
		} else if len(f.choicesFor(p.tf.answers)) > 0 {
			out = append(out, i)
		}
	}
	return out
}

// moveFocus goes dir fields along, the prompt counted before the first.
func (p *modal) moveFocus(dir int) {
	tf := p.tf
	order := append([]int{-1}, p.shownFields()...)
	at := 0
	for i, f := range order {
		if f == tf.focus {
			at = i
		}
	}
	tf.focus = order[(at+dir+len(order))%len(order)]
	p.focusForm()
}

// focusField jumps to the field of key, if it is shown.
func (p *modal) focusField(key string) bool {
	for _, i := range p.shownFields() {
		if p.req.Fields[i].Key == key {
			p.tf.focus = i
			p.focusForm()
			return true
		}
	}
	return false
}

func (p *modal) focusForm() {
	tf := p.tf
	p.area.Blur()
	tf.line.Blur()
	if tf.focus < 0 {
		p.area.Focus()
		return
	}
	if f := p.req.Fields[tf.focus]; f.Text {
		tf.line.Placeholder = f.ByHint[tf.answers[f.By]]
		tf.line.SetValue(tf.answers[f.Key])
		tf.line.CursorEnd()
		tf.line.Focus()
	}
}

// cycle moves a choice field's answer dir along its choices.
func (p *modal) cycle(i, dir int) {
	tf := p.tf
	f := p.req.Fields[i]
	c := f.choicesFor(tf.answers)
	if len(c) == 0 {
		return
	}
	at := 0
	for j, it := range c {
		if it.ID == tf.answers[f.Key] {
			at = j
		}
	}
	tf.answers[f.Key] = c[(at+dir+len(c))%len(c)].ID
	p.settleForm()
}

// cycleKey cycles the field of key from anywhere in the form, the way
// alt+w, alt+m, alt+e and alt+p do.
func (p *modal) cycleKey(key string) {
	for _, i := range p.shownFields() {
		if p.req.Fields[i].Key == key {
			p.cycle(i, 1)
		}
	}
}

func (p *modal) threadFormKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	tf := p.tf
	switch msg.String() {
	case "ctrl+c":
		return p.finish(popupResult{})
	case "esc":
		if tf.focus >= 0 {
			tf.focus = -1
			p.focusForm()
			return p, nil
		}
		return p.finish(popupResult{})
	case "enter":
		text := strings.TrimSpace(strings.ReplaceAll(p.area.Value(), "\n", " "))
		if text == "" {
			tf.missing, tf.focus = true, -1
			p.focusForm()
			return p, nil
		}
		answers := map[string]string{stepMessage: text}
		for _, i := range p.shownFields() {
			answers[p.req.Fields[i].Key] = strings.TrimSpace(tf.answers[p.req.Fields[i].Key])
		}
		return p.finish(popupResult{Answers: answers, Submit: true})
	case "tab":
		p.moveFocus(1)
		return p, nil
	case "shift+tab":
		p.moveFocus(-1)
		return p, nil
	case "alt+w":
		p.cycleKey(stepWorkspace)
		return p, nil
	case "alt+m":
		p.cycleKey(stepModel)
		return p, nil
	case "alt+e":
		p.cycleKey(stepEffort)
		return p, nil
	case "alt+p":
		p.cycleKey(stepPlan)
		return p, nil
	}
	if tf.focus < 0 {
		tf.missing = false
		var cmd tea.Cmd
		p.area, cmd = p.area.Update(msg)
		return p, cmd
	}
	f := p.req.Fields[tf.focus]
	switch msg.String() {
	case "down":
		p.moveFocus(1)
		return p, nil
	case "up":
		p.moveFocus(-1)
		return p, nil
	}
	if f.Text {
		var cmd tea.Cmd
		tf.line, cmd = tf.line.Update(msg)
		tf.answers[f.Key], tf.typed[f.Key] = tf.line.Value(), true
		return p, cmd
	}
	switch msg.String() {
	case "right", "l", "space", " ":
		p.cycle(tf.focus, 1)
	case "left", "h":
		p.cycle(tf.focus, -1)
	}
	return p, nil
}

// threadFormPaste puts pasted text in the prompt or the text field focused.
func (p *modal) threadFormPaste(msg tea.PasteMsg) (tea.Model, tea.Cmd) {
	tf := p.tf
	var cmd tea.Cmd
	if tf.focus >= 0 && p.req.Fields[tf.focus].Text {
		f := p.req.Fields[tf.focus]
		tf.line, cmd = tf.line.Update(msg)
		tf.answers[f.Key], tf.typed[f.Key] = tf.line.Value(), true
		return p, cmd
	}
	if tf.focus >= 0 {
		return p, nil
	}
	p.area, cmd = p.area.Update(msg)
	return p, cmd
}

// sizeThreadForm gives the prompt every row the title, the fields, a gap
// and the footer leave.
func (p *modal) sizeThreadForm() {
	if p.width == 0 {
		return
	}
	p.area.SetWidth(p.width)
	p.area.SetHeight(max(1, p.height-3-len(p.shownFields())))
	p.tf.line.SetWidth(max(10, p.width-formLabelW-4))
}

const formLabelW = 10

// threadFormView: the title with the name the prompt gives, the prompt,
// the fields, and what the keys do.
func (p *modal) threadFormView(v tea.View) tea.View {
	tf := p.tf
	p.sizeThreadForm()
	head := p.req.Prompt
	if name := deriveName(p.area.Value()); strings.TrimSpace(p.area.Value()) != "" {
		head += " · " + name
	}
	out := []string{dim.Render(ansi.Truncate(head, p.width, "…"))}
	var cur *tea.Cursor
	out = append(out, strings.Split(p.area.View(), "\n")...)
	if c := p.area.Cursor(); c != nil && tf.focus < 0 {
		c.Y++
		cur = c
	}
	out = append(out, "")
	for _, i := range p.shownFields() {
		f := p.req.Fields[i]
		label := " " + f.Label + strings.Repeat(" ", max(1, formLabelW-ansi.StringWidth(f.Label)))
		if f.Text {
			if i == tf.focus {
				if c := tf.line.Cursor(); c != nil {
					c.Y = len(out)
					c.X += ansi.StringWidth(label) + 2
					cur = c
				}
				out = append(out, label+"  "+tf.line.View())
				continue
			}
			val := tf.answers[f.Key]
			if val == "" {
				val = dim.Render(f.ByHint[tf.answers[f.By]])
			}
			out = append(out, ansi.Truncate(label+"  "+val, p.width, "…"))
			continue
		}
		title := ""
		for _, it := range f.choicesFor(tf.answers) {
			if it.ID == tf.answers[f.Key] {
				title = it.Title
			}
		}
		if i == tf.focus {
			plain := ansi.Truncate(label+"‹ "+title+" ›", p.width, "…")
			out = append(out, selRow(plain+strings.Repeat(" ", max(0, p.width-ansi.StringWidth(plain)))))
		} else {
			out = append(out, ansi.Truncate(label+"  "+title, p.width, "…"))
		}
	}
	foot := "enter starts it · tab choices · esc cancel"
	switch {
	case tf.missing:
		foot = "a prompt is needed · esc cancel"
	case tf.focus >= 0 && p.req.Fields[tf.focus].Text:
		foot = "enter starts it · tab next · esc back to the prompt"
	case tf.focus >= 0:
		foot = "enter starts it · ←/→ change · tab next · esc back to the prompt"
	}
	for len(out) < p.height-1 {
		out = append(out, "")
	}
	out = out[:max(1, min(len(out), p.height-1))]
	out = append(out, dim.Render(ansi.Truncate(foot, p.width, "…")))
	v.SetContent(strings.Join(out, "\n"))
	v.Cursor = cur
	return v
}

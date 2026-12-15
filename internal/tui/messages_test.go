package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// An error takes no room: the list keeps its lines, and the footer says
// only a red ! and how many; ! opens them and reads them.
func TestErrorIsACountInTheFooter(t *testing.T) {
	m := mixedModel()
	m.width = 48
	before := view(m)
	text := strings.TrimSpace(strings.Repeat("the supervisor said no ", 8))
	m.Update(errMsg{errors.New(text)})
	m.Update(errMsg{errors.New("and again")})
	lines := view(m)
	if len(lines) != m.height {
		t.Fatalf("the screen is %d lines, the pane %d", len(lines), m.height)
	}
	if strings.Contains(strings.Join(lines, "\n"), "supervisor") {
		t.Fatalf("the error is on screen: %q", lines)
	}
	for i := range lines[:len(lines)-1] {
		if lines[i] != before[i] {
			t.Fatalf("line %d moved: %q, was %q", i, lines[i], before[i])
		}
	}
	foot := ansi.Strip(lines[len(lines)-1])
	if !strings.Contains(foot, "! 2 errors") {
		t.Fatalf("footer %q", foot)
	}
	press(m, "!")
	if m.mode != modeHelp || !strings.Contains(strings.Join(view(m), "\n"), "and again") || m.unread != 0 {
		t.Fatalf("! opens the messages: mode %v, unread %d", m.mode, m.unread)
	}
	press(m, "esc")
	if strings.Contains(ansi.Strip(view(m)[m.height-1]), "!") {
		t.Fatal("read errors leave the footer")
	}
}

// A key that does not apply says why in the block, by the title's first clause.
func TestRefusalIsAnError(t *testing.T) {
	m := mixedModel()
	m.selectID("a3")
	m.flash = ""
	press(m, "s")
	if m.flash != "" || !strings.HasPrefix(m.lastError(), "The thread's shell") || !strings.HasSuffix(m.lastError(), ": no thread selected") {
		t.Fatalf("flash %q, error %q", m.flash, m.lastError())
	}
	if strings.Contains(m.lastError(), "ports and database") {
		t.Fatalf("the title's whole sentence: %q", m.lastError())
	}
}

// view.messages keeps the last twenty errors and flashes, newest first, with
// their times, and opens as help does.
func TestMessagesKeepTwenty(t *testing.T) {
	m := mixedModel()
	m.messages = nil
	for i := 0; i < 15; i++ {
		m.Update(flashMsg(fmt.Sprintf("flash %d", i)))
		m.Update(errMsg{fmt.Errorf("oops %d", i)})
	}
	if len(m.messages) != messagesKept {
		t.Fatalf("kept %d", len(m.messages))
	}
	lines := m.messageLines(80)
	body := lines[2:]
	if len(body) != 20 {
		t.Fatalf("%d lines: %q", len(body), body)
	}
	plain := ansi.Strip(body[0])
	if !strings.HasSuffix(plain, "oops 14") || !strings.Contains(plain, time.Now().Format("15:04")) {
		t.Fatalf("newest first, with its time: %q", plain)
	}
	if last := ansi.Strip(body[19]); !strings.HasSuffix(last, "flash 5") {
		t.Fatalf("the twentieth back: %q", last)
	}
	run(m, actionNamed(m, "view.messages").Run(m))
	if m.mode != modeHelp || !strings.Contains(strings.Join(view(m), "\n"), "oops 14") {
		t.Fatalf(":messages: mode %v", m.mode)
	}
	press(m, "esc")
	if m.mode != modeNav {
		t.Fatalf("esc closes it: %v", m.mode)
	}
	press(m, "?")
	if !strings.Contains(strings.Join(view(m), "\n"), "keys") {
		t.Fatal("help is still help")
	}
}

func footerLine(m *Model) string {
	lines := view(m)
	return strings.TrimRight(lines[len(lines)-1], " ")
}

// The footer names no keys, whatever row is selected.
func TestFooterNamesNoKeys(t *testing.T) {
	m := mixedModel()
	m.width = 48
	m.setFocus(focusList)
	m.flash = ""
	for i := range m.rows {
		m.moveTo(i)
		if got := footerLine(m); got != "" {
			t.Fatalf("row %d: footer %q", i, got)
		}
	}
}

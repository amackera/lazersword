package tmux

import (
	"context"
	"os"
	"strings"
	"testing"
)

// C-d is kept from Claude Code and Codex, whatever name the process shows,
// and goes through to everything else.
func TestCtrlDKeptFromAgents(t *testing.T) {
	s := liveServer(t)
	ctx := context.Background()
	if _, err := s.run(ctx, "new-session", "-d", "-s", "t", "cat"); err != nil {
		t.Fatal(err)
	}
	if err := s.StyleServer(ctx, "", ""); err != nil {
		t.Fatal(err)
	}
	keys, err := s.run(ctx, "list-keys", "-T", "root", "C-d")
	if err != nil || !strings.Contains(keys, "pane_current_command") {
		t.Fatalf("C-d binding = %q, %v", keys, err)
	}
	probe := strings.ReplaceAll(AgentPaneFormat, "#{pane_current_command}", "#{@probe}")
	for command, agent := range map[string]bool{
		"claude": true, "'claude'": true, "2.1.339": true, "codex": true,
		"zsh": false, "bash": false, "nvim": false, "python3": false, "ssh": false, "claude-helper": false,
	} {
		if _, err := s.run(ctx, "set-option", "-g", "@probe", command); err != nil {
			t.Fatal(err)
		}
		got, err := s.run(ctx, "display-message", "-p", probe)
		if err != nil {
			t.Fatal(err)
		}
		if want := map[bool]string{true: "1", false: "0"}[agent]; strings.TrimSpace(got) != want {
			t.Errorf("%q: format gave %q, want %s", command, got, want)
		}
	}
}

// The box's tmux.conf swallows C-d in the same panes lzr's server does.
func TestBoxTmuxConfCtrlD(t *testing.T) {
	conf, err := os.ReadFile("../../box/tmux.conf")
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.ReplaceAll(AgentPaneFormat, "$", `\$`); !strings.Contains(string(conf), `bind-key -n C-d if-shell -F "`+want+`"`) {
		t.Errorf("box/tmux.conf has no C-d binding over %s", want)
	}
}

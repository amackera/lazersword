package supervisor

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amackera/lazersword/internal/config"
	"github.com/amackera/lazersword/internal/model"
)

func TestAccountForPicksTheWorkspaceThenTheDefault(t *testing.T) {
	cfg := config.Default()
	cfg.Accounts = map[string]config.Account{"work": {Dir: "/acct/work"}, "personal": {Dir: "/acct/personal"}}
	s := &Service{cfg: cfg}
	claude, codex, shell := cfg.Profiles["claude"], cfg.Profiles["codex"], cfg.Profiles["shell"]

	ws := &model.Workspace{Name: "site", Kind: "host", Account: "personal"}
	if name, home, dir, perr := s.accountFor(ws, claude); perr != nil || name != "personal" || home.Env != "CLAUDE_CONFIG_DIR" || dir != "/acct/personal/claude" {
		t.Fatalf("workspace account: %q %+v %q %v", name, home, dir, perr)
	}
	if _, home, dir, _ := s.accountFor(ws, codex); home.Env != "CODEX_HOME" || dir != "/acct/personal/codex" {
		t.Fatalf("codex: %+v %q", home, dir)
	}
	if name, _, _, _ := s.accountFor(ws, shell); name != "" {
		t.Fatalf("a shell signs in as nothing: %q", name)
	}

	plain := &model.Workspace{Name: "main", Kind: "host"}
	if name, _, _, _ := s.accountFor(plain, claude); name != "" {
		t.Fatalf("no account named: %q", name)
	}
	s.cfg.Defaults.Account = "work"
	if name, _, dir, _ := s.accountFor(plain, claude); name != "work" || dir != "/acct/work/claude" {
		t.Fatalf("default account: %q %q", name, dir)
	}
	if name, _, _, _ := s.accountFor(&model.Workspace{Kind: "managed", Account: "work"}, claude); name != "" {
		t.Fatalf("a managed workspace keeps its container's login: %q", name)
	}
	_, _, _, perr := s.accountFor(&model.Workspace{Name: "x", Kind: "host", Account: "charity"}, claude)
	if perr == nil || !strings.Contains(perr.Message, "[accounts.charity]") {
		t.Fatalf("unknown account: %v", perr)
	}
}

func TestPrepareAccountHomeLinksTheSharedPartsAndAddsTheHook(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	usual := filepath.Join(home, ".claude")
	if err := os.MkdirAll(filepath.Join(usual, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	settings := `{"theme":"dark","hooks":{}}`
	for name, body := range map[string]string{"settings.json": settings, ".credentials.json": "secret", "remote-settings.json": "{}"} {
		if err := os.WriteFile(filepath.Join(usual, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(home, "acct", "claude")
	ah := config.AgentHomes["claude"]
	if err := prepareAccountHome(home, ah, dir); err != nil {
		t.Fatal(err)
	}
	for _, entry := range []string{"settings.json", "skills", "projects"} {
		if target, err := os.Readlink(filepath.Join(dir, entry)); err != nil || target != filepath.Join(usual, entry) {
			t.Fatalf("%s: %q %v", entry, target, err)
		}
	}
	for _, own := range []string{".credentials.json", "remote-settings.json", "CLAUDE.md"} {
		if _, err := os.Lstat(filepath.Join(dir, own)); !os.IsNotExist(err) {
			t.Fatalf("%s should be the account's own, or absent: %v", own, err)
		}
	}
	// The hook went into the shared settings, through the link.
	var got map[string]any
	b, _ := os.ReadFile(filepath.Join(usual, "settings.json"))
	if err := json.Unmarshal(b, &got); err != nil || got["theme"] != "dark" || !strings.Contains(string(b), "lazersword-notify") {
		t.Fatalf("settings: %s %v", b, err)
	}
	// A real file the account keeps is left alone, and gets the hook too.
	own := filepath.Join(dir, "settings.json")
	if err := os.Remove(own); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(own, []byte(`{"model":"opus"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := prepareAccountHome(home, ah, dir); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(own); fi.Mode()&os.ModeSymlink != 0 {
		t.Fatal("a file of the account's own was replaced by a link")
	}
	if b, _ := os.ReadFile(own); !strings.Contains(string(b), `"model"`) || !strings.Contains(string(b), "lazersword-notify") {
		t.Fatalf("own settings: %s", b)
	}
}

func TestClaudeConfigPathForFollowsTheAccount(t *testing.T) {
	if got := claudeConfigPathFor("/h", map[string]string{"CLAUDE_CONFIG_DIR": "/a/claude"}); got != "/a/claude/.claude.json" {
		t.Fatal(got)
	}
	if got := codexHomeFor("/h", map[string]string{"CODEX_HOME": "/a/codex"}); got != "/a/codex" {
		t.Fatal(got)
	}
}

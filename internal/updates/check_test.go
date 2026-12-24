package updates

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func feed(t *testing.T, url, body string) *Checker {
	t.Helper()
	return &Checker{client: &http.Client{Transport: transport(func(req *http.Request) (*http.Response, error) {
		if req.Method != "GET" || req.URL.String() != url {
			t.Fatalf("unexpected release check: %v %s", req.Method, req.URL)
		}
		code := http.StatusOK
		if body == "" {
			code = http.StatusServiceUnavailable
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
}

// Use only stand-ins for the agents. No real executables, installers, settings
// or network services are needed to run the checks.
func install(t *testing.T, profile, target, version, help string) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("DISABLE_AUTOUPDATER", "")
	t.Setenv("DISABLE_UPDATES", "")
	bin := filepath.Join(home, "bin")
	t.Setenv("PATH", bin)
	if err := os.Mkdir(bin, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, target)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
[ "$PWD" -ef "$HOME" ] || exit 1
case "$1" in
  --version) echo '` + version + `' ;;
  --help) echo '` + help + `' ;;
  *) exit 2 ;;
esac
`
	if err := os.WriteFile(path, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, filepath.Join(bin, profile)); err != nil {
		t.Fatal(err)
	}
	return home
}

func TestCodexCheck(t *testing.T) {
	install(t, "codex", "shims/codex", "codex-cli 0.99.9", "  update    Update Codex")
	for _, tc := range []struct {
		version  string
		outdated bool
	}{
		{"0.100.0", true}, {"1.0.0", true}, {"0.99.10", true}, {"0.99.9", false}, {"0.98.99", false},
	} {
		c := feed(t, codexLatest, `{"version":"`+tc.version+`"}`)
		r := c.Check(t.Context(), "codex", "codex")
		if r.Method != "codex update" || !r.CanUpdate() || r.Installed != "0.99.9" || r.Available != tc.version || r.Outdated != tc.outdated {
			t.Errorf("%s: %+v", tc.version, r)
		}
	}
}

func TestCheckUnknownRelease(t *testing.T) {
	install(t, "codex", "shims/codex", "codex-cli 0.99.9", "  resume    Resume a session")
	for _, body := range []string{"", "invalid", `{"version":"1.0.0-beta"}`, `{"version":"9.0.0\u001b"}`} {
		r := feed(t, codexLatest, body).Check(t.Context(), "codex", "codex")
		if r.Installed != "0.99.9" || r.Available != "" || r.Outdated || r.CanUpdate() || !strings.Contains(r.Detail, "failed") {
			t.Errorf("%q: %+v", body, r)
		}
	}
}

func TestSkipDevelopmentVersions(t *testing.T) {
	for _, v := range []string{"0.0.0", "1.0.0-alpha.2", "1.0.0+custom"} {
		t.Run(v, func(t *testing.T) {
			install(t, "codex", "shims/codex", "codex-cli "+v, "  update    Update Codex")
			r := feed(t, "", "").Check(t.Context(), "codex", "codex")
			if r.Outdated || r.CanUpdate() || r.Detail == "" {
				t.Fatalf("%+v", r)
			}
		})
	}
}

func TestClaudeNative(t *testing.T) {
	for _, tc := range []struct {
		name, settings, channel, method string
		outdated                        bool
	}{
		{"default", "", "latest", "automatic", true},
		{"stable", `{"autoUpdatesChannel":"stable"}`, "stable", "automatic", true},
		{"manual", `{"env":{"DISABLE_AUTOUPDATER":"1"}}`, "latest", "claude update", true},
		{"disabled", `{"env":{"DISABLE_UPDATES":"1"}}`, "", "unmanaged", false},
		{"minimum", `{"minimumVersion":"2.2.0"}`, "latest", "automatic", false},
		{"bad settings", `{"autoUpdatesChannel":"other"}`, "", "unmanaged", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := install(t, "claude", ".local/share/claude/versions/2.1.9", "2.1.9 (Claude Code)", "")
			if tc.settings != "" {
				t.Setenv("CLAUDE_CONFIG_DIR", home)
				if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(tc.settings), 0600); err != nil {
					t.Fatal(err)
				}
			}
			r := feed(t, claudeReleases+tc.channel, "2.1.10\n").Check(t.Context(), "claude", "claude")
			if r.Method != tc.method || r.Installed != "2.1.9" || r.Outdated != tc.outdated || r.CanUpdate() != (tc.method != "unmanaged") {
				t.Fatalf("%+v", r)
			}
		})
	}
}

func TestPackageManagers(t *testing.T) {
	for _, tc := range []struct{ name, profile, path, url, hint string }{
		{"brew", "claude", "Caskroom/claude-code/2.1.0/claude", casks + "claude-code.json", "brew upgrade claude-code"},
		{"npm", "claude", "node_modules/@anthropic-ai/claude-code/cli.js", "https://registry.npmjs.org/@anthropic-ai/claude-code/latest", "Node package manager"},
		{"other", "claude", "usr/bin/claude", "", "original installer"},
		{"old codex", "codex", "Caskroom/codex/2.1.0/codex", casks + "codex.json", "original installer"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			install(t, tc.profile, tc.path, "2.1.0", "")
			r := feed(t, tc.url, `{"version":"2.1.1"}`).Check(t.Context(), tc.profile, tc.profile)
			if r.CanUpdate() || r.Outdated != (tc.url != "") || !strings.Contains(r.Detail, tc.hint) {
				t.Fatalf("%+v", r)
			}
		})
	}
}

func TestSkipUnsupportedAndMissing(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	c := feed(t, "", "")
	for _, cmd := range []string{"codex", "sh -c codex", "./codex", "claude"} {
		r := c.Check(t.Context(), "codex", cmd)
		if r.Installed != "" || r.Detail == "" || r.CanUpdate() || r.Outdated {
			t.Errorf("%s: %+v", cmd, r)
		}
	}
}

func TestCancelCheck(t *testing.T) {
	install(t, "codex", "shims/codex", "codex-cli 0.99.9", "  update    Update Codex")
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	r := feed(t, "", "").Check(ctx, "codex", "codex")
	if r.Installed != "" || r.Outdated || r.CanUpdate() {
		t.Fatalf("%+v", r)
	}
}

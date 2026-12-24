package transcript

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPiMessages(t *testing.T) {
	const data = `{"type":"session","version":3,"id":"sid","cwd":"/project"}
{"type":"model_change","id":"m1","modelId":"model-a"}
{"type":"message","id":"u1","timestamp":"2026-12-01T01:02:03.123Z","message":{"role":"user","content":[{"type":"image","data":"skip"},{"type":"text","text":"Open a PR"}]}}
{"type":"message","id":"a2","message":{"role":"assistant","model":"model-a","usage":{"input":300,"output":25,"cacheRead":10,"cacheWrite":20},"content":[{"type":"thinking","thinking":"private"},{"type":"text","text":"Opening."},{"type":"toolCall","name":"write","arguments":{"content":"private","path":"changes.md"},"id":"t1"},{"type":"toolCall","name":"bash","arguments":{"command":"gh pr create"},"id":"t2"}]}}
{"type":"message","id":"r3","message":{"role":"toolResult","toolCallId":"t2","content":[{"type":"text","text":"created\nhttps://github.com/org/repo/pull/42\nthird"}]}}
{"type":"message","id":"x4","message":{"role":"custom","content":"hidden"}}
`
	entries, next := Parse([]byte(data+`{"type":"message"`), 15)
	if next != 15+int64(len(data)) || roles(entries) != "user assistant tool tool result" {
		t.Fatalf("offset %d, entries %+v", next, entries)
	}
	if entries[0].At.IsZero() || entries[0].Text != "Open a PR" || entries[1].Text != "Opening." ||
		entries[2].ID != "a2#1" || entries[2].Arg != "changes.md" || entries[3].Call != "t2" ||
		entries[3].Arg != "gh pr create" || entries[4].Text != "created https://github.com/org/repo/pull/42" {
		t.Fatalf("Pi messages: %+v", entries)
	}
	if urls := Opened(entries); len(urls) != 1 || urls[0] != "https://github.com/org/repo/pull/42" {
		t.Fatalf("Pi PR: %v", urls)
	}
	if model, tokens, ok := Usage(entries); !ok || model != "model-a" || tokens != 330 {
		t.Fatalf("usage: %q %d %v", model, tokens, ok)
	}
}

func TestLocatePiOverrides(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", "~/pi-data")
	t.Setenv("PI_CODING_AGENT_SESSION_DIR", "")
	for _, dir := range []string{filepath.Join(home, "pi-data", "sessions", "--dev-app--"), filepath.Join(home, "custom")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "timestamp_test.jsonl")
		if err := os.WriteFile(path, []byte(`{"type":"session","id":"test","cwd":"/dev/app"}`+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := LocatePi(home, "/dev/app", "test"); got != path {
			t.Fatalf("found %q, want %q", got, path)
		}
		if LocatePi(home, "/dev/app", "*") != "" || LocatePi(home, "/dev-app", "test") != "" {
			t.Fatal("matched another project or a glob")
		}
		t.Setenv("PI_CODING_AGENT_SESSION_DIR", "~/custom")
	}
}

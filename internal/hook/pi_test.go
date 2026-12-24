package hook

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestInstallPi(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PI_CODING_AGENT_DIR", "")
	t.Setenv("CODEX_HOME", "")
	if changed, err := InstallPi(); err != nil || len(changed) != 0 {
		t.Fatalf("without Pi: %v %v", changed, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".pi")); !os.IsNotExist(err) {
		t.Fatal("created an unused Pi home")
	}
	for _, override := range []string{"", "~/other"} {
		t.Setenv("PI_CODING_AGENT_DIR", override)
		dir := filepath.Join(home, ".pi", "agent")
		if override != "" {
			dir = filepath.Join(home, "other")
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		trust := filepath.Join(dir, "trust.json")
		if err := os.WriteFile(trust, []byte("untouched"), 0o600); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "extensions", "lazersword.ts")
		if changed, err := Install(); err != nil || !slices.Contains(changed, path) {
			t.Fatalf("first install: %v %v", changed, err)
		}
		if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, Pi) {
			t.Fatalf("extension: %v %s", err, data)
		}
		if changed, err := Install(); err != nil || len(changed) != 0 {
			t.Fatalf("second install: %v %v", changed, err)
		}
		if data, _ := os.ReadFile(trust); string(data) != "untouched" {
			t.Fatal("Pi trust changed")
		}
		if err := os.WriteFile(path, []byte("// my extension"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := InstallPi(); err == nil {
			t.Fatal("did not flag a conflicting extension")
		}
		if data, _ := os.ReadFile(path); string(data) != "// my extension" {
			t.Fatal("overwrote a user's extension")
		}
	}
}

// Exercise the actual extension and notifier without needing Pi or a model.
func TestPiLifecycle(t *testing.T) {
	if err := exec.Command("node", "--experimental-strip-types", "--version").Run(); err != nil {
		t.Skip("requires Node with TypeScript support")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("requires python3")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "lazersword-notify"), Script, 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", "--experimental-strip-types", "testdata/pi.mjs")
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "LAZERSWORD_STATE="+dir,
		"LAZERSWORD_WINDOW=demo/pi", "LAZERSWORD_WORKSPACE=demo", "TMUX=", "TMUX_PANE=")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Pi extension: %v\n%s", err, out)
	}
}

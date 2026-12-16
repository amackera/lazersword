package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A machine set up as egdir: its state and config move to lazersword's
// names once, eg.toml's paths follow, and the old directories link to the new.
func TestMigrateFromEgdir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("LZR_CONFIG", "")
	t.Setenv("EG_CONFIG", "")
	oldState := filepath.Join(home, ".local/state/egdir")
	oldConf := filepath.Join(home, ".config/egdir")
	_ = os.MkdirAll(filepath.Join(oldState, "events"), 0o755)
	_ = os.MkdirAll(oldConf, 0o755)
	_ = os.WriteFile(filepath.Join(oldState, "eg.db"), []byte("db"), 0o600)
	_ = os.WriteFile(filepath.Join(oldConf, "env"), []byte("X=1\n"), 0o600)
	_ = os.WriteFile(filepath.Join(oldConf, "eg.toml"), []byte("[paths]\ndatabase = \"~/.local/state/egdir/eg.db\"\n"), 0o600)

	notes := migrateFromEgdir()
	if len(notes) != 2 {
		t.Fatalf("notes: %v", notes)
	}
	if b, err := os.ReadFile(filepath.Join(home, ".local/state/lazersword/lzr.db")); err != nil || string(b) != "db" {
		t.Fatalf("database: %q %v", b, err)
	}
	if b, err := os.ReadFile(filepath.Join(home, ".config/lazersword/lzr.toml")); err != nil || !strings.Contains(string(b), `"~/.local/state/lazersword/lzr.db"`) {
		t.Fatalf("config: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".config/lazersword/eg.toml.bak")); err != nil {
		t.Fatal("the original config should stay beside it")
	}
	for _, old := range []string{oldState, oldConf} {
		if fi, err := os.Lstat(old); err != nil || fi.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("%s should link to its new name", old)
		}
	}
	// The hook of an agent started before writes through the old path.
	if _, err := os.Stat(filepath.Join(oldState, "events")); err != nil {
		t.Fatal(err)
	}
	if notes := migrateFromEgdir(); len(notes) != 0 {
		t.Fatalf("second run: %v", notes)
	}
}

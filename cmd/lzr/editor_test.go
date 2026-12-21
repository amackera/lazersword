package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amackera/lazersword/internal/config"
)

func TestParsePlace(t *testing.T) {
	for _, c := range []struct {
		arg       string
		file      string
		line, end int
	}{
		{"a.go", "a.go", 0, 0},
		{"a.go:12", "a.go", 12, 0},
		{"a.go:12-18", "a.go", 12, 18},
		{"a.go:12-12", "a.go", 12, 12},
		{"a.go:18-12", "a.go", 18, 0},
		{"a.go:12:5", "a.go", 12, 0}, // a compiler's column is dropped
		{"a.go:12:", "a.go", 12, 0},  // grep's trailing colon
		{"/w/dir:1/a.go:7", "/w/dir:1/a.go", 7, 0},
		{"a.go:0", "a.go:0", 0, 0},
		{"notes: read me", "notes: read me", 0, 0},
	} {
		if file, line, end := parsePlace(c.arg); file != c.file || line != c.line || end != c.end {
			t.Errorf("parsePlace(%q) = %q %d %d, want %q %d %d", c.arg, file, line, end, c.file, c.line, c.end)
		}
	}
}

// lzr note takes its flags first, so the text may hold dashes; the thread
// is the flag's, else the window's, and a file that is here goes absolute so
// the supervisor can find its thread.
func TestNoteParams(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	t.Setenv("LZR_HOST", "")
	t.Setenv("LAZERSWORD_THREAD", "")
	cfg := config.Default()

	p, err := noteParams(cfg, []string{"--quote", "func A() {", "--", "a.go:3-9", "use", "-race", "here"})
	if err != nil || p.Thread != "" || p.File != filepath.Join(dir, "a.go") || p.Line != 3 || p.End != 9 || p.Quote != "func A() {" || p.Text != "use -race here" {
		t.Fatalf("%+v %v", p, err)
	}
	// No thread known: a name that is not here still goes absolute, for the
	// supervisor to say which thread it would have been in.
	if p, _ = noteParams(cfg, []string{"nope.go:1", "why"}); p.File != filepath.Join(dir, "nope.go") {
		t.Fatalf("%+v", p)
	}
	// With a thread, a name that is not here is the thread's to look up.
	t.Setenv("LAZERSWORD_THREAD", "th_1")
	if p, _ = noteParams(cfg, []string{"demo/b.go:1", "why"}); p.Thread != "th_1" || p.File != "demo/b.go" {
		t.Fatalf("%+v", p)
	}
	if p, _ = noteParams(cfg, []string{"-t", "fix", "a.go", "why"}); p.Thread != "fix" || p.File != filepath.Join(dir, "a.go") || p.Line != 0 {
		t.Fatalf("%+v", p)
	}
	if _, err := noteParams(cfg, []string{"a.go:3"}); err == nil {
		t.Fatal("a note needs text")
	}
}

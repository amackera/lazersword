package editor

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestInstallWritesThisLzrsPlugin(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nvim")
	path, err := Install(dir)
	if err != nil || path != filepath.Join(dir, PluginName) {
		t.Fatalf("install: %q %v", path, err)
	}
	got, err := os.ReadFile(path)
	if err != nil || string(got) != string(plugin) || !strings.Contains(string(got), "LzrNote") {
		t.Fatalf("the plugin on disk: %v", err)
	}
	// One from another lzr is replaced; this lzr's own is left alone.
	if err := os.WriteFile(path, []byte("-- old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != string(plugin) {
		t.Fatal("an old plugin was kept")
	}
	before, _ := os.Stat(path)
	if _, err := Install(dir); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.Stat(path); !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("the same plugin was written again")
	}
}

func TestArgvAndOpenExpr(t *testing.T) {
	got := Argv([]string{"nvim", "-u", "x.lua"}, "/s/th.sock", "/state dir/lzr.lua", "/w/a b.go", 12)
	want := []string{"nvim", "-u", "x.lua", "--listen", "/s/th.sock", "-c", `luafile /state\ dir/lzr.lua`, "+12", "--", "/w/a b.go"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("argv:\n got %q\nwant %q", got, want)
	}
	if got := Argv([]string{"nvim"}, "/s", "", "", 3); !reflect.DeepEqual(got, []string{"nvim", "--listen", "/s"}) {
		t.Fatalf("no file, no plugin: %q", got)
	}
	if got, want := OpenExpr("/w/it's.go", 3), `execute(['drop ' . fnameescape('/w/it''s.go'), 'call cursor(3, 1)', 'normal! zz'])`; got != want {
		t.Fatalf("expr:\n got %s\nwant %s", got, want)
	}
	if got, want := OpenExpr("/w/a.go", 0), `execute(['drop ' . fnameescape('/w/a.go')])`; got != want {
		t.Fatalf("expr without a line: %s", got)
	}
}

// With a real Neovim: the editor lzr starts listens, shows the file it is
// asked for at its line, and its plugin hands a note to lzr with the file,
// the lines, the line the selection starts at, and the thread. Skipped
// where Neovim is not installed.
func TestPluginInARealNeovim(t *testing.T) {
	nvim, err := exec.LookPath("nvim")
	if err != nil {
		t.Skip("nvim not installed")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "it's a file.go")
	if err := os.WriteFile(file, []byte("package demo\n\n\tfunc Hello() string {\n\treturn \"hi\"\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// lzr, as the plugin runs it: it writes down what it was asked.
	asked := filepath.Join(dir, "asked")
	lzr := filepath.Join(dir, "lzr")
	if err := os.WriteFile(lzr, []byte("#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\"; done > \""+asked+".tmp\"\nmv \""+asked+".tmp\" \""+asked+"\"\necho 'sent to demo/fix/claude'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	pluginPath, err := Install(filepath.Join(dir, "state dir"))
	if err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(dir, "th.sock")
	base := []string{nvim, "--headless", "--clean"}
	argv := Argv(base, socket, pluginPath, "", 0)
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = append(os.Environ(), "LZR="+lzr, "LAZERSWORD_THREAD=th_1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _, _ = cmd.Process.Wait() })
	deadline := time.Now().Add(10 * time.Second)
	for !Alive(socket) {
		if time.Now().After(deadline) {
			t.Fatal("neovim never listened")
		}
		time.Sleep(20 * time.Millisecond)
	}
	ctx := context.Background()
	expr := func(e string) string {
		t.Helper()
		out, err := exec.Command(nvim, "--server", socket, "--remote-expr", e).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", e, err, out)
		}
		return strings.TrimSpace(string(out))
	}

	if err := Open(ctx, base[:1], socket, file, 4); err != nil {
		t.Fatal(err)
	}
	if got := expr(`expand('%:p') . ':' . line('.')`); got != file+":4" {
		t.Fatalf("open: %s", got)
	}
	if err := Open(ctx, base[:1], filepath.Join(dir, "nobody.sock"), file, 1); err == nil || strings.Contains(err.Error(), "\n") {
		t.Fatalf("open with nobody listening: %v", err)
	}

	if got := expr(`exists(':LzrNote') . ' ' . maparg('<leader>a', 'x') . ' ' . &autoread`); got != "2 :LzrNote<CR> 1" {
		t.Fatalf("the plugin did not load: %s", got)
	}
	expr(`execute('2,5LzrNote rename this, and use -v')`)
	deadline = time.Now().Add(10 * time.Second)
	for {
		if _, err := os.Stat(asked); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the plugin never ran lzr")
		}
		time.Sleep(20 * time.Millisecond)
	}
	got, _ := os.ReadFile(asked)
	want := strings.Join([]string{"note", "-t", "th_1", "--quote", "func Hello() string {", "--", file + ":2-5", "rename this, and use -v"}, "\n") + "\n"
	if string(got) != want {
		t.Fatalf("lzr was asked:\n%s\nwant:\n%s", got, want)
	}
	deadline = time.Now().Add(5 * time.Second)
	for !strings.Contains(expr(`execute('messages')`), "sent to demo/fix/claude") {
		if time.Now().After(deadline) {
			t.Fatalf("the editor did not say where the note went: %q", expr(`execute('messages')`))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

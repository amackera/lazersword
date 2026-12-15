package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nornscode/lazersword/internal/config"
	"github.com/nornscode/lazersword/internal/proto"
)

// The editor runs in the file's repository with the path under it: the
// configured one with {file} in place, else $VISUAL, else $EDITOR.
func TestEditorArgvRunsInTheRepository(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "demo", "sub dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(cfg config.Config, env ...string) string {
		argv := editorArgv(cfg, dir, "demo/sub dir/a'b.go")
		cmd := exec.Command(argv[0], argv[1:]...)
		cmd.Env = append([]string{"PATH=" + os.Getenv("PATH")}, env...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	pwd := `sh -c 'echo "$(pwd) $0"'`
	if got, want := run(config.Config{}, "EDITOR="+pwd), filepath.Join(dir, "demo")+" sub dir/a'b.go"; got != want {
		t.Fatalf("$EDITOR: %q, want %q", got, want)
	}
	if got := run(config.Config{}, "EDITOR=false", "VISUAL=echo v"); got != "v sub dir/a'b.go" {
		t.Fatalf("$VISUAL wins: %q", got)
	}
	cfg := config.Config{Defaults: config.Defaults{Editor: "echo +{file} -n"}}
	if got := run(cfg, "EDITOR=false"); got != "+sub dir/a'b.go -n" {
		t.Fatalf("[defaults] editor: %q", got)
	}
}

func TestFileTitle(t *testing.T) {
	now := time.Now()
	got := fileTitle(proto.ThreadFile{Path: "demo/a.go", Touch: "edit", Status: "M", At: now.Add(-3 * time.Minute)}, now)
	if !strings.HasPrefix(got, "demo/a.go  · edit · ") || !strings.HasSuffix(got, " ago · M") {
		t.Fatalf("title %q", got)
	}
	if got := fileTitle(proto.ThreadFile{Path: "demo/b.go"}, now); got != "demo/b.go" {
		t.Fatalf("bare title %q", got)
	}
}

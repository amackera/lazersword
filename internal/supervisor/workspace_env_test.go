package supervisor

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amackera/lazersword/internal/config"
	"github.com/amackera/lazersword/internal/proto"
)

func TestRecipeEnv(t *testing.T) {
	r, err := ValidateRecipe(recipeJSON(t, map[string]any{"env": map[string]any{"NORNS_API_KEY": "${NORNS_API_KEY}"}}))
	if err != nil || r.Env["NORNS_API_KEY"] != "${NORNS_API_KEY}" {
		t.Fatalf("%+v %v", r, err)
	}
	for _, bad := range []any{"X=1", map[string]any{"N": 3}} {
		if _, err := ValidateRecipe(recipeJSON(t, map[string]any{"env": bad})); err == nil || !strings.Contains(err.Error(), "env must map") {
			t.Fatalf("%v: %v", bad, err)
		}
	}
}

// A workspace's env reaches the agents its threads start, filled from
// ~/.config/lazersword/env; a reference with no value stops the launch and
// names the key, not a value.
func TestWorkspaceEnvReachesThreadAgents(t *testing.T) {
	_, svc, st, dir := threadFixture(t)
	defer st.Close()
	ctx := context.Background()
	home := filepath.Join(dir, "home")
	oldHome := userHome
	userHome = func() (string, error) { return home, nil }
	t.Cleanup(func() { userHome = oldHome })
	if err := os.MkdirAll(filepath.Join(home, ".config/lazersword"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".config/lazersword/env"), []byte("NORNS_API_KEY=k-123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	loc := workspaceNamed(t, svc, "main").Location
	recipe := `{"version": 1, "name": "main", "image": "x", "components": {"demo": {}},
		"env": {"NORNS_API_KEY": "${NORNS_API_KEY}", "STACK": "$LAZERSWORD_WORKSPACE-dev"}}`
	if err := os.WriteFile(filepath.Join(loc, RecipeFile), []byte(recipe), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "seen")
	svc.cfg.Profiles["envdump"] = config.Profile{Command: []string{"python3", "-c",
		"import os, time; open(" + pyQuote(out) + ", 'w').write(os.environ.get('NORNS_API_KEY', '') + ' ' + os.environ.get('STACK', '') + ' ' + os.environ.get('LAZERSWORD_THREAD', '')); time.sleep(300)"}}
	v, perr := svc.ThreadNew(ctx, proto.ThreadNewParams{Name: "keyed", Projects: []string{"demo"}, Profile: "envdump"})
	if perr != nil {
		t.Fatal(perr)
	}
	want := "k-123 main-dev " + v.ID
	var got string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if b, err := os.ReadFile(out); err == nil && len(b) > 0 {
			got = string(b)
			break
		}
	}
	if got != want {
		t.Fatalf("agent saw %q, want %q", got, want)
	}

	if err := os.WriteFile(filepath.Join(home, ".config/lazersword/env"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, perr = svc.launchInThread(ctx, proto.LaunchParams{Thread: "keyed", Profile: "agent"})
	if perr == nil || !strings.Contains(perr.Message, "env NORNS_API_KEY") || strings.Contains(perr.Message, "k-123") {
		t.Fatalf("missing secret: %v", perr)
	}
}

func pyQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `\'`) + "'" }

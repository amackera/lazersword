package supervisor

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"time"

	"github.com/nornscode/lazersword/internal/hook"
)

// A workspace container's Claude reports state only if lzr's hook is inside
// it. The runtime installs it when it starts a Claude; a container that got
// its Claude some other way has none, so the supervisor makes sure of it
// once per container per run. Sessions already running pick it up when
// they restart.

const mergeHooksPy = `
import json, os
p = os.path.expanduser("~/.claude/settings.json")
try:
    s = json.load(open(p))
except Exception:
    s = {}
hooks = s.setdefault("hooks", {})
changed = False
for ev in list(hooks):
    # the hook's name before lazersword: drop it so an event does not report twice
    entries = hooks[ev] if isinstance(hooks[ev], list) else []
    kept = []
    for e in entries:
        inner = [h for h in e.get("hooks", []) if "egdir-notify" not in h.get("command", "")]
        if len(inner) != len(e.get("hooks", [])):
            changed = True
            if not inner:
                continue
            e["hooks"] = inner
        kept.append(e)
    if isinstance(hooks[ev], list):
        hooks[ev] = kept
for ev in %s:
    entries = hooks.setdefault(ev, [])
    if not any("lazersword-notify" in h.get("command", "") for e in entries for h in e.get("hooks", [])):
        entries.append({"hooks": [{"type": "command", "command": "lazersword-notify"}]})
        changed = True
if changed:
    os.makedirs(os.path.dirname(p), exist_ok=True)
    json.dump(s, open(p, "w"), indent=2)
print("merged" if changed else "present")
`

func (s *Service) ensureContainerHook(ctx context.Context, container string) {
	if s.hooked[container] {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	install := exec.CommandContext(ctx, "docker", "exec", "-i", "-u", "workspace", container, "sh", "-c",
		`mkdir -p ~/.local/bin && cat > ~/.local/bin/lazersword-notify.tmp && chmod +x ~/.local/bin/lazersword-notify.tmp && mv ~/.local/bin/lazersword-notify.tmp ~/.local/bin/lazersword-notify`)
	install.Stdin = bytes.NewReader(hook.Script)
	if out, err := install.CombinedOutput(); err != nil {
		s.log.Printf("hook into %s: %v %s", container, err, strings.TrimSpace(string(out)))
		return
	}
	events := `["` + strings.Join(hook.Events, `", "`) + `"]`
	merge := exec.CommandContext(ctx, "docker", "exec", "-i", "-u", "workspace", container, "python3", "-")
	merge.Stdin = strings.NewReader(strings.Replace(mergeHooksPy, "%s", events, 1))
	out, err := merge.CombinedOutput()
	s.hooked[container] = true // one attempt per run either way; the log says what happened
	if err != nil {
		s.log.Printf("hook settings in %s: %v %s (the hook needs python3 in the container)", container, err, strings.TrimSpace(string(out)))
		return
	}
	if strings.TrimSpace(string(out)) == "merged" {
		s.log.Printf("installed the Claude Code hook in %s; sessions already running report after a restart", container)
	}
}

package supervisor

// Accounts. A workspace can run its agents as another login than the
// usual one: "account": "work" in its lazersword.json, or [defaults]
// account in lzr.toml, names an [accounts.work] table. Claude Code keeps a
// login in the folder $CLAUDE_CONFIG_DIR names and Codex in $CODEX_HOME, so
// an agent launched for an account gets that variable pointed at the
// account's own folder for it (<account dir>/claude, <account dir>/codex).
// The folder links to the shared parts of the agent's usual home
// (settings, hooks, skills, transcripts), so lzr's hooks, transcripts, and
// resume work the same; the login, the agent's own config file, and an
// organisation's managed settings stay the account's. The first agent in a
// new account asks to sign in. See docs/accounts.md.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/amackera/lazersword/internal/config"
	"github.com/amackera/lazersword/internal/hook"
	"github.com/amackera/lazersword/internal/model"
	"github.com/amackera/lazersword/internal/proto"
)

// agentKind is the base name of the command a profile runs: "claude",
// "codex", or whatever else, "" for a shell.
func agentKind(p config.Profile) string {
	if len(p.Command) == 0 {
		return ""
	}
	cmd := p.Command[0]
	if p.Shell {
		if f := strings.Fields(cmd); len(f) > 0 {
			cmd = f[0]
		}
	}
	return filepath.Base(cmd)
}

// accountFor is the account an agent of profile p runs as in workspace w,
// and the variable and folder that sign it in: "" when it runs as the
// agent's own login (no account named, a shell, an agent lzr cannot sign
// in, a managed workspace). An account the workspace names that lzr.toml
// does not define is an error. Call with s.mu held.
func (s *Service) accountFor(w *model.Workspace, p config.Profile) (name string, home config.AgentHome, dir string, perr *proto.Error) {
	if w.Kind != "host" {
		return "", home, "", nil
	}
	name = w.Account
	if name == "" {
		name = s.cfg.Defaults.Account
	}
	if name == "" {
		return "", home, "", nil
	}
	if _, ok := s.cfg.Accounts[name]; !ok {
		return "", home, "", &proto.Error{Code: proto.ErrBadRequest, Message: fmt.Sprintf(
			"workspace %s runs as account %q, which lzr.toml does not define; add [accounts.%s] (accounts: %s)",
			w.Name, name, name, strings.Join(s.cfg.AccountNames(), ", "))}
	}
	kind := agentKind(p)
	home, ok := config.AgentHomes[kind]
	if !ok {
		return "", home, "", nil
	}
	return name, home, filepath.Join(s.cfg.AccountDir(name), kind), nil
}

// prepareAccountHome makes an account's folder for an agent and links each
// shared entry of the agent's usual home into it. An entry the usual home
// lacks is skipped, but its transcripts folder is made so the link holds;
// a real file in the folder is the account's own and is left alone. Then
// the hook is merged in, so the agent reports its state.
func prepareAccountHome(userHome string, home config.AgentHome, dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	base := filepath.Join(userHome, home.Home)
	for _, entry := range home.Share {
		src := filepath.Join(base, entry)
		if entry == "projects" || entry == "sessions" {
			if err := os.MkdirAll(src, 0o755); err != nil {
				return err
			}
		}
		if _, err := os.Stat(src); err != nil {
			continue
		}
		if err := ensureSymlink(src, filepath.Join(dir, entry)); err != nil {
			return err
		}
	}
	_, err := hook.InstallAccount(home.Env, dir)
	return err
}

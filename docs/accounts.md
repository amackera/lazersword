# Accounts

An account is a login that agents run as: a work Claude account for one
workspace, a personal one for another, a client's OpenAI login for a third.
lzr signs Claude Code and Codex in as an account. Other agents run as they
always do.

## Setting one up

Name the accounts in `~/.config/lazersword/lzr.toml`:

```toml
[accounts.work]
[accounts.personal]
[accounts.charity]
dir = "~/charity/agent-logins"   # optional; default ~/.config/lazersword/accounts/<name>

[defaults]
account = "work"                 # optional; agents in a workspace that names none run as this
```

Then pick one for a workspace in its `lazersword.json`:

```json
{ "version": 1, "name": "site", "image": "...", "account": "personal", "components": { ... } }
```

A workspace's `account` wins over `[defaults] account`. With neither, agents
use your usual login, as before.

The first agent started in a new account shows its agent's sign-in screen.
Sign in there once (`/login` in Claude Code, the login prompt in Codex) and
every later agent in that account is signed in.

## How it works

Claude Code keeps its login in the folder `$CLAUDE_CONFIG_DIR` names, and
Codex in `$CODEX_HOME`. When lzr starts an agent for an account it sets that
variable to the account's folder for the agent: `<dir>/claude` or
`<dir>/codex`.

That folder links back to the parts of `~/.claude` (or `~/.codex`) that
should be the same in every account: settings, `CLAUDE.md`, skills, agents,
commands, plugins, hooks, and transcripts (`projects`; for Codex,
`config.toml`, `hooks.json`, `AGENTS.md`, and `sessions`). Because the
settings and transcripts are shared, lzr's hooks, `lzr log`, the card's
model and context size, and resume work the same in every account, and a
thread can be resumed after its workspace changes account.

What is not linked stays the account's own: the login, the agent's config
file with it (`.claude.json`, which also records trusted folders), an
organisation's managed settings, and history. To give an account its own
settings, replace the link in its folder with a real file. lzr leaves real
files alone and only adds its hook to them.

## Limits

- Only workspaces on a host. A managed workspace's container has its own login
- Only Claude Code and Codex. An agent lzr does not know runs with its usual login
- An agent already running keeps the account it started with; restart it to switch
- The box's `lazersword` script and windows started outside lzr do not read accounts

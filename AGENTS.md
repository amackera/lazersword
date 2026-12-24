# lazersword, for agents

lazersword is one Linux box that hosts coding agents, and `lzr`, the harness that sees it and the other hosts from a laptop. It is tmux plus conventions. If you can drive tmux you can drive lazersword; this page is the conventions and the one CLI that covers what tmux does not say.

## Layout

- A workspace is a folder with a tmux session of its name, holding its repositories side by side and a `threads/` directory. `main` is the one at `~/projects`, one window per repository, named after its directory, kept as it is for now. Pane 0 of each window runs Claude Code (or whatever agent owns that repository). Any other session on the box is another workspace; its windows are addressed as `SESSION:WINDOW`.
- `~/projects/<name>` is a repository checkout. `~/.lazersword` is a checkout of amackera/lazersword, the box's own configuration. `~/.config/lazersword/env` holds secrets; read it only when you need a value, never print it. A variable every agent of a workspace needs (an MCP server's key) goes in `"env"` of the workspace's `lazersword.json`, filled from that file, and reaches agents started or resumed after; not in a worktree's `.env`.
- Claude Code transcripts live in `~/.claude/projects/`. A session is resumable by uuid from any window in that repository.
- A thread is a branch with a worktree per repository under the workspace's `threads/<name>` (`~/threads/<name>` for `main`); a window is in the thread whose directory holds its cwd, and `lazersword threads` lists them.

## The CLI

```
lazersword status                  windows: name, state, thread, dir, idle time, bell, last hook event
                                   state: working, waiting (asked something), idle, done, failed (the turn died);
                                   shell when no agent runs
                                   thread: the one whose directory holds the window's cwd, or -
                                   a window outside main shows as SESSION:WINDOW, a managed one as WORKSPACE:WINDOW
                                   a running service of a workspace (a component of its lazersword.json with run,
                                   listening under one of its panes) follows the windows as WORKSPACE/COMPONENT:
                                   state running or ready, its checkout, and the port in the last column
lazersword threads                 threads: name, workspace, branch, open, settled, or archived, dir;
                                   the supervisor's records plus each workspace folder's threads/,
                                   ~/work folders included whether or not their session is open
lazersword tail <window> [lines]   what a window shows now
lazersword send <window> <text...> type into a window and press Enter
                                   <window> may be WORKSPACE:WINDOW (a managed workspace) or SESSION:WINDOW
lazersword new <name> [git-url] [-- claude args]
                                   clone or init ~/projects/<name>, open its window running claude
lazersword resume <name> [uuid]    open <name>'s window running claude --continue, or --resume <uuid>
lazersword sessions <name>         Claude session uuids for a repository, newest first
lazersword workspace capture --from PATH --to PATH [--include FILE]
                                   copy dirty source into a new local Git checkout
lazersword workspace export --from PATH --to PATH [--include FILE] [--thread NAME]
                                   export a captured checkout and changes since capture;
                                   --thread adds the thread's branch and its patch against main
lazersword workspace <command> ... the managed-workspace runtime: list, create, start, stop,
                                   claude, windows, tail, send, logs, destroy (workspace --help)
lazersword apply                   pull ~/.lazersword and re-run its installer (idempotent, never kills tmux)
lazersword doctor                  check tmux, claude, gh, docker, hooks
lazersword llms                    this page
```

Everything the CLI does is plain tmux underneath; `tmux list-windows -t main`, `capture-pane`, and `send-keys` work the same. Use the CLI when it exists for the job, so the conventions hold.

## lzr

`lzr` is the Go harness over the same tmux (`lzr --agent` is its guide for agents, and what `lzr help` prints when an agent runs it): `lzr ls` lists the host's
workspaces, threads, and windows with their reported state, grouped with a
heading only where a level has more than one member, `lzr attention` the ones
that need a person, `lzr focus AGENT` hands the client to a pane, `lzr launch
THREAD [-p PROFILE]` adds an agent to a thread (outside one only on the
box's `main`, with `-w main`), `lzr resume`, `lzr interrupt`, `lzr send`, `lzr peek`, `lzr event`, `lzr host off|on NAME`
(stop or start dialing a box that is turned off), `lzr log AGENT`
(its conversation, from the transcript, a subagent's lines folded under its
call; `-a` prints them).

Pi is built in. On the agent host, run `lzr hooks` after Pi first creates
`~/.pi/agent` (or `$PI_CODING_AGENT_DIR`). `lzr launch THREAD -p pi` opens
`THREAD/pi`. Pi handles project trust in its pane. Its interactive extension
reports state and the session ID for resume and `lzr log` (see
[Pi in docs/lzr.md](docs/lzr.md#pi)).

`lzr workspace new NAME [--dir DIR]
[URL|PATH...]` makes a workspace: a folder with each URL cloned and each path
linked in (with none, a fresh repository of its name), and a tmux session of its name holding only a hidden hold window (`lzr new` is the
same); `lzr workspace adopt NAME REPO...` makes one from checkouts already
on the host (a bare REPO is one under `~/projects`) and leaves `main`'s
windows alone, so new work on that stack is a thread in the new workspace.
`lzr workspace ls|start|stop|rm` list, reopen, kill, and forget them, and
never delete the folder. `lzr workspace rename NAME NEW` renames a stopped
one: its session, its folder when that is named after it, and a repository
named after it with its worktrees, with git's links and Claude's project
folders moved along. `lzr thread new NAME [-w WORKSPACE] [-r REPO]...`
opens a thread (worktrees on one branch and its shell, `NAME/shell`, with
no agent) over every repository in the folder unless `-r` names some; on
`main` it is required. With `-m TEXT` it opens the agent with that brief
instead; a thread may hold several agents, and its state is the worst of
theirs. A window in a thread is named for what it is, `THREAD/PROFILE`:
`desk-K/claude`, `desk-K/claude-2`, `desk-K/codex`, `desk-K/shell`; tmux,
`lzr ls`, and `lazersword status` say that name, `lazersword tail` and `send` take it,
and an lzr ref is `THREAD/claude` or `WORKSPACE/THREAD/claude`. Threads
opened before keep `THREAD`, `THREAD-2`, `THREAD-sh` until reopened.
`lzr thread new NAME -m TEXT --later` plans a thread, a name and a prompt
with no worktrees or agent yet, and `lzr thread start THREAD` opens it.
`lzr thread shell THREAD` opens the thread's shell, `THREAD/shell`, in its
first worktree with the ports and database URLs of the services it owns,
or names the one open. `lzr open FILE[:LINE]` shows a file to the person in
the thread's editor, `THREAD/editor`, their own Neovim, opening it if it is
not running; from a window of the thread the file's name is enough, and it
takes neither the keys nor the desk. Use it to point at something instead of
pasting it. A line that starts `Note on FILE:LINE` is the person writing
from that editor about that place (`lzr note`, see `docs/editor.md`). The
editor's window is not an agent: never send to it. `lzr thread resume THREAD` starts a stopped workspace and resumes the thread's
agents; `ls|show|log` as before. `lzr thread settle THREAD` says its work
is done: its windows close and its services stop, and its worktrees,
branch, and clones stay to review and push; a resume or an agent run in
it again wakes it. `lzr thread archive THREAD` puts it away, settled or
not: its worktrees and clones go too, the branch stays, and the lists
leave it out. `lzr thread rename THREAD NAME` (`thread.rename` in the
TUI palette) renames it and its windows' prefix; its branch, worktree
directory, and cloned databases keep the old name. A thread whose agent stopped with a
diff that moved since it was last reviewed is in review: `lzr attention`
lists it apart, `lzr thread diff THREAD` prints the diff, and `lzr thread
comment THREAD [FILE:LINE] TEXT` and `lzr thread hold THREAD [NOTE]` answer
it. `lzr` alone is the TUI; `prefix g`
returns from an agent to it, with no supervisor needed. The TUI is the
list and the footer; there is no prompt line and no conversation panel.
`lzr workspace hide NAME` and `lzr workspace unhide NAME` (in the palette,
`workspace.hide` and `workspace.unhide`) keep a workspace out of the list
and attention queues or bring it back. The host remembers the choice.
Its agents keep running and `lzr workspace ls` marks it hidden.
`workspace.list` in the palette lists visible workspaces, stopped ones too,
and picking one shows only its threads until "every workspace" is picked.
`t` opens the new-thread form: the prompt, and under it the workspace, the
repositories (on `main`), the model, the thinking level and plan mode, each
already filled in from the selected thread and the last choices; tab and the
arrows change them and enter creates the thread and starts its agent.
The name comes from the prompt's first three meaningful words, with a numeric
suffix if needed.
Inside
tmux its window is a desk: Enter on an agent or shell pulls its real pane
beside `lzr` with the keys (a box's, from a laptop, as a pane running the
ssh attach), `n` pulls the next agent that needs a person, `x` settles the
selected thread after a y (on a settled one, archives it), `s` opens the thread's shell (a second one is `shell.new` in the palette), `v` its editor, and `lzr desk pull|release AGENT`
and `lzr desk clear` do the same from a shell; `r` pulls the next thread in
review with its diff in a pane beside it, and `lzr desk diff THREAD` opens
one; `W` groups the list by workspace, one stack per workspace in
alphabetical order with what needs you on top (`space` folds a stack to just that, `J`/`K`
jump between stacks), and back; `e` lists the thread's files, the ones its agents touched last first,
then the rest of its diff (`lzr thread files THREAD` prints them), and opens
the one picked in a fresh editor in a popup, in its worktree, until it quits. A paste
or file dropped on lzr's pane goes to the agent on the desk, and the keys
stay with lzr. A pulled pane keeps its id and
its hooks and shows under its workspace in `lzr ls` and `lazersword status`; its
own window comes back on release, so address it by name, never by window
index, while it is away. It starts its supervisor on demand; `lazersword
status`, the hooks, and plain tmux keep working without it. See `docs/lzr.md`
and `docs/desk.md`, and `GLOSSARY.md` for the words (host, workspace,
thread, repository).

A workspace's stack is `lazersword.json` at its folder's root (the recipe, in the
schema of `runtime/recipes/`; `lzr workspace new` writes a skeleton), and a
component with `run` is a service. `lzr workspace up|down NAME` runs and
stops the services and the workspace's Postgres, each on a port from one
counter per host; `lzr workspace snapshot NAME` refreshes the
`<db>_template` threads clone from; `lzr thread serve THREAD` gives a thread
its own copy in its worktree, in a window `<thread>-<component>`, on its own
port and a `<db>_<thread>` clone, which `lzr thread settle` stops and `lzr thread archive` drops;
A recipe's `"account"` names an `[accounts]` table of `lzr.toml` (else
`[defaults] account`): its Claude Code and Codex agents run signed in as
that account, through `CLAUDE_CONFIG_DIR` and `CODEX_HOME` folders that
share settings and transcripts with the usual ones (`docs/accounts.md`).
`lzr thread pr THREAD` pushes the branch and opens a draft PR per repository
it changed; `lzr tunnel WORKSPACE/COMPONENT` carries a service's port to a
laptop. A service window is a log, not an agent: do not type into it. The
details are under Services in `docs/lzr.md`.

`lzr updates` checks Claude Code and Codex on the selected host (`-a` for
all enabled hosts, `--refresh` to check again). The TUI shows available
updates in the footer and in `m`. Press `:` and type `update` to check,
pick one CLI or update all on the selected host. The palette shows the
versions and asks before installing. When asked to upgrade, `lzr update claude`,
`lzr update codex` and `lzr update --all` use the supported CLIs' own
updaters on that host only. Existing sessions stay open.

## Workspace runtime

`bin/lazersword-remote --host user@host` (or `LAZERSWORD_HOST`) controls the separately
installed workspace runtime: `install`, `recipes`, `create`, `list`,
`inspect`, `attach`, `start`, `stop`, `destroy`, `port`, `tunnel`, `logs`,
`export`, `upload`, `claude`, `windows`, `tail`, and `send`; `bin/lazersword-ui`
is a tmux-popup picker over them. See `docs/remote-prototype.md`. A
workspace holds several components (repositories) described by a recipe in
`runtime/recipes/`; each has a tmux window named after it in session
`work`. `lazersword status` lists those windows as `workspace:window`, and
`lazersword tail` and `lazersword send` accept that form, so an agent inside a
workspace is driven exactly like one in `main`.
Records are in `~/.local/state/lazersword/workspaces`, the installation under
`~/.local/share/lazersword-prototype`, and Docker resources carry the
`dev.lazersword.workspace` label; `destroy` removes only those. Do not change
existing project containers. Never print `*.secret` files or imported agent
credentials.

Local tests: `python3 -m unittest discover -s tests -v`. The separate
`tests/host_smoke.py` is a mutating host integration test; read its scope
before running it.

## Talking to another agent on the box

Look at the state first. `waiting` means the agent asked something, and `lazersword tail` shows the question. `working` means a turn is running, and a send queues behind it. `idle` means it is ready for a prompt. `failed` means the turn died: an API error ends a Claude Code turn with a `StopFailure` hook instead of a Stop, and the window says `failed` at once, with the error as its reason, until the agent's next event. A crash or a hang says nothing, so the window keeps saying `working`; after `[supervisor] stuck_after` (20 minutes) with no hook event or tool call (`PostToolUse` is reported as a heartbeat, which moves only that clock, and ends a permission ask it follows) `lzr` marks it `failed`, "no event for 20m", and it raises attention like any failure until the agent's next event. `lazersword tail` shows whether it died or is only slow. A Claude Code agent whose turn ended while a subagent it started still runs stays `working`, and `lzr ls` says how many (`working · 2 sub`); it is not stuck however long the subagent takes, and a send still queues. A subagent that asks for permission makes its agent `waiting`. Background shells hold nothing: an agent with only a dev server left running is `idle`. Read before you write: `lazersword tail <window>` first, then `lazersword send`. A Claude Code session accepts one line at a time; multi-line input goes in as separate sends or a file. Answering a permission or question prompt is a send with the answer text, or just `y`. If the window shows a shell prompt instead of Claude, the session ended; `lazersword resume <name>`.

## Changing lazersword itself

The box configures itself through its own repo. Edit under `~/.lazersword`, run `lazersword apply`, confirm with `lazersword doctor`, then commit and open a PR on amackera/lazersword with `gh pr create`. Rules:

- `lazersword apply` must stay idempotent and must never restart the tmux server; everyone's sessions live in it.
- Secrets stay in `~/.config/lazersword/env`, never in the repo.
- The things that apply live changes are `box/install.sh`, `box/lazersword`, `box/tmux.conf`, `box/claude/`.
- Keep this page true. It is `lazersword llms`, `man lazersword`, and the global instructions every Claude and Codex session on the box reads (`~/.claude/CLAUDE.md`, `~/.codex/AGENTS.md`). The hook adds a few lines on each Claude session's start under lzr saying which window, workspace, and thread it is in.

## From outside the box

People attach with mosh and `tmux new -A -s main`. Ports on the box reach a laptop through `ssh -L`; nothing on the box is public except ssh.

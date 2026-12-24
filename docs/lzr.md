# lzr: the agent harness

`lzr` is one Go binary with three faces: a supervisor that watches tmux, a
CLI, and a keyboard TUI. It manages coding agents as external programs
running in tmux windows. It does not run their model loops, and it does not
own their processes: close the TUI, kill the supervisor, lose your SSH
session, and every agent keeps running where tmux put it.

## What it does

- Lists visible workspaces on every host, the threads in each, and the
  windows under them: tmux sessions on a host, and the sessions inside
  managed workspace containers.
- Shows each agent's state from its own hooks (working, waiting, idle, done)
  and its process health from tmux (live, exited, gone), kept separate.
- Keeps two queues: agents that asked something, failed, or finished a
  turn since you last looked; and threads in review, whose agent stopped
  with a diff that moved since you last reviewed it.
- Hands your tmux client to an agent's real pane and brings it back with one
  key, per client.
- Is a desk inside tmux: the agents you are working with sit beside it as
  real panes, pulled in and released with a key, laid out by tmux
  ([desk.md](desk.md)).
- Launches and resumes agents from TOML profiles, interrupts them, types into
  them.
- Remembers identities, observations, and events in SQLite, and reconciles
  them against tmux on every start.

## Build, install, run

```
go build -o ~/.local/bin/lzr ./cmd/lzr     # Go 1.27; pure Go, cross-compiles
lzr                                       # the TUI; starts the supervisor if needed
lzr ls                                    # the same picture, as text
lzr help                                  # every command
lzr --agent                               # the guide for coding agents; lzr help prints it when one runs it
```

On a box, `lazersword apply` builds it when Go is installed and runs the
supervisor as the `lzr-daemon` systemd user service, restarted on every apply
(it is disposable; agents live in tmux). Elsewhere the supervisor starts on
demand from any `lzr` command, does only the cheap work (tmux and hook
files) while nobody is connected, and exits by itself after `idle_exit`
(15 minutes) without a client; `lzr stop` ends this machine's now (a box's
is a systemd service, which refuses it), and `lzr daemon` runs
one in the foreground. Two starts race to one lock file; the loser exits. The socket is
owner-only under `~/.local/state/lazersword/`.

Configuration lives in `~/.config/lazersword/lzr.toml` (`$LZR_CONFIG` overrides).
`examples/lzr.toml` lists every key with its default. Errors name the key and
the fix. A profile may name its models, `models = ["claude-opus-5-5",
"claude-fable-5-2", "claude-sonnet-5-5", "claude-haiku-5-5"]`, the first its default: the launcher offers them after
the profile, and the agent starts with `--model`. A profile without models,
as every config before them, asks for none and passes none; the shipped
`claude` profile names these two. A profile may also name its thinking levels,
`efforts = ["low", "medium", "high", "xhigh", "max"]` with `effort_args =
["--effort", "{effort}"]`, and how to start in plan mode, `plan_args =
["--permission-mode", "plan"]`; the new-thread form offers each only for a
profile that has it, and the shipped `claude` profile has both.

## Pi

The built-in `pi` profile uses the Pi CLI on the host that runs the agent.
Start Pi once to set up its home, then run `lzr hooks` on that host with
`~/.local/bin` on `PATH`. It installs `extensions/lazersword.ts` under
`$PI_CODING_AGENT_DIR` (by default `~/.pi/agent`) when that directory
exists. Pi discovers the extension at startup or on `/reload`. Pi keeps
control of project trust. If it asks about a new worktree, answer in the
pane. Reporting starts after that decision.

```
lzr thread new fix-parser -w stack --profile pi -m "Check the parser tests"
lzr launch fix-parser -p pi                 # another Pi in the same thread
lzr log fix-parser/pi
lzr interrupt fix-parser/pi                 # Escape
lzr thread resume fix-parser                # reopen stopped agents
```

Pi chooses its own model unless you pass `-m MODEL` to `lzr launch`. The
new-thread form offers Pi's thinking levels through `--thinking`. Each
window resumes its own project session with `pi --session-id ID`. Pi
assigns that ID before it saves the first reply, so an empty session can
reopen too. If lzr has no ID it uses `pi --continue`.

The extension reports interactive sessions in tmux or under
`LAZERSWORD_WINDOW`. A prompt starts `working`, each completed tool is a
heartbeat, and the end of the agent loop returns to `idle`, including on
Escape. An assistant error reports `failed` with its reason. Quitting
reports `done`. Switching sessions updates the ID. Print, JSON and RPC
runs stay silent so a child process cannot overwrite the pane's state.

On a host, `lzr log` reads Pi's session JSONL after the first reply.
It shows prompts, assistant text, tool calls and results in file order
across branches. Thinking and images are omitted. The supervisor looks
under Pi's `sessions` directory or in `PI_CODING_AGENT_SESSION_DIR` if
set in its environment. Use the same directory settings for Pi and the
supervisor. A one-off `--session-dir` is invisible to the supervisor.
Tested with Pi 0.79.8.

## From a laptop

The Mac is the daily driver and the box is the workhorse, so `lzr` runs on
both. On the laptop set the box once:

```
go build -o ~/.local/bin/lzr ./cmd/lzr
mkdir -p ~/.config/lazersword && printf '[hosts.box]\nssh = "you@box.local"\nsession = "main"\n' > ~/.config/lazersword/lzr.toml
lzr
```

The box's supervisor starts on demand over ssh, its socket is forwarded to
`~/.local/state/lazersword/remote/<host>/lzr.sock` through a shared ssh
connection, and entering one of its agents runs `ssh -t BOX tmux attach …`
in your terminal. Its heading says `via ssh`. CLI commands talk to this
machine unless `$LZR_HOST=box` (or `[defaults] host = "box"`) says
otherwise; `$LZR_HOST` may also be a `user@host` that is not in the file.

Coming back: the box's own `prefix g` or `prefix d` works when your terminal
is not inside a laptop tmux. Inside a laptop tmux, the laptop's prefix wins,
so bind it there:

```
bind-key g run-shell "~/.local/bin/lzr back"   # ~/.tmux.conf on the laptop
```

`lzr back` needs no supervisor for this. The ssh is the TUI's own child,
recorded by pid under the tmux client it runs for
(`~/.local/state/lazersword/attach/`), so `lzr back` ends it with a signal and
the terminal is the TUI's again; the TUI then releases the box's viewer
session. On a desk, `lzr back` selects lzr's pane with plain tmux. Only
when neither applies does it ask the supervisor.

The shared ssh master is opened with a pty (so both ends send without
delay) and kept open; keepalives drop it within a minute of the box going
away, and `lzr` checks it before use and replaces a stale one on its own. If
one ever wedges, `ssh -O exit -o ControlPath=~/.ssh/lazersword-%r@%h:%p HOST`
clears it by hand. A service's port comes here with `t` or `lzr tunnel`
([Services](#services)); a managed workspace's with `bin/lazersword-remote
tunnel NAME`.

## Hosts

A host is a machine: this one, or a box. Each has its own
supervisor; a digit shows that host alone and the same digit again
shows all. On a host, every tmux session is a workspace: a folder of
repositories side by side with a `threads/` directory next to them, and a
session of the folder's name. New ones go under `[paths] work`
(`~/work`). The box's configured `session` keeps the id `main` at
`~/projects`, one window per repository, as it always was; a laptop
leaves `session` out. `lzr workspace rename NAME NEW` renames a stopped
workspace: the record and its session, the folder when it is named after
the workspace (`~/work/NAME` becomes `~/work/NEW`), and a repository named
after the workspace along with its worktree in every thread. It repairs
git's worktree links, renames the recipe's name and component, and moves
the Claude Code project folders under `~/.claude/projects` named after the
old paths, so threads resume their sessions and keep their memory. A
workspace with databases is refused for now, since its Postgres container
and volume carry its name.
Configure hosts as `[hosts.NAME]` tables (`examples/lzr.toml`): `ssh` is
how a box is reached and is left out for this machine. Without the table
there is one host, this machine, `local`. `n` jumps to the next window
that needs you. A box that is turned off is `lzr host off NAME` (or
`host.power` in the palette): lzr stops dialing it and neither lists it
nor warns that it is unreachable, until `lzr host on NAME`; `lzr host`
lists which are off. The choice is kept beside the socket, not in
`lzr.toml`.

Upgrading from before 2026-10-31: `[environments.NAME]` is now
`[hosts.NAME]` and its `host =` is `ssh =`; `[remote] host` is
`[hosts.box] ssh =`; `$LZR_ENV` is `$LZR_HOST`; `[keys] env.toggle` is
`host.toggle`. The old spellings still load, each with one line on
stderr saying what to rename. The CLI now defaults to this machine where
it used to default to the box. `lzr new` makes a workspace, not a
repository window under `main`; `lzr thread new -p` is `-r`. For a blank
start on a laptop, drop `session` from its `[hosts.local]` and kill the
old `main` session on `tmux -L lzr`; the threads under `~/threads` keep
working, and new ones go under their workspace's folder.

## Agent CLI updates

`lzr updates` shows installed and available versions of Claude Code and
Codex on the selected host. Use `-a` to check all enabled hosts, `--json`
for scripts, and `--refresh` to bypass the cache. An unknown release is
shown as `-` with a reason. The TUI counts updates in the footer and pins
the versions and commands in `m` or `!`. They never enter the attention
queue or take the keys.

To install from the TUI, select a row on the host, press `:` and type
`update`. **Check for updates** refreshes that host immediately.
**Update agent CLI** lets you pick an available update, and **Update all
agent CLIs** offers every supported update on that host. Both show the
host and version changes before you confirm with `y` (then Enter if the
question is in the footer). Esc cancels. Installation runs in the
background. The notices refresh when it finishes, and `m` shows the
result for each tool.

```
lzr updates -a
lzr update codex
LZR_HOST=box lzr update claude
LZR_HOST=box lzr update --all
```

`--all` covers both supported tools on **one host**. Each update checks
again, runs the CLI's own `update` command only for a newer release, then
verifies the installed version. An unsupported installation is skipped by
`--all` and reported as an error if named explicitly. lzr never sends
keys to a pane or restarts agents to pick up a new version.

Each supervisor checks on demand and shares its results across desks for
six hours, retrying unknown versions after fifteen minutes. The TUI reads
that cache every five minutes. Checks run independently of launch and resume.
They use the host's home directory and PATH. Only direct `claude` and
`codex` profiles without profile environment overrides participate.
Shell commands, wrappers, other profile names and container copies are
outside the scope of these checks.

- **Codex** uses the Homebrew cask feed for a recognized cask and the npm
  release feed otherwise. `codex update` chooses its own installation
  method. The default launch and resume commands keep `--no-daemon` and
  add `-c check_for_update_on_startup=false` to avoid the startup prompt.
  An existing `[profiles.codex]` replaces the defaults. Copy both command
  lines from [the example](../examples/lzr.toml) to opt in there.
- **Claude Code** keeps its native background updater. For the native
  installation, lzr reads the user's release channel and minimum version
  and checks Claude's release feed. `lzr update claude` can request the
  update immediately. For recognized Homebrew and npm installations,
  lzr checks the package feed and leaves installation to the package manager.

## For agents: the guide and MCP

`lzr --agent` is the guide for a coding agent: the words, the states, how to
talk to another agent, the thread commands, and what the person sees in the
TUI. `lzr help` prints it first when Claude Code, Codex, or an agent lzr
started runs it (`lzr help --human` for the plain list), and the context a
session gets at its start points at it.

`lzr mcp` is lzr as an MCP server on stdio. Its tools are `guide`, `ls`,
`attention`, `show`, `peek`, `log`, `send`, `interrupt`, `thread_new`,
`launch`, `thread_show`, `thread_diff`, `thread_files`, and `open`; each
runs the lzr command of that name and returns what it printed, and the guide
is the server's instructions. `thread_new` without a workspace opens the
thread in the caller's own. Commands that destroy or publish (settle,
archive, kill, pr) are not tools: an agent runs them with the CLI, under its
own permission prompts. Register it once per agent:

```
claude mcp add --scope user lzr -- lzr mcp          # Claude Code
codex mcp add lzr -- lzr mcp                        # Codex (or [mcp_servers.lzr] in ~/.codex/config.toml)
# Cursor: ~/.cursor/mcp.json
{"mcpServers": {"lzr": {"command": "lzr", "args": ["mcp"]}}}
```

The server talks to the host the CLI would ($LZR_HOST, else `[defaults]
host`, else this machine), as each command does.

## The list and threads

`lzr` opens as one line: a footer that says `?` and `q`. Nothing is listed
because nothing exists yet, and the keys are on the list from the start;
there is no prompt line. Everything that makes something opens the
launcher ([Making things, in order](#making-things-in-order)) and starts
only once its last step is answered: `workspace.new` in the palette (`:`
or `ctrl+p`) makes a workspace, `t` a thread in the workspace it asks for
(the selected card's first), and `thread.launch`, or Enter on a thread
with a shell and no agent, an agent in it. Text for an agent is typed in
its own pane: Enter puts the keys there.

The list is threads as cards, grouped by state with no headings: needs
you, working, idle, and settled, with a blank line between groups. Each
card says its own state. Settled is folded behind one line with its
count until Tab or `z` (or a click on that line) opens it. The cursor
only rests on threads. A
thread is settled only when you settle it (`x`, or `lzr thread settle`):
its windows close and its services stop, and its worktrees stay to read,
review, and push; `thread.resume`, or an agent run in it, wakes it. An
idle thread is one you still owe a prompt or a settle. A window
outside any thread is a row of its own only while it needs you or works.
A card's windows and its own services are in the panel at the right of
the desk; `l` moves the cursor into it and `h` back. A workspace has no
row: `t` asks for one, and the palette starts, stops (`workspace.stop`,
after a `y`), and forgets (`workspace.rm`) the selected card's. Enter on a
thread of a stopped workspace starts the workspace and resumes that
thread's agents in one step (`thread.resume`). Nothing lzr does deletes a
folder. Archived threads are not shown.

To put a workspace out of sight, open the palette with `:`, choose
`workspace.hide`, and pick its name. Choose `workspace.unhide` to bring
it back. The same commands work from a shell.

```
lzr workspace hide telescope
lzr workspace ls
lzr workspace unhide telescope
```

The host remembers the choice across restarts. Hiding leaves sessions,
agents, services, and files alone. It removes the workspace from both
sidebar views, the new-thread picker, the attention and review queues,
`lzr ls`, and `lzr thread ls`. Commands that name a thread or agent still
work. `lzr workspace ls` marks hidden workspaces, and `lzr ls --json`
and `lzr thread ls -a` include them.

The column is read a hundred times a day, so it carries only what changes
what you do next:

- There is no header and no group heading: the list starts on the first
  card, and the needs you group is the count. A filter says so in the footer while it is on.
- A card is the thread's workspace, its state and age, its name, its
  branch with the lines it moved against main, and a mark per window. A
  waiting card shows `◆ waiting` and its age. Press Enter to see the request
  in the agent's pane.
- Gone windows are not listed at all; `lzr ls -a` lists them and `lzr
  forget` drops them.

lzr's pane holds the list and the footer, and nothing else. There is no
second way to look at an agent: Enter on one pulls its real pane beside
lzr on the desk and puts the keys in it ([The desk](#the-desk)). A
conversation is read in a shell with `lzr log AGENT` or `lzr thread log
THREAD`, one line per entry, a subagent's lines folded under the call
that started it as one line with its name and a count (`▸ Explore · 14
entries`); `-a` prints them there instead.

An error takes no room on screen: the footer shows a red `! 2 errors`
until `!` or `m` (`view.messages`) opens the list of the last twenty
errors and flashes, newest first, with their times. An action that does
not apply says why the same way. A success is a toast over the foot of
the list, an accent bar beside its text wrapped to the pane, gone after
six seconds.

While the selected agent has an ask open, a card sits above the footer. A
permission ask shows the tool, its argument, and the answers: `1` allow,
`2` allow always, `3` deny, or `y` and `n`. It wraps in a narrow column.
`agent.send` with an `answer` types the key Claude and Codex both take
(`1`, `2`, Escape) with no Enter, and the ask is over at once: the agent
is working, or interrupted on a deny, and the keys are the list's again.
An ask answered in the pane ends with the agent's next tool, its
`PostToolUse`. Any other ask (a question with options, a dialog) is one line
with its message and "enter to answer in the pane"; Enter pulls the pane
onto the desk with the keys, and the card clears with the agent's next
report.

## Services

A workspace's folder may carry `lazersword.json`, its recipe, in the schema of
`runtime/recipes/*.json`: `components` with `source`, `setup`, `run`,
`port`, `ready`, and `env`, and the `databases` they share. `lzr workspace
new` writes a skeleton naming each repository with no `run`; a component
with a `run` is a service. A workspace without the file works as before; a
bad one is a single error naming the key. The file is the workspace's and
belongs to no repository. [services.md](services.md) is the plan and the
reasons.

- `lzr workspace up NAME [COMPONENT...]` runs each service (or the ones
  named) in a window of the workspace's session named after it, after its
  `setup`, and waits for `ready` (`--wait`). `PORT` comes from one counter
  per host starting at `[ports] base` (4000); the recipe's `port` is taken
  when free. `env` fills `${NAME}` from `~/.config/lazersword/env` on that host
  (the managed runtime reads the box's copy for a container) and
  `${DB_URL_<db>}`, `DB_HOST`, `DB_PORT`, `DB_USER`, `DB_PASSWORD` from
  the workspace's Postgres; the values reach the process and nothing
  else. The Postgres is a container `lazersword-ws-NAME-db` with the runtime's
  image and label on a named volume, or, with `[defaults] postgres` set,
  that server with the databases named `NAME_<db>`. After setup each
  database gets a `<db>_template`, the state threads clone from.
- `lzr workspace down NAME [COMPONENT...]` stops them; with none named it
  stops the Postgres too, unless a thread's copy still runs on it. `lzr
  workspace stop` stops services and Postgres with the session; `start`
  brings back the session only. `rm` removes the container and keeps the
  volume, and prints the `docker volume rm` that would drop it.
- `lzr workspace snapshot NAME` refreshes each `<db>_template` from the live
  database: the workspace's own services stop (keeping their ports),
  connections left are ended, the copy is made beside the old template and
  renamed over it, and the services come back without setup. Threads'
  copies keep running on their clones.
- `lzr thread serve THREAD [COMPONENT...]` gives a thread its own copy: the
  component's `run`, not its `setup`, in the thread's worktree, in a window
  `THREAD-COMPONENT`, on its own port, with each database its env names
  cloned as `<db>_<thread>` from the template (63 characters at most). With
  none named it serves every service the thread has a worktree for. A
  clone that exists is kept, so serving again keeps the thread's data.
  Otherwise a thread borrows the workspace's services. `lzr thread settle`
  stops its copies and keeps the clones; `lzr thread archive`, or the
  thread's directory vanishing, stops them and drops exactly the clones it
  made.
- `lzr thread pr THREAD` pushes the branch in each repository the thread
  changed and opens one draft pull request there with `gh`, titled after
  the thread, the agent's last message as the body, against the default
  branch. Run again, it pushes and keeps the URL. The URLs are on the
  thread, `↗` on its row. `lazersword workspace export --thread` stays the
  patch form.
- `lzr tunnel WORKSPACE/COMPONENT` (or `WORKSPACE/PORT`, or `THREAD` for
  every copy the thread owns) runs `ssh -L` from the configured host to a
  port here, the same one when free, until ctrl-c.
- `lzr workspace adopt NAME REPO...` makes a workspace from checkouts that
  exist on the host and clones nothing: a bare REPO is one under its
  `[paths] projects` (the box's `~/projects`), a path is one on the host.
  `main`'s windows stay where they are; new work on the stack is a thread
  in the new workspace.

A running service is a row under its workspace, or under its thread when
the thread owns it: `⇄ name :port` and `●` ready, `○` not yet, `✗` answered
once and stopped, which makes the thread `failed`. Enter attaches to its
window, which is its log. `t` tunnels it from a laptop and shows `⇢:local`
on the row; `t` again, or quitting lzr, closes it. `workspace.up`,
`workspace.down`, `workspace.snapshot`, `thread.serve`, and `thread.pr` are
in the palette with no key.

## The workspace's env

What its agents need to run with, an API key for an MCP server say, goes
in the workspace's `lazersword.json`, once for the stack and in no
worktree:

```json
"env": {"NORNS_API_KEY": "${NORNS_API_KEY}"}
```

Every window the workspace opens starts with it: the agents and shells of
its threads, their editors, and resumed agents. `${NAME}` is filled from
`~/.config/lazersword/env` on the host, as a service's env is, and
`$LAZERSWORD_WORKSPACE` is the workspace's name; the values reach the
process and nothing else. The file is read at each launch, so an edit
reaches the next agent started or resumed (`lzr resume AGENT`, `lzr thread
resume THREAD`) and running ones keep what they had. A reference with no
value stops the launch and names the key. A profile's `env` in `lzr.toml`
comes first and the workspace's wins over it; the variables lzr sets
itself, such as `LAZERSWORD_THREAD`, win over both. Managed workspaces do
not read it yet.

## Accounts

A workspace can run its agents as another login: `"account": "work"` in its
`lazersword.json` names an `[accounts.work]` table of `lzr.toml`, and
`[defaults] account` covers workspaces that name none. Claude Code and Codex
started there get `CLAUDE_CONFIG_DIR` or `CODEX_HOME` set to the account's
folder, which shares settings, hooks, skills, and transcripts with the usual
one and keeps its own login. The first agent in a new account asks you to
sign in. [accounts.md](accounts.md) has the details.

## A tmux of its own

tmux's namespace is the server socket. With `socket_name = "lzr"` under
`[tmux]`, everything lzr opens lives on `tmux -L lzr`: plain `tmux ls` does
not show it, `tmux -L lzr attach` does, and sessions on the default server
are left alone and unseen. `lzr` from a plain terminal goes there itself: it
starts the main session if needed, opens itself in a window named `lzr`, and
attaches, so full screen and `lzr back` stay on one server. From inside
another tmux server it says so and stops, since nesting servers helps
nobody; `LZR_TMUX=no` runs it there anyway. That server is lzr's to style:
the status line is off, since lzr draws its own header and footer, the mouse
is on, and prefix plus the return key runs `lzr back`; a handoff session is
the one place a status line appears, naming the window and the way back.
`style = false` under `[tmux]` leaves the server as your tmux.conf made it.
On the box the default server is lzr's, so nothing is set there.

## Managing windows

A workspace's windows are tmux windows, and lzr opens, renames, moves and
closes them: `shell.new`, in the palette, opens a shell named `shell`, asking nothing, in
the selected thread's worktree or else the selected workspace's folder
(`shell2` when the name is taken; in a thread, `<thread>/shell-2`
beside the thread's own), `e` renames, `[` and `]` swap the
window with its neighbour, and `D` closes it after a `y`. `s` on a
thread is its own shell, one window `<thread>/shell` in its first worktree,
the same one `t` opens: opened when it is missing, pulled onto the desk
with the keys every time, so the tests you run before shipping run beside
the agent. When the thread owns services (`lzr thread serve`) the shell
starts with what they were given: `PORT_<COMPONENT>` for each, `PORT`
when there is one, the `DB_*` settings, `DB_URL_<db>` for each clone, and
the components' own env. A shell opened before the services keeps the
environment it had. `v` on a thread is its editor, one window
`<thread>/editor` running your own Neovim in the same worktree, opened and
pulled the same way; it is a shell to lzr, and quitting it closes its pane.
`lzr open FILE[:LINE]` shows a file in it, from a shell or from an agent, and
`lzr note FILE[:LINE[-END]] TEXT`, which `<leader>a` in the editor runs on the
selection, sends a line about that place to the thread's agent
([editor.md](editor.md)). Agents come only from threads: `thread.launch` on one, or
Enter on one with no agent (Making things, in order, below); `lzr launch NAME -w main` is
the one way to open an agent outside a thread, on the box's `main`. The
list keeps the order windows were made in, so `[` and `]` move a window
in its tmux session and not its row. The CLI has the same verbs: `lzr launch`, `lzr rename`, `lzr
move` and `lzr kill`.

## What else it shows

A window counts as running an agent when a profile's command is found among
the processes on its pane's tty, which is how Claude Code's native install,
whose binary is named after its version, is recognised. A window whose
profile has no command (a shell, an editor) is a shell to lzr: its row has
no state, and Enter pulls its pane like an agent's.

## The keyboard

Navigate mode is the overview. The footer names `?` and `q`, and up to
three keys that matter for the selected row, chosen as help chooses:
the action applies now and that key reaches it here, on one line at 48
columns; a fresh flash takes their room, and while the footer asks
something they are not named. `?` shows the keys that apply, in a
tmux popup centred over lzr's window as wide as the terminal allows (lzr's
own pager: `j` `k` and space scroll, `q` or `esc` close; drawn in lzr's
pane under `LZR_TMUX=no` or where the popup cannot open). `:` or `ctrl+p`
opens the palette in the same popup, with the same fallback: the filter
line on top, the matches below, up and down to move, Enter runs, `esc`
closes. Blank it lists what applies, as help does; typing finds every
action by name or id, and one that does not apply says why. A key that
waits for a second one (`g`, for `g g`) shows in the footer what may
follow it and what each does.

The keys are few: Enter goes into a pane (Esc there interrupts an
agent), the desk follows the cursor, and everything else is in the
palette by its id, where `[keys]` in lzr.toml can bind it.

| key            | action                                                   |
|----------------|----------------------------------------------------------|
| `j` `k`        | move (headers are skipped); `g g` `G` top and bottom; `ctrl+d` `ctrl+u` a page |
| `enter`        | on an agent, a shell, or a thread with an agent, put the keys in its real pane on the desk, pulled first if the cursor's rest has not brought it yet (attach where it cannot be pulled: outside tmux, or inside this machine's container); on a thread with no window, resume it; on a planned thread, start it; on a service row, attach to its window, which is its log; on a stopped workspace, start it |
| `n`            | next thread that needs you, then next window outside a thread; inside tmux its pane comes onto the desk; threads in review are `r`'s |
| `r`            | next thread in review: inside tmux its agent comes onto the desk and its diff opens beside it |
| `d`            | the thread's diff in a pane on the desk, since you last reviewed it; `thread.comment` and `thread.hold` are in the palette |
| `e`            | the thread's files, the ones its agents touched last on top, then the rest of its diff; the one picked opens in your editor (`[defaults] editor`, else `$VISUAL`/`$EDITOR`) in a popup, in its worktree, on its host; quit it and you are back |
| `x`            | settle the thread, after a y that names it: its windows close and its services stop, its worktrees stay; on a settled thread, archive it: its worktrees go, its branch stays |
| `1` `2` `3`, `y` `n` | answer an open permission ask (shown above the footer); `y` and `n` only while one is open |
| `tab`, `z`     | show or hide the settled threads |
| `t`            | a new thread, in one form: the prompt, and under it the workspace (the selected thread's), on main its projects, the model, the thinking level and plan mode, each filled in (the model and thinking level chosen last, the selected thread's profile); tab and ←/→ change them, alt+w alt+m alt+e alt+p from anywhere, enter starts it; the name comes from the prompt. Without a popup, the same one step at a time |
| `s`            | the thread's shell, `<thread>/shell` in its first worktree, onto the desk with the keys in it; opened first when it has none, with the ports and database URLs of the services the thread owns (`thread.shell`, `lzr thread shell THREAD`); into the drawer's live shell when that shows it |
| `v`            | the thread's editor, `<thread>/editor`: your Neovim in its first worktree, onto the desk with the keys in it; opened first when it is not running (`thread.editor`, `lzr thread editor THREAD`). `<leader>a` there sends a note about the selection to the thread's agent, and `lzr open FILE:LINE` shows a file in it. See [editor.md](editor.md) |
| `/`            | filter by workspace, thread, agent, state, directory      |
| `\|` `_`       | open or fold the panel (folded at first); fold or open the drawer, the thread's live shell under the stage |
| `w`            | fold lzr's pane to a strip seven cells wide, for a narrow screen: a thread is one line, its state's mark (`◆` waiting, `●` working, `»` review, `○` idle) and the first letters of its name; `w` again brings it back; remembered |
| `W`            | group the list by workspace: a stack per workspace under a heading that counts its cards (`◆` need you, `●` working, `○` idle), stacks in alphabetical order with what needs you on top of each stack; settled stays at the bottom; `W` again goes back to by state; remembered |
| `space`        | grouped by workspace, fold the selected thread's stack to the cards that need you, or open it; a click on a stack's heading does the same. A folded stack's heading takes the cursor, so one folded to nothing can still be reached; `space` or `enter` there opens it |
| `J` `K`        | grouped by workspace, jump to the next stack's first thread, or back to the top of this stack and then the previous one; a folded stack's heading counts as its first |
| `l` `h`        | into the panel and back                                   |
| `:` `ctrl+p`, `?` | the palette; help                                     |
| `q`            | quit; agents keep running. From a terminal lzr opened its tmux in, quitting also leaves that tmux, so you are back where you started; a client attached by hand stays |

In the palette only: `agent.focus` (attach: hand this whole terminal to
the agent's pane; on the desk, zoom it), `agent.last`, `agent.interrupt`,
`agent.ack`, `desk.pull` and `desk.release` (pin a pane on the desk so it
stays through selection changes and Enter, and give it back),
`agent.resume`, `thread.launch` (a new agent in the thread, in the
launcher), `workspace.new` (in the launcher: its name, then its
repositories), `window.close`, `window.rename`, `window.move_up` and
`window.move_down`,
`service.tunnel` (on a service or listener row on a box, tunnel its port
here, and again closes it), `open.dir`, `view.refresh`, and every
`workspace.*`, `thread.resume`, `thread.serve`, `thread.pr`, and
`view.attention`.

There is no pane mirror, no conversation panel, and the supervisor has
no screen stream: an agent is its own pane, on the desk or attached. The
input box, its menus, and `AskUserQuestion`'s options are answered there. Settling or archiving a thread from the TUI asks first, naming the
thread, and runs `thread.settle` or `thread.archive`. A yes-or-no question
(settle, archive, close, stop, forget) opens in
a small popup over the desk, `y` or `n`, and on the footer line where no
popup can open.

Attach mode, `f`, hands your whole terminal to the agent's real pane
for when you want scrollback, copy mode, or the full width. `prefix g`
comes back to lzr. That binding
lives in the lazersword block of `tmux.conf` and runs `lzr back '#{client_tty}'`;
when lzr is not running it falls back to tmux's last window.

## The desk

Inside tmux, lzr's window is a desk ([desk.md](desk.md) has the plan and
the reasoning). The pane of what the cursor is on comes into the window
beside lzr with `join-pane`, and `break-pane` gives it back.
The pane keeps its id, so its hooks keep reporting, and two pane options
(`@eg_home`, `@eg_name`) remember the session and window name it returns
to. lzr's window always holds two panes: lzr at `[tmux] desk_width` (48
columns) on the left, and the stage on the right, so nothing moves when
a pane comes or goes. With nothing on the desk the stage is a blank
placeholder, `lzr stage`, which draws nothing, takes no keys, and is
marked `@eg_stage` so the list never shows it. A pull swaps the pane into
the stage's place and size and the placeholder goes; a pinned pane and
a following one stack in the stage's column and are spread evenly; the
last pane to leave, by release, kill, `desk.clear`, or its pager or ssh
ending, leaves the placeholder where it was. lzr's width is the same
before the first pull and after the last release. From a plain terminal
lzr's window opens with the stage already beside it; inside a window of
its own lzr makes the stage on its first draw; a window it shares with
panes it did not make stays as it is, and pulls there split beside lzr as
before. Quitting lzr takes the placeholder with it, a placeholder whose lzr
died goes at the supervisor's next poll, and one closed by hand comes
back then. After that the layout is yours: prefix and arrows, the mouse,
zoom, any tmux layout. lzr never reapplies one. `w` folds lzr's own pane
to a column as wide as the list's names (24 columns at least,
`desk_width` at most) and back to the width it had, with `resize-pane`,
and the stage takes what lzr gives up; the choice is kept in `tui.json`
beside the socket.

Each pulled pane shows its name and state along its top border
(`api  waiting !`), written by the supervisor as the agent reports.
`enter` on a shell or a question puts the keys in the pane; `prefix g`
brings them back to lzr's pane, unzooming first if `f` zoomed.

A paste that lands in lzr's pane, such as a screenshot dragged from the
Mac's preview onto the terminal while the list has the keys, goes on to
the agent on the desk as a bracketed paste (`paste-buffer -p`), so Claude
Code or Codex attaches the file as if it had been dropped there. It goes
to the selection's agent when that is on the desk, else to the only agent
there; with several and none selected, lzr says so. The keys stay in lzr
and nothing is pressed after it. A box's agent is left out, since the
path names a file on this machine.

The desk follows the selection. When the cursor rests on an agent or a
shell for 100 ms, its pane takes the place and size of the unpinned pane
beside lzr and the keys stay in lzr: the one that was following becomes
the stage for a moment, in place, and the new one swaps into it, so only
the pane's content changes and the stage's column and any pins keep
their shape. A thread's row follows to its agent. A rest on a row with
nothing to show, a workspace, a host, or a folded thread, sends the
following pane back and brings the placeholder, so moving away from a
thread empties the stage; a pinned pane stays and fills the column. A
fold line, `▸ 2 shells` or `▸ 6 listening`, is passed over: the desk
keeps what it has, and Enter unfolds it. Only
a key or a click starts this, so holding `j` moves nothing, and neither
does a list that rearranges under a resting cursor. A pane that follows
acknowledges nothing, so passing a waiting agent leaves it for `n`. A
released window goes back to its place in its session, so the rows stay
where they are. `enter`
then only moves the keys to the pane already there. `p` pins: a pinned
pane stays through selection changes and `enter`, until `P` or
`desk.clear`. A diff pane is not following and stays until its pager
quits. The bar at a row's left says which: `▌` pinned, `▏` following,
`┆` still coming.

A session is never left empty: pulling the only pane of a session's only
window first opens a window named `eg-hold` there, which lzr ignores and
closes once the agent is back. Agents inside this machine's containers
cannot be pulled; `f` attaches to them as before.

A box's agent or shell pulls too, from a laptop running lzr inside tmux:
the box hands out a viewer session as it does for `f`, and this
machine's supervisor opens a pane on the desk running the same `ssh -t
BOX tmux attach …`, marked `@eg_remote` with the host, the agent's id,
and the viewer. So entering something on the box no longer takes the
whole screen. It follows the cursor the same way, marked as coming for
the second the attach takes; a cursor that moves on calls it off, or
closes the pane if it was already opening. `P` closes the pane and the box drops its viewer; an ssh
that ends by itself closes its pane, and lzr releases the viewer at its
next look (`desk.list`). Its border names it and its host. `prefix g`
inside it is the laptop's tmux, so it returns to lzr's pane as on any
desk. Quitting lzr releases every pane on its
desk, and the supervisor releases the panes of a desk whose lzr died. The
CLI has the same verbs: `lzr desk pull AGENT`, `lzr desk release AGENT`,
`lzr desk clear`, run from any pane of the desk's window.

A thread is in review when its agent has stopped, its diff against main
is not empty, and the diff moved since you last reviewed it, or when you
held it there. The supervisor reads each repository's tree after a Stop,
uncommitted and untracked files included, through a throwaway index, so
the worktree's own index is never touched. Its row says `review` (or
`held:` and the note), and the header counts it apart from what needs
you. `r` moves to the next one, pulls its agent, and opens its diff; `d`
opens the diff of the selected thread. The diff pane is a real pane on
the desk running `[defaults] pager` (delta when installed, else `less
-R`), every repository's paths under its name, from the review mark when
there is one; quitting the pager closes it, and leaving the desk closes
it too. A line typed to a thread in review is a comment: `demo/store.go:42
keep the old name` reaches the agent as `Review comment on
demo/store.go:42: keep the old name`, and the diff you saw becomes the
review mark. `:hold NOTE` keeps the thread in review with the note and
marks the diff seen; `:comment TEXT` comments from any row of the thread.
`lzr thread diff THREAD [--full]`, `lzr thread comment THREAD [FILE:LINE]
TEXT`, `lzr thread hold THREAD [NOTE]`, and `lzr desk diff THREAD` are the
same from a shell, and `lzr attention` lists the review queue under the
other.

A planned thread is a name and a prompt and nothing else yet: no
worktrees, no branch, no agent. `lzr thread new NAME -m TEXT --later`
plans one from a shell. Its card says planned, and
Enter on it (`thread.start`, or `lzr thread start THREAD`) opens it as
`thread new` would, with the repositories and profile it recorded. So
five can be written in the morning and started at the pace you can
review them. Archiving a planned thread drops it.

### Making things, in order

Every act of making opens the launcher, a popup centred over lzr's window
as the palette is (in lzr's pane, one question at a time, where no popup
can open). It asks its steps one after another, the answers so far along
its top: Enter answers a step and goes on, `esc` goes back one keeping
what was answered, and `esc` on the first closes it with nothing made. A
list narrows as you type and offers the default first; a list with one
choice answers itself and is not shown. Nothing typed as a name is ever
sent to an agent: only the step called first message is.

`workspace.new` makes a workspace in two steps: its name, then its repositories, git
URLs to clone and paths of checkouts to link in, space separated (Enter
alone starts it with one fresh repository of its name); its folder is `<[paths] work>/<name>`, and `lzr
workspace new --dir` picks another. `t` starts with a required prompt. Enter advances to the workspace
(the selected card's first; one alone is not asked), then a single model
picker showing each configured agent profile and its models, default first.
On `main` it also asks which repositories before the model. Choosing the
model creates the thread and starts its agent with the prompt in the first
worktree. Its branch and thread name come from the first three meaningful
words of the prompt, skipping common filler words and adding a numeric
suffix when the name is already in use. Naming runs locally without a
separate model call. An empty prompt makes no thread. `lzr thread new NAME` alone opens one
shell window, `<thread>/shell`, and no agent; with `-m TEXT` (or
`--profile`) it opens the agent with that brief instead.
`thread.launch` on a thread launches an agent in its first worktree in
three steps: its profile, from those configured that run an agent (the
default first; with one it is not asked); its model, from the profile's
`models` with its default first, passed to the agent as `--model` (a
profile without models asks none and passes none); and an optional first
message, which, left empty, starts the agent with no prompt. Enter on a
thread with a shell and no agent opens the same steps. `lzr launch THREAD [-p PROFILE] [-m MODEL] [-- TEXT]` is the
same, `-m` reaching the agent as `--model` before the text (without it
none is passed, and the agent's own default holds). A
window in a thread is named for what it is, `<thread>/<profile>`:
`desk-K/claude`, a second `desk-K/claude-2`, a Codex beside them
`desk-K/codex`, the shell `desk-K/shell`. The part before the slash keeps
the name unique in the session; under its thread the row reads the part
after it, `claude`, `claude 2`, `shell`. tmux's window list, `lzr ls`,
`lzr thread show`, and `lazersword status` all say the full name, and a ref is
the same shape: `desk-K/claude`, or `WORKSPACE/desk-K/claude`. A thread's
name alone still reaches its agent while it has just one. The hook file
is named for the window with `/` written `%2F` (and `%` as `%25`), so
`desk-K%2Fclaude.json` and `.beat`. A thread opened before this keeps its
windows' old names, `<thread>`, `<thread>-2`, `<thread>-sh`, until it is
reopened, and they still resolve; the box's `main` keeps naming a window
after its repository.
A thread with several agents lists each under it, its state is the worst
of them, `thread.resume` brings back every agent that had a session (or,
with none, its shell), and close ends them all. Off `main`,
`agent.launch` refuses an agent outside a thread and says how to open
one; a shell opens anywhere.

## How the handoff works

tmux has one current window per session, so two clients attached to one
session always look at the same window. lzr therefore never moves a shared
session. On focus from inside tmux it creates a private session for your
client, grouped with `main` (same windows, its own current window), selects
the agent's window there, and switches only your client into it. `lzr back`
looks your client up by tty, selects your overview window in your private
session, and switches you to it. Two people in the same agent each return
to their own overview; `main` itself never changes. When the TUI exits it
puts your client back in its original session and removes the private one.

A managed workspace runs its own tmux inside a container, with the same
one-current-window-per-session rule. For those, your private host session
gets one window running `docker exec -it CONTAINER sh -c '...'`, which
creates a private session inside the container grouped with `work`, selects
the agent's window there, and attaches to it. Two people in one workspace
therefore do not share a window inside the container either. The host tmux
consumes its own prefix first, so `prefix g` still returns you and removes
both the host wrapper and the inner session; the container's own prefix
needs `prefix prefix`. From an ordinary terminal (no `$TMUX`) lzr runs that
`docker exec` in your terminal directly, where `prefix g` (bound inside) or
`prefix d` detaches.

From an ordinary terminal with a local agent, lzr creates the grouped
session, execs `tmux attach` to it in your terminal, and `prefix g` (or
`prefix d`) brings you back; the session is removed when you return.

## State and attention

Activity comes from the agent. `lazersword-notify`, the Claude Code hook, writes
`events/<window>.json` and now also pushes the same event to the supervisor's
socket, with a half-second limit and silence on failure, so the hook never
slows Claude. The supervisor reads the files too, inside containers as well,
and drops duplicates by (workspace, window, time, event). A late event is
kept as history but never moves an agent backwards. `PostToolUse` is a
heartbeat, not an event: the hook writes the time to `events/<window>.beat`,
the supervisor reads it on the same poll, and it counts as a hook event for
the stuck rule below and nowhere else. It leaves no event row, state,
attention, or line in `lzr log`.

Subagents (Claude Code's `Agent` tool) are counted, not listed. The hook
listens to `SubagentStart` and `SubagentStop`, and an event that carries an
`agent_id` belongs to that child: it is history and a count, and never
moves its agent, with one exception. A child that asks for permission
shows its prompt in the agent's own TUI, so its `PermissionRequest` makes
the agent `waiting`, with the tool the child wants. A child's tool call is
its agent's heartbeat. A `Stop` whose `background_tasks` lists a running
subagent leaves the agent `working` and raises no attention, since the turn
is not over: the child hands back as a new prompt, and the `Stop` after
that has an empty list. `lzr ls` and the TUI say `working · 2 sub`; `lazersword
status` says `working`. Background shells are in the same list, counted
apart (`lzr show`), and never hold the agent: a subagent hands back, a dev
server may never end. The hook keeps the count in the window's state file
(`subagents`, `subagents_failed`, `shells`) from `Stop`'s list, which is
the truth about what still runs, and from the starts and stops between.
Claude Code's own prompt-suggestion helper, a `SubagentStop` with
`agent_type` `""`, is ignored. None of these fields is promised by Claude
Code: a payload without them is read as before, and `lzr hooks` and `lazersword
doctor` print the version the payloads were checked against (2.1.340) and
the one installed.

A turn that dies on an API error fires `StopFailure` and no `Stop`. The
agent is `failed` at that moment, with the error value and the message as
its reason ("server_error: API Error: 529 Overloaded…"), and raises
attention. A child's `StopFailure` fails only the child: the agent carries
on, nothing is raised, and the count says it until the turn is over
(`working · 2 sub, 1 failed`). For an agent whose settings lack the hook,
the supervisor's transcript tailer does the same from the session file: an
`isApiErrorMessage` entry that is the last thing a working agent wrote
fails it, with source `transcript`. Subagent counts are specific to
Claude Code. [Pi](#pi) also reports turn failures through `StopFailure`.

rude reports through the same hook. `lzr hooks`, on a machine with
`~/.rude`, installs `~/.rude/lazersword.ts`, an extension that hands
`lazersword-notify` a Claude-shaped event when a session starts, a prompt goes
in, a turn ends, a tool runs (the heartbeat), and rude exits; it writes an
`init.ts` that loads it where there is none or only the empty one, and
otherwise names the line to add. rude never asks before a tool runs, so it
is never `waiting`. Its profile is not shipped; `examples/lzr.toml` has it.

Codex reports through the same hook too: it sends Claude Code's events in
Claude Code's shape, without Notification, so a Codex window is `waiting`
only at a PermissionRequest. The profile runs `codex --no-daemon`: Codex
otherwise runs its turns and hooks in a shared background server that has
the environment of whichever pane started it, so the hook could not name
its window. `lzr hooks`, on a machine with `~/.codex` (or
`$CODEX_HOME`), adds `lazersword-notify` to its `hooks.json` and records each
entry as trusted in `config.toml` (`[hooks.state."<file>:<event>:<i>:<j>"]
trusted_hash`, Codex's hash of the entry), so Codex runs it without the
startup review that would hold an agent launched with a brief. Only lzr's
entries are trusted; a state the user set is kept, and if Codex changes
its hash it asks once, as it would have. Launching Codex in a thread also
appends `[projects."<worktree>"] trust_level = "trusted"` to `config.toml`
unless the folder has a table already, for the same reason Claude Code's
trust is written. `lazersword apply` runs `lzr hooks` where Codex, Pi or rude is used.

Process health comes from tmux: `live` when pane 0 runs something other than
a shell, `shell` when it sits at a shell prompt (a plain terminal window, or
an agent that exited back to one, which the hook history tells apart),
`exited` when the pane's command ended and the pane was kept, `gone` when
the window is not there. A shell window is usable like an agent: `i` or a
click types into it. A missing window means the session disappeared, not
that work succeeded; lzr shows `gone` and `unknown`.

`lzr launch` starts the profile with `exec` and `remain-on-exit`, so tmux
reports the agent's own command and a crash leaves its last screen in a dead
pane. `lzr resume` restarts it in that pane. (A command started behind a
wrapper shell, as `lazersword new` does today, shows up as `bash`.)

An agent's state is only as good as its last report. Agents without fresh
hook evidence show `unknown` (no hook has ever reported for that window) or
`working?` (a report that is older than `stale_after`). `waiting` means the
agent reported it is waiting for input of some kind: a question, a
permission ask, or a dialog such as the first-run theme picker. lzr presents
it as needing attention and leaves what kind to the agent's own screen.
Each observation records its source and time. `lzr ls` marks
`working?` when a working report is older than `stale_after`, and
`state~` when the state is inferred from tmux rather than reported. A
crash or a hang ends a turn with no hook at all, so the agent's last word
stays "working": a live agent working with no hook event for
`[supervisor] stuck_after` (20 minutes; `0s` turns it off) becomes
`failed`, with "no event for 20m" as its message and a `stuck` event in its
history, and its next event, whatever it is, replaces that. The clock, and
the `working?` mark, pause while the agent's last `Stop` listed a running
subagent, since a child inside a long tool call sends nothing; they start
again when that count changes. Attention
means `waiting` (a question or permission is open), `failed` (the process
left mid-turn, the turn died on an API error, or the agent is stuck),
`completed` (a Stop that ended the turn since you last
acknowledged), or `exited`. Focusing or `a` acknowledges
it; a new report raises it again.

## Waiting for an agent

`lzr wait AGENT [--until STATE[,STATE...]] [--timeout DUR] [--json]` blocks
until the agent is in one of the states and prints the state, or with
`--json` the agent's record as `agent.get` gives it. It is for an agent
that directs others, in place of a loop around `lzr peek`. Without
`--until` it waits for the agent to stop working: `idle`, `waiting`,
`failed`, `done`, or `interrupted`. `unknown`, an agent that has not
reported yet, is not one of them, so a wait on an agent just launched holds
until its first turn ends; `--until` may name it, or `working`. The
activity decides, so `working · 2 sub` is working, and so is `working?`.

It exits 0 when the state is reached, 2 when `--timeout` (a Go duration:
`90s`, `10m`) passes first, printing the state the agent is in, and 3 when
the agent is gone: no such agent, its record was dropped, its window
closed, or its process ended in a state that was not waited for (a clean
exit to the shell; a turn that died there is `failed`). Any other error is
1. Without `--timeout` it waits for as long as it takes.

It subscribes to the supervisor's events and returns on the
`agent.changed` that carries the state, and asks `agent.get` again every 5
seconds, since a state that changes with the clock alone publishes
nothing; if the subscription fails it polls every second. `lzr send` does
not move an agent to `working`; its own hook does, a moment later. After a
send, wait for the turn to start and then for it to end:
`lzr wait AGENT --until working --timeout 15s; lzr wait AGENT`.

## Interrupting

`lzr interrupt` sends the profile's interrupt key to the agent's pane and
nothing else: no signal to the shell, the window, or the container. For
Claude Code the key is Escape, checked on the box on 2026-10-30: during a
turn it stops the turn ("Interrupted · What should Claude do instead?"); at
a permission prompt it cancels that tool call and the prompt is gone (a
later "1" is a new message, not an answer); at an idle prompt it does
nothing; at the first-run theme picker it does nothing. Claude Code fires no
Stop hook after a cancelled permission prompt, so lzr records its own
observation, `interrupted` with source `lzr`, acknowledges the attention, and
lets the agent's next hook report replace it. Profiles for agents that stop
on Ctrl-C set `interrupt = ["C-c"]`.

`lzr kill AGENT` closes an agent's window, `lzr rename AGENT NAME` renames
it, and `lzr move AGENT DELTA` moves it along its session. `lzr forget AGENT`
drops the record of an agent whose window is gone; live agents cannot be
forgotten. `lzr reset AGENT` discards an agent's recorded
state when an operator knows it is wrong; it shows `unknown` (source `lzr`)
until the agent's next report.

## Stale clients

A tty path is reused by the next terminal. When a client vanishes without
the TUI's `client.leave` (a dropped SSH session, a killed terminal) the
supervisor removes its record once no tmux client holds that tty, and kills
private `eg-*` sessions that have had no client for 90 seconds, on the host
and inside containers. A new client that gets the same tty starts from
where it actually is; nothing from the old record is applied to it.

## Protocol

Version 1, newline-delimited JSON over the Unix socket. A request is
`{"v":1,"id":"7","method":"agent.focus","params":{...}}`; the response has
the same id and either `result` or `error: {code, message}`. Codes are
`bad_request`, `not_found`, `unavailable`, `tmux`, `internal`.
`events.subscribe {since}` turns the connection into a stream of
`{"v":1,"event":{"seq":n,"type":"agent.changed",...}}` lines; sequence
numbers step by one, and a `resync` event (or a `since` older than the
server's ring) means "call `state` again". A slow client gets a `resync`
marker, never a stalled supervisor. Event types are `agent.changed`,
`agent.removed`, `workspace.changed` (the workspace with its folder as
`location` and `running`), `workspace.removed`, `thread.changed`,
`thread.removed`, `transcript` (new entries of one agent's conversation, for a client that read it),
`extras`, and `resync`. Methods: `state`, `harness.updates {refresh}`,
`harness.update` (with `{profile}` or `{"all":true}`), `agent.get`, `agent.history`,
`agent.launch`, `agent.focus` (an agent, or `{workspace, window}` for a service's window), `desk.pull`, `desk.release`,
`desk.clear`, `desk.list` (the box agents on the caller's desk), `focus.release`, `client.back`,
`client.leave`, `agent.interrupt`, `agent.send`, `agent.peek`, `agent.ack`,
`agent.reset`, `agent.forget`, `window.kill`, `window.rename`,
`window.move`, `workspace.new {name, dir, repos}`, `workspace.start`,
`workspace.stop`, `workspace.hide`, `workspace.unhide`, `workspace.rm` (each `{workspace}`; `rm` answers with
the kept `volume`), `workspace.up`,
`workspace.down`, `workspace.snapshot`, `thread.new`, `thread.settle`, `thread.archive` (`thread.close`, its
old name, still answers),
`thread.resume`, `thread.start`, `thread.serve {thread, components, wait}`, `thread.pr`,
`thread.list`, `thread.diff`, `thread.comment`, `thread.hold`,
`desk.diff`, `transcript.read`,
`event.report`, `reconcile`, `ping`, `daemon.stop`. `workspace.create` is
gone and answers `bad_request` naming `workspace.new`.
Agents are addressed by id, `workspace/name`, or a unique name. Nothing
streams a rendered pane; `agent.peek` is a one-shot capture, and a live
view is an attach.

## Tests

```
go test ./...                                   # unit + tmux integration (private -L servers)
python3 -m unittest discover -s tests           # the existing lazersword tests, hook included
```

The integration tests start private tmux servers named `eg-test-*`, launch
real processes, interrupt them, restart the supervisor over the same
database, and attach two real clients through `tests/ptyclient.py` to prove
each returns to its own overview. Each server's name carries the test
process's pid, so two runs on one host leave each other alone, and a test
waits for a pane's command to land rather than sleeping. With Docker and
`postgres:16-alpine` present, the services tests run throwaway Postgres
containers labelled `dev.lazersword.workspace` and remove them. They never
touch session `main` on the default server.

## Limits

- The supervisor puts the hook into every ready workspace container once
  per run, so a Claude started there by any means reports state after its
  next restart.
- Launching inside a managed workspace was exercised with a synthetic
  hook-reporting agent (arguments, working directory, hook reporting, exit,
  resume, supervisor restart). Claude itself is not logged in inside the
  containers yet, so `lazersword workspace claude NAME` remains the path for a
  real Claude there.
- Screen matching as a state fallback is not implemented; an agent with no
  hooks shows `unknown` with its process health.
- Reports arriving in the same second with the same event name collapse into
  one.
- Inside a container only the file path reaches the supervisor, and a file
  holds the window's latest event, so events closer together than the
  container poll (6s) are not all recorded; the latest state is.
- The hook records which tmux server it ran on; the supervisor ignores
  events from any server but its own.

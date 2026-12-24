# Changelog

What a person using lzr would notice, one entry per week, newest first.
The week of 2026-11-02 had no changes to lzr and has no entry.

## Week of 2026-12-21

- A new thread starts from origin's default branch, not from whatever the workspace's checkout has out. A workspace whose linked checkout was moved or renamed now says so when you open a thread, instead of making an empty repository in its place.
- `lzr wait AGENT` blocks until the agent stops working and prints its state, so an agent directing others no longer polls `lzr peek`. `--until waiting,failed` picks the states and `--timeout 10m` bounds it; it exits 2 on a timeout and 3 when the agent is gone.
- `lzr --agent` is a guide to lzr for coding agents: the words, the states, how to talk to another agent, the thread commands, and what the person sees in the TUI. `lzr help` prints it first when Claude Code, Codex, or an agent lzr started runs it, and a new session is told to read it.
- `lzr mcp` is lzr as an MCP server, so Claude Code, Codex, and Cursor can list agents, read and type to them, and open threads as tools. See "For agents" in docs/lzr.md.
- A workspace can give its agents environment variables: `"env"` in its `lazersword.json`, with `${NAME}` filled from `~/.config/lazersword/env`. Every agent and shell in the workspace's threads starts with them; one already running picks them up when it is resumed.
- `v` on a thread opens its editor on the desk: your own Neovim, in the thread's worktree, beside its agent. `<leader>a` there sends a note about the selected lines to the agent, and `lzr open FILE:LINE` shows a file in it. See docs/editor.md.

## Week of 2026-12-14

- A workspace can run its agents as another Claude or Codex login: name accounts in `lzr.toml` and pick one with `"account"` in the workspace's `lazersword.json`, or set a default. See docs/accounts.md.
- `t` opens one form for a new thread: write the prompt, and change the workspace, model, thinking level, or plan mode under it. Each starts filled in from the selected thread and your last choices.
- egdir is lazersword, and `eg` is `lzr`. Config is `~/.config/lazersword/lzr.toml` and state `~/.local/state/lazersword`; the first run moves the old ones and leaves links. `eg`, `egdir`, and `$EG_*` keep working for now.

## Week of 2026-11-16

- The list is threads by state, and nothing else. There are fewer keys.
- The drawer under the stage is the thread's live shell, and there is no prompt line.
- A new thread asks for its agent and a first message.
- The panel shows the thread's pull requests. Folded, it says how far each agent has got and what it is doing.
- A thread can be settled, then archived.
- Flashes are toasts. `m` opens the messages, and the footer counts new errors. An unreachable host's reason goes to the messages.
- The claude profile offers Sonnet and Haiku as well.

## Week of 2026-11-09

- A workspace names its services in `lazersword.json`. `lzr workspace up` runs them and the workspace's Postgres, each on its own port.
- A thread can run its own copy of a service, on its own port and its own copy of the database. Closing the thread stops it and drops the copy.
- `lzr thread pr` pushes a thread's branch and opens a draft pull request for each repository it changed.
- `t` on a service, or `lzr tunnel`, carries its port to the laptop.
- `lzr workspace adopt` makes a workspace from checkouts already on the box.
- Inside tmux, lzr's window is a desk. `n` pulls the agent that needs you beside the list, as its real pane.
- A thread whose agent stopped with new changes waits for review. `r` brings it up with its diff, and you can comment on it or hold it.
- `lzr thread new --later` plans a thread to start when you are ready. A subagent's lines fold under the call that started it.
- The desk is lzr's only mode, and it follows the selection. Enter replaces the pane on the desk, and `p` pins one beside it.
- The stage sits beside lzr, so lzr's width never moves. It empties on a row with nothing to show.
- `?` opens help and the palette in a tmux popup over the whole window. The footer names the keys for the selected row.
- An agent that is stuck fails. A tool-use heartbeat keeps a busy agent from reading as stuck.
- Making something opens the launcher, step by step. A launch takes a model from the profile.
- `L` groups the list by state, with threads as cards. A panel at the right of the desk shows the selected thread, and `|` folds it to a strip.
- The count of what needs you pings when it grows.

## Week of 2026-10-26

Including the first commits, on 2026-10-25.

- lazersword began: a Linux box at home that hosts coding agents in tmux and configures itself from its own repository.
- `lazersword status`, `tail`, and `send` read and drive any agent window on the box. Each agent's state comes from its own hooks.
- `lzr` arrived: a Go harness and screen that lists agents on the laptop and the box. Enter hands you the real pane.
- Work is organized in threads: a branch with a worktree per repository, and an agent. `lzr thread new` opens one in seconds.
- The panel shows the agent's conversation from its transcript, not a copy of its screen.
- Machines are now hosts. A workspace is a folder of repositories with a tmux session of its name.
- lzr opens to a blank prompt. Type a folder or a git URL to make a workspace, then a sentence to start a thread.

# The editor: the plan

Status: a first slice is built, 2026-12-21, as a test to live with for a
week before anything more is decided. It is the thread's editor on the
desk and the two verbs between it and the agent. What it deliberately
leaves out is under "Not yet". Terms are in [GLOSSARY.md](../GLOSSARY.md);
the desk is in [desk.md](desk.md).

## Principles

Anson's, 2026-12-21. Everything below answers to these.

- Code is mostly read and rarely written anymore.
- Even then, it is mostly read by AIs.
- The editing a person still does is configuration, prose, comments,
  design docs, commit messages, and code review comments.
- Modal editing, as in Neovim, and extensibility, as in Emacs, are what
  make an editor worth living in. Both editors bend to their owner.
- Do not reinvent a wheel a hundred thousand people have worked on.
- The best experience available, at all times.

## What follows from them

**lzr does not grow an editor.** The writing left to a person is short
text, and Neovim already does it better than anything lzr would write.
Reading code well needs highlighting, jump to definition, and search, and
Neovim has those too. This is [direction.md](direction.md)'s rule again:
lzr never redraws what something else already has. tmux has the
terminals; Neovim has the text.

**The editor is the person's own.** Their config, their plugins, their
keys. lzr adds a socket to listen on and one file sourced after their
config. Nothing is installed into the editor and nothing in it is
replaced.

**lzr owns the state; the editor shows it.** Which thread a file belongs
to, where that thread's editor listens, which agent a note goes to and
how it is worded are lzr's. The editor knows a file, two line numbers,
and a sentence. That keeps the plugin small enough to rewrite for another
editor, and keeps the answer to "which agent?" in one place.

**The seam is the CLI.** Two verbs, one each way, both taking
`FILE[:LINE]`. Anything that can run a command can use them: the plugin,
a shell, an agent, another editor.

What is worth building, later, is the part nobody has: a surface for
reading an agent's work and answering it. That is a layer in the editor,
as magit is a layer in Emacs, not a new editor.

## Built

### The thread's editor

`v` on a thread, or on any window of one, opens the thread's editor and
puts the keys in it: Neovim in the thread's first worktree, in a window
named `<thread>/editor`, pulled onto the desk beside the agent. It is the
thread's shell again with a different program: opened when it is missing,
found after that, one per thread. `lzr thread editor THREAD` is the same
from a shell.

- It is a shell to lzr, not an agent. Its row has no state, a thread's
  name never means it where an agent is asked for, and `lzr send THREAD`
  does not type into it.
- Quitting it closes its pane. `v` opens a fresh one.
- It starts as `nvim --listen SOCKET -c "luafile PLUGIN"`. The socket is
  `editors/<thread id>.sock` under lzr's state folder, so a rename moves
  nothing. The plugin is written beside it, `nvim/lzr.lua`, by the lzr
  that starts the editor: the plugin and the CLI it calls are always the
  same version. `-c` runs after the person's config, so a plugin manager
  that resets the runtime path does not drop it.
- `[defaults] nvim` names the Neovim to run, a name or a path, with
  arguments of its own. It has to be Neovim, 0.10 or newer: the socket
  and the plugin are its.
- On a box the editor runs on the box, in the box's tmux, and comes onto
  the laptop's desk as any box pane does.
- A thread inside a container has no editor yet. `v` says so.

### `lzr open FILE[:LINE]`: something to the editor

Shows the file in the thread's editor at that line, in the window that
already has it, else the current one. It opens the editor if it is not
running, and does not move the desk or take the keys: an agent may call
it, and an agent should not steal the keyboard. `v` brings the pane.

The thread is `-t THREAD`, else the window's own (`$LAZERSWORD_THREAD`,
which every window of a thread has), else the open thread whose folder
holds the file. So in a thread's shell, or from its agent, `lzr open
internal/tui/files.go:111` is enough. `FILE:LINE:COLUMN`, as a compiler
prints it, works; the column is dropped.

It reaches the editor with `nvim --server SOCKET --remote-expr`, a plain
Vim expression, so it asks nothing of the plugin.

### `lzr note FILE[:LINE[-END]] TEXT...`: the editor to the agent

Sends one line to the thread's agent through its prompt:

```
Note on internal/tui/files.go:111-130, which starts `func editorArgv(cfg config.Config, dir, rel string) []string {`: this should honour $GIT_EDITOR too
```

- The file is written as the agent reads it: relative to the agent's own
  directory when it is under it, else to the thread's folder.
- `--quote` carries the first line of the selection. The agent may be
  mid-turn and the note waits its turn; by the time it is read the line
  numbers may have moved, and the quoted line finds the place again.
- It is one line because an agent's prompt takes one line. The agent has
  the file; it does not need the code pasted at it.
- It goes to the thread's first live agent, as a review comment does.
- **The review mark does not move.** `lzr thread comment` marks the diff
  you were shown as reviewed. A note is about one place in one file; it
  says nothing about the rest of the diff.

### In the editor

The plugin is one file, [internal/editor/lzr.lua](../internal/editor/lzr.lua).

- `:[range]LzrNote [text]` runs `lzr note` on those lines, and asks for
  the text when none is given.
- `<leader>a` does that on the selection, or on the current line. It is
  not set over a mapping you already have.
- Buffers reload when their file changes on disk, since the agent edits
  what you are reading.

`vim.g.lzr = { key = "<leader>n", autoread = false }` in your config
changes those; `key = false` sets no mapping. In a Neovim you started
yourself, `vim.cmd.luafile(vim.fn.expand("~/.local/state/lazersword/nvim/lzr.lua"))`
loads it, and a note finds its thread from the file.

## Not yet

Each of these waits on the week with what is built.

- **Agent to editor, properly.** The editor reloads on focus and on
  idle. lzr already hears every tool call an agent makes; it could tell
  the editor the moment a file changes, and fill the quickfix list with
  what the agent touched.
- **Review in the editor.** The thread's diff as buffers, a note per
  hunk, the notes sent as one message, and the thread marked reviewed.
  This is the layer worth building, and where the review mark belongs.
- **`e` and the editor.** `e` still opens a file in a throwaway popup.
  It may be better opening it in the thread's editor.
- **Prompts and briefs in a buffer.** The new-thread form and long
  prompts written in the editor, as files of the thread.
- **Other editors.** Nothing in the two verbs is Neovim's. The pane and
  the socket are.

## What to watch for

The risk, said before any of this was built: every rough edge between
tmux, Neovim, and the agent gets its own small fix, and the fixes never
add up to one thing. So, while using it:

- Moving the keys between the editor and the agent. It is `prefix g` to
  lzr and Enter on the other today. Is that too many keys?
- tmux's prefix and Neovim's keys in the same hand.
- Whether a note with a line and no code is enough for the agent, or it
  keeps asking what you meant.
- Whether the editor is where you end up reading the agent's work, or
  the diff pane still is.

## Files

`internal/editor` (the plugin, the editor's command line, the socket),
`internal/supervisor/thread_editor.go` (`thread.editor`, `thread.note`),
`cmd/lzr/editor.go` (`lzr open`, `lzr note`), `internal/tui` (`v`).
Tests run a fake editor where Neovim is missing and the real one where
it is installed.

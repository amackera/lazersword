# lazersword

```
 ▄▄▄       ▄▄▄▄▄  ▄▄▄▄▄
 ███       ▀▀███  ███▀█   ════════════════════════▶
 ███▄▄▄▄  ▄██▀▀▀  ███▀▄   coding agents · your iron · one terminal
 ▀▀▀▀▀▀▀  ▀▀▀▀▀▀  ▀▀▀ ▀
```

Coding agents on machines you own, from a terminal. lazersword is tmux and a Go harness called `lzr`. It runs on your laptop, and it can also drive agents on a Linux box that stays on when the laptop closes.

A **host** is a machine. A **workspace** is a folder on it holding a stack of repositories, with a tmux session of its name. A **thread** is one piece of work: a branch across those repositories, its agents, and its windows. ([GLOSSARY.md](GLOSSARY.md))

You need Go and tmux.

```
go build -o ~/.local/bin/lzr ./cmd/lzr
lzr hooks
lzr
```

That is the whole setup on a laptop. With no configuration, `lzr` has one host, this machine, and it lists the tmux sessions already running there. `lzr hooks` sets up state reporting for Claude Code, Codex, Pi and rude where they are in use. To [run Pi](docs/lzr.md#pi), start it once on the host, run `lzr hooks`, then use `lzr launch THREAD -p pi` in an existing thread.

The screen is blank: a prompt, and `?` and `q`. Type a folder or a git URL to make a workspace. Type a line on it to open a thread with an agent. Type a line on the thread to talk to the agent. Everything the screen does, `lzr ls`, `lzr thread new`, `lzr send` do from a shell or another agent.

- [docs/lzr.md](docs/lzr.md): the harness.
- [docs/box.md](docs/box.md): setting up a box.
- [AGENTS.md](AGENTS.md): what every agent on the box reads.
- [docs/editor.md](docs/editor.md): your Neovim as a thread's editor, beside its agent.
- [docs/direction.md](docs/direction.md): the terminal-first [HumanLayer](https://humanlayer.dev). Phases: [threads](docs/threads.md) and [hosts and workspaces](docs/hosts-and-workspaces.md) done, [services](docs/services.md) done; [the desk](docs/desk.md) in progress.

## Adding a box

A box is optional. It is a second host, a Linux machine reached over ssh, where agents keep working while the laptop is closed. Set one up with [docs/box.md](docs/box.md), then add it to `~/.config/lazersword/lzr.toml`:

```
[hosts.local]
[hosts.box]
ssh = "you@box.local"
session = "main"
```

The laptop's `lzr` then shows both hosts in one list. [examples/lzr.toml](examples/lzr.toml) has every setting.

## Upgrading from egdir

lazersword was egdir, and `lzr` was `eg`. The first `lzr` run moves `~/.config/egdir` (with `eg.toml` as `lzr.toml`) and `~/.local/state/egdir` to their new names and leaves a link at each old path; `$EG_*` still works where `$LZR_*` is unset. On a box, `egdir apply` once more does the same, swaps `eg-daemon` for `lzr-daemon` without touching tmux, and keeps `eg`, `egdir`, and `egdir-notify` as links to the new names. Upgrade the box before the laptop. Rebuild on a laptop with the `go build` above, and `ln -s lzr ~/.local/bin/eg` if your fingers want it.

Tests: `go vet ./... && go test ./...` and `python3 -m unittest discover -s tests -v`.

License: [MIT](LICENSE).

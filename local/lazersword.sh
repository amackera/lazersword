# source this from ~/.zshrc
LAZERSWORD_HOST=${LAZERSWORD_HOST:-${EGDIR_HOST:-lazersword}}   # ~/.ssh/config Host, written by bin/lazersword-create

# Attach to the box's tmux (creating it if needed). mosh survives sleep and roaming.
lazersword() {
  if command -v mosh >/dev/null; then
    mosh "$LAZERSWORD_HOST" -- tmux -u new -A -s main "$@"
  else
    ssh -t "$LAZERSWORD_HOST" tmux -u new -A -s main "$@"
  fi
}
lazersword-ssh() { ssh "$LAZERSWORD_HOST" "$@"; }
# Forward a port from the box: lazersword-port 3000 [local]
lazersword-port() { ssh -N -L "${2:-$1}:localhost:$1" "$LAZERSWORD_HOST"; }

# lzr, the agent TUI, drives the box from here: build it (go build -o ~/.local/bin/lzr ./cmd/lzr)
# and add a [hosts.box] table with ssh = "user@host" to ~/.config/lazersword/lzr.toml. Then `lzr`.
# Laptop tmux: prefix-g returns from an agent to the lzr overview (the laptop prefix
# swallows the box's). Add to ~/.tmux.conf:
#   bind-key g run-shell "~/.local/bin/lzr back"
# (The older suggestion, prefix-g opening the box in a window, needs another key now.)
# Laptop tmux: prefix-e opens the workspace picker in a popup (bin/lazersword-ui).
#   bind e display-popup -E -w 90% -h 85% -e LAZERSWORD_HOST=user@host "/path/to/lazersword/bin/lazersword-ui"
#   bind C-p display-popup -E -w 70% -h 60% -e LAZERSWORD_HOST=user@host "/path/to/lazersword/bin/lazersword-ui --palette"

#!/usr/bin/env bash
# Runs on the box as the user, from the ~/.lazersword checkout. Idempotent; never restarts tmux.
set -euo pipefail

# egdir became lazersword, and its CLI eg became lzr. A box set up under the old names moves
# them once, leaving a link at each old path so agents started before still report.
if [ -e ~/.config/systemd/user/eg-daemon.service ] || pgrep -f "$HOME/.local/bin/eg daemon" >/dev/null 2>&1; then
  # eg's supervisor holds the database; stop it before its state moves. lzr-daemon replaces it below.
  systemctl --user disable --now eg-daemon.service >/dev/null 2>&1 || true
  rm -f ~/.config/systemd/user/eg-daemon.service
  pkill -f "$HOME/.local/bin/eg daemon" 2>/dev/null || true
fi
migrate() { # OLD NEW: move a real directory and link OLD to it
  if [ -d "$1" ] && [ ! -L "$1" ] && [ ! -e "$2" ]; then
    mkdir -p "$(dirname "$2")" && mv "$1" "$2" && ln -s "$2" "$1" && echo "moved $1 to $2"
  fi
}
migrate ~/.egdir ~/.lazersword
migrate ~/.config/egdir ~/.config/lazersword
migrate ~/.local/state/egdir ~/.local/state/lazersword
for f in db db-wal db-shm log; do
  if [ -e ~/.local/state/lazersword/eg.$f ] && [ ! -e ~/.local/state/lazersword/lzr.$f ]; then
    mv ~/.local/state/lazersword/eg.$f ~/.local/state/lazersword/lzr.$f
  fi
done
rm -f ~/.local/state/lazersword/eg.sock ~/.local/state/lazersword/eg.sock.lock
if [ -f ~/.config/lazersword/eg.toml ] && [ ! -e ~/.config/lazersword/lzr.toml ]; then
  sed -e 's#/eg\.\(sock\|db\|log\)#/lzr.\1#g' -e 's#/egdir/#/lazersword/#g' ~/.config/lazersword/eg.toml > ~/.config/lazersword/lzr.toml
  mv ~/.config/lazersword/eg.toml ~/.config/lazersword/eg.toml.bak
fi
[ -f ~/.bashrc ] && sed -i 's#config/egdir/env#config/lazersword/env#g' ~/.bashrc

ROOT=~/.lazersword
source ~/.config/lazersword/env 2>/dev/null || true
export PATH="$HOME/.local/bin:$PATH"
mkdir -p ~/projects ~/.local/bin ~/.local/share/man/man1 ~/.local/state/lazersword/events ~/.claude ~/.config/systemd/user

# Toolchain manager, uv, Claude Code, and gh when the package manager did not provide it
command -v mise >/dev/null || curl -fsSL https://mise.run | sh
command -v uv >/dev/null || curl -LsSf https://astral.sh/uv/install.sh | sh
command -v claude >/dev/null || curl -fsSL https://claude.ai/install.sh | bash
if ! command -v gh >/dev/null; then
  gh_version=$(curl -fsSL https://api.github.com/repos/cli/cli/releases/latest | python3 -c 'import json, sys; print(json.load(sys.stdin)["tag_name"].lstrip("v"))')
  case "$(uname -m)" in x86_64) gh_arch=amd64 ;; aarch64|arm64) gh_arch=arm64 ;; *) gh_arch= ;; esac
  if [ -n "$gh_arch" ]; then
    gh_tmp=$(mktemp -d)
    curl -fsSL "https://github.com/cli/cli/releases/download/v${gh_version}/gh_${gh_version}_linux_${gh_arch}.tar.gz" | tar -xz -C "$gh_tmp"
    install -m 755 "$gh_tmp/gh_${gh_version}_linux_${gh_arch}/bin/gh" ~/.local/bin/gh
    rm -rf "$gh_tmp"
  fi
fi

grep -q 'config/lazersword/env' ~/.bashrc || cat >> ~/.bashrc <<'RC'
export PATH="$HOME/.local/bin:$PATH"
[ -f "$HOME/.config/lazersword/env" ] && source "$HOME/.config/lazersword/env"
eval "$("$HOME/.local/bin/mise" activate bash)"
RC

# git and gh
[ -n "${GIT_AUTHOR_NAME:-}" ] && git config --global user.name "$GIT_AUTHOR_NAME"
[ -n "${GIT_AUTHOR_EMAIL:-}" ] && git config --global user.email "$GIT_AUTHOR_EMAIL"
git config --global init.defaultBranch main
if [ -n "${GH_TOKEN:-}" ]; then
  gh auth status >/dev/null 2>&1 || echo "$GH_TOKEN" | gh auth login --with-token
  gh auth setup-git
fi

# The CLI, live from the checkout, with its man page and the agent guide
ln -sfn "$ROOT/box/lazersword" ~/.local/bin/lazersword
install -m 755 "$ROOT/box/lazersword-notify" ~/.local/bin/lazersword-notify
# The old names, where this box had them, still work: agents started before the rename run
# egdir-notify until they restart, and hands used to egdir keep typing it.
[ -e ~/.local/bin/egdir-notify ] && ln -sfn lazersword-notify ~/.local/bin/egdir-notify
[ -e ~/.local/bin/egdir ] && ln -sfn "$ROOT/box/lazersword" ~/.local/bin/egdir
# lzr, the agent harness (supervisor, CLI, TUI). Built from this checkout when Go is here.
if command -v go >/dev/null 2>&1; then
  (cd "$ROOT" && go build -o ~/.local/bin/lzr ./cmd/lzr) || echo "warning: lzr did not build" >&2
  [ -e ~/.local/bin/eg ] && ln -sfn lzr ~/.local/bin/eg   # eg, its name before, where the box had it
  # Codex, Pi and rude, where they are used, report their state through hooks lzr installs
  # (Codex's pre-trusted, so a Codex launched with a brief does not stop to ask).
  if [ -d "${CODEX_HOME:-$HOME/.codex}" ] || [ -d "${PI_CODING_AGENT_DIR:-$HOME/.pi/agent}" ] || [ -d ~/.rude ]; then
    ~/.local/bin/lzr hooks >/dev/null || echo "warning: lzr hooks failed; Codex, Pi or rude windows may not report state" >&2
  fi
  # Its supervisor runs as a service so agents' state is tracked
  # without anyone opening lzr. A daemon started on demand earlier gives way to it.
  cp "$ROOT/box/lzr-daemon.service" ~/.config/systemd/user/
  systemctl --user daemon-reload
  systemctl --user enable lzr-daemon.service >/dev/null
  pkill -f "$HOME/.local/bin/lzr daemon" 2>/dev/null || true
  systemctl --user restart lzr-daemon.service
else
  echo "note: go is not installed; lzr (the TUI) was not built" >&2
fi
command -v help2man >/dev/null && help2man --no-info --name 'one cloud dev box for agents' \
  --output ~/.local/share/man/man1/lazersword.1 lazersword || true

# A block of a file that lazersword owns, between marker lines; the rest of the file is the user's.
managed_block() { # file source start end
  local file=$1 source=$2 start=$3 end=$4
  touch "$file"
  if grep -qF -- "$start" "$file"; then
    awk -v s="$start" -v e="$end" -v f="$source" '
      $0==s {print; while ((getline l < f) > 0) print l; skip=1; next}
      $0==e {skip=0}
      !skip' "$file" > "$file.new" && mv "$file.new" "$file"
  else
    { echo "$start"; cat "$source"; echo "$end"; } >> "$file"
  fi
}

# Blocks written under the old name become this one's, so they are replaced rather than repeated.
for f in ~/.claude/CLAUDE.md ~/.codex/AGENTS.md ~/.tmux.conf; do
  [ -f "$f" ] && sed -i -e 's/^<!-- egdir:\(start\|end\) -->$/<!-- lazersword:\1 -->/' -e 's/^# egdir:\(start\|end\)$/# lazersword:\1/' "$f"
done

# Every Claude session on the box reads ~/.claude/CLAUDE.md; keep the lazersword section current.
managed_block ~/.claude/CLAUDE.md "$ROOT/AGENTS.md" '<!-- lazersword:start -->' '<!-- lazersword:end -->'
# Codex reads ~/.codex/AGENTS.md the same way.
mkdir -p ~/.codex
managed_block ~/.codex/AGENTS.md "$ROOT/AGENTS.md" '<!-- lazersword:start -->' '<!-- lazersword:end -->'

# tmux: a fresh box gets lazersword's tmux.conf; a box with its own keeps it, with lazersword's settings
# appended as a managed block so later lines win where they overlap.
if [ -e ~/.tmux.conf ] && ! cmp -s "$ROOT/box/tmux.conf" ~/.tmux.conf; then
  managed_block ~/.tmux.conf "$ROOT/box/tmux.conf" '# lazersword:start' '# lazersword:end'
else
  cp "$ROOT/box/tmux.conf" ~/.tmux.conf
fi
tmux source-file ~/.tmux.conf 2>/dev/null || true

# Claude settings
# First install copies the whole file; afterwards only lazersword's hooks are kept current, the rest is yours.
if [ -e ~/.claude/settings.json ]; then
  python3 - "$ROOT/box/claude/settings.json" ~/.claude/settings.json <<'PY'
import json, sys
shipped, path = sys.argv[1:]
ship = json.load(open(shipped))
hooks = ship["hooks"]
try:
    settings = json.load(open(path))
except ValueError:
    sys.exit(f"{path} is not valid JSON; lazersword's hooks were not added")
merged = {**settings, "hooks": {**settings.get("hooks", {}), **hooks}}
if "model" in ship:
    merged["model"] = ship["model"]  # the box's agents run the model lazersword ships
if merged != settings:
    json.dump(merged, open(path, "w"), indent=2)
    open(path, "a").write("\n")
PY
else
  cp "$ROOT/box/claude/settings.json" ~/.claude/settings.json
fi

# A tmux server that outlives every login. Enable, start if stopped, never restart.
# Under the old name the unit was egdir-tmux.service: it is disabled, never stopped (that would
# kill the server), and lazersword's starts the server from the next boot.
if [ -e ~/.config/systemd/user/egdir-tmux.service ]; then
  systemctl --user disable egdir-tmux.service >/dev/null 2>&1 || true
  systemctl --user is-active egdir-tmux.service >/dev/null 2>&1 || rm -f ~/.config/systemd/user/egdir-tmux.service
fi
cp "$ROOT/box/lazersword-tmux.service" ~/.config/systemd/user/
systemctl --user daemon-reload
systemctl --user enable lazersword-tmux.service >/dev/null
systemctl --user is-active lazersword-tmux.service >/dev/null || tmux has-session -t main 2>/dev/null || systemctl --user start lazersword-tmux.service

gh auth status >/dev/null 2>&1 || echo "gh is not logged in: run 'gh auth login' here"
echo "lazersword $(lazersword --version | cut -d' ' -f2) ready. Try: lazersword doctor; lazersword llms"

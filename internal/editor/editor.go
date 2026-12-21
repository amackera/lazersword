// Package editor is lzr's half of a thread's editor (docs/editor.md): the
// Neovim plugin lzr starts it with, and how lzr reaches one that is running.
// The editor is the person's own Neovim with their own config. lzr adds a
// socket to listen on and one file sourced after that config, and asks
// nothing else of it.
package editor

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

//go:embed lzr.lua
var plugin []byte

// PluginName is the plugin's file name under the directory Install is given.
const PluginName = "lzr.lua"

// Install writes the plugin under dir when it is missing or not this lzr's,
// and returns its path. Every lzr carries the plugin that speaks its CLI, so
// the two never drift apart.
func Install(dir string) (string, error) {
	path := filepath.Join(dir, PluginName)
	if have, err := os.ReadFile(path); err == nil && bytes.Equal(have, plugin) {
		return path, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, plugin, 0o644); err != nil {
		return "", err
	}
	return path, os.Rename(tmp, path)
}

// Argv is the command of a thread's editor: nvim listening on socket, the
// plugin sourced once the person's own config has loaded (-c runs after it,
// so a plugin manager that resets the runtime path does not drop it), and
// file shown at line when one is given.
func Argv(nvim []string, socket, pluginPath, file string, line int) []string {
	argv := append([]string{}, nvim...)
	argv = append(argv, "--listen", socket)
	if pluginPath != "" {
		argv = append(argv, "-c", "luafile "+fnameEscape(pluginPath))
	}
	if file != "" {
		if line > 0 {
			argv = append(argv, "+"+strconv.Itoa(line))
		}
		argv = append(argv, "--", file)
	}
	return argv
}

// fnameEscape escapes a path for an Ex command, as fnameescape() does for
// the characters a path under a home directory can hold.
func fnameEscape(path string) string {
	var b strings.Builder
	for _, r := range path {
		if strings.ContainsRune(" \t\n*?[{`$\\%#'\"|!<", r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Alive says whether an editor answers on socket.
func Alive(socket string) bool {
	c, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

// vimString is s as a Vim single-quoted string.
func vimString(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// OpenExpr is the Vim expression that shows file at line in a running
// editor: the window that already shows the file, else the current one.
// It asks nothing of the plugin, so it works in any Neovim.
func OpenExpr(file string, line int) string {
	cmds := []string{vimString("drop ") + " . fnameescape(" + vimString(file) + ")"}
	if line > 0 {
		cmds = append(cmds, vimString(fmt.Sprintf("call cursor(%d, 1)", line)), vimString("normal! zz"))
	}
	return "execute([" + strings.Join(cmds, ", ") + "])"
}

// Open shows file at line in the editor listening on socket.
func Open(ctx context.Context, nvim []string, socket, file string, line int) error {
	if len(nvim) == 0 {
		return fmt.Errorf("no editor command")
	}
	argv := append(append([]string{}, nvim[1:]...), "--server", socket, "--remote-expr", OpenExpr(file, line))
	cmd := exec.CommandContext(ctx, nvim[0], argv...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if i := strings.IndexByte(msg, '\n'); i >= 0 {
			msg = msg[:i] // the first line says what; the rest is Lua's traceback
		}
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("%s", msg)
	}
	return nil
}

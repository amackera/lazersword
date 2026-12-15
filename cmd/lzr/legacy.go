package main

// lazersword was egdir, and lzr was eg. What a machine set up under the old
// names keeps working: lzr answers to eg, reads $EG_* where $LZR_* is unset,
// and moves the old config and state to the new names once, leaving a link at
// each old path so agents started before the rename still report.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nornscode/lazersword/internal/client"
)

// legacyName warns when lzr runs under its old name.
func legacyName() {
	if filepath.Base(os.Args[0]) == "eg" {
		fmt.Fprintln(os.Stderr, "eg is now lzr (lazersword); eg still works for now")
	}
}

// migrateFromEgdir moves ~/.local/state/egdir and ~/.config/egdir to their
// lazersword names, renaming eg.db, eg.log, and eg.toml to lzr.*, and says
// what it did or why it did not. A config named by $LZR_CONFIG or $EG_CONFIG
// is the user's to move, so nothing is.
func migrateFromEgdir() []string {
	if os.Getenv("LZR_CONFIG") != "" || os.Getenv("EG_CONFIG") != "" {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	var notes []string
	state, oldState := filepath.Join(home, ".local/state/lazersword"), filepath.Join(home, ".local/state/egdir")
	if movable(oldState, state) {
		if err := stopLegacyDaemon(filepath.Join(oldState, "eg.sock")); err != nil {
			notes = append(notes, err.Error())
		} else if err := moveDir(oldState, state, map[string]string{"eg.db": "lzr.db", "eg.db-wal": "lzr.db-wal", "eg.db-shm": "lzr.db-shm", "eg.log": "lzr.log"}, []string{"eg.sock", "eg.sock.lock"}); err != nil {
			notes = append(notes, "moving "+oldState+": "+err.Error())
		} else {
			notes = append(notes, "moved "+oldState+" to "+state)
		}
	}
	conf, oldConf := filepath.Join(home, ".config/lazersword"), filepath.Join(home, ".config/egdir")
	if movable(oldConf, conf) {
		if err := moveDir(oldConf, conf, nil, nil); err != nil {
			notes = append(notes, "moving "+oldConf+": "+err.Error())
		} else {
			notes = append(notes, "moved "+oldConf+" to "+conf)
			if err := renameConfig(filepath.Join(conf, "eg.toml"), filepath.Join(conf, "lzr.toml")); err != nil {
				notes = append(notes, err.Error())
			}
		}
	}
	return notes
}

// movable says whether old is a real directory and new does not exist yet.
func movable(old, new string) bool {
	fi, err := os.Lstat(old)
	if err != nil || !fi.IsDir() {
		return false
	}
	_, err = os.Lstat(new)
	return errors.Is(err, os.ErrNotExist)
}

// moveDir renames old to new, renames files inside it, removes the ones in
// drop, and links old to new.
func moveDir(old, new string, rename map[string]string, drop []string) error {
	if err := os.MkdirAll(filepath.Dir(new), 0o755); err != nil {
		return err
	}
	if err := os.Rename(old, new); err != nil {
		return err
	}
	for from, to := range rename {
		if _, err := os.Lstat(filepath.Join(new, to)); err == nil {
			continue
		}
		if err := os.Rename(filepath.Join(new, from), filepath.Join(new, to)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	for _, name := range drop {
		_ = os.Remove(filepath.Join(new, name))
	}
	return os.Symlink(new, old)
}

// renameConfig writes eg.toml as lzr.toml with its paths under the new names.
func renameConfig(old, new string) error {
	b, err := os.ReadFile(old)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := os.Lstat(new); err == nil {
		return nil
	}
	text := strings.NewReplacer("/eg.sock", "/lzr.sock", "/eg.db", "/lzr.db", "/eg.log", "/lzr.log").Replace(string(b))
	text = strings.ReplaceAll(text, "/egdir/", "/lazersword/")
	if err := os.WriteFile(new, []byte(text), 0o644); err != nil {
		return err
	}
	if text != string(b) {
		// Keep the original beside it, in case a path was meant as written.
		return os.Rename(old, old+".bak")
	}
	return os.Remove(old)
}

// stopLegacyDaemon stops an eg supervisor still serving socket, so its
// database is not moved under it. A systemd one is the box's to stop.
func stopLegacyDaemon(socket string) error {
	c, err := client.Dial(socket)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	err = c.Call(ctx, "daemon.stop", nil, nil)
	c.Close()
	if err != nil && !strings.Contains(err.Error(), "closed the connection") {
		return fmt.Errorf("the eg supervisor from before the rename is still running (%v); stop it and run lzr again to move its state", err)
	}
	client.WaitGone(socket, 5*time.Second)
	return nil
}

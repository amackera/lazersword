package supervisor

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/amackera/lazersword/internal/proto"
	"github.com/amackera/lazersword/internal/updates"
)

// The supervisor, not each desk or agent, owns the host's readings. These
// locks never guard tmux, launch, resume, or any of the supervisor's state.
type harnessUpdates struct {
	applying      sync.Mutex
	claude, codex harnessReading
	check         func(context.Context, string, string) updates.Result
}

type harnessReading struct {
	mu     sync.Mutex
	until  time.Time
	result updates.Result
}

func (s *Service) harnessCheck(ctx context.Context, name string, refresh bool) updates.Result {
	p := s.cfg.Profiles[name]
	// Only direct host executables. Never run a profile's shell, arguments,
	// or workspace environment as part of maintenance.
	if p.Shell || len(p.Command) == 0 || filepath.Base(p.Command[0]) != name ||
		(p.Command[0] != name && !filepath.IsAbs(p.Command[0])) || len(p.Env) != 0 {
		return updates.Result{Profile: name, Method: "unmanaged", Detail: "custom profile"}
	}
	h := &s.harnesses
	r := &h.claude
	if name == "codex" {
		r = &h.codex
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !refresh && s.now().Before(r.until) {
		return r.result
	}
	check := h.check
	if check == nil {
		check = new(updates.Checker).Check
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	r.result = check(ctx, name, p.Command[0])
	ttl := 6 * time.Hour
	if r.result.Available == "" {
		ttl = 15 * time.Minute
	}
	r.until = s.now().Add(ttl)
	return r.result
}

func (s *Service) HarnessUpdates(ctx context.Context, p proto.UpdatesParams) proto.UpdatesResult {
	var claude updates.Result
	var wg sync.WaitGroup
	wg.Go(func() { claude = s.harnessCheck(ctx, "claude", p.Refresh) })
	codex := s.harnessCheck(ctx, "codex", p.Refresh)
	wg.Wait()
	return proto.UpdatesResult{Updates: []updates.Result{claude, codex}}
}

// UpdateHarness only runs on an explicit request. Recheck before applying a
// change: Claude may already have installed it since the last desk reading.
func (s *Service) UpdateHarness(ctx context.Context, p proto.UpdateParams) ([]proto.UpdateOutcome, *proto.Error) {
	names := []string{p.Profile}
	switch {
	case p.All && p.Profile == "":
		names = []string{"claude", "codex"}
	case !p.All && (p.Profile == "claude" || p.Profile == "codex"):
	default:
		return nil, &proto.Error{Code: proto.ErrBadRequest, Message: "choose claude, codex or --all"}
	}
	if !s.harnesses.applying.TryLock() {
		return nil, &proto.Error{Code: proto.ErrUnavailable, Message: "an update is already running on this host"}
	}
	defer s.harnesses.applying.Unlock()
	var out []proto.UpdateOutcome
	for _, name := range names {
		out = append(out, s.updateHarness(ctx, name, p.All))
	}
	return out, nil
}

func (s *Service) updateHarness(ctx context.Context, name string, all bool) proto.UpdateOutcome {
	before := s.harnessCheck(ctx, name, true)
	out := proto.UpdateOutcome{Profile: name}
	switch {
	case !before.CanUpdate():
		out.Message = "skipped: " + before.Detail
		out.Failed = !all
	case before.Available == "" || before.Installed == "":
		out.Message = "check failed: " + before.Detail
		out.Failed = true
	case !before.Outdated:
		out.Message = before.Installed + " is current"
	default:
		err := runHarnessUpdate(ctx, s.cfg.Profiles[name].Command[0])
		after := s.harnessCheck(ctx, name, true)
		switch {
		case err != nil:
			out.Message, out.Failed = err.Error(), true
		case after.Installed == "":
			out.Message, out.Failed = "could not verify installation: "+after.Detail, true
		case !after.Reached(before.Available):
			out.Message, out.Failed = "updater left "+after.Installed+" installed, expected at least "+before.Available, true
		default:
			out.Message = before.Installed + " → " + after.Installed
		}
	}
	return out
}

// Use the vendor's install-aware updater from the same home as the check.
// It gets no terminal or agent input. Bound the whole process group since
// the CLI can in turn start a package manager.
func runHarnessUpdate(ctx context.Context, command string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, command, "update")
	cmd.Dir = home
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		return fmt.Errorf("%s update failed (%v), run it in a shell for details", filepath.Base(command), err)
	}
	return nil
}

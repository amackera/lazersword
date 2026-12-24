package supervisor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/amackera/lazersword/internal/model"
	"github.com/amackera/lazersword/internal/proto"
	"github.com/amackera/lazersword/internal/store"
	"github.com/amackera/lazersword/internal/tmux"
)

// Report ingests one lifecycle event from a hook (over the socket or from a
// file) or from `lzr event`. The same event arriving twice is dropped by its
// dedupe key; a late event is kept as history but does not move the agent
// backwards.
func (s *Service) Report(ctx context.Context, p proto.ReportParams) *proto.Error {
	if p.Window == "" || p.Event == "" {
		return &proto.Error{Code: proto.ErrBadRequest, Message: "window and event are required"}
	}
	if p.At.IsZero() {
		p.At = s.now()
	}
	sock := ""
	if p.TmuxSocket != "" {
		sock = s.socketPath(ctx)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	w, perr := s.workspace(p.Workspace)
	if t := s.threads[p.Thread]; t != nil && s.workspaces[t.WorkspaceID] != nil {
		// The thread's own word over the session's: a pane pulled onto a
		// desk is in lzr's session, and an older hook names that.
		w, perr = s.workspaces[t.WorkspaceID], nil
	}
	if perr != nil {
		return perr
	}
	if w.Kind == "host" && p.TmuxSocket != "" && p.TmuxSocket != sock {
		// A pane on some other tmux server (a test server, another user's) is not one of this
		// host's windows, however its session and window happen to be named.
		return nil
	}
	a := s.reporter(w.ID, p)
	if p.Event == model.HeartbeatEvent && p.State == "" {
		// Only the time: no event row, no state, no attention, nothing published or forwarded.
		// A beat for a window not seen yet is still in its file on the next poll.
		if a != nil && p.At.After(a.HeartbeatAt) {
			a.HeartbeatAt = p.At
		}
		if a != nil && a.Observation.Activity == model.ActivityWaiting && a.Observation.Tool != "" && p.At.After(a.Observation.At) && a.Children.Running == 0 {
			// A tool finished after the agent asked to run one: the ask was
			// answered, in the pane as like as not, and the agent works on.
			// Nothing else says so until its turn ends. A beat says nothing
			// of whose tool it was, so while subagents run it may be one of
			// theirs, and the ask stays.
			a.Apply(model.Observation{Activity: model.ActivityWorking, Source: model.SourceHook, At: p.At, Event: p.Event})
			s.save(ctx, a)
		}
		if a != nil && a.Observation.Activity == model.ActivityUnknown && a.Observation.Source == model.SourceTmux && p.At.After(a.Observation.At) {
			// lzr lost track of the turn (its pane looked new) and only
			// guessed; a tool that just ran says the turn is going.
			a.Apply(model.Observation{Activity: model.ActivityWorking, Source: model.SourceHook, At: p.At, Event: p.Event})
			s.save(ctx, a)
		}
		return nil
	}
	if a == nil {
		// The hook spoke before we saw the window; the next reconcile fills in the pane.
		a = &model.Agent{ID: newID("ag"), WorkspaceID: w.ID, Name: p.Window, Dir: p.Cwd, Lifecycle: model.LifecycleUnknown, CreatedAt: s.now()}
		s.agents[a.ID] = a
	}
	var activity model.Activity
	if p.State != "" {
		act, err := model.ParseActivity(p.State)
		if err != nil {
			return &proto.Error{Code: proto.ErrBadRequest, Message: err.Error()}
		}
		activity = act
	} else {
		activity = model.HookActivity(p.Event, p.NotificationType, a.Observation.Activity)
	}
	// A subagent's event is about the child. It moves its agent only to
	// waiting, when the child asks the person something: the ask shows in
	// the agent's own TUI. Anything else is history and a count.
	moves, said := true, activity
	if p.AgentID != "" {
		asks := p.Event == "PermissionRequest" || (p.Event == "Notification" && model.HookActivity(p.Event, p.NotificationType, "") == model.ActivityWaiting)
		if moves = asks; asks {
			activity = model.ActivityWaiting
		} else {
			activity = a.Observation.Activity
		}
	}
	dedupe := strings.Join([]string{w.ID, p.Window, p.At.UTC().Format(time.RFC3339), p.Event, p.NotificationType}, "|")
	if p.Harness == "pi" {
		dedupe += "|" + p.SessionID // Pi can switch sessions within one second
	}
	if p.AgentID != "" {
		dedupe += "|" + p.AgentID // two children may start in one second
	}
	err := s.store.AddEvent(ctx, store.EventRecord{AgentID: a.ID, WorkspaceID: w.ID, Window: a.Name, Kind: p.Event, Activity: activity,
		Source: model.SourceHook, At: p.At, ReceivedAt: s.now(), Message: p.Message, Payload: p, Dedupe: dedupe})
	if err == store.ErrDuplicate {
		return nil
	}
	if err != nil {
		return &proto.Error{Code: proto.ErrInternal, Message: err.Error()}
	}
	o := model.Observation{Activity: activity, Source: model.SourceHook, At: p.At, Event: p.Event, Message: p.Message, Tool: p.Tool, ToolInput: p.ToolInput}
	if o.Tool == "" && activity == model.ActivityWaiting && a.Observation.Activity == model.ActivityWaiting {
		// PermissionRequest names the tool; the Notification for the same prompt does
		// not. While the agent keeps waiting, the ask keeps its tool.
		o.Tool, o.ToolInput = a.Observation.Tool, a.Observation.ToolInput
	}
	changed := moves && a.Apply(o)
	if !moves && p.State != "" && p.OwnAt.After(a.Observation.At) {
		// The hook's state is the agent's own, from an event of its own newer
		// than any seen here: a prompt or a stop that only the state file
		// carried, and a child's event has since replaced there.
		changed = a.Apply(model.Observation{Activity: said, Source: model.SourceHook, At: p.OwnAt, Event: p.OwnEvent})
	}
	if countChildren(a, p) {
		changed = true
	}
	// A hand-started Pi often appears as node to tmux. Keep an explicit
	// launch profile (including a custom one) when we already have it.
	if a.Profile == "" && p.Harness == "pi" {
		a.Profile, changed = "pi", true
	}
	if p.SessionID != "" && a.ExternalSession != p.SessionID {
		a.ExternalSession, changed = p.SessionID, true
	}
	if _, known := s.threads[p.Thread]; known && a.ThreadID == "" {
		// The window's own word, until discovery reads its directory.
		a.ThreadID, changed = p.Thread, true
	}
	if changed {
		s.save(ctx, a)
	}
	if t := s.threads[a.ThreadID]; t != nil && p.SessionID != "" && t.Session != p.SessionID {
		// Keep the profile with its session. Once the window record expires,
		// thread.resume must still give the id to the right agent.
		t.Session, t.Profile = p.SessionID, a.Profile
		s.putThread(ctx, t)
	}
	if t := s.threads[a.ThreadID]; t != nil && moves && (activity == model.ActivityWorking || activity == model.ActivityWaiting) &&
		a.Lifecycle != model.LifecycleGone && p.At.After(t.SettledAt) {
		s.unsettle(ctx, t) // an agent opened by hand in its directory; not a report late from before
	}
	return nil
}

// countChildren takes the hook's counts from a report: the agent's running
// and failed subagents and its background shells, after that event. A
// report without them, or one older than the count, changes nothing.
func countChildren(a *model.Agent, p proto.ReportParams) bool {
	if (p.Subagents == nil && p.SubagentsFailed == nil && p.Shells == nil) || p.At.Before(a.Children.At) {
		return false
	}
	c := a.Children
	for _, f := range []struct {
		to   *int
		from *int
	}{{&c.Running, p.Subagents}, {&c.Failed, p.SubagentsFailed}, {&c.Shells, p.Shells}} {
		if f.from != nil {
			*f.to = max(*f.from, 0)
		}
	}
	if c == a.Children {
		return false
	}
	c.At = p.At
	a.Children = c
	return true
}

// Ack clears an agent's attention until it reports again.
func (s *Service) Ack(ctx context.Context, ref string) (proto.AgentView, *proto.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, perr := s.resolve(ref)
	if perr != nil {
		return proto.AgentView{}, perr
	}
	a.AckAt = s.now()
	s.save(ctx, a)
	return s.view(a), nil
}

// liveTarget returns the server and pane target for an agent that is running.
func (s *Service) liveTarget(a *model.Agent) (tmux.Server, string, *proto.Error) {
	w := s.workspaces[a.WorkspaceID]
	if w == nil {
		return tmux.Server{}, "", &proto.Error{Code: proto.ErrInternal, Message: "agent without workspace"}
	}
	switch a.Lifecycle {
	case model.LifecycleGone:
		return tmux.Server{}, "", &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("%s's window is gone; `lzr resume %s` opens a new one", a.Name, a.Name)}
	case model.LifecycleUnknown:
		return tmux.Server{}, "", &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("%s has not been seen in tmux yet", a.Name)}
	}
	if a.PaneID == "" {
		return tmux.Server{}, "", &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("%s has no pane recorded", a.Name)}
	}
	return s.server(w), a.PaneID, nil
}

// Interrupt sends the profile's interrupt keys (Escape for Claude Code) to
// the agent's own pane and nothing else. It never signals the shell, the
// window, or the container.
func (s *Service) Interrupt(ctx context.Context, ref string) *proto.Error {
	s.mu.Lock()
	a, perr := s.resolve(ref)
	if perr != nil {
		s.mu.Unlock()
		return perr
	}
	server, pane, perr := s.liveTarget(a)
	if perr == nil && a.Lifecycle != model.LifecycleLive {
		perr = &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("%s is %s; nothing to interrupt", a.Name, a.Lifecycle)}
	}
	keys := []string{"Escape"}
	if p, ok := s.cfg.Profiles[a.Profile]; ok && len(p.Interrupt) > 0 {
		keys = p.Interrupt
	}
	name, wsID := a.Name, a.WorkspaceID
	s.mu.Unlock()
	if perr != nil {
		return perr
	}
	if err := server.SendKeys(ctx, pane, keys...); err != nil {
		return &proto.Error{Code: proto.ErrTmux, Message: err.Error()}
	}
	now := s.now()
	s.record(ctx, store.EventRecord{AgentID: a.ID, WorkspaceID: wsID, Window: name, Kind: "interrupt", Source: model.SourceEg, At: now, ReceivedAt: now,
		Message: strings.Join(keys, " ")})
	// The person acted, so the old ask no longer needs them; what the agent does next, it will report.
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, ok := s.agents[a.ID]; ok {
		cur.AckAt = now
		cur.Apply(model.Observation{Activity: model.ActivityInterrupted, Source: model.SourceEg, At: now, Event: "interrupt"})
		s.save(ctx, cur)
	}
	return nil
}

// Reset discards what is known about an agent's activity: it shows unknown
// until the agent's next hook report. For when an operator knows the recorded
// state is wrong (a hook that misattributed its window, a lost event).
func (s *Service) Reset(ctx context.Context, ref string) (proto.AgentView, *proto.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, perr := s.resolve(ref)
	if perr != nil {
		return proto.AgentView{}, perr
	}
	now := s.now()
	a.Observation = model.Observation{Activity: model.ActivityUnknown, Source: model.SourceEg, At: now, Event: "reset"}
	a.AckAt = now
	s.record(ctx, store.EventRecord{AgentID: a.ID, WorkspaceID: a.WorkspaceID, Window: a.Name, Kind: "reset", Source: model.SourceEg, At: now, ReceivedAt: now,
		Message: "state discarded by an operator"})
	s.save(ctx, a)
	return s.view(a), nil
}

// Forget drops the record of an agent whose window is gone. Live agents are
// never forgotten; the next reconcile would only find them again.
func (s *Service) Forget(ctx context.Context, ref string) *proto.Error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, perr := s.resolve(ref)
	if perr != nil {
		return perr
	}
	if a.Lifecycle != model.LifecycleGone {
		return &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("%s is %s, not gone; only gone agents can be forgotten", a.Name, a.Lifecycle)}
	}
	delete(s.agents, a.ID)
	if err := s.store.DeleteAgent(ctx, a.ID); err != nil {
		return &proto.Error{Code: proto.ErrInternal, Message: err.Error()}
	}
	if w := s.workspaces[a.WorkspaceID]; w != nil {
		s.removeHookFiles(a, w.Session) // or the next poll would make it again
	}
	s.hub.Publish(proto.Event{Type: "agent.removed", At: s.now(), Agent: ptr(s.view(a))})
	return nil
}

// windowOf is the agent, its server and its workspace, when it still has a window.
func (s *Service) windowOf(ref string) (*model.Agent, tmux.Server, *model.Workspace, *proto.Error) {
	a, perr := s.resolve(ref)
	if perr != nil {
		return nil, tmux.Server{}, nil, perr
	}
	if a.WindowID == "" || a.Lifecycle == model.LifecycleGone || a.Lifecycle == model.LifecycleUnknown {
		return nil, tmux.Server{}, nil, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("%s has no window (%s)", a.Name, a.Lifecycle)}
	}
	w := s.workspaces[a.WorkspaceID]
	if w == nil {
		return nil, tmux.Server{}, nil, &proto.Error{Code: proto.ErrNotFound, Message: "workspace of " + a.Name + " is gone"}
	}
	return a, s.server(w), w, nil
}

// Kill closes the agent's window; whatever ran there ends with it.
func (s *Service) Kill(ctx context.Context, ref string) (proto.AgentView, *proto.Error) {
	s.mu.Lock()
	a, server, w, perr := s.windowOf(ref)
	if perr != nil {
		s.mu.Unlock()
		return proto.AgentView{}, perr
	}
	id, window, pane, desk := a.ID, a.WindowID, a.PaneID, a.Desk
	s.mu.Unlock()
	// On a desk the window is lzr's; only the agent's pane goes.
	var err error
	if desk != "" {
		err = s.vacate(ctx, desk, pane)
	} else {
		err = server.KillWindow(ctx, window)
	}
	if err != nil {
		return proto.AgentView{}, &proto.Error{Code: proto.ErrTmux, Message: err.Error()}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a = s.agents[id]
	if a == nil {
		return proto.AgentView{}, nil
	}
	a.Lifecycle, a.WindowID, a.PaneID, a.Desk = model.LifecycleGone, "", "", ""
	s.record(ctx, store.EventRecord{AgentID: a.ID, WorkspaceID: w.ID, Window: a.Name, Kind: "window.killed", Source: model.SourceEg, At: s.now(), ReceivedAt: s.now()})
	s.save(ctx, a)
	s.hub.Publish(proto.Event{Type: "agent.changed", At: s.now(), Agent: ptr(s.view(a))})
	return s.view(a), nil
}

// Rename gives the agent's window a new name.
func (s *Service) Rename(ctx context.Context, p proto.RenameParams) (proto.AgentView, *proto.Error) {
	if !validWindowName(p.Name) {
		return proto.AgentView{}, &proto.Error{Code: proto.ErrBadRequest, Message: "a name is a tmux window name: no spaces, ':', or '.', and one '/' at most, as in THREAD/claude"}
	}
	s.mu.Lock()
	a, server, _, perr := s.windowOf(p.Agent)
	if perr != nil {
		s.mu.Unlock()
		return proto.AgentView{}, perr
	}
	id, window, pane, desk := a.ID, a.WindowID, a.PaneID, a.Desk
	s.mu.Unlock()
	// On a desk the name lives on the pane and the window takes it on release.
	var err error
	if desk != "" {
		err = server.SetPaneOption(ctx, pane, optName, p.Name)
	} else {
		err = server.RenameWindow(ctx, window, p.Name)
	}
	if err != nil {
		return proto.AgentView{}, &proto.Error{Code: proto.ErrTmux, Message: err.Error()}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a = s.agents[id]
	if a == nil {
		return proto.AgentView{}, nil
	}
	a.Name = p.Name
	s.save(ctx, a)
	s.hub.Publish(proto.Event{Type: "agent.changed", At: s.now(), Agent: ptr(s.view(a))})
	return s.view(a), nil
}

// reporter is the agent a hook event is about. The pane says it best: the
// window name the hook sends is $LAZERSWORD_WINDOW, set when the agent
// started, and a rename since (of the window or its thread) leaves it stale.
// Call with s.mu held.
func (s *Service) reporter(workspaceID string, p proto.ReportParams) *model.Agent {
	if p.Pane != "" {
		for _, c := range s.agents {
			if c.WorkspaceID == workspaceID && c.PaneID == p.Pane && c.Lifecycle != model.LifecycleGone {
				return c
			}
		}
	}
	for _, c := range s.agents {
		if c.WorkspaceID == workspaceID && c.Name == p.Window {
			return c
		}
	}
	return nil
}

// Move swaps the agent's window with the one Delta places along in its session.
func (s *Service) Move(ctx context.Context, p proto.MoveParams) (proto.AgentView, *proto.Error) {
	s.mu.Lock()
	a, server, w, perr := s.windowOf(p.Agent)
	if perr != nil {
		s.mu.Unlock()
		return proto.AgentView{}, perr
	}
	if a.Desk != "" {
		s.mu.Unlock()
		return proto.AgentView{}, &proto.Error{Code: proto.ErrUnavailable, Message: a.Name + " is on the desk; release it first"}
	}
	id, window, session := a.ID, a.WindowID, w.Session
	s.mu.Unlock()
	ids, err := server.WindowIDs(ctx, session)
	if err != nil {
		return proto.AgentView{}, &proto.Error{Code: proto.ErrTmux, Message: err.Error()}
	}
	at := -1
	for i, wid := range ids {
		if wid == window {
			at = i
		}
	}
	to := at + p.Delta
	if at < 0 || to < 0 || to >= len(ids) || p.Delta == 0 {
		return proto.AgentView{}, &proto.Error{Code: proto.ErrUnavailable, Message: "nothing to swap with in that direction"}
	}
	if err := server.SwapWindows(ctx, window, ids[to]); err != nil {
		return proto.AgentView{}, &proto.Error{Code: proto.ErrTmux, Message: err.Error()}
	}
	s.Reconcile(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if a = s.agents[id]; a != nil {
		return s.view(a), nil
	}
	return proto.AgentView{}, nil
}

// Send types a line into the agent.
func (s *Service) Send(ctx context.Context, p proto.SendParams) *proto.Error {
	if p.Answer != "" {
		return s.answer(ctx, p.Agent, p.Answer)
	}
	if strings.TrimSpace(p.Text) == "" {
		return &proto.Error{Code: proto.ErrBadRequest, Message: "nothing to send"}
	}
	s.mu.Lock()
	a, perr := s.resolve(p.Agent)
	if perr != nil {
		s.mu.Unlock()
		return perr
	}
	server, pane, perr := s.liveTarget(a)
	s.mu.Unlock()
	if perr != nil {
		return perr
	}
	if err := server.SendText(ctx, pane, p.Text); err != nil {
		return &proto.Error{Code: proto.ErrTmux, Message: err.Error()}
	}
	return nil
}

// answerKeys are the keys that answer a permission ask in Claude Code and
// Codex alike: the first option allows, the second allows from now on, and
// Escape declines. A digit picks its option at once, so no Enter follows;
// one would land in the composer and submit whatever is there.
var answerKeys = map[string]string{"allow": "1", "always": "2", "deny": "Escape"}

// answer answers the agent's open permission ask, and the ask is over: an
// allow leaves it working, a deny interrupted, until it reports again.
func (s *Service) answer(ctx context.Context, ref, answer string) *proto.Error {
	key, ok := answerKeys[answer]
	if !ok {
		return &proto.Error{Code: proto.ErrBadRequest, Message: fmt.Sprintf("an answer is allow, always, or deny, not %q", answer)}
	}
	s.mu.Lock()
	a, perr := s.resolve(ref)
	if perr != nil {
		s.mu.Unlock()
		return perr
	}
	server, pane, perr := s.liveTarget(a)
	if perr == nil && (a.Observation.Activity != model.ActivityWaiting || a.Observation.Tool == "") {
		perr = &proto.Error{Code: proto.ErrUnavailable, Message: a.Name + " is not asking to run anything"}
	}
	name, wsID := a.Name, a.WorkspaceID
	s.mu.Unlock()
	if perr != nil {
		return perr
	}
	if err := server.SendKeys(ctx, pane, key); err != nil {
		return &proto.Error{Code: proto.ErrTmux, Message: err.Error()}
	}
	now := s.now()
	s.record(ctx, store.EventRecord{AgentID: a.ID, WorkspaceID: wsID, Window: name, Kind: "answer", Source: model.SourceEg, At: now, ReceivedAt: now, Message: answer})
	activity := model.ActivityWorking
	if answer == "deny" {
		activity = model.ActivityInterrupted
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if cur, ok := s.agents[a.ID]; ok {
		cur.AckAt = now
		cur.Apply(model.Observation{Activity: activity, Source: model.SourceEg, At: now, Event: "answer"})
		s.save(ctx, cur)
	}
	return nil
}

// Peek returns the last lines of the agent's pane.
func (s *Service) Peek(ctx context.Context, p proto.PeekParams) (string, *proto.Error) {
	if p.Lines <= 0 {
		p.Lines = 60
	}
	s.mu.Lock()
	a, perr := s.resolve(p.Agent)
	if perr != nil {
		s.mu.Unlock()
		return "", perr
	}
	server, pane, perr := s.liveTarget(a)
	s.mu.Unlock()
	if perr != nil {
		return "", perr
	}
	out, err := server.Capture(ctx, pane, p.Lines)
	if err != nil {
		return "", &proto.Error{Code: proto.ErrTmux, Message: err.Error()}
	}
	return out, nil
}

// Launch opens (or reuses) a window named p.Name in a workspace and starts
// the profile's command there. The command runs as argv, quoted for the
// shell tmux hands it to; the window stays open at a shell afterwards so an
// exit is visible rather than silent.
func (s *Service) Launch(ctx context.Context, p proto.LaunchParams) (proto.AgentView, *proto.Error) {
	if p.Name == "" {
		return proto.AgentView{}, &proto.Error{Code: proto.ErrBadRequest, Message: "name is required"}
	}
	if !validWindowName(p.Name) {
		return proto.AgentView{}, &proto.Error{Code: proto.ErrBadRequest, Message: "a name is a tmux window name: no spaces, ':', or '.', and one '/' at most, as in THREAD/claude"}
	}
	s.mu.Lock()
	w, perr := s.workspace(p.Workspace)
	if perr != nil {
		s.mu.Unlock()
		return proto.AgentView{}, perr
	}
	var existing *model.Agent
	for _, a := range s.agents {
		if a.WorkspaceID == w.ID && a.Name == p.Name {
			existing = a
		}
	}
	// Which profile: the one asked for; else what this window ran before (a plain
	// shell window reopens as a shell, not as the default agent); else the default.
	profileName := p.Profile
	if profileName == "" && existing != nil {
		switch {
		case existing.Profile != "":
			profileName = existing.Profile
		case existing.Command == "" || model.Shells[existing.Command]:
			if _, ok := s.cfg.Profiles["shell"]; ok {
				profileName = "shell"
			}
		}
	}
	if profileName == "" {
		profileName = s.cfg.Defaults.Profile
	}
	profile, ok := s.cfg.Profiles[profileName]
	if !ok {
		s.mu.Unlock()
		return proto.AgentView{}, &proto.Error{Code: proto.ErrBadRequest, Message: fmt.Sprintf("no profile %q; profiles: %s", profileName, strings.Join(s.cfg.ProfileNames(), ", "))}
	}
	if existing != nil && existing.Lifecycle == model.LifecycleLive {
		s.mu.Unlock()
		return proto.AgentView{}, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("%s is already running; focus it, or pick another name", p.Name)}
	}
	if w.Kind == "host" && !w.Running {
		s.mu.Unlock()
		return proto.AgentView{}, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("workspace %s is stopped; `lzr workspace start %s` opens its session", w.Name, w.Name)}
	}
	dir := p.Dir
	if dir == "" && existing != nil {
		dir = existing.Dir
	}
	if dir == "" {
		dir = filepath.Join(w.Location, p.Name)
	}
	if w.Kind == "host" {
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			if p.Dir != "" || w.ID == "main" || (existing != nil && existing.Dir != "") {
				s.mu.Unlock()
				return proto.AgentView{}, &proto.Error{Code: proto.ErrBadRequest, Message: fmt.Sprintf("%s is not a directory; -d names one", dir)}
			}
			// No repository of that name: the window opens at the workspace folder.
			dir = w.Location
		}
	} else if dir != "" {
		// tmux falls back to the home directory when -c names nothing; say so instead.
		if _, err := runner.Run(ctx, []string{"docker", "exec", w.Container, "test", "-d", dir}); err != nil {
			s.mu.Unlock()
			return proto.AgentView{}, &proto.Error{Code: proto.ErrBadRequest, Message: fmt.Sprintf("%s is not a directory inside %s", dir, w.Name)}
		}
	}
	argv := append([]string{}, profile.Command...)
	if p.Resume {
		session := p.Session
		if session == "" && existing != nil {
			session = existing.ExternalSession
		}
		switch {
		case session != "" && len(profile.ResumeSession) > 0:
			argv = argv[:0]
			for _, a := range profile.ResumeSession {
				argv = append(argv, strings.ReplaceAll(a, "{session}", session))
			}
		case len(profile.Resume) > 0:
			argv = append([]string{}, profile.Resume...)
		}
	}
	if p.Model != "" {
		if len(argv) == 0 {
			s.mu.Unlock()
			return proto.AgentView{}, &proto.Error{Code: proto.ErrBadRequest, Message: fmt.Sprintf("profile %s runs no command to pass --model to", profileName)}
		}
		argv = append(argv, "--model", p.Model)
	}
	if p.Effort != "" {
		if len(argv) == 0 || len(profile.EffortArgs) == 0 {
			s.mu.Unlock()
			return proto.AgentView{}, &proto.Error{Code: proto.ErrBadRequest, Message: fmt.Sprintf("profile %s has no effort_args to pass a thinking level with", profileName)}
		}
		for _, a := range profile.EffortArgs {
			argv = append(argv, strings.ReplaceAll(a, "{effort}", p.Effort))
		}
	}
	if p.Plan {
		if len(argv) == 0 || len(profile.PlanArgs) == 0 {
			s.mu.Unlock()
			return proto.AgentView{}, &proto.Error{Code: proto.ErrBadRequest, Message: fmt.Sprintf("profile %s has no plan_args to start it in plan mode", profileName)}
		}
		argv = append(argv, profile.PlanArgs...)
	}
	argv = append(argv, p.Extra...)
	env := map[string]string{"LAZERSWORD_WINDOW": p.Name}
	for k, v := range profile.Env {
		env[k] = v
	}
	// The workspace's own env (its lazersword.json) is for every window it
	// opens, so a key an agent needs is set once per stack, not per thread.
	wsEnv, err := s.workspaceEnv(*w)
	if err != nil {
		s.mu.Unlock()
		return proto.AgentView{}, &proto.Error{Code: proto.ErrBadRequest, Message: fmt.Sprintf("workspace %s: %v", w.Name, err)}
	}
	for k, v := range wsEnv {
		env[k] = v
	}
	for k, v := range p.Env {
		env[k] = v
	}
	// The account the workspace runs as signs the agent in, unless the
	// profile or the caller already named the agent's home.
	account, accountHome, accountDir, perr := s.accountFor(w, profile)
	if perr != nil {
		s.mu.Unlock()
		return proto.AgentView{}, perr
	}
	if _, set := env[accountHome.Env]; account != "" && !set {
		env[accountHome.Env] = accountDir
	} else {
		account = ""
	}
	if _, set := env["LAZERSWORD_THREAD"]; !set {
		// A window opened inside a thread's directory is the thread's; its hook says so too.
		if t := s.threadOfDir(w.ID, dir); t != nil {
			env["LAZERSWORD_THREAD"] = t.ID
		}
	}
	// An agent in a thread must not stop at Claude Code's folder-trust
	// dialog. Opening the thread recorded trust, but every running Claude
	// Code rewrites ~/.claude.json from its own copy and can drop it, so it
	// is checked again here, the moment before the agent starts; the threads
	// folder is trusted too, which covers every worktree under it.
	var trust []string
	if w.Kind == "host" && len(argv) > 0 && env["LAZERSWORD_THREAD"] != "" {
		trust = []string{s.threadsRoot(w), dir}
	}
	command := ""
	switch {
	case profile.Shell && len(argv) > 0:
		command = tmux.Exec(strings.Join(argv, " "))
	case len(argv) > 0:
		command = tmux.Exec(tmux.Quote(argv))
	}
	server := s.server(w)
	session := w.Session
	s.mu.Unlock()

	if account != "" {
		home, err := userHome()
		if err == nil {
			err = prepareAccountHome(home, accountHome, accountDir)
		}
		if err != nil {
			return proto.AgentView{}, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("account %s: %v", account, err)}
		}
	}
	if len(trust) > 0 {
		if home, err := userHome(); err != nil {
			s.log.Printf("trust for %s: %v", p.Name, err)
		} else {
			for _, d := range trust {
				if err := trustClaudeFolder(claudeConfigPathFor(home, env), d); err != nil {
					s.log.Printf("trust for %s: %v", p.Name, err)
				}
			}
			// Codex asks the same question; its answer is for the folder it runs in.
			if filepath.Base(argv[0]) == "codex" {
				if err := trustCodexFolder(filepath.Join(codexHomeFor(home, env), "config.toml"), dir); err != nil {
					s.log.Printf("trust for %s: %v", p.Name, err)
				}
			}
		}
	}

	var windowID, newPane, newServer string
	freshPane := false
	now := s.now()
	switch {
	case existing != nil && existing.Lifecycle == model.LifecycleExited && existing.PaneID != "" && existing.Dead:
		// The old process died and its pane is kept: start the new one in place.
		if err := server.RespawnPane(ctx, existing.PaneID, dir, command, env); err != nil {
			return proto.AgentView{}, &proto.Error{Code: proto.ErrTmux, Message: err.Error()}
		}
		windowID = existing.WindowID
	case existing != nil && existing.Lifecycle == model.LifecycleShell && existing.PaneID != "":
		// The window is still there at a shell: run the command in it rather than opening a second window.
		line := tmux.Quote(argv)
		if profile.Shell {
			line = strings.Join(argv, " ")
		}
		if dir != "" {
			line = "cd " + tmux.Quote([]string{dir}) + " && " + line
		}
		if err := server.SendText(ctx, existing.PaneID, line); err != nil {
			return proto.AgentView{}, &proto.Error{Code: proto.ErrTmux, Message: err.Error()}
		}
		windowID = existing.WindowID
	default:
		// A window lzr does not list can still hold the name: the TUI's own window, for one.
		// A second window with that name would make every "session:name" target ambiguous.
		if panes, _, err := server.Panes(ctx, session); err == nil {
			for _, pn := range panes {
				if pn.WindowName == p.Name && (existing == nil || pn.WindowID != existing.WindowID || pn.ServerPID != existing.ServerID) {
					return proto.AgentView{}, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("a window named %s already exists in %s (running %s); pick another name", p.Name, session, pn.Command)}
				}
			}
		}
		id, err := server.NewWindow(ctx, session, p.Name, dir, command, env)
		if err != nil {
			return proto.AgentView{}, &proto.Error{Code: proto.ErrTmux, Message: err.Error()}
		}
		windowID = id
		if command != "" {
			if err := server.KeepOnExit(ctx, id); err != nil {
				s.log.Printf("remain-on-exit on %s: %v", id, err)
			}
		}
		// The record may be a reused one whose pane belonged to an earlier window;
		// until discovery sees the new window, a watch would stream the wrong pane.
		newPane, newServer = "", ""
		if out, err := server.Display(ctx, id, "#{pane_id} #{pid}"); err == nil {
			newPane, newServer, _ = strings.Cut(out, " ")
		}
		freshPane = true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a := existing
	if a == nil {
		a = &model.Agent{ID: newID("ag"), WorkspaceID: w.ID, Name: p.Name, CreatedAt: now}
		s.agents[a.ID] = a
	}
	a.Profile, a.WindowID, a.Dir, a.Lifecycle, a.Dead = profileName, windowID, dir, model.LifecycleLive, false
	a.ThreadID = env["LAZERSWORD_THREAD"]
	if freshPane {
		a.PaneID, a.ServerID = newPane, newServer
	}
	if len(profile.Command) == 0 {
		a.Profile = "" // a shell is not an agent; Profile names the agent program
	} else {
		s.unsettle(ctx, s.threads[a.ThreadID]) // an agent runs in it again
	}
	a.Command = ""
	if len(argv) > 0 {
		a.Command = filepath.Base(argv[0])
	}
	a.AckAt = now
	a.Apply(model.Observation{Activity: model.ActivityUnknown, Source: model.SourceTmux, At: now, Event: "launch"})
	s.record(ctx, store.EventRecord{AgentID: a.ID, WorkspaceID: w.ID, Window: a.Name, Kind: "launch", Source: model.SourceEg, At: now, ReceivedAt: now,
		Message: strings.Join(argv, " ")})
	s.save(ctx, a)
	return s.view(a), nil
}

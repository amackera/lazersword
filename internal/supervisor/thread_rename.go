package supervisor

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/nornscode/lazersword/internal/model"
	"github.com/nornscode/lazersword/internal/proto"
)

// ThreadRename gives a thread a new name: what the lists show, what refs
// resolve, and the prefix of its windows, THREAD/claude becoming
// NAME/claude. Its branch and directory stay as they are, since agents run
// in the worktrees and pull requests track the branch.
func (s *Service) ThreadRename(ctx context.Context, p proto.ThreadRenameParams) (proto.ThreadView, *proto.Error) {
	if p.Name == "" || strings.ContainsAny(p.Name, " :./") || strings.HasPrefix(p.Name, "-") {
		return proto.ThreadView{}, &proto.Error{Code: proto.ErrBadRequest, Message: "a thread name is a tmux window name: no spaces, ':', '.', or '/', and not starting with '-'"}
	}
	s.mu.Lock()
	t, perr := s.resolveThread(p.Thread)
	if perr != nil {
		s.mu.Unlock()
		return proto.ThreadView{}, perr
	}
	if !t.Open() {
		s.mu.Unlock()
		return proto.ThreadView{}, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("thread %s is archived", t.Name)}
	}
	old := t.Name
	if old == p.Name {
		v := s.threadView(t)
		s.mu.Unlock()
		return v, nil
	}
	for _, o := range s.threads {
		if o.ID != t.ID && o.WorkspaceID == t.WorkspaceID && o.Open() && (o.Name == p.Name || threadDirName(o) == p.Name) {
			s.mu.Unlock()
			return proto.ThreadView{}, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("thread %s already exists; pick another name", p.Name)}
		}
	}
	type move struct{ id, to string }
	var windows []move
	for _, a := range s.agents {
		if a.WorkspaceID != t.WorkspaceID {
			continue
		}
		if a.Lifecycle != model.LifecycleGone && a.ThreadID != t.ID && (a.Name == p.Name || strings.HasPrefix(a.Name, p.Name+"/")) {
			s.mu.Unlock()
			return proto.ThreadView{}, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("a window named %s is in the way; pick another name", a.Name)}
		}
		if a.ThreadID != t.ID {
			continue
		}
		to, ok := renamedWindow(a.Name, old, p.Name)
		if !ok {
			continue
		}
		if a.WindowID != "" && a.Lifecycle != model.LifecycleGone {
			windows = append(windows, move{a.ID, to})
			continue
		}
		// No window to rename: the record keeps the name a resume opens.
		a.Name = to
		s.save(ctx, a)
	}
	t.Name = p.Name
	_ = os.Remove(s.threadStatePath(old))
	s.putThread(ctx, t)
	id := t.ID
	s.mu.Unlock()

	for _, m := range windows {
		if _, err := s.Rename(ctx, proto.RenameParams{AgentRef: proto.AgentRef{Agent: m.id}, Name: m.to}); err != nil {
			s.log.Printf("rename thread %s to %s: window %s: %s", old, p.Name, m.id, err.Message)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if t = s.threads[id]; t == nil {
		return proto.ThreadView{}, &proto.Error{Code: proto.ErrInternal, Message: "thread vanished while renaming"}
	}
	return s.threadView(t), nil
}

// renamedWindow is a thread window's name under the thread's new name:
// OLD/what becomes NEW/what, and the names of threads opened before,
// OLD, OLD-2, and OLD-sh, become NEW, NEW-2, and NEW-sh. Any other name
// is the window's own and stays.
func renamedWindow(name, old, new string) (string, bool) {
	switch {
	case strings.HasPrefix(name, old+"/"):
		return new + name[len(old):], true
	case name == old:
		return new, true
	case strings.HasPrefix(name, old+"-") && !strings.Contains(name, "/"):
		return new + name[len(old):], true
	}
	return "", false
}

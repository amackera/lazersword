package supervisor

// Renaming a host workspace moves what is named after it. The record, the
// session it opens with, and the folder when the folder is named after the
// workspace (~/work/OLD becomes ~/work/NEW) take the new name, and a
// repository named after the workspace, as workspace new makes one, follows
// it along with its worktrees in every thread. Git's worktree links are
// repaired, the recipe's name and component follow, and Claude Code's
// project folders under ~/.claude/projects move with the paths they are
// named after, so a thread resumes its conversation and keeps its memory.
// A running workspace is refused: its agents work in the folder that moves.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/amackera/lazersword/internal/model"
	"github.com/amackera/lazersword/internal/proto"
	"github.com/amackera/lazersword/internal/transcript"
)

// WorkspaceRename gives a stopped host workspace a new name and moves its
// folder and the repository named after it to match.
func (s *Service) WorkspaceRename(ctx context.Context, p proto.WorkspaceRenameParams) (model.Workspace, *proto.Error) {
	if p.Name == "" || strings.ContainsAny(p.Name, " :./") || strings.HasPrefix(p.Name, "-") {
		return model.Workspace{}, &proto.Error{Code: proto.ErrBadRequest, Message: "a workspace name is a tmux session name and a folder name: no spaces, ':', '.', or '/', and not starting with '-'"}
	}
	if p.Name == s.cfg.Tmux.MainSession || strings.HasPrefix(p.Name, "eg-") {
		return model.Workspace{}, &proto.Error{Code: proto.ErrBadRequest, Message: fmt.Sprintf("%s is a name lzr keeps for itself", p.Name)}
	}
	s.mu.Lock()
	w, perr := s.hostWorkspace(p.Workspace)
	if perr == nil {
		perr = s.renameRefusal(w, p.Name)
	}
	if perr != nil {
		s.mu.Unlock()
		return model.Workspace{}, perr
	}
	s.mu.Unlock()
	if w.Name == p.Name {
		return w, nil
	}
	// No reconcile pass runs while the folder moves: one would find the
	// old folder gone and archive its threads, or forget the workspace.
	s.moveMu.Lock()
	defer s.moveMu.Unlock()
	if s.local.HasSession(ctx, w.Session) || s.local.HasSession(ctx, p.Name) {
		return model.Workspace{}, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("a tmux session named %s or %s is open; lzr workspace stop %s first", w.Session, p.Name, w.Name)}
	}
	if len(s.awayOnDesk(ctx, w.Session)) > 0 {
		return model.Workspace{}, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("%s has agents on a desk, working in the folder that moves; lzr workspace stop %s first", w.Name, w.Name)}
	}

	r, perr := planRename(ctx, w, p.Name)
	if perr != nil {
		return model.Workspace{}, perr
	}
	if err := r.move(ctx); err != nil {
		return model.Workspace{}, &proto.Error{Code: proto.ErrInternal, Message: err.Error()}
	}
	if home, err := userHome(); err == nil {
		r.moveClaudeProjects(home)
		// The checkouts were trusted at their old paths; a window opened
		// in one should not stop at Claude Code's trust dialog.
		if repos, err := repositoriesIn(r.newDir); err == nil {
			for _, repo := range repos {
				if err := trustClaudeFolder(claudeConfigPath(home), realPath(filepath.Join(r.newDir, repo))); err != nil {
					r.notes = append(r.notes, "trust "+repo+": "+err.Error())
				}
			}
		}
	}
	for _, note := range r.notes {
		s.log.Printf("rename workspace %s to %s: %s", w.Name, p.Name, note)
	}

	s.mu.Lock()
	nw := w
	if cur := s.workspaces[w.ID]; cur != nil {
		nw.Hidden = cur.Hidden
	}
	nw.ID, nw.Name, nw.Session, nw.Location = hostWorkspaceID(s.cfg.Tmux.MainSession, p.Name), p.Name, p.Name, r.newDir
	nw.Services = nil
	s.putWorkspace(ctx, &nw)
	var worktrees [][2]string // checkout, worktree: what the Claude links are made again for
	for _, t := range s.threads {
		if t.WorkspaceID != w.ID {
			continue
		}
		t.WorkspaceID = nw.ID
		if t.Dir != "" {
			t.Dir = r.path(t.Dir)
		}
		r.renameComponents(t)
		s.putThread(ctx, t)
		if t.Open() && !t.Planned && t.Dir != "" {
			for _, c := range t.Components {
				worktrees = append(worktrees, [2]string{filepath.Join(r.newDir, c), filepath.Join(t.Dir, c)})
			}
		}
	}
	for _, a := range s.agents {
		if a.WorkspaceID != w.ID {
			continue
		}
		a.WorkspaceID = nw.ID
		if a.Dir != "" {
			a.Dir = r.path(a.Dir)
		}
		s.save(ctx, a)
	}
	if old := s.workspaces[w.ID]; old != nil {
		delete(s.workspaces, w.ID)
		if err := s.store.DeleteWorkspace(ctx, w.ID); err != nil {
			s.log.Printf("delete workspace %s: %v", w.ID, err)
		}
		s.hub.Publish(proto.Event{Type: "workspace.removed", At: s.now(), Workspace: old})
	}
	s.mu.Unlock()

	for _, wt := range worktrees {
		if _, err := os.Stat(wt[1]); err != nil {
			continue
		}
		if err := s.linkClaudeState(ctx, &nw, wt[0], wt[1]); err != nil {
			s.log.Printf("rename workspace %s: claude state for %s: %v", p.Name, wt[1], err)
		}
	}
	s.readRecipeInto(&nw)
	s.mu.Lock()
	s.putWorkspace(ctx, &nw)
	s.mu.Unlock()
	s.reconcileThreads(ctx, &nw)
	s.log.Printf("workspace %s renamed to %s at %s", w.Name, p.Name, r.newDir)
	return s.workspaceCopy(nw.ID), nil
}

// renameRefusal says why w cannot be renamed to name, or nil. Call with s.mu held.
func (s *Service) renameRefusal(w model.Workspace, name string) *proto.Error {
	if w.ID == "main" {
		return &proto.Error{Code: proto.ErrBadRequest, Message: fmt.Sprintf("%s is the main workspace; its name is [tmux] main_session", w.Name)}
	}
	if w.Running {
		return &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("%s is running; lzr workspace stop %s first, since its agents work in the folder that moves", w.Name, w.Name)}
	}
	if len(w.Databases) > 0 {
		return &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("%s has databases, and its Postgres container and volume are named after it; rename is not ready for that yet", w.Name)}
	}
	for _, o := range s.workspaces {
		if o.ID != w.ID && (o.Name == name || o.ID == hostWorkspaceID(s.cfg.Tmux.MainSession, name)) {
			return &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("workspace %s exists at %s; pick another name", o.Name, o.Location)}
		}
	}
	return nil
}

// workspaceRename is one rename's plan: where the folder goes, which
// repository follows the name, and the worktrees git has to be told about.
type workspaceRename struct {
	oldName, newName string
	oldDir, newDir   string // the folder as recorded
	oldReal          string // the folder with links resolved, as panes and git report it
	oldRepo, newRepo string // the repository named after the workspace, or ""

	// Each repository's worktrees before the move, as git lists them.
	worktrees map[string][]string // repository name -> worktree paths
	notes     []string            // what did not go to plan, for the log
}

func planRename(ctx context.Context, w model.Workspace, name string) (*workspaceRename, *proto.Error) {
	if w.Location == "" {
		return nil, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("%s has no folder on record", w.Name)}
	}
	if st, err := os.Stat(w.Location); err != nil || !st.IsDir() {
		return nil, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("the folder of %s, %s, is gone", w.Name, w.Location)}
	}
	r := &workspaceRename{oldName: w.Name, newName: name, oldDir: w.Location, newDir: w.Location, oldReal: realPath(w.Location), worktrees: map[string][]string{}}
	if filepath.Base(w.Location) == w.Name {
		r.newDir = filepath.Join(filepath.Dir(w.Location), name)
		if _, err := os.Lstat(r.newDir); err == nil {
			return nil, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("%s exists; move it aside or pick another name", r.newDir)}
		}
	}
	repo := filepath.Join(w.Location, w.Name)
	if fi, err := os.Lstat(repo); err == nil && fi.IsDir() && isRepository(repo) {
		if _, err := os.Lstat(filepath.Join(w.Location, name)); err == nil {
			return nil, &proto.Error{Code: proto.ErrUnavailable, Message: fmt.Sprintf("%s already has a %s beside the repository %s; pick another name", w.Location, name, w.Name)}
		}
		r.oldRepo, r.newRepo = w.Name, name
	}
	repos, err := repositoriesIn(w.Location)
	if err != nil {
		return nil, &proto.Error{Code: proto.ErrInternal, Message: err.Error()}
	}
	for _, name := range repos {
		out, err := runner.Run(ctx, []string{"git", "-C", filepath.Join(w.Location, name), "worktree", "list", "--porcelain"})
		if err != nil {
			continue
		}
		first := true
		for _, line := range strings.Split(out, "\n") {
			path, ok := strings.CutPrefix(strings.TrimSpace(line), "worktree ")
			if !ok {
				continue
			}
			if first { // the checkout itself
				first = false
				continue
			}
			r.worktrees[name] = append(r.worktrees[name], path)
		}
	}
	return r, nil
}

// path is where p is after the rename: under the new folder, with the
// repository's directory, in the folder or in a thread, under its new name.
// A path outside the folder is returned as it came.
func (r *workspaceRename) path(p string) string {
	rel, ok := under(p, r.oldDir)
	if !ok {
		if rel, ok = under(p, r.oldReal); !ok {
			return p
		}
	}
	if rel == "" {
		return r.newDir
	}
	parts := strings.Split(rel, string(filepath.Separator))
	if r.oldRepo != "" {
		switch {
		case parts[0] == r.oldRepo:
			parts[0] = r.newRepo
		case len(parts) >= 3 && parts[0] == "threads" && parts[2] == r.oldRepo:
			parts[2] = r.newRepo
		}
	}
	return filepath.Join(append([]string{r.newDir}, parts...)...)
}

// under is p relative to dir when p is dir or inside it.
func under(p, dir string) (string, bool) {
	p, dir = filepath.Clean(p), filepath.Clean(dir)
	if p == dir {
		return "", true
	}
	rel, ok := strings.CutPrefix(p, dir+string(filepath.Separator))
	return rel, ok
}

// move renames the folder, then the repository and its worktree in every
// thread, and repairs git's links both ways. Only the folder's own move is
// fatal; anything after it is noted and the rest carries on, since the
// records must follow the folder.
func (r *workspaceRename) move(ctx context.Context) error {
	if r.newDir != r.oldDir {
		if err := os.Rename(r.oldDir, r.newDir); err != nil {
			return err
		}
	}
	if r.oldRepo != "" {
		if err := os.Rename(filepath.Join(r.newDir, r.oldRepo), filepath.Join(r.newDir, r.newRepo)); err != nil {
			r.notes = append(r.notes, "repository not renamed: "+err.Error())
			r.oldRepo, r.newRepo = "", ""
		} else {
			threads, _ := os.ReadDir(filepath.Join(r.newDir, "threads"))
			for _, t := range threads {
				from := filepath.Join(r.newDir, "threads", t.Name(), r.oldRepo)
				if _, err := os.Lstat(from); err != nil {
					continue
				}
				if err := os.Rename(from, filepath.Join(r.newDir, "threads", t.Name(), r.newRepo)); err != nil {
					r.notes = append(r.notes, "worktree not renamed: "+err.Error())
				}
			}
		}
	}
	repos := make([]string, 0, len(r.worktrees))
	for name := range r.worktrees {
		repos = append(repos, name)
	}
	sort.Strings(repos)
	for _, name := range repos {
		checkout := filepath.Join(r.newDir, name)
		if name == r.oldRepo {
			checkout = filepath.Join(r.newDir, r.newRepo)
		}
		args := []string{"git", "-C", checkout, "worktree", "repair"}
		for _, wt := range r.worktrees[name] {
			args = append(args, r.path(wt))
		}
		if _, err := runner.Run(ctx, args); err != nil {
			r.notes = append(r.notes, fmt.Sprintf("git worktree repair in %s: %v", checkout, err))
		}
	}
	if err := r.renameRecipe(); err != nil {
		r.notes = append(r.notes, RecipeFile+" not updated: "+err.Error())
	}
	return nil
}

// renameRecipe puts the new name in the recipe: its name, when it was the
// workspace's, and the component of the renamed repository, unless the
// component names its path itself.
func (r *workspaceRename) renameRecipe() error {
	path := filepath.Join(r.newDir, RecipeFile)
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var doc map[string]json.RawMessage
	if err := json.Unmarshal(b, &doc); err != nil {
		return err
	}
	changed := false
	var name string
	if json.Unmarshal(doc["name"], &name) == nil && name == r.oldName {
		doc["name"], _ = json.Marshal(r.newName)
		changed = true
	}
	var comps map[string]json.RawMessage
	if r.oldRepo != "" && json.Unmarshal(doc["components"], &comps) == nil {
		var c struct {
			Path string `json:"path"`
		}
		if raw, ok := comps[r.oldRepo]; ok && json.Unmarshal(raw, &c) == nil && c.Path == "" {
			if _, taken := comps[r.newRepo]; !taken {
				comps[r.newRepo] = raw
				delete(comps, r.oldRepo)
				doc["components"], _ = json.Marshal(comps)
				changed = true
			}
		}
	}
	if !changed {
		return nil
	}
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(out, '\n'), 0o644)
}

// renameComponents gives a thread's records of the renamed repository its
// new name: the worktree list, the review mark, and its pull requests.
func (r *workspaceRename) renameComponents(t *model.Thread) {
	if r.oldRepo == "" {
		return
	}
	for i, c := range t.Components {
		if c == r.oldRepo {
			t.Components[i] = r.newRepo
		}
	}
	sort.Strings(t.Components)
	if v, ok := t.Reviewed[r.oldRepo]; ok {
		delete(t.Reviewed, r.oldRepo)
		t.Reviewed[r.newRepo] = v
	}
	for i := range t.PRs {
		if t.PRs[i].Component == r.oldRepo {
			t.PRs[i].Component = r.newRepo
		}
	}
}

// moveClaudeProjects moves each Claude Code project folder named after a
// path that moved: the folder itself, its repositories, and every
// directory one or two levels into threads/. Claude names a project by its
// real working directory, so the old names are taken from the resolved
// folder. A folder already at the new name is left, and so is the old one.
func (r *workspaceRename) moveClaudeProjects(home string) {
	projects := filepath.Join(home, ".claude", "projects")
	paths := []string{r.oldReal}
	var walk func(rel string, depth int)
	walk = func(rel string, depth int) {
		entries, err := os.ReadDir(filepath.Join(r.newDir, rel))
		if err != nil {
			return
		}
		for _, e := range entries {
			if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			child := filepath.Join(rel, e.Name())
			paths = append(paths, filepath.Join(r.oldReal, r.unrename(child)))
			if depth > 1 {
				walk(child, depth-1)
			}
		}
	}
	walk("", 1)
	walk("threads", 2)
	for _, old := range paths {
		from := filepath.Join(projects, transcript.Encode(old))
		to := filepath.Join(projects, transcript.Encode(realPath(r.path(old))))
		if from == to {
			continue
		}
		if _, err := os.Lstat(from); err != nil {
			continue
		}
		if _, err := os.Lstat(to); err == nil {
			r.notes = append(r.notes, fmt.Sprintf("%s exists; %s left where it is", to, from))
			continue
		}
		_ = os.Rename(from, to)
	}
}

// unrename is the inverse of path's repository rename on a path relative
// to the folder: the name the directory had before.
func (r *workspaceRename) unrename(rel string) string {
	if r.oldRepo == "" {
		return rel
	}
	parts := strings.Split(rel, string(filepath.Separator))
	switch {
	case parts[0] == r.newRepo:
		parts[0] = r.oldRepo
	case len(parts) >= 3 && parts[0] == "threads" && parts[2] == r.newRepo:
		parts[2] = r.oldRepo
	}
	return filepath.Join(parts...)
}

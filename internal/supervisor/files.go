package supervisor

// Files: what `e` in the TUI and `lzr thread files` list, the files of a
// thread worth opening for a quick read or edit. The ones its agents
// touched in their recent turns come first, the last touched on top; then
// the rest of the thread's diff against main, the last changed on top. A
// file that is gone (deleted, or outside the thread's worktrees) is left
// out: there is nothing to open.

import (
	"context"
	"os"
	pathpkg "path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/nornscode/lazersword/internal/proto"
)

// touchTools are the tool calls that name a file, and what each did to it.
var touchTools = map[string]string{
	"Edit": "edit", "MultiEdit": "edit", "NotebookEdit": "edit", "Write": "write", "Read": "read",
}

// ThreadFiles lists the thread's files for thread.files.
func (s *Service) ThreadFiles(ctx context.Context, p proto.ThreadRef) (proto.ThreadFilesResult, *proto.Error) {
	w, t, perr := s.reviewTarget(p.Thread)
	if perr != nil {
		return proto.ThreadFilesResult{}, perr
	}
	if w.Kind == "managed" {
		return proto.ThreadFilesResult{}, &proto.Error{Code: proto.ErrUnavailable, Message: t.Name + " lives inside a container; nothing outside it can open its files"}
	}
	res := proto.ThreadFilesResult{Dir: t.Dir}
	seen := map[string]int{} // path -> index in res.Files

	// What the agents touched, from the turns the tailer keeps.
	s.mu.Lock()
	var ids []string
	for _, a := range s.agents {
		if a.ThreadID == t.ID {
			ids = append(ids, a.ID)
		}
	}
	s.mu.Unlock()
	roots := []string{filepath.Clean(t.Dir)}
	if r := realPath(t.Dir); r != roots[0] {
		roots = append(roots, r)
	}
	tl := s.tails()
	tl.mu.Lock()
	for _, id := range ids {
		st := tl.states[id]
		if st == nil {
			continue
		}
		for _, e := range st.ring {
			touch := touchTools[e.Tool]
			if e.Role != "tool" || touch == "" || e.Side != "" {
				continue
			}
			rel := relUnder(roots, e.Arg)
			if rel == "" {
				continue
			}
			if i, ok := seen[rel]; ok {
				f := &res.Files[i]
				if e.At.After(f.At) {
					f.At = e.At
					if f.Touch != "edit" && f.Touch != "write" || touch != "read" {
						f.Touch = touch
					}
				}
				continue
			}
			seen[rel] = len(res.Files)
			res.Files = append(res.Files, proto.ThreadFile{Path: rel, Touch: touch, At: e.At})
		}
	}
	tl.mu.Unlock()

	// The diff against main, uncommitted and untracked files included.
	if snap, err := s.readTrees(ctx, &w, t); err == nil {
		if out, err := s.shIn(ctx, &w, namesScript(t.Dir, snap)); err == nil {
			for _, line := range strings.Split(out, "\n") {
				repo, rest, ok := strings.Cut(line, "\t")
				if !ok {
					continue
				}
				status, path, ok := strings.Cut(rest, "\t")
				if !ok || status == "D" {
					continue
				}
				rel := pathpkg.Join(repo, path)
				if i, ok := seen[rel]; ok {
					res.Files[i].Status = status
					continue
				}
				seen[rel] = len(res.Files)
				res.Files = append(res.Files, proto.ThreadFile{Path: rel, Status: status})
			}
		}
	}

	// Keep what is there to open; date the untouched by their last change.
	kept := res.Files[:0]
	for _, f := range res.Files {
		info, err := os.Stat(filepath.Join(t.Dir, f.Path))
		if err != nil || info.IsDir() {
			continue
		}
		if f.Touch == "" {
			f.At = info.ModTime()
		}
		f.Repo, _, _ = strings.Cut(f.Path, "/")
		kept = append(kept, f)
	}
	res.Files = kept
	sortFiles(res.Files)
	return res, nil
}

// sortFiles puts the touched first, then the rest, each newest first.
func sortFiles(files []proto.ThreadFile) {
	sort.SliceStable(files, func(i, j int) bool {
		ti, tj := files[i].Touch != "", files[j].Touch != ""
		if ti != tj {
			return ti
		}
		return files[i].At.After(files[j].At)
	})
}

// relUnder is path relative to the first root that holds it, or "" when
// none does. A path cut short for a row (ending in …) is never one.
func relUnder(roots []string, path string) string {
	if path == "" || strings.HasSuffix(path, "…") || !filepath.IsAbs(path) {
		return ""
	}
	path = filepath.Clean(path)
	for _, root := range roots {
		rel, err := filepath.Rel(root, path)
		if err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
	}
	return ""
}

// namesScript prints "REPO\tSTATUS\tPATH" for each file of each repository
// that differs from its base.
func namesScript(dir string, snap *reviewSnap) string {
	names := make([]string, 0, len(snap.trees))
	for name := range snap.trees {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		tr := snap.trees[name]
		if tr.base == tr.tree {
			continue
		}
		b.WriteString("( cd " + q(pathpkg.Join(dir, name)) + " && git -c core.quotePath=false diff --no-renames --name-status " +
			q(tr.base) + " " + q(tr.tree) + " | sed " + q("s|^|"+name+"\t|") + " )\n")
	}
	return b.String()
}

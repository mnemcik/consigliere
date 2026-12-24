package session

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/mnemcik/consigliere/internal/gitx"
)

// ResumeFile returns the path of a project's pause cursor (written by the
// wrap skill's pause mode) under the workspace root.
func ResumeFile(wsRoot, project string) string {
	return filepath.Join(wsRoot, "projects", project, "resume.md")
}

// resumeLookupTimeout bounds the git call that lists worktrees. Paused state
// is read from the SessionEnd hook, whose budget is short (1.5 s, shared with
// the badge lock wait); a slow or broken git falls back to the caller's own
// checkout. A var so that tests can widen it on a busy machine; production
// code never changes it.
var resumeLookupTimeout = 400 * time.Millisecond

// Checkout is the workspace as checked out in one worktree of its repository.
type Checkout struct {
	Dir    string // the workspace root in that worktree
	Branch string // the branch checked out there; "" when detached or unknown
	Own    bool   // the caller's own checkout
	Top    string // the worktree's top folder, which Dir is in or equal to; "" for the caller's own

	// As in gitx.Worktree. With Misread, Top can be another folder than the
	// worktree's.
	Prunable, Locked, Misread bool
	// NoWorkspace is set for the main worktree when the workspace isn't where
	// git lists it. When its git folder is elsewhere (a submodule, or git init
	// --separate-git-dir), git lists it by the path of that folder, and only
	// from inside it can the checkout be found.
	NoWorkspace bool
}

// Checkouts returns the workspace in every worktree of its repository: the
// caller's own checkout (wsRoot) first, then the same workspace directory in
// each other worktree. The pause-mode wrap writes resume.md in the session
// worktree and commits it to the unlanded session branch, so a session started
// in the main checkout (or in another worktree) only finds it there. A
// workspace nested below the git top level is mapped to the same subdirectory
// of each worktree. Outside git, or when git fails, only wsRoot is returned.
func Checkouts(wsRoot string) []Checkout {
	cs, _ := CheckoutsWithin(wsRoot, resumeLookupTimeout)
	var out []Checkout
	seen := map[string]bool{}
	for _, c := range cs {
		if dir := canonical(c.Dir); !seen[dir] {
			seen[dir] = true
			out = append(out, c)
		}
	}
	return out
}

// CheckoutsWithin is Checkouts with the caller's own time limit for git. When
// the other worktrees couldn't be listed it returns wsRoot alone and an error,
// also outside git, which it can't tell from a git that failed.
//
// Each worktree is returned, also when the workspace folder in it is a link to
// the one in another worktree; Checkouts keeps only the first of the two that
// git lists, and always the caller's own. Worktrees whose own
// paths lead to one folder count as one, the first that git lists, except one
// that is Misread: it is another worktree than its path says.
func CheckoutsWithin(wsRoot string, timeout time.Duration) ([]Checkout, error) {
	if wsRoot == "" {
		return nil, nil
	}
	own := Checkout{Dir: wsRoot, Own: true}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	top := gitx.ShowToplevel(ctx, wsRoot)
	if top == "" {
		return []Checkout{own}, errors.New("git found no repository here")
	}
	rel, err := filepath.Rel(canonical(top), canonical(wsRoot))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return []Checkout{own}, errors.New("the workspace isn't inside the repository git names")
	}
	list, err := gitx.WorktreeList(ctx, wsRoot)
	if err != nil {
		return []Checkout{own}, err
	}
	out := []Checkout{own}
	ownTop := canonical(top)
	seen := map[string]bool{ownTop: true}
	for i, w := range list {
		c := canonical(w.Path)
		dir := filepath.Join(w.Path, rel)
		lost := i == 0 && !w.Bare && !w.Misread && c != ownTop && noWorkspace(dir)
		if lost && ownGitDir(ctx, wsRoot, c) {
			c = ownTop
		}
		if !w.Misread {
			if c == ownTop {
				out[0].Branch = w.Branch
			}
			if seen[c] {
				continue
			}
			seen[c] = true
		}
		out = append(out, Checkout{Dir: dir, Branch: w.Branch, Top: w.Path,
			Prunable: w.Prunable, Locked: w.Locked, Misread: w.Misread, NoWorkspace: lost})
	}
	return out, nil
}

// noWorkspace reports whether there is no workspace in dir. An error other
// than a missing file says nothing.
func noWorkspace(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".cg.json"))
	return errors.Is(err, fs.ErrNotExist)
}

// ownGitDir reports whether path, the canonical path of the main worktree as
// git lists it, comes from the git folder of the worktree dir is in: that
// folder, or the one it is in when it is called .git.
func ownGitDir(ctx context.Context, dir, path string) bool {
	out, err := gitx.Run(ctx, dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return false
	}
	own := canonical(gitx.OSPath(out))
	return own == path || filepath.Base(own) == ".git" && filepath.Dir(own) == path
}

// HoldsPaused reports whether the pause cursor of the project folder called
// name is in checkout c, as PausedProjects finds it. The name has to come from
// the folder's directory entry: unlike a badge value it can be one that isn't
// PathSafe, such as a name with a control character.
func HoldsPaused(c Checkout, name string) bool {
	fi, err := os.Stat(ResumeFile(c.Dir, name))
	return err == nil && !fi.IsDir()
}

// canonical resolves symlinks so the same directory reached through two paths
// (on macOS /tmp and /private/tmp) compares equal. A path that cannot be
// resolved is only cleaned.
func canonical(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// Resume is one pause cursor: a project's resume.md in one checkout.
type Resume struct {
	Project  string
	File     string
	Checkout Checkout
}

// FindResume returns every resume.md for project across Checkouts(wsRoot),
// the caller's own checkout first.
func FindResume(wsRoot, project string) ([]Resume, error) {
	if wsRoot == "" || project == "" {
		return nil, nil
	}
	return findResume(Checkouts(wsRoot), project)
}

// findResume looks project's resume.md up in each checkout. A missing file is
// skipped. Any other error is returned when it comes from the caller's own
// checkout; from another worktree (a sibling directory the caller cannot read,
// an odd mount) it is skipped, so one bad worktree cannot break every lookup.
//
// A project that isn't PathSafe (a badge value such as "../x") builds no path:
// it has no resume, so it is never paused.
func findResume(cs []Checkout, project string) ([]Resume, error) {
	if !PathSafe(project) {
		return nil, nil
	}
	var found []Resume
	for _, c := range cs {
		f := ResumeFile(c.Dir, project)
		fi, err := os.Stat(f)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) || !c.Own {
				continue
			}
			return found, err
		}
		if fi.IsDir() { // as in pausedProjectsIn: a directory is not a cursor
			continue
		}
		found = append(found, Resume{Project: project, File: f, Checkout: c})
	}
	return found, nil
}

// IsPaused reports whether a project is paused: its resume.md exists in any
// worktree of the workspace (the wrap skill's pause mode writes it, and the
// resuming session deletes it once it has read it). A missing file means not
// paused; an error reading the caller's own checkout is returned.
func IsPaused(wsRoot, project string) (bool, error) {
	if wsRoot == "" || project == "" {
		return false, nil
	}
	return pausedIn(Checkouts(wsRoot), project)
}

func pausedIn(cs []Checkout, project string) (bool, error) {
	found, err := findResume(cs, project)
	return len(found) > 0, err
}

// PausedProjects lists every paused project across Checkouts(wsRoot), one
// entry per project (the caller's own checkout wins, then worktree order),
// sorted by project.
func PausedProjects(wsRoot string) []Resume {
	return pausedProjectsIn(Checkouts(wsRoot))
}

func pausedProjectsIn(cs []Checkout) []Resume {
	var out []Resume
	seen := map[string]bool{}
	for _, c := range cs {
		m, err := filepath.Glob(filepath.Join(c.Dir, "projects", "*", "resume.md"))
		if err != nil {
			continue
		}
		for _, f := range m {
			project := filepath.Base(filepath.Dir(f))
			if seen[project] {
				continue
			}
			// Glob also returns a dangling symlink; skipping it before marking
			// the project seen keeps a valid cursor in a later worktree visible.
			if fi, serr := os.Stat(f); serr != nil || fi.IsDir() {
				continue
			}
			seen[project] = true
			out = append(out, Resume{Project: project, File: f, Checkout: c})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Project < out[j].Project })
	return out
}

// MarkPaused records that a session paused its project: it sets the pause
// marker ("paused": true and "pausedAt") in the session's badge. The marker is
// what identifies the pausing session, so another session that worked on the
// same project, or one resuming it, is never mistaken for it. It reports
// whether a badge was marked; a session without a badge file is not an error.
func MarkPaused(root, sessionID string, now time.Time) (bool, error) {
	if !ValidSessionID(sessionID) {
		return false, fmt.Errorf("invalid session id %q", sessionID)
	}
	marked := false
	err := withBadgeLock(root, sessionID, func() error {
		path := ContextFile(root, sessionID)
		m, err := readContextMap(path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		m[keyPaused] = true
		m[keyPausedAt] = now.UTC().Format(time.RFC3339)
		marked = true
		return writeJSONAtomic(path, m)
	})
	return marked && err == nil, err
}

// Release ends a session's claim by deleting its badge file, so cg active no
// longer lists it and a later claim starts from a clean file. Releasing a
// session that has no badge file is not an error.
func Release(root, sessionID string) error {
	if !ValidSessionID(sessionID) {
		return fmt.Errorf("invalid session id %q", sessionID)
	}
	return withBadgeLock(root, sessionID, func() error { return removeBadge(root, sessionID) })
}

// HandOver retires the pausing session's claim on project when the caller
// resumes it: every other badge for the project that carries the pause marker.
// Other badges for the project, such as a session that already resumed it or a
// parallel session that never paused, are kept. It returns the retired session IDs,
// sorted. It does nothing when the project is not paused, so two sessions that
// claim the same fresh project both stay listed.
func HandOver(root, wsRoot, callerID, project string) ([]string, error) {
	paused, err := IsPaused(wsRoot, project)
	if err != nil || !paused {
		return nil, err
	}
	matches, err := filepath.Glob(filepath.Join(ContextDir(root), "*.json"))
	if err != nil {
		return nil, err
	}
	var retired []string
	for _, f := range matches {
		sid := strings.TrimSuffix(filepath.Base(f), ".json")
		if sid == callerID || !ValidSessionID(sid) {
			continue
		}
		// Re-read under that session's lock: it may be claiming the project
		// again (which clears its marker) at the same moment.
		released := false
		err := withBadgeLock(root, sid, func() error {
			c, rerr := ReadContext(root, sid)
			if rerr != nil || c == nil || c.Project != project || !c.Paused {
				return nil
			}
			released = true
			return removeBadge(root, sid)
		})
		if err != nil {
			return retired, err
		}
		if released {
			retired = append(retired, sid)
		}
	}
	sort.Strings(retired)
	return retired, nil
}

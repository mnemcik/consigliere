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

// resumeLookupTimeout bounds git's calls when a hook looks for paused projects.
// The SessionEnd hook's budget is short (1.5 s, shared with the badge lock
// wait), and the gate runs on every prompt. When git takes longer, the lookup
// is incomplete and says so (Found). A var so that tests can widen it on a busy machine; production
// code never changes it.
var resumeLookupTimeout = 400 * time.Millisecond

// Checkout is the workspace as checked out in one worktree of its repository.
type Checkout struct {
	Dir    string // the workspace root in that worktree
	Branch string // the branch checked out there; "" when detached or unknown
	Own    bool   // the caller's own checkout
	Main   bool   // the repository's main checkout; not set when git couldn't tell
	Top    string // the worktree's top folder, which Dir is in or equal to; "" for the caller's own

	// As in gitx.Worktree. With Misread, Top can be another folder than the
	// worktree's.
	Prunable, Locked, Misread bool
	// NoWorkspace is set for the main worktree when the workspace isn't where
	// git lists it. When its git folder is elsewhere (a submodule, or git init
	// --separate-git-dir), git lists it by the path of that folder, and only
	// from inside it can the checkout be found.
	NoWorkspace bool
	// Elsewhere is set with NoWorkspace when that folder isn't the main checkout, or
	// git couldn't tell: the real one, and what is in it, is out of cg's sight.
	Elsewhere bool
}

// CheckoutsWithin returns the workspace in every worktree of its repository: the
// caller's own checkout (wsRoot) first, then the same workspace directory in
// each other worktree. A workspace nested below the git top level is mapped to
// the same subdirectory of each worktree. git gets timeout for all its calls.
// When the other worktrees couldn't be listed it returns wsRoot alone and an
// error, also outside git, which it doesn't tell from a git that failed (LookUp
// does).
//
// Each worktree is returned, also when the workspace folder in it is a link to
// the one in another worktree; LookUp keeps only the first of the two that
// git lists, and always the caller's own. Worktrees whose own
// paths lead to one folder count as one, the first that git lists, except one
// that is Misread: it is another worktree than its path says.
func CheckoutsWithin(ctx context.Context, wsRoot string, timeout time.Duration) ([]Checkout, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cs, err := listCheckouts(ctx, wsRoot)
	if errors.Is(err, errOwnGitDir) {
		err = nil // the worktrees are listed
	}
	return cs, err
}

// Why listCheckouts couldn't tell all it should.
var (
	errNoRepository    = errors.New("git found no repository here")
	errOtherRepository = errors.New("the workspace isn't inside the repository git names")
	// errOwnGitDir comes with the full list: git didn't say whether its first
	// entry, where there is no workspace, is the caller's own checkout.
	errOwnGitDir = errors.New("git didn't name the worktree's git folder")
)

func listCheckouts(ctx context.Context, wsRoot string) ([]Checkout, error) {
	if wsRoot == "" {
		return nil, nil
	}
	own := Checkout{Dir: wsRoot, Own: true}
	top := gitx.ShowToplevel(ctx, wsRoot)
	if top == "" {
		return []Checkout{own}, errNoRepository
	}
	rel, err := filepath.Rel(canonical(top), canonical(wsRoot))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return []Checkout{own}, errOtherRepository
	}
	list, err := gitx.WorktreeList(ctx, wsRoot)
	if err != nil {
		return []Checkout{own}, err
	}
	var unsure error
	out := []Checkout{own}
	ownTop := canonical(top)
	seen := map[string]bool{ownTop: true}
	for i, w := range list {
		c := canonical(w.Path)
		dir := filepath.Join(w.Path, rel)
		elsewhere := false
		lost := i == 0 && !w.Bare && !w.Misread && c != ownTop && noWorkspace(dir)
		if lost {
			is, err := ownGitDir(ctx, wsRoot, c)
			if err != nil {
				unsure = errOwnGitDir
			}
			if is {
				c = ownTop
			} else {
				elsewhere = !isMain(ctx, w.Path)
			}
		}
		if !w.Misread {
			if c == ownTop {
				out[0].Branch = w.Branch
				out[0].Main = i == 0 && !w.Bare
			}
			if seen[c] {
				continue
			}
			seen[c] = true
		}
		out = append(out, Checkout{Dir: dir, Branch: w.Branch, Top: w.Path,
			Prunable: w.Prunable, Locked: w.Locked, Misread: w.Misread, NoWorkspace: lost, Elsewhere: elsewhere,
			Main: i == 0 && !w.Bare && !w.Misread && !lost})
	}
	return out, unsure
}

// noWorkspace reports whether there is no workspace in dir. An error other
// than a missing file says nothing.
func noWorkspace(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, ".cg.json"))
	return errors.Is(err, fs.ErrNotExist)
}

// isMain reports whether path, where git lists the main worktree, is that one or a
// bare repository, which has none. A git folder that is elsewhere is listed by its
// own path, and has no .git in it.
func isMain(ctx context.Context, path string) bool {
	if _, err := os.Lstat(filepath.Join(path, ".git")); err == nil {
		return true
	}
	bare, err := gitx.IsBare(ctx, path)
	return err == nil && bare
}

// ownGitDir reports whether path, the canonical path of the main worktree as
// git lists it, comes from the git folder of the worktree dir is in: that
// folder, or the one it is in when it is called .git.
func ownGitDir(ctx context.Context, dir, path string) (bool, error) {
	out, err := gitx.RunRaw(ctx, dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return false, err
	}
	// Only git's line ending: the folder's name can end in a space.
	own := canonical(gitx.OSPath(strings.TrimSuffix(string(out), "\n")))
	return own == path || filepath.Base(own) == ".git" && filepath.Dir(own) == path, nil
}

// HoldsPaused reports whether the pause cursor of the project folder called
// name is in checkout c, as Lookup.Paused finds it. The name has to come from
// the folder's directory entry: unlike a badge value it can be one that isn't
// PathSafe, such as a name with a control character.
func HoldsPaused(c Checkout, name string) bool {
	fi, err := os.Stat(ResumeFile(c.Dir, name))
	return err == nil && !fi.IsDir()
}

// mayHoldPaused is HoldsPaused, and also true when cg can't look. The lookup then
// meets the same error under the project's new name, and says so.
func mayHoldPaused(c Checkout, name string) bool {
	fi, err := os.Stat(ResumeFile(c.Dir, name))
	if err != nil {
		return !absent(err)
	}
	return !fi.IsDir()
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
	Project  string // the new name, for a renamed project
	Folder   string // the project's folder in the checkout, which can have the old name
	Recorded bool   // the record of renames has Folder, so landing the branch usually renames it
	File     string
	Checkout Checkout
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
		delete(m, keyHold) // handed over: nobody waits here any more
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
// resumes it: every other badge for the project, under any of its names, that
// carries the pause marker.
// Other badges for the project, such as a session that already resumed it or a
// parallel session that never paused, are kept. It returns the retired session IDs,
// sorted. It does nothing when no pause was found, so two sessions that
// claim the same fresh project both stay listed, and a claim isn't taken over
// on a lookup that couldn't tell. found is what l.Find gave for project: the
// caller tells the user about the same pauses, so they are looked up only once.
func HandOver(root string, l *Lookup, found Found, callerID, project string) ([]string, error) {
	if len(found.Resumes) == 0 {
		return nil, nil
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
			if rerr != nil || c == nil || !c.Paused || l.names.project(c.Project) != l.names.project(project) {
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

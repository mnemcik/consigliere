package session

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// AddRepoWorktree records e in the session's "repoWorktrees" array, creating
// the session-context directory and file when absent and keeping every other
// field. An entry with the same path is replaced. Paths are stored with '/'.
// A value under the key that isn't an array is replaced by a new one; elements
// that aren't entries for e's path are kept as they are.
func AddRepoWorktree(root, sessionID string, e RepoWorktree) error {
	if !ValidSessionID(sessionID) {
		return fmt.Errorf("invalid session id %q", sessionID)
	}
	if err := os.MkdirAll(ContextDir(root), 0o755); err != nil {
		return err
	}
	return withBadgeLock(root, sessionID, func() error {
		file := ContextFile(root, sessionID)
		m, err := readContextMap(file)
		if errors.Is(err, fs.ErrNotExist) {
			m, err = map[string]any{}, nil
		}
		if err != nil {
			return err
		}
		list, _ := withoutRepoWorktree(m[keyRepoWorktrees], e.Path)
		list = append(list, map[string]any{
			"repo":   filepath.ToSlash(e.Repo),
			"path":   filepath.ToSlash(e.Path),
			"branch": e.Branch,
		})
		m[keyRepoWorktrees] = list
		return writeJSONAtomic(file, m)
	})
}

// ClearRepoWorktree removes the session's "repoWorktrees" entries for path,
// deleting the array when it is left empty, and reports whether it removed
// any. The file keeps its modification time when the badge lock was taken.
// A missing state file is left missing.
func ClearRepoWorktree(root, sessionID, path string) (bool, error) {
	if !ValidSessionID(sessionID) {
		return false, fmt.Errorf("invalid session id %q", sessionID)
	}
	cleared := false
	// withBadgeLock without hiding whether the lock was taken: the
	// modification time is kept only under the lock. acquireBadgeLock fails
	// open after its wait, so a writer that went ahead unlocked and renamed
	// between the stat and this rename loses its content to this one, which
	// carries the older time; the window is the read-modify-write's own.
	lock := acquireBadgeLock(lockFile(root, sessionID))
	if lock != nil {
		defer unlockFile(lock)
	}
	err := func() error {
		file := ContextFile(root, sessionID)
		// Stat before the read, so the time kept is no newer than the
		// content the replacement is built from.
		fi, serr := os.Stat(file)
		m, err := readContextMap(file)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		list, removed := withoutRepoWorktree(m[keyRepoWorktrees], path)
		if !removed {
			return nil
		}
		if len(list) == 0 {
			delete(m, keyRepoWorktrees)
		} else {
			m[keyRepoWorktrees] = list
		}
		cleared = true
		// The badge's modification time is its liveness (cg active): keep
		// it, so clearing a record doesn't make a stale session live again.
		// The time is set on the replacement before it is renamed into
		// place, so a writer whose rename comes after this one keeps its
		// own time.
		var keep time.Time
		if serr == nil && lock != nil {
			keep = fi.ModTime()
		}
		return writeJSONAtomicAt(file, m, keep)
	}()
	return cleared, err
}

// ClearRepoWorktreeAll removes the entries for path from every session's
// "repoWorktrees" under root, as ClearWorktreeAll does for "worktree".
func ClearRepoWorktreeAll(root, path string) error {
	return forEachRecording(root, func(m map[string]any) bool {
		_, removed := withoutRepoWorktree(m[keyRepoWorktrees], path)
		return removed
	}, func(id string) error {
		_, err := ClearRepoWorktree(root, id, path)
		return err
	})
}

// withoutRepoWorktree returns the elements of a "repoWorktrees" value that
// aren't entries for path, and whether it dropped any. A value that isn't an
// array yields no elements.
func withoutRepoWorktree(v any, path string) ([]any, bool) {
	arr, _ := v.([]any)
	out := make([]any, 0, len(arr))
	removed := false
	for _, el := range arr {
		if obj, ok := el.(map[string]any); ok {
			if p, _ := obj["path"].(string); sameRecordedPath(p, path) {
				removed = true
				continue
			}
		}
		out = append(out, el)
	}
	return out, removed
}

// RepoWorktreeHolder is another live session that records worktrees of a
// repository: its ID, its project ("" without one) and the worktrees' paths.
type RepoWorktreeHolder struct {
	SessionID string
	Project   string
	Paths     []string
}

// RepoWorktreeHolders lists the sessions under root, other than
// opts.ExcludeSessionID, whose state file records a worktree of repo (its
// main worktree root) and whose badge is live: its modification time within
// opts.DirtyWindow when dirty, else within opts.ActiveWindow, as
// ActiveProjects judges it. Sessions without a project count too. Results are
// sorted by session ID. An unreadable state file is skipped.
//
//nolint:gocritic // by value on purpose, as ActiveProjects
func RepoWorktreeHolders(root, repo string, opts ActiveOptions) ([]RepoWorktreeHolder, error) {
	entries, err := os.ReadDir(ContextDir(root))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []RepoWorktreeHolder
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || e.IsDir() || !ValidSessionID(id) || id == opts.ExcludeSessionID {
			continue
		}
		fi, serr := os.Stat(ContextFile(root, id))
		if serr != nil {
			continue
		}
		c, rerr := ReadContext(root, id)
		if rerr != nil || c == nil || !withinWindow(c.Dirty, fi.ModTime(), &opts) {
			continue
		}
		var paths []string
		for _, w := range c.RepoWorktrees {
			if sameRecordedPath(w.Repo, repo) {
				paths = append(paths, w.Path)
			}
		}
		if len(paths) > 0 {
			out = append(out, RepoWorktreeHolder{SessionID: id, Project: c.Project, Paths: paths})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SessionID < out[j].SessionID })
	return out, nil
}

// withinWindow reports whether a badge last written at mtime is live: within
// opts.DirtyWindow when dirty, else within opts.ActiveWindow.
func withinWindow(dirty bool, mtime time.Time, opts *ActiveOptions) bool {
	window := opts.ActiveWindow
	if dirty {
		window = opts.DirtyWindow
	}
	return opts.Now.Sub(mtime) <= window
}

package session

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Session states reported by ActiveProjects.
const (
	StateLive   = "live"   // a claimed badge within its liveness window
	StatePaused = "paused" // the project has a resume.md; nobody is on it now
	StateStale  = "stale"  // a badge outside its liveness window (listed only with All)
)

// ActiveSession is one entry in the active-work listing: a live session
// derived from a badge file, or a paused project derived from its resume.md
// (SessionID is then the pausing session's, when its badge still exists).
type ActiveSession struct {
	Project   string
	Area      string
	Dirty     bool
	MTime     time.Time
	SessionID string
	State     string
	// Worktree is the badge's recorded worktree (OS path form), or "".
	Worktree string
	// RepoWorktrees are the badge's recorded worktrees of external
	// repositories (OS path form).
	RepoWorktrees []RepoWorktree
}

// ActiveOptions configures ActiveProjects.
type ActiveOptions struct {
	// WorkspaceRoot is where projects/<slug>/resume.md is looked up. Empty
	// disables paused detection.
	WorkspaceRoot string
	// Now is injected so callers control the clock (tests stay deterministic).
	Now time.Time
	// ActiveWindow and DirtyWindow bound how long an unreleased badge counts
	// as live after its last write: a dirty badge within DirtyWindow, a clean
	// one within ActiveWindow. They only matter for sessions that ended
	// without releasing their claim (crash, closed terminal, no wrap); an
	// end-mode wrap releases the claim and deletes the badge.
	ActiveWindow, DirtyWindow time.Duration
	// ExcludeSessionID drops the caller's own session from the listing.
	// It has no effect with All.
	ExcludeSessionID string
	// All lists every readable badge: badges without a project and badges
	// outside their window too (the latter with StateStale), and no session
	// is excluded. Paused detection is unchanged, and only a live or paused
	// badge covers its project's paused entry.
	All bool
}

// ActiveProjects lists live sessions and paused projects. While a project has
// a resume.md, the badge carrying the pause marker (the session that paused
// it) is reported as paused, whatever its age. Other badges for the project,
// such as a session resuming it, are treated as live. A paused
// project with no badge left, and no live session resuming it, is listed from
// its resume.md. Badges without a project, and badges outside their window,
// are skipped unless opts.All is set. Results are sorted by project, then
// state, then session ID.
//
//nolint:gocritic // by value on purpose: one call per command, and the caller's options are never changed
func ActiveProjects(root string, opts ActiveOptions) ([]ActiveSession, error) {
	matches, err := filepath.Glob(filepath.Join(ContextDir(root), "*.json"))
	if err != nil {
		return nil, err
	}
	checkouts := Checkouts(opts.WorkspaceRoot) // one worktree scan for every badge
	var out []ActiveSession
	covered := map[string]bool{} // projects already reported by a badge
	for _, f := range matches {
		sid := strings.TrimSuffix(filepath.Base(f), ".json")
		if !opts.All && sid == opts.ExcludeSessionID {
			continue
		}
		c, mtime, rerr := readBadge(f, sid)
		if rerr != nil || (c.Project == "" && !opts.All) {
			continue
		}
		s := ActiveSession{
			Project: c.Project, Area: c.Area, Dirty: c.Dirty,
			MTime: mtime, SessionID: sid, State: StateLive,
			Worktree: c.Worktree, RepoWorktrees: c.RepoWorktrees,
		}
		if c.Project != "" {
			paused, perr := pausedIn(checkouts, c.Project)
			if perr != nil {
				return nil, perr
			}
			if paused && c.Paused {
				s.State = StatePaused
				covered[c.Project] = true
				out = append(out, s)
				continue
			}
		}
		if !withinWindow(c.Dirty, mtime, &opts) {
			if opts.All {
				s.State = StateStale // listed, but covers no paused project
				out = append(out, s)
			}
			continue
		}
		if c.Project != "" {
			covered[c.Project] = true
		}
		out = append(out, s)
	}
	out = append(out, pausedWithoutBadge(checkouts, covered)...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Project != out[j].Project {
			return out[i].Project < out[j].Project
		}
		if out[i].State != out[j].State {
			return out[i].State < out[j].State
		}
		return out[i].SessionID < out[j].SessionID
	})
	return out, nil
}

// readBadge reads one badge state file for the listing: the badge and its
// modification time. The file is opened once (see openBadge: links aren't
// followed, and the open doesn't block), must be a regular file on the open
// descriptor (see badgeIsFile), and both the content and the time come from
// that descriptor, so a link, a FIFO, a device or a directory named like a
// badge is skipped rather than read or waited on, and an entry swapped in
// after the listing was taken is checked like any other.
func readBadge(path, sid string) (*Context, time.Time, error) {
	if !ValidSessionID(sid) {
		return nil, time.Time{}, fmt.Errorf("invalid session id %q", sid)
	}
	f, err := openBadge(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return nil, time.Time{}, err
	}
	if !badgeIsFile(f, fi) {
		return nil, time.Time{}, fmt.Errorf("%s: not a regular file", path)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, time.Time{}, err
	}
	c, err := parseContext(data)
	if err != nil {
		return nil, time.Time{}, err
	}
	return c, fi.ModTime(), nil
}

// pausedWithoutBadge lists paused projects (projects/*/resume.md in any
// worktree of the workspace, see Checkouts) that no badge already reported,
// as paused or as a live resuming session. A project paused in two worktrees
// is listed once.
func pausedWithoutBadge(cs []Checkout, seen map[string]bool) []ActiveSession {
	var out []ActiveSession
	for _, r := range pausedProjectsIn(cs) {
		if seen[r.Project] {
			continue
		}
		fi, serr := os.Stat(r.File)
		if serr != nil {
			continue
		}
		out = append(out, ActiveSession{Project: r.Project, MTime: fi.ModTime(), State: StatePaused})
	}
	return out
}

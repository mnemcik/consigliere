package session

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Session states reported by ActiveProjects.
const (
	StateLive   = "live"   // a claimed badge within its liveness window, or on hold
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
	// Hold is the hold of a live session, or nil.
	Hold *Hold
}

// ActiveOptions configures ActiveProjects.
type ActiveOptions struct {
	// WorkspaceRoot is where projects/<slug>/resume.md is looked up. Empty
	// disables paused detection.
	WorkspaceRoot string
	// LookupLimit bounds git's calls when it lists the worktrees. Zero is the
	// hooks' short limit.
	LookupLimit time.Duration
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
	// Unreadable, when set, gets each badge that is there but can't be read, also
	// a link or a folder in a badge's place, so the caller knows that the listing
	// isn't complete.
	Unreadable func(sessionID string, err error)
}

// ActiveProjects lists live sessions and paused projects. While a project has
// a resume.md, the badge carrying the pause marker (the session that paused
// it) is reported as paused, whatever its age. Other badges for the project,
// such as a session resuming it, are treated as live. A paused
// project with no badge left, and no live session resuming it, is listed from
// its resume.md. Badges without a project, and badges outside their window,
// are skipped unless opts.All is set. A renamed project is one project, listed
// under its new name, also where a badge or a folder has the old one. Results are sorted by project, then
// state, then session ID.
//
// incomplete says why paused projects can be missing from the listing, and is ""
// when cg could look everywhere (see Found). A badge with the pause marker then
// counts as paused where the lookup couldn't tell: the marker goes when somebody
// resumes the project.
//
//nolint:gocritic // by value on purpose: one call per command, and the caller's options are never changed
func ActiveProjects(root string, opts ActiveOptions) (sessions []ActiveSession, incomplete string, err error) {
	matches, err := filepath.Glob(filepath.Join(ContextDir(root), "*.json"))
	if err != nil {
		return nil, "", err
	}
	limit := opts.LookupLimit
	if limit == 0 {
		limit = resumeLookupTimeout
	}
	l := LookUp(context.Background(), opts.WorkspaceRoot, limit) // one worktree scan for every badge
	var out []ActiveSession
	covered := map[string]bool{} // projects already reported by a badge
	for _, f := range matches {
		sid := strings.TrimSuffix(filepath.Base(f), ".json")
		if !opts.All && sid == opts.ExcludeSessionID {
			continue
		}
		c, mtime, rerr := readContextAt(root, sid)
		if rerr != nil && opts.Unreadable != nil && ValidSessionID(sid) &&
			(!errors.Is(rerr, fs.ErrNotExist) || errors.Is(rerr, errNotBadgeFile)) {
			opts.Unreadable(sid, rerr)
		}
		if rerr != nil || (c.Project == "" && !opts.All) {
			continue
		}
		s := ActiveSession{
			Project: l.names.project(c.Project), Area: c.Area, Dirty: c.Dirty,
			MTime: mtime, SessionID: sid, State: StateLive,
			Worktree: c.Worktree, RepoWorktrees: c.RepoWorktrees,
		}
		if c.Project != "" {
			found, perr := l.Find(c.Project)
			if perr != nil {
				return nil, "", perr
			}
			if c.Paused && (len(found.Resumes) > 0 || found.Unknown()) {
				s.State = StatePaused
				covered[s.Project] = true
				out = append(out, s)
				continue
			}
		}
		s.Hold = c.Hold
		if !isLive(c, mtime, &opts) {
			if opts.All {
				s.State = StateStale // listed, but covers no paused project
				out = append(out, s)
			}
			continue
		}
		if c.Project != "" {
			covered[s.Project] = true
		}
		out = append(out, s)
	}
	paused := l.Paused()
	out = append(out, pausedWithoutBadge(paused.Resumes, covered)...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Project != out[j].Project {
			return out[i].Project < out[j].Project
		}
		if out[i].State != out[j].State {
			return out[i].State < out[j].State
		}
		return out[i].SessionID < out[j].SessionID
	})
	return out, paused.Incomplete, nil
}

// pausedWithoutBadge lists the paused projects that no badge already reported,
// as paused or as a live resuming session. A project paused in two worktrees
// is listed once.
func pausedWithoutBadge(paused []Resume, seen map[string]bool) []ActiveSession {
	var out []ActiveSession
	for _, r := range paused {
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

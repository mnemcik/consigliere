package session

import (
	"context"
	"errors"
	"fmt"
)

// EndSession releases a session's claim when the agent reports that the
// session ended (for Claude Code, the SessionEnd hook: exit, /clear, /resume,
// logout). Only a clean, unpaused claim is released:
//
//   - a dirty badge is kept, because the session ended without a wrap and its
//     worktree may hold unlanded work; cg active keeps listing it within the
//     dirty window, and a resumed session (same ID) keeps its recorded
//     worktree;
//   - the badge carrying the pause marker is kept while its project's
//     resume.md exists, because a pause keeps its claim until another session
//     resumes the project. It is also kept when the lookup couldn't tell: a
//     deleted badge doesn't come back.
//
// A badge that is kept loses its hold: a closed session waits for nobody.
//
// It reports whether the claim was released. A session without a badge file
// is not an error.
func EndSession(root, wsRoot, sessionID string) (bool, error) {
	if !ValidSessionID(sessionID) {
		return false, fmt.Errorf("invalid session id %q", sessionID)
	}
	// Resolve the worktrees before taking the lock: the SessionEnd budget is
	// shared between the lock wait and the git call.
	l := LookUp(context.Background(), wsRoot, resumeLookupTimeout)
	released := false
	err := withBadgeLock(root, sessionID, func() error {
		c, err := ReadContext(root, sessionID)
		if err != nil || c == nil {
			return err
		}
		if c.Dirty {
			return dropHold(root, sessionID)
		}
		if c.Paused {
			found, err := l.Find(c.Project)
			if err != nil || len(found.Resumes) > 0 || found.Unknown() {
				return errors.Join(err, dropHold(root, sessionID))
			}
		}
		if err := removeBadge(root, sessionID); err != nil {
			return err
		}
		released = true
		return nil
	})
	return released, err
}

package worktree

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/pause"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// backup is a landed session branch as it was right before cg deleted it. A
// /wrap pause pushes the branch to origin as a backup; once the work has landed
// that copy has no use, and the next pause of the project couldn't push over it.
type backup struct {
	branch  string
	tip     string
	landing string
	reflog  []string // the commits the branch was at, or nil when they don't count
}

// remoteBranchCommit and deleteRemoteBranch are gitx's; a test makes them fail
// or steps in between.
var (
	remoteBranchCommit = gitx.RemoteOwnBranchCommit
	deleteRemoteBranch = gitx.DeleteRemoteBranch
)

// backupOf reads what decides about origin's copy of branch, which ends at tip.
// It must run before the branch is deleted: its reflog goes with it. nil means
// that cg leaves origin alone. A forced removal judges no commit, so it never
// gets here.
func (o *RemoveOptions) backupOf(ctx context.Context, branch, tip, landing string) *backup {
	if o.Backup == BackupKeep || o.Local || o.BranchPrefix != workspace.DefaultBranchPrefix || !strings.HasPrefix(branch, o.BranchPrefix) {
		return nil
	}
	b := &backup{branch: branch, tip: tip, landing: landing}
	if o.Backup == BackupDirect {
		// An error reads as "no entry", which keeps the copy.
		if out, err := gitx.Run(ctx, o.Root, realObjects, "rev-list", "--walk-reflogs", "refs/heads/"+branch, "--"); err == nil {
			b.reflog = strings.Fields(out)
		}
	}
	return b
}

// delete removes the copy from origin when the local branch had its last
// commit. What goes wrong is a warning: the worktree and the branch are gone.
func (b *backup) delete(ctx context.Context, root string, logf func(string, ...any)) {
	at, err := remoteBranchCommit(ctx, root, "origin", b.branch)
	switch {
	case errors.Is(err, gitx.ErrNoRemoteBranch):
		return
	case err != nil:
		logf("warning: could not check the backup of %s on origin, so one may be left there: %v\n", b.branch, err)
		return
	case !b.had(ctx, root, at):
		logf("kept %s on origin: its last commit %s isn't known to be part of what landed\n", b.branch, at)
		return
	}
	if err := deleteRemoteBranch(ctx, root, "origin", b.branch, at); err != nil {
		logf("warning: could not delete the backup %s on origin (last commit %s): %v\n", b.branch, at, err)
		logf("to delete it later: git push --force-with-lease=refs/heads/%s:%s origin :refs/heads/%s\n", b.branch, at, b.branch)
		return
	}
	logf("deleted the backup %s on origin (last commit %s)\n", b.branch, at)
}

// had reports whether commit is one the local branch ended with or, where
// nobody else's work can be on origin's copy, one a pause left on it before the
// branch was rebased or reset.
func (b *backup) had(ctx context.Context, root, commit string) bool {
	return isAncestor(ctx, root, commit, b.tip) ||
		slices.Contains(b.reflog, commit) && len(pause.OnRev(ctx, root, commit, b.landing)) > 0
}

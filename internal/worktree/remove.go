package worktree

import (
	"context"
	"io"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
)

// Remove deletes the session worktree for slug and its local branch, refusing
// (ExitDirty) when the branch has commits not yet landed on the landing branch
// unless opt.Force. It will not run from inside the worktree being removed.
//
// A dirty working tree (modified, staged or untracked files) is a second,
// independent refusal, also ExitDirty and also overridden by opt.Force — which
// then deletes those files along with the worktree. Callers should treat an
// unforced success as evidence that the worktree was both landed and clean,
// and must not infer from "the branch is landed" alone that removal is
// lossless.
//
// That guarantee is this function's, not git's: git worktree remove honours
// status.showUntrackedFiles, so before this check existed an untracked-only
// worktree could be deleted silently under `=no`.
//
// Ports remove-session-worktree.sh. Status goes to logw.
func Remove(ctx context.Context, slug string, opt Options, logw io.Writer) error {
	return RemoveOn(ctx, slug, "", opt, logw)
}

// RemoveOn is Remove with branch, when not empty, as the branch to delete
// instead of BranchPrefix+slug: outside a workspace, the branch checked out
// in the worktree at "<root>--<slug>" (CheckedOutBranch).
//
// What it prints reads neutralised, as Land's: each value it logs, and an
// error it returns on one line (the worktree path and the branch carry the
// prefixes from .cg.json, which a cloned workspace can set).
func RemoveOn(ctx context.Context, slug, branch string, opt Options, logw io.Writer) error {
	return RemoveOnBefore(ctx, slug, branch, opt, nil, logw)
}

// Before is a step RemoveOnBefore runs right before it deletes the worktree at
// path. An error stops the removal with the worktree and the branch kept.
// When git then refuses to delete the worktree (a locked worktree, one with
// submodules), RemoveOnBefore calls undo, when not nil, to reverse the step.
type Before func(path string) (undo func() error, err error)

// RemoveOnBefore is RemoveOn with before, when not nil, run after every check
// that can refuse the removal has passed and right before the worktree is
// deleted. It doesn't run when there is no worktree to delete.
func RemoveOnBefore(ctx context.Context, slug, branch string, opt Options, before Before, logw io.Writer) error { //nolint:gocritic // Options by value, as RemoveOn
	if err := removeOn(ctx, slug, branch, &opt, before, logw); err != nil {
		return neutralError{err}
	}
	return nil
}

func removeOn(ctx context.Context, slug, branch string, opt *Options, before Before, logw io.Writer) error {
	if !ValidSlug(slug) {
		return cgerr.New(cgerr.ExitUsage, "invalid slug %q — must match [a-z0-9][a-z0-9._-]*", slug)
	}
	logf := neutralLogf(logw)

	worktreePath := opt.worktreePath(slug)
	if branch == "" {
		branch = opt.branch(slug)
	}
	branchRef := "refs/heads/" + branch
	landing := opt.landingRef()

	// Refuse to remove the worktree we're standing in.
	if top := gitx.ShowToplevel(ctx, "."); top != "" && resolve(top) == resolve(worktreePath) {
		return cgerr.New(cgerr.ExitUsage,
			"cwd is inside the worktree to be removed (%s) — cd elsewhere first", worktreePath)
	}

	if err := opt.fetchLanding(ctx); err != nil {
		return err
	}

	// Safety: block on unlanded commits unless forced.
	if gitx.RefExists(ctx, opt.Root, branchRef) && !gitx.IsAncestor(ctx, opt.Root, branchRef, landing) {
		if !opt.Force {
			unlanded, err := gitx.LogOneline(ctx, opt.Root, landing+".."+branchRef)
			if err != nil {
				return err
			}
			logf("branch %s has unlanded commits:\n%s\n", branch, textLines(unlanded))
			logf("land them first (cg worktree land) or re-run with --force to discard\n")
			return cgerr.New(cgerr.ExitDirty, "unlanded commits on branch %s", branch)
		}
		logf("WARNING: discarding unlanded commits on %s (--force)\n", branch)
	}

	// Remove the worktree if it's still registered.
	paths, err := gitx.WorktreePaths(ctx, opt.Root)
	if err != nil {
		return err
	}
	if containsPath(paths, worktreePath) {
		// Safety: block on a dirty working tree unless forced. This is the
		// authoritative check, not a friendlier wrapper around git's: git's own
		// refusal honours status.showUntrackedFiles, so under `=no` it deletes
		// an untracked-only worktree silently with exit 0. StatusPorcelain
		// overrides that, and reports the paths so the message can name them.
		if !opt.Force {
			dirty, err := gitx.StatusPorcelain(ctx, worktreePath)
			if err != nil {
				return err
			}
			if dirty != "" {
				logf("worktree %s has uncommitted changes:\n%s\n", worktreePath, textLines(dirty))
				logf("commit or discard them, or re-run with --force to delete them\n")
				return cgerr.New(cgerr.ExitDirty, "uncommitted changes in worktree %s", worktreePath)
			}
		}
		var undo func() error
		if before != nil {
			var err error
			if undo, err = before(worktreePath); err != nil {
				return err
			}
		}
		logf("removing worktree %s\n", worktreePath)
		if err := gitx.WorktreeRemove(ctx, opt.Root, worktreePath, opt.Force); err != nil {
			// Undo only when git refused: one that failed partway through
			// deleting has unregistered the worktree, and what it left is
			// no worktree to move anything back into.
			if undo != nil {
				now, lerr := gitx.WorktreePaths(ctx, opt.Root)
				switch {
				case lerr != nil:
					logf("could not tell whether git still has worktree %s (%v); not undoing the step before the removal\n", worktreePath, lerr)
				case !containsPath(now, worktreePath):
					logf("git failed partway through removing worktree %s (it is no longer registered); not undoing the step before the removal\n", worktreePath)
				default:
					if uerr := undo(); uerr != nil {
						logf("could not undo the step before the removal: %v\n", uerr)
					}
				}
			}
			return err
		}
	} else {
		logf("no worktree at %s (already removed or never created)\n", worktreePath)
	}

	// Delete the branch if present. Always -D: the real safety check (merged to
	// the landing ref) already ran above; -d would spuriously refuse when the
	// local landing branch lags origin (observed 2026-04-24).
	if gitx.RefExists(ctx, opt.Root, branchRef) {
		logf("deleting branch %s\n", branch)
		if err := gitx.BranchDelete(ctx, opt.Root, branch); err != nil {
			return err
		}
	} else {
		logf("no branch %s (already deleted or never created)\n", branch)
	}

	logf("done\n")
	return nil
}

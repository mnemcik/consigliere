package worktree

import (
	"context"
	"errors"
	"io"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// worktreeRemove is gitx.WorktreeRemove; a test makes it fail partway.
var worktreeRemove = gitx.WorktreeRemove

// Remove deletes the session worktree for slug and its local branch, refusing
// (ExitDirty) when the branch has commits not yet landed on the landing branch
// (judgeLanded, which also recognises a squash merge) unless opt.Force. It
// will not run from inside the worktree being removed.
//
// A dirty working tree (modified, staged or untracked files, also a modified one
// that git was told not to report: gitx.HiddenEdits) is a second,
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
	return RemoveWith(ctx, slug, &RemoveOptions{Options: opt, Branch: branch}, logw)
}

// RemoveOptions is Options with what only a removal takes.
type RemoveOptions struct {
	Options
	// Branch, when not empty, is the branch to delete (RemoveOn).
	Branch string
	// MergedHead, when not empty, is the full ID of the last commit of a pull
	// request the caller verified as merged. A branch at exactly that commit
	// counts as landed. It never skips the check for uncommitted work.
	MergedHead string
	// CheckIgnored refuses the removal, also a forced one, when the worktree is
	// locked, has a submodule, or has an ignored file that is neither recreatable
	// nor the same in the main checkout nor named in Discard.
	CheckIgnored bool
	// Discard names ignored paths of the worktree that may go (CheckIgnored only).
	Discard []string
	// Backup says what happens to origin's copy of a landed session branch.
	Backup BackupMode
}

// BackupMode is what a removal does with origin's copy of a session branch.
type BackupMode int

const (
	// BackupKeep leaves origin alone: the repository isn't the session's workspace.
	BackupKeep BackupMode = iota
	// BackupPR deletes the copy when its last commit is the local tip or an
	// ancestor of it. The copy is also a pull request's branch.
	BackupPR
	// BackupDirect also deletes it when it is at a pause's commit that the local
	// branch had before a rebase or reset. Only pauses push it there.
	BackupDirect
)

// branchLeftError is an error from after the worktree went: only the branch, if any,
// is left.
type branchLeftError struct{ error }

func (e branchLeftError) Unwrap() error { return e.error }

// WorktreeGone reports whether RemoveWith, which returned err, got as far as
// the branch: it deleted the worktree or found none.
func WorktreeGone(err error) bool {
	var left branchLeftError
	return err == nil || errors.As(err, &left)
}

// RemoveWith is RemoveOn with every option a removal takes.
func RemoveWith(ctx context.Context, slug string, opt *RemoveOptions, logw io.Writer) error {
	if err := removeWith(ctx, slug, opt, logw); err != nil {
		return neutralError{err}
	}
	return nil
}

func removeWith(ctx context.Context, slug string, opt *RemoveOptions, logw io.Writer) error {
	if !ValidSlug(slug) {
		return cgerr.New(cgerr.ExitUsage, "invalid slug %q — must match [a-z0-9][a-z0-9._-]*", slug)
	}
	logf := neutralLogf(logw)

	worktreePath := opt.worktreePath(slug)
	branch := opt.Branch
	if branch == "" {
		branch = opt.branch(slug)
	}
	if !gitx.PlainBranchName(ctx, opt.Root, branch) {
		return cgerr.New(cgerr.ExitUsage, "%q is not a branch name cg accepts", branch)
	}
	branchRef := gitx.BranchRef(branch)
	// cg never removes the landing branch, nor an alias of it. Where it can't tell
	// which one that is, it removes nothing, also not with --force.
	named := gitx.BranchRef(opt.LandingBranch)
	landingRef := named
	if opt.Local {
		var err error
		if landingRef, err = opt.localLandingRef(ctx); err != nil {
			return cgerr.Wrap(cgerr.ExitDirty, err)
		}
	}
	target, err := gitx.RefTarget(ctx, opt.Root, branchRef)
	if err != nil {
		return cgerr.Wrap(cgerr.ExitDirty, err)
	}
	namedTarget, err := gitx.RefTarget(ctx, opt.Root, named)
	if err != nil {
		return cgerr.Wrap(cgerr.ExitDirty, err)
	}
	for _, own := range []string{branchRef, target} {
		for _, ref := range []string{landingRef, named, namedTarget} {
			same, err := gitx.SameRef(ctx, opt.Root, own, ref)
			if err != nil {
				return err
			}
			if same {
				return cgerr.New(cgerr.ExitDirty, "%s is the landing branch, which cg never removes — check worktree.landingBranch in %s",
					branch, workspace.ConfigFile)
			}
		}
	}

	// Refuse to remove the worktree we're standing in.
	if top := gitx.ShowToplevel(ctx, "."); top != "" && resolve(top) == resolve(worktreePath) {
		return cgerr.New(cgerr.ExitUsage,
			"cwd is inside the worktree to be removed (%s) — cd elsewhere first", worktreePath)
	}

	// Before the fetch, so that nothing it does can change what is judged.
	tip, err := gitx.RefCommit(ctx, opt.Root, branchRef)
	if err != nil {
		if !opt.Force {
			logf("can't read branch %s, so nothing shows whether it has landed; re-run with --force to discard it\n", branch)
			return cgerr.Wrap(cgerr.ExitDirty, err)
		}
		logf("WARNING: can't read branch %s: %v\n", branch, err)
	}

	landing, err := opt.landingCommit(ctx, landingRef)
	if err != nil {
		if opt.Local {
			logf("can't read the landing branch %s; repair it first, or correct worktree.landingBranch in %s\n", opt.LandingBranch, workspace.ConfigFile)
			return cgerr.Wrap(cgerr.ExitDirty, err)
		}
		return err
	}

	// Safety: block on unlanded commits unless forced. A forced removal goes
	// ahead either way, so it only asks whether the tip is an ancestor.
	judged := "" // the branch's last commit as judged; "" when there is no branch
	if tip != "" {
		if opt.Force {
			if landing == "" || !gitx.IsAncestor(ctx, opt.Root, tip, landing) {
				logf("WARNING: discarding unlanded commits on %s (--force)\n", branch)
			}
		} else {
			v := judgeLanded(ctx, opt.Root, tip, landing, opt.MergedHead)
			if !v.landed {
				if landing == "" {
					logf("branch %s has commits that may not have landed\n", branch)
				} else if unlanded, err := gitx.LogOneline(ctx, opt.Root, landing+".."+tip); err != nil {
					logf("branch %s has unlanded commits, but git can't list them: %v\n", branch, err)
				} else {
					logf("branch %s has unlanded commits:\n%s\n", branch, textLines(unlanded))
				}
				logf("%s\n", v.why)
				logf("if its pull request is merged, pass that pull request's last commit with --merged-head <commit>;\n" +
					"otherwise land the commits first (cg worktree land) or re-run with --force to discard them\n")
				return cgerr.New(cgerr.ExitDirty, "unlanded commits on branch %s", branch)
			}
			if v.by != "" {
				logf("branch %s has landed: %s\n", branch, v.by)
			}
			judged = tip
		}
	}

	// The verdict is about one commit, so an unforced removal goes on only
	// while the branch still ends there: another process may commit meanwhile.
	unmoved := func() error {
		if opt.Force {
			return nil
		}
		if now, err := gitx.RefCommit(ctx, opt.Root, branchRef); err == nil && now == judged {
			return nil
		}
		return cgerr.New(cgerr.ExitDirty, "branch %s changed or disappeared during the removal; run the command again", branch)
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
			if err := refuseUncommitted(ctx, worktreePath, logf); err != nil {
				return err
			}
		}
		var gone []goneFile // the ignored files the removal deletes
		if opt.CheckIgnored {
			var err error
			if gone, err = opt.checkIgnored(ctx, worktreePath, logf); err != nil {
				return err
			}
		} else {
			gone = plainIgnored(ctx, worktreePath, logf)
		}
		// Listing the ignored files can take a while, and git's own look before it deletes
		// leaves out marked files and, under status.showUntrackedFiles=no, new ones.
		// What is saved from here until git deletes the files can still be lost.
		if !opt.Force {
			if err := refuseUncommitted(ctx, worktreePath, logf); err != nil {
				return err
			}
		}
		err := unmoved()
		if err == nil {
			logf("removing worktree %s\n", worktreePath)
			// Before git starts: when it fails partway, nothing shows reliably
			// which of them it deleted.
			logGone(gone, logf)
			err = worktreeRemove(ctx, opt.Root, worktreePath, opt.Force)
		}
		if err != nil {
			return err
		}
	} else {
		logf("no worktree at %s (already removed or never created)\n", worktreePath)
	}

	// Delete the branch if present. Never git's own "is it merged" check (-d):
	// the real one already ran above, and git's would spuriously refuse when
	// the local landing branch lags origin (observed 2026-04-24).
	moved := func() error {
		if unmoved() == nil {
			return nil
		}
		return branchLeftError{cgerr.New(cgerr.ExitDirty,
			"branch %s changed or disappeared during the removal, so cg didn't delete it; its worktree is gone", branch)}
	}
	if err := moved(); err != nil {
		return err
	}
	// With no branch judged, an unforced removal deletes none, also not one
	// that appears right now.
	left, lerr := gitx.RefCommit(ctx, opt.Root, branchRef)
	switch {
	case judged != "":
		backup := opt.backupOf(ctx, branch, judged, landing)
		logf("deleting branch %s\n", branch)
		if err := gitx.BranchDeleteAt(ctx, opt.Root, branch, judged); err != nil {
			// It may have moved since that check: git then deleted nothing.
			if merr := moved(); merr != nil {
				return merr
			}
			return branchLeftError{err}
		}
		if err := gitx.BranchForgetConfig(ctx, opt.Root, branch); err != nil {
			logf("warning: could not remove the configuration of branch %s: %v\n", branch, err)
		}
		if backup != nil {
			backup.delete(ctx, opt.Root, logf)
		}
	case opt.Force && (left != "" || lerr != nil):
		logf("deleting branch %s\n", branch)
		if err := gitx.BranchDelete(ctx, opt.Root, branch); err != nil {
			return branchLeftError{err}
		}
	default:
		logf("no branch %s (already deleted or never created)\n", branch)
	}

	logf("done\n")
	return nil
}

// refuseUncommitted returns an error when the worktree at path has uncommitted changes,
// and lists them, the ones git was told not to report included.
func refuseUncommitted(ctx context.Context, path string, logf func(string, ...any)) error {
	dirty, err := gitx.StatusPorcelain(ctx, path)
	if err != nil {
		return err
	}
	// The changes git status keeps quiet about, because it was told to.
	hidden, err := hiddenEdits(ctx, path)
	if err != nil {
		return err
	}
	if dirty == "" && len(hidden) == 0 {
		return nil
	}
	if dirty != "" {
		logf("worktree %s has uncommitted changes:\n%s\n", path, textLines(dirty))
	}
	if len(hidden) > 0 {
		logf("worktree %s has changed files that git was told not to report:\n%s\n", path, nameLines(hidden))
		logf("to make git report them again, run both of these in the worktree:\n" +
			"  git update-index --no-skip-worktree -- <path>\n" +
			"  git update-index --no-assume-unchanged -- <path>\n")
	}
	logf("commit or discard them, or re-run with --force to delete them\n")
	return cgerr.New(cgerr.ExitDirty, "uncommitted changes in worktree %s", path)
}

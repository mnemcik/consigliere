package worktree

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/pause"
	"github.com/mnemcik/consigliere/internal/rename"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// englishGit is the environment for git commands whose messages gitError
// parses: LC_ALL=C keeps them in English.
var englishGit = []string{"LC_ALL=C"}

// defaultMaxRetries is the number of non-fast-forward rebase+retry cycles the
// direct-to-main strategy attempts before giving up (matches the bash helper).
const defaultMaxRetries = 2

// LandOptions configures a land operation.
type LandOptions struct {
	// WorktreeDir is the session worktree the land runs from (its HEAD is what
	// gets landed). Defaults to the caller's cwd when empty.
	WorktreeDir string
	// BranchPrefix is the expected session-branch prefix (e.g. "session/").
	BranchPrefix string
	// LandingBranch is the branch to land onto (e.g. "main").
	LandingBranch string
	// Strategy is "direct-to-main", "pr" or "local". Callers resolve an unset
	// value with EffectiveStrategy; empty here means the default.
	Strategy string
	// TargetSHA, when set, asserts that commit is reachable from HEAD before
	// landing — an optional manual reachability guard. No caller requires it
	// (the wrap skill, ≥1.1.0, invokes land bare); retained as a manual convenience.
	TargetSHA string
	// MaxRetries bounds the non-ff rebase+retry loop (0 → defaultMaxRetries).
	MaxRetries int
	// AnyBranch (outside a workspace) lets a linked worktree at
	// "<repo>--<slug>" land whatever branch it is on, except the landing
	// branch: `cg worktree create --branch` makes such worktrees (Q4).
	AnyBranch bool
	// Names makes the renames of the landing branch in the branch's commits. Nil
	// outside a workspace.
	Names *NamesOptions
}

// LandResult reports the outcome of a land.
type LandResult struct {
	Strategy string
	SHA      string // direct-to-main: the landed commit
	PRURL    string // pr: the created/opened pull request URL
	// Unverified (direct-to-main): the push succeeded but the remote could
	// not be re-read to confirm it, because it became unreachable.
	Unverified bool
}

// Land lands the session worktree's HEAD onto the landing branch.
//
// local: no remote. Rebases onto the local landing branch when needed and
// fast-forwards it to HEAD, together with the checkout that holds it (see
// landLocal).
//
// direct-to-main: pushes HEAD → origin/<landingBranch>; on a non-ff rejection
// it fetches, rebases onto origin/<landingBranch>, and retries (up to
// MaxRetries). A rebase conflict leaves the rebase in progress and returns
// ExitConflict. A detached HEAD is lazy-converted to "<branchPrefix><slug>"
// first. Ports land-worktree-commit.sh and preserves its exit-code contract.
//
// pr: pushes the session branch to origin and opens a pull request via `gh`
// (no rebase-onto-main); returns the PR URL.
//
// What Land prints reads neutralised, as CreateOn's: the branch and the
// landing branch come from .cg.json (worktree.branchPrefix, the landing
// branch), which a cloned workspace can set, and paths, git's and gh's
// messages can hold any character. Each value Land logs is neutralised
// (neutralLogf), and an error it returns reads neutralised on one line
// (neutralError).
func Land(ctx context.Context, opt *LandOptions, logw io.Writer) (LandResult, error) {
	res, err := land(ctx, opt, logw)
	if err != nil {
		return LandResult{}, neutralError{err}
	}
	return res, nil
}

// textLines is a neutralLogf argument whose line breaks are kept (git's
// one-line-per-entry output): each line is neutralised on its own.
type textLines string

// neutralLogf returns a logf for w that neutralises each string and error
// argument before it is formatted (an error's lines are joined with " | ", as
// neutralError's), so no value can break or add a line; the format's own
// line breaks stay, and so do a textLines argument's. Write errors are
// ignored: diagnostics must never fail the operation.
func neutralLogf(w io.Writer) func(string, ...any) {
	return func(format string, a ...any) {
		shown := make([]any, len(a))
		for i, v := range a {
			switch v := v.(type) {
			case textLines:
				shown[i] = neutraliseLines(string(v))
			case string:
				shown[i] = session.Neutralise(v)
			case error:
				shown[i] = neutralError{v}.Error()
			default:
				shown[i] = v
			}
		}
		_, _ = fmt.Fprintf(w, format, shown...)
	}
}

func land(ctx context.Context, opt *LandOptions, logw io.Writer) (res LandResult, err error) {
	logf := neutralLogf(logw)

	dir := opt.WorktreeDir
	branchPrefix := opt.BranchPrefix
	if branchPrefix == "" {
		branchPrefix = workspace.DefaultBranchPrefix
	}
	landingBranch := opt.LandingBranch
	if landingBranch == "" {
		landingBranch = workspace.DefaultLandingBranch
	}
	strategy := opt.Strategy
	if strategy == "" {
		strategy = workspace.DefaultLandingStrategy
	}

	// A detached HEAD gets a branch below, once the checks up to there pass.
	detached := gitx.IsDetached(ctx, dir)
	if detached {
		if err := checkStrategy(ctx, dir, strategy, landingBranch); err != nil {
			return LandResult{}, err
		}
	}

	branch, err := sessionBranch(ctx, dir, branchPrefix, landingBranch, detached, opt.AnyBranch)
	if err != nil {
		return LandResult{}, err
	}

	// Optional manual reachability guard: the named SHA must be part of this branch.
	//
	// Slug tolerance: callers sometimes pass the session slug here by analogy
	// with `worktree create <slug>` / `remove <slug>`. The arg is redundant for
	// land — it always lands THIS worktree's HEAD — so when it names this
	// worktree (the slug or the full session branch) accept it as the no-arg
	// case instead of failing, and proceed as if no SHA was given.
	if opt.TargetSHA != "" {
		slug, ok := strings.CutPrefix(branch, branchPrefix)
		pathSlug := slug
		if opt.AnyBranch || !ok {
			// Outside a workspace the slug is also the worktree path's
			// (--branch), from its top level (land may run in a subdirectory).
			top := gitx.ShowToplevel(ctx, dir)
			if top == "" {
				top = dir
			}
			pathSlug = slugFromWorktree(ctx, top)
			if !ok {
				slug = pathSlug
			}
		}
		switch {
		case opt.TargetSHA == slug || opt.TargetSHA == pathSlug || opt.TargetSHA == branch:
			logf("note: %q is this worktree's slug, not a commit; landing HEAD (the <sha> arg is optional — run with no args)\n", opt.TargetSHA)
		case !gitx.CommitishExists(ctx, dir, opt.TargetSHA):
			return LandResult{}, cgerr.New(cgerr.ExitUsage,
				"%q is neither a commit reachable from HEAD nor this worktree's slug (%s); "+
					"land takes an optional <sha> — usually run it with no args from the worktree",
				opt.TargetSHA, slug)
		case !gitx.IsAncestor(ctx, dir, opt.TargetSHA, "HEAD"):
			return LandResult{}, cgerr.New(cgerr.ExitAssertFail,
				"%s is not reachable from HEAD (%s)", opt.TargetSHA, branch)
		}
	}

	// A /wrap pause cursor must never land: on the landing branch it would
	// mark the project paused from every checkout, for good. The session that
	// resumed the project deletes it, and the deletion has to be committed.
	landing, err := gitx.RefTip(ctx, dir, landingRef(landingBranch, strategy == workspace.StrategyLocal))
	if err != nil {
		landing = "" // every cursor counts then
	}
	if cursors := pause.OnRev(ctx, dir, "HEAD", landing); len(cursors) > 0 {
		// The cursor paths are tree entries on the branch, which can name any
		// directory: the message prints them neutralised. ":(top,literal)" makes
		// each path top-level relative and a "*" in it no wildcard, so the suggested command works from any
		// directory of the worktree; the commit pathspec keeps anything else
		// that is staged out of it. Each pathspec is shell-quoted, and a name
		// that neutralising changed gets no command: the "?" in it could name
		// another file.
		names := session.Neutralise(strings.Join(cursors, ", "))
		printable := true
		specs := make([]string, len(cursors))
		for i, c := range cursors {
			printable = printable && session.Printable(c)
			specs[i] = session.ShellWord(":(top,literal)" + c)
		}
		fix := "delete it and commit only the deletion (its path holds characters cg doesn't print, " +
			"shown as ?, so no command is given)"
		if printable {
			paths := strings.Join(specs, " ")
			fix = fmt.Sprintf("delete it and commit only the deletion "+
				"(git rm -f -- %s && git commit -m \"Drop pause cursor\" -- %s)", paths, paths)
		}
		return LandResult{}, cgerr.New(cgerr.ExitDirty,
			"HEAD carries the /wrap pause cursor %s, so the project is still paused. "+
				"If the work has resumed, %s, then land; "+
				"to stop mid-work again, pause instead of landing",
			names, fix)
	}

	if detached {
		logf("detached HEAD detected; creating %s at HEAD\n", branch)
		if err := gitx.CheckoutNewBranch(ctx, dir, branch); err != nil {
			return LandResult{}, err
		}
	}

	retries := opt.MaxRetries
	if retries <= 0 {
		retries = defaultMaxRetries
	}

	names := &redoer{opt: opt.Names, dir: dir, branch: branch, logf: logf}
	defer func() {
		if err == nil || names.redone {
			names.tidy(ctx)
		}
	}()
	switch strategy {
	case workspace.StrategyDirectToMain, workspace.StrategyPR:
		if err := requireOrigin(ctx, dir, fmt.Sprintf("%q", strategy)); err != nil {
			return LandResult{}, err
		}
		if strategy == workspace.StrategyPR {
			return landPR(ctx, dir, branch, landingBranch, names, logf)
		}
		return landDirect(ctx, dir, branch, landingBranch, retries, names, logf)
	case workspace.StrategyLocal:
		return landLocal(ctx, dir, branch, landingBranch, retries, names, logf)
	default:
		return LandResult{}, unknownStrategy(strategy)
	}
}

func unknownStrategy(strategy string) error {
	return cgerr.New(cgerr.ExitUsage,
		"unknown landing strategy %q (want %q, %q or %q)",
		strategy, workspace.StrategyDirectToMain, workspace.StrategyPR, workspace.StrategyLocal)
}

// checkStrategy fails when the repository lacks what the strategy lands on.
func checkStrategy(ctx context.Context, dir, strategy, landingBranch string) error {
	switch strategy {
	case workspace.StrategyDirectToMain, workspace.StrategyPR:
		if err := requireOrigin(ctx, dir, fmt.Sprintf("%q", strategy)); err != nil {
			return err
		}
		if strategy == workspace.StrategyPR {
			return requireGH() // it needs no copy of the landing branch
		}
		return fetchCopy(ctx, dir, landingBranch)
	case workspace.StrategyLocal:
		return checkLocalLanding(ctx, dir, landingBranch)
	}
	return unknownStrategy(strategy)
}

// checkLocalLanding fails when the local landing branch doesn't exist, or is an
// alias that doesn't lead to a branch.
func checkLocalLanding(ctx context.Context, dir, landingBranch string) error {
	local, err := gitx.LocalBranch(ctx, dir, landingBranch)
	if err != nil {
		return cgerr.Wrap(cgerr.ExitLandingBlocked, err)
	}
	if !gitx.RefExists(ctx, dir, gitx.BranchRef(local)) {
		return noLanding(dir, landingBranch, true)
	}
	return nil
}

func requireGH() error {
	if _, err := exec.LookPath("gh"); err != nil {
		return cgerr.New(cgerr.ExitUsage,
			"pr landing strategy requires the GitHub CLI (gh) on PATH: %v", err)
	}
	return nil
}

// sessionBranch returns the current branch, or for a detached HEAD the one to make,
// "<branchPrefix><slug>" (slug derived from the worktree dir name), and refuses
// to land from a non-session branch. With anyBranch, a branch without the
// prefix is a session branch too when dir is a linked worktree at
// "<repo>--<slug>" and the branch is not landingBranch.
func sessionBranch(ctx context.Context, dir, branchPrefix, landingBranch string, detached, anyBranch bool) (string, error) {
	if detached {
		slug := slugFromWorktree(ctx, dir)
		branch := branchPrefix + slug
		if branch == landingBranch {
			return "", cgerr.New(cgerr.ExitUsage,
				"HEAD is detached in a worktree whose session branch would be %q, the landing branch — refusing", branch)
		}
		return branch, nil
	}
	branch, err := gitx.HeadBranch(ctx, dir)
	if err != nil {
		return "", err
	}
	// The landing branch is never a session branch, also when it has the
	// prefix (an origin/HEAD naming `session/release`).
	if strings.HasPrefix(branch, branchPrefix) && branch != landingBranch {
		return branch, nil
	}
	if anyBranch && branch != landingBranch {
		if root, rerr := gitx.CommonRoot(ctx, dir); rerr == nil && LinkedSlug(ctx, root, dir) != "" {
			return branch, nil
		}
	}
	if anyBranch {
		return "", cgerr.New(cgerr.ExitUsage,
			"HEAD is on %q, which is the landing branch or not in a session worktree (<repo>--<slug>) — refusing", branch)
	}
	return "", cgerr.New(cgerr.ExitUsage,
		"HEAD is on %q, not %s* — refusing", branch, branchPrefix)
}

// slugFromWorktree derives the session slug from the worktree directory name by
// stripping the "<main-workspace-basename>--" prefix (the worktree naming
// convention). Falls back to the bare basename if the prefix is absent.
func slugFromWorktree(ctx context.Context, dir string) string {
	base := filepath.Base(resolve(dir))
	if root, err := gitx.CommonRoot(ctx, dir); err == nil {
		if slug, ok := strings.CutPrefix(base, filepath.Base(root)+"--"); ok {
			return slug
		}
	}
	return base
}

// fetchCopy fetches the landing branch, and fails when this clone keeps no copy of it.
func fetchCopy(ctx context.Context, dir, landingBranch string) error {
	if err := gitx.Fetch(ctx, dir, "origin", gitx.BranchRef(landingBranch)); err != nil {
		return remoteFailure(err)
	}
	tip, err := gitx.RefTip(ctx, dir, gitx.OriginRef(landingBranch))
	if err == nil && tip == "" {
		err = noLanding(dir, landingBranch, false)
	}
	return err
}

func landDirect(ctx context.Context, dir, branch, landingBranch string, maxRetries int, names *redoer, logf func(string, ...any)) (LandResult, error) {
	landingRef, shown := gitx.OriginRef(landingBranch), originLabel(landingBranch)

	if err := fetchCopy(ctx, dir, landingBranch); err != nil {
		return LandResult{}, err
	}

	if _, err := names.rebase(ctx, landingRef, shown); err != nil {
		return LandResult{}, err
	}

	landed, pushed := "", false
	for attempt := 1; attempt <= maxRetries+1; attempt++ {
		// Read before each push, and pushed by its ID: what is checked below, and
		// what the hints name, is the commit that was pushed.
		var err error
		if landed, err = resolveLanded(ctx, dir, "HEAD"); err != nil {
			return LandResult{}, fmt.Errorf("could not read the commit to land, so it was not pushed: %w", err)
		}
		logf("attempt %d: pushing %s → %s\n", attempt, branch, shown)
		err = gitx.Push(ctx, dir, "origin", landed, landingBranch)
		if err == nil {
			logf("push succeeded\n")
			pushed = true
			break
		}
		// An unreachable remote or refused credentials is not a non-ff
		// rejection: a rebase cannot fix it, so stop and say what to check.
		if gitx.IsRemote(err) {
			return LandResult{}, remoteFailure(fmt.Errorf("push to %s failed: %w", shown, err))
		}
		if attempt >= maxRetries+1 {
			return LandResult{}, cgerr.Wrap(cgerr.ExitPushFail,
				fmt.Errorf("push failed after %d retries: %w", maxRetries, err))
		}
		logf("push rejected (non-ff); fetching and rebasing onto %s\n", shown)
		if err := gitx.Fetch(ctx, dir, "origin", gitx.BranchRef(landingBranch)); err != nil {
			return LandResult{}, remoteFailure(err)
		}
		if done, err := names.rebase(ctx, landingRef, shown); err != nil {
			return LandResult{}, err
		} else if done {
			continue
		}
		if err := gitx.Rebase(ctx, dir, landingRef); err != nil {
			where := conflictedFiles(ctx, dir)
			return LandResult{}, cgerr.New(cgerr.ExitConflict,
				"rebase conflict — resolve with 'git rebase --continue' then re-run. "+rename.DataNotice+" Conflicts: %s", where)
		}
	}
	if !pushed { // defensive; the loop either breaks on success or returns above
		return LandResult{}, cgerr.New(cgerr.ExitPushFail, "push did not complete")
	}

	return confirmPushed(ctx, dir, landed, landingBranch, false, nil, logf)
}

// confirmPushed checks that the commit landed, which was just pushed, is on
// the landing branch at origin, and brings the local landing branch up to it.
// locked says that the caller has the workspace's lock. merge has more options
// for git merge, as in advanceLanding.
func confirmPushed(ctx context.Context, dir, landed, landingBranch string, locked bool, merge []string, logf func(string, ...any)) (LandResult, error) {
	landingRef, shown := gitx.OriginRef(landingBranch), originLabel(landingBranch)
	// Defense-in-depth: confirm the commit actually landed on the remote branch. The
	// push has already succeeded, so a failure here must not read as a failed
	// land: it means only that the remote could not be re-read.
	if err := fetchToVerify(ctx, dir, landingBranch, logf); err != nil {
		// The fetch is part of the check: the push already moved the local
		// tracking ref, so merge-base alone would pass without the remote.
		// The landing branch (from .cg.json) is shell-quoted in the command,
		// and one that neutralising changed or that starts with "-" gets no
		// command.
		confirm := landConfirmText(landingBranch, landed)
		// A cancelled land (Ctrl-C during a retry) takes this path too: it
		// still says the push succeeded, and git cannot run on a dead ctx.
		if !errors.Is(err, gitx.ErrRemoteUnreachable) || ctx.Err() != nil {
			return LandResult{}, cgerr.Wrap(cgerr.ExitAssertFail,
				fmt.Errorf("push succeeded; could not verify: %w\n%s", err, confirm))
		}
		// git push exited 0, so the remote accepted the ref update; only the
		// read-back is missing. Report success with a warning, not a failure.
		logf("warning: push succeeded; could not verify — the remote was still unreachable after %d retries: %v\n  %s\n",
			verifyRetries, err, confirm)
		syncLandingCheckout(ctx, dir, landingBranch, locked, merge, logf)
		return LandResult{Strategy: workspace.StrategyDirectToMain, SHA: landed, Unverified: true}, nil
	}
	if !gitx.IsAncestor(ctx, dir, landed, landingRef) {
		return LandResult{}, cgerr.New(cgerr.ExitAssertFail,
			"post-push assertion failed: %s is NOT on %s", landed, shown)
	}
	logf("assertion passed: %s is on %s\n", landed, shown)
	syncLandingCheckout(ctx, dir, landingBranch, locked, merge, logf)
	return LandResult{Strategy: workspace.StrategyDirectToMain, SHA: landed}, nil
}

// resolveLanded reads the commit a push is to land. A variable so tests can
// make it fail.
var resolveLanded = gitx.RevParse

// verifyFetch is the post-push verification fetch. A variable so tests can make
// the remote unreachable after a push that succeeded.
var verifyFetch = gitx.Fetch

// verifyRetries is how many times the verification fetch is retried while the
// remote is unreachable, verifyRetryDelay the pause before each retry (a
// variable so tests can shorten it).
const verifyRetries = 2

var verifyRetryDelay = 3 * time.Second

// verifyAttemptTimeout bounds each verification fetch. On a network that drops
// packets silently, git waits out the OS connect timeout (over a minute), so
// without a bound the retries would hold a land that already succeeded for
// minutes. A variable so tests can shorten it.
var verifyAttemptTimeout = 20 * time.Second

// fetchToVerify runs the verification fetch, retrying only an unreachable
// remote: a transient network drop right after a push is the common case,
// while any other failure would fail the same way again. An attempt that gets
// no answer within verifyAttemptTimeout is killed and counts as unreachable.
func fetchToVerify(ctx context.Context, dir, landingBranch string, logf func(string, ...any)) error {
	for attempt := 0; ; attempt++ {
		err := verifyAttempt(ctx, dir, landingBranch)
		if err == nil || !errors.Is(err, gitx.ErrRemoteUnreachable) || attempt == verifyRetries {
			return err
		}
		logf("verification fetch failed (remote unreachable); retrying in %s\n", verifyRetryDelay)
		select {
		case <-ctx.Done():
			return err
		case <-time.After(verifyRetryDelay):
		}
	}
}

// verifyAttempt is one verification fetch under its own deadline. When that
// deadline, and not the caller's ctx, ended it, the error is classified
// ErrRemoteUnreachable: the remote did not answer in time.
func verifyAttempt(ctx context.Context, dir, landingBranch string) error {
	attemptCtx, cancel := context.WithTimeout(ctx, verifyAttemptTimeout)
	defer cancel()
	err := verifyFetch(attemptCtx, dir, "origin", gitx.BranchRef(landingBranch))
	if err != nil && ctx.Err() == nil && errors.Is(attemptCtx.Err(), context.DeadlineExceeded) {
		return fmt.Errorf("%w\n%w: no answer within %s", err, gitx.ErrRemoteUnreachable, verifyAttemptTimeout)
	}
	return err
}

// syncLandingCheckout brings the local landing branch up to the commit just
// pushed. The push moves only origin/<landing>; without this the checkout that
// holds the branch, usually the main worktree, silently falls a commit further
// behind with every land, and anything reading files there reads stale ones
// (consigliere#146).
//
// That checkout may belong to another session, so this is as conservative as
// PullLatest: it only fast-forwards, and only a clean tree. A dirty tree is
// left alone even when git would allow the fast-forward, because moving HEAD
// and files under a session mid-edit is the same staleness in the other
// direction. When it cannot update, the land has still succeeded, so it says
// why and how to catch up rather than failing. The fast-forward briefly holds
// that checkout's index.lock, so a git command another session runs at the
// same instant can fail once with "index.lock exists".
//
// Another cg command can be about to write back what it read in that checkout.
// So unless the caller has the workspace's lock (locked), this takes it before
// it judges and moves a checkout that is behind (#501).
func syncLandingCheckout(ctx context.Context, dir, landingBranch string, locked bool, merge []string, logf func(string, ...any)) {
	landingRef, shown := gitx.OriginRef(landingBranch), originLabel(landingBranch)
	branch, err := gitx.LocalBranch(ctx, dir, landingBranch)
	if err != nil {
		logf("note: local %s was not moved to %s: %v\n", landingBranch, shown, err)
		return
	}
	branchRef := gitx.BranchRef(branch)
	use, err := gitx.UseOf(ctx, dir, branch)
	if err != nil {
		logf("note: could not look for the worktrees to update %s: %v\n", landingBranch, err)
		return
	}
	skip := func(path, why, advice string) {
		logf("note: %s (%s) was not updated to %s: %s\n  %s\n", path, landingBranch, shown, why, advice)
	}
	blocker := blockerOf(use)
	if len(use.At) > 0 {
		w := use.At[max(0, slices.IndexFunc(use.At, isThere))]
		from := ""
		if w.Branch != landingBranch { // it can track another branch, or none
			from = " origin " + landingWord(landingBranch)
		}
		pull, rebase := "run 'git pull --ff-only"+from+"' there before reading its files", pullRebase(from)
		later := rebase // when something may have been committed by then
		if len(merge) > 0 {
			pull, later = mergeFetched(landingBranch, merge), mergeFetched(landingBranch, merge)
		}
		if !isThere(w) {
			skip(blocker.at, blocker.why, blocker.todo)
			return
		}
		local, remote := w.Head, ""
		if r, rerr := gitx.RefTip(ctx, dir, landingRef); rerr == nil {
			remote = r
		}
		switch {
		case local == "" || remote == "" || local == remote:
			return // nothing to do, or nothing safe to compare
		case blocker != nil:
			skip(blocker.at, blocker.why, blocker.todo+". Then, for "+w.Path+": "+later)
			return
		case !gitx.IsAncestor(ctx, dir, local, remote):
			skip(w.Path, "it has commits that are not on "+shown,
				"push or rebase those commits; a pull --ff-only would fail too")
			return
		case !locked:
			// Uncommitted changes are no reason yet: they can be of the command
			// that has the lock, and gone when it ends.
			release, err := lockForLanding(ctx, dir, UpdateWait, func() {
				logf("the push succeeded; %v, so updating %s waits for it, up to %s\n", ErrBusy, w.Path, UpdateWait)
			}, logf)
			if err != nil {
				if !gitx.IsAncestor(ctx, dir, landingRef, branchRef) {
					skip(w.Path, err.Error(), "once that command has ended and its changes, if there are any, are committed or stashed, "+rebase)
				}
				return
			}
			syncLandingCheckout(ctx, dir, landingBranch, true, merge, logf)
			release()
			return
		case !gitx.IsClean(ctx, w.Path):
			skip(w.Path, "it has uncommitted changes", later+" once they are committed or stashed")
			return
		}
		var before string
		var errBefore error
		if len(merge) > 0 {
			if lock := branchLock(ctx, w.Path, branch); lock != "" {
				skip(w.Path, lockedBy(lock), "once that is cleared up, "+pull)
				return
			}
			before, errBefore = checkoutStatus(ctx, w.Path)
		}
		// LC_ALL=C keeps git's messages in English, which gitError parses.
		if _, err := gitx.RunEnv(ctx, w.Path, englishGit, mergeArgs(merge, landingRef)...); err != nil {
			why := gitError(err)
			if len(merge) > 0 {
				why, pull = mergeRefused, "once that is cleared up, "+pull
				if !unchangedSince(ctx, w.Path, before, errBefore) {
					why += mergeLeft
				}
			}
			skip(w.Path, why, pull)
			return
		}
		logf("updated %s to %s\n", w.Path, shown)
		return
	}
	// Checked out nowhere, or only mid-rebase (a rebasing worktree lists as
	// detached). Move the branch with `git branch -f`, which refuses while any
	// worktree has it checked out or is rebasing it, and only when the move is
	// a fast-forward. git compares names, so it doesn't see a rebase that was
	// started by an alias of the branch.
	if !gitx.RefExists(ctx, dir, branchRef) || !gitx.IsAncestor(ctx, dir, branchRef, landingRef) {
		return
	}
	if blocker != nil {
		logf("note: local %s was not moved to %s: a rebase of it is in progress in %s\n", landingBranch, shown, blocker.at)
		if blocker.todo != finishOrAbort {
			later := pullRebase(" origin " + landingWord(landingBranch))
			if len(merge) > 0 {
				later = mergeFetched(landingBranch, merge)
			}
			logf("  %s. Then check out %s and %s\n", blocker.todo, branch, later)
		}
		return
	}
	move := []string{"-c", gitx.WholeName, "branch", "-f"}
	if branch != landingBranch { // what it tracks is the user's
		move = append(move, "--no-track")
	}
	if _, err := gitx.RunEnv(ctx, dir, englishGit, append(move, "--end-of-options", branch, landingRef)...); err != nil {
		logf("note: local %s was not moved to %s: %s\n", landingBranch, shown, gitError(err))
		return
	}
	logf("moved local %s to %s\n", landingBranch, shown)
}

// blocker is what keeps the landing branch from being moved with its files: where
// it is, why, and what to do about it.
type blocker struct{ at, why, todo string }

// finishOrAbort is offered only for a single rebase that was started by the
// branch's own name while the branch is checked out nowhere. In any other state,
// finishing can move the branch without the files of a worktree that has it, or
// make the alias a branch of its own, and aborting sets the branch back to where it
// was when the rebase began.
const (
	finishOrAbort = "finish or abort the rebase there"
	quitRebase    = " (it leaves the branch and the files as they are, and the worktree on no branch unless the branch was checked out there again; " +
		"finishing or aborting the rebase could take commits off the branch, leave another worktree with old files, or make an alias a branch of its own)"
)

// blockerOf returns nil when nothing is in the way: the branch isn't being rebased,
// and one worktree at most has it, which is there.
func blockerOf(use gitx.BranchUse) *blocker {
	if len(use.Rebasing) == 0 && (len(use.At) == 0 || len(use.At) == 1 && isThere(use.At[0])) {
		return nil
	}
	all := slices.Clone(use.At)
	var rebasing []gitx.Worktree // those that are there
	for _, r := range use.Rebasing {
		if !slices.ContainsFunc(all, func(w gitx.Worktree) bool { return w.Path == r.Path }) {
			all = append(all, r.Worktree)
		}
		if isThere(r.Worktree) {
			rebasing = append(rebasing, r.Worktree)
		}
	}
	b := &blocker{at: paths(all)}
	// One checkout keeps the branch, and the others have to give it back: git would
	// move it with the files of only one.
	keep := max(0, slices.IndexFunc(use.At, isThere))
	var others []gitx.Worktree
	for i, w := range use.At {
		if i != keep && isThere(w) {
			others = append(others, w)
		}
	}
	var todo []string
	for _, w := range all {
		if isThere(w) {
			continue
		}
		var free []string // what it needs once it is back
		if slices.ContainsFunc(use.Rebasing, func(r gitx.RebaseOf) bool { return r.Path == w.Path }) {
			free = append(free, "run 'git rebase --quit' there")
		}
		if i := slices.IndexFunc(use.At, func(a gitx.Worktree) bool { return a.Path == w.Path }); i >= 0 && i != keep {
			free = append(free, "check out another branch there")
		}
		advice := missingAdvice(w, free)
		if len(use.Rebasing) > 0 || len(use.At) > 1 {
			advice = "the directory of " + w.Path + " is missing: " + advice
		}
		todo = append(todo, advice)
	}
	switch {
	case len(rebasing) == 0:
	case len(use.Rebasing) == 1 && len(use.At) == 0 && !use.Rebasing[0].ByAlias:
		todo = append(todo, finishOrAbort)
	case len(all) == 1:
		todo = append(todo, "run 'git rebase --quit' there"+quitRebase)
	default:
		todo = append(todo, "run 'git rebase --quit' in "+paths(rebasing)+quitRebase)
	}
	if len(others) > 0 {
		todo = append(todo, "check out another branch in "+paths(others))
	}
	switch {
	case len(use.Rebasing) == 0 && len(use.At) == 1:
		b.why = "its directory is missing"
	case len(use.Rebasing) == 0:
		b.why = "they have the same branch checked out, and only one of them would get the files"
	default:
		b.why = "a rebase of it is in progress"
		if len(all) > 1 {
			trees := make([]gitx.Worktree, len(use.Rebasing))
			for i, r := range use.Rebasing {
				trees[i] = r.Worktree
			}
			b.why += " in " + paths(trees)
		}
	}
	b.todo = strings.Join(todo, "; ")
	return b
}

func isThere(w gitx.Worktree) bool {
	if w.Prunable {
		return false
	}
	_, err := os.Stat(w.Path)
	return err == nil
}

// missingAdvice is what to do about a worktree whose directory isn't there. One
// whose directory was deleted still lists, as prunable. git doesn't prune a locked
// one: it can be on a drive that is away. free is what to do there when it is back.
func missingAdvice(w gitx.Worktree, free []string) string {
	if w.Locked {
		return "it is locked, so " + strings.Join(append([]string{"connect its drive"}, free...), " and ") +
			", or, if it is gone for good, run 'git worktree unlock' with its path and then 'git worktree prune'"
	}
	return "run 'git worktree prune' to drop the stale entry"
}

// paths names the worktrees in a message.
func paths(trees []gitx.Worktree) string {
	all := make([]string, len(trees))
	for i, w := range trees {
		all[i] = w.Path
	}
	return strings.Join(all, " and ")
}

// pullRebase catches up a checkout in which something may have been committed by
// then: --ff-only would refuse that.
// from says what to pull, for a branch that may not track it.
func pullRebase(from string) string { return "run 'git pull --rebase" + from + "' there" }

// mergeFetched catches up a checkout by a merge with options: a pull would replace
// the files that they keep.
func mergeFetched(landingBranch string, options []string) string {
	return "run 'git " + strings.Join(mergeArgs(options, "FETCH_HEAD"), " ") + "' there after a 'git fetch origin " + landingWord(landingBranch) + "'"
}

// gitError reduces a git error to what a reader needs: from the first
// "fatal:" or "error:" line on, so a leading hint is skipped but the detail
// after it (the files an untracked overwrite would clobber) is kept, joined
// onto one line.
func gitError(err error) string {
	lines := strings.Split(strings.TrimSpace(err.Error()), "\n")
	for i, l := range lines {
		for _, p := range []string{"fatal: ", "error: "} {
			if j := strings.Index(l, p); j >= 0 {
				rest := []string{strings.TrimSpace(l[j:])}
				for _, more := range lines[i+1:] {
					more = strings.TrimSpace(more)
					if more == "" || strings.HasPrefix(more, "hint:") || strings.HasPrefix(more, "Please ") || strings.HasPrefix(more, "Aborting") {
						continue
					}
					rest = append(rest, more)
				}
				return strings.Join(rest, " ")
			}
		}
	}
	return strings.TrimSpace(lines[0])
}

// errLandRaced reports that the landing branch moved between the rebase and
// the fast-forward (another session landed first), or that its checkout's
// index was locked for a moment. Both clear on a retry.
var errLandRaced = errors.New("landing branch moved or its checkout was busy")

// conflictedFiles names the files a rebase stopped on, for a message.
func conflictedFiles(ctx context.Context, dir string) string {
	conflicts, _ := gitx.ConflictedFiles(ctx, dir)
	if len(conflicts) == 0 {
		return "<see git status>"
	}
	return named(conflicts)
}

// landRetryDelay is the pause before retrying a raced local land. A variable
// so tests can shorten it.
var landRetryDelay = 200 * time.Millisecond

// landLocal lands HEAD onto the local landing branch, for a workspace with no
// remote. The local branch is the integration point every session reads, so
// unlike landDirect's best-effort syncLandingCheckout, moving it IS the land:
// when the checkout that holds it cannot fast-forward, the land fails
// (ExitLandingBlocked) rather than reporting success over a stale checkout.
//
// It holds the workspace's lock, so that no command that is at work in that
// checkout writes back what it read before the move (#501).
//
// Lands are serialised by acquireLandLock. Each attempt rebases onto the
// landing branch if HEAD does not already contain it, then advances the
// branch. Something outside cg moving the branch, or holding the checkout's
// index.lock, shows up as a rejected fast-forward; it backs off, rebases and
// retries, up to maxRetries.
func landLocal(ctx context.Context, dir, branch, landingBranch string, maxRetries int, names *redoer, logf func(string, ...any)) (LandResult, error) {
	// Before anything is rebased or waited for.
	if err := checkLocalLanding(ctx, dir, landingBranch); err != nil {
		return LandResult{}, err
	}
	branchRef := gitx.BranchRef(landingBranch)
	unlock, err := lockLocalLanding(ctx, dir, logf)
	if err != nil {
		return LandResult{}, err
	}
	defer unlock()
	release, err := acquireLandLock(ctx, dir, logf)
	if err != nil {
		return LandResult{}, err
	}
	defer release()
	// The alias can have changed during the wait. advanceLanding asks both once
	// more, right before it moves the branch; here, nothing has been rebased yet.
	if err := checkLocalLanding(ctx, dir, landingBranch); err != nil {
		return LandResult{}, err
	}
	if _, _, err := movable(ctx, dir, landingBranch, "cg worktree land"); err != nil {
		return LandResult{}, err
	}

	for attempt := 1; ; attempt++ {
		if _, err := names.rebase(ctx, branchRef, landingBranch); err != nil {
			return LandResult{}, err
		}
		if !gitx.IsAncestor(ctx, dir, branchRef, "HEAD") {
			// git refuses to rebase over uncommitted changes, and that refusal
			// is not a conflict: say what blocks the land instead.
			if !gitx.IsClean(ctx, dir) {
				return LandResult{}, cgerr.New(cgerr.ExitDirty,
					"%s has moved and this worktree has uncommitted changes, so it cannot be rebased — commit or stash them, then re-run", landingBranch)
			}
			logf("rebasing %s onto %s\n", branch, landingBranch)
			if err := gitx.Rebase(ctx, dir, branchRef); err != nil {
				where := conflictedFiles(ctx, dir)
				return LandResult{}, cgerr.New(cgerr.ExitConflict,
					"rebase conflict — resolve with 'git rebase --continue' then re-run. "+rename.DataNotice+" Conflicts: %s", where)
			}
		}
		head, err := gitx.RevParse(ctx, dir, "HEAD")
		if err != nil {
			return LandResult{}, err
		}
		logf("attempt %d: moving %s to %s\n", attempt, landingBranch, short(head))
		err = advanceLanding(ctx, dir, landingBranch, head, "cg worktree land", nil, logf)
		if err == nil {
			break
		}
		if !errors.Is(err, errLandRaced) {
			return LandResult{}, err
		}
		if attempt > maxRetries {
			hint := ""
			if strings.Contains(err.Error(), ".lock") {
				hint = " — if no git process is running, delete the .lock file it names and re-run"
			}
			return LandResult{}, cgerr.New(cgerr.ExitPushFail,
				"local land failed after %d retries: %v%s", maxRetries, err, hint)
		}
		logf("%v; retrying\n", err)
		time.Sleep(time.Duration(attempt) * landRetryDelay)
	}

	if !gitx.IsAncestor(ctx, dir, "HEAD", branchRef) {
		return LandResult{}, cgerr.New(cgerr.ExitAssertFail,
			"post-land assertion failed: HEAD is NOT on %s", landingBranch)
	}
	landed, err := gitx.RevParse(ctx, dir, "HEAD")
	if err != nil {
		return LandResult{}, err
	}
	logf("assertion passed: %s is on %s\n", landed, landingBranch)
	return LandResult{Strategy: workspace.StrategyLocal, SHA: landed}, nil
}

// blockedLanding says why the checkout at path keeps the landing branch from moving.
func blockedLanding(path, landingBranch, why, advice, command string) error {
	return cgerr.New(cgerr.ExitLandingBlocked,
		"%s (%s) cannot move to the landed commit: %s — %s, then re-run '%s'",
		path, landingBranch, why, advice, command)
}

// movable returns the branch the local landing branch leads to and the worktree
// that has it checked out, if one has. It fails when the branch can't be moved
// together with its files, whatever the commit: it is an alias of no branch, more
// than one worktree has it, the one that has it is missing, or it is being rebased.
func movable(ctx context.Context, dir, landingBranch, command string) (branch string, at *gitx.Worktree, err error) {
	branch, err = gitx.LocalBranch(ctx, dir, landingBranch)
	if err != nil {
		return "", nil, cgerr.Wrap(cgerr.ExitLandingBlocked, err)
	}
	use, err := gitx.UseOf(ctx, dir, branch)
	if err != nil {
		return "", nil, fmt.Errorf("can't tell which worktrees use %s: %w", landingBranch, err)
	}
	if b := blockerOf(use); b != nil {
		return "", nil, blockedLanding(b.at, landingBranch, b.why, b.todo, command)
	}
	if len(use.At) == 1 {
		at = &use.At[0]
	}
	return branch, at, nil
}

// advanceLanding fast-forwards the local landing branch to sha.
//
// Checked out in a worktree (normally the main one): `merge --ff-only` there,
// so the branch and the files move together and git's post-merge hook runs.
// git refuses when an uncommitted change or untracked file is in the way, and
// that refusal blocks the land. An uncommitted change the merge does not
// touch is left as it is, the same as a `git pull` would.
//
// Checked out nowhere: a compare-and-swap update-ref, refused while any
// worktree is mid-rebase of the branch. A checked-out branch is never moved
// with update-ref, which would leave its checkout silently stale.
//
// Checked out in more than one: refused, because only one would get the files.
//
// command is what the user runs again after a refusal. merge has more options
// for git merge; with them, a refusal is a refusedUpdateError.
func advanceLanding(ctx context.Context, dir, landingBranch, sha, command string, merge []string, logf func(string, ...any)) error {
	branch, at, err := movable(ctx, dir, landingBranch, command)
	if err != nil {
		return err
	}
	branchRef := gitx.BranchRef(branch)
	blocked := func(path, why, advice string) error {
		return blockedLanding(path, landingBranch, why, advice, command)
	}
	if at != nil {
		w := *at
		if !gitx.IsAncestor(ctx, dir, w.Head, sha) {
			return fmt.Errorf("%w: %s moved", errLandRaced, landingBranch)
		}
		var before string
		var errBefore error
		if len(merge) > 0 {
			if lock := branchLock(ctx, w.Path, branch); lock != "" {
				return refusedUpdateError{blocked(w.Path, lockedBy(lock), "let that command finish")}
			}
			before, errBefore = checkoutStatus(ctx, w.Path)
		}
		// LC_ALL=C keeps git's messages in English, which gitError parses.
		if _, err := gitx.RunEnv(ctx, w.Path, englishGit, mergeArgs(merge, sha)...); err != nil {
			if len(merge) > 0 {
				const advice = "move the files away or let that command finish"
				if !unchangedSince(ctx, w.Path, before, errBefore) {
					return blocked(w.Path, mergeRefused+mergeLeft, advice)
				}
				return refusedUpdateError{blocked(w.Path, mergeRefused, advice)}
			}
			msg := gitError(err)
			if strings.Contains(msg, "index.lock") || strings.Contains(msg, "cannot lock ref") || strings.Contains(err.Error(), "Not possible to fast-forward") {
				return fmt.Errorf("%w: %s", errLandRaced, msg)
			}
			return blocked(w.Path, msg, "commit, stash or move the files in the way")
		}
		logf("fast-forwarded %s in %s\n", landingBranch, w.Path)
		return nil
	}
	old, err := gitx.RevParse(ctx, dir, branchRef)
	if err != nil {
		return err
	}
	if !gitx.IsAncestor(ctx, dir, old, sha) {
		return fmt.Errorf("%w: %s moved", errLandRaced, landingBranch)
	}
	if _, err := gitx.Run(ctx, dir, "update-ref", "--no-deref", "-m", command, branchRef, sha, old); err != nil {
		return fmt.Errorf("%w: %s", errLandRaced, gitError(err))
	}
	logf("moved local %s to %s\n", landingBranch, short(sha))
	return nil
}

// mergeRefused stands for git's own message when a merge has more options. That
// message has names of files in it, which can be anything, so it isn't read
// either: nothing in it says reliably which it was.
const mergeRefused = "git couldn't update it: files are in the way ('git status --short --ignored' there lists changed, untracked " +
	"and ignored ones), another git command has it locked (if none is running, delete the .lock file in the git folder), or it can't write there"

// branchLock is the file that locks the branch checked out at dir, or "". A merge
// finds such a lock only when it has already written the files and the index.
func branchLock(ctx context.Context, dir, branch string) string {
	for _, ref := range []string{"HEAD", "refs/heads/" + branch} {
		p, err := gitx.Run(ctx, dir, "rev-parse", "--path-format=absolute", "--git-path", ref+".lock")
		if err != nil {
			continue // the merge will say what is wrong
		}
		if _, err := os.Lstat(gitx.OSPath(p)); err == nil {
			return gitx.OSPath(p)
		}
	}
	return ""
}

func lockedBy(file string) string {
	return "another git command has it locked (if none is running, delete the .lock file " + session.QuotePath(file) + ")"
}

// checkoutStatus is what git status says about the checkout at dir, to see
// whether a merge that failed left something. What it left is only reported:
// taking it back could replace a file of the user's.
func checkoutStatus(ctx context.Context, dir string) (string, error) {
	out, err := gitx.RunRaw(ctx, dir, "--no-optional-locks", "status", "--porcelain", "-z", "--no-renames", "--untracked-files=all")
	return string(out), err
}

func unchangedSince(ctx context.Context, dir, before string, err error) bool {
	now, errNow := checkoutStatus(ctx, dir)
	return err == nil && errNow == nil && now == before
}

// mergeLeft is added to mergeRefused when the checkout isn't as it was.
const mergeLeft = "; it stopped half-way, and 'git status' there shows what it left: put that right first, and don't commit it"

// refusedUpdateError is a refusal by git that can be a lock, so another try can help.
type refusedUpdateError struct{ error }

func (r refusedUpdateError) Unwrap() error { return r.error }

// landingWord is the landing branch for a printed command.
func landingWord(branch string) string {
	if !session.CommandArg(branch) {
		return "<the landing branch>"
	}
	return session.ShellWord(gitx.BranchRef(branch))
}

func mergeArgs(options []string, commit string) []string {
	return append(append([]string{"merge", "--ff-only", "--quiet"}, options...), commit)
}

// short abbreviates an object id for log lines.
func short(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

func landPR(ctx context.Context, dir, branch, landingBranch string, names *redoer, logf func(string, ...any)) (LandResult, error) {
	if err := requireGH(); err != nil {
		return LandResult{}, err
	}
	replace, err := names.beforePR(ctx, landingBranch)
	if err != nil {
		return LandResult{}, err
	}
	head, err := gitx.RevParse(ctx, dir, "HEAD")
	if err != nil {
		return LandResult{}, err
	}
	// Publish the session branch so the PR has a head to track.
	logf("pushing %s → origin/%s\n", branch, branch)
	if replace != "" {
		logf("replacing its earlier commits there, the last of which was %s\n", replace)
		err = gitx.PushWith(ctx, dir, "origin", head, branch, gitx.PushOptions{Lease: &replace})
	} else {
		err = gitx.Push(ctx, dir, "origin", head, branch)
	}
	if err != nil {
		if gitx.IsRemote(err) {
			return LandResult{}, remoteFailure(fmt.Errorf("pushing session branch: %w", err))
		}
		return LandResult{}, cgerr.New(cgerr.ExitPushFail, "pushing session branch: %w", err)
	}
	// Open (or surface the existing) PR. `gh pr create` prints the URL; if a PR
	// already exists for this head it errors, so fall back to `gh pr view`.
	url, err := ghPRCreateOrView(ctx, dir, branch, landingBranch)
	if err != nil {
		return LandResult{}, cgerr.New(cgerr.ExitPushFail, "opening pull request: %v", err)
	}
	logf("pull request ready: %s\n", url)
	return LandResult{Strategy: workspace.StrategyPR, PRURL: url}, nil
}

// ghPRCreateOrView opens a PR for branch against landingBranch and returns its
// URL, falling back to the existing PR's URL when one is already open.
func ghPRCreateOrView(ctx context.Context, dir, branch, landingBranch string) (string, error) {
	url, createErr := ghPRCreate(ctx, dir, branch, landingBranch, "--fill")
	if createErr == nil {
		return url, nil
	}
	// create failed — most often because a PR already exists for this head, but
	// possibly auth/network/rate-limit. Try to surface the existing PR; if that
	// also fails, report gh's own stderr from create so the cause isn't lost.
	// #nosec G204 -- see above.
	view := exec.CommandContext(ctx, "gh", "pr", "view", branch, "--json", "url", "-q", ".url")
	view.Dir = dir
	viewOut, viewErr := view.Output()
	if viewErr != nil {
		return "", fmt.Errorf("gh pr create failed: %s; no existing PR for %s: %w",
			ghStderr(createErr), branch, viewErr)
	}
	return strings.TrimSpace(string(viewOut)), nil
}

// ghPRCreate opens a PR for branch against landingBranch and returns its URL.
// text is gh's options for the title and description.
func ghPRCreate(ctx context.Context, dir, branch, landingBranch string, text ...string) (string, error) {
	// #nosec G204 -- "gh" is a fixed binary; branch/landingBranch are internal.
	create := exec.CommandContext(ctx, "gh", append([]string{"pr", "create",
		"--base=" + landingBranch, "--head=" + branch}, text...)...)
	create.Dir = dir
	out, err := create.Output()
	return strings.TrimSpace(string(out)), err
}

// ghStderr extracts the captured stderr from an exec failure (gh writes its
// human-readable error there), falling back to the error's own string.
func ghStderr(err error) string {
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		if msg := strings.TrimSpace(string(ee.Stderr)); msg != "" {
			return msg
		}
	}
	return err.Error()
}

// landConfirmText tells the user how to confirm a land whose push succeeded
// but couldn't be verified. The landing branch comes from .cg.json, so the
// command is given only when it prints unchanged and doesn't start with "-".
func landConfirmText(landingBranch, landed string) string {
	if !session.CommandArg(landingBranch) {
		return "once the remote is reachable, confirm with git fetch origin and git merge-base --is-ancestor " +
			"(the landing branch holds characters cg doesn't print, shown as ?, or starts with -, so no command is given)"
	}
	return fmt.Sprintf("once the remote is reachable, confirm with `git fetch origin %s && git merge-base --is-ancestor %s %s`",
		session.ShellWord(gitx.BranchRef(landingBranch)), landed, session.ShellWord(gitx.OriginRef(landingBranch)))
}

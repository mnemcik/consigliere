package worktree

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"time"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// ErrMoved is returned by CommitLander.Land when the landing branch has moved
// since the commit was made. Nothing has landed.
var ErrMoved = errors.New("the landing branch has moved")

// CommitLander lands a commit that was made without a checkout, on top of the
// landing branch, the way the workspace lands. It never rebases or merges it.
//
// It moves a checkout too, so the caller holds the workspace's lock
// (AcquireRenameLock).
type CommitLander struct {
	Dir           string // in the repository
	Strategy      string
	LandingBranch string
	Branch        string // the branch of the pull request, under StrategyPR
	Command       string // what the user runs again after a refusal
	Log           io.Writer
}

// LocalTip returns the last commit of the landing branch as git has it here,
// or "" when there is none. A local one can be an alias; origin's can't.
func (l *CommitLander) LocalTip(ctx context.Context) (string, error) {
	if l.Strategy != workspace.StrategyLocal {
		return gitx.RefCommit(ctx, l.Dir, l.ref())
	}
	branch, err := gitx.LocalBranch(ctx, l.Dir, l.LandingBranch)
	if err != nil {
		return "", err
	}
	return gitx.RefCommit(ctx, l.Dir, gitx.BranchRef(branch))
}

func (l *CommitLander) ref() string {
	return landingRef(l.LandingBranch, l.Strategy == workspace.StrategyLocal)
}

// Label is how a message names the landing branch.
func (l *CommitLander) Label() string {
	if l.Strategy == workspace.StrategyLocal {
		return "the landing branch " + session.QuotePath(l.LandingBranch)
	}
	return "the landing branch " + session.QuotePath(originLabel(l.LandingBranch))
}

// Tip returns the last commit of the landing branch, after a fetch when the
// workspace doesn't land locally. It fails when a commit can't be landed at all.
func (l *CommitLander) Tip(ctx context.Context) (string, error) {
	tip, err := l.tip(ctx)
	if err != nil {
		return "", neutralError{err}
	}
	return tip, nil
}

func (l *CommitLander) tip(ctx context.Context) (string, error) {
	if l.Strategy != workspace.StrategyLocal {
		if err := requireOrigin(ctx, l.Dir, fmt.Sprintf("%q", l.Strategy)); err != nil {
			return "", err
		}
		if l.Strategy == workspace.StrategyPR {
			if err := l.branchFree(ctx); err != nil {
				return "", err
			}
		}
		if err := gitx.Fetch(ctx, l.Dir, "origin", gitx.BranchRef(l.LandingBranch)); err != nil {
			return "", remoteFailure(err)
		}
	}
	tip, err := l.LocalTip(ctx)
	if err == nil && tip == "" {
		err = cgerr.New(cgerr.ExitUsage, "%s doesn't exist or has no commit", l.Label())
	}
	return tip, err
}

// branchFree refuses when the pull request's branch exists: someone may be
// reviewing it.
func (l *CommitLander) branchFree(ctx context.Context) error {
	if _, err := exec.LookPath("gh"); err != nil {
		return cgerr.New(cgerr.ExitUsage, "pr landing strategy requires the GitHub CLI (gh) on PATH: %v", err)
	}
	where, err := l.EarlierBranch(ctx)
	if err != nil {
		return err
	}
	if where != "" {
		return cgerr.New(cgerr.ExitUsage, "the branch %s of an earlier run exists %s — merge its pull request, or close it, "+
			"and delete the branch, then re-run '%s'", l.Branch, where, l.Command)
	}
	return nil
}

// EarlierBranch says where the branch of an earlier run's pull request is, "here"
// or "on origin", or "" when there is none.
func (l *CommitLander) EarlierBranch(ctx context.Context) (string, error) {
	local, err := gitx.RefCommit(ctx, l.Dir, "refs/heads/"+l.Branch)
	if err != nil {
		return "", err
	}
	if local != "" {
		return "here", nil
	}
	out, err := gitx.Run(ctx, l.Dir, "ls-remote", "--end-of-options", "origin", "refs/heads/"+l.Branch)
	if err != nil {
		return "", remoteFailure(err)
	}
	if out != "" {
		return "on origin", nil
	}
	return "", nil
}

// Land lands commit, whose only parent is parent, the landing branch's last
// commit when the commit was made. title and body are the pull request's.
func (l *CommitLander) Land(ctx context.Context, commit, parent, title, body string) (LandResult, error) {
	logf := neutralLogf(l.Log)
	var res LandResult
	var err error
	switch l.Strategy {
	case workspace.StrategyLocal:
		res, err = l.landLocal(ctx, commit, parent, logf)
	case workspace.StrategyDirectToMain:
		res, err = l.landDirect(ctx, commit, parent, logf)
	case workspace.StrategyPR:
		res, err = l.landPR(ctx, commit, title, body)
	default:
		err = cgerr.New(cgerr.ExitUsage, "unknown landing strategy %q", l.Strategy)
	}
	if err != nil {
		return LandResult{}, neutralError{err}
	}
	return res, nil
}

// MayHaveLanded reports whether err, from Land, leaves open what became of the
// commit: ctx ended, or origin was lost during the push.
func MayHaveLanded(ctx context.Context, err error) bool {
	var coded *cgerr.CodedError
	lost := errors.As(err, &coded) && coded.Code == cgerr.ExitRemote && !errors.Is(err, gitx.ErrRemoteAuth)
	return err != nil && (lost || ctx.Err() != nil)
}

// keepIgnored makes git refuse to replace an ignored file, which it does without
// a word by default: a new folder can be where the user has files of their own.
// It also keeps git from putting the user's changes into a stash first
// (merge.autoStash), where they would stay when the branch is locked.
var keepIgnored = []string{"--no-overwrite-ignore", "--no-autostash"}

func (l *CommitLander) landLocal(ctx context.Context, commit, parent string, logf func(string, ...any)) (LandResult, error) {
	release, err := acquireLandLock(ctx, l.Dir, logf)
	if err != nil {
		return LandResult{}, err
	}
	defer release()
	for attempt := 1; ; attempt++ {
		tip, err := l.LocalTip(ctx)
		if err != nil {
			return LandResult{}, err
		}
		if tip != parent {
			return LandResult{}, ErrMoved
		}
		err = advanceLanding(ctx, l.Dir, l.LandingBranch, commit, l.Command, keepIgnored, logf)
		if err == nil {
			return LandResult{Strategy: l.Strategy, SHA: commit}, nil
		}
		var refused refusedUpdateError
		busy := errors.As(err, &refused)
		if !busy && !errors.Is(err, errLandRaced) {
			return LandResult{}, err
		}
		if attempt > defaultMaxRetries {
			if busy {
				return LandResult{}, refused.error
			}
			return LandResult{}, cgerr.New(cgerr.ExitPushFail, "local land failed after %d retries: %v", defaultMaxRetries, err)
		}
		logf("%s couldn't be updated; trying again\n", l.LandingBranch)
		time.Sleep(time.Duration(attempt) * landRetryDelay)
	}
}

func (l *CommitLander) landDirect(ctx context.Context, commit, parent string, logf func(string, ...any)) (LandResult, error) {
	err := gitx.Push(ctx, l.Dir, "origin", commit, l.LandingBranch)
	if err != nil {
		if gitx.IsRemote(err) {
			return LandResult{}, remoteFailure(fmt.Errorf("push to origin/%s failed: %w", l.LandingBranch, err))
		}
		// Rejected: because the branch moved, or for a reason of its own.
		if ferr := gitx.Fetch(ctx, l.Dir, "origin", gitx.BranchRef(l.LandingBranch)); ferr != nil {
			// Neither worked, so it isn't known what origin took before it was lost.
			return LandResult{}, cgerr.Wrap(cgerr.ExitRemote, ferr)
		}
		if tip, terr := l.LocalTip(ctx); terr == nil && tip != parent {
			return LandResult{}, ErrMoved
		}
		return LandResult{}, cgerr.New(cgerr.ExitPushFail, "push to origin/%s failed: %w", l.LandingBranch, err)
	}
	return confirmPushed(ctx, l.Dir, commit, l.LandingBranch, true, keepIgnored, logf)
}

func (l *CommitLander) landPR(ctx context.Context, commit, title, body string) (LandResult, error) {
	ref := "refs/heads/" + l.Branch
	// An empty lease: the push fails when the branch has come to exist.
	if err := gitx.PushWith(ctx, l.Dir, "origin", commit, l.Branch, gitx.PushOptions{Lease: new(string)}); err != nil {
		if gitx.IsRemote(err) {
			return LandResult{}, remoteFailure(fmt.Errorf("pushing %s: %w", l.Branch, err))
		}
		return LandResult{}, cgerr.New(cgerr.ExitPushFail, "pushing %s: %w", l.Branch, err)
	}
	// The branch is new, so there is no pull request to fall back to: one that
	// gh finds by its name is an earlier run's.
	url, err := ghPRCreate(ctx, l.Dir, l.Branch, l.LandingBranch, "--title="+title, "--body="+body)
	if err != nil {
		// Without the branch, the next run can try again.
		undone := "; its branch was deleted again"
		if _, derr := gitx.Run(ctx, l.Dir, "push", "--quiet", "--force-with-lease="+ref+":"+commit, "origin", ":"+ref); derr != nil {
			undone = fmt.Sprintf("; the branch %s stays on origin and couldn't be deleted (%v): delete it before the next run", l.Branch, derr)
		}
		return LandResult{}, cgerr.New(cgerr.ExitPushFail, "opening pull request: %s%s", ghStderr(err), undone)
	}
	return LandResult{Strategy: l.Strategy, PRURL: url}, nil
}

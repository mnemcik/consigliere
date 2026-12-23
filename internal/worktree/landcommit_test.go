package worktree

import (
	"context"
	"errors"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// landCommitFixture is a repository on main with an origin that has it, and a
// function that makes a commit on parent without a checkout.
func landCommitFixture(t *testing.T) (l *CommitLander, commit func(parent, message string) string) {
	t.Helper()
	if !gitx.Available() {
		t.Skip("git not available")
	}
	ctx := context.Background()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo, origin := filepath.Join(base, "repo"), filepath.Join(base, "origin.git")
	mustGit(t, ctx, "", "init", "--quiet", "--bare", "--initial-branch=main", origin)
	mustGit(t, ctx, "", "init", "--quiet", "--initial-branch=main", repo)
	gitIdentity(t, ctx, repo)
	mustGit(t, ctx, repo, "commit", "--quiet", "--no-gpg-sign", "--allow-empty", "-m", "init")
	mustGit(t, ctx, repo, "remote", "add", "origin", origin)
	mustGit(t, ctx, repo, "push", "--quiet", "-u", "origin", "main")
	commit = func(parent, message string) string {
		t.Helper()
		c, err := gitx.CommitTree(ctx, repo, parent+"^{tree}", parent, message)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	return &CommitLander{Dir: repo, LandingBranch: "main", Command: "cg x", Log: io.Discard}, commit
}

func TestCommitLanderNoticesThatTheBranchMoved(t *testing.T) {
	for _, strategy := range []string{workspace.StrategyLocal, workspace.StrategyDirectToMain} {
		t.Run(strategy, func(t *testing.T) {
			ctx := context.Background()
			l, commit := landCommitFixture(t)
			l.Strategy = strategy
			tip, err := l.Tip(ctx)
			if err != nil {
				t.Fatal(err)
			}
			mine, theirs := commit(tip, "mine"), commit(tip, "theirs")
			if strategy == workspace.StrategyLocal {
				mustGit(t, ctx, l.Dir, "update-ref", "refs/heads/main", theirs)
			} else {
				mustGit(t, ctx, l.Dir, "push", "--quiet", "origin", theirs+":refs/heads/main")
				mustGit(t, ctx, l.Dir, "update-ref", "refs/remotes/origin/main", tip)
			}
			if _, err := l.Land(ctx, mine, tip, "t", "b"); !errors.Is(err, ErrMoved) {
				t.Fatalf("err %v", err)
			}
			tip, err = l.Tip(ctx)
			if err != nil || tip != theirs {
				t.Fatalf("tip %s, %v; want %s", tip, err, theirs)
			}
			again := commit(tip, "mine")
			res, err := l.Land(ctx, again, tip, "t", "b")
			if err != nil || res.SHA != again || res.Unverified {
				t.Fatalf("%+v, %v", res, err)
			}
			if tip, _ = l.Tip(ctx); tip != again {
				t.Errorf("the tip is %s, want %s", tip, again)
			}
		})
	}
}

// A8: the lock of a run keeps another one out, and doesn't get in the way of
// the land lock that the run itself takes.
func TestRenameLock(t *testing.T) {
	ctx := context.Background()
	l, _ := landCommitFixture(t)
	release, err := AcquireRenameLock(ctx, l.Dir, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	land, err := acquireLandLock(ctx, l.Dir, neutralLogf(io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	land()
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if _, err := AcquireRenameLock(short, l.Dir, io.Discard); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a second run got the lock: %v", err)
	}
	got := make(chan error, 1)
	go func() {
		r, err := AcquireRenameLock(ctx, l.Dir, io.Discard)
		if err == nil {
			r()
		}
		got <- err
	}()
	release()
	if err := <-got; err != nil {
		t.Error(err)
	}
}

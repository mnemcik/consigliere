package worktree

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/cgerr"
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
	for name, strategy := range map[string]string{
		"local": workspace.StrategyLocal, "direct": workspace.StrategyDirectToMain, "direct, with a tag": workspace.StrategyDirectToMain,
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			l, commit := landCommitFixture(t)
			l.Strategy = strategy
			if strings.HasSuffix(name, "tag") {
				mustGit(t, ctx, l.Dir, "push", "--quiet", "origin", "refs/heads/main:refs/tags/main")
			}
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
			if strategy != workspace.StrategyLocal {
				mustGit(t, ctx, l.Dir, "update-ref", "refs/remotes/origin/main", tip)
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
	if os.Getenv(envLockHeld) == "" {
		t.Error("the end of the land took the mark of the rename away")
	}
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

// A file that comes to be in the way after the caller's check: git keeps it, and
// no message names it, also when its name looks like one of git's errors.
func TestCommitLanderKeepsFilesInTheWay(t *testing.T) {
	const name = "cannot lock ref index.lock"
	for _, strategy := range []string{workspace.StrategyLocal, workspace.StrategyDirectToMain} {
		for _, ignored := range []bool{false, true} {
			ctx := context.Background()
			l, _ := landCommitFixture(t)
			var log strings.Builder
			l.Strategy, l.Log = strategy, &log
			tip, err := l.Tip(ctx)
			if err != nil {
				t.Fatal(err)
			}
			ids, err := gitx.WriteBlobs(ctx, l.Dir, t.TempDir(), [][]byte{[]byte("theirs")})
			if err != nil {
				t.Fatal(err)
			}
			tree, err := gitx.EditTree(ctx, l.Dir, filepath.Join(t.TempDir(), "index"), tip, nil, []gitx.TreeEntry{{Mode: "100644", ID: ids[0], Path: name}})
			if err != nil {
				t.Fatal(err)
			}
			c, err := gitx.CommitTree(ctx, l.Dir, tree, tip, "x")
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(l.Dir, name)
			if err := os.WriteFile(file, []byte("mine"), 0o600); err != nil {
				t.Fatal(err)
			}
			if ignored {
				if err := os.WriteFile(filepath.Join(l.Dir, ".git", "info", "exclude"), []byte("cannot*\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			_, err = l.Land(ctx, c, tip, "t", "b")
			said := log.String()
			if err != nil {
				said += err.Error()
			}
			var coded *cgerr.CodedError
			if blocked := errors.As(err, &coded) && coded.Code == cgerr.ExitLandingBlocked; blocked != (strategy == workspace.StrategyLocal) {
				t.Errorf("%s: err %v", strategy, err)
			}
			if strings.Contains(said, "cannot lock") {
				t.Errorf("%s: names the file: %s", strategy, said)
			}
			if b, err := os.ReadFile(file); err != nil || string(b) != "mine" { //nolint:gosec // the test's own file
				t.Errorf("%s: the file has %q, %v", strategy, b, err)
			}
		}
	}
}

// onWrite calls f when something is written to it.
type onWrite func()

func (f onWrite) Write(p []byte) (int, error) { f(); return len(p), nil }

// A checkout that is locked for a moment is tried again, whichever lock it is;
// one that stays locked stops the landing.
func TestCommitLanderLocked(t *testing.T) {
	saved := landRetryDelay
	landRetryDelay = time.Millisecond
	t.Cleanup(func() { landRetryDelay = saved })
	for _, lock := range []string{"index.lock", "HEAD.lock", "refs/heads/main.lock"} {
		for _, stays := range []bool{false, true} {
			ctx := context.Background()
			l, _ := landCommitFixture(t)
			file := filepath.Join(l.Dir, ".git", filepath.FromSlash(lock))
			l.Strategy, l.Log = workspace.StrategyLocal, onWrite(func() {
				if !stays {
					_ = os.Remove(file)
				}
			})
			tip, err := l.Tip(ctx)
			if err != nil {
				t.Fatal(err)
			}
			ids, err := gitx.WriteBlobs(ctx, l.Dir, t.TempDir(), [][]byte{[]byte("new")})
			if err != nil {
				t.Fatal(err)
			}
			tree, err := gitx.EditTree(ctx, l.Dir, filepath.Join(t.TempDir(), "index"), tip, nil, []gitx.TreeEntry{{Mode: "100644", ID: ids[0], Path: "new"}})
			if err != nil {
				t.Fatal(err)
			}
			c, err := gitx.CommitTree(ctx, l.Dir, tree, tip, "x")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			_, err = l.Land(ctx, c, tip, "t", "b")
			if stays {
				var coded *cgerr.CodedError
				if !errors.As(err, &coded) || coded.Code != cgerr.ExitLandingBlocked || !strings.Contains(err.Error(), ".lock file") {
					t.Errorf("%s stays: %v", lock, err)
				}
				if err := os.Remove(file); err != nil {
					t.Fatal(err)
				}
				if !gitx.IsClean(ctx, l.Dir) {
					t.Errorf("%s stays: something is left in the checkout", lock)
				}
				if _, err := l.Land(ctx, c, tip, "t", "b"); err != nil || !gitx.IsClean(ctx, l.Dir) {
					t.Errorf("%s deleted: %v", lock, err)
				}
				continue
			}
			if err != nil {
				t.Errorf("%s: %v", lock, err)
				continue
			}
			if now, err := l.LocalTip(ctx); err != nil || now != c {
				t.Errorf("%s: %s, %v", lock, now, err)
			}
			if !gitx.IsClean(ctx, l.Dir) {
				t.Errorf("%s: the checkout isn't clean", lock)
			}
		}
	}
}

// The user has staged the same change, and has an ignored file where it removes
// one. git refuses to update the checkout, and nothing takes that file away.
func TestCommitLanderKeepsIgnoredFileInOldPlace(t *testing.T) {
	saved := landRetryDelay
	landRetryDelay = time.Millisecond
	t.Cleanup(func() { landRetryDelay = saved })
	ctx := context.Background()
	l, _ := landCommitFixture(t)
	l.Strategy, l.Log = workspace.StrategyLocal, io.Discard
	git := func(args ...string) string {
		t.Helper()
		out, err := gitx.Run(ctx, l.Dir, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	file := filepath.Join(l.Dir, "old")
	if err := os.WriteFile(file, []byte("theirs"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", "old")
	git("commit", "--quiet", "-m", "old")
	tip, err := l.Tip(ctx)
	if err != nil {
		t.Fatal(err)
	}
	git("mv", "old", "new")
	c, err := gitx.CommitTree(ctx, l.Dir, git("write-tree"), tip, "x")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(l.Dir, ".git", "info", "exclude"), []byte("old\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = l.Land(ctx, c, tip, "t", "b"); err == nil {
		t.Error("git didn't refuse, so this shows nothing")
	}
	if b, rerr := os.ReadFile(file); rerr != nil || string(b) != "mine" { //nolint:gosec // the test's own file
		t.Errorf("the ignored file has %q, %v", b, rerr)
	}
}

// git finds out late that it can't move the branch, in a way that can't be seen
// before. With merge.autoStash it would have stashed the user's change by then.
func TestCommitLanderDoesNotStash(t *testing.T) {
	saved := landRetryDelay
	landRetryDelay = time.Millisecond
	t.Cleanup(func() { landRetryDelay = saved })
	ctx := context.Background()
	l, _ := landCommitFixture(t)
	l.Strategy, l.Log = workspace.StrategyLocal, io.Discard
	git := func(args ...string) string {
		t.Helper()
		out, err := gitx.Run(ctx, l.Dir, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	write := func(path, content string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), mode); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(l.Dir, "file")
	write(file, "one", 0o600)
	git("add", "file")
	git("commit", "--quiet", "-m", "file")
	tip, err := l.Tip(ctx)
	if err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(l.Dir, "new"), "new", 0o600)
	git("add", "new")
	c, err := gitx.CommitTree(ctx, l.Dir, git("write-tree"), tip, "x")
	if err != nil {
		t.Fatal(err)
	}
	git("rm", "--quiet", "--force", "new")
	write(file, "mine", 0o600)
	git("config", "merge.autoStash", "true")
	hooks := filepath.Join(l.Dir, ".git", "test-hooks")
	if err := os.Mkdir(hooks, 0o700); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(hooks, "reference-transaction"), "#!/bin/sh\n[ \"$1\" = prepared ] || exit 0\nif grep -q refs/heads/main; then exit 1; fi\n", 0o700)
	git("config", "core.hooksPath", hooks)

	if _, err := l.Land(ctx, c, tip, "t", "b"); err == nil || !strings.Contains(err.Error(), "it stopped half-way") {
		t.Errorf("git didn't stop half-way, so this shows nothing: %v", err)
	}
	if b, err := os.ReadFile(file); err != nil || string(b) != "mine" { //nolint:gosec // the test's own file
		t.Errorf("the user's change is gone: %q, %v", b, err)
	}
}

// When the push fails and origin can't be read after it, it isn't known what
// origin took, whatever git said.
func TestCommitLanderLosesOrigin(t *testing.T) {
	ctx := context.Background()
	l, commit := landCommitFixture(t)
	l.Strategy = workspace.StrategyDirectToMain
	tip, err := l.Tip(ctx)
	if err != nil {
		t.Fatal(err)
	}
	mustGit(t, ctx, l.Dir, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "none"))
	_, err = l.Land(ctx, commit(tip, "x"), tip, "t", "b")
	var coded *cgerr.CodedError
	if !errors.As(err, &coded) || coded.Code != cgerr.ExitRemote {
		t.Errorf("err %v", err)
	}
}

package worktree

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
)

// Local lands are serialised by an OS file lock on a file in the shared git
// dir. Without it, two lands can each run `merge --ff-only` in the main
// checkout at once: the loser writes its files into the working tree before
// git's ref update fails, leaving the checkout with files its HEAD does not
// have. A retry cannot repair that, so the lands must not overlap.
//
// The lock is flock(2) on Unix and LockFileEx on Windows, so the OS drops it
// when the holding process exits, however it exits. There is no stale lock to
// detect or take over. The file itself stays; only the lock on it matters.
const landLockName = "cg-land.lock"

// Variables so tests can shorten them.
var (
	landLockWait = 60 * time.Second // give up waiting for another land
	landLockPoll = 50 * time.Millisecond
)

// acquireLandLock takes the land lock for the repository containing dir and
// returns a function that releases it. It waits while another land holds the
// lock and fails with ExitPushFail once landLockWait has passed.
func acquireLandLock(ctx context.Context, dir string, logf func(string, ...any)) (func(), error) {
	return acquireLock(ctx, dir, landLockName, "land", logf)
}

// renameLockName is the lock that one run of `cg migrate names --apply` holds
// from beginning to end. It takes the land lock too while it lands.
const renameLockName = "cg-rename.lock"

// AcquireRenameLock is acquireLandLock for a run that renames projects and
// areas.
func AcquireRenameLock(ctx context.Context, dir string, logw io.Writer) (func(), error) {
	return acquireLock(ctx, dir, renameLockName, "rename", neutralLogf(logw))
}

// AcquireRenameStateLock is held only while what the renames at session start
// remember is read and written.
func AcquireRenameStateLock(ctx context.Context, dir string) (func(), error) {
	return acquireLock(ctx, dir, "cg-rename-state.lock", "session start", func(string, ...any) {})
}

// acquireLock takes the lock called name. what is what holds it, for messages.
func acquireLock(ctx context.Context, dir, name, what string, logf func(string, ...any)) (func(), error) {
	common, err := gitx.Run(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return nil, err
	}
	path := filepath.Join(common, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o644) //nolint:gosec // fixed name in the git dir
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(landLockWait)
	waiting := false
	for {
		got, err := tryLockFile(f)
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("locking %s: %w", session.Neutralise(path), err)
		}
		if got {
			return func() {
				_ = unlockFile(f)
				_ = f.Close()
			}, nil
		}
		if time.Now().After(deadline) {
			_ = f.Close()
			return nil, cgerr.New(cgerr.ExitPushFail,
				"another %s has held %s for over %s", what, session.Neutralise(path), landLockWait)
		}
		if !waiting {
			logf("waiting for another session's %s to finish\n", what)
			waiting = true
		}
		select {
		case <-ctx.Done():
			_ = f.Close()
			return nil, ctx.Err()
		case <-time.After(landLockPoll):
		}
	}
}

package worktree

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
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
	LockWait     = 60 * time.Second // give up waiting for a lock
	landLockPoll = 50 * time.Millisecond
	// UpdateWait is how long a landing that has pushed waits to update the
	// checkout. It is short: the landing has succeeded, and a caller with a time
	// limit has to see that.
	UpdateWait = 10 * time.Second
)

// acquireLandLock takes the land lock for the repository containing dir and
// returns a function that releases it. It waits while another land holds the
// lock and fails with ExitPushFail once LockWait has passed.
func acquireLandLock(ctx context.Context, dir string, logf func(string, ...any)) (func(), error) {
	path, err := landFile(ctx, dir, landLockName)
	if err != nil {
		return nil, err
	}
	release, err := acquireLock(ctx, path, "land", logf)
	if err != nil {
		return nil, err
	}
	return marked(release), nil
}

// renameLockName is the workspace's lock. One run of `cg migrate names --apply`
// holds it from beginning to end, and takes the land lock too while it lands. So
// does every command that reads the workspace's files and writes them back
// later, or one would undo what the other did in between (#499). A landing holds
// it while it moves a checkout (#501). Who takes both takes this one first, or
// two could wait for each other.
const renameLockName = "cg-rename.lock"

// envLockHeld is set for what cg starts while it holds the workspace's lock or
// the land lock. A git hook that runs cg would otherwise wait for the cg that
// waits for the hook.
const envLockHeld = "CG_LOCK_HELD"

// ErrBusy says that another process has the workspace's lock.
var ErrBusy = errors.New("another cg command is working in this workspace")

// AcquireRenameLock takes the workspace's lock for a run that renames projects
// and areas. It waits as acquireLandLock does.
func AcquireRenameLock(ctx context.Context, dir string, logw io.Writer) (func(), error) {
	path, err := workspaceLockFile(ctx, dir)
	if err != nil {
		return nil, err
	}
	return waitForWorkspace(ctx, path, neutralLogf(logw))
}

// TryLockWorkspace takes the workspace's lock without waiting. It fails with
// ErrBusy when another process has it.
func TryLockWorkspace(ctx context.Context, dir string) (func(), error) {
	path, err := workspaceLockFile(ctx, dir)
	if err != nil {
		return nil, err
	}
	release, err := tryLock(path)
	if err != nil {
		return nil, err
	}
	return marked(release), nil
}

// LockWorkspace takes the workspace's lock for a command that changes files of
// the workspace at dir, which is in a git repository. It waits as
// acquireLandLock does. When the lock can't be taken for another reason than
// ErrBusy, or it is busy and what holds it can be waiting for this command
// (envLockHeld), it warns on logw and the command goes on without it.
func LockWorkspace(ctx context.Context, dir string, logw io.Writer) (func(), error) {
	lock := func() (func(), error) { return AcquireRenameLock(ctx, dir, logw) }
	mayWait := !setOffByHolder()
	if !mayWait {
		lock = func() (func(), error) { return TryLockWorkspace(ctx, dir) }
	}
	release, err := lock()
	if err == nil {
		return release, nil
	}
	if ctx.Err() != nil || mayWait && errors.Is(err, ErrBusy) {
		return nil, err
	}
	return unprotected(neutralLogf(logw), err), nil
}

// unprotected warns that a command goes on without the workspace's lock.
func unprotected(logf func(string, ...any), err error) (release func()) {
	logf("warning: this command isn't protected against a rename or another cg command at the same time: %v\n", err)
	return func() {}
}

// lockForLanding takes the workspace's lock for a landing in the repository git
// takes dir to be in. It calls waiting once when it has to wait, and fails with
// ErrBusy after wait, or at once when what holds the lock can be waiting for this
// landing. When the lock can't be taken for another reason, it warns and the
// landing goes on without it.
func lockForLanding(ctx context.Context, dir string, wait time.Duration, waiting func(), logf func(string, ...any)) (func(), error) {
	path, err := landFile(ctx, dir, renameLockName)
	if err == nil {
		var release func()
		if setOffByHolder() {
			release, err = tryLock(path)
		} else {
			release, err = pollLock(ctx, path, wait, waiting)
		}
		if err == nil {
			return marked(release), nil
		}
	}
	if ctx.Err() != nil || errors.Is(err, ErrBusy) {
		return nil, err
	}
	return unprotected(logf, err), nil
}

// lockLocalLanding is lockForLanding for a landing that is the move of the
// checkout itself, so without the lock it lands nothing.
func lockLocalLanding(ctx context.Context, dir string, logf func(string, ...any)) (func(), error) {
	release, err := lockForLanding(ctx, dir, LockWait, func() { sayWaiting(logf) }, logf)
	if !errors.Is(err, ErrBusy) {
		return release, err
	}
	if setOffByHolder() {
		return unprotected(logf, err), nil
	}
	return nil, cgerr.New(cgerr.ExitPushFail, "%w: waited %s for it, and nothing has landed. "+
		"Run this again once it has ended: its lock ends with it, and there is no file to delete", err, LockWait)
}

func sayWaiting(logf func(string, ...any)) { logf("%v; waiting for it to end\n", ErrBusy) }

// waitForWorkspace is TryLockWorkspace that waits for the lock at path.
func waitForWorkspace(ctx context.Context, path string, logf func(string, ...any)) (func(), error) {
	release, err := pollLock(ctx, path, LockWait, func() { sayWaiting(logf) })
	if errors.Is(err, ErrBusy) {
		return nil, cgerr.New(cgerr.ExitPushFail, "%w: waited %s for it, and nothing was changed. "+
			"Run this again once it has ended: its lock ends with it, and there is no file to delete", err, LockWait)
	}
	if err != nil {
		return nil, err
	}
	return marked(release), nil
}

// marks is what envLockHeld was before this process set it, and how many of its
// locks have it set.
var marks struct {
	sync.Mutex
	held   int
	before string
	was    bool
}

// marked sets envLockHeld until release is called. With two locks held at once, the
// mark stays until both are released.
func marked(release func()) func() {
	marks.Lock()
	defer marks.Unlock()
	if marks.held == 0 {
		marks.before, marks.was = os.LookupEnv(envLockHeld)
	}
	marks.held++
	_ = os.Setenv(envLockHeld, "1")
	return func() {
		marks.Lock()
		marks.held--
		if marks.held == 0 {
			if marks.was {
				_ = os.Setenv(envLockHeld, marks.before)
			} else {
				_ = os.Unsetenv(envLockHeld)
			}
		}
		marks.Unlock()
		release()
	}
}

// setOffByHolder says whether this cg was started by one that holds a lock, a git
// hook for example. The mark this process sets for its own locks doesn't count.
func setOffByHolder() bool {
	marks.Lock()
	defer marks.Unlock()
	if marks.held > 0 {
		return marks.before != ""
	}
	return os.Getenv(envLockHeld) != ""
}

// AcquireRenameStateLock is held only while what the renames at session start
// remember is read and written.
func AcquireRenameStateLock(ctx context.Context, dir string) (func(), error) {
	path, err := landFile(ctx, dir, "cg-rename-state.lock")
	if err != nil {
		return nil, err
	}
	return acquireLock(ctx, path, "session start", func(string, ...any) {})
}

// AcquireAutoSyncStateLock is AcquireRenameStateLock for what the automatic
// update of the framework content remembers (internal/autosync).
func AcquireAutoSyncStateLock(ctx context.Context, dir string) (func(), error) {
	path, err := landFile(ctx, dir, "cg-auto-sync.lock")
	if err != nil {
		return nil, err
	}
	return acquireLock(ctx, path, "session start", func(string, ...any) {})
}

// noticeLockName is the lock on the notice about a commit (internal/notice). It is
// held only while that is read, deleted or written.
const noticeLockName = "cg-notice.lock"

// AcquireNoticeLock waits for the notice's lock in the shared git folder common.
func AcquireNoticeLock(ctx context.Context, common string) (func(), error) {
	return pollLock(ctx, filepath.Join(common, noticeLockName), LockWait, nil)
}

// TryLockNotice is AcquireNoticeLock without waiting. It fails with ErrBusy when
// another process has the lock.
func TryLockNotice(common string) (func(), error) {
	return tryLock(filepath.Join(common, noticeLockName))
}

// landFile is the file name in the shared git folder of the repository git
// takes dir to be in.
func landFile(ctx context.Context, dir, name string) (string, error) {
	common, err := gitx.Run(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", err
	}
	return filepath.Join(common, name), nil
}

// workspaceLockFile is the workspace's lock in the repository dir is in, whatever
// repository the environment names.
func workspaceLockFile(ctx context.Context, dir string) (string, error) {
	common, err := gitx.OwnCommonDir(ctx, dir)
	if err != nil {
		return "", err
	}
	return filepath.Join(common, renameLockName), nil
}

// acquireLock takes the lock at path. what is what holds it, for messages.
func acquireLock(ctx context.Context, path, what string, logf func(string, ...any)) (func(), error) {
	release, err := pollLock(ctx, path, LockWait, func() { logf("waiting for another session's %s to finish\n", what) })
	if errors.Is(err, ErrBusy) {
		return nil, cgerr.New(cgerr.ExitPushFail,
			"another %s has held %s for over %s", what, session.Neutralise(path), LockWait)
	}
	return release, err
}

// pollLock takes the lock at path. It calls waiting, if there is one, once when it
// has to wait, and fails with ErrBusy after wait.
func pollLock(ctx context.Context, path string, wait time.Duration, waiting func()) (func(), error) {
	deadline := time.Now().Add(wait)
	for {
		release, err := tryLock(path)
		if !errors.Is(err, ErrBusy) || time.Now().After(deadline) {
			return release, err
		}
		if waiting != nil {
			waiting()
			waiting = nil
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(landLockPoll):
		}
	}
}

// tryLock takes the lock at path, or fails with ErrBusy.
func tryLock(path string) (func(), error) {
	release, busy, err := session.TryLockFile(path)
	if err != nil {
		return nil, fmt.Errorf("locking %s: %w", session.Neutralise(path), err)
	}
	if busy {
		return nil, ErrBusy
	}
	return release, nil
}

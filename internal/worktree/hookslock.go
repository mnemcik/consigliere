package worktree

import (
	"context"
	"path/filepath"
	"time"
)

// hooksLockName is the lock one check of the git hooks holds (githooks.Ensure).
// It isn't the workspace's lock: a command can hold that one for as long as a
// download takes, and it runs such a check itself. It is always taken last, and
// what it covers starts no git hook, so it needs no mark (envLockHeld).
const hooksLockName = "cg-hooks.lock"

// AcquireHooksLock takes the lock for the git hooks of the repository whose shared
// git folder is common. It tries at least once and waits for wait at most; then it
// fails with ErrBusy.
func AcquireHooksLock(ctx context.Context, common string, wait time.Duration) (func(), error) {
	return pollLock(ctx, filepath.Join(common, hooksLockName), wait, nil)
}

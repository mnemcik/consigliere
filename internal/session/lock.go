package session

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Badge writers run as separate processes (hook bodies, agent commands), so
// two of them can read the same badge and the later write drops the earlier
// change. withBadgeLock serialises each read-modify-write per session with an
// OS advisory lock (flock on Unix, LockFileEx on Windows) held on a lock file
// next to the badge. The OS releases the lock when its holder exits, so a
// crashed writer never leaves a stale lock behind, and lock files are never
// deleted while a session's badge exists.
//
// The lock fails open: a hook must never hang or fail the session, so after
// lockWait the change runs without the lock.
var (
	lockWait  = time.Second // below the 1.5 s budget Claude Code gives SessionEnd hooks
	lockRetry = 10 * time.Millisecond
)

// lockFile returns the lock path for a session's badge. It does not end in
// .json, so badge globs never pick it up.
func lockFile(root, sessionID string) string {
	return filepath.Join(ContextDir(root), sessionID+".lock")
}

// withBadgeLock runs fn while holding the session's badge lock. When the lock
// cannot be taken (no session-context directory yet, an OS error, or another
// writer holding it beyond lockWait), fn runs without it.
func withBadgeLock(root, sessionID string, fn func() error) error {
	if f := acquireBadgeLock(lockFile(root, sessionID)); f != nil {
		defer unlockFile(f)
	}
	return fn()
}

// acquireBadgeLock returns the open, locked lock file, or nil when the caller
// should proceed unlocked. The lock file is opened without following a link
// and must be a regular file (tryLockFile), and the session-context folder
// must be a real directory (checkContextDir), so a link planted at either
// never makes cg create, lock or touch a file elsewhere. A successful lock
// refreshes the file's modification time through the open file (touchLock),
// which the session gate uses to prune lock files nobody uses.
func acquireBadgeLock(path string) *os.File {
	if checkContextDir(filepath.Dir(path)) != nil {
		return nil
	}
	deadline := time.Now().Add(lockWait)
	for {
		f, busy, err := tryLockFile(path, true)
		if f != nil {
			now := time.Now()
			_ = touchLock(f, now)
			return f
		}
		if err != nil || !busy || time.Now().After(deadline) {
			return nil // fail open rather than block the session
		}
		time.Sleep(lockRetry)
	}
}

// TryLockFile takes the lock on the file at path without waiting, and makes the
// file when there is none. busy says that another process has the lock. An entry
// that isn't a regular file of its own, such as a link, is an error.
func TryLockFile(path string) (release func(), busy bool, err error) {
	f, busy, err := tryLockFile(path, true)
	if err != nil || busy {
		return nil, busy, err
	}
	if f == nil {
		return nil, false, errors.ErrUnsupported
	}
	return func() { unlockFile(f) }, false, nil
}

// opOpen is the operation the open errors of badge, lock and folder checks
// name.
const opOpen = "open"

// errNotLockFile is why an entry at a lock path isn't locked: it isn't a
// regular file (a link, a directory, a FIFO, a device or a socket), or it is
// one with another hard link.
var errNotLockFile = errors.New("lock entry is not a regular file with a single link")

// removeBadge deletes a session's badge file. The caller holds the lock. A
// session-context folder that isn't a real directory holds no badge
// (checkContextDir), so nothing is deleted through it.
func removeBadge(root, sessionID string) error {
	if err := checkContextDir(ContextDir(root)); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := os.Remove(ContextFile(root, sessionID)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

//go:build unix

package session

import (
	"errors"
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// tryLockFile opens path and takes an exclusive, non-blocking flock on it. It
// returns the locked file, or busy=true when the caller should retry: another
// holder has the lock, or the file was replaced after it was opened. The open
// doesn't follow a link at path (O_NOFOLLOW), doesn't block on a FIFO, and
// creates the file only when create is set; an entry that isn't a regular
// file on the open file, or that has another hard link (whose name could be
// anywhere on the volume), is refused (errNotLockFile) before it is locked.
func tryLockFile(path string, create bool) (f *os.File, busy bool, err error) {
	flags := os.O_RDWR | unix.O_NOFOLLOW | unix.O_NONBLOCK | unix.O_NOCTTY
	if create {
		flags |= os.O_CREATE
	}
	f, err = os.OpenFile(path, flags, 0o600) //nolint:gosec // the lock file in the session-context folder
	if err != nil {
		if errors.Is(err, unix.ELOOP) || errors.Is(err, unix.ENXIO) || errors.Is(err, unix.EOPNOTSUPP) {
			return nil, false, &os.PathError{Op: opOpen, Path: path, Err: errNotLockFile}
		}
		return nil, false, err
	}
	if fi, serr := f.Stat(); serr != nil || !fi.Mode().IsRegular() || hasOtherLinks(f, fi) {
		_ = f.Close()
		if serr != nil {
			return nil, false, serr
		}
		return nil, false, &os.PathError{Op: opOpen, Path: path, Err: errNotLockFile}
	}
	return lockOpened(f, path)
}

// lockOpened locks an already opened lock file. Pruning deletes a lock file
// only while holding its lock, so a writer that opened the file before it was
// deleted must not keep using it: after locking, it checks that path still
// names the same file, and otherwise releases it and reports busy, so the
// retry opens the file that now exists. Without this check, two writers could
// hold locks on two different files at the same path. The path is checked
// with Lstat, so a link swapped in names a different entry.
func lockOpened(f *os.File, path string) (*os.File, bool, error) {
	if err := unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, unix.EWOULDBLOCK) {
			return nil, true, nil
		}
		return nil, false, err
	}
	held, herr := f.Stat()
	named, nerr := os.Lstat(path)
	if herr != nil || nerr != nil || !os.SameFile(held, named) {
		unlockFile(f)
		return nil, true, nil
	}
	return f, false, nil
}

// hasOtherLinks reports whether the opened file has more than one hard link.
func hasOtherLinks(_ *os.File, fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Nlink > 1
}

// touchLock sets the open lock file's access and modification times to t,
// through the file rather than its path.
func touchLock(f *os.File, t time.Time) error {
	tv := unix.NsecToTimeval(t.UnixNano())
	return unix.Futimes(int(f.Fd()), []unix.Timeval{tv, tv})
}

// unlockFile releases the lock by unlocking and closing the file.
func unlockFile(f *os.File) {
	_ = unix.Flock(int(f.Fd()), unix.LOCK_UN)
	_ = f.Close()
}

// removeLocked releases the lock f holds on path, first deleting path when
// remove is set. On Unix the file can be deleted while it is locked, so no
// other writer can take the lock in between.
func removeLocked(f *os.File, path string, remove bool) {
	if remove {
		_ = os.Remove(path)
	}
	unlockFile(f)
}

//go:build windows

package session

import (
	"errors"
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// tryLockFile opens path and takes an exclusive, non-blocking LockFileEx lock
// on its first byte. It returns the locked file, or busy=true when another
// holder has the lock. The open doesn't follow a reparse point at path
// (FILE_FLAG_OPEN_REPARSE_POINT), and creates the file only when create is
// set; the opened entry must be a file cg reads (badgeIsFile: not a link, a
// junction, a directory or a device) with no other hard link (whose name
// could be anywhere on the volume), or it is refused (errNotLockFile) before
// it is locked. The share mode is the os package's (no
// FILE_SHARE_DELETE), so a lock file that is open can't be deleted.
func tryLockFile(path string, create bool) (f *os.File, busy bool, err error) {
	f, err = openLockFile(path, create)
	if err != nil {
		return nil, false, err
	}
	fi, err := f.Stat()
	if err == nil {
		var ok bool
		if ok, err = badgeIsFile(f, fi); err == nil && !ok {
			err = &os.PathError{Op: opOpen, Path: path, Err: errNotLockFile}
		}
	}
	if err == nil && hasOtherLinks(f, fi) {
		err = &os.PathError{Op: opOpen, Path: path, Err: errNotLockFile}
	}
	if err != nil {
		_ = f.Close()
		return nil, false, err
	}
	ol := new(windows.Overlapped)
	err = windows.LockFileEx(windows.Handle(f.Fd()),
		windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, ol)
	if err != nil {
		_ = f.Close()
		if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
			return nil, true, nil
		}
		return nil, false, err
	}
	return f, false, nil
}

// hasOtherLinks reports whether the opened file has more than one hard link.
// A file whose link count can't be read counts as having others.
func hasOtherLinks(f *os.File, _ os.FileInfo) bool {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &info); err != nil {
		return true
	}
	return info.NumberOfLinks > 1
}

// openLockFile opens the lock file at path for reading and writing without
// following a reparse point, creating it when create is set. A long path is
// opened in its \\?\ form (longPath), as openBadge does.
func openLockFile(path string, create bool) (*os.File, error) {
	p, err := syscall.UTF16PtrFromString(longPath(path))
	if err != nil {
		return nil, &os.PathError{Op: opOpen, Path: path, Err: err}
	}
	disposition := uint32(syscall.OPEN_EXISTING)
	if create {
		disposition = syscall.OPEN_ALWAYS
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ|syscall.GENERIC_WRITE,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, disposition,
		syscall.FILE_ATTRIBUTE_NORMAL|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &os.PathError{Op: opOpen, Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

// touchLock sets the open lock file's access and modification times to t,
// through the handle rather than its path.
func touchLock(f *os.File, t time.Time) error {
	ft := windows.NsecToFiletime(t.UnixNano())
	return windows.SetFileTime(windows.Handle(f.Fd()), nil, &ft, &ft)
}

// unlockFile releases the lock by unlocking and closing the file.
func unlockFile(f *os.File) {
	_ = windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, new(windows.Overlapped))
	_ = f.Close()
}

// removeLocked releases the lock f holds on path, then deletes path when remove
// is set. Windows can't delete a file that is open, so the lock has to go
// first. That is still safe: a writer that opens the file in between holds it
// open, and the delete then fails and leaves it.
func removeLocked(f *os.File, path string, remove bool) {
	unlockFile(f)
	if remove {
		_ = os.Remove(path)
	}
}

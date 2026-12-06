//go:build windows

package session

import (
	"os"
	"syscall"
)

// openBadge opens a badge state file for reading without following it when
// it is a link or another name-surrogate reparse point: the handle is the
// link's own, which the caller's type check on the opened file then refuses.
// Windows has no FIFOs in the file system, so the open can't block on one.
// FILE_FLAG_BACKUP_SEMANTICS lets a directory named like a badge be opened
// too, so it is refused by the same type check.
func openBadge(path string) (*os.File, error) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING,
		syscall.FILE_FLAG_OPEN_REPARSE_POINT|syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return nil, &os.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

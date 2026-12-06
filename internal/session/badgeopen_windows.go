//go:build windows

package session

import (
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// openBadge opens a badge state file for reading without following it when
// it is a reparse point (FILE_FLAG_OPEN_REPARSE_POINT): the handle is the
// entry's own, which badgeIsFile then checks. Windows has no FIFOs in the
// file system, so the open can't block on one. FILE_FLAG_BACKUP_SEMANTICS
// lets a directory named like a badge be opened too, so that badgeIsFile
// refuses it. The share mode lets another session replace the badge (rename
// over it) while it is open.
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

// fileAttributeTagInfo is FILE_ATTRIBUTE_TAG_INFO.
type fileAttributeTagInfo struct {
	FileAttributes uint32
	ReparseTag     uint32
}

// reparseTagNameSurrogate is the bit of a reparse tag that marks a name
// surrogate: an entry that stands for another one, such as a symbolic link
// or a junction (IsReparseTagNameSurrogate).
const reparseTagNameSurrogate = 0x20000000

// badgeIsFile reports whether the opened badge is a file cg reads: a regular
// file, or a file whose reparse point holds its own data rather than naming
// another entry (such as a file a cloud sync client manages, which Go reports
// as irregular). A link, a junction, a directory, a pipe, a device or a
// socket is refused.
func badgeIsFile(f *os.File, fi os.FileInfo) bool {
	m := fi.Mode()
	if m.IsRegular() {
		return true
	}
	if m&os.ModeType != os.ModeIrregular {
		return false
	}
	var ti fileAttributeTagInfo
	if err := windows.GetFileInformationByHandleEx(windows.Handle(f.Fd()), windows.FileAttributeTagInfo,
		(*byte)(unsafe.Pointer(&ti)), uint32(unsafe.Sizeof(ti))); err != nil { //nolint:gosec // FILE_ATTRIBUTE_TAG_INFO buffer of its own size
		return false
	}
	return ti.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 &&
		ti.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 &&
		ti.ReparseTag&reparseTagNameSurrogate == 0
}

// isNotFileOpenErr reports whether openBadge failed because the entry isn't a
// file cg reads. On Windows the open doesn't follow links, so it never fails
// for that reason: badgeIsFile refuses such an entry on the open handle.
func isNotFileOpenErr(error) bool { return false }

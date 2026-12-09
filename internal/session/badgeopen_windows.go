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
// over it) while it is open. A long path is opened in its \\?\ form
// (longPath), as the os package's own opens can do.
func openBadge(path string) (*os.File, error) {
	p, err := syscall.UTF16PtrFromString(longPath(path))
	if err != nil {
		return nil, &os.PathError{Op: opOpen, Path: path, Err: err}
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING,
		syscall.FILE_FLAG_OPEN_REPARSE_POINT|syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return nil, &os.PathError{Op: opOpen, Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

// openStateAppend opens a session state file in the session-context folder
// for appending, creating it when absent, without following a reparse point
// at path, as openBadge opens a badge, so that the caller can check the
// opened entry's type (badgeIsFile) before writing. The access is the os
// package's for O_APPEND (writes go to the end of the file), with the right
// to read the attributes the type check needs.
func openStateAppend(path string) (*os.File, error) {
	p, err := syscall.UTF16PtrFromString(longPath(path))
	if err != nil {
		return nil, &os.PathError{Op: opOpen, Path: path, Err: err}
	}
	h, err := syscall.CreateFile(p,
		windows.FILE_APPEND_DATA|windows.FILE_WRITE_ATTRIBUTES|windows.FILE_WRITE_EA|
			windows.STANDARD_RIGHTS_WRITE|windows.SYNCHRONIZE|windows.FILE_READ_ATTRIBUTES,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_ALWAYS,
		syscall.FILE_ATTRIBUTE_NORMAL|syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, &os.PathError{Op: opOpen, Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

// longPathMin is the length from which the os package opens an absolute path
// in its \\?\ form (MAX_PATH less room for an 8.3 file name), so that
// Windows builds without long-path support can open it.
const longPathMin = 248

// longPath returns an absolute drive or UNC path of at least longPathMin
// characters in its \\?\ form, and any other path unchanged. The path is
// normalised first with GetFullPathName, as the os package does, since the
// \\?\ form turns the system's own normalisation off (which trims the
// trailing dots and spaces of the last component and a single trailing dot
// of the others, so a reader and a writer could otherwise name different
// entries). It always prefixes such a path, even where the system
// supports long paths, which is harmless; relative paths are left alone
// (badge paths are absolute). If normalising fails, the path is unchanged.
func longPath(path string) string {
	if len(path) < longPathMin || hasDevicePrefix(path) {
		return path
	}
	unc := os.IsPathSeparator(path[0]) && os.IsPathSeparator(path[1])
	drive := len(path) >= 3 && path[1] == ':' && os.IsPathSeparator(path[2])
	if !unc && !drive {
		return path
	}
	full, err := fullPathName(path)
	if err != nil {
		return path
	}
	if unc {
		return `\\?\UNC\` + full[2:]
	}
	return `\\?\` + full
}

// fullPathName is GetFullPathName.
func fullPathName(path string) (string, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	n := uint32(1024) // grown below when the full path is longer
	for {
		buf := make([]uint16, n)
		got, err := windows.GetFullPathName(p, n, &buf[0], nil)
		if err != nil {
			return "", err
		}
		if got < n {
			return windows.UTF16ToString(buf[:got]), nil
		}
		n = got
	}
}

// hasDevicePrefix reports whether path already starts with an extended or
// device prefix (\\?\ or \\.\ with either separator, or exactly \??\),
// which longPath leaves alone.
func hasDevicePrefix(path string) bool {
	if len(path) < 4 || !os.IsPathSeparator(path[3]) {
		return false
	}
	switch {
	case os.IsPathSeparator(path[0]) && os.IsPathSeparator(path[1]):
		return path[2] == '?' || path[2] == '.'
	case path[:4] == `\??\`:
		return true
	}
	return false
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

// queryAttributeTag reads an open file's attributes and reparse tag. It is a
// variable so tests can make the query fail.
var queryAttributeTag = func(h windows.Handle, ti *fileAttributeTagInfo) error {
	return windows.GetFileInformationByHandleEx(h, windows.FileAttributeTagInfo,
		(*byte)(unsafe.Pointer(ti)), uint32(unsafe.Sizeof(*ti))) //nolint:gosec // FILE_ATTRIBUTE_TAG_INFO buffer of its own size
}

// badgeIsFile reports whether the opened badge is a file cg reads: a regular
// file, or a file whose reparse point holds its own data rather than naming
// another entry (such as a file a cloud sync client manages, which Go reports
// as irregular). A link, a junction, a directory, a pipe, a device or a
// socket is refused. A failed query of the reparse tag is an error, not a
// refusal, so the caller doesn't take a badge it couldn't classify for no
// badge.
func badgeIsFile(f *os.File, fi os.FileInfo) (bool, error) {
	m := fi.Mode()
	if m.IsRegular() {
		return true, nil
	}
	if m&os.ModeType != os.ModeIrregular {
		return false, nil
	}
	var ti fileAttributeTagInfo
	if err := queryAttributeTag(windows.Handle(f.Fd()), &ti); err != nil {
		return false, &os.PathError{Op: "GetFileInformationByHandleEx", Path: f.Name(), Err: err}
	}
	return ti.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 &&
		ti.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 &&
		ti.ReparseTag&reparseTagNameSurrogate == 0, nil
}

// isNotFileOpenErr reports whether openBadge failed because the entry isn't a
// file cg reads. On Windows the open doesn't follow links, so it never fails
// for that reason: badgeIsFile refuses such an entry on the open handle.
func isNotFileOpenErr(error) bool { return false }

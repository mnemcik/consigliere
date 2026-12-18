//go:build windows

package keptfiles

import (
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// fileRenameInformation is FILE_RENAME_INFORMATION (ntifs.h), laid out as
// the Go standard library's internal/syscall/windows declares it.
type fileRenameInformation struct {
	ReplaceIfExists bool
	RootDirectory   windows.Handle
	FileNameLength  uint32
	FileName        [windows.MAX_PATH]uint16
}

// renameAt moves name from the directory fromDir to the same name in toDir,
// refusing to replace an existing entry. Like the standard library's
// os.Root rename, it opens the entry relative to fromDir's handle (the entry
// itself, not what a link or junction points to) and renames it with
// RootDirectory set to toDir's handle, so no path is looked up again: a
// directory swapped for a junction after the handles were opened can't
// redirect it. Another volume fails, and the caller copies then.
func renameAt(fromDir, toDir *os.File, name string) error {
	// The lookup relative to a handle walks every component of name, and a
	// junction on the way would be followed: take only one component. (The
	// copy fallback goes through os.Root, which splits on both separators.)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `\/`) {
		return windows.ERROR_INVALID_NAME
	}
	objName, err := windows.NewNTUnicodeString(name)
	if err != nil {
		return err
	}
	oa := &windows.OBJECT_ATTRIBUTES{
		RootDirectory: windows.Handle(fromDir.Fd()),
		ObjectName:    objName,
	}
	oa.Length = uint32(unsafe.Sizeof(*oa))
	var h windows.Handle
	if err := windows.NtCreateFile(&h, windows.SYNCHRONIZE|windows.DELETE, oa, &windows.IO_STATUS_BLOCK{}, nil, 0,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, windows.FILE_OPEN,
		windows.FILE_OPEN_REPARSE_POINT|windows.FILE_OPEN_FOR_BACKUP_INTENT|windows.FILE_SYNCHRONOUS_IO_NONALERT, 0, 0); err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(h) }()

	p16, err := windows.UTF16FromString(name)
	if err != nil {
		return err
	}
	info := fileRenameInformation{RootDirectory: windows.Handle(toDir.Fd())}
	if len(p16) > len(info.FileName) {
		return windows.ERROR_FILENAME_EXCED_RANGE
	}
	copy(info.FileName[:], p16)
	info.FileNameLength = uint32((len(p16) - 1) * 2)                                                   //nolint:gosec // at most MAX_PATH
	return windows.NtSetInformationFile(h, &windows.IO_STATUS_BLOCK{}, (*byte)(unsafe.Pointer(&info)), //nolint:gosec // FILE_RENAME_INFORMATION buffer for the syscall
		uint32(unsafe.Sizeof(info)), windows.FileRenameInformation)
}

//go:build windows

package keptfiles

import (
	"os"

	"golang.org/x/sys/windows"
)

// renameAt moves name from the directory fromDir to the same name in toDir,
// refusing to replace an existing entry (MoveFileEx without
// MOVEFILE_REPLACE_EXISTING) and refusing another volume (no
// MOVEFILE_COPY_ALLOWED: the caller copies then). The directories are the
// handles opened through the roots, named by their final paths, so a link
// or junction on the way when they were opened can't redirect the move; only
// an ancestor swapped between that and the move could.
func renameAt(fromDir, toDir *os.File, name string) error {
	fp, err := finalPath(fromDir)
	if err != nil {
		return err
	}
	tp, err := finalPath(toDir)
	if err != nil {
		return err
	}
	from, err := windows.UTF16PtrFromString(fp + `\` + name)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(tp + `\` + name)
	if err != nil {
		return err
	}
	return windows.MoveFileEx(from, to, 0)
}

// finalPath is the path Windows resolves the open handle f to.
func finalPath(f *os.File) (string, error) {
	buf := make([]uint16, windows.MAX_PATH)
	for {
		n, err := windows.GetFinalPathNameByHandle(windows.Handle(f.Fd()), &buf[0], uint32(len(buf)), 0) //nolint:gosec // len(buf) is MAX_PATH or a length Windows returned
		if err != nil {
			return "", err
		}
		if int(n) < len(buf) {
			return windows.UTF16ToString(buf[:n]), nil
		}
		buf = make([]uint16, n+1)
	}
}

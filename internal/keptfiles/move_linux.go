//go:build linux

package keptfiles

import (
	"os"

	"golang.org/x/sys/unix"
)

// renameAt moves name from the directory fromDir to the same name in toDir,
// refusing to replace an existing entry (RENAME_NOREPLACE). Both directories
// are open handles, so no path is looked up again: a parent swapped for a
// link after it was opened can't redirect the move, and the entry itself is
// moved, not what it may link to.
func renameAt(fromDir, toDir *os.File, name string) error {
	return unix.Renameat2(int(fromDir.Fd()), name, int(toDir.Fd()), name, unix.RENAME_NOREPLACE)
}

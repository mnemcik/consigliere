//go:build windows

package nofollow

import "os"

// openNoBlock opens path for reading. Windows has no FIFOs in the file
// system, so a plain open can't block on one. The caller's Lstat check
// (isRegular) refuses a symbolic link and a junction before the open, and its
// check of the opened file refuses anything but the regular file it saw.
func openNoBlock(path string) (*os.File, error) {
	return os.Open(path) //nolint:gosec // the caller checked the entry (Lstat) and checks the opened file
}

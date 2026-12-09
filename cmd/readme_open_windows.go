//go:build windows

package cmd

import "os"

// openNoFollowNoBlock opens path for reading. Windows has no FIFOs in the file
// system, so a plain open can't block on one; the caller's Lstat refuses a
// link and its check of the opened file refuses anything but a regular file.
func openNoFollowNoBlock(path string) (*os.File, error) {
	return os.Open(path) //nolint:gosec // the caller checked the entry (Lstat) and checks the opened file
}

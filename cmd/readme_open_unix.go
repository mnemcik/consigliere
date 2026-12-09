//go:build !windows

package cmd

import (
	"os"
	"syscall"
)

// openNoFollowNoBlock opens path for reading without following it when it is
// a link and without blocking when it is a FIFO, so the caller can check the
// opened file's type before reading.
func openNoFollowNoBlock(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0) //nolint:gosec // the caller checked the entry (Lstat) and checks the opened file
}

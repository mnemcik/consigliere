//go:build !windows

package nofollow

import (
	"os"
	"syscall"
)

// openNoBlock opens path for reading without following it when it is a link
// (the open fails), without blocking when it is a FIFO, and without a
// terminal device becoming the controlling terminal, so the caller can check
// the opened file's type before reading.
func openNoBlock(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW|syscall.O_NOCTTY, 0) //nolint:gosec // the caller checked the entry (Lstat) and checks the opened file
}

//go:build !windows

package session

import (
	"os"
	"syscall"
)

// openBadge opens a badge state file for reading without following it when
// it is a link (the open fails) and without blocking when it is a FIFO, so
// the caller can check the opened file's type before reading.
func openBadge(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0) //nolint:gosec // a badge in the session-context folder
}

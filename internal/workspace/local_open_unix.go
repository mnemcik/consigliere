//go:build !windows

package workspace

import (
	"os"
	"syscall"
)

// openNoBlock opens path for reading without blocking when it is a FIFO, and
// without following it when it is a link, so the caller can check the opened
// file's type before reading.
func openNoBlock(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0) //nolint:gosec // fixed name in the workspace's main checkout
}

// openFollowNoBlock is openNoBlock for a path that may be a link. A terminal that
// it leads to doesn't become cg's own.
func openFollowNoBlock(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0) //nolint:gosec // the workspace's own settings
}

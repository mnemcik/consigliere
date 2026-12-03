//go:build !windows

package workspace

import (
	"os"
	"syscall"
)

// openNoBlock opens path for reading without blocking when it is a FIFO, so
// the caller can check the opened file's type before reading.
func openNoBlock(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0) //nolint:gosec // fixed name in the workspace's main checkout
}

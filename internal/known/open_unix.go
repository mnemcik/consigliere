//go:build !windows

package known

import (
	"os"
	"syscall"
)

// openFollowNoBlock opens path for reading, following a link, without waiting when
// it is a FIFO: the caller checks the open file.
func openFollowNoBlock(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOCTTY, 0) //nolint:gosec // an entry of cg's own, or a git pointer file that is only compared
}

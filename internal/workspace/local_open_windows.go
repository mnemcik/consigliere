//go:build windows

package workspace

import "os"

// openNoBlock opens path for reading. Windows has no FIFOs in the file system,
// so a plain open can't block on one.
func openNoBlock(path string) (*os.File, error) {
	return os.Open(path) //nolint:gosec // fixed name in the workspace's main checkout
}

// openFollowNoBlock is openNoBlock for a path that may be a link.
func openFollowNoBlock(path string) (*os.File, error) { return openNoBlock(path) }

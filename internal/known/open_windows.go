package known

import "os"

// openFollowNoBlock opens path for reading, following a link. Windows has no FIFOs
// in the file system, so a plain open can't wait for one.
func openFollowNoBlock(path string) (*os.File, error) {
	return os.Open(path) //nolint:gosec // an entry of cg's own, or a git pointer file that is only compared
}

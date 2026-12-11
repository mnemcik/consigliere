//go:build !windows

package nofollow

import "io/fs"

// isRegular reports whether m is a regular file's mode.
func isRegular(m fs.FileMode) bool {
	return m.IsRegular()
}

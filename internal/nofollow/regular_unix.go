//go:build !windows

package nofollow

import "io/fs"

// isRegular reports whether fi describes a regular file.
func isRegular(fi fs.FileInfo) bool {
	return fi.Mode().IsRegular()
}

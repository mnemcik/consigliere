//go:build windows

package nofollow

import "io/fs"

// isRegular reports whether m is a regular file's mode. On Windows a file
// that is a reparse point other than a link, such as a cloud file that a
// sync client keeps on demand, has ModeIrregular and nothing else; its data
// reads like any file's, so it counts as regular. A link has ModeSymlink and a
// folder ModeDir, so neither counts.
func isRegular(m fs.FileMode) bool {
	return m.Type()&^fs.ModeIrregular == 0
}

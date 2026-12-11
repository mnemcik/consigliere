//go:build windows

package nofollow

import (
	"io/fs"
	"syscall"
)

// isRegular reports whether fi describes a regular file.
//
// On Windows a file that is a reparse point other than a link, such as a
// cloud file a sync client keeps on demand, has ModeIrregular and no other
// type bit; its data reads like any file's, so it counts as regular. A
// symbolic link has ModeSymlink and a folder ModeDir, so neither counts. A
// junction (or another name-surrogate reparse point at a folder) has
// ModeIrregular alone too, so its directory attribute is what refuses it,
// before the open could follow it. A name-surrogate reparse point at a file
// that Windows itself can't follow (a WSL symbolic link) fails to open.
func isRegular(fi fs.FileInfo) bool {
	return modeIsRegular(fi.Mode(), attributes(fi))
}

// attributes returns fi's Windows file attributes, or 0 when fi doesn't carry
// them.
func attributes(fi fs.FileInfo) uint32 {
	if d, ok := fi.Sys().(*syscall.Win32FileAttributeData); ok {
		return d.FileAttributes
	}
	return 0
}

// modeIsRegular reports whether an entry of mode m and attributes attrs is a
// regular file: a plain file, or a file that is a reparse point other than a
// link, but never a folder.
func modeIsRegular(m fs.FileMode, attrs uint32) bool {
	if m.Type()&^fs.ModeIrregular != 0 {
		return false
	}
	return attrs&syscall.FILE_ATTRIBUTE_DIRECTORY == 0
}

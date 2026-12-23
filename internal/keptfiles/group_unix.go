//go:build linux || darwin

package keptfiles

import (
	"io/fs"
	"syscall"
)

// sameGroup reports whether the two entries belong to the same group.
func sameGroup(a, b fs.FileInfo) bool {
	x, okX := a.Sys().(*syscall.Stat_t)
	y, okY := b.Sys().(*syscall.Stat_t)
	return okX && okY && x.Gid == y.Gid
}

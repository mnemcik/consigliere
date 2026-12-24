//go:build linux || darwin

package keptfiles

import (
	"io/fs"
	"os"
	"syscall"
)

// sameGroup reports whether the two entries belong to the same group.
func sameGroup(a, b fs.FileInfo) bool {
	x, okX := a.Sys().(*syscall.Stat_t)
	y, okY := b.Sys().(*syscall.Stat_t)
	return okX && okY && x.Gid == y.Gid
}

// ownerMayHave reports whether the owner of the folder to is the one of from, or
// the user who runs this.
func ownerMayHave(from, to *os.File) (bool, error) {
	a, err := from.Stat()
	if err != nil {
		return false, err
	}
	b, err := to.Stat()
	if err != nil {
		return false, err
	}
	x, okX := a.Sys().(*syscall.Stat_t)
	y, okY := b.Sys().(*syscall.Stat_t)
	return okX && okY && (x.Uid == y.Uid || int(y.Uid) == os.Geteuid()), nil
}

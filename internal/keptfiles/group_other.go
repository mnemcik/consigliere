//go:build !linux && !darwin

package keptfiles

import "io/fs"

// sameGroup can't tell here. Windows has no groups in a file's mode.
func sameGroup(_, _ fs.FileInfo) bool { return true }

// ownerMayHave can't tell here. On Windows the access rules are compared.
func ownerMayHave(_, _ fs.FileInfo) bool { return true }

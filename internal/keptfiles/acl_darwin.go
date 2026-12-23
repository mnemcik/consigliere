//go:build darwin

package keptfiles

import (
	"errors"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

// hasAccessList reports whether the folder has an access list. x/sys has no
// function for it.
func hasAccessList(dir *os.File) (bool, error) {
	want := struct { // struct attrlist
		count, _                           uint16
		common, volume, folder, file, fork uint32
	}{count: unix.ATTR_BIT_MAP_COUNT, common: unix.ATTR_CMN_EXTENDED_SECURITY}
	var got struct {
		size   uint32
		offset int32 // struct attrreference
		length uint32
		_      [4096]byte
	}
	_, _, errno := unix.Syscall6(unix.SYS_FGETATTRLIST, dir.Fd(), uintptr(unsafe.Pointer(&want)), //nolint:gosec,staticcheck // the call's own structs; there is no wrapper
		uintptr(unsafe.Pointer(&got)), unsafe.Sizeof(got), 0, 0) //nolint:gosec // as above
	switch {
	case errno == 0:
		return got.length > 0, nil
	case errors.Is(errno, unix.ENOTSUP):
		return false, nil
	}
	return false, errno
}

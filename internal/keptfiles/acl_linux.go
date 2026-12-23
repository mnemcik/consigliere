//go:build linux

package keptfiles

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// hasAccessList reports whether the folder has an access list, or one that new
// entries in it get.
func hasAccessList(dir *os.File) (bool, error) {
	for _, attr := range []string{"system.posix_acl_access", "system.posix_acl_default"} {
		_, err := unix.Fgetxattr(int(dir.Fd()), attr, nil)
		switch {
		case err == nil:
			return true, nil
		case !errors.Is(err, unix.ENODATA) && !errors.Is(err, unix.ENOTSUP):
			return false, err
		}
	}
	return false, nil
}

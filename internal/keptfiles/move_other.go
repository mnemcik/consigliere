//go:build !linux && !darwin && !windows

package keptfiles

import (
	"errors"
	"os"
)

// renameAt has no handle-relative, no-replace rename on this platform, so
// nothing is moved.
func renameAt(_, _ *os.File, _ string) error {
	return errors.ErrUnsupported
}

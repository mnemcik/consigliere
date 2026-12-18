//go:build !linux && !darwin && !windows

package keptfiles

import (
	"errors"
	"os"
)

// renameAt has no handle-relative, no-replace rename on this platform, so
// every path takes the copy through the roots.
func renameAt(_, _ *os.File, _ string) error {
	return errors.ErrUnsupported
}

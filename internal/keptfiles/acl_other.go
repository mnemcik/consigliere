//go:build !linux && !darwin && !windows

package keptfiles

import "os"

// hasAccessList can't tell here; renameAt moves nothing on these systems.
func hasAccessList(*os.File) (bool, error) { return false, nil }

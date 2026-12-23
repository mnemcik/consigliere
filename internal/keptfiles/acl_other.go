//go:build !linux && !darwin && !windows

package keptfiles

import "os"

// accessListsDiffer can't tell here; renameAt moves nothing on these systems.
func accessListsDiffer(_, _ *os.File) (bool, error) { return false, nil }

// ownerMayHave can't tell here either.
func ownerMayHave(_, _ *os.File) (bool, error) { return true, nil }

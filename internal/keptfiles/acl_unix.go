//go:build linux || darwin

package keptfiles

import "os"

// accessListsDiffer reports whether one of the folders has an access list. Two
// lists aren't compared: what they allow also depends on owner and group.
func accessListsDiffer(from, to *os.File) (bool, error) {
	has, err := hasAccessList(from)
	if err != nil || has {
		return has, err
	}
	return hasAccessList(to)
}

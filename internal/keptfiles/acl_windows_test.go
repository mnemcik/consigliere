//go:build windows

package keptfiles

import (
	"os/exec"
	"testing"
)

// addAccessList gives the folder a rule that its new entries get.
func addAccessList(t *testing.T, dir string) {
	t.Helper()
	if out, err := exec.CommandContext(t.Context(), "icacls", dir, "/grant", "*S-1-1-0:(OI)(CI)R").CombinedOutput(); err != nil { //nolint:gosec // the test's own folder
		t.Fatalf("%v: %s", err, out)
	}
}

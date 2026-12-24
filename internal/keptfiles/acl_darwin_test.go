//go:build darwin

package keptfiles

import (
	"os/exec"
	"testing"
)

// addAccessList gives the folder a rule that its new entries get.
func addAccessList(t *testing.T, dir string) {
	t.Helper()
	if out, err := exec.CommandContext(t.Context(), "/bin/chmod", "+a", "everyone allow read,file_inherit,directory_inherit", dir).CombinedOutput(); err != nil { //nolint:gosec // the test's own folder
		t.Fatalf("%v: %s", err, out)
	}
}

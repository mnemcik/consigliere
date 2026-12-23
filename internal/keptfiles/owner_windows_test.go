//go:build windows

package keptfiles

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestOwnerMayHave(t *testing.T) {
	base := t.TempDir()
	open := func(name string) *os.File {
		dir := filepath.Join(base, name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if name == "other" { // the Guests group
			if out, err := exec.CommandContext(t.Context(), "icacls", dir, "/setowner", "*S-1-5-32-546").CombinedOutput(); err != nil { //nolint:gosec // the test's own folder
				t.Skipf("the owner can't be changed: %v: %s", err, out)
			}
		}
		f, err := os.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = f.Close() })
		return f
	}
	from := open("from")
	if may, err := ownerMayHave(from, open("same")); err != nil || !may {
		t.Errorf("the same owner: %v, %v", may, err)
	}
	if may, err := ownerMayHave(from, open("other")); err != nil || may {
		t.Errorf("another owner: %v, %v", may, err)
	}
}

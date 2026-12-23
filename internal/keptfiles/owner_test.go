//go:build linux || darwin

package keptfiles

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// Only root can move files into a folder of another user's this way.
func TestMoveLeavesFilesWhereTheNewFolderIsAnothersOne(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("not root")
	}
	base := t.TempDir()
	for _, d := range []string{"from/sub", "to/sub"} {
		if err := os.MkdirAll(filepath.Join(base, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(base, "from", "sub", "f"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(filepath.Join(base, "to", "sub"), 12345, -1); err != nil {
		t.Skip(err)
	}
	from, err := os.OpenRoot(filepath.Join(base, "from"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = from.Close() }()
	to, err := os.OpenRoot(filepath.Join(base, "to"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = to.Close() }()
	if err := Move(from, to, "sub/f"); !errors.Is(err, errOwner) {
		t.Error(err)
	}
	if _, err := from.Lstat("sub/f"); err != nil {
		t.Error(err)
	}
}

package gitx

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// A git folder whose name ends in a space is that folder.
func TestOwnCommonDirKeepsTheName(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no such names on Windows")
	}
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ws, store := filepath.Join(base, "ws"), filepath.Join(base, "store ")
	if err := os.Mkdir(ws, 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(t.Context(), ws, "init", "--quiet", "--separate-git-dir", store); err != nil {
		t.Fatal(err)
	}
	if got, err := OwnCommonDir(t.Context(), ws); err != nil || got != store {
		t.Errorf("%q, %v; want %q", got, err, store)
	}
}

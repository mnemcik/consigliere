//go:build !windows

package notice

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// One that stays would be shown at every start.
func TestUndeletableRecordIsNotTaken(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can delete in any folder")
	}
	repo := newRepo(t)
	write(t, repo, git(t, repo, "rev-parse", "HEAD"), "one")
	common := filepath.Join(repo, ".git")
	if err := os.Chmod(common, 0o500); err != nil { //nolint:gosec // a folder that can't be written to
		t.Fatal(err)
	}
	r := Take(context.Background(), repo)
	if err := os.Chmod(common, 0o700); err != nil { //nolint:gosec // as it was
		t.Fatal(err)
	}
	if r != nil {
		t.Errorf("taken: %+v", r)
	}
	wantTaken(t, repo, "one")
}

package gitx

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// git's own message has the path, and a line break in it would start a line.
func TestEditTreeErrorHasNoPath(t *testing.T) {
	if !Available() {
		t.Skip("git not available")
	}
	ctx := context.Background()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "--quiet"}, {"config", "user.name", "T"}, {"config", "user.email", "t@example.com"},
		{"commit", "--quiet", "--no-gpg-sign", "--allow-empty", "-m", "x"}} {
		if _, err := Run(ctx, dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	head, err := Run(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	missing := strings.Repeat("1", len(head))
	_, err = EditTree(ctx, dir, filepath.Join(t.TempDir(), "index"), head, nil,
		[]TreeEntry{{Mode: "100644", ID: missing, Path: "a\nplanted"}})
	if err == nil || strings.Contains(err.Error(), "planted") || !strings.Contains(err.Error(), "git write-tree failed") {
		t.Errorf("%v", err)
	}
}

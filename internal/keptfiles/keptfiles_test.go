package keptfiles

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func write(t *testing.T, path string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x"), perm); err != nil {
		t.Fatal(err)
	}
}

// folder is the name an earlier cg gave the holding folder of a removal at now.
func folder(now time.Time, slug string) string {
	return now.UTC().Format(timeLayout) + "-r--" + slug
}

func gone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s still exists (err %v)", path, err)
	}
}

func TestRoot(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	if got, err := Root(); err != nil || got != filepath.Join(xdg, "consigliere", "kept-worktree-files") {
		t.Errorf("Root() = %q, %v under XDG_CONFIG_HOME", got, err)
	}

	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if got, err := Root(); err != nil || got != filepath.Join(home, ".config", "consigliere", "kept-worktree-files") {
		t.Errorf("Root() = %q, %v under HOME", got, err)
	}

	if runtime.GOOS == "windows" || runtime.GOOS == "plan9" {
		return // the home directory comes from other variables there
	}
	t.Setenv("HOME", "")
	if got, err := Root(); !errors.Is(err, ErrNoHome) {
		t.Errorf("Root() with no home = %q, %v; want ErrNoHome", got, err)
	}
}

// Prune deletes folders by their name's time, past 14 days only, and never
// touches entries whose name doesn't match.
func TestPrune(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	old := folder(now.Add(-Retention-time.Minute), "old")
	edge := folder(now.Add(-Retention), "edge")
	fresh := folder(now.Add(-time.Hour), "fresh")
	for _, d := range []string{old, edge, fresh, "notes", "2026-01-01-r--x"} {
		write(t, filepath.Join(root, d, "f"), 0o600)
	}
	// A file named like a folder, and old: not a directory, left alone.
	oldFile := folder(now.AddDate(0, 0, -30), "file")
	write(t, filepath.Join(root, oldFile), 0o600)

	// The files' own times are old; only the name counts.
	past := now.AddDate(-1, 0, 0)
	if err := os.Chtimes(filepath.Join(root, fresh, "f"), past, past); err != nil {
		t.Fatal(err)
	}

	if err := Prune(root, now); err != nil {
		t.Fatal(err)
	}
	gone(t, filepath.Join(root, old))
	for _, d := range []string{edge, fresh, "notes", "2026-01-01-r--x", oldFile} {
		if _, err := os.Lstat(filepath.Join(root, d)); err != nil {
			t.Errorf("%s was touched: %v", d, err)
		}
	}
	if err := Prune(filepath.Join(root, "missing"), now); err != nil {
		t.Errorf("Prune of a missing root: %v", err)
	}
}

// Read-only directories (a Go module cache, for one) in an expired folder go too.
func TestPruneReadOnlyDirectories(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("directory mode bits: not on Windows")
	}
	root := t.TempDir()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	dst := filepath.Join(root, folder(now.AddDate(0, 0, -15), "s"))
	write(t, filepath.Join(dst, "cache", "mod", "f"), 0o444)
	for _, d := range []string{"cache/mod", "cache"} {
		if err := os.Chmod(filepath.Join(dst, d), 0o555); err != nil { //nolint:gosec // a read-only directory is the case under test
			t.Fatal(err)
		}
	}
	if err := Prune(root, now); err != nil {
		t.Fatalf("Prune of a read-only tree: %v", err)
	}
	gone(t, dst)
}

// A directory with no permissions at all in an expired holding folder is
// still pruned.
func TestPruneUnreadableDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("directory mode bits: not on Windows")
	}
	root := t.TempDir()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	dir := filepath.Join(root, folder(now.AddDate(0, 0, -15), "s"))
	write(t, filepath.Join(dir, "locked", "f"), 0o600)
	if err := os.Chmod(filepath.Join(dir, "locked"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "locked"), 0o700) }) //nolint:gosec // restore for cleanup
	if err := Prune(root, now); err != nil {
		t.Fatalf("Prune: %v", err)
	}
	gone(t, dir)
}

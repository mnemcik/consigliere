//go:build !windows

package cmd

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A .git that is a FIFO is no repository, and checking it doesn't block.
func TestFindRepoMarkerSkipsFIFO(t *testing.T) {
	dir := evalOr(t.TempDir())
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
	if err := syscall.Mkfifo(filepath.Join(dir, ".git"), 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	done := make(chan string, 1)
	go func() { done <- findRepoMarker(dir) }()
	select {
	case got := <-done:
		if got != "" {
			t.Errorf("findRepoMarker = %q, want none", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("findRepoMarker blocked on a FIFO")
	}
}

// A .git cg can't read may be a repository: it counts as one (fail closed).
func TestFindRepoMarkerCountsUnreadableGit(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	dir := evalOr(t.TempDir())
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
	git := filepath.Join(dir, ".git")
	if err := os.Mkdir(git, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(git, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(git, 0o700) }) //nolint:gosec // a folder in the test temp dir

	if got := findRepoMarker(dir); got != git {
		t.Errorf("findRepoMarker = %q, want %q", got, git)
	}
}

// A .gitignore that is a FIFO is left alone, and checking it doesn't block.
func TestEnsureGitignoreEntrySkipsFIFO(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, ".gitignore"), 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := ensureGitignoreEntry(dir, "x.json", "# c", true)
		done <- err
	}()
	select {
	case err := <-done:
		if !gitignoreLeftAlone(err) {
			t.Errorf("err = %v, want the .gitignore left alone", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ensureGitignoreEntry blocked on a FIFO")
	}
}

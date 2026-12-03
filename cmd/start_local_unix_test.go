//go:build !windows

package cmd

import (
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

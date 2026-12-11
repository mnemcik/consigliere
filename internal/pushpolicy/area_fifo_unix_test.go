//go:build !windows

package pushpolicy

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestAreaReadsFIFO: a FIFO at an area file blocks neither Lookup nor
// anyPRDeclared, and the regular area files beside it still count.
func TestAreaReadsFIFO(t *testing.T) {
	areas := filepath.Join(t.TempDir(), "areas")
	writeArea(t, areas, "b.md", "| org/repo | pr |\n")
	if err := syscall.Mkfifo(filepath.Join(areas, "a.md"), 0o600); err != nil {
		t.Skipf("can't create a FIFO here: %v", err)
	}
	type result struct {
		policy string
		anyPR  bool
	}
	done := make(chan result, 1)
	go func() { done <- result{Lookup(areas, "org/repo"), anyPRDeclared(areas)} }()
	select {
	case got := <-done:
		if got.policy != PR || !got.anyPR {
			t.Errorf("Lookup = %q, anyPRDeclared = %v; want %q, true", got.policy, got.anyPR, PR)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("area reads blocked on a FIFO area file")
	}
}

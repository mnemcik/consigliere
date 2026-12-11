//go:build !windows

package pushpolicy

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestAreaReadsFIFO: a FIFO at an area file blocks neither Lookup nor
// anyPRDeclared. A "pr" in the regular area file beside it still counts,
// and a "direct" there doesn't let Lookup return "direct" (fail closed).
func TestAreaReadsFIFO(t *testing.T) {
	areas := filepath.Join(t.TempDir(), "areas")
	writeArea(t, areas, "b.md", "| org/repo | pr |\n| org/other | direct |\n")
	if err := syscall.Mkfifo(filepath.Join(areas, "a.md"), 0o600); err != nil {
		t.Skipf("can't create a FIFO here: %v", err)
	}
	type result struct {
		policy string
		other  string
		anyPR  bool
	}
	done := make(chan result, 1)
	go func() { done <- result{Lookup(areas, "org/repo"), Lookup(areas, "org/other"), anyPRDeclared(areas)} }()
	select {
	case got := <-done:
		if got.policy != PR || got.other != Unknown || !got.anyPR {
			t.Errorf("Lookup = %q and %q, anyPRDeclared = %v; want %q, %q, true", got.policy, got.other, got.anyPR, PR, Unknown)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("area reads blocked on a FIFO area file")
	}
}

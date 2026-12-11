//go:build !windows

package session

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestResolveColorFIFOAreaFile: a FIFO at an area file neither blocks the
// status line's colour lookup nor counts.
func TestResolveColorFIFOAreaFile(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "areas"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(root, "areas", "a.md"), 0o600); err != nil {
		t.Skipf("can't create a FIFO here: %v", err)
	}
	done := make(chan int, 1)
	go func() { done <- resolveColor(root, &Context{Area: "a"}) }()
	select {
	case got := <-done:
		if want := colorFromSlug("a"); got != want {
			t.Errorf("resolveColor = %d, want hash colour %d", got, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("resolveColor blocked on a FIFO area file")
	}
}

//go:build !windows

package nofollow

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestOpenFIFONeitherBlocksNorReads: a FIFO at the path is refused without
// blocking the open.
func TestOpenFIFONeitherBlocksNorReads(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(root, "projects", "TODO.md"), 0o600); err != nil {
		t.Skipf("can't create a FIFO here: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		f, err := OpenUnder(root, "projects/TODO.md")
		if f != nil {
			_ = f.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ErrNotRegular) {
			t.Errorf("err = %v, want ErrNotRegular", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("OpenUnder blocked on a FIFO")
	}
}

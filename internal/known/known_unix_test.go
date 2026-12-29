//go:build !windows

package known

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A FIFO in the place of an entry, or behind a .git that is a link, isn't waited
// for: every hook looks here, and one that waits decides nothing. Without a writer
// the open could wait; with one, reading could.
func TestSpecialFilesAreNotWaitedFor(t *testing.T) {
	home := configHome(t)
	dir, planted := t.TempDir(), t.TempDir()
	record(t, dir)
	fifo := filepath.Join(home, "consigliere", "known-workspaces", "0.json") // read before the entry
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("can't make a FIFO here: %v", err)
	}
	if err := os.Symlink(fifo, filepath.Join(planted, ".git")); err != nil {
		t.Fatal(err)
	}
	check := func(when string) {
		t.Helper()
		for name, look := range map[string]func() bool{
			"an entry":              func() bool { return Is(dir) },
			"a .git that is a link": func() bool { c := LookAt(planted); return c.Linked() && c.CommonDir() == "" },
		} {
			done := make(chan bool, 1)
			go func() { done <- look() }()
			select {
			case ok := <-done:
				if !ok {
					t.Errorf("%s, %s: wrong answer", name, when)
				}
			case <-time.After(10 * time.Second):
				t.Errorf("%s, %s: waits for the FIFO", name, when)
			}
		}
	}
	check("without a writer")
	w, err := os.OpenFile(fifo, os.O_RDWR, 0) //nolint:gosec // a test fixture
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	check("with a writer")
}

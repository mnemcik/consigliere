//go:build !windows

package cmd

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestProjectsSummaryFIFOReadme: a FIFO at a project's README neither blocks
// cg status nor counts as a standing README.
func TestProjectsSummaryFIFOReadme(t *testing.T) {
	dir := t.TempDir()
	writeStatusFile(t, dir, "TODO.md", `| # | Project | Status | Areas | Folder |
|---|---------|--------|-------|--------|
| 1 | Pipe | In Progress | a | [pipe](pipe/) |
`)
	writeStatusFile(t, dir, "pipe/.keep", "")
	if err := syscall.Mkfifo(filepath.Join(dir, "pipe", "README.md"), 0o600); err != nil {
		t.Skipf("can't create a FIFO here: %v", err)
	}

	done := make(chan string, 1)
	go func() { done <- projectsSummary(atPath(filepath.Join(dir, "TODO.md"))) }()
	select {
	case got := <-done:
		if want := "Projects: 1 total, 1 active"; got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("projectsSummary blocked on a FIFO README")
	}
}

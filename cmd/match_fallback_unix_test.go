//go:build !windows

package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestRunMatchAmbiguousFIFOReadme: a FIFO at a candidate's README neither
// blocks cg match nor prints README lines.
func TestRunMatchAmbiguousFIFOReadme(t *testing.T) {
	dir := t.TempDir()
	writeStatusFile(t, dir, ".cg.json", `{"type": "consigliere"}`)
	writeStatusFile(t, dir, indexProjectsPath, fallbackIndex)
	if err := os.MkdirAll(filepath.Join(dir, "projects", "oauth-strategy"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "projects", "oauth-strategy", "README.md"), 0o600); err != nil {
		t.Skipf("can't create a FIFO here: %v", err)
	}
	done := make(chan []string, 1)
	go func() { done <- readmeHead(dir, "oauth-strategy", readmeHeadLines) }()
	select {
	case got := <-done:
		if len(got) != 0 {
			t.Errorf("readmeHead = %q, want none", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("readmeHead blocked on a FIFO")
	}
	if out := runMatchIn(t, dir, "oauth"); strings.Contains(out, "README:") {
		t.Errorf("a FIFO README printed lines:\n%s", out)
	}
}

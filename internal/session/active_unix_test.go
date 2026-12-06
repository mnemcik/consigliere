//go:build !windows

package session

import (
	"syscall"
	"testing"
	"time"
)

// A FIFO named like a badge is skipped without blocking on it.
func TestActiveProjectsSkipsFIFOBadge(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	writeCtx(t, root, "real", `{"area":"a","project":"p-real","dirty":false}`)
	if err := syscall.Mkfifo(ContextFile(root, "fifo"), 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}

	type result struct {
		got []ActiveSession
		err error
	}
	done := make(chan result, 1)
	go func() {
		got, err := ActiveProjects(root, ActiveOptions{Now: now, ActiveWindow: 4 * time.Hour, DirtyWindow: 48 * time.Hour, All: true})
		done <- result{got, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatal(r.err)
		}
		if len(r.got) != 1 || r.got[0].SessionID != "real" {
			t.Fatalf("got %+v, want only the regular badge", r.got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("ActiveProjects blocked on a FIFO named like a badge")
	}
}

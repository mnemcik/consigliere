//go:build !windows

package session

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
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
	var unread []string // read once done has a result
	go func() {
		got, _, err := ActiveProjects(root, ActiveOptions{
			Now: now, ActiveWindow: 4 * time.Hour, DirtyWindow: 48 * time.Hour, All: true,
			Unreadable: func(id string, _ error) { unread = append(unread, id) },
		})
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
		if len(unread) != 1 || unread[0] != "fifo" {
			t.Errorf("reported as unreadable: %q, want the FIFO", unread)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("ActiveProjects blocked on a FIFO named like a badge")
	}
}

// ReadContext, RepoWorktreeHolders and a claim treat a FIFO named like a
// badge as no badge, without blocking on it.
func TestBadgeReadersSkipFIFO(t *testing.T) {
	root := t.TempDir()
	writeCtx(t, root, "real", `{"project":"p"}`)
	if err := syscall.Mkfifo(ContextFile(root, "fifo"), 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		if c, err := ReadContext(root, "fifo"); c != nil || err != nil {
			done <- fmt.Errorf("ReadContext = (%+v, %w), want (nil, nil)", c, err)
			return
		}
		if _, err := RepoWorktreeHolders(root, "/r", ActiveOptions{Now: time.Now(), ActiveWindow: time.Hour, DirtyWindow: time.Hour}); err != nil {
			done <- err
			return
		}
		if err := WriteContext(root, "fifo", Claim{Area: "a", Project: "q"}); err != nil {
			done <- err
			return
		}
		c, err := ReadContext(root, "fifo")
		if err != nil || c == nil || c.Project != "q" {
			done <- fmt.Errorf("after claim: ReadContext = (%+v, %w), want project q", c, err)
			return
		}
		done <- nil
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a badge reader blocked on a FIFO named like a badge")
	}
}

// A socket named like a badge is no badge for ReadContext, and a claim
// replaces it.
func TestReadContextSkipsSocket(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "cgs") // short: socket paths are limited to about 100 bytes
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })
	if err := os.MkdirAll(ContextDir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "unix", ContextFile(root, "sock"))
	if err != nil {
		t.Skipf("unix socket: %v", err)
	}
	defer func() { _ = l.Close() }()
	if c, err := ReadContext(root, "sock"); c != nil || err != nil {
		t.Fatalf("ReadContext = (%+v, %v), want (nil, nil)", c, err)
	}
	if err := WriteContext(root, "sock", Claim{Area: "a", Project: "p"}); err != nil {
		t.Fatal(err)
	}
	if c, err := ReadContext(root, "sock"); err != nil || c == nil || c.Project != "p" {
		t.Fatalf("after claim: ReadContext = (%+v, %v), want project p", c, err)
	}
}

// Pruning removes an old lock entry that is a dangling link without opening
// it, so nothing is created at the link's target.
func TestPruneRemovesLinkLockWithoutOpening(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(ContextDir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "made-by-prune")
	if err := os.Symlink(target, lockFile(root, "gone")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	old := time.Now().Add(-30 * 24 * time.Hour)
	tv := unix.NsecToTimeval(old.UnixNano())
	if err := unix.Lutimes(lockFile(root, "gone"), []unix.Timeval{tv, tv}); err != nil {
		t.Skipf("setting a link's own time: %v", err)
	}

	pruneStaleContexts(root, 7)

	if _, err := os.Lstat(target); err == nil {
		t.Error("pruning created a file at the lock link's target")
	}
	if _, err := os.Lstat(lockFile(root, "gone")); err == nil {
		t.Error("old lock link kept after pruning, want removed")
	}
}

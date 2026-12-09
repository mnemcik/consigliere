//go:build unix

package session

import (
	"errors"
	"os"
	"syscall"
	"testing"
	"time"
)

// A writer that opened the lock file before pruning deleted it must not lock
// the deleted file, or it and a writer on the new file would both hold a lock.
func TestLockOpenedRejectsReplacedFile(t *testing.T) {
	root := t.TempDir()
	writeCtx(t, root, "s1", `{"area":"a","project":"p","dirty":false}`)
	path := lockFile(root, "s1")
	stale, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil { // pruned
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o600); err != nil { // another writer's new file
		t.Fatal(err)
	}

	f, busy, err := lockOpened(stale, path)
	if f != nil || !busy || err != nil {
		if f != nil {
			unlockFile(f)
		}
		t.Fatalf("lockOpened on a replaced file = (%v, %v, %v), want busy so the caller retries", f, busy, err)
	}
	fresh, busy, err := tryLockFile(path, true)
	if fresh == nil || busy || err != nil {
		t.Fatalf("the retry should lock the new file: (%v, %v, %v)", fresh, busy, err)
	}
	unlockFile(fresh)
}

func TestPruneSkipsHeldLock(t *testing.T) {
	root := t.TempDir()
	writeCtx(t, root, "other", `{"area":"a","project":"p","dirty":false}`) // creates the directory
	path := lockFile(root, "gone")
	held, _, err := tryLockFile(path, true)
	if err != nil || held == nil {
		t.Fatalf("taking the lock: %v", err)
	}
	defer unlockFile(held)
	touch(t, path, time.Now().Add(-30*24*time.Hour))

	pruneStaleContexts(root, 7)

	if _, err := os.Stat(path); err != nil {
		t.Error("pruning must not delete a lock file that a writer holds")
	}
}

// A FIFO at the lock path is refused without blocking.
func TestTryLockFileRefusesFIFO(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(ContextDir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(lockFile(root, "s1"), 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		f, _, err := tryLockFile(lockFile(root, "s1"), true)
		if f != nil {
			unlockFile(f)
		}
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, errNotLockFile) {
			t.Errorf("tryLockFile on a FIFO = %v, want errNotLockFile", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("tryLockFile blocked on a FIFO")
	}
}

// A FIFO at the repo-gate state file is neither waited on nor appended to.
func TestRepoGateStateFileFIFO(t *testing.T) {
	root := t.TempDir()
	if err := ensureContextDir(root); err != nil {
		t.Fatal(err)
	}
	path := RepoGateFile(root, "s1")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	done := make(chan error, 2)
	go func() {
		told, err := readTold(path)
		if err == nil && told != nil {
			err = errors.New("a FIFO recorded something")
		}
		done <- err
	}()
	go func() {
		if err := appendTold(path, "/r"); err == nil {
			done <- errors.New("appendTold wrote to a FIFO")
			return
		}
		done <- nil
	}()
	for i := 0; i < 2; i++ {
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the repo-gate state file's FIFO blocked")
		}
	}
}

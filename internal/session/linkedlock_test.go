package session

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// symlinkOrSkip makes link point at target, or skips the test where links
// can't be made (Windows without the privilege).
func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink: %v", err)
	}
}

// A link planted at a session's lock path is never followed: no file is
// created at its target, an existing target keeps its times, and the change
// still goes through (unlocked, as when the lock fails open).
func TestBadgeLockDoesNotFollowLink(t *testing.T) {
	root := t.TempDir()
	writeCtx(t, root, "s1", `{"area":"a","project":"p","dirty":false}`)
	dir := t.TempDir()
	missing := filepath.Join(dir, "made-by-lock")
	symlinkOrSkip(t, missing, lockFile(root, "s1"))

	if err := MarkDirty(root, "s1"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(missing); err == nil {
		t.Error("taking the lock created a file at the lock link's target")
	}
	if c, _ := ReadContext(root, "s1"); c == nil || !c.Dirty {
		t.Errorf("the change must still go through: %+v", c)
	}

	existing := filepath.Join(dir, "existing")
	if err := os.WriteFile(existing, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	touch(t, existing, old)
	if err := os.Remove(lockFile(root, "s1")); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, existing, lockFile(root, "s1"))
	if f, _, err := tryLockFile(lockFile(root, "s1"), true); f != nil || !errors.Is(err, errNotLockFile) {
		if f != nil {
			unlockFile(f)
		}
		t.Errorf("tryLockFile on a link = (%v, %v), want errNotLockFile", f, err)
	}
	if err := MarkDirty(root, "s1"); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(existing); err != nil || !fi.ModTime().Equal(old) {
		t.Errorf("the lock link's target was touched: %v, %v", fi.ModTime(), err)
	}
}

// A directory at the lock path is refused, not locked.
func TestTryLockFileRefusesDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(lockFile(root, "s1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if f, _, err := tryLockFile(lockFile(root, "s1"), true); f != nil || err == nil {
		if f != nil {
			unlockFile(f)
		}
		t.Errorf("tryLockFile on a directory = (%v, %v), want an error", f, err)
	}
}

// Pruning opens a lock file without creating one: a lock file that is gone
// by the time it is opened stays gone.
func TestTryLockFileWithoutCreate(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(ContextDir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	if f, _, err := tryLockFile(lockFile(root, "s1"), false); f != nil || !errors.Is(err, fs.ErrNotExist) {
		if f != nil {
			unlockFile(f)
		}
		t.Errorf("tryLockFile without create = (%v, %v), want ErrNotExist", f, err)
	}
	if _, err := os.Lstat(lockFile(root, "s1")); err == nil {
		t.Error("tryLockFile without create made a lock file")
	}
}

// Taking the lock refreshes the lock file's time through the open file.
func TestBadgeLockRefreshesTime(t *testing.T) {
	root := t.TempDir()
	writeCtx(t, root, "s1", `{"area":"a","project":"p","dirty":false}`)
	path := lockFile(root, "s1")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	touch(t, path, time.Now().Add(-30*24*time.Hour))
	if err := MarkDirty(root, "s1"); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(path); err != nil || time.Since(fi.ModTime()) > time.Hour {
		t.Errorf("lock file time not refreshed: %v, %v", fi.ModTime(), err)
	}
}

// linkContextDirs makes the folder named by which (".claude" or the
// session-context folder) under a fresh root a link to a folder elsewhere,
// and returns the root and the session-context folder as seen through the
// link.
func linkContextDirs(t *testing.T, which string) (root, through string) {
	t.Helper()
	root = t.TempDir()
	elsewhere := t.TempDir()
	switch which {
	case ".claude":
		if err := os.MkdirAll(filepath.Join(elsewhere, filepath.Base(ContextDirName)), 0o755); err != nil {
			t.Fatal(err)
		}
		symlinkOrSkip(t, elsewhere, filepath.Dir(ContextDir(root)))
	default:
		if err := os.MkdirAll(filepath.Dir(ContextDir(root)), 0o755); err != nil {
			t.Fatal(err)
		}
		symlinkOrSkip(t, elsewhere, ContextDir(root))
	}
	return root, ContextDir(root)
}

// A linked .claude or session-context folder is never read, written or
// pruned through.
func TestLinkedContextDirIsNotUsed(t *testing.T) {
	for _, which := range []string{".claude", "session-context"} {
		t.Run(which, func(t *testing.T) {
			root, through := linkContextDirs(t, which)
			badge := filepath.Join(through, "s1.json")
			if err := os.WriteFile(badge, []byte(`{"area":"a","project":"p","dirty":false}`), 0o600); err != nil {
				t.Fatal(err)
			}
			old := time.Now().Add(-30 * 24 * time.Hour)
			touch(t, badge, old)
			oldLock := filepath.Join(through, "gone.lock")
			if err := os.WriteFile(oldLock, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			touch(t, oldLock, old)

			if c, err := ReadContext(root, "s1"); c != nil || err != nil {
				t.Errorf("ReadContext through a linked folder = (%+v, %v), want no badge", c, err)
			}
			if got, _, err := ActiveProjects(root, ActiveOptions{All: true}); err != nil || len(got) != 0 {
				t.Errorf("ActiveProjects through a linked folder = (%+v, %v), want none", got, err)
			}
			if err := WriteContext(root, "s2", Claim{Area: "a", Project: "p"}); !errors.Is(err, errNotContextDir) {
				t.Errorf("WriteContext through a linked folder = %v, want errNotContextDir", err)
			}
			if err := MarkDirty(root, "s1"); err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("MarkDirty through a linked folder: %v", err)
			}
			if err := Release(root, "s1"); err != nil {
				t.Errorf("Release through a linked folder: %v", err)
			}
			pruneStaleContexts(root, 7)

			entries, err := os.ReadDir(through)
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, e := range entries {
				names = append(names, e.Name())
			}
			if len(names) != 2 || names[0] != "gone.lock" || names[1] != "s1.json" {
				t.Errorf("entries behind the linked folder = %v, want only gone.lock and s1.json, untouched", names)
			}
			if data, _ := os.ReadFile(badge); string(data) != `{"area":"a","project":"p","dirty":false}` {
				t.Errorf("badge behind the linked folder changed: %s", data)
			}
		})
	}
}

// A file at .claude makes the session-context folder unusable, not created
// somewhere else.
func TestEnsureContextDirRefusesFile(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".claude"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ensureContextDir(root); !errors.Is(err, errNotContextDir) {
		t.Errorf("ensureContextDir with a file at .claude = %v, want errNotContextDir", err)
	}
}

// A fresh root gets both folders as real directories.
func TestEnsureContextDirCreates(t *testing.T) {
	root := filepath.Join(t.TempDir(), "ws")
	if err := ensureContextDir(root); err != nil {
		t.Fatal(err)
	}
	if err := checkContextDir(ContextDir(root)); err != nil {
		t.Errorf("checkContextDir after ensureContextDir: %v", err)
	}
}

// A writer's error for a linked folder says what is wrong, and still reads as
// "no badge" to the readers.
func TestNotContextDirError(t *testing.T) {
	err := checkRealDir(filepath.Join(t.TempDir(), "missing"))
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing dir: %v", err)
	}
	f := filepath.Join(t.TempDir(), "file")
	if werr := os.WriteFile(f, nil, 0o600); werr != nil {
		t.Fatal(werr)
	}
	err = checkRealDir(f)
	if !errors.Is(err, errNotContextDir) || !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("checkRealDir(file) = %v, want errNotContextDir and ErrNotExist", err)
	}
	if got := err.Error(); got != "open "+f+": is a link or not a directory; cg keeps no session state there" {
		t.Errorf("message = %q", got)
	}
}

// A lock file with another hard link is refused, and the other name's times
// aren't touched.
func TestBadgeLockRefusesHardLink(t *testing.T) {
	root := t.TempDir()
	writeCtx(t, root, "s1", `{"area":"a","project":"p","dirty":false}`)
	other := filepath.Join(ContextDir(root), "other-name")
	if err := os.WriteFile(other, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	touch(t, other, old)
	if err := os.Link(other, lockFile(root, "s1")); err != nil {
		t.Skipf("hard link: %v", err)
	}
	if f, _, err := tryLockFile(lockFile(root, "s1"), true); f != nil || !errors.Is(err, errNotLockFile) {
		if f != nil {
			unlockFile(f)
		}
		t.Errorf("tryLockFile on a hard link = (%v, %v), want errNotLockFile", f, err)
	}
	if err := MarkDirty(root, "s1"); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(other); err != nil || !fi.ModTime().Equal(old) {
		t.Errorf("the hard link's other name was touched: %v, %v", fi.ModTime(), err)
	}
}

// A link at the repo-gate state file is neither read nor appended to: it
// records nothing, and the append is refused without creating or changing
// the link's target.
func TestRepoGateStateFileLink(t *testing.T) {
	root := t.TempDir()
	if err := ensureContextDir(root); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	existing := filepath.Join(dir, "existing")
	if err := os.WriteFile(existing, []byte("/some/repo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := RepoGateFile(root, "s1")
	symlinkOrSkip(t, existing, path)
	if told, err := readTold(path); err != nil || told != nil {
		t.Errorf("readTold through a link = (%v, %v), want nothing told", told, err)
	}
	if err := appendTold(path, "/other/repo"); !errors.Is(err, errNotBadgeFile) {
		t.Errorf("appendTold through a link = %v, want refused", err)
	}
	if data, _ := os.ReadFile(existing); string(data) != "/some/repo\n" {
		t.Errorf("the link's target changed: %q", data)
	}

	missing := filepath.Join(dir, "made-by-append")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, missing, path)
	if err := appendTold(path, "/other/repo"); err == nil {
		t.Error("appendTold through a dangling link succeeded")
	}
	if _, err := os.Lstat(missing); err == nil {
		t.Error("appendTold created a file at the link's target")
	}
}

// The repo-gate state file is still read and appended to normally.
func TestRepoGateStateFileRoundTrip(t *testing.T) {
	root := t.TempDir()
	if err := ensureContextDir(root); err != nil {
		t.Fatal(err)
	}
	path := RepoGateFile(root, "s1")
	for _, r := range []string{"/a", "/b"} {
		if err := appendTold(path, r); err != nil {
			t.Fatal(err)
		}
	}
	if told, err := readTold(path); err != nil || len(told) != 2 || told[0] != "/a" || told[1] != "/b" {
		t.Errorf("readTold = (%v, %v), want [/a /b]", told, err)
	}
}

// A repo-gate state file with another hard link isn't appended to, so the
// other name's content never changes.
func TestRepoGateStateFileHardLink(t *testing.T) {
	root := t.TempDir()
	if err := ensureContextDir(root); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(ContextDir(root), "other-name")
	if err := os.WriteFile(other, []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(other, RepoGateFile(root, "s1")); err != nil {
		t.Skipf("hard link: %v", err)
	}
	if err := appendTold(RepoGateFile(root, "s1"), "/r"); !errors.Is(err, errNotBadgeFile) {
		t.Errorf("appendTold on a hard link = %v, want refused", err)
	}
	if data, _ := os.ReadFile(other); string(data) != "x\n" {
		t.Errorf("the hard link's other name changed: %q", data)
	}
}

// Pruning leaves an old, hard-linked lock in place (it can't remove the
// refused entry itself, only a name a writer might reuse) and never touches
// the other name.
func TestPruneKeepsHardLinkedLock(t *testing.T) {
	root := t.TempDir()
	if err := ensureContextDir(root); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "other-name")
	if err := os.WriteFile(other, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(other, lockFile(root, "gone")); err != nil {
		t.Skipf("hard link: %v", err)
	}
	touch(t, lockFile(root, "gone"), time.Now().Add(-30*24*time.Hour))

	pruneStaleContexts(root, 7)

	if _, err := os.Lstat(lockFile(root, "gone")); err != nil {
		t.Errorf("old hard-linked lock removed by pruning, want it left: %v", err)
	}
	if data, err := os.ReadFile(other); err != nil || string(data) != "x" {
		t.Errorf("the other name changed: %q, %v", data, err)
	}
}

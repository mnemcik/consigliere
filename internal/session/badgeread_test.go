package session

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// linkBadge makes the badge of session "linked" a link to a regular badge file outside the
// session-context folder, returning the target's path, or skips the test when
// links can't be created (Windows without the symlink privilege).
func linkBadge(t *testing.T, root, content string) string {
	t.Helper()
	target := filepath.Join(t.TempDir(), "elsewhere.json")
	if err := os.WriteFile(target, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(ContextDir(root), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, ContextFile(root, "linked")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	return target
}

// A badge that is a link, or a directory, is no badge for ReadContext.
func TestReadContextSkipsLinkAndDirectory(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(ContextFile(root, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if c, err := ReadContext(root, "dir"); c != nil || err != nil {
		t.Errorf("directory: got (%+v, %v), want (nil, nil)", c, err)
	}
	linkBadge(t, root, `{"area":"a","project":"p"}`)
	if c, err := ReadContext(root, "linked"); c != nil || err != nil {
		t.Errorf("link: got (%+v, %v), want (nil, nil)", c, err)
	}
}

// Claiming over a badge that is a link replaces the link with a regular file,
// carries none of the target's fields into it, and leaves the target alone.
func TestWriteContextReplacesLink(t *testing.T) {
	root := t.TempDir()
	const before = `{"area":"x","project":"y","extra":1}`
	target := linkBadge(t, root, before)
	if err := WriteContext(root, "linked", Claim{Area: "a", Project: "p"}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Lstat(ContextFile(root, "linked"))
	if err != nil {
		t.Fatal(err)
	}
	if !fi.Mode().IsRegular() {
		t.Errorf("badge mode = %v, want a regular file", fi.Mode())
	}
	c, err := ReadContext(root, "linked")
	if err != nil || c == nil || c.Project != "p" || c.Area != "a" {
		t.Fatalf("ReadContext = (%+v, %v), want project p, area a", c, err)
	}
	if raw, _ := os.ReadFile(ContextFile(root, "linked")); strings.Contains(string(raw), "extra") {
		t.Errorf("the link target's fields were carried into the new badge: %s", raw)
	}
	if got, _ := os.ReadFile(target); string(got) != before {
		t.Errorf("link target changed: %s", got)
	}
}

// RepoWorktreeHolders skips a badge that is a link.
func TestRepoWorktreeHoldersSkipsLink(t *testing.T) {
	root := t.TempDir()
	rw := `"repoWorktrees":[{"repo":"/r","path":"/r--a","branch":"b"}]`
	writeCtx(t, root, "real", `{"project":"p",`+rw+`}`)
	linkBadge(t, root, `{"project":"q",`+rw+`}`)
	got, err := RepoWorktreeHolders(root, "/r", ActiveOptions{Now: time.Now(), ActiveWindow: 4 * time.Hour, DirtyWindow: 48 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	want := []RepoWorktreeHolder{{SessionID: "real", Project: "p", Paths: []string{filepath.FromSlash("/r--a")}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// Pruning counts a badge that is a link as gone: an old lock file beside it
// is removed, as for a session without a badge.
func TestPruneRemovesLockBesideLinkBadge(t *testing.T) {
	root := t.TempDir()
	linkBadge(t, root, `{"area":"a","project":"p"}`)
	if err := os.WriteFile(lockFile(root, "linked"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	touch(t, lockFile(root, "linked"), time.Now().Add(-30*24*time.Hour))

	pruneStaleContexts(root, 7)

	if _, err := os.Lstat(lockFile(root, "linked")); err == nil {
		t.Error("lock beside a link badge kept after pruning, want removed")
	}
}

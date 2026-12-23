package keptfiles

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, content string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), perm); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // test path
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func gone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s still exists (err %v)", path, err)
	}
}

// fixture is a worktree-like tree with an ignored file, an ignored directory
// with a nested file and an empty subdirectory, and a symbolic link.
func fixture(t *testing.T) (src string, paths []string) {
	t.Helper()
	src = t.TempDir()
	write(t, filepath.Join(src, ".env"), "SECRET=1", 0o600)
	write(t, filepath.Join(src, "build", "out", "bin"), "binary", 0o755)
	if err := os.MkdirAll(filepath.Join(src, "build", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(src, "sub", "x.log"), "log", 0o644)
	paths = []string{".env", "build/", "sub/x.log"}
	if runtime.GOOS != "windows" {
		if err := os.Symlink("../.env", filepath.Join(src, "sub", "link")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("bin", filepath.Join(src, "build", "out", "l")); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, "sub/link")
	}
	return src, paths
}

func checkKept(t *testing.T, src, dst string, paths []string) {
	t.Helper()
	if got := read(t, filepath.Join(dst, ".env")); got != "SECRET=1" {
		t.Errorf(".env = %q", got)
	}
	if got := read(t, filepath.Join(dst, "build", "out", "bin")); got != "binary" {
		t.Errorf("build/out/bin = %q", got)
	}
	if fi, err := os.Stat(filepath.Join(dst, "build", "empty")); err != nil || !fi.IsDir() {
		t.Errorf("build/empty not kept as a directory: %v", err)
	}
	if got := read(t, filepath.Join(dst, "sub", "x.log")); got != "log" {
		t.Errorf("sub/x.log = %q", got)
	}
	if runtime.GOOS != "windows" {
		if fi, err := os.Stat(filepath.Join(dst, ".env")); err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf(".env mode %v (%v), want 0600", fi.Mode().Perm(), err)
		}
		if fi, err := os.Stat(filepath.Join(dst, "build", "out", "bin")); err != nil || fi.Mode().Perm() != 0o755 {
			t.Errorf("bin mode %v (%v), want 0755", fi.Mode().Perm(), err)
		}
		if l, err := os.Readlink(filepath.Join(dst, "sub", "link")); err != nil || l != "../.env" {
			t.Errorf("link = %q (%v), want ../.env as a link", l, err)
		}
		if l, err := os.Readlink(filepath.Join(dst, "build", "out", "l")); err != nil || l != "bin" {
			t.Errorf("link in a directory = %q (%v), want bin as a link", l, err)
		}
		if fi, err := os.Stat(dst); err != nil || fi.Mode().Perm() != 0o700 {
			t.Errorf("holding folder mode %v (%v), want 0700", fi.Mode().Perm(), err)
		}
	}
	for _, p := range paths {
		gone(t, filepath.Join(src, filepath.FromSlash(strings.TrimSuffix(p, "/"))))
	}
}

// On the filesystem of one temporary directory, each path is renamed, not
// copied: the kept entry is the same file (same inode or file ID) as the
// original, on every platform with a handle-relative rename.
func TestKeepRenames(t *testing.T) {
	src, paths := fixture(t)
	before := map[string]os.FileInfo{}
	for _, p := range paths {
		fi, err := os.Lstat(filepath.Join(src, filepath.FromSlash(strings.TrimSuffix(p, "/"))))
		if err != nil {
			t.Fatal(err)
		}
		// On Windows the file ID is read from the path on first use: load
		// it now, while the path still names the original.
		_ = os.SameFile(fi, fi)
		before[p] = fi
	}
	dst := filepath.Join(t.TempDir(), "kept", "f")
	kept, err := Keep(src, dst, paths)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(kept, paths) {
		t.Errorf("kept %v, want %v", kept, paths)
	}
	checkKept(t, src, dst, paths)
	if !renameSupported() {
		return
	}
	for _, p := range paths {
		fi, err := os.Lstat(filepath.Join(dst, filepath.FromSlash(strings.TrimSuffix(p, "/"))))
		if err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(before[p], fi) {
			t.Errorf("%s was copied, not renamed", p)
		}
	}
}

func renameSupported() bool {
	switch runtime.GOOS {
	case "linux", "darwin", "windows":
		return true
	}
	return false
}

// renameAt never replaces an existing entry.
func TestRenameAtRefusesExisting(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	write(t, filepath.Join(a, "n"), "new", 0o600)
	write(t, filepath.Join(b, "n"), "old", 0o600)
	fa, err := os.Open(a)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fa.Close() }()
	fb, err := os.Open(b)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fb.Close() }()
	if err := renameAt(fa, fb, "n"); err == nil {
		t.Fatal("renameAt replaced an existing entry")
	}
	if got := read(t, filepath.Join(b, "n")); got != "old" {
		t.Errorf("destination = %q, want old", got)
	}
	if got := read(t, filepath.Join(a, "n")); got != "new" {
		t.Errorf("source = %q, want new", got)
	}
}

// Across filesystems: when every rename fails, each path is copied and the
// original deleted.
func TestKeepCopiesWhenRenameFails(t *testing.T) {
	rename = func(_, _ *os.File, _ string) error { return errors.New("invalid cross-device link") }
	t.Cleanup(func() { rename = renameAt })
	src, paths := fixture(t)
	dst := filepath.Join(t.TempDir(), "f")
	kept, err := Keep(src, dst, paths)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(kept, paths) {
		t.Errorf("kept %v, want %v", kept, paths)
	}
	checkKept(t, src, dst, paths)
}

// A file type the copy can't handle stops Keep at that path: it names the
// path, leaves the original, and reports what it kept before.
func TestKeepStopsOnUncopyable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix sockets as files: not on Windows")
	}
	rename = func(_, _ *os.File, _ string) error { return errors.New("invalid cross-device link") }
	t.Cleanup(func() { rename = renameAt })
	// A short base: socket paths are limited to about 100 bytes.
	src, err := os.MkdirTemp("", "kf")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(src) })
	write(t, filepath.Join(src, "a.env"), "a", 0o600)
	l, err := (&net.ListenConfig{}).Listen(context.Background(), "unix", filepath.Join(src, "s.sock"))
	if err != nil {
		t.Skipf("cannot create a socket: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	write(t, filepath.Join(src, "z.env"), "z", 0o600)

	dst := filepath.Join(t.TempDir(), "f")
	kept, err := Keep(src, dst, []string{"a.env", "s.sock", "z.env"})
	if err == nil || !strings.Contains(err.Error(), "s.sock") {
		t.Fatalf("err = %v, want one naming s.sock", err)
	}
	if !slices.Equal(kept, []string{"a.env"}) {
		t.Errorf("kept %v, want [a.env]", kept)
	}
	if got := read(t, filepath.Join(dst, "a.env")); got != "a" {
		t.Errorf("a.env kept = %q", got)
	}
	if _, err := os.Lstat(filepath.Join(src, "s.sock")); err != nil {
		t.Errorf("the socket's original was touched: %v", err)
	}
	if got := read(t, filepath.Join(src, "z.env")); got != "z" {
		t.Errorf("z.env after the failure = %q, want untouched", got)
	}
}

// The holding folder must be new, and a path must stay inside the worktree.
func TestKeepRefuses(t *testing.T) {
	src, _ := fixture(t)
	dst := t.TempDir() // exists already
	if _, err := Keep(src, dst, []string{".env"}); err == nil {
		t.Error("Keep into an existing folder: no error")
	}
	dst = filepath.Join(t.TempDir(), "f")
	if kept, err := Keep(src, dst, []string{"../escape"}); err == nil || len(kept) != 0 {
		t.Errorf("Keep(../escape) = %v, %v; want an error", kept, err)
	}
}

func TestRoot(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	if got, err := Root(); err != nil || got != filepath.Join(xdg, "consigliere", "kept-worktree-files") {
		t.Errorf("Root() = %q, %v under XDG_CONFIG_HOME", got, err)
	}

	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if got, err := Root(); err != nil || got != filepath.Join(home, ".config", "consigliere", "kept-worktree-files") {
		t.Errorf("Root() = %q, %v under HOME", got, err)
	}

	if runtime.GOOS == "windows" || runtime.GOOS == "plan9" {
		return // the home directory comes from other variables there
	}
	t.Setenv("HOME", "")
	if got, err := Root(); !errors.Is(err, ErrNoHome) {
		t.Errorf("Root() with no home = %q, %v; want ErrNoHome", got, err)
	}
}

func TestFolderName(t *testing.T) {
	at := time.Date(2026, 12, 18, 9, 5, 7, 0, time.FixedZone("CET", 3600))
	if got := FolderName(at, "repo", "one"); got != "20261218T080507Z-repo--one" {
		t.Errorf("FolderName = %q", got)
	}
}

// Prune deletes folders by their name's time, past 14 days only, and never
// touches entries whose name doesn't match.
func TestPrune(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	old := FolderName(now.Add(-Retention-time.Minute), "r", "old")
	edge := FolderName(now.Add(-Retention), "r", "edge")
	fresh := FolderName(now.Add(-time.Hour), "r", "fresh")
	for _, d := range []string{old, edge, fresh, "notes", "2026-01-01-r--x"} {
		write(t, filepath.Join(root, d, "f"), "x", 0o600)
	}
	// A file named like a folder, and old: not a directory, left alone.
	oldFile := FolderName(now.AddDate(0, 0, -30), "r", "file")
	write(t, filepath.Join(root, oldFile), "x", 0o600)

	// The files' own times are old; only the name counts.
	past := now.AddDate(-1, 0, 0)
	if err := os.Chtimes(filepath.Join(root, fresh, "f"), past, past); err != nil {
		t.Fatal(err)
	}

	if err := Prune(root, now); err != nil {
		t.Fatal(err)
	}
	gone(t, filepath.Join(root, old))
	for _, d := range []string{edge, fresh, "notes", "2026-01-01-r--x", oldFile} {
		if _, err := os.Lstat(filepath.Join(root, d)); err != nil {
			t.Errorf("%s was touched: %v", d, err)
		}
	}
	if err := Prune(filepath.Join(root, "missing"), now); err != nil {
		t.Errorf("Prune of a missing root: %v", err)
	}
}

// Restore moves kept paths back and deletes the emptied holding folder; a
// path that exists in the worktree again is never replaced.
func TestRestore(t *testing.T) {
	src, paths := fixture(t)
	dst := filepath.Join(t.TempDir(), "f")
	kept, err := Keep(src, dst, paths)
	if err != nil {
		t.Fatal(err)
	}
	if err := Restore(dst, src, kept); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(src, "build", "out", "bin")); got != "binary" {
		t.Errorf("build/out/bin back = %q", got)
	}
	if got := read(t, filepath.Join(src, "sub", "x.log")); got != "log" {
		t.Errorf("sub/x.log back = %q", got)
	}
	gone(t, dst)

	dst = filepath.Join(t.TempDir(), "g")
	if _, err := Keep(src, dst, []string{".env", "sub/x.log"}); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(src, ".env"), "new", 0o600)
	err = Restore(dst, src, []string{".env", "sub/x.log"})
	if err == nil || !strings.Contains(err.Error(), ".env") {
		t.Fatalf("Restore over a new .env: err %v, want one naming .env", err)
	}
	if got := read(t, filepath.Join(src, ".env")); got != "new" {
		t.Errorf(".env replaced: %q", got)
	}
	if got := read(t, filepath.Join(dst, ".env")); got != "SECRET=1" {
		t.Errorf("kept .env lost: %q", got)
	}
	if got := read(t, filepath.Join(src, "sub", "x.log")); got != "log" {
		t.Errorf("sub/x.log not moved back past the failure: %q", got)
	}
}

// A read-only directory (a Go module cache) is kept through the copy
// fallback, and its holding folder can still be pruned.
func TestReadOnlyDirectories(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("directory mode bits: not on Windows")
	}
	rename = func(_, _ *os.File, _ string) error { return errors.New("invalid cross-device link") }
	t.Cleanup(func() { rename = renameAt })
	src := t.TempDir()
	write(t, filepath.Join(src, "cache", "mod", "f"), "x", 0o444)
	for _, d := range []string{"cache/mod", "cache"} {
		if err := os.Chmod(filepath.Join(src, d), 0o555); err != nil { //nolint:gosec // a read-only directory is the case under test
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	dst := filepath.Join(root, FolderName(now.AddDate(0, 0, -15), "r", "s"))
	if _, err := Keep(src, dst, []string{"cache/"}); err != nil {
		t.Fatalf("Keep of a read-only directory: %v", err)
	}
	gone(t, filepath.Join(src, "cache"))
	if got := read(t, filepath.Join(dst, "cache", "mod", "f")); got != "x" {
		t.Errorf("kept f = %q", got)
	}
	// Make the kept tree read-only again, as a rename would have left it.
	for _, d := range []string{"cache/mod", "cache"} {
		if err := os.Chmod(filepath.Join(dst, d), 0o555); err != nil { //nolint:gosec // a read-only directory is the case under test
			t.Fatal(err)
		}
	}
	if err := Prune(root, now); err != nil {
		t.Fatalf("Prune of a read-only tree: %v", err)
	}
	gone(t, dst)
}

// A parent directory swapped for a link to somewhere else after git listed
// the path: neither the move nor the copy follows it, in either direction.
func TestKeepAndRestoreDontFollowSwappedParent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need extra privileges on Windows")
	}
	outside := t.TempDir()
	write(t, filepath.Join(outside, "x.log"), "outside", 0o600)

	src := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(src, "sub")); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "f")
	if kept, err := Keep(src, dst, []string{"sub/x.log"}); err == nil || len(kept) != 0 {
		t.Errorf("Keep through a swapped parent = %v, %v; want an error", kept, err)
	}
	if got := read(t, filepath.Join(outside, "x.log")); got != "outside" {
		t.Errorf("file outside the worktree touched: %q", got)
	}
	gone(t, filepath.Join(dst, "sub", "x.log"))

	// Restore: the worktree's parent is swapped for a link before the move back.
	src2 := t.TempDir()
	write(t, filepath.Join(src2, "sub", "y.log"), "kept", 0o600)
	dst2 := filepath.Join(t.TempDir(), "g")
	if _, err := Keep(src2, dst2, []string{"sub/y.log"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(src2, "sub")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(src2, "sub")); err != nil {
		t.Fatal(err)
	}
	if err := Restore(dst2, src2, []string{"sub/y.log"}); err == nil || strings.Contains(err.Error(), "exists in the worktree again") {
		t.Errorf("Restore through a swapped parent: err %v, want the move itself refused", err)
	}
	gone(t, filepath.Join(outside, "y.log"))
	if got := read(t, filepath.Join(dst2, "sub", "y.log")); got != "kept" {
		t.Errorf("kept copy lost: %q", got)
	}
}

// The copy completed but deleting the original failed: the path counts as
// kept, and the error says the original was only partly deleted.
func TestKeepPartlyDeletedOriginal(t *testing.T) {
	rename = func(_, _ *os.File, _ string) error { return errors.New("invalid cross-device link") }
	removeAll = func(*os.Root, string) error { return errors.New("file in use") }
	t.Cleanup(func() { rename, removeAll = renameAt, (*os.Root).RemoveAll })
	src := t.TempDir()
	write(t, filepath.Join(src, "a.env"), "a", 0o600)
	write(t, filepath.Join(src, "b.env"), "b", 0o600)
	dst := filepath.Join(t.TempDir(), "f")
	kept, err := Keep(src, dst, []string{"a.env", "b.env"})
	if err == nil || !strings.Contains(err.Error(), "kept a.env, but its original in the worktree was only partly deleted") {
		t.Fatalf("err = %v", err)
	}
	if !slices.Equal(kept, []string{"a.env"}) {
		t.Errorf("kept %v, want [a.env]", kept)
	}
	if got := read(t, filepath.Join(dst, "a.env")); got != "a" {
		t.Errorf("kept a.env = %q", got)
	}
}

// A directory with no permissions at all in an expired holding folder is
// still pruned.
func TestPruneUnreadableDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("directory mode bits: not on Windows")
	}
	root := t.TempDir()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	dir := filepath.Join(root, FolderName(now.AddDate(0, 0, -15), "r", "s"))
	write(t, filepath.Join(dir, "locked", "f"), "x", 0o600)
	if err := os.Chmod(filepath.Join(dir, "locked"), 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "locked"), 0o700) }) //nolint:gosec // restore for cleanup
	if err := Prune(root, now); err != nil {
		t.Fatalf("Prune: %v", err)
	}
	gone(t, dir)
}

func TestInside(t *testing.T) {
	base := t.TempDir()
	wt := filepath.Join(base, "wt")
	if err := os.MkdirAll(wt, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		p    string
		want bool
	}{
		{wt, true},
		{filepath.Join(wt, "a", "b"), true},
		{filepath.Join(base, "wt2", "x"), false},
		{filepath.Join(base, "other"), false},
	} {
		if got, err := Inside(c.p, wt); err != nil || got != c.want {
			t.Errorf("Inside(%s) = %v, %v; want %v", c.p, got, err, c.want)
		}
	}
	if runtime.GOOS != "windows" {
		link := filepath.Join(base, "link")
		if err := os.Symlink(wt, link); err != nil {
			t.Fatal(err)
		}
		if got, err := Inside(filepath.Join(link, "new", "kept"), wt); err != nil || !got {
			t.Errorf("Inside through a link = %v, %v; want true", got, err)
		}
	} // Another letter case names the same directory on a case-insensitive
	// filesystem (macOS, Windows by default).
	upper := filepath.Join(base, "WT")
	if fi, err := os.Stat(upper); err == nil {
		if wfi, _ := os.Stat(wt); os.SameFile(fi, wfi) {
			if got, err := Inside(filepath.Join(upper, "new", "kept"), wt); err != nil || !got {
				t.Errorf("Inside with another letter case = %v, %v; want true", got, err)
			}
		}
	}
}

// On Windows, renameAt takes a single path component only: a backslash in a
// name (a valid file name character on Unix) never makes it walk a directory.
func TestRenameAtRefusesMultiComponentName(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("a backslash is an ordinary name character outside Windows")
	}
	a, b := t.TempDir(), t.TempDir()
	write(t, filepath.Join(a, "d", "n"), "x", 0o600)
	fa, err := os.Open(a)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fa.Close() }()
	fb, err := os.Open(b)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fb.Close() }()
	for _, name := range []string{`d\n`, "d/n", "..", "."} {
		if err := renameAt(fa, fb, name); err == nil {
			t.Errorf("renameAt(%q) succeeded", name)
		}
	}
	if got := read(t, filepath.Join(a, "d", "n")); got != "x" {
		t.Errorf("source = %q", got)
	}
}

func TestMoveAndRemoveDirTakeOnlyFolders(t *testing.T) {
	base := t.TempDir()
	for _, d := range []string{"from/real", "to", "empty"} {
		if err := os.MkdirAll(filepath.Join(base, d), 0o755); err != nil { //nolint:gosec // test folders
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(base, "from", "real", "f"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "file"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("real", filepath.Join(base, "from", "link")); err != nil {
		t.Skip(err)
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	from, err := root.OpenRoot("from")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = from.Close() }()
	to, err := root.OpenRoot("to")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = to.Close() }()
	if err := Move(from, to, "link/f"); err == nil {
		t.Error("moved a file through a link")
	}
	if _, err := to.Lstat("link"); err == nil {
		t.Error("made a folder for a link")
	}
	for name, removed := range map[string]bool{"empty": true, "file": false, "from/link": false, "from/real": false} {
		err := RemoveDir(root, name)
		if _, lerr := root.Lstat(name); (err == nil) != removed || (lerr != nil) != removed {
			t.Errorf("%s: %v, then %v", name, err, lerr)
		}
	}
}

// A folder with an access list can let in others than its permissions say, so
// nothing is moved out of it or into it, and no folder is left behind.
func TestMoveLeavesFilesWhereThereIsAnAccessList(t *testing.T) {
	for _, listed := range []string{"from", "to", "from/sub", ""} {
		base := t.TempDir()
		for _, d := range []string{"from/sub", "to"} {
			if err := os.MkdirAll(filepath.Join(base, d), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(base, "from", "sub", "f"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if listed != "" {
			addAccessList(t, filepath.Join(base, listed))
		}
		from, err := os.OpenRoot(filepath.Join(base, "from"))
		if err != nil {
			t.Fatal(err)
		}
		to, err := os.OpenRoot(filepath.Join(base, "to"))
		if err != nil {
			t.Fatal(err)
		}
		err = Move(from, to, "sub/f")
		_, left := from.Lstat("sub/f")
		_, made := to.Lstat("sub")
		if listed == "" && (err != nil || left == nil || made != nil) {
			t.Errorf("without a list: %v", err)
		}
		if listed != "" && (!errors.Is(err, errAccessList) || left != nil || made == nil) {
			t.Errorf("%s has a list: %v; the file: %v; the new folder: %v", listed, err, left, made)
		}
		_ = from.Close()
		_ = to.Close()
	}
}

// A copy wouldn't have the file's group, so there is none.
func TestMoveNeverCopies(t *testing.T) {
	saved := rename
	rename = func(_, _ *os.File, _ string) error { return errors.ErrUnsupported }
	t.Cleanup(func() { rename = saved })
	base := t.TempDir()
	for _, d := range []string{"from/sub", "to"} {
		if err := os.MkdirAll(filepath.Join(base, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(base, "from", "sub", "f"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	from, err := os.OpenRoot(filepath.Join(base, "from"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = from.Close() }()
	to, err := os.OpenRoot(filepath.Join(base, "to"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = to.Close() }()
	if err := Move(from, to, "sub/f"); !errors.Is(err, errors.ErrUnsupported) {
		t.Error(err)
	}
	if got := read(t, filepath.Join(base, "from", "sub", "f")); got != "x" {
		t.Errorf("the file has %q", got)
	}
	if _, err := to.Lstat("sub"); err == nil {
		t.Error("the new folder stayed")
	}
}

func TestAccess(t *testing.T) {
	for _, c := range []struct {
		perm fs.FileMode
		same bool
		want fs.FileMode
	}{{0o750, true, 0o750}, {0o750, false, 0o700}, {0o755, false, 0o705}, {0o705, false, 0o700}, {0o751, false, 0o701}, {0o500, true, 0o700}} {
		if got := access(c.perm, c.same); got != c.want {
			t.Errorf("%o, same group %v: %o, want %o", c.perm, c.same, got, c.want)
		}
	}
}

// A folder that hands its group on keeps doing so.
func TestMoveKeepsSetgid(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no such permissions")
	}
	base := t.TempDir()
	const setgid = fs.ModeSetgid
	for dir, mode := range map[string]fs.FileMode{"from": 0o750, "to": setgid | 0o775} {
		p := filepath.Join(base, dir)
		if err := os.Mkdir(p, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chown(p, -1, os.Getegid()); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(base, "from", "f"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	from, err := os.OpenRoot(filepath.Join(base, "from"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = from.Close() }()
	to, err := os.OpenRoot(filepath.Join(base, "to"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = to.Close() }()
	if err := Move(from, to, "f"); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(base, "to")); err != nil || info.Mode()&(setgid|fs.ModePerm) != setgid|0o750 {
		t.Errorf("%v, %v", info.Mode(), err)
	}
}

package keptfiles

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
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

// folder is the name an earlier cg gave the holding folder of a removal at now.
func folder(now time.Time, slug string) string {
	return now.UTC().Format(timeLayout) + "-r--" + slug
}

func gone(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s still exists (err %v)", path, err)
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

// Prune deletes folders by their name's time, past 14 days only, and never
// touches entries whose name doesn't match.
func TestPrune(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	old := folder(now.Add(-Retention-time.Minute), "old")
	edge := folder(now.Add(-Retention), "edge")
	fresh := folder(now.Add(-time.Hour), "fresh")
	for _, d := range []string{old, edge, fresh, "notes", "2026-01-01-r--x"} {
		write(t, filepath.Join(root, d, "f"), "x", 0o600)
	}
	// A file named like a folder, and old: not a directory, left alone.
	oldFile := folder(now.AddDate(0, 0, -30), "file")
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

// Read-only directories (a Go module cache, for one) in an expired folder go too.
func TestPruneReadOnlyDirectories(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("directory mode bits: not on Windows")
	}
	root := t.TempDir()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	dst := filepath.Join(root, folder(now.AddDate(0, 0, -15), "s"))
	write(t, filepath.Join(dst, "cache", "mod", "f"), "x", 0o444)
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

// A directory with no permissions at all in an expired holding folder is
// still pruned.
func TestPruneUnreadableDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("directory mode bits: not on Windows")
	}
	root := t.TempDir()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	dir := filepath.Join(root, folder(now.AddDate(0, 0, -15), "s"))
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

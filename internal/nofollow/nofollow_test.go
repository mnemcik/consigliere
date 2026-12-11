package nofollow

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("can't create a link here: %v", err)
	}
}

func readAll(t *testing.T, f *os.File) string {
	t.Helper()
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestOpenRegularFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.md")
	write(t, path, "hello")
	f, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := readAll(t, f); got != "hello" {
		t.Errorf("read %q, want %q", got, "hello")
	}
}

func TestOpenMissing(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "missing")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("err = %v, want not-exist", err)
	}
}

func TestOpenRefusesDirectory(t *testing.T) {
	if _, err := Open(t.TempDir()); !errors.Is(err, ErrNotRegular) {
		t.Errorf("err = %v, want ErrNotRegular", err)
	}
}

func TestOpenRefusesLink(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "outside.md"), "secret")
	link(t, filepath.Join(dir, "outside.md"), filepath.Join(dir, "a.md"))
	if f, err := Open(filepath.Join(dir, "a.md")); !errors.Is(err, ErrNotRegular) {
		if f != nil {
			_ = f.Close()
		}
		t.Errorf("err = %v, want ErrNotRegular", err)
	}
}

func TestOpenUnder(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "projects", "p", "README.md"), "readme")
	for _, rel := range []string{"projects/p/README.md", filepath.Join("projects", "p", "README.md"), "./projects/p/README.md"} {
		f, err := OpenUnder(root, rel)
		if err != nil {
			t.Fatalf("OpenUnder(%q): %v", rel, err)
		}
		if got := readAll(t, f); got != "readme" {
			t.Errorf("OpenUnder(%q) read %q", rel, got)
		}
	}
}

// TestOpenUnderRefusesLinkedFolder: a link at any folder on the way to the
// file is refused, even one that leads to a real directory with the file.
func TestOpenUnderRefusesLinkedFolder(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	write(t, filepath.Join(outside, "p", "README.md"), "outside")
	link(t, outside, filepath.Join(root, "projects"))
	if f, err := OpenUnder(root, "projects/p/README.md"); !errors.Is(err, ErrNotDir) {
		if f != nil {
			_ = f.Close()
		}
		t.Errorf("linked projects folder: err = %v, want ErrNotDir", err)
	}

	root2 := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root2, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	link(t, filepath.Join(outside, "p"), filepath.Join(root2, "projects", "p"))
	if f, err := OpenUnder(root2, "projects/p/README.md"); !errors.Is(err, ErrNotDir) {
		if f != nil {
			_ = f.Close()
		}
		t.Errorf("linked project folder: err = %v, want ErrNotDir", err)
	}
}

func TestOpenUnderRefusesLinkedFile(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "outside.md"), "outside")
	if err := os.MkdirAll(filepath.Join(root, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	link(t, filepath.Join(root, "outside.md"), filepath.Join(root, "projects", "TODO.md"))
	if f, err := OpenUnder(root, "projects/TODO.md"); !errors.Is(err, ErrNotRegular) {
		if f != nil {
			_ = f.Close()
		}
		t.Errorf("err = %v, want ErrNotRegular", err)
	}
}

// TestOpenUnderTrailingSeparator: a path that ends in a separator names a
// folder and is refused, even when a file of that name exists.
func TestOpenUnderTrailingSeparator(t *testing.T) {
	root := t.TempDir()
	write(t, filepath.Join(root, "projects", "TODO.md"), "index")
	for _, rel := range []string{"projects/TODO.md/", "projects" + string(filepath.Separator) + "TODO.md" + string(filepath.Separator)} {
		if f, err := OpenUnder(root, rel); !errors.Is(err, ErrNotRegular) {
			if f != nil {
				_ = f.Close()
			}
			t.Errorf("OpenUnder(%q): err = %v, want ErrNotRegular", rel, err)
		}
	}
}

// TestOpenUnderRefusesOutside: a path that leaves root (absolute, climbing
// out with "..", or empty) is refused, even when the file it names exists;
// a ".." that stays inside root is read.
func TestOpenUnderRefusesOutside(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "ws")
	write(t, filepath.Join(parent, "outside.md"), "outside")
	write(t, filepath.Join(root, "projects", "TODO.md"), "index")
	for _, rel := range []string{
		"../outside.md",
		"projects/../../outside.md",
		filepath.Join(parent, "outside.md"),
		"",
	} {
		if f, err := OpenUnder(root, rel); !errors.Is(err, ErrOutside) {
			if f != nil {
				_ = f.Close()
			}
			t.Errorf("OpenUnder(%q): err = %v, want ErrOutside", rel, err)
		}
	}
	f, err := OpenUnder(root, "projects/../projects/TODO.md")
	if err != nil {
		t.Fatalf("a .. that stays inside: %v", err)
	}
	if got := readAll(t, f); got != "index" {
		t.Errorf("read %q, want %q", got, "index")
	}
}

func TestOpenUnderMissing(t *testing.T) {
	root := t.TempDir()
	if _, err := OpenUnder(root, "projects/TODO.md"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing folder: err = %v, want not-exist", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenUnder(root, "projects/TODO.md"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing file: err = %v, want not-exist", err)
	}
}

func TestIsDir(t *testing.T) {
	dir := t.TempDir()
	if !IsDir(dir) {
		t.Error("a real directory is not a directory")
	}
	write(t, filepath.Join(dir, "f"), "")
	if IsDir(filepath.Join(dir, "f")) {
		t.Error("a file is a directory")
	}
	if IsDir(filepath.Join(dir, "missing")) {
		t.Error("a missing entry is a directory")
	}
	l := filepath.Join(t.TempDir(), "l")
	link(t, dir, l)
	if IsDir(l) {
		t.Error("a link to a directory counted as a directory")
	}
}

package pushpolicy

import (
	"os"
	"path/filepath"
	"testing"
)

const linkedPolicy = `## External Repos
| Repo | Policy |
|------|--------|
| org/linked-direct | direct |
| org/linked-pr | pr |
`

// TestAreaReadsFollowNoLink: a link at the areas folder or at an area file
// is not read, so what it declares never decides (neither "direct" nor
// "pr"), and because it is present but refused, the gate fails closed:
// anyPRDeclared counts it as a pr declaration.
func TestAreaReadsFollowNoLink(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "a.md"), []byte(linkedPolicy), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(root string) error{
		"areas folder": func(root string) error {
			return os.Symlink(outside, filepath.Join(root, "areas"))
		},
		"area file": func(root string) error {
			if err := os.MkdirAll(filepath.Join(root, "areas"), 0o755); err != nil {
				return err
			}
			return os.Symlink(filepath.Join(outside, "a.md"), filepath.Join(root, "areas", "a.md"))
		},
	}
	for name, plant := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := plant(root); err != nil {
				t.Skipf("can't create a link here: %v", err)
			}
			areas := filepath.Join(root, "areas")
			for _, slug := range []string{"org/linked-direct", "org/linked-pr"} {
				if got := Lookup(areas, slug); got != Unknown {
					t.Errorf("Lookup(%q) through a link = %q, want %q", slug, got, Unknown)
				}
			}
			if !anyPRDeclared(areas) {
				t.Error("anyPRDeclared with a refused link = false, want true (fail closed)")
			}
		})
	}

	// The same area file as a regular file is read.
	areas := filepath.Join(t.TempDir(), "areas")
	writeArea(t, areas, "a.md", linkedPolicy)
	if got := Lookup(areas, "org/linked-direct"); got != Direct {
		t.Errorf("Lookup of a regular area file = %q, want %q", got, Direct)
	}
	if got := Lookup(areas, "org/linked-pr"); got != PR {
		t.Errorf("Lookup of a regular area file = %q, want %q", got, PR)
	}
}

// TestAreaReadsRefusedEntryFailsClosed: a refused area entry next to
// regular files never lets Lookup return "direct", since it may hold the
// "pr" side of a disagreement; a "pr" declared in a regular file still
// counts.
func TestAreaReadsRefusedEntryFailsClosed(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "b.md"), []byte("| org/a | pr |\n| org/b | direct |\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	areas := filepath.Join(t.TempDir(), "areas")
	writeArea(t, areas, "a.md", "| org/a | direct |\n| org/b | pr |\n")
	if err := os.Symlink(filepath.Join(outside, "b.md"), filepath.Join(areas, "b.md")); err != nil {
		t.Skipf("can't create a link here: %v", err)
	}
	if got := Lookup(areas, "org/a"); got != Unknown {
		t.Errorf("Lookup(org/a) = %q, want %q: a refused entry must not let direct through", got, Unknown)
	}
	if got := Lookup(areas, "org/b"); got != PR {
		t.Errorf("Lookup(org/b) = %q, want %q", got, PR)
	}
}

// TestAreaReadsDirectoryEntryFailsClosed: a directory named like an area
// file is refused too (not a link, so this runs everywhere).
func TestAreaReadsDirectoryEntryFailsClosed(t *testing.T) {
	areas := filepath.Join(t.TempDir(), "areas")
	writeArea(t, areas, "a.md", "| org/a | direct |\n")
	if err := os.Mkdir(filepath.Join(areas, "b.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := Lookup(areas, "org/a"); got != Unknown {
		t.Errorf("Lookup = %q, want %q", got, Unknown)
	}
	if !anyPRDeclared(areas) {
		t.Error("anyPRDeclared = false, want true (fail closed)")
	}
}

// TestAreaReadsMissingFolder: a missing areas folder is no declaration and
// no refusal: the gate stays silent, as before.
func TestAreaReadsMissingFolder(t *testing.T) {
	areas := filepath.Join(t.TempDir(), "areas")
	if got := Lookup(areas, "org/a"); got != Unknown {
		t.Errorf("Lookup = %q, want %q", got, Unknown)
	}
	if anyPRDeclared(areas) {
		t.Error("anyPRDeclared of a missing areas folder = true, want false")
	}
}

// TestAreaReadsDotEntries: a dot-named regular file is read, as the glob
// read it, and an editor's lock link (`.#x.md` with a missing target) is
// skipped without failing closed. Any other dot-named entry that isn't a
// regular file is refused like any other: a dot-named directory, and a
// dot-named link even when its target exists.
func TestAreaReadsDotEntries(t *testing.T) {
	areas := filepath.Join(t.TempDir(), "areas")
	writeArea(t, areas, "a.md", "| org/a | direct |\n")
	writeArea(t, areas, ".b.md", "| org/b | pr |\n")
	if got := Lookup(areas, "org/a"); got != Direct {
		t.Errorf("Lookup(org/a) = %q, want %q", got, Direct)
	}
	if got := Lookup(areas, "org/b"); got != PR {
		t.Errorf("Lookup(org/b) = %q, want %q", got, PR)
	}

	dir := filepath.Join(t.TempDir(), "areas")
	writeArea(t, dir, "a.md", "| org/a | direct |\n")
	if err := os.Mkdir(filepath.Join(dir, ".#c.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := Lookup(dir, "org/a"); got != Unknown {
		t.Errorf("Lookup(org/a) with a dot-named directory = %q, want %q", got, Unknown)
	}

	if err := os.Symlink("user@host.123:1700000000", filepath.Join(areas, ".#a.md")); err != nil {
		t.Skipf("can't create a link here: %v", err)
	}
	if got := Lookup(areas, "org/a"); got != Direct {
		t.Errorf("Lookup(org/a) with an editor lock link = %q, want %q", got, Direct)
	}
	if filepath.Separator != '\\' {
		// A backslash is a plain character here (a winbind user name).
		if err := os.Symlink(`DOMAIN\user@host.123:1700000000`, filepath.Join(areas, ".#b.md")); err != nil {
			t.Fatal(err)
		}
		if got := Lookup(areas, "org/a"); got != Direct {
			t.Errorf("Lookup(org/a) with a lock link naming DOMAIN\\user = %q, want %q", got, Direct)
		}
	}
	if anyPRDeclared(filepath.Join(t.TempDir(), "missing")) {
		t.Error("anyPRDeclared of a missing folder = true, want false")
	}

	// A .#… link is a lock only when its target is a bare name missing from
	// the areas folder: a missing target elsewhere, or a bare name that
	// exists there, is refused like any other link.
	for _, target := range []string{filepath.Join(t.TempDir(), "missing"), "a.md"} {
		other := filepath.Join(t.TempDir(), "areas")
		writeArea(t, other, "a.md", "| org/a | direct |\n")
		if err := os.Symlink(target, filepath.Join(other, ".#x.md")); err != nil {
			t.Fatal(err)
		}
		if got := Lookup(other, "org/a"); got != Unknown {
			t.Errorf("Lookup(org/a) with .#x.md -> %s = %q, want %q", target, got, Unknown)
		}
	}

	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "p.md"), []byte("| org/a | pr |\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".x.md", ".#x.md"} {
		linked := filepath.Join(t.TempDir(), "areas")
		writeArea(t, linked, "a.md", "| org/a | direct |\n")
		if err := os.Symlink(filepath.Join(outside, "p.md"), filepath.Join(linked, name)); err != nil {
			t.Fatal(err)
		}
		if got := Lookup(linked, "org/a"); got != Unknown {
			t.Errorf("Lookup(org/a) with %s linked to an existing file = %q, want %q", name, got, Unknown)
		}
		if !anyPRDeclared(linked) {
			t.Errorf("anyPRDeclared with %s linked to an existing file = false, want true", name)
		}
	}
}

// TestAreaReadsNoPRDeclared: a real areas folder of regular files with no
// pr declares none, and an areas path that is a regular file is refused.
func TestAreaReadsNoPRDeclared(t *testing.T) {
	root := t.TempDir()
	areas := filepath.Join(root, "areas")
	writeArea(t, areas, "a.md", "| org/a | direct |\n")
	if anyPRDeclared(areas) {
		t.Error("anyPRDeclared without a pr = true, want false")
	}
	file := filepath.Join(root, "areas-file")
	if err := os.WriteFile(file, []byte("| org/a | direct |\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !anyPRDeclared(file) {
		t.Error("anyPRDeclared of a file at the areas path = false, want true (fail closed)")
	}
	if got := Lookup(file, "org/a"); got != Unknown {
		t.Errorf("Lookup of a file at the areas path = %q, want %q", got, Unknown)
	}
}

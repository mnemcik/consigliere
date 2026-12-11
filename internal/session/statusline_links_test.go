package session

import (
	"os"
	"path/filepath"
	"testing"
)

// TestResolveColorFollowsNoProjectLink: the project README's colour is read
// only from a regular file in a real project folder of a real projects
// folder; a link at any of them falls back to the hash colour.
func TestResolveColorFollowsNoProjectLink(t *testing.T) {
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "p"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "p", "README.md"), []byte("- **Color:** white\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(root string) error{
		"projects folder": func(root string) error {
			return os.Symlink(outside, filepath.Join(root, "projects"))
		},
		"project folder": func(root string) error {
			if err := os.MkdirAll(filepath.Join(root, "projects"), 0o755); err != nil {
				return err
			}
			return os.Symlink(filepath.Join(outside, "p"), filepath.Join(root, "projects", "p"))
		},
		"README": func(root string) error {
			if err := os.MkdirAll(filepath.Join(root, "projects", "p"), 0o755); err != nil {
				return err
			}
			return os.Symlink(filepath.Join(outside, "p", "README.md"), filepath.Join(root, "projects", "p", "README.md"))
		},
	}
	for name, plant := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := plant(root); err != nil {
				t.Skipf("can't create a link here: %v", err)
			}
			if got, want := resolveColor(root, &Context{Project: "p"}), colorFromSlug("p"); got != want || got == 97 {
				t.Errorf("resolveColor = %d, want hash colour %d", got, want)
			}
		})
	}

	// The same README as a regular file is read.
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "projects", "p"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "projects", "p", "README.md"), []byte("- **Color:** white\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resolveColor(root, &Context{Project: "p"}); got != 97 {
		t.Errorf("resolveColor of a regular README = %d, want 97", got)
	}
}

// TestResolveColorFollowsNoAreaLink: the area file's colour is read only from
// a regular file in a real areas folder; a link at the folder or at the file
// falls back to the hash colour.
func TestResolveColorFollowsNoAreaLink(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "a.md"), []byte("- **Color:** white\n"), 0o644); err != nil {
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
			if got, want := resolveColor(root, &Context{Area: "a"}), colorFromSlug("a"); got != want || got == 97 {
				t.Errorf("resolveColor = %d, want hash colour %d", got, want)
			}
		})
	}

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "areas"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "areas", "a.md"), []byte("- **Color:** white\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := resolveColor(root, &Context{Area: "a"}); got != 97 {
		t.Errorf("resolveColor of a regular area file = %d, want 97", got)
	}
}

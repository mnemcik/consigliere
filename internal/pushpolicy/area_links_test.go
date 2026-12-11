package pushpolicy

import (
	"os"
	"path/filepath"
	"testing"
)

const linkedPolicy = `## External Repos
| Repo | Policy |
|------|--------|
| org/linked | pr |
`

// TestAreaReadsFollowNoLink: a policy is read only from a regular area file
// in a real areas folder; a link at the folder or at the file is skipped by
// Lookup and anyPRDeclared, so text outside the workspace never decides.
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
			if got := Lookup(areas, "org/linked"); got != Unknown {
				t.Errorf("Lookup through a link = %q, want %q", got, Unknown)
			}
			if anyPRDeclared(areas) {
				t.Error("anyPRDeclared through a link = true, want false")
			}
		})
	}

	// The same area file as a regular file is read.
	areas := filepath.Join(t.TempDir(), "areas")
	writeArea(t, areas, "a.md", linkedPolicy)
	if got := Lookup(areas, "org/linked"); got != PR {
		t.Errorf("Lookup of a regular area file = %q, want %q", got, PR)
	}
	if !anyPRDeclared(areas) {
		t.Error("anyPRDeclared of a regular area file = false, want true")
	}
}

// TestAreaReadsSkipLinkKeepOthers: a link among regular area files is
// skipped, and the regular files still count.
func TestAreaReadsSkipLinkKeepOthers(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "b.md"), []byte("| org/repo | direct |\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	areas := filepath.Join(t.TempDir(), "areas")
	writeArea(t, areas, "a.md", "| org/repo | pr |\n")
	if err := os.Symlink(filepath.Join(outside, "b.md"), filepath.Join(areas, "b.md")); err != nil {
		t.Skipf("can't create a link here: %v", err)
	}
	// Followed, the link would make the areas disagree (Unknown).
	if got := Lookup(areas, "org/repo"); got != PR {
		t.Errorf("Lookup = %q, want %q", got, PR)
	}
}

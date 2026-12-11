package audit

import (
	"os"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestTags(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "areas", "a.md"), "# A\n\n- **Tags:** Tool, Framework\n")
	writeFile(t, filepath.Join(root, "areas", "b.md"), "# B\n\n- **Tags:** framework, practice\n")
	writeFile(t, filepath.Join(root, "areas", "INDEX.md"), "- **Tags:** ignored\n")
	writeFile(t, filepath.Join(root, "areas", "c.md"), "# C\n\n- **Tags:** {tags}\n") // placeholder → skipped

	counts, err := Tags(root)
	if err != nil {
		t.Fatal(err)
	}
	// framework appears in a + b → count 2 and sorts first.
	if len(counts) == 0 || counts[0].Tag != "framework" || len(counts[0].Areas) != 2 {
		t.Fatalf("expected framework with 2 areas first, got %+v", counts)
	}
	for _, c := range counts {
		if c.Tag == "ignored" {
			t.Error("INDEX.md should be excluded")
		}
	}
}

func TestColorsCheck(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "projects", "p1", "README.md"), "# P1\n\n- **Color:** bright-yellow\n")
	writeFile(t, filepath.Join(root, "projects", "p2", "README.md"), "# P2\n\n- **Color:** bright-yellow\n") // dup
	writeFile(t, filepath.Join(root, "areas", "a.md"), "# A\n\n- **Color:** cyan\n")
	writeFile(t, filepath.Join(root, "areas", "nocolor.md"), "# N\n\n(no color)\n")
	writeFile(t, filepath.Join(root, "areas", "INDEX.md"), "- **Color:** ignored\n")

	rep, err := ColorsCheck(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Assigned) != 3 {
		t.Errorf("expected 3 assigned, got %d (%+v)", len(rep.Assigned), rep.Assigned)
	}
	if len(rep.Missing) != 1 {
		t.Errorf("expected 1 missing, got %v", rep.Missing)
	}
	if len(rep.Duplicates) != 1 || rep.Duplicates[0].Color != "bright-yellow" || len(rep.Duplicates[0].Files) != 2 {
		t.Errorf("expected one bright-yellow duplicate group of 2, got %+v", rep.Duplicates)
	}
}

// TestColorsCheckFollowsNoProjectLink: a link at the projects folder, at a
// project folder or at a README is not followed; real READMEs are read.
func TestColorsCheckFollowsNoProjectLink(t *testing.T) {
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "x", "README.md"), "- **Color:** red\n")

	root := t.TempDir()
	writeFile(t, filepath.Join(root, "projects", "real", "README.md"), "- **Color:** cyan\n")
	if err := os.Symlink(filepath.Join(outside, "x"), filepath.Join(root, "projects", "lf")); err != nil {
		t.Skipf("can't create a link here: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(root, "projects", "lr"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "x", "README.md"), filepath.Join(root, "projects", "lr", "README.md")); err != nil {
		t.Fatal(err)
	}
	rep, err := ColorsCheck(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Assigned) != 1 || rep.Assigned[0].Color != "cyan" || rep.Assigned[0].File != filepath.Join("projects", "real", "README.md") {
		t.Errorf("assigned = %+v, want only the real README's cyan", rep.Assigned)
	}
	if len(rep.Missing) != 0 {
		t.Errorf("missing = %v, want none", rep.Missing)
	}

	linked := t.TempDir()
	if err := os.Symlink(filepath.Join(root, "projects"), filepath.Join(linked, "projects")); err != nil {
		t.Fatal(err)
	}
	rep, err = ColorsCheck(linked)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Assigned) != 0 || len(rep.Missing) != 0 {
		t.Errorf("linked projects folder: %+v, want nothing read", rep)
	}
}

// TestAreaScannersFollowNoLink: cg tags and cg colors check read no area file
// through a link at the file or at the areas folder; real area files are
// read.
func TestAreaScannersFollowNoLink(t *testing.T) {
	outside := t.TempDir()
	writeFile(t, filepath.Join(outside, "x.md"), "- **Tags:** planted\n- **Color:** red\n")

	root := t.TempDir()
	writeFile(t, filepath.Join(root, "areas", "real.md"), "- **Tags:** kept\n- **Color:** cyan\n")
	if err := os.Symlink(filepath.Join(outside, "x.md"), filepath.Join(root, "areas", "linked.md")); err != nil {
		t.Skipf("can't create a link here: %v", err)
	}
	counts, err := Tags(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(counts) != 1 || counts[0].Tag != "kept" {
		t.Errorf("Tags = %+v, want only kept", counts)
	}
	rep, err := ColorsCheck(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Assigned) != 1 || rep.Assigned[0].Color != "cyan" || rep.Assigned[0].File != filepath.Join("areas", "real.md") {
		t.Errorf("assigned = %+v, want only the real area's cyan", rep.Assigned)
	}

	linked := t.TempDir()
	if err := os.Symlink(filepath.Join(root, "areas"), filepath.Join(linked, "areas")); err != nil {
		t.Fatal(err)
	}
	if counts, err := Tags(linked); err != nil || len(counts) != 0 {
		t.Errorf("linked areas folder: Tags = %+v, %v; want nothing read", counts, err)
	}
	if rep, err := ColorsCheck(linked); err != nil || len(rep.Assigned) != 0 || len(rep.Missing) != 0 {
		t.Errorf("linked areas folder: ColorsCheck = %+v, %v; want nothing read", rep, err)
	}
}

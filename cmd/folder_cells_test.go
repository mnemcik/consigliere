package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestExtractFolderSlugSingleSegment: a Folder cell that doesn't name a single
// path segment gives the row no folder.
func TestExtractFolderSlugSingleSegment(t *testing.T) {
	tests := []struct {
		input, want string
	}{
		{"..", ""},
		{"../", ""},
		{".", ""},
		{"../outside", ""},
		{"a/b", ""},
		{"/etc", ""},
		{"[x](..)", ""},
		{"[x](../)", ""},
		{"[x](a/..)", ""},
		{"[x](a/../)", ""},
		{"[x](../README.md)", ""},
		{"evil\x1b[2Jname", ""},
		{"[x](evil\x07name/)", ""},
		{"evil\u0085name", ""},
		// Characters Neutralise would replace: the printed folder would not
		// be the real one.
		{"oauth\u200bstrategy", ""},
		{"[x](oauth\u202estrategy/)", ""},
		{"bad\x9bbyte", ""},
		// The last segment of a link is still the folder, as before.
		{"[x](../../outside/)", "outside"},
		{"[x](/abs/path/slug/)", "slug"},
		{"Mixed Case Folder", "Mixed Case Folder"},
		{"plain-slug//", "plain-slug"},
		{"[alpha](alpha//)", "alpha"},
		// The link's destination, not its title or brackets.
		{`[alpha](alpha/ "Alpha project")`, "alpha"},
		{"[alpha](alpha/README.md 'T')", "alpha"},
		{"[alpha](<alpha/>)", "alpha"},
		{"[alpha]( alpha/ )", "alpha"},
		{"[x](<>)", ""},
		{"[My Project](My Project/)", "My Project"},
		{"[My Project](My Project/ \"T\")", "My Project"},
		{"[x](<my folder/)", "<my folder"},
		{"[x](Dad 'Bday' 2026/)", "Dad 'Bday' 2026"},
		{"[x](Q \"A\" B/)", "Q \"A\" B"},
		{"[x]( \"T\")", ""},
		{"[x](<a b/> \"T\")", "a b"},
		{"[x](slug/\t'T')", "slug"},
	}
	if runtime.GOOS == "windows" {
		tests = append(tests,
			struct{ input, want string }{`..\outside`, ""},
			struct{ input, want string }{`C:`, ""},
			struct{ input, want string }{`nul`, ""},
			struct{ input, want string }{`[x](a/..\..)`, ""},
		)
	} else {
		// Not a separator outside Windows: one segment named with a backslash.
		tests = append(tests, struct{ input, want string }{`a\b`, `a\b`})
	}
	for _, tt := range tests {
		if got := extractFolderSlug(tt.input); got != tt.want {
			t.Errorf("extractFolderSlug(%q) = %q, want %q", tt.input, got, tt.want)
		}
	}
}

// TestProjectsSummaryIgnoresEscapingFolder: cg status reads no README outside
// the projects folder through a crafted Folder cell.
func TestProjectsSummaryIgnoresEscapingFolder(t *testing.T) {
	dir := t.TempDir()
	projectsDir := filepath.Join(dir, "projects")
	writeStatusFile(t, projectsDir, "TODO.md", `## Active Projects

| # | Project | Status | Areas | Folder |
|---|---------|--------|-------|--------|
| 1 | Escape | In Progress | a | ../outside |
| 2 | Linked | In Progress | a | [x](../outside/..) |
| 3 | Alpha | In Progress | a | [alpha](alpha/) |
`)
	// A standing README outside the projects folder, which the rows try to reach.
	writeStatusFile(t, dir, "outside/README.md", "# Outside\n\n## Standard to Maintain\n")
	writeStatusFile(t, dir, "README.md", "# Root\n\n## Standard to Maintain\n")
	writeStatusFile(t, projectsDir, "alpha/README.md", "# Alpha\n\n## Standard to Maintain\n")

	got := projectsSummary(atPath(filepath.Join(projectsDir, "TODO.md")))
	want := "Projects: 3 total, 2 active, 1 standing"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestRunMatchNeutralisesCells: cg match prints index cells with control and
// invisible characters replaced, and a row without a folder doesn't match
// every prompt on its empty folder.
func TestRunMatchNeutralisesCells(t *testing.T) {
	dir := t.TempDir()
	writeStatusFile(t, dir, ".cg.json", `{"type": "consigliere"}`)
	writeStatusFile(t, dir, indexProjectsPath, "## Active Projects\n\n"+
		"| Project | Status | Areas | Folder |\n"+
		"|---------|--------|-------|--------|\n"+
		"| OAuth \x1b[2J Strategy | In\u202eProgress | `auth` | [oauth-strategy](oauth-strategy/) |\n"+
		"| Unrelated | Defining | `misc` | ../escape |\n")
	t.Chdir(dir)

	var runErr error
	out := captureStdout(t, func() {
		runErr = runMatch(matchCmd, []string{"continue", "the", "oauth", "strategy", "work"})
	})
	if runErr != nil {
		t.Fatal(runErr)
	}
	if strings.ContainsAny(out, "\x1b\u202e") {
		t.Errorf("output kept a control or invisible character: %q", out)
	}
	for _, want := range []string{"MATCH: OAuth ?[2J Strategy\n", "SLUG: oauth-strategy\n", "STATUS: In?Progress\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("output = %q, want it to contain %q", out, want)
		}
	}

	// The folderless row alone: no name word or area in the prompt, so no match.
	out = captureStdout(t, func() {
		runErr = runMatch(matchCmd, []string{"something", "else"})
	})
	if runErr != nil {
		t.Fatal(runErr)
	}
	if !strings.HasPrefix(out, "NO_MATCH:") {
		t.Errorf("output = %q, want NO_MATCH", out)
	}
}

// TestIndexedSlugsSkipsFolderlessRows: a row with no folder is not indexed
// under an empty slug for cg share.
func TestIndexedSlugsSkipsFolderlessRows(t *testing.T) {
	dir := t.TempDir()
	writeStatusFile(t, dir, "TODO.md", `| # | Project | Status | Areas | Folder |
|---|---------|--------|-------|--------|
| 1 | Escape | In Progress | a | ../x |
| 2 | Alpha | In Progress | a | [alpha](alpha/) |
`)
	index := filepath.Join(dir, "TODO.md")
	slugs, err := indexedSlugs(atPath(index))
	if err != nil {
		t.Fatal(err)
	}
	if slugs[""] || !slugs["alpha"] || len(slugs) != 1 {
		t.Errorf("indexedSlugs = %v, want only alpha", slugs)
	}
	if _, err := indexedProjectAt(index, ""); err == nil {
		t.Error("indexedProject(\"\") found a row, want none")
	}
}

// TestRunMatchSkipsFolderlessAndNamelessRows: a row with no folder is never a
// candidate, even when its name matches, and an empty name doesn't match
// every prompt (it scores nothing).
func TestRunMatchSkipsFolderlessAndNamelessRows(t *testing.T) {
	dir := t.TempDir()
	writeStatusFile(t, dir, ".cg.json", `{"type": "consigliere"}`)
	writeStatusFile(t, dir, indexProjectsPath, "## Active Projects\n\n"+
		"| Project | Status | Areas | Folder |\n"+
		"|---------|--------|-------|--------|\n"+
		"| Escape | In Progress | `zqother` | ../outside |\n"+
		"|  | Defining | | stub |\n"+
		"| Alpha Work | In Progress | `zqarea` | [alpha](alpha/) |\n")
	t.Chdir(dir)

	for _, tc := range []struct {
		prompt []string
		want   string
	}{
		{[]string{"continue", "escape"}, "NO_MATCH:"},
		{[]string{"anything", "at", "all"}, "NO_MATCH:"},
		{[]string{"alpha", "work", "escape"}, "MATCH: Alpha Work\nSLUG: alpha\n"},
	} {
		var runErr error
		out := captureStdout(t, func() { runErr = runMatch(matchCmd, tc.prompt) })
		if runErr != nil {
			t.Fatal(runErr)
		}
		if !strings.HasPrefix(out, tc.want) {
			t.Errorf("cg match %v = %q, want it to start with %q", tc.prompt, out, tc.want)
		}
	}
}

// TestProjectsSummaryIgnoresLinkedFolderAndReadme: cg status follows no link
// at the project folder or its README.
func TestProjectsSummaryIgnoresLinkedFolderAndReadme(t *testing.T) {
	dir := t.TempDir()
	projectsDir := filepath.Join(dir, "projects")
	writeStatusFile(t, projectsDir, "TODO.md", `| # | Project | Status | Areas | Folder |
|---|---------|--------|-------|--------|
| 1 | Linked Folder | In Progress | a | [lf](lf/) |
| 2 | Linked Readme | In Progress | a | [lr](lr/) |
| 3 | Real | In Progress | a | [real](real/) |
`)
	writeStatusFile(t, dir, "outside/README.md", "# Outside\n\n## Standard to Maintain\n")
	writeStatusFile(t, projectsDir, "real/README.md", "# Real\n\n## Standard to Maintain\n")
	if err := os.Symlink(filepath.Join(dir, "outside"), filepath.Join(projectsDir, "lf")); err != nil {
		t.Skipf("can't create a link here: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(projectsDir, "lr"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "outside", "README.md"), filepath.Join(projectsDir, "lr", "README.md")); err != nil {
		t.Fatal(err)
	}

	got := projectsSummary(atPath(filepath.Join(projectsDir, "TODO.md")))
	want := "Projects: 3 total, 2 active, 1 standing"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestHasStandingHeadingNotRegular: a README that isn't a regular file (here a
// directory, which every platform can create) never counts. It checks the
// outcome on every platform, not the regular-file check itself: reading a
// directory fails anyway. The link and FIFO tests exercise that check.
func TestHasStandingHeadingNotRegular(t *testing.T) {
	dir := t.TempDir()
	writeStatusFile(t, dir, "p/README.md/inner.md", "## Standard to Maintain\n")
	if hasStandingHeading(filepath.Join(dir, "p", "README.md")) {
		t.Error("a directory named README.md counted as a standing README")
	}
	if !hasStandingHeading(filepath.Join(dir, "p", "README.md", "inner.md")) {
		t.Error("a regular file with the heading was not read")
	}
}

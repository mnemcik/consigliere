package cmd

import (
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
		// The last segment of a link is still the folder, as before.
		{"[x](../../outside/)", "outside"},
		{"[x](/abs/path/slug/)", "slug"},
		{"Mixed Case Folder", "Mixed Case Folder"},
		{"plain-slug//", "plain-slug"},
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

	got := projectsSummary(filepath.Join(projectsDir, "TODO.md"))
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
	slugs, err := indexedSlugs(index)
	if err != nil {
		t.Fatal(err)
	}
	if slugs[""] || !slugs["alpha"] || len(slugs) != 1 {
		t.Errorf("indexedSlugs = %v, want only alpha", slugs)
	}
	if _, err := indexedProject(index, ""); err == nil {
		t.Error("indexedProject(\"\") found a row, want none")
	}
}

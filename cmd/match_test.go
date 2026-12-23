package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseProjectIndex(t *testing.T) {
	dir := t.TempDir()
	content := `# Projects & Todo List

## Active Projects

| # | Project | Status | Areas | Folder |
|---|---------|--------|-------|--------|
| 1 | OAuth Strategy | In Progress | ` + "`auth`" + ` | [oauth-strategy](oauth-strategy/) |
| 2 | Daily Tips | In Progress | ` + "`claude`" + ` | [daily-tips](daily-tips/) |
| 3 | Git Branching | Defining | ` + "`devops`" + ` | [git-branching](git-branching/) |
`

	indexPath := filepath.Join(dir, "TODO.md")
	if err := os.WriteFile(indexPath, []byte(content), 0o644); err != nil {
		t.Fatalf("cannot write index: %v", err)
	}

	projects, err := parseProjectIndex(atPath(indexPath))
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}

	if len(projects) != 3 {
		t.Fatalf("expected 3 projects, got %d", len(projects))
	}

	if projects[0].Name != "OAuth Strategy" {
		t.Errorf("expected 'OAuth Strategy', got '%s'", projects[0].Name)
	}

	if projects[0].Folder != "oauth-strategy" {
		t.Errorf("expected folder 'oauth-strategy', got '%s'", projects[0].Folder)
	}

	if projects[2].Status != "Defining" {
		t.Errorf("expected status 'Defining', got '%s'", projects[2].Status)
	}
}

func TestExtractFolderSlug(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"[oauth-strategy](oauth-strategy/)", "oauth-strategy"},
		{"[my-project](my-project/)", "my-project"},
		{"plain-slug", "plain-slug"},
		{"plain-slug/", "plain-slug"},
		{"[name](path/to/slug/)", "slug"},
		// A link may target a file inside the project folder so that editors
		// which cannot follow directory links still resolve it. Both forms
		// must yield the same slug.
		{"[my-project](my-project/README.md)", "my-project"},
		{"[name](path/to/slug/README.md)", "slug"},
		{"[my-project](my-project/todo.md)", "my-project"},
		{"[my-project](my-project/README.MD)", "my-project"},
		// No directory component: nothing to strip.
		{"[readme](README.md)", "README.md"},
		// A non-markdown suffix is a folder name, not a file.
		{"[name](path/to/v1.0)", "v1.0"},
	}

	for _, tt := range tests {
		result := extractFolderSlug(tt.input)
		if result != tt.expected {
			t.Errorf("extractFolderSlug(%q) = %q, want %q", tt.input, result, tt.expected)
		}
	}
}

func TestExtractAreaSlugs(t *testing.T) {
	result := extractAreaSlugs("`auth`, `release-eng`")
	if len(result) != 2 {
		t.Fatalf("expected 2 slugs, got %d", len(result))
	}
	if result[0] != "auth" {
		t.Errorf("expected 'auth', got '%s'", result[0])
	}
	if result[1] != "release-eng" {
		t.Errorf("expected 'release-eng', got '%s'", result[1])
	}
}

func TestTokenize(t *testing.T) {
	result := tokenize("oauth identity provider strategy")
	expected := []string{"oauth", "identity", "provider", "strategy"}
	if len(result) != len(expected) {
		t.Fatalf("expected %d tokens, got %d", len(expected), len(result))
	}
	for i, v := range expected {
		if result[i] != v {
			t.Errorf("token[%d]: expected '%s', got '%s'", i, v, result[i])
		}
	}
}

// projectRow renders a parsed project as name|status|areas|folder@section,
// so a table test can compare every field at once.
func projectRow(p *project) string {
	return p.Name + "|" + p.Status + "|" + p.Areas + "|" + p.Folder + "@" + p.Section
}

// TestParseProjectIndexColumns covers the header-aware reading: a table whose
// header names Project, Status, Areas and Folder is read by those names; any
// other table is read by position, as before.
func TestParseProjectIndexColumns(t *testing.T) {
	const hashTables = `# Projects & Todo List

## Active Projects

| # | Project | Status | Areas | Folder |
|---|---------|--------|-------|--------|
| 1 | Alpha | In Progress | ` + "`a`" + ` | [alpha](alpha/) |
| 2 | Beta | Done | ` + "`b`" + ` | [beta](beta/README.md) |

## Standing Commitments

| # | Project | Status | Areas | Folder |
|---|---------|--------|-------|--------|
| — | Weekly | In Progress | ` + "`a`" + ` | [weekly](weekly/) |
`
	const fourTables = `# Projects & Todo List

## Active Projects

| Project | Status | Areas | Folder |
|---------|--------|-------|--------|
| Alpha | In Progress | ` + "`a`" + ` | [alpha](alpha/) |
| Beta | Done | ` + "`b`" + ` | [beta](beta/README.md) |

## Standing Commitments

| Project | Status | Areas | Folder |
|---------|--------|-------|--------|
| Weekly | In Progress | ` + "`a`" + ` | [weekly](weekly/) |
`
	bothShapes := []string{
		"Alpha|In Progress|`a`|alpha@Active Projects",
		"Beta|Done|`b`|beta@Active Projects",
		"Weekly|In Progress|`a`|weekly@Standing Commitments",
	}
	crlf := func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }

	tests := []struct {
		name    string
		content string
		want    []string
	}{
		// S3: today's template shape reads as before.
		{"hash column", hashTables, bothShapes},
		// S2: no # column.
		{"no hash column", fourTables, bothShapes},
		// S8: CRLF line endings, both shapes.
		{"hash column CRLF", crlf(hashTables), bothShapes},
		{"no hash column CRLF", crlf(fourTables), bothShapes},
		// S1: reordered columns, extra ones before, between and after.
		{"reordered with extra columns", `## Active
| Folder | Priority | Project | Areas | Status | Notes |
|---|---|---|---|---|---|
| [alpha](alpha/) | high | Alpha | ` + "`a`" + ` | In Progress | x |
`, []string{"Alpha|In Progress|`a`|alpha@Active"}},
		// S1: names match case-insensitively and trimmed.
		{"lower case header", `| project |  status  | areas | folder |
|---|---|---|---|
| Alpha | Defining | a | alpha |
`, []string{"Alpha|Defining|a|alpha@"}},
		{"upper case header", `| PROJECT | STATUS | AREAS | FOLDER |
|---|---|---|---|
| Alpha | Defining | a | alpha |
`, []string{"Alpha|Defining|a|alpha@"}},
		// S4: a repeated name: the first occurrence wins.
		{"duplicate status column", `| Project | Status | Areas | Folder | Status |
|---|---|---|---|---|
| Alpha | first | a | alpha | second |
`, []string{"Alpha|first|a|alpha@"}},
		// S5: a short row under a named header is skipped; later rows read.
		{"short row skipped", `| Project | Status | Areas | Folder |
|---|---|---|---|
| Alpha | Defining | a |
| Beta | Done | b | beta |
`, []string{"Beta|Done|b|beta@"}},
		// S6: an unnamed five-column header is read by position.
		{"unnamed five columns by position", `| N | Name | State | Tags | Dir |
|---|---|---|---|---|
| 1 | Alpha | Defining | a | alpha |
`, []string{"Alpha|Defining|a|alpha@"}},
		// S6: an unnamed four-column table yields nothing, as before.
		{"unnamed four columns", `| Name | State | Tags | Dir |
|---|---|---|---|
| Alpha | Defining | a | alpha |
`, nil},
		// S6: three of the four names fall back to position.
		{"three names fall back", `| Project | Status | Areas | Dir |
|---|---|---|---|
| Alpha | Defining | a | alpha |
`, nil},
		{"three names five columns by position", `| # | Project | Status | Areas | Dir |
|---|---|---|---|---|
| 1 | Alpha | Defining | a | alpha |
`, []string{"Alpha|Defining|a|alpha@"}},
		// S7: an alignment separator, and one with fewer cells than the header.
		{"alignment separator", `| Project | Status | Areas | Folder |
|:---|---:|:---:|---|
| Alpha | Defining | a | alpha |
`, []string{"Alpha|Defining|a|alpha@"}},
		{"short separator", `| # | Project | Status | Areas | Folder | Priority |
|---|---|
| 1 | Alpha | Defining | a | alpha | high |
`, []string{"Alpha|Defining|a|alpha@"}},
		// An empty first cell written with no space (||) keeps the columns
		// in place under a named header, also with an extra column after
		// Folder; a trailing || (an empty Priority) is dropped.
		{"empty hash cell without space", `| # | Project | Status | Areas | Folder | Priority |
|---|---|---|---|---|---|
|| Alpha | Defining | a | alpha | high |
| | Beta | Done | b | beta ||
`, []string{"Alpha|Defining|a|alpha@", "Beta|Done|b|beta@"}},
		// An empty last cell written as || is dropped, as before: a row
		// whose Folder is left empty that way is too short and skipped.
		{"empty folder without space", `| # | Project | Status | Areas | Folder |
|---|---|---|---|---|
| 1 | Alpha | Defining | a ||
|| Beta | Done | b | beta |
`, []string{"Beta|Done|b|beta@"}},
		// A table read by position splits as before: the || row loses its
		// empty first cell and is skipped as short.
		{"empty first cell by position", `| N | Name | State | Tags | Dir |
|---|---|---|---|---|
|| Alpha | Defining | a | alpha |
| 2 | Beta | Done | b | beta |
`, []string{"Beta|Done|b|beta@"}},
		// S9: one file, one table with # and one without.
		{"mixed shapes", `## Active Projects

| # | Project | Status | Areas | Folder |
|---|---------|--------|-------|--------|
| 1 | Alpha | In Progress | a | [alpha](alpha/) |

## Standing Commitments

| Project | Status | Areas | Folder |
|---------|--------|-------|--------|
| Weekly | In Progress | a | [weekly](weekly/) |
`, []string{"Alpha|In Progress|a|alpha@Active Projects", "Weekly|In Progress|a|weekly@Standing Commitments"}},
		// S11: nothing to read is no projects and no error.
		{"empty file", "", nil},
		{"no table", "# Projects\n\nNothing yet.\n", nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "TODO.md")
			if err := os.WriteFile(path, []byte(tt.content), 0o644); err != nil {
				t.Fatal(err)
			}
			projects, err := parseProjectIndex(atPath(path))
			if err != nil {
				t.Fatalf("parse failed: %v", err)
			}
			got := make([]string, 0, len(projects))
			for i := range projects {
				got = append(got, projectRow(&projects[i]))
			}
			if strings.Join(got, "\n") != strings.Join(tt.want, "\n") {
				t.Errorf("rows:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(tt.want, "\n"))
			}
		})
	}
}

// captureStdout returns what fn writes to os.Stdout.
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = f
	func() {
		// Closed even when fn fails the test, so Windows can remove the
		// temp dir.
		defer func() {
			os.Stdout = old
			_ = f.Close()
		}()
		fn()
	}()
	b, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// S10: cg match reads a project index without the # column.
func TestRunMatchIndexWithoutHashColumn(t *testing.T) {
	dir := t.TempDir()
	writeStatusFile(t, dir, ".cg.json", `{"type": "consigliere"}`)
	writeStatusFile(t, dir, indexProjectsPath, `## Active Projects

| Project | Status | Areas | Folder |
|---------|--------|-------|--------|
| OAuth Strategy | In Progress | `+"`auth`"+` | [oauth-strategy](oauth-strategy/) |
| Daily Tips | Defining | `+"`claude`"+` | [daily-tips](daily-tips/) |
`)
	t.Chdir(dir)

	var runErr error
	out := captureStdout(t, func() { runErr = runMatch(matchCmd, []string{"continue", "the", "oauth", "strategy", "work"}) })
	if runErr != nil {
		t.Fatal(runErr)
	}
	if !strings.Contains(out, "MATCH: OAuth Strategy\n") || !strings.Contains(out, "SLUG: oauth-strategy\n") {
		t.Errorf("output = %q, want a MATCH for OAuth Strategy", out)
	}
}

// After --, cg match reads a prompt that starts with - as text, not as
// flags: the form /match-project runs (#410).
func TestMatchPromptStartingWithDash(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir()) // isolate the root PersistentPreRunE notice read
	dir := t.TempDir()
	writeStatusFile(t, dir, ".cg.json", `{"type": "consigliere"}`)
	writeStatusFile(t, dir, indexProjectsPath, `## Active Projects

| Project | Status | Areas | Folder |
|---------|--------|-------|--------|
| Garden | In Progress | `+"`home`"+` | [garden](garden/) |
`)
	t.Chdir(dir)

	for _, tc := range []struct{ prompt, want string }{
		{"-x garden", "MATCH: Garden\n"},
		{"--help garden", "MATCH: Garden\n"},
		{"-- garden", "MATCH: Garden\n"},
		{"--no-auto-update garden", "MATCH: Garden\n"},
		{"-h", "NO_MATCH: No project matches the prompt \"-h\"\n"},
	} {
		var stderr string
		var err error
		out := captureStdout(t, func() {
			_, stderr, err = executeRoot(t, []string{"match", "--", tc.prompt})
		})
		if err != nil {
			t.Errorf("cg match -- %q: %v (stderr %q)", tc.prompt, err, stderr)
			continue
		}
		if !strings.HasPrefix(out, tc.want) {
			t.Errorf("cg match -- %q = %q, want it to start with %q", tc.prompt, out, tc.want)
		}
	}
}

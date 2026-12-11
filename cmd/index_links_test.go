package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const linkTestIndex = `| # | Project | Status | Areas | Folder |
|---|---------|--------|-------|--------|
| 1 | OAuth Strategy | In Progress | a | [oauth-strategy](oauth-strategy/) |
`

// plantIndexLink sets up a workspace at a new folder whose projects folder
// (when folder is true) or index file is a link to a real one outside it,
// and returns the workspace folder.
func plantIndexLink(t *testing.T, folder bool) string {
	t.Helper()
	outside := t.TempDir()
	writeStatusFile(t, outside, "projects/TODO.md", linkTestIndex)
	writeStatusFile(t, outside, "projects/oauth-strategy/README.md", "# O\n\n## Standard to Maintain\n")
	dir := t.TempDir()
	writeStatusFile(t, dir, ".cg.json", `{"type": "consigliere"}`)
	target, at := filepath.Join(outside, "projects"), filepath.Join(dir, "projects")
	if !folder {
		if err := os.MkdirAll(at, 0o755); err != nil {
			t.Fatal(err)
		}
		target, at = filepath.Join(target, "TODO.md"), filepath.Join(at, "TODO.md")
	}
	if err := os.Symlink(target, at); err != nil {
		t.Skipf("can't create a link here: %v", err)
	}
	return dir
}

// TestIndexReadersFollowNoLink: cg status, cg match and cg share read no
// project index through a link at the projects folder or at the index file.
func TestIndexReadersFollowNoLink(t *testing.T) {
	for _, folder := range []bool{true, false} {
		name := "index file"
		if folder {
			name = "projects folder"
		}
		t.Run(name, func(t *testing.T) {
			dir := plantIndexLink(t, folder)
			if _, err := parseProjectIndex(dir, indexProjectsPath); err == nil {
				t.Error("parseProjectIndex read the index through a link")
			}
			if got := projectsSummary(dir, indexProjectsPath); got != "Projects: 0" {
				t.Errorf("projectsSummary = %q, want %q", got, "Projects: 0")
			}
			if _, err := indexedSlugs(dir, indexProjectsPath); err == nil {
				t.Error("indexedSlugs read the index through a link")
			}
			if _, err := indexedProject(dir, indexProjectsPath, "oauth-strategy"); err == nil {
				t.Error("indexedProject read the index through a link")
			}

			t.Chdir(dir)
			var runErr error
			out := captureStdout(t, func() { runErr = runMatch(matchCmd, []string{"oauth", "strategy"}) })
			if runErr != nil {
				t.Fatal(runErr)
			}
			if !strings.HasPrefix(out, "NO_MATCH: Project index not found or empty.") {
				t.Errorf("cg match output = %q, want NO_MATCH", out)
			}
		})
	}
}

// TestIndexReadersReadRealIndex: the same index in real folders is read.
func TestIndexReadersReadRealIndex(t *testing.T) {
	dir := t.TempDir()
	writeStatusFile(t, dir, indexProjectsPath, linkTestIndex)
	writeStatusFile(t, dir, "projects/oauth-strategy/README.md", "# O\n\n## Standard to Maintain\n")
	if got, want := projectsSummary(dir, indexProjectsPath), "Projects: 1 total, 0 active, 1 standing"; got != want {
		t.Errorf("projectsSummary = %q, want %q", got, want)
	}
	if p, err := indexedProject(dir, indexProjectsPath, "oauth-strategy"); err != nil || p.Status != "In Progress" {
		t.Errorf("indexedProject = %+v, %v", p, err)
	}
}

// TestIndexReadersStayInsideWorkspace: an indexes.projects path in .cg.json
// that leaves the workspace is not read by cg status, cg match or cg share,
// even when the file it names exists.
func TestIndexReadersStayInsideWorkspace(t *testing.T) {
	parent := t.TempDir()
	writeStatusFile(t, parent, "outside/TODO.md", linkTestIndex)
	dir := filepath.Join(parent, "ws")
	for _, rel := range []string{"../outside/TODO.md", filepath.Join(parent, "outside", "TODO.md")} {
		t.Run(rel, func(t *testing.T) {
			cfg, err := json.Marshal(map[string]any{"type": "consigliere", "indexes": map[string]string{"projects": rel}})
			if err != nil {
				t.Fatal(err)
			}
			writeStatusFile(t, dir, ".cg.json", string(cfg))
			if _, err := parseProjectIndex(dir, rel); err == nil {
				t.Error("parseProjectIndex read an index outside the workspace")
			}
			if got := projectsSummary(dir, rel); got != "Projects: 0" {
				t.Errorf("projectsSummary = %q, want %q", got, "Projects: 0")
			}
			if _, err := indexedSlugs(dir, filepath.ToSlash(rel)); err == nil {
				t.Error("indexedSlugs read an index outside the workspace")
			}
			t.Chdir(dir)
			var runErr error
			out := captureStdout(t, func() { runErr = runMatch(matchCmd, []string{"oauth", "strategy"}) })
			if runErr != nil {
				t.Fatal(runErr)
			}
			if !strings.HasPrefix(out, "NO_MATCH: Project index not found or empty.") {
				t.Errorf("cg match output = %q, want NO_MATCH", out)
			}
		})
	}
}

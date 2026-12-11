package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fallbackIndex = `| Project | Status | Areas | Folder |
|---------|--------|-------|--------|
| OAuth Strategy | In Progress | a | [oauth-strategy](oauth-strategy/) |
| OAuth Rollout | Defining | a | [oauth-rollout](oauth-rollout/) |
| Notes | Done | a | |
`

func runMatchIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	t.Chdir(dir)
	var runErr error
	out := captureStdout(t, func() { runErr = runMatch(matchCmd, args) })
	if runErr != nil {
		t.Fatal(runErr)
	}
	return out
}

// TestRunMatchAmbiguousPrintsReadmeHead: on AMBIGUOUS, each candidate's
// README follows its CANDIDATE line, at most ten lines, each prefixed and
// neutralised, so the /match-project fallback reads no file itself.
func TestRunMatchAmbiguousPrintsReadmeHead(t *testing.T) {
	dir := t.TempDir()
	writeStatusFile(t, dir, ".cg.json", `{"type": "consigliere"}`)
	writeStatusFile(t, dir, indexProjectsPath, fallbackIndex)
	var long strings.Builder
	long.WriteString("# OAuth Strategy\r\n")
	for i := 2; i <= 12; i++ {
		long.WriteString("line\x1b[2J\r\n")
	}
	writeStatusFile(t, dir, "projects/oauth-strategy/README.md", long.String())

	out := runMatchIn(t, dir, "oauth")
	if !strings.HasPrefix(out, "AMBIGUOUS: 2 candidates\n") {
		t.Fatalf("output = %q, want AMBIGUOUS first", out)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	readme := 0
	for _, l := range lines {
		if strings.HasPrefix(l, "README: ") {
			readme++
			if strings.ContainsAny(l, "\x1b\r") {
				t.Errorf("README line not neutralised: %q", l)
			}
		}
	}
	if readme != readmeHeadLines {
		t.Errorf("got %d README lines, want %d:\n%s", readme, readmeHeadLines, out)
	}
	if !strings.Contains(out, "CANDIDATE: OAuth Strategy | SLUG: oauth-strategy | PATH: projects/oauth-strategy/ | STATUS: In Progress\nREADME: # OAuth Strategy\n") {
		t.Errorf("README lines don't follow their CANDIDATE line:\n%s", out)
	}
}

// TestReadmeHeadCutsLongLines: a README line longer than readmeLineRunes is
// cut at that many characters, counted in runes.
func TestReadmeHeadCutsLongLines(t *testing.T) {
	dir := t.TempDir()
	writeStatusFile(t, dir, "projects/p/README.md", strings.Repeat("é", 500)+"\nshort\x9b\n")
	got := readmeHead(dir, "p")
	if len(got) != 2 || got[0] != strings.Repeat("é", readmeLineRunes) || got[1] != "short?" {
		t.Errorf("readmeHead = %q, want the long line cut and the invalid byte as ?", got)
	}
}

// TestReadmeHeadKeepsLinesAfterOversizedLine: a line longer than bufio's
// default 64 KB token limit is cut like any other, and the lines after it are
// still read; a last line without a newline and an empty line are kept.
func TestReadmeHeadKeepsLinesAfterOversizedLine(t *testing.T) {
	dir := t.TempDir()
	writeStatusFile(t, dir, "projects/p/README.md", strings.Repeat("x", 70000)+"\r\n\nsecond\nlast")
	got := readmeHead(dir, "p")
	want := []string{strings.Repeat("x", readmeLineRunes), "", "second", "last"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("readmeHead = %q, want %q", got, want)
	}
}

// TestRunMatchAmbiguousFollowsNoReadmeLink: a README that is a link prints
// no README lines.
func TestRunMatchAmbiguousFollowsNoReadmeLink(t *testing.T) {
	dir := t.TempDir()
	writeStatusFile(t, dir, ".cg.json", `{"type": "consigliere"}`)
	writeStatusFile(t, dir, indexProjectsPath, fallbackIndex)
	writeStatusFile(t, dir, "outside.md", "planted text\n")
	if err := os.MkdirAll(filepath.Join(dir, "projects", "oauth-strategy"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "outside.md"), filepath.Join(dir, "projects", "oauth-strategy", "README.md")); err != nil {
		t.Skipf("can't create a link here: %v", err)
	}
	out := runMatchIn(t, dir, "oauth")
	if strings.Contains(out, "README:") || strings.Contains(out, "planted") {
		t.Errorf("a linked README was read:\n%s", out)
	}
}

// TestRunMatchNoMatchListsProjects: on NO_MATCH with the index read, every
// row with a folder follows as a PROJECT line, so the fallback can match by
// meaning without reading the index.
func TestRunMatchNoMatchListsProjects(t *testing.T) {
	dir := t.TempDir()
	writeStatusFile(t, dir, ".cg.json", `{"type": "consigliere"}`)
	writeStatusFile(t, dir, indexProjectsPath, fallbackIndex)
	out := runMatchIn(t, dir, "zzz", "qqq")
	want := "NO_MATCH: No project matches the prompt \"zzz qqq\"\n" +
		"PROJECT: OAuth Strategy | SLUG: oauth-strategy | PATH: projects/oauth-strategy/ | STATUS: In Progress\n" +
		"PROJECT: OAuth Rollout | SLUG: oauth-rollout | PATH: projects/oauth-rollout/ | STATUS: Defining\n"
	if out != want {
		t.Errorf("output =\n%s\nwant\n%s", out, want)
	}
}

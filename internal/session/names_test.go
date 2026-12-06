package session

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// #343 T1, N3, Q4: the name rule, run on every platform.
func TestValidName(t *testing.T) {
	long := strings.Repeat("a", 64)
	cases := map[string]bool{
		"api-gateway": true, "a": true, "0": true, "v1.2": true, "a_b": true, "a..b": true,
		long:       true,
		long + "a": false, // 65 bytes
		"":         false,
		"Api":      false, "API": false,
		".a": false, "_a": false, "-a": false,
		"a.": false, "a..": false,
		"a b": false, " a": false, "a ": false,
		"a/b": false, `a\b`: false, "a:b": false, "..": false, ".": false,
		"a\x1b[2J": false, "a\x00": false, "a\t": false, "a\n": false, "a\x7f": false,
		"p\u200bq": false, "café": false,
		"nul": false, "com1": false, "lpt9": false, "con.txt": false, "aux.tar.gz": false, "prn": false,
		"com0": true, "console": true, "nul-x": true, "connect.md": true,
		"a,b": false,
	}
	for in, want := range cases {
		if got := ValidName(in); got != want {
			t.Errorf("ValidName(%q) = %v, want %v", in, got, want)
		}
	}
}

// #343 T1, decision 2: the joined area list form only.
func TestValidAreaList(t *testing.T) {
	cases := map[string]bool{
		"platform": true, "platform,billing": true, "a,b,c": true,
		"": false, "a,": false, ",a": false, "a,,b": false, "a, b": false, "a ,b": false,
		"a,B": false, "a,nul": false, "a;b": false,
	}
	for in, want := range cases {
		if got := ValidAreaList(in); got != want {
			t.Errorf("ValidAreaList(%q) = %v, want %v", in, got, want)
		}
	}
}

// #343 N1: WriteContext refuses a claim that breaks the rule before it creates
// the directory or takes the lock; the error names the field and the rule,
// with the value neutralised.
func TestWriteContextRefusesNonNames(t *testing.T) {
	for name, c := range map[string]Claim{
		"upper-case project": {Area: "a", Project: "MyProject"},
		"escape in project":  {Area: "a", Project: "p\x1b[2J"},
		"path in project":    {Area: "a", Project: "../x"},
		"spaced area list":   {Area: "a, b", Project: "p"},
		"empty area element": {Area: "a,,b", Project: "p"},
		"device area":        {Area: "nul", Project: "p"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			err := WriteContext(root, "s1", c)
			if err == nil {
				t.Fatal("WriteContext accepted the claim")
			}
			field := "project"
			if ValidName(c.Project) {
				field = "area"
			}
			if !strings.HasPrefix(err.Error(), "invalid "+field+" ") || !strings.Contains(err.Error(), "lower-case") ||
				strings.ContainsAny(err.Error(), "\x1b") {
				t.Errorf("error = %q", err)
			}
			if _, serr := os.Stat(ContextDir(root)); !errors.Is(serr, fs.ErrNotExist) {
				t.Errorf("session-context directory created after a refusal: %v", serr)
			}
		})
	}
}

// #343 N1: a refusal leaves an existing badge unchanged.
func TestWriteContextRefusalKeepsBadge(t *testing.T) {
	root := t.TempDir()
	if err := WriteContext(root, "s1", Claim{Area: "a,b", Project: "p"}); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(ContextFile(root, "s1"))
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteContext(root, "s1", Claim{Area: "a", Project: "P"}); err == nil {
		t.Fatal("WriteContext accepted an upper-case project")
	}
	after, err := os.ReadFile(ContextFile(root, "s1"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("badge changed:\n%s\n→\n%s", before, after)
	}
}

// #343 X1, X2, X4: existence by exact directory entry, per name.
func TestMissingNames(t *testing.T) {
	ws := t.TempDir()
	mk := func(rel string, dir bool) {
		t.Helper()
		p := filepath.Join(ws, filepath.FromSlash(rel))
		if dir {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			return
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("# x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// No projects/ or areas/ at all: every name is missing, no error (X4).
	project, areas := MissingNames(ws, Claim{Area: "a,b", Project: "p"})
	if !project || !reflect.DeepEqual(areas, []string{"a", "b"}) {
		t.Errorf("empty workspace: project %v, areas %v", project, areas)
	}

	mk("projects/p", true)
	mk("projects/file-not-dir", false)
	mk("projects/Upper", true)
	mk("areas/a.md", false)
	mk("areas/dir.md", true)
	mk("areas/Cased.md", false)

	cases := []struct {
		name        string
		c           Claim
		wantProject bool
		wantAreas   []string
	}{
		{"both exist", Claim{Area: "a", Project: "p"}, false, nil},
		{"one area missing", Claim{Area: "a,b", Project: "p"}, false, []string{"b"}},
		{"repeated missing area reported once", Claim{Area: "b,a,b", Project: "p"}, false, []string{"b"}},
		{"project missing", Claim{Area: "a", Project: "q"}, true, nil},
		{"project is a file", Claim{Area: "a", Project: "file-not-dir"}, true, nil},
		{"area is a directory", Claim{Area: "dir", Project: "p"}, false, []string{"dir"}},
		// A differently cased entry doesn't count, also on case-insensitive
		// file systems (macOS, Windows), where stat'ing the name would find it.
		{"differently cased project", Claim{Area: "a", Project: "upper"}, true, nil},
		{"differently cased area", Claim{Area: "cased", Project: "p"}, false, []string{"cased"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			project, areas := MissingNames(ws, tc.c)
			if project != tc.wantProject || !reflect.DeepEqual(areas, tc.wantAreas) {
				t.Errorf("MissingNames(%+v) = %v, %v; want %v, %v", tc.c, project, areas, tc.wantProject, tc.wantAreas)
			}
		})
	}
}

// #343 X1: an entry that is a link counts by what it points to.
func TestMissingNamesFollowsLinks(t *testing.T) {
	ws := t.TempDir()
	target := t.TempDir()
	if err := os.MkdirAll(filepath.Join(ws, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(ws, "projects", "linked")); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("creating symlinks needs privileges on Windows:", err)
		}
		t.Fatal(err)
	}
	if project, _ := MissingNames(ws, Claim{Area: "a", Project: "linked"}); project {
		t.Error("a link to a directory doesn't count as the project folder")
	}
}

// #343 X3: a project folder that exists only in another worktree of the
// workspace counts, from either checkout.
func TestMissingNamesOtherWorktree(t *testing.T) {
	mainWS, linkedWS := pausedWorktreeRepo(t, "") // projects/p only in the linked worktree
	for from, ws := range map[string]string{"main": mainWS, "linked": linkedWS} {
		if project, _ := MissingNames(ws, Claim{Area: "a", Project: "p"}); project {
			t.Errorf("from %s: project p reported missing", from)
		}
	}
	if project, _ := MissingNames(mainWS, Claim{Area: "a", Project: "q"}); !project {
		t.Error("project q, in no checkout, not reported missing")
	}
}

package extension

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// #440 C6: an undone run also gives back a file that is a link, inside the
// workspace or leading outside, and to nothing.
func TestRestoreGivesLinksBack(t *testing.T) {
	outside := putFile(t, t.TempDir(), "x", "theirs\n")
	for name, target := range map[string]string{"inside": "real", "outside": outside, "nothing": "none"} {
		for _, how := range []string{"own", "plain", "if touched"} {
			own := how == "own"
			if name == "outside" && !own {
				continue // only a hook file may lead outside
			}
			root := t.TempDir()
			putFile(t, root, "d/real", "real\n")
			putLink(t, target, root, "d/link")
			before := tree(t, root)
			snap := newSnapshot(root)
			remove, write := removeFile, writeFileMode
			var err error
			switch how {
			case "own":
				remove, write = removeOwnFile, writeOwnFile
				err = snap.captureOwn("d/link")
			case "plain":
				err = snap.capture(filepath.Join(root, "d", "link"))
			default:
				err = snap.captureIfTouched(filepath.Join(root, "d", "link"))
				snap.touch(filepath.Join(root, "d", "link"))
			}
			if err != nil {
				t.Fatal(err)
			}
			for step, change := range map[string]func() error{
				"written": func() error { return write(root, "d/link", []byte("new\n"), 0o600) },
				"removed": func() error { return remove(root, "d/link") },
				"both": func() error {
					if err := remove(root, "d/link"); err != nil {
						return err
					}
					return write(root, "d/link", []byte("new\n"), 0o600)
				},
				"nothing": func() error { return nil },
			} {
				if err := change(); err != nil {
					t.Fatalf("%s, %s, %s: %v", name, how, step, err)
				}
				snap.restore()
				if got, err := os.Readlink(filepath.Join(root, "d", "link")); err != nil || got != target {
					t.Errorf("%s, %s, %s: link to %q (%v), want %q", name, how, step, got, err, target)
				}
				if got := tree(t, root); !sameTree(got, before) {
					t.Errorf("%s, %s, %s: %v, want %v", name, how, step, got, before)
				}
			}
			if got, err := os.ReadFile(outside); err != nil || string(got) != "theirs\n" { //nolint:gosec // a test's own file
				t.Errorf("the file outside: %q, %v", got, err)
			}
		}
	}
}

func sameTree(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for p, body := range a {
		if got, ok := b[p]; !ok || got != body {
			return false
		}
	}
	return true
}

// A captured file that is still as it was isn't written again.
func TestRestoreLeavesUnchangedFilesAlone(t *testing.T) {
	root := t.TempDir()
	p := putFile(t, root, "a", "same\n")
	snap := newSnapshot(root)
	if err := snap.capture(p); err != nil {
		t.Fatal(err)
	}
	writes := 0
	AfterWrite = func(string) error { writes++; return nil }
	t.Cleanup(func() { AfterWrite = nil })
	snap.restore()
	if writes != 0 {
		t.Errorf("%d writes", writes)
	}
}

// Only a complete block gets new markers, and a marker of an extension whose
// name contains the old one stays.
func TestRenameMarkersOnlyTheirOwn(t *testing.T) {
	root := t.TempDir()
	const others = "<!-- ext:tool-kit:section:start=rules -->\nx\n<!-- ext:tool-kit:section:end=rules -->\n" +
		"<!-- ext:my-tool:section:start=rules -->\nx\n<!-- ext:my-tool:section:end=rules -->\n" +
		"<!-- ext:tool:section:start=rules-2 -->\nmine\n"
	block := func(name string) string {
		return "<!-- ext:" + name + ":section:start=rules -->\nx\n<!-- ext:" + name + ":section:end=rules -->\n"
	}
	p := putFile(t, root, claudeMDName, others+block("tool")+"between\n"+block("tool"))
	l := &Ledger{Name: "cg-tool", was: "tool", ClaudeMDSections: []string{"rules", "rules-2"},
		IndexRows: []LedgerIndexRow{{File: "notes/INDEX.md", Marker: "ext:tool:index"}, {File: "notes/INDEX.md", Marker: "ext:someone:index"}}}
	for range 2 {
		if err := renameMarkers(root, l); err != nil {
			t.Fatal(err)
		}
		if got, want := readText(t, p), others+block("cg-tool")+"between\n"+block("cg-tool"); got != want {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
	}
	if l.IndexRows[0].Marker != "ext:cg-tool:index" || l.IndexRows[1].Marker != "ext:someone:index" {
		t.Errorf("index rows %v", l.IndexRows)
	}
}

// C7: which ledgers count as left over.
func TestRemoveLeftoverLedgers(t *testing.T) {
	folder := gitx.NewRepo(t.TempDir())
	cg, other := gitx.NewRepo(CgRepository()), gitx.NewRepo("https://git.example.com/x/y")
	for _, tc := range []struct {
		name      string
		installed []workspace.ExtensionRef
		gone      bool
	}{
		{"cg's own", []workspace.ExtensionRef{{Name: "cg-tool", Repo: cg}}, true},
		{"from a folder", []workspace.ExtensionRef{{Name: "cg-tool", Repo: folder}}, true},
		{"from elsewhere", []workspace.ExtensionRef{{Name: "cg-tool", Repo: other}}, false},
		{"tool is installed", []workspace.ExtensionRef{{Name: "cg-tool", Repo: cg}, {Name: "tool", Repo: other}}, false},
		{"another extension", []workspace.ExtensionRef{{Name: "cg-tools", Repo: cg}}, false},
		{"none", nil, false},
	} {
		root := t.TempDir()
		p := putFile(t, root, ".cg/ext/tool.json", `{"name": "tool", "version": "1.0.0"}`)
		if left, err := RemoveLeftoverLedgers(root, tc.installed); err != nil || len(left) > 0 {
			t.Fatal(left, err)
		}
		if _, err := os.Stat(p); os.IsNotExist(err) != tc.gone {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}

// What a hook link outside the workspace leads to is never read, and so can't
// end up in the workspace when the link can't be made again.
func TestSnapshotReadsNothingThroughAHookLink(t *testing.T) {
	root := t.TempDir()
	putLink(t, putFile(t, t.TempDir(), "x", "theirs\n"), root, "hooks/x.sh")
	snap := newSnapshot(root)
	if err := snap.captureOwn("hooks/x.sh"); err != nil {
		t.Fatal(err)
	}
	if f := snap.files[0]; f.data != nil || f.existed {
		t.Errorf("read %q through the link", f.data)
	}
}

// A hook that became a link to the same bytes during the run is put back as a file.
func TestRestoreReplacesALinkToTheSameContent(t *testing.T) {
	// Links have mode 0755 on macOS, as hooks do, and 0777 on Linux.
	for _, mode := range []os.FileMode{0o600, 0o755, 0o777} {
		root := t.TempDir()
		p := putFile(t, root, "hooks/x.sh", "same\n")
		if err := os.Chmod(p, mode); err != nil {
			t.Fatal(err)
		}
		snap := newSnapshot(root)
		if err := snap.captureOwn("hooks/x.sh"); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		putLink(t, putFile(t, t.TempDir(), "x", "same\n"), root, "hooks/x.sh")
		if left := snap.restore(); len(left) != 0 {
			t.Errorf("%v: not put back: %v", mode, left)
		}
		if info, err := os.Lstat(p); err != nil || !info.Mode().IsRegular() {
			t.Errorf("%v: still a link: %v, %v", mode, info, err)
		}
	}
}

// The error of a failed run names what couldn't be put back.
func TestUndoNamesWhatIsLeft(t *testing.T) {
	root := t.TempDir()
	snap := newSnapshot(root)
	for _, rel := range []string{"hooks/a.sh", "hooks/b.sh"} {
		p := putFile(t, root, rel, "old\n")
		if err := snap.captureOwn(rel); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := snap.captureOwn("hooks/new.sh"); err != nil {
		t.Fatal(err)
	}
	putFile(t, root, "hooks/new.sh", "new\n")
	full := errors.New("disk full")
	AfterWrite = func(rel string) error {
		if rel != "hooks/b.sh" {
			return full
		}
		return nil
	}
	t.Cleanup(func() { AfterWrite = nil })
	first := errors.New("first")
	err := (&Undo{snap: snap}).Restore(first)
	if !errors.Is(err, first) || !strings.Contains(err.Error(), "that are new: hooks/new.sh (new), hooks/a.sh") || strings.Contains(err.Error(), "b.sh") {
		t.Errorf("error %v", err)
	}
	if err := (&Undo{}).Restore(first); !errors.Is(err, first) || err.Error() != "first" {
		t.Errorf("nothing to undo: %v", err)
	}
}

// Only a ledger of the old name is deleted, not whatever a cloned repository
// has at that place.
func TestLeftoverThatIsNoLedgerStays(t *testing.T) {
	installed := []workspace.ExtensionRef{{Name: "cg-tool", Repo: gitx.NewRepo(CgRepository())}}
	stays := func(what, root, file string) {
		t.Helper()
		left, err := RemoveLeftoverLedgers(root, installed)
		if err != nil || len(left) != 1 || !strings.Contains(left[0], ".cg/ext/tool.json stays") {
			t.Errorf("%s: %q, %v", what, left, err)
		}
		if _, err := os.Lstat(file); err != nil {
			t.Errorf("%s: %v", what, err)
		}
	}
	for _, body := range []string{"{}", "notes", `{"name": "other", "version": "1.0.0"}`, `{"name": "tool", "notes": ["../x"]}`} {
		root := t.TempDir()
		stays(body, root, putFile(t, root, ".cg/ext/tool.json", body))
	}
	const good = `{"name": "tool", "version": "1.0.0"}`
	root, away := t.TempDir(), t.TempDir()
	file := putFile(t, away, "tool.json", good)
	putLink(t, away, root, ".cg/ext")
	stays("a folder outside", root, file)
	root = t.TempDir()
	putLink(t, putFile(t, root, ".git/tool.json", good), root, ".cg/ext/tool.json")
	stays("a link into .git", root, filepath.Join(root, ".git", "tool.json"))
}

package extension

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func putFile(t *testing.T, root, rel, body string) string {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func putLink(t *testing.T, target, root, rel string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, p); err != nil {
		t.Skipf("can't create a link here: %v", err)
	}
}

// tree lists what is under dir, with each file's content.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if d != nil && d.Name() == "maintenance.lock" {
			return nil // git commit starts maintenance in the background, which removes its lock at any time
		}
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			b, err := os.ReadFile(p) //nolint:gosec // a test's own temp dir
			if err != nil {
				return err
			}
			out[p] = string(b)
		} else {
			out[p] = d.Type().String()
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func oneHookManifest() *Manifest {
	return &Manifest{Manifest: 1, Name: "demo", Version: "1.0.0", Description: "d", Contributes: Contributions{
		Hooks:    []HookContribution{{Event: "Stop", Wrapper: "hooks/x.sh", Command: "cg-demo"}},
		GitHooks: []GitHookContribution{{Hook: "post-commit", Script: "git-hooks/y.sh"}},
	}}
}

func noteManifest(name string, dests ...string) *Manifest {
	m := &Manifest{Manifest: 2, Name: name, Version: "1.0.0", Description: "d"}
	for _, d := range dests {
		m.Contributes.Notes = append(m.Contributes.Notes, CopyContribution{Src: "n.md", Dest: d})
	}
	return m
}

// A hook or git-hook script isn't installed where a link is, or in a folder
// that leads outside the workspace, and nothing is written.
func TestApplyRefusesLinkedHookDestinations(t *testing.T) {
	for _, tt := range []struct {
		name, at, to string // to: below the outside folder, or "ws:" for the workspace
		want         string
	}{
		{"wrapper", ".claude/hooks/demo-x.sh", "file", "is a symbolic link"},
		{"wrapper to nothing", ".claude/hooks/demo-x.sh", "missing", "is a symbolic link"},
		{"wrapper to another in the workspace", ".claude/hooks/demo-x.sh", "ws:.claude/hooks/other-x.sh", "is a symbolic link"},
		{"script", ".cg/git-hooks/post-commit.d/demo-y.sh", "file", "is a symbolic link"},
		{"hooks folder", ".claude/hooks", "", "outside the workspace"},
		{".claude", ".claude", "", "outside the workspace"},
		{"hooks folder to nothing", ".claude/hooks", "missing", "points nowhere"},
		{"git-hooks folder", ".cg/git-hooks", "", "outside the workspace"},
		{"one git hook's folder", ".cg/git-hooks/post-commit.d", "", "outside the workspace"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root, outside := t.TempDir(), t.TempDir()
			putFile(t, outside, "file", "mine\n")
			to := filepath.Join(outside, tt.to)
			if rel, ok := strings.CutPrefix(tt.to, "ws:"); ok {
				to = putFile(t, root, rel, "mine\n")
			}
			putLink(t, to, root, tt.at)
			before, beforeOut := tree(t, root), tree(t, outside)
			m := oneHookManifest()
			_, err := Apply(root, makeClone(t, m), m)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
			if got := tree(t, root); !reflect.DeepEqual(got, before) {
				t.Errorf("workspace changed: %v, was %v", got, before)
			}
			if got := tree(t, outside); !reflect.DeepEqual(got, beforeOut) {
				t.Errorf("outside changed: %v, was %v", got, beforeOut)
			}
		})
	}
}

// A hooks folder that links to another one in the workspace works, and so does
// a CLAUDE.md that is a link.
func TestApplyThroughLinksInTheWorkspace(t *testing.T) {
	root := t.TempDir()
	putFile(t, root, "shared/hooks/keep", "")
	putFile(t, root, "AGENTS.md", "# Agents\n")
	putLink(t, filepath.Join("..", "shared", "hooks"), root, ".claude/hooks")
	putLink(t, "AGENTS.md", root, claudeMDName)
	m := oneHookManifest()
	m.Contributes.ClaudeMDSections = []SectionContribution{{ID: "s", Path: "s.md"}}
	if _, err := Apply(root, makeClone(t, m), m); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "shared", "hooks", "demo-x.sh")); err != nil {
		t.Error(err)
	}
	if got := tree(t, root)[filepath.Join(root, "AGENTS.md")]; !strings.Contains(got, "BODY:s") {
		t.Errorf("section not in the linked file:\n%s", got)
	}
}

func TestApplyRefusesAHookOverADirectory(t *testing.T) {
	root := t.TempDir()
	putFile(t, root, ".claude/hooks/demo-x.sh/f", "")
	m := oneHookManifest()
	if _, err := Apply(root, makeClone(t, m), m); err == nil || !strings.Contains(err.Error(), "isn't a regular file") {
		t.Errorf("err = %v", err)
	}
}

// The write itself doesn't rely on the check: it replaces a link at the file,
// and fails when the folder leads outside.
func TestWriteOwnFileStaysInTheWorkspace(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	target := putFile(t, root, "target", "mine\n")
	src := putFile(t, root, "src", "new\n")
	putLink(t, target, root, "hooks/x.sh")
	if err := copyExecutable(src, root, "hooks/x.sh"); err != nil {
		t.Fatal(err)
	}
	if got := tree(t, root); got[target] != "mine\n" || got[filepath.Join(root, "hooks", "x.sh")] != "new\n" {
		t.Errorf("got %v", got)
	}
	putLink(t, outside, root, "out")
	if err := copyExecutable(src, root, "out/x.sh"); err == nil || len(tree(t, outside)) != 1 {
		t.Errorf("err = %v, outside: %v", err, tree(t, outside))
	}
	// A link given by its full path works when it stays inside.
	putFile(t, root, "real/keep", "")
	putLink(t, filepath.Join(root, "real"), root, "full")
	if err := copyExecutable(src, root, "full/sub/x.sh"); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(root, "real", "sub", "x.sh")); err != nil {
		t.Error(err)
	}
}

// A failed apply gives a hook back the content and mode it had.
func TestApplyRestoresHooks(t *testing.T) {
	root := t.TempDir()
	hook := putFile(t, root, ".claude/hooks/demo-x.sh", "old\n")
	putFile(t, root, ".claude/settings.json", "not json")
	m := oneHookManifest()
	if _, err := Apply(root, makeClone(t, m), m); err == nil {
		t.Fatal("applied with broken settings")
	}
	if got := tree(t, root)[hook]; got != "old\n" {
		t.Errorf("hook is %q", got)
	}
	if info, err := os.Stat(hook); err != nil || (runtime.GOOS != osWindows && info.Mode().Perm() != 0o600) {
		t.Errorf("mode %v (%v)", info.Mode(), err)
	}
}

// Rollback doesn't follow a hooks folder that leads outside by then.
func TestRestoreHooksStaysInTheWorkspace(t *testing.T) {
	for _, existed := range []bool{true, false} {
		root, outside := t.TempDir(), t.TempDir()
		const rel = "hooks/x.sh"
		putFile(t, root, "hooks/keep", "")
		if existed {
			putFile(t, root, rel, "old\n")
		}
		snap := newSnapshot(root)
		if err := snap.captureOwn(rel); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(root, "hooks")); err != nil {
			t.Fatal(err)
		}
		mine := putFile(t, outside, "x.sh", "mine\n")
		putLink(t, outside, root, "hooks")
		snap.restore()
		if got := tree(t, outside); len(got) != 2 || got[mine] != "mine\n" {
			t.Errorf("existed %v: outside is now %v", existed, got)
		}
	}
	// Inside, a hook the run wrote goes.
	root := t.TempDir()
	snap := newSnapshot(root)
	if err := snap.captureOwn("hooks/x.sh"); err != nil {
		t.Fatal(err)
	}
	p := putFile(t, root, "hooks/x.sh", "new\n")
	snap.restore()
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Errorf("the new hook is still there: %v", err)
	}
}

// An extension's own record of a path in another case exempts it only where
// that is the same file.
func TestCheckFilesOwnRecordInAnotherCase(t *testing.T) {
	root := t.TempDir()
	putFile(t, root, "notes/x.md", "")
	recorded := map[string]InstallPaths{"a": {name: "a", copies: []string{"notes/x.md"}}, "b": {name: "b", copies: []string{"notes/X.md"}}}
	want := 1
	if _, err := os.Stat(filepath.Join(root, "notes", "X.md")); err == nil {
		want = 0 // this file system ignores case
	}
	if got := CheckFiles(root, recorded, []*Manifest{noteManifest("b", "notes/x.md")}, nil, nil); len(got) != want {
		t.Errorf("got %+v, want %d", got, want)
	}
}

// Removing an extension leaves another's file, but not one whose name merely
// looks the same on some file systems.
func TestKeepOthersCopiesInAnotherCase(t *testing.T) {
	root := t.TempDir()
	putFile(t, root, "notes/x.md", "")
	putFile(t, root, "notes/a1.md", "")
	putLink(t, "notes", root, "docs")
	want := []string{"docs/a1.md"}
	if _, err := os.Stat(filepath.Join(root, "notes", "X.md")); err == nil {
		want = []string{"notes/x.md", "docs/a1.md"} // this file system ignores case
	}
	l := &Ledger{Name: "b", Notes: []string{"notes/x.md", "docs/a1.md", "notes/gone.md"}}
	report := &SkillReport{}
	KeepOthersFiles(root, l, map[string]InstallPaths{"a": {name: "a", copies: []string{"notes/X.md", "notes/a1.md", "notes/Gone.md"}}}, report)
	kept := report.KeptFiles
	got := make([]string, 0, len(kept))
	for _, k := range kept {
		got = append(got, k.Path)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("kept %v, want %v", got, want)
	}
}

func BenchmarkCheckFiles(b *testing.B) {
	root := b.TempDir()
	recorded := map[string]InstallPaths{}
	ms := make([]*Manifest, 0, 20)
	for i := range 20 {
		name := fmt.Sprintf("e%d", i)
		dests := append(make([]string, 0, 31), fmt.Sprintf("notes/%s/new.md", name))
		for j := range 30 {
			dests = append(dests, fmt.Sprintf("notes/%s/n%d.md", name, j))
			p := filepath.Join(root, filepath.FromSlash(dests[j+1]))
			if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
				b.Fatal(err)
			}
			if err := os.WriteFile(p, nil, 0o600); err != nil {
				b.Fatal(err)
			}
		}
		recorded[name] = InstallPaths{name: name, copies: dests[1:]}
		ms = append(ms, noteManifest(name, dests...))
	}
	for b.Loop() {
		if got := CheckFiles(root, recorded, ms, nil, nil); len(got) != 0 {
			b.Fatal(got)
		}
	}
}

func TestResolvePath(t *testing.T) {
	root := t.TempDir()
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	putFile(t, root, "a/b/f", "")
	putLink(t, filepath.Join("a", "b"), root, "rel")
	putLink(t, filepath.Join(root, "gone", "x"), root, "dangling")
	putLink(t, filepath.Join("..", "up"), root, "a/b/back")
	putLink(t, "dangling", root, "chain")
	putLink(t, "loop2", root, "loop1")
	putLink(t, "loop1", root, "loop2")
	for in, want := range map[string]string{
		"a/b/f":        "a/b/f",
		"rel/f":        "a/b/f",
		"rel/new/x":    "a/b/new/x",
		"dangling":     "gone/x",
		"chain/y":      "gone/x/y",
		"rel/back/z":   "a/up/z",
		"a/b/f/below":  "a/b/f/below",
		"missing/../x": "x",
	} {
		got, err := resolvePath(filepath.Join(root, filepath.FromSlash(in)))
		if want := filepath.Join(root, filepath.FromSlash(want)); err != nil || got != want {
			t.Errorf("%s: %s, %v, want %s", in, got, err, want)
		}
	}
	if got, err := resolvePath(filepath.Join(root, "loop1", "x")); err == nil {
		t.Errorf("a loop resolved to %s", got)
	}
}

// Notes and templates don't go to the places cg keeps hooks, their
// registrations and its configuration, however the path is written.
// editManifest has one of everything that an install writes or edits.
func editManifest() *Manifest {
	m := noteManifest("demo", "notes/x.md")
	m.Contributes.Templates = []CopyContribution{{Src: "n.md", Dest: "templates/x.md"}}
	m.Contributes.ClaudeMDSections = []SectionContribution{{ID: "s", Path: "s.md"}}
	m.Contributes.Gitignore = []SectionContribution{{ID: "g", Path: "g.txt"}}
	m.Contributes.Hooks = oneHookManifest().Contributes.Hooks
	return m
}

const settingsWithNothing = "{}\n"

// linkedFiles are the files an install writes or edits, or a folder of one,
// with the content that lets it.
var linkedFiles = map[string]string{
	claudeMDName:        "# Mine\n",
	gitignoreName:       "mine\n",
	settingsRel:         settingsWithNothing,
	"notes/INDEX.md":    "# Notes\n",
	"notes/x.md":        "body\n",
	"templates/x.md":    "body\n",
	"notes":             "",
	"templates":         "",
	".cg/ext":           "",
	".cg/ext/demo.json": `{"name":"demo","version":"1.0.0"}`,
}

// Text isn't added to a file that leads into a reserved place, by a link or, for
// the notes index, as set.
func TestApplyRefusesEditedFilesInReservedPlaces(t *testing.T) {
	for _, tt := range []struct{ link, to, index string }{
		{claudeMDName, ".git/config", ""},
		{gitignoreName, ".git/config", ""},
		{gitignoreName, ".git/info/exclude", ""},
		{claudeMDName, ".claude/hooks/x.sh", ""},
		{"notes/INDEX.md", ".cg.json", "notes/INDEX.md"},
		{"", ".claude/hooks/x.sh", ".claude/hooks/x.sh"},
	} {
		root := t.TempDir()
		putFile(t, root, tt.to, "mine\n")
		if tt.link != "" {
			putLink(t, filepath.Join(root, filepath.FromSlash(tt.to)), root, tt.link)
		}
		before := tree(t, root)
		m := editManifest()
		_, err := ApplyWith(root, makeClone(t, m), m, ApplyOptions{NotesIndex: tt.index, Force: true})
		if err == nil || !strings.Contains(err.Error(), "a reserved place") {
			t.Errorf("%+v: err = %v", tt, err)
		}
		if got := tree(t, root); !reflect.DeepEqual(got, before) {
			t.Errorf("%+v: workspace changed: %v, was %v", tt, got, before)
		}
	}
}

// A notes index that doesn't exist yet is refused in a reserved place before a
// run starts, since an extension applied earlier in it can make the file. It is
// no problem anywhere else, as nothing is written to it.
func TestCheckDestinationsOfAMissingNotesIndex(t *testing.T) {
	root := t.TempDir()
	putLink(t, filepath.Join(t.TempDir(), "gone.md"), root, "notes/away.md")
	m := noteManifest("demo", "notes/x.md")
	if err := CheckDestinations(root, m, nil, settingsRel); err == nil || !strings.Contains(err.Error(), "indexes.notes in .cg.json") {
		t.Errorf("the message doesn't name the setting: %v", err)
	}
	for index, refused := range map[string]bool{
		settingsRel:            true,
		".claude/hooks/a-x.sh": true,
		"notes/INDEX.md":       false,
		"notes/away.md":        false,
	} {
		err := CheckDestinations(root, m, nil, index)
		if got := err != nil && strings.Contains(err.Error(), "in a reserved place"); got != refused || (err != nil && !refused) {
			t.Errorf("%s: err = %v, want refused = %v", index, err, refused)
		}
	}
}

// What git and Claude Code run from in a subfolder is reserved there too.
func TestReservedPlacesInSubfolders(t *testing.T) {
	root := t.TempDir()
	putFile(t, root, "sub/.git/config", "")
	putFile(t, root, "sub/.claude/hooks/x.sh", "")
	putLink(t, filepath.Join("sub", ".git"), root, "docs")
	putLink(t, filepath.Join("sub", ".claude"), root, "conf")
	for dest, refused := range map[string]bool{
		"sub/.git/hooks/pre-commit":       true,
		"a/b/.GIT/config":                 true,
		"new/.git":                        true,
		"docs/n.md":                       true,
		"sub/.claude/hooks/n.sh":          true,
		"new/.claude/settings.json":       true,
		"new/.claude/Settings.Local.json": true,
		"conf/settings.json":              true,
		"conf/n.md":                       false,
		"sub/.claude/skills/s/SKILL.md":   false,
		"sub/.github/n.md":                false,
		"sub/hooks/n.md":                  false,
		"sub/settings.json":               false,
	} {
		if err := CheckDestinations(root, noteManifest("b", dest), nil, ""); (err != nil) != refused {
			t.Errorf("%q: err = %v, want refused %v", dest, err, refused)
		}
	}
	// A skill may bundle such a file, say in a sample project.
	c, err := newDestChecker(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.check(".claude/skills/s/assets/.claude/settings.json", destSkill); err != nil {
		t.Errorf("skill: err = %v", err)
	}
}

// The files cg keeps about extensions aren't written into .git.
func TestApplyRefusesOwnFilesInGit(t *testing.T) {
	for _, link := range []string{settingsRel, ".claude", ".cg", ".cg/ext", ".cg/ext/demo.json"} {
		const to = ".git/x"
		root := t.TempDir()
		putFile(t, root, to+"/keep", "")
		target := filepath.Join(root, filepath.FromSlash(to))
		if strings.HasSuffix(link, ".json") {
			target = filepath.Join(target, "new.json")
		}
		putLink(t, target, root, link)
		before := tree(t, root)
		m := oneHookManifest()
		if _, err := Apply(root, makeClone(t, m), m); err == nil || !strings.Contains(err.Error(), "leads into .git") {
			t.Errorf("%s -> %s: err = %v", link, to, err)
		}
		if got := tree(t, root); !reflect.DeepEqual(got, before) {
			t.Errorf("%s -> %s: workspace changed: %v", link, to, got)
		}
	}
}

// So does an update that drops its hooks, and a command that writes only the
// ledger.
func TestOwnFilesInGitWithoutNewHooks(t *testing.T) {
	root := t.TempDir()
	putFile(t, root, ".git/s.json", "{}")
	putLink(t, filepath.Join(root, ".git", "s.json"), root, settingsRel)
	old := &Ledger{Name: "b", Hooks: []LedgerHook{{Wrapper: ".claude/hooks/b-x.sh"}}}
	if err := CheckDestinations(root, noteManifest("b", "notes/b.md"), old, ""); err == nil || !strings.Contains(err.Error(), "leads into .git") {
		t.Errorf("update: err = %v", err)
	}
	if err := CheckRecorded(root, old); err == nil || !strings.Contains(err.Error(), "leads into .git") {
		t.Errorf("removal: err = %v", err)
	}
	if err := CheckLedger(root, "b"); err != nil {
		t.Errorf("ledger in place: err = %v", err)
	}
	putFile(t, root, ".git/l.json", "{}")
	putLink(t, filepath.Join(root, ".git", "l.json"), root, ledgerFile("b"))
	if err := CheckLedger(root, "b"); err == nil || !strings.Contains(err.Error(), "leads into .git") {
		t.Errorf("ledger: err = %v", err)
	}
}

// A hook or git-hook script isn't installed in a folder that leads into .git/,
// the workspace's or a subfolder's, and nothing is written.
func TestApplyRefusesHookFoldersInGit(t *testing.T) {
	for _, link := range []string{".claude", ".claude/hooks", ".cg", ".cg/git-hooks", ".cg/git-hooks/post-commit.d"} {
		for _, git := range []string{".git", "sub/.git", "a/b/.GIT"} {
			t.Run(link+" to "+git, func(t *testing.T) {
				root := t.TempDir()
				putFile(t, root, git+"/hooks/keep", "")
				putLink(t, filepath.Join(root, filepath.FromSlash(git), "hooks"), root, link)
				before := tree(t, root)
				m := oneHookManifest()
				if _, err := Apply(root, makeClone(t, m), m); err == nil || !strings.Contains(err.Error(), "leads into "+git+"/") {
					t.Errorf("err = %v", err)
				}
				if got := tree(t, root); !reflect.DeepEqual(got, before) {
					t.Errorf("workspace changed: %v, was %v", got, before)
				}
			})
		}
	}
}

// A hooks folder that .git/hooks itself links to is in .git/ too, at the top and
// in a subfolder.
func TestApplyRefusesHookFoldersGitLinksTo(t *testing.T) {
	for _, git := range []string{".git", "sub/.git"} {
		root := t.TempDir()
		putFile(t, root, git+"/config", "")
		putFile(t, root, ".claude/hooks/mine.sh", "")
		putLink(t, filepath.Join(root, ".claude", "hooks"), root, git+"/hooks")
		m := oneHookManifest()
		if _, err := Apply(root, makeClone(t, m), m); err == nil || !strings.Contains(err.Error(), "leads into "+git) {
			t.Errorf("%s: err = %v", git, err)
		}
	}
}

// An ordinary repository, or one in a subfolder, is no reason to refuse hooks,
// and removing them works.
func TestHooksBesideGit(t *testing.T) {
	root := t.TempDir()
	for _, rel := range []string{".git/hooks/post-commit", "sub/.git/hooks/post-commit", "sub/.claude/hooks/x.sh", "shared/keep"} {
		putFile(t, root, rel, "mine\n")
	}
	putLink(t, filepath.Join("..", "shared"), root, ".claude/hooks")
	before := tree(t, root)
	m := oneHookManifest()
	l, err := Apply(root, makeClone(t, m), m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "shared", "demo-x.sh")); err != nil {
		t.Error(err)
	}
	if _, err := Reverse(root, l); err != nil {
		t.Fatal(err)
	}
	for p, body := range before {
		if got := tree(t, root)[p]; got != body {
			t.Errorf("%s = %q, was %q", p, got, body)
		}
	}
}

// Removing an extension changes neither its ledger nor the settings when they
// lead into .git/, but takes out a hook file an older cg installed there.
func TestReverseWithFilesInGit(t *testing.T) {
	for _, git := range []string{".git", "sub/.git"} {
		for _, link := range []string{settingsRel, ledgerFile("demo"), ".claude/hooks"} {
			t.Run(link+" to "+git, func(t *testing.T) {
				root := t.TempDir()
				putFile(t, root, git+"/keep", "")
				m := oneHookManifest()
				l, err := Apply(root, makeClone(t, m), m)
				if err != nil {
					t.Fatal(err)
				}
				if err := l.Save(root); err != nil {
					t.Fatal(err)
				}
				linkAway(t, root, filepath.Join(root, filepath.FromSlash(git)), link)
				before := tree(t, root)
				_, err = Reverse(root, l)
				if link == ".claude/hooks" {
					if err != nil {
						t.Fatal(err)
					}
					if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(git), "moved", "demo-x.sh")); !os.IsNotExist(err) {
						t.Errorf("the hook file stays: %v", err)
					}
					return
				}
				if err == nil || !strings.Contains(err.Error(), "leads into "+git+"/") {
					t.Errorf("err = %v", err)
				}
				if got := tree(t, root); !reflect.DeepEqual(got, before) {
					t.Errorf("workspace changed: %v, was %v", got, before)
				}
			})
		}
	}
}

// The target of a link at a subfolder's reserved place is reserved too.
func TestReservedPlacesInSubfoldersThatAreLinks(t *testing.T) {
	root := t.TempDir()
	putFile(t, root, "conf/keep", "")
	putFile(t, root, "s2/.claude/keep", "")
	putFile(t, root, "s3/.git/keep", "")
	putLink(t, filepath.Join("..", "conf"), root, "s1/.claude")
	putLink(t, filepath.Join("..", "..", "scripts"), root, "s2/.claude/hooks") // to nothing yet
	putLink(t, filepath.Join("..", "..", "my.json"), root, "s2/.claude/settings.json")
	putLink(t, filepath.Join("..", "..", "githooks"), root, "s3/.git/hooks")
	putLink(t, filepath.Join("..", "..", "repo"), root, "a/s4/.git")
	putLink(t, ".git", root, "a/s5/.git") // to itself: no one can use it
	for dest, want := range map[string]struct{ note, skill bool }{
		"conf/settings.json":       {true, false},
		"conf/Settings.Local.json": {true, false},
		"conf/hooks/x.sh":          {true, false},
		"conf/n.md":                {false, false},
		"scripts/x.sh":             {true, false},
		"my.json":                  {true, false},
		"githooks/pre-commit":      {true, true},
		"repo/config":              {true, true},
		"repo/hooks/pre-commit":    {true, true},
		"notes/n.md":               {false, false},
	} {
		c, err := newDestChecker(root)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.check(dest, destCopy); (err != nil) != want.note {
			t.Errorf("note at %q: err = %v, want refused %v", dest, err, want.note)
		}
		if err := c.check(dest, destSkill); (err != nil) != want.skill {
			t.Errorf("skill file at %q: err = %v, want refused %v", dest, err, want.skill)
		}
	}
}

// What else cg writes or deletes for an extension isn't let into the .git/ of a
// repository in a subfolder either.
func TestFilesInASubfoldersGit(t *testing.T) {
	root := t.TempDir()
	putFile(t, root, "sub/.git/info/exclude", "")
	putFile(t, root, "sub/.git/s/SKILL.md", "")
	putFile(t, root, "notes/INDEX.md", "")
	putLink(t, filepath.Join("sub", ".git", "info", "exclude"), root, ".gitignore")
	putLink(t, filepath.Join("..", "..", "sub", ".git", "s"), root, ".claude/skills/s")
	c, err := newDestChecker(root)
	if err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"text":         c.checkEdited(".gitignore"),
		"skill":        c.check(".claude/skills/s/SKILL.md", destSkill),
		"skill delete": c.checkSkillDelete(".claude/skills/s"),
	} {
		if err == nil || !strings.Contains(err.Error(), ".git/") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if err := c.checkEdited("notes/INDEX.md"); err != nil {
		t.Error(err)
	}
}

// Links in a folder cg can't list count too, and such a folder with none stops
// nothing.
func TestReservedLinksInAnUnlistableFolder(t *testing.T) {
	if runtime.GOOS == osWindows {
		t.Skip("on Windows: a mode doesn't stop a folder from being listed")
	}
	if os.Geteuid() == 0 {
		t.Skip("root may list any folder")
	}
	root := t.TempDir()
	putFile(t, root, "conf/keep", "")
	putFile(t, root, "other/keep", "")
	putLink(t, filepath.Join("..", "conf"), root, "sub/.claude")
	for _, dir := range []string{"sub", "other"} {
		p := filepath.Join(root, dir)
		if err := os.Chmod(p, 0o300); err != nil { //nolint:gosec // a folder needs its execute bit
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(p, 0o700) }) //nolint:gosec // a folder, for the cleanup
	}
	if err := CheckDestinations(root, noteManifest("b", "conf/settings.json"), nil, ""); err == nil {
		t.Error("the target of a link in a folder that can't be listed isn't refused")
	}
	if err := CheckDestinations(root, noteManifest("b", "notes/n.md"), nil, ""); err != nil {
		t.Error(err)
	}
}

// A notes index set to a file in a subfolder's .git is refused with the setting
// to change.
func TestNotesIndexInASubfoldersGit(t *testing.T) {
	root := t.TempDir()
	putFile(t, root, "sub/.git/INDEX.md", "")
	err := CheckDestinations(root, noteManifest("b", "notes/n.md"), nil, "sub/.git/INDEX.md")
	if err == nil || !strings.Contains(err.Error(), "reserved place (sub/.git/)") || !strings.Contains(err.Error(), "set indexes.notes") {
		t.Errorf("err = %v", err)
	}
}

// linkAway moves what is at rel in the workspace at root to dir (a new folder
// below it), and leaves a link to it.
func linkAway(t *testing.T, root, dir, rel string) {
	t.Helper()
	to := filepath.Join(dir, "moved")
	if err := os.Rename(filepath.Join(root, filepath.FromSlash(rel)), to); err != nil {
		t.Fatal(err)
	}
	putLink(t, to, root, rel)
}

// Nothing is written through a link that leads outside the workspace, and the
// same link works when it stays inside.
func TestApplyThroughLinkedFiles(t *testing.T) {
	for rel, content := range linkedFiles {
		for _, inside := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s inside %v", rel, inside), func(t *testing.T) {
				root, away := t.TempDir(), t.TempDir()
				putFile(t, root, "notes/INDEX.md", "# Notes\n")
				if content == "" {
					putFile(t, root, rel+"/keep.md", "")
				} else {
					putFile(t, root, rel, content)
				}
				if inside {
					away = filepath.Join(root, "away")
					putFile(t, root, "away/keep", "")
				}
				linkAway(t, root, away, rel)
				before, beforeAway := tree(t, root), tree(t, away)
				m := editManifest()
				_, err := ApplyWith(root, makeClone(t, m), m, ApplyOptions{NotesIndex: "notes/INDEX.md", Force: true})
				if inside {
					if err != nil {
						t.Fatal(err)
					}
					if info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel))); err != nil || info.Mode()&os.ModeSymlink == 0 {
						t.Errorf("the link is gone (%v)", err)
					}
					return
				}
				if err == nil || !strings.Contains(err.Error(), "outside the workspace") {
					t.Errorf("err = %v", err)
				}
				if got := tree(t, root); !reflect.DeepEqual(got, before) {
					t.Errorf("workspace changed: %v, was %v", got, before)
				}
				if got := tree(t, away); !reflect.DeepEqual(got, beforeAway) {
					t.Errorf("outside changed: %v, was %v", got, beforeAway)
				}
			})
		}
	}
}

// Undoing an install changes nothing when one of its files leads outside by
// then, and works through links inside.
func TestReverseThroughLinkedFiles(t *testing.T) {
	for rel := range linkedFiles {
		for _, inside := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s inside %v", rel, inside), func(t *testing.T) {
				root, away := t.TempDir(), t.TempDir()
				putFile(t, root, "notes/INDEX.md", "# Notes\n")
				putFile(t, root, gitignoreName, "mine\n")
				m := editManifest()
				l, err := ApplyWith(root, makeClone(t, m), m, ApplyOptions{NotesIndex: "notes/INDEX.md"})
				if err != nil {
					t.Fatal(err)
				}
				if err := l.Save(root); err != nil {
					t.Fatal(err)
				}
				if inside {
					away = filepath.Join(root, "away")
					putFile(t, root, "away/keep", "")
				}
				linkAway(t, root, away, rel)
				before, beforeAway := tree(t, root), tree(t, away)
				_, err = Reverse(root, l)
				if inside {
					if err != nil {
						t.Fatal(err)
					}
					if err := RemoveLedger(root, l.Name); err != nil {
						t.Fatal(err)
					}
					for _, gone := range []string{"notes/x.md", "templates/x.md", ".claude/hooks/demo-x.sh", ".cg/ext/demo.json"} {
						if onDisk(root, gone) {
							t.Errorf("%s is still there", gone)
						}
					}
					return
				}
				if err == nil || !strings.Contains(err.Error(), "outside the workspace") {
					t.Errorf("err = %v", err)
				}
				if got := tree(t, root); !reflect.DeepEqual(got, before) {
					t.Errorf("workspace changed: %v, was %v", got, before)
				}
				if got := tree(t, away); !reflect.DeepEqual(got, beforeAway) {
					t.Errorf("outside changed: %v, was %v", got, beforeAway)
				}
			})
		}
	}
}

// The other changes stay in the workspace too, whatever was checked before.
func TestFileChangesStayInTheWorkspace(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	mine := putFile(t, outside, "x.sh", "mine\n")
	if err := os.Mkdir(filepath.Join(outside, "empty"), 0o750); err != nil {
		t.Fatal(err)
	}
	putFile(t, root, "in/x.sh", "")
	putLink(t, outside, root, "out")
	putLink(t, mine, root, "in/link.sh")
	before, beforeOut := tree(t, root), tree(t, outside)
	info, err := os.Stat(mine)
	if err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"chmod":       chmodFile(root, "out/x.sh", 0o755),
		"chmod link":  chmodFile(root, "in/link.sh", 0o755),
		"rename from": renameFile(root, "out/x.sh", "in/y.sh"),
		"rename to":   renameFile(root, "in/x.sh", "out/y.sh"),
		"rmdir":       removeEmptyDir(root, "out/empty"),
		"remove":      removeFile(root, "out/x.sh"),
		"write":       writeFile(root, "out/new", nil, 0o600),
	} {
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if now, err := os.Stat(mine); err != nil || now.Mode() != info.Mode() {
		t.Errorf("mode is %v (%v), was %v", now.Mode(), err, info.Mode())
	}
	if got := tree(t, root); !reflect.DeepEqual(got, before) {
		t.Errorf("workspace changed: %v, was %v", got, before)
	}
	if got := tree(t, outside); !reflect.DeepEqual(got, beforeOut) {
		t.Errorf("outside changed: %v, was %v", got, beforeOut)
	}
}

// A recorded file cg can't look up stops the undoing before anything changes.
func TestReverseStopsWhenItCannotTell(t *testing.T) {
	root := t.TempDir()
	first := putFile(t, root, "notes/a.md", "a\n")
	putLink(t, "loop.md", root, "notes/loop.md")
	l := &Ledger{Name: "demo", Notes: []string{"notes/a.md", "notes/loop.md"}, Files: map[string]string{"notes/a.md": ContentID([]byte("a\n"))}}
	if _, err := Reverse(root, l); err == nil {
		t.Error("no error")
	}
	if _, err := os.Stat(first); err != nil {
		t.Errorf("the other note is gone: %v", err)
	}
}

// What an install recorded but isn't there any more doesn't stop its undoing,
// wherever its folder leads.
func TestReverseWithNothingThere(t *testing.T) {
	root := t.TempDir()
	putLink(t, t.TempDir(), root, "notes")
	putLink(t, filepath.Join(t.TempDir(), "gone"), root, claudeMDName)
	l := &Ledger{Name: "demo", Notes: []string{"notes/x.md"}, ClaudeMDSections: []string{"s"}}
	if _, err := Reverse(root, l); err != nil {
		t.Error(err)
	}
}

// A link to a missing file in the workspace gets that file, and a failed apply
// removes it again and keeps the link.
func TestApplyThroughLinkToMissingFile(t *testing.T) {
	for _, fails := range []bool{false, true} {
		root := t.TempDir()
		putLink(t, "AGENTS.md", root, claudeMDName)
		if fails {
			putFile(t, root, settingsRel, "not json")
		}
		before := tree(t, root)
		m := editManifest()
		_, err := Apply(root, makeClone(t, m), m)
		if (err != nil) != fails {
			t.Fatalf("fails %v: err = %v", fails, err)
		}
		if !fails {
			if got := tree(t, root)[filepath.Join(root, "AGENTS.md")]; !strings.Contains(got, "BODY:s") {
				t.Errorf("AGENTS.md is %q", got)
			}
			continue
		}
		got := tree(t, root)
		for p, content := range before {
			if got[p] != content {
				t.Errorf("%s is %q, was %q", p, got[p], content)
			}
		}
		if _, ok := got[filepath.Join(root, "AGENTS.md")]; ok {
			t.Error("AGENTS.md is left behind")
		}
	}
}

func TestReservedDestinations(t *testing.T) {
	for dest, refused := range map[string]bool{
		".claude/hooks/a-x.sh":                   true,
		"./.claude/hooks/a-x.sh":                 true,
		".claude//hooks/sub/x":                   true,
		"notes/../.claude/hooks/x":               true,
		".claude/hooks":                          true,
		".Claude/HOOKS/a-x.sh":                   true,
		".claude./hooks /a-x.sh":                 true,
		`.claude\hooks\a-x.sh`:                   true,
		".claude/hooks::$INDEX_ALLOCATION/a.sh":  true,
		".cg/git-hooks/post-commit.d/a-x.sh":     true,
		".claude/settings.json":                  true,
		".claude/Settings.JSON":                  true,
		".claude/\u017fettings.json":             true,
		".claude/settings.json.":                 true,
		".claude/sett\u200dings.json":            true,
		".claude/settings.json::$DATA":           true,
		".cg.json":                               true,
		".claude/settings.local.json":            true,
		".cg/ext/a.json":                         true,
		".cg/new":                                true,
		".git/config":                            true,
		".git/hooks/pre-push":                    true,
		".GIT/info/exclude":                      true,
		".gitignore.md":                          false,
		".github/x.md":                           false,
		".claude/hooks-guide.md":                 false,
		".claude/skills/demo/SKILL.md":           false,
		"notes/.claude/hooks/x":                  true,
		"notes/settings.json":                    false,
		"templates/VOICE.md":                     false,
		"docs/.cg.json":                          false,
		".claude/settings.json.example":          false,
		".claude/output-styles/settings.json.md": false,
	} {
		root := t.TempDir()
		for _, m := range []*Manifest{noteManifest("b", dest), {Name: "b", Contributes: Contributions{Templates: []CopyContribution{{Src: "n.md", Dest: dest}}}}} {
			if err := CheckDestinations(root, m, nil, ""); (err != nil) != refused {
				t.Errorf("%q: err = %v, want refused %v", dest, err, refused)
			}
		}
	}
}

// A path that reaches a reserved place through a link is refused too, and so is
// the place a reserved folder links to.
func TestReservedDestinationsThroughLinks(t *testing.T) {
	root := t.TempDir()
	putFile(t, root, "dot/claude/hooks/a-x.sh", "")
	putLink(t, filepath.Join("dot", "claude"), root, ".claude")
	putLink(t, ".claude", root, "notes")
	putFile(t, root, ".cg.json", "{}")
	putLink(t, filepath.Join("..", ".cg.json"), root, "docs/config.md")
	for dest, refused := range map[string]bool{
		"notes/hooks/a-x.sh":        true,
		"notes/hooks/new.sh":        true,
		"notes/settings.json":       true, // doesn't exist yet
		"dot/claude/settings.json":  true,
		"dot/claude/hooks/x":        true,
		"docs/config.md":            true,
		"notes/guide.md":            false,
		"dot/claude/skills/x/a.txt": false,
	} {
		if err := CheckDestinations(root, noteManifest("b", dest), nil, ""); (err != nil) != refused {
			t.Errorf("%q: err = %v, want refused %v", dest, err, refused)
		}
	}
}

// A link to a place that doesn't exist yet leads there too: the same run could
// create it.
func TestReservedDestinationsThroughLinksToNothing(t *testing.T) {
	for _, tt := range []struct{ link, to, dest string }{
		{".claude/settings.json", filepath.Join("..", "conf", "s.json"), "conf/s.json"},
		{".claude/hooks", filepath.Join("..", "conf"), "conf/a-x.sh"},
		{"docs", ".claude", "docs/settings.json"},
		{".cg/ext", filepath.Join("..", "conf"), "conf/a.json"},
		{".git/hooks", filepath.Join("..", "conf"), "conf/pre-push"},
		{".cg/git-hooks", "loop", "notes/x.md"}, // can't tell where it leads
	} {
		root := t.TempDir()
		putLink(t, tt.to, root, tt.link)
		if tt.to == "loop" {
			putLink(t, "git-hooks", root, ".cg/loop")
		}
		if err := CheckDestinations(root, noteManifest("b", tt.dest), nil, ""); err == nil {
			t.Errorf("%s -> %s: a note at %s isn't refused", tt.link, tt.to, tt.dest)
		}
	}
}

func TestSkillDirectoryLinkedToHooksRefused(t *testing.T) {
	root := t.TempDir()
	putFile(t, root, ".claude/hooks/a-x.sh", "")
	putLink(t, filepath.Join("..", "hooks"), root, ".claude/skills/demo")
	c, err := newDestChecker(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.check(".claude/skills/demo/a-x.sh", destSkill); err == nil {
		t.Error("a skill file over a hook isn't refused")
	}
	if err := c.check(".claude/skills/other/SKILL.md", destSkill); err != nil {
		t.Error(err)
	}
}

func TestCheckFiles(t *testing.T) {
	root := t.TempDir()
	putFile(t, root, "notes/bad.md", "")
	putFile(t, root, "notes/shared.md", "")
	recorded := map[string]InstallPaths{
		"a":   {name: "a", copies: []string{"notes/shared.md", ".claude/skills/s/extra.md"}, skills: []string{".claude/skills/t/SKILL.md"}},
		"bad": {name: "bad", Unreadable: true},
	}
	withSkill := func(m *Manifest, name string) *Manifest {
		m.Contributes.Skills = append(m.Contributes.Skills, SkillContribution{Src: "skills/" + name})
		return m
	}
	noBad := map[string]InstallPaths{"a": recorded["a"]}
	for _, tt := range []struct {
		name     string
		recorded map[string]InstallPaths
		in       []*Manifest
		want     []FileConflict
	}{
		{"a's note", noBad, []*Manifest{noteManifest("b", "./notes/shared.md", "notes/b.md")}, []FileConflict{{Path: "./notes/shared.md", Name: "b", Other: "a"}}},
		{"a's skill file", noBad, []*Manifest{noteManifest("b", ".claude/skills/t/SKILL.md")}, []FileConflict{{Path: ".claude/skills/t/SKILL.md", Name: "b", Other: "a"}}},
		{"a's note in b's skill", noBad, []*Manifest{withSkill(noteManifest("b"), "s")}, []FileConflict{{Path: ".claude/skills/s", Name: "b", Other: "a"}}},
		{"a's own", noBad, []*Manifest{noteManifest("a", "notes/shared.md")}, nil},
		{"a drops it", noBad, []*Manifest{noteManifest("a", "notes/a.md"), noteManifest("b", "notes/shared.md")}, nil},
		{"two new", noBad, []*Manifest{noteManifest("b", "notes/n.md"), noteManifest("c", "notes/n.md")},
			[]FileConflict{{Path: "notes/n.md", Name: "b", Other: "c"}, {Path: "notes/n.md", Name: "c", Other: "b"}}},
		{"unreadable, on disk", recorded, []*Manifest{noteManifest("b", "notes/bad.md")}, []FileConflict{{Path: "notes/bad.md", Name: "b", Other: "bad", Unreadable: true}}},
		{"unreadable, not on disk", recorded, []*Manifest{noteManifest("b", "notes/b.md")}, nil},
		{"already shared", map[string]InstallPaths{"a": recorded["a"], "b": {name: "b", copies: []string{"notes/shared.md"}}},
			[]*Manifest{noteManifest("b", "notes/shared.md")}, nil},
	} {
		if got := CheckFiles(root, tt.recorded, tt.in, nil, []string{"claude"}); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %+v, want %+v", tt.name, got, tt.want)
		}
	}
}

// A file another extension has counts by where it leads, on disk or not.
func TestCheckFilesThroughLinks(t *testing.T) {
	root := t.TempDir()
	putFile(t, root, "notes/x.md", "")
	putLink(t, "notes", root, "docs")
	putLink(t, filepath.Join("..", ".agents", "skills"), root, ".claude/skills")
	recorded := map[string]InstallPaths{"a": {name: "a", copies: []string{"notes/x.md", "notes/gone.md", ".agents/skills/s/extra.md"}}}
	skill := noteManifest("b")
	skill.Contributes.Skills = []SkillContribution{{Src: "skills/s"}}
	for name, m := range map[string]*Manifest{
		"on disk":     noteManifest("b", "docs/x.md"),
		"not on disk": noteManifest("b", "docs/gone.md"),
		"other case":  noteManifest("b", "Notes/Gone.md"),
		"skill":       skill,
	} {
		if got := CheckFiles(root, recorded, []*Manifest{m}, nil, []string{"claude"}); len(got) != 1 {
			t.Errorf("%s: got %+v", name, got)
		}
	}
	if got := CheckFiles(root, nil, []*Manifest{noteManifest("b", "docs/n.md"), noteManifest("c", "notes/n.md")}, nil, nil); len(got) != 2 {
		t.Errorf("two new: got %+v", got)
	}
}

func TestKeepOthersCopies(t *testing.T) {
	recorded := map[string]InstallPaths{
		"a": {name: "a", paths: []string{".claude/hooks/a-x.sh"}, copies: []string{"notes/x.md"}},
		"b": {name: "b", copies: []string{"notes/x.md", "notes/b.md", ".claude/hooks/a-x.sh"}},
	}
	l := &Ledger{Name: "b", Notes: []string{"./notes/x.md", "notes/b.md"}, Templates: []string{".claude/hooks/a-x.sh"}}
	report := &SkillReport{}
	got := KeepOthersFiles(t.TempDir(), l, recorded, report)
	kept := report.KeptFiles
	if !reflect.DeepEqual(got.Notes, []string{"notes/b.md"}) || len(got.Templates) != 0 || len(l.Notes) != 2 {
		t.Errorf("got %+v, from %+v", got, l)
	}
	if want := []KeptFile{{Path: "./notes/x.md", Other: "a"}, {Path: ".claude/hooks/a-x.sh", Other: "a"}}; !reflect.DeepEqual(kept, want) {
		t.Errorf("kept %+v, want %+v", kept, want)
	}
}

// An extension whose ledger can't be read may have any note that exists.
func TestKeepNotesOfAnUnreadableLedger(t *testing.T) {
	root := t.TempDir()
	putFile(t, root, "notes/x.md", "")
	l := &Ledger{Name: "b", Notes: []string{"notes/x.md", "notes/gone.md"}}
	report := &SkillReport{}
	got := KeepOthersFiles(root, l, map[string]InstallPaths{"a": {name: "a", Unreadable: true}}, report)
	kept := report.KeptFiles
	if want := []KeptFile{{Path: "notes/x.md", Other: "a", Unreadable: true}}; !reflect.DeepEqual(kept, want) {
		t.Errorf("kept %+v, want %+v", kept, want)
	}
	if !reflect.DeepEqual(got.Notes, []string{"notes/gone.md"}) {
		t.Errorf("notes left: %v", got.Notes)
	}
}

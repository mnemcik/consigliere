package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// notesManifest is a manifest for extension name with one note per dest, each
// from the file notes/<n>.md.
func notesManifest(name, version string, dests ...string) string {
	notes := make([]string, len(dests))
	for i, d := range dests {
		notes[i] = fmt.Sprintf(`{ "src": "notes/%d.md", "dest": %q }`, i, d)
	}
	return fmt.Sprintf(`{ "manifest": 1, "name": %q, "version": %q, "description": "ships notes",
  "contributes": { "notes": [%s] } }`, name, version, strings.Join(notes, ", "))
}

// notesRepo is a repo for notesManifest whose notes all hold body.
func notesRepo(t *testing.T, name, body string, dests ...string) string {
	t.Helper()
	repo := makeExtRepo(t, notesManifest(name, "1.0.0", dests...))
	for i := range dests {
		commitFile(t, repo, fmt.Sprintf("notes/%d.md", i), body)
	}
	return repo
}

func assertNotInstalled(t *testing.T, ws, name string) {
	t.Helper()
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	if findRef(cfg.Extensions, name) != nil {
		t.Errorf("%s is recorded in .cg.json", name)
	}
	if l, err := extension.LoadLedger(ws, name); err != nil || l != nil {
		t.Errorf("%s has a ledger (%v)", name, err)
	}
}

// A note isn't installed over another extension's note, also with --force or
// identical content.
func TestInstallRefusesAnotherExtensionsNote(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), newWorkspace(t)
	mustRunExt(t, cfgHome, ws, "install", notesRepo(t, "a", "# A\n", "notes/x.md"))
	for _, body := range []string{"# B\n", "# A\n"} {
		repo := notesRepo(t, "b", body, "notes/x.md")
		for _, args := range [][]string{{"install", repo}, {"install", repo, "--force"}} {
			out, err := runExtCfg(t, cfgHome, ws, args...)
			if err == nil || !strings.Contains(err.Error(), `notes/x.md, which "b" ships, holds a file of "a"`) {
				t.Errorf("%v: err = %v\n%s", args, err, out)
			}
			if got := readWS(t, ws, "notes/x.md"); got != "# A\n" {
				t.Errorf("%v: note is now %q", args, got)
			}
			assertNotInstalled(t, ws, "b")
		}
	}
}

// A note isn't installed where cg keeps hooks and settings, also with --force.
func TestInstallRefusesAReservedNote(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), hooksWorkspace(t)
	mustRunExt(t, cfgHome, ws, "install", hooksRepo(t, "a", "Stop", "x.sh"))
	hook := readWS(t, ws, ".claude/hooks/a-x.sh")
	for _, dest := range []string{".claude/hooks/a-x.sh", ".claude/settings.json", ".cg/git-hooks/post-commit.d/a-x.sh", ".cg.json"} {
		before := readWS(t, ws, dest)
		out, err := runExtCfg(t, cfgHome, ws, "install", notesRepo(t, "b", hook, dest), "--force")
		if err == nil || !strings.Contains(err.Error(), "is in a reserved place") || !strings.Contains(err.Error(), "no extension was applied") {
			t.Errorf("%s: err = %v\n%s", dest, err, out)
		}
		if got := readWS(t, ws, dest); got != before {
			t.Errorf("%s changed:\n%s", dest, got)
		}
		assertNotInstalled(t, ws, "b")
	}
}

// A file that leads outside the workspace stops install, update and remove
// before anything changes; they work again without the link.
func TestCommandsRefuseLinksOutOfTheWorkspace(t *testing.T) {
	requireGit(t)
	cfgHome, ws, outside := t.TempDir(), newWorkspace(t), t.TempDir()
	a := notesRepo(t, "a", "# A\n", "notes/a.md", "docs/a.md")
	mustRunExt(t, cfgHome, ws, "install", a)
	b := notesRepo(t, "b", "# B\n", "docs/b.md")

	docs, away := filepath.Join(ws, "docs"), filepath.Join(outside, "docs")
	if err := os.Rename(docs, away); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(away, docs); err != nil {
		t.Skipf("no symlinks: %v", err)
	}
	// a's new version drops the note that leads outside.
	updateExtRepo(t, a, notesManifest("a", "1.1.0", "notes/new.md"), "")
	for _, args := range [][]string{{"install", b}, {"install", b, "--force"}, {"update"}, {"remove", "a"}} {
		out, err := runExtCfg(t, cfgHome, ws, args...)
		if err == nil || !strings.Contains(err.Error(), "outside the workspace") {
			t.Errorf("%v: err = %v\n%s", args, err, out)
		}
		if got := readWS(t, ws, "docs/a.md"); got != "# A\n" {
			t.Errorf("%v: docs/a.md is %q", args, got)
		}
		if _, err := os.Stat(filepath.Join(ws, "notes", "new.md")); err == nil {
			t.Errorf("%v wrote notes/new.md", args)
		}
		if got := readWS(t, ws, "notes/a.md"); got != "# A\n" {
			t.Errorf("%v: notes/a.md is %q", args, got)
		}
		entries, err := os.ReadDir(away)
		if err != nil || len(entries) != 1 {
			t.Errorf("%v: outside holds %v (%v)", args, entries, err)
		}
		assertNotInstalled(t, ws, "b")
	}
	if err := os.Remove(docs); err != nil {
		t.Fatal(err)
	}
	mustRunExt(t, cfgHome, ws, "update")
	mustRunExt(t, cfgHome, ws, "remove", "a")
}

// A note that moves from one extension to another in one update stays,
// whichever is updated first.
func TestUpdateMovesANoteBetweenExtensions(t *testing.T) {
	requireGit(t)
	for _, order := range [][]string{{"a", "b"}, {"b", "a"}} {
		t.Run(strings.Join(order, " then "), func(t *testing.T) {
			cfgHome, ws := t.TempDir(), newWorkspace(t)
			repos := map[string]string{
				"a": notesRepo(t, "a", "# Same\n", "notes/x.md"),
				"b": notesRepo(t, "b", "# Same\n", "notes/b.md"),
			}
			for _, n := range order {
				mustRunExt(t, cfgHome, ws, "install", repos[n])
			}
			updateExtRepo(t, repos["a"], notesManifest("a", "1.1.0", "notes/a.md"), "")
			updateExtRepo(t, repos["b"], notesManifest("b", "1.1.0", "notes/x.md"), "")
			out := mustRunExt(t, cfgHome, ws, "update")
			if got := readWS(t, ws, "notes/x.md"); got != "# Same\n" || strings.Contains(out, "kept notes/x.md") {
				t.Errorf("note is %q, output:\n%s", got, out)
			}
		})
	}
}

// A skill file that becomes another extension's note doesn't move in one
// update, whichever is updated first: the old owner would delete it.
func TestUpdateRefusesASkillFileThatBecomesANote(t *testing.T) {
	requireGit(t)
	const file = ".claude/skills/digest/SKILL.md"
	for _, order := range [][]string{{"a", "b"}, {"b", "a"}} {
		t.Run(strings.Join(order, " then "), func(t *testing.T) {
			cfgHome, ws := t.TempDir(), newWorkspace(t)
			repos := map[string]string{
				"a": makeExtRepo(t, skillsManifest("a", "1.0.0", "digest")),
				"b": notesRepo(t, "b", "# B\n", "notes/b.md"),
			}
			for _, n := range order {
				mustRunExt(t, cfgHome, ws, "install", repos[n])
			}
			skill := readWS(t, ws, file)
			updateExtRepo(t, repos["a"], skillsManifest("a", "1.1.0"), "")
			commitFile(t, repos["b"], "notes/0.md", skill)
			updateExtRepo(t, repos["b"], notesManifest("b", "1.1.0", file), "")
			_, err := runExtCfg(t, cfgHome, ws, "update")
			if err == nil || !strings.Contains(err.Error(), "no extension was applied") || !strings.Contains(err.Error(), "by itself first") {
				t.Fatalf("err = %v", err)
			}
			if got := readWS(t, ws, file); got != skill {
				t.Errorf("the file is %q", got)
			}
			mustRunExt(t, cfgHome, ws, "update", "a")
			mustRunExt(t, cfgHome, ws, "update")
			if got := readWS(t, ws, file); got != skill {
				t.Errorf("after both updates the file is %q", got)
			}
		})
	}
}

// A file a new version adds to a skill is compared with other extensions' notes
// by where it leads, also when the extension already has the skill's folder.
func TestUpdateComparesNewSkillFiles(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), newWorkspace(t)
	a := makeExtRepo(t, skillsManifest("a", "1.0.0", "digest"))
	mustRunExt(t, cfgHome, ws, "install", a)
	if err := os.Symlink(filepath.Join(".claude", "skills", "digest"), filepath.Join(ws, "docs")); err != nil {
		t.Skipf("no symbolic links: %v", err)
	}
	mustRunExt(t, cfgHome, ws, "install", notesRepo(t, "b", "# Same\n", "docs/extra.md"))
	commitFile(t, a, "skills/digest/extra.md", "# Same\n")
	updateExtRepo(t, a, skillsManifest("a", "1.1.0", "digest"), "")
	_, err := runExtCfg(t, cfgHome, ws, "update")
	if err == nil || !strings.Contains(err.Error(), "digest/extra.md") || !strings.Contains(err.Error(), "no extension was applied") {
		t.Errorf("err = %v", err)
	}
	mustRunExt(t, cfgHome, ws, "remove", "a")
	if got := readWS(t, ws, "docs/extra.md"); got != "# Same\n" {
		t.Errorf("b's note is %q", got)
	}
}

// A skill file another extension has too, from an older cg, stays when its
// extension drops the skill or is removed.
func TestSharedSkillFileKept(t *testing.T) {
	requireGit(t)
	const file = ".claude/skills/digest/extra.md"
	for _, how := range []string{"update", "remove"} {
		t.Run(how, func(t *testing.T) {
			cfgHome, ws := t.TempDir(), newWorkspace(t)
			a := makeExtRepo(t, skillsManifest("a", "1.0.0", "digest"))
			commitFile(t, a, "skills/digest/extra.md", "# Same\n")
			mustRunExt(t, cfgHome, ws, "install", a)
			hidden := hideExt(t, ws, "a")
			mustRunExt(t, cfgHome, ws, "install", notesRepo(t, "b", "# Same\n", file))
			hidden()
			if how == "update" {
				updateExtRepo(t, a, skillsManifest("a", "1.1.0"), "")
			}
			out := mustRunExt(t, cfgHome, ws, how, "a")
			if got := readWS(t, ws, file); got != "# Same\n" {
				t.Errorf("the file is %q", got)
			}
			if !strings.Contains(out, "kept "+file) || strings.Contains(out, "left "+file) {
				t.Errorf("not reported:\n%s", out)
			}
			if _, err := os.Stat(filepath.Join(ws, ".claude", "skills", "digest", "SKILL.md")); !os.IsNotExist(err) {
				t.Errorf("SKILL.md is still there (%v)", err)
			}
		})
	}
}

// An uncommitted edit of a skill file two extensions share stops an update that
// drops it from both before either is applied.
func TestUpdateStopsOnAnEditedSharedSkillFile(t *testing.T) {
	requireGit(t)
	const file = ".claude/skills/digest/extra.md"
	cfgHome, ws := t.TempDir(), newWorkspace(t)
	if _, err := gitx.Run(t.Context(), ws, "init", "--quiet"); err != nil {
		t.Fatal(err)
	}
	b := notesRepo(t, "b", "# Same\n", file)
	mustRunExt(t, cfgHome, ws, "install", b)
	back := hideExt(t, ws, "b")
	a := makeExtRepo(t, skillsManifest("a", "1.0.0", "digest"))
	commitFile(t, a, "skills/digest/extra.md", "# Same\n")
	mustRunExt(t, cfgHome, ws, "install", a)
	backA := hideExt(t, ws, "a")
	back()
	backA() // after b, so b is updated first
	if err := os.WriteFile(filepath.Join(ws, filepath.FromSlash(file)), []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	updateExtRepo(t, a, skillsManifest("a", "1.1.0"), "")
	updateExtRepo(t, b, notesManifest("b", "1.1.0", "notes/b.md"), "")
	before := snapshotDir(t, ws)
	if out, err := runExtCfg(t, cfgHome, ws, "update"); err == nil || !strings.Contains(err.Error(), file) {
		t.Errorf("err = %v\n%s", err, out)
	}
	assertUnchanged(t, ws, before)
}

// hideExt takes name's entry out of the workspace, so that an install that would
// refuse goes through, and returns what puts it back.
func hideExt(t *testing.T, ws, name string) (back func()) {
	t.Helper()
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	ref := *findRef(cfg.Extensions, name)
	cfg.RemoveExtension(name)
	if err := cfg.Save(ws); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		cfg, err := workspace.Detect(ws)
		if err != nil {
			t.Fatal(err)
		}
		cfg.UpsertExtension(&ref)
		if err := cfg.Save(ws); err != nil {
			t.Fatal(err)
		}
	}
}

// A note two extensions share, from an older cg, doesn't block an update
// or cg init, and removing one of them keeps it for the other.
func TestSharedNoteKeptOnRemove(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), newWorkspace(t)
	mustRunExt(t, cfgHome, ws, "install", notesRepo(t, "a", "# Same\n", "notes/x.md"))
	back := hideExt(t, ws, "a")
	mustRunExt(t, cfgHome, ws, "install", notesRepo(t, "b", "# Same\n", "notes/x.md", "notes/b.md"))
	back()
	mustRunExt(t, cfgHome, ws, "update")
	for _, missing := range [][]string{{"b"}, {"a", "b"}} { // cg init restores them too
		for _, n := range missing {
			removeTree(t, ws, n)
		}
		if out, err := runInitForce(t, cfgHome, ws); err != nil {
			t.Fatalf("init with %v missing: %v\n%s", missing, err, out)
		}
	}
	out := mustRunExt(t, cfgHome, ws, "remove", "b")
	if !strings.Contains(out, `kept notes/x.md: extension "a" has it too`) {
		t.Errorf("output:\n%s", out)
	}
	if got := readWS(t, ws, "notes/x.md"); got != "# Same\n" {
		t.Errorf("note is %q", got)
	}
	if _, err := os.Stat(filepath.Join(ws, "notes", "b.md")); !os.IsNotExist(err) {
		t.Errorf("b's own note is still there (%v)", err)
	}
}

// #472: a note two extensions share, from an older cg, that the user deleted can be
// renamed by letter case in both, whether they are updated together or in turn, and
// stays deleted.
func TestUpdateRenamesASharedDeletedNote(t *testing.T) {
	requireGit(t)
	for name, runs := range map[string][][]string{
		"together": {{"update"}},
		"in turn":  {{"update", "a"}, {"update", "b"}},
		"b first":  {{"update", "b"}, {"update", "a"}},
	} {
		t.Run(name, func(t *testing.T) {
			cfgHome, ws := t.TempDir(), newWorkspace(t)
			a, b := notesRepo(t, "a", "# Same\n", "notes/X.md"), notesRepo(t, "b", "# Same\n", "notes/X.md")
			mustRunExt(t, cfgHome, ws, "install", a)
			back := hideExt(t, ws, "a")
			mustRunExt(t, cfgHome, ws, "install", b)
			back()
			if err := os.Remove(filepath.Join(ws, "notes", "X.md")); err != nil {
				t.Fatal(err)
			}
			updateExtRepo(t, a, notesManifest("a", "1.1.0", "notes/x.md"), "")
			updateExtRepo(t, b, notesManifest("b", "1.1.0", "notes/x.md"), "")
			for _, args := range runs {
				mustRunExt(t, cfgHome, ws, args...)
			}
			for _, n := range []string{"a", "b"} {
				l, err := extension.LoadLedger(ws, n)
				if err != nil || l == nil || len(l.Notes) != 1 || l.Notes[0] != "notes/x.md" {
					t.Errorf("%s's ledger: %+v (%v)", n, l, err)
				}
			}
			if _, err := os.Stat(filepath.Join(ws, "notes", "x.md")); !os.IsNotExist(err) {
				t.Errorf("the deleted note is back (%v)", err)
			}
		})
	}
}

// #472: a dropped skill file that is a hard link to a note two extensions share is
// named as left, whether one or both are updated: the other never had the file.
func TestUpdateNamesALeftLinkToASharedNote(t *testing.T) {
	requireGit(t)
	const file, manifest = ".claude/skills/digest/extra.md", `{ "manifest": 2, "name": "a", "version": %q, "description": "d", "contributes": {
  "notes": [{ "src": "n.md", "dest": "notes/x.md" }], "skills": [{ "src": "skills/digest" }] } }`
	for name, args := range map[string][]string{"both": {"update"}, "one": {"update", "a"}} {
		t.Run(name, func(t *testing.T) {
			cfgHome, ws := t.TempDir(), newWorkspace(t)
			a := makeExtRepo(t, skillsManifest("a", "1.0.0", "digest"))
			commitFile(t, a, "skills/digest/extra.md", "# Same\n")
			commitFile(t, a, "n.md", "# Same\n")
			updateExtRepo(t, a, fmt.Sprintf(manifest, "1.0.1"), "")
			mustRunExt(t, cfgHome, ws, "install", a)
			back := hideExt(t, ws, "a")
			mustRunExt(t, cfgHome, ws, "install", notesRepo(t, "b", "# Same\n", "notes/x.md"))
			back()
			if err := os.Remove(filepath.Join(ws, filepath.FromSlash(file))); err != nil {
				t.Fatal(err)
			}
			if err := os.Link(filepath.Join(ws, "notes", "x.md"), filepath.Join(ws, filepath.FromSlash(file))); err != nil {
				t.Skipf("no hard links here: %v", err)
			}
			if err := os.Remove(filepath.Join(a, "skills", "digest", "extra.md")); err != nil {
				t.Fatal(err)
			}
			updateExtRepo(t, a, fmt.Sprintf(manifest, "1.1.0"), "")
			out := mustRunExt(t, cfgHome, ws, args...)
			if strings.Count(out, file) != 1 || !strings.Contains(out, "left "+file+": it was one file with notes/x.md") {
				t.Errorf("output:\n%s", out)
			}
		})
	}
}

// cg init restores nothing when a hook's destination is a link, and does once
// the link is gone.
func TestInitRefusesALinkedHookDestination(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), hooksWorkspace(t)
	mustRunExt(t, cfgHome, ws, "install", hooksRepo(t, "a", "Stop", "x.sh"))
	removeTree(t, ws, "a")
	hook := filepath.Join(ws, ".claude", "hooks", "a-x.sh")
	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(target, []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, hook); err != nil {
		t.Skipf("no symlinks: %v", err)
	}
	out, err := runInitForce(t, cfgHome, ws)
	if err == nil || !strings.Contains(err.Error(), ".claude/hooks/a-x.sh is a symbolic link") {
		t.Fatalf("err = %v\n%s", err, out)
	}
	if b, err := os.ReadFile(target); err != nil || string(b) != "mine\n" { //nolint:gosec // a test's own temp file
		t.Errorf("the linked file is now %q (%v)", b, err)
	}
	if err := os.Remove(hook); err != nil {
		t.Fatal(err)
	}
	if out, err := runInitForce(t, cfgHome, ws); err != nil {
		t.Fatalf("after removing the link: %v\n%s", err, out)
	}
	mustExist(t, hook)
}

// resolve doesn't write a pending file at a reserved place; --keep settles it.
func TestResolveRefusesAReservedNote(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), newWorkspace(t)
	mustRunExt(t, cfgHome, ws, "install", notesRepo(t, "b", "# B\n", "notes/b.md"))
	const dest = ".claude/hooks/a-x.sh"
	if err := os.MkdirAll(filepath.Join(ws, ".claude", "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, filepath.FromSlash(dest)), []byte("hook\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := extension.LoadLedger(ws, "b")
	if err != nil {
		t.Fatal(err)
	}
	id := extension.ContentID([]byte("# B\n"))
	l.Notes = append(l.Notes, dest)
	l.Pending = []extension.PendingFile{{Dest: dest, Base: id, Upstream: id}}
	if err := l.Save(ws); err != nil {
		t.Fatal(err)
	}
	for _, how := range []string{"--take", "--merge"} {
		if out, err := runExtCfg(t, cfgHome, ws, "resolve", "b", dest, how); err == nil || !strings.Contains(err.Error(), "in a reserved place") {
			t.Errorf("%s: err = %v\n%s", how, err, out)
		}
	}
	mustRunExt(t, cfgHome, ws, "resolve", "b", dest, "--keep")
	if got := readWS(t, ws, dest); got != "hook\n" {
		t.Errorf("file is now %q", got)
	}
}

// resolve changes nothing when the ledger, which it writes last, leads outside.
func TestResolveRefusesALedgerOutOfTheWorkspace(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), newWorkspace(t)
	mustRunExt(t, cfgHome, ws, "install", notesRepo(t, "b", "# B\n", "notes/b.md"))
	l, err := extension.LoadLedger(ws, "b")
	if err != nil {
		t.Fatal(err)
	}
	id := extension.ContentID([]byte("# B\n"))
	l.Pending = []extension.PendingFile{{Dest: "notes/b.md", Base: id, Upstream: id}}
	if err := l.Save(ws); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "notes", "b.md"), []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ledgers, away := filepath.Join(ws, ".cg", "ext"), filepath.Join(t.TempDir(), "ext")
	if err := os.Rename(ledgers, away); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(away, ledgers); err != nil {
		t.Skipf("no symlinks: %v", err)
	}
	for _, how := range []string{"--take", "--merge", "--keep"} {
		if out, err := runExtCfg(t, cfgHome, ws, "resolve", "b", "notes/b.md", how); err == nil || !strings.Contains(err.Error(), "outside the workspace") {
			t.Errorf("%s: err = %v\n%s", how, err, out)
		}
		if got := readWS(t, ws, "notes/b.md"); got != "mine\n" {
			t.Errorf("%s: note is now %q", how, got)
		}
	}
}

// Nor through a link that leads outside the workspace.
func TestResolveRefusesALinkOutOfTheWorkspace(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), newWorkspace(t)
	mustRunExt(t, cfgHome, ws, "install", notesRepo(t, "b", "# B\n", "notes/b.md"))
	l, err := extension.LoadLedger(ws, "b")
	if err != nil {
		t.Fatal(err)
	}
	id := extension.ContentID([]byte("# B\n"))
	l.Pending = []extension.PendingFile{{Dest: "notes/b.md", Base: id, Upstream: id}}
	if err := l.Save(ws); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "mine.md")
	if err := os.WriteFile(target, []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(ws, "notes", "b.md")
	if err := os.Remove(note); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, note); err != nil {
		t.Skipf("no symlinks: %v", err)
	}
	for _, how := range []string{"--take", "--merge"} {
		if out, err := runExtCfg(t, cfgHome, ws, "resolve", "b", "notes/b.md", how); err == nil || !strings.Contains(err.Error(), "outside the workspace") {
			t.Errorf("%s: err = %v\n%s", how, err, out)
		}
	}
	mustRunExt(t, cfgHome, ws, "resolve", "b", "notes/b.md", "--keep")
	if b, err := os.ReadFile(target); err != nil || string(b) != "mine\n" { //nolint:gosec // a test's own temp file
		t.Errorf("the linked file is now %q (%v)", b, err)
	}
}

package extension

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// ignoresCase reports whether the file system at root takes names that differ
// only by case as one. The rename tests expect a different result where it does.
func ignoresCase(t *testing.T, root string) bool {
	t.Helper()
	p := putFile(t, root, "case-probe", "")
	_, err := os.Stat(filepath.Join(root, "CASE-PROBE"))
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	return err == nil
}

// names are the names of the entries of the folder rel, as they are on disk.
func names(t *testing.T, root, rel string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// registered are the workspace-relative commands registered for event.
func registered(t *testing.T, root, event string) []string {
	t.Helper()
	var out []string
	for _, g := range groups(t, root, event) {
		for _, h := range g["hooks"].([]any) {
			out = append(out, strings.TrimPrefix(h.(map[string]any)["command"].(string), claudeProjectDirPrefix))
		}
	}
	return out
}

// copiesClone is an extension source with one note for each dest, holding body.
func copiesClone(t *testing.T, m *Manifest, body string) string {
	t.Helper()
	clone := makeClone(t, m)
	for _, n := range m.Contributes.Notes {
		putFile(t, clone, n.Src, body)
	}
	return clone
}

// #414 A3, A4: an update that renames a hook wrapper and a git-hook script only
// by case leaves each under its new name, once, on every file system.
func TestUpdateRenamesHooksByCase(t *testing.T) {
	root := t.TempDir()
	hooks := func(wrapper, script string) *Manifest {
		return &Manifest{Manifest: 1, Name: "demo", Version: "1", Description: "d", Contributes: Contributions{
			Hooks: []HookContribution{{Event: "Stop", Wrapper: "hooks/" + wrapper, Command: "c"},
				{Event: "SessionStart", Wrapper: "hooks/" + wrapper, Command: "c"}},
			GitHooks: []GitHookContribution{{Hook: "post-commit", Script: "git/" + script}},
		}}
	}
	m := hooks("A.sh", "B.sh")
	l, err := Apply(root, makeClone(t, m), m)
	if err != nil {
		t.Fatal(err)
	}
	l = update(t, root, l, hooks("a.sh", "b.sh"))
	const wrapper, script = ".claude/hooks/demo-a.sh", ".cg/git-hooks/post-commit.d/demo-b.sh"
	for _, f := range []string{wrapper, script} {
		if got := names(t, root, path.Dir(f)); !reflect.DeepEqual(got, []string{path.Base(f)}) {
			t.Errorf("in %s: %v", path.Dir(f), got)
		}
	}
	for _, event := range []string{"Stop", "SessionStart"} {
		if got := registered(t, root, event); !reflect.DeepEqual(got, []string{wrapper}) {
			t.Errorf("%s: registered %v", event, got)
		}
	}
	if got := l.files(); !reflect.DeepEqual(got, []string{script, wrapper, wrapper}) {
		t.Errorf("ledger files %v", got)
	}
}

// #414 A3, A4: a note renamed by case goes through the update as one with the
// same name would, where both names are one file.
func TestUpdateRenamesNotesByCase(t *testing.T) {
	for _, tt := range []struct {
		name, disk, next string // disk: what the user made of "v1", "-" deleted
		want             string // the content afterwards, "-" for no file
		pending          bool
	}{
		{"unchanged", "v1", "v1", "v1", false},
		{"new version", "v1", "v2", "v2", false},
		{"edited", "mine", "v1", "mine", false},
		{"edited, new version", "mine", "v2", "mine", true},
		{"deleted", "-", "v1", "-", false},
		{"deleted, new version", "-", "v2", "-", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			oneFile := ignoresCase(t, root)
			m := noteManifest("demo", "notes/A.md")
			l, err := Apply(root, copiesClone(t, m, "v1"), m)
			if err != nil {
				t.Fatal(err)
			}
			old := filepath.Join(root, "notes", "A.md")
			if tt.disk == "-" {
				err = os.Remove(old)
			} else {
				err = os.WriteFile(old, []byte(tt.disk), 0o600)
			}
			if err != nil {
				t.Fatal(err)
			}
			m = noteManifest("demo", "notes/a.md")
			l = updateFrom(t, root, copiesClone(t, m, tt.next), m, &ApplyOptions{Old: l})
			want := map[string]string{"a.md": tt.want}
			pending := tt.pending
			if tt.want == "-" {
				want = map[string]string{}
			} else if !oneFile {
				// Two files: the new one is installed, the old one is dropped.
				want, pending = map[string]string{"a.md": tt.next}, false
				if tt.disk == "mine" {
					want["A.md"] = "mine"
				}
			}
			got := map[string]string{}
			for _, n := range names(t, root, "notes") {
				got[n] = readText(t, filepath.Join(root, "notes", n))
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("notes = %v, want %v", got, want)
			}
			if !reflect.DeepEqual(l.Notes, []string{"notes/a.md"}) || (len(l.Pending) == 1) != pending || l.Files["notes/A.md"] != "" {
				t.Errorf("ledger: notes %v, pending %v, files %v", l.Notes, l.Pending, l.Files)
			}
		})
	}
}

// #414 A3: a user who gave the file its new name already has the renamed file,
// also where the two names are two files.
func TestUpdateRenameTheUserMade(t *testing.T) {
	root := t.TempDir()
	m := noteManifest("demo", "notes/A.md")
	l, err := Apply(root, copiesClone(t, m, "v1"), m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, "notes", "A.md"), filepath.Join(root, "notes", "a.md")); err != nil {
		t.Fatal(err)
	}
	putFile(t, root, "notes/a.md", "mine")
	m = noteManifest("demo", "notes/a.md")
	l = updateFrom(t, root, copiesClone(t, m, "v2"), m, &ApplyOptions{Old: l})
	if got := readText(t, filepath.Join(root, "notes", "a.md")); got != "mine" || len(l.Pending) != 1 {
		t.Errorf("a.md = %q, pending %v", got, l.Pending)
	}
}

// #414 A3: a ledger without content ids gets its bases under the new names too.
func TestUpdateRenameWithLegacyBases(t *testing.T) {
	root := t.TempDir()
	if !ignoresCase(t, root) {
		t.Skip("case-sensitive file system: the two names are different files")
	}
	putFile(t, root, "notes/A.md", "v1")
	m := noteManifest("demo", "notes/a.md")
	l := updateFrom(t, root, copiesClone(t, m, "v2"), m, &ApplyOptions{Old: &Ledger{Name: "demo", Notes: []string{"notes/A.md"}},
		LegacyBases: map[string]string{"notes/A.md": ContentID([]byte("v1"))}, LegacyCertain: true})
	if got := readText(t, filepath.Join(root, "notes", "a.md")); got != "v2" || len(l.Pending) != 0 {
		t.Errorf("a.md = %q, pending %v", got, l.Pending)
	}
}

// #414 A3: a file that becomes a note, template or skill file under a name that
// differs only by case isn't lost, edited or not.
func TestUpdateRenamesBetweenKinds(t *testing.T) {
	const upper, lower = ".claude/skills/s/Guide.md", ".claude/skills/s/guide.md"
	template := &Manifest{Manifest: 2, Name: "demo", Version: "1", Description: "d",
		Contributes: Contributions{Templates: []CopyContribution{{Src: "t.md", Dest: upper}}}}
	for _, tt := range []struct {
		name     string
		from, to *Manifest
		files    map[string]string // the new version's
		disk     string
		want     string
	}{
		{"note to template", noteManifest("demo", "docs/X.md"), &Manifest{Manifest: 2, Name: "demo", Version: "1", Description: "d",
			Contributes: Contributions{Templates: []CopyContribution{{Src: "t.md", Dest: "docs/x.md"}}}}, nil, "docs/x.md", "docs/x.md"},
		{"template to skill file", template, oneSkill("s"), map[string]string{"skills/s/SKILL.md": skillMD("s"), "skills/s/guide.md": "same"}, lower, lower},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			tt.from.Name, tt.to.Name = "demo", "demo"
			clone := t.TempDir()
			writeTree(t, clone, map[string]string{"n.md": "same", "t.md": "same"})
			l, err := Apply(root, clone, tt.from)
			if err != nil {
				t.Fatal(err)
			}
			writeTree(t, clone, tt.files)
			l = updateFrom(t, root, clone, tt.to, &ApplyOptions{Old: l})
			if got := names(t, root, path.Dir(tt.want)); !containsStr(got, path.Base(tt.want)) || containsStr(got, path.Base(tt.from.dest())) {
				t.Errorf("files: %v", got)
			}
			if l.Files[tt.want] == "" {
				t.Errorf("ledger: %v", l.Files)
			}
		})
	}

	// A skill file becomes a template beside the skill's folder name.
	root, clone := t.TempDir(), t.TempDir()
	oneFile := ignoresCase(t, root)
	writeTree(t, clone, map[string]string{"skills/s/SKILL.md": skillMD("s"), "skills/s/Guide.md": "v1", "t.md": "v2"})
	m := oneSkill("s")
	l, err := Apply(root, clone, m)
	if err != nil {
		t.Fatal(err)
	}
	putFile(t, root, upper, "mine")
	next := &Manifest{Manifest: 2, Name: m.Name, Version: "2", Description: "d",
		Contributes: Contributions{Templates: []CopyContribution{{Src: "t.md", Dest: lower}}}}
	opts := &ApplyOptions{Old: l}
	SettleRenames(root, clone, next, opts)
	if !oneFile {
		return // the edited skill file is dropped, which needs a commit first
	}
	l, err = ApplyWith(root, clone, next, *opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := readText(t, filepath.Join(root, filepath.FromSlash(lower))); got != "mine" || len(l.Pending) != 1 {
		t.Errorf("guide.md = %q, pending %v", got, l.Pending)
	}
}

func (m *Manifest) dest() string { return copyDests(m)[0] }

// #414 A4: a file whose name on disk isn't the recorded one gets it, also when
// the update changes no name, and a composed letter counts like case. A file of
// the user's own and the names of folders stay.
func TestUpdateFixesTheNameOnDisk(t *testing.T) {
	root := t.TempDir()
	if !ignoresCase(t, root) {
		t.Skip("case-sensitive file system: another name is another file")
	}
	const composed, decomposed = "caf\u00e9.md", "cafe\u0301.md"
	m := noteManifest("demo", "docs/a.md", "docs/caf\u00e9.md")
	clone := copiesClone(t, m, "v1")
	putFile(t, root, "Docs/A.md", "v1")
	putFile(t, root, "Docs/cafe\u0301.md", "v1")
	putFile(t, root, "Docs/B.md", "user's")
	composedToo := exists(filepath.Join(root, "docs", composed)) // as on APFS, not on NTFS
	old := &Ledger{Name: "demo", Notes: []string{"docs/a.md", "docs/caf\u00e9.md"},
		Files: map[string]string{"docs/a.md": ContentID([]byte("v1")), "docs/caf\u00e9.md": ContentID([]byte("v1"))}}
	updateFrom(t, root, clone, m, &ApplyOptions{Old: old})
	got := names(t, root, "docs")
	if !containsStr(got, "a.md") || !containsStr(got, "B.md") || containsStr(got, "A.md") {
		t.Errorf("docs: %q", got)
	}
	if containsStr(got, decomposed) == composedToo {
		t.Errorf("composed and decomposed are one file: %v, docs: %q", composedToo, got)
	}
	if !containsStr(names(t, root, "."), "Docs") {
		t.Errorf("the folder was renamed: %q", names(t, root, "."))
	}
	// Not recorded: the user's own file, under another name.
	root = t.TempDir()
	putFile(t, root, "docs/A.md", "v1")
	putFile(t, root, "docs/cafe\u0301.md", "v1")
	if _, err := ApplyWith(root, clone, m, ApplyOptions{}); err != nil {
		t.Fatal(err)
	}
	if got := names(t, root, "docs"); !containsStr(got, "A.md") {
		t.Errorf("the user's file was renamed: %q", got)
	}
}

// #414 A4: when a step after the rename fails, the old names come back with
// everything else.
func TestUpdateRenameRollsBack(t *testing.T) {
	root := t.TempDir()
	m := noteManifest("demo", "notes/A.md")
	m.Contributes.Hooks = []HookContribution{{Event: "Stop", Wrapper: "hooks/A.sh", Command: "c"}}
	l, err := Apply(root, makeClone(t, m), m)
	if err != nil {
		t.Fatal(err)
	}
	before := tree(t, root)
	m = noteManifest("demo", "notes/a.md")
	m.Contributes.Hooks = []HookContribution{{Event: "Stop", Wrapper: "hooks/a.sh", Command: "c"}, {Event: "Stop", Wrapper: "hooks/z.sh", Command: "c"}}
	clone := makeClone(t, m)
	putFile(t, clone, "n.md", "v2")
	if err := os.Remove(filepath.Join(clone, "hooks", "z.sh")); err != nil {
		t.Fatal(err)
	}
	opts := ApplyOptions{Old: l}
	SettleRenames(root, clone, m, &opts)
	if got, want := len(opts.diskRenames), 2; ignoresCase(t, root) && got != want {
		t.Errorf("%d renames planned, want %d", got, want)
	}
	if _, err := ApplyWith(root, clone, m, opts); err == nil {
		t.Fatal("no error for the missing wrapper")
	}
	if got := tree(t, root); !reflect.DeepEqual(got, before) {
		t.Errorf("after the failure:\n%v\nwant\n%v", got, before)
	}
}

// #414 A1: two destinations of one extension that may be one file are refused on
// every system, whatever their kinds.
func TestApplyRefusesOneFileTwice(t *testing.T) {
	hook := func(names ...string) (out []HookContribution) {
		for _, n := range names {
			out = append(out, HookContribution{Event: "Stop", Wrapper: n, Command: "c"})
		}
		return out
	}
	note := func(dests ...string) []CopyContribution { return noteManifest("", dests...).Contributes.Notes }
	for _, tt := range []struct {
		name  string
		c     Contributions
		files map[string]string // further ones in the source
		parts []string
	}{
		{"hooks", Contributions{Hooks: hook("hooks/A.sh", "other/a.sh")}, nil, []string{"demo-A.sh", "demo-a.sh"}},
		{"git hooks", Contributions{GitHooks: []GitHookContribution{{"post-commit", "x/A.sh"}, {"post-commit", "y/a.sh"}}}, nil, []string{"demo-A.sh", "demo-a.sh"}},
		{"notes", Contributions{Notes: note("notes/x.md", "notes/X.md")}, nil, []string{"notes/x.md", "notes/X.md"}},
		{"composed and decomposed", Contributions{Notes: note("notes/caf\u00e9.md", "notes/cafe\u0301.md")}, nil, []string{"one file"}},
		{"note and template", Contributions{Notes: note("a.md"), Templates: note("./a.md")}, nil, []string{"a.md and ./a.md"}},
		{"skill files", Contributions{Skills: []SkillContribution{{Src: "skills/s"}}}, map[string]string{"skills/s/x.md": "1", "skills/s/x.md\u200b": "2"}, []string{"s/x.md", "one file"}},
		{"a note in a skill", Contributions{Notes: note(".Claude/skills/S/x.md"), Skills: []SkillContribution{{Src: "skills/s"}}}, nil, []string{".Claude/skills/S/x.md", `inside its skill "s"`}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			m := &Manifest{Manifest: 2, Name: "demo", Version: "1", Description: "d", Contributes: tt.c}
			skills := m.Contributes.Skills
			m.Contributes.Skills = nil
			clone := makeClone(t, m)
			m.Contributes.Skills = skills
			writeTree(t, clone, map[string]string{"skills/s/SKILL.md": skillMD("s")})
			writeTree(t, clone, tt.files)
			_, err := ApplyWith(root, clone, m, ApplyOptions{Force: true})
			wantErr(t, err, append(tt.parts, "another name", "cg extension remove")...)
			if got := names(t, root, "."); len(got) != 0 {
				t.Errorf("written: %v", got)
			}
		})
	}
}

// #414 A1: what leads to one place through a link is one file, except one skill
// file installed for two targets.
func TestApplyRefusesOneFileThroughALink(t *testing.T) {
	root := t.TempDir()
	putFile(t, root, "notes/keep", "")
	putLink(t, "notes", root, "docs")
	m := noteManifest("demo", "notes/x.md", "docs/x.md")
	_, err := Apply(root, copiesClone(t, m, "v1"), m)
	wantErr(t, err, "notes/x.md and docs/x.md", "replace the link", "another name")

	root = t.TempDir()
	putFile(t, root, ".agents/skills/keep", "")
	putLink(t, filepath.Join("..", ".agents", "skills"), root, ".claude/skills")
	clone := skillClone(t, "s", map[string]string{"x.md": "x"})
	if _, err := ApplyWith(root, clone, oneSkill("s"), ApplyOptions{SkillTargets: []string{"claude", "agents"}}); err != nil {
		t.Errorf("one skill for two linked targets: %v", err)
	}
	putFile(t, root, ".agents/skills/s/a/keep", "")
	putLink(t, "a", root, ".agents/skills/s/b")
	writeTree(t, clone, map[string]string{"skills/s/a/x.md": "1", "skills/s/b/x.md": "2"})
	_, err = ApplyWith(t.TempDir(), clone, oneSkill("s"), ApplyOptions{})
	if err != nil {
		t.Errorf("two folders: %v", err)
	}
	_, err = ApplyWith(root, clone, oneSkill("s"), ApplyOptions{Force: true})
	wantErr(t, err, "s/a/x.md", "s/b/x.md", "one file")
}

// #414 A5: a dropped file that is, through a link, one the new version has isn't
// deleted with its old name.
func TestUpdateKeepsAFileMovedThroughALink(t *testing.T) {
	root := t.TempDir()
	putFile(t, root, "notes/keep", "")
	putLink(t, "notes", root, "docs")
	m := noteManifest("demo", "docs/x.md")
	l, err := Apply(root, copiesClone(t, m, "v1"), m)
	if err != nil {
		t.Fatal(err)
	}
	m = noteManifest("demo", "notes/x.md")
	updateFrom(t, root, copiesClone(t, m, "v1"), m, &ApplyOptions{Old: l})
	if !exists(filepath.Join(root, "notes", "x.md")) {
		t.Error("notes/x.md was deleted as docs/x.md")
	}
}

// #414 A3: with one skill target linked to the other, a skill file that becomes a
// template isn't deleted as the other target's dropped file.
func TestSkillFileToTemplateWithLinkedTargets(t *testing.T) {
	for _, base := range []string{"Guide.md", "guide.md"} {
		t.Run(base, func(t *testing.T) {
			root := t.TempDir()
			if base != "Guide.md" && !ignoresCase(t, root) {
				t.Skip("case-sensitive file system: the two names are different files")
			}
			putFile(t, root, ".agents/skills/keep", "")
			putLink(t, filepath.Join("..", ".agents", "skills"), root, ".claude/skills")
			targets := []string{"claude", "agents"}
			clone := skillClone(t, "s", map[string]string{"Guide.md": "v1"})
			writeTree(t, clone, map[string]string{"t.md": "v1"})
			l, err := ApplyWith(root, clone, oneSkill("s"), ApplyOptions{SkillTargets: targets})
			if err != nil {
				t.Fatal(err)
			}
			next := &Manifest{Manifest: 2, Name: l.Name, Version: "2", Description: "d",
				Contributes: Contributions{Templates: []CopyContribution{{Src: "t.md", Dest: ".claude/skills/s/" + base}}}}
			report := &SkillReport{}
			updateFrom(t, root, clone, next, &ApplyOptions{Old: l, SkillTargets: targets, SkillReport: report})
			if got := names(t, root, ".agents/skills/s"); !reflect.DeepEqual(got, []string{base}) {
				t.Errorf("left: %v", got)
			}
			if strings.Contains(joined(report), "left ") { // #472: nor as a file left behind
				t.Errorf("the template is reported as the user's: %v", report.Notices)
			}
		})
	}
}

// #414 A4: the git mv hint never names a file of the user's own.
func TestRenameHintLeavesOtherFilesOut(t *testing.T) {
	root := gitWorkspace(t)
	if !ignoresCase(t, root) {
		t.Skip("case-sensitive file system: the two names are different files")
	}
	const own = "notes/guide: draft"
	if err := os.MkdirAll(filepath.Join(root, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(own)), []byte("mine"), 0o600); err != nil || !containsStr(names(t, root, "notes"), "guide: draft") {
		t.Skipf("no colon in a file name here: %v", err)
	}
	m := noteManifest("demo", "notes/Guide")
	l, err := Apply(root, copiesClone(t, m, "v1"), m)
	if err != nil {
		t.Fatal(err)
	}
	commitAll(t, root)
	m = noteManifest("demo", "notes/guide")
	report := &SkillReport{}
	updateFrom(t, root, copiesClone(t, m, "v1"), m, &ApplyOptions{Old: l, SkillReport: report})
	if len(report.Notices) != 1 || !strings.Contains(report.Notices[0], `git mv --force -- "notes/Guide" "notes/guide"`) {
		t.Errorf("notices: %q", report.Notices)
	}
}

// #414 A3: a shared note from an older cg can be renamed by case also after the
// user deleted it. #472: also when the other extension already has the new name,
// but not when a file has that name.
func TestCheckFilesOwnRenameOfADeletedNote(t *testing.T) {
	for _, tt := range []struct {
		theirs []string
		file   bool // notes/x.md exists
		want   int
	}{
		{[]string{"notes/X.md"}, false, 0},
		{[]string{"notes/x.md"}, false, 0},
		{[]string{"notes/x.md"}, true, 1},
		{[]string{"notes/X.md", "notes/x.md"}, false, 1},
		{[]string{"notes/y.md"}, false, 0},
	} {
		root := t.TempDir()
		want := tt.want
		if tt.file {
			putFile(t, root, "notes/x.md", "theirs")
			if ignoresCase(t, root) {
				want = 0 // it is a's own file too
			}
		}
		recorded := map[string]InstallPaths{"a": {name: "a", copies: []string{"notes/X.md"}}, "b": {name: "b", copies: tt.theirs}}
		if got := CheckFiles(root, recorded, []*Manifest{noteManifest("a", "notes/x.md")}, nil, nil); len(got) != want {
			t.Errorf("b has %v, on disk %v: got %+v", tt.theirs, tt.file, got)
		}
	}
}

// #414 A5: a dropped skill file that is one file with a template, here because the
// user linked the template to it, isn't deleted: the template would be lost.
func TestDroppedSkillFileATemplateLinksTo(t *testing.T) {
	root := t.TempDir()
	clone := skillClone(t, "s", map[string]string{"x.md": "v1"})
	writeTree(t, clone, map[string]string{"t.md": "v1"})
	l, err := Apply(root, clone, oneSkill("s"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	putLink(t, filepath.Join("..", ".claude", "skills", "s", "x.md"), root, "docs/x.md")
	next := &Manifest{Manifest: 2, Name: l.Name, Version: "2", Description: "d",
		Contributes: Contributions{Templates: []CopyContribution{{Src: "t.md", Dest: "docs/x.md"}}}}
	updateFrom(t, root, clone, next, &ApplyOptions{Old: l})
	if got := readText(t, filepath.Join(root, "docs", "x.md")); got != "v1" {
		t.Errorf("docs/x.md = %q", got)
	}
}

// #414 A4: the git mv command also works for a path that starts with "-".
func TestRenameHintForAPathWithADash(t *testing.T) {
	root := gitWorkspace(t)
	if !ignoresCase(t, root) {
		t.Skip("case-sensitive file system: the two names are different files")
	}
	m := noteManifest("demo", "-A.md")
	l, err := Apply(root, copiesClone(t, m, "v1"), m)
	if err != nil {
		t.Fatal(err)
	}
	commitAll(t, root)
	m = noteManifest("demo", "-a.md")
	report := &SkillReport{}
	updateFrom(t, root, copiesClone(t, m, "v1"), m, &ApplyOptions{Old: l, SkillReport: report})
	if len(report.Notices) != 1 || !strings.Contains(report.Notices[0], `git mv --force -- "-A.md" "-a.md"`) {
		t.Errorf("notices: %q", report.Notices)
	}
}

// #414 A4: a link of the user's own that leads to another extension's file isn't
// renamed; that file itself is.
func TestSettleRenamesLeavesALinkAlone(t *testing.T) {
	root := t.TempDir()
	if !ignoresCase(t, root) {
		t.Skip("case-sensitive file system: another name is another file")
	}
	putFile(t, root, "notes/theirs.md", "v1")
	putFile(t, root, "notes/Moved.md", "v1")
	putLink(t, "theirs.md", root, "notes/Mine.md")
	m := noteManifest("demo", "notes/mine.md", "notes/moved.md")
	opts := &ApplyOptions{Others: map[string]InstallPaths{"b": {name: "b", copies: []string{"notes/theirs.md", "notes/Moved.md"}}}}
	SettleRenames(root, copiesClone(t, m, "v1"), m, opts)
	if len(opts.diskRenames) != 1 || opts.diskRenames[0].to != "notes/moved.md" {
		t.Errorf("renames: %+v", opts.diskRenames)
	}
}

// #414 A4: a file another program replaced after the rename was decided is left
// alone, and an undo doesn't replace one either.
func TestRenameOnDiskChecksTheFileAgain(t *testing.T) {
	root := t.TempDir()
	if !ignoresCase(t, root) {
		t.Skip("case-sensitive file system: nothing is renamed")
	}
	p := putFile(t, root, "notes/A.md", "v1")
	opts := &ApplyOptions{}
	opts.addDiskRename(root, "notes/a.md")
	if len(opts.diskRenames) != 1 {
		t.Fatalf("renames: %+v", opts.diskRenames)
	}
	other := putFile(t, root, "notes/other", "theirs")
	if err := os.Rename(other, p); err != nil {
		t.Fatal(err)
	}
	wantErr(t, renameOnDisk(root, opts.diskRenames, newSnapshot(root)), "notes/A.md changed while cg was running")

	opts.diskRenames = nil
	opts.addDiskRename(root, "notes/a.md")
	snap := newSnapshot(root)
	if err := renameOnDisk(root, opts.diskRenames, snap); err != nil {
		t.Fatal(err)
	}
	if got := names(t, root, "notes"); !reflect.DeepEqual(got, []string{"a.md"}) {
		t.Errorf("renamed: %v", got)
	}
	snap.restore()
	if got := names(t, root, "notes"); !reflect.DeepEqual(got, []string{"A.md"}) {
		t.Errorf("undone: %v", got)
	}
}

// Undoing a rename leaves a file alone that got the old name in the meantime.
func TestRestoreLeavesAnotherFileAlone(t *testing.T) {
	root := t.TempDir()
	putFile(t, root, "notes/new.md", "cg's")
	putFile(t, root, "notes/old.md", "theirs")
	snap := newSnapshot(root)
	snap.renames = []diskRename{{from: "notes/old.md", to: "notes/new.md"}}
	snap.restore()
	if got := readText(t, filepath.Join(root, "notes", "old.md")); got != "theirs" {
		t.Errorf("old.md = %q", got)
	}
}

func TestFoldNameOfLettersWithMarks(t *testing.T) {
	for _, tt := range [][2]string{
		{"\u1fb3", "\u1fbc"},       // alpha with iota subscript, small and capital
		{"\u1fb3", "\u03b1\u0345"}, // composed and decomposed
		{"\u1fbc", "\u0391\u0345"},
		{"\u0130", "i\u0307"}, // capital I with dot above
		{"caf\u00c9", "cafe\u0301"},
		{"\u03b1\u0345\u0301", "\u03ac\u0345"}, // two marks, in either order
		{"stra\u00dfe", "STRASSE"},
		{"\u1e9e", "\u00df"}, // capital and small sharp s
		{"\ufb01", "fi"},     // a ligature
		{"\u0149", "\u02bcn"},
	} {
		if a, b := foldName(tt[0]), foldName(tt[1]); a != b {
			t.Errorf("%+q folds to %+q, %+q to %+q", tt[0], a, tt[1], b)
		}
	}
	if foldName("\u03b1") == foldName("\u1fb3") {
		t.Error("a letter and the same with a mark are one")
	}
}

// #476 R1: names that count as one by letter case, by full case folding or by
// composition have one key, for every character.
func TestFoldNameOfEveryCharacter(t *testing.T) {
	full := cases.Fold()
	for r := rune(1); r <= unicode.MaxRune; r++ {
		if !utf8.ValidRune(r) {
			continue
		}
		s := "x" + string(r) + "y"
		key := foldName(s)
		for _, same := range []string{full.String(s), strings.ToUpper(s), norm.NFD.String(s), "x" + string(unicode.SimpleFold(r)) + "y"} {
			if same != s && foldName(same) != key {
				t.Errorf("%+q folds to %+q, %+q to %+q", s, key, same, foldName(same))
			}
		}
	}
}

// #476 AC2: the answer is the same on every system, before anything is written.
func TestTwoNotesThatFullFoldingMakesOne(t *testing.T) {
	root := t.TempDir()
	m := noteManifest("demo", "notes/stra\u00dfe.md", "notes/strasse.md")
	_, err := Apply(root, copiesClone(t, m, "v1"), m)
	wantErr(t, err, "are one file, or are on some systems")
	if onDisk(root, "notes") {
		t.Error("the refused install wrote something")
	}
}

// oneName reports whether the file system at root takes "ß" and "ss" as one.
func oneName(t *testing.T, root string) bool {
	t.Helper()
	p := putFile(t, root, "probe-\u00df", "")
	defer func() { _ = os.Remove(p) }()
	return onDisk(root, "probe-ss")
}

// #476 AC3: a rename that full case folding ignores is one by letter case.
func TestRenameThatFullFoldingIgnores(t *testing.T) {
	root := t.TempDir()
	if !oneName(t, root) {
		t.Skip("the two names are two files on this file system")
	}
	m := noteManifest("demo", "notes/strasse.md")
	l := mustApply(t, root, copiesClone(t, m, "v1"), m)
	putFile(t, root, "notes/strasse.md", "mine")
	m = noteManifest("demo", "notes/stra\u00dfe.md")
	next := updateFrom(t, root, copiesClone(t, m, "v1"), m, &ApplyOptions{Old: l})
	if got := names(t, root, "notes"); len(got) != 1 || norm.NFC.String(got[0]) != "stra\u00dfe.md" {
		t.Errorf("on disk: %+q", got)
	}
	if got := readText(t, filepath.Join(root, filepath.FromSlash("notes/stra\u00dfe.md"))); got != "mine" {
		t.Errorf("the edit is gone: %q", got)
	}
	if !reflect.DeepEqual(next.files(), []string{"notes/stra\u00dfe.md"}) {
		t.Errorf("recorded: %+q", next.files())
	}
}

// #476 AC3: a skill's file is renamed on disk, with a command for git. Its folder
// keeps its name on disk, so git gets no command, which would make it two folders.
func TestSkillRenameThatFullFoldingIgnores(t *testing.T) {
	const dir = ".claude/skills/s/"
	for _, tt := range []struct{ from, to, onDisk, command string }{
		{"strasse.md", "stra\u00dfe.md", "stra\u00dfe.md", "git mv --force"},
		{"strasse/a.md", "stra\u00dfe/a.md", "strasse/a.md", ""},
	} {
		root := t.TempDir()
		if !oneName(t, root) {
			t.Skip("the two names are two files on this file system")
		}
		git(t, root, "init", "-q")
		git(t, root, "config", "user.name", "t")
		git(t, root, "config", "user.email", "t@example.com")
		l := mustApply(t, root, skillClone(t, "s", map[string]string{tt.from: "v1"}), oneSkill("s"))
		commitAll(t, root)
		report := &SkillReport{}
		next := updateFrom(t, root, skillClone(t, "s", map[string]string{tt.to: "v2"}), oneSkill("s"), &ApplyOptions{Old: l, SkillReport: report})
		if !containsDest(next.files(), dir+tt.to) || readText(t, filepath.Join(root, filepath.FromSlash(dir+tt.to))) != "v2" {
			t.Errorf("%+q: recorded %+q", tt.to, next.files())
		}
		if got := joined(report); tt.command == "" && strings.Contains(got, "git mv") || !strings.Contains(got, tt.command) {
			t.Errorf("%+q: %q", tt.to, got)
		}
		if tt.command != "" {
			git(t, root, "mv", "--force", "--", dir+tt.from, dir+tt.to)
			if got := joined(report); !strings.Contains(got, "changed only the spelling of its name") {
				t.Errorf("notices: %q", got)
			}
		}
		commitAll(t, root)
		if got := names(t, root, dir+"."); len(got) != 2 {
			t.Errorf("on disk: %+q", got)
		}
		if got := gitFiles(t, root); len(got) != 2 || !slices.Contains(got, dir+tt.onDisk) {
			t.Errorf("git has %+q, want %+q", got, dir+tt.onDisk)
		}
	}
}

// gitFiles are the files git tracks at root.
func gitFiles(t *testing.T, root string) []string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "git", "-C", root, "ls-files", "-z").Output() //nolint:gosec // a folder of the test
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(norm.NFC.String(string(out)), "\x00"), "\x00")
}

// #476 R2: a renamed file whose old name can't be looked for is named.
func TestUndoNamesARenameItCantTakeBack(t *testing.T) {
	if runtime.GOOS == osWindows || os.Geteuid() == 0 {
		t.Skip("needs a folder that can't be read: not on Windows, nor as root")
	}
	for _, mode := range []os.FileMode{0o300, 0o600} { // can't be listed, can't be entered
		root := t.TempDir()
		putFile(t, root, "notes/a.md", "v1")
		dir := filepath.Join(root, "notes")
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
		snap := newSnapshot(root)
		snap.renames = []diskRename{{from: "notes/A.md", to: "notes/a.md"}}
		err := snap.undoRenames(errors.New("stopped"))
		if err := os.Chmod(dir, 0o700); err != nil { //nolint:gosec // a folder of the test
			t.Fatal(err)
		}
		wantErr(t, err, "stopped", "couldn't be put back", "notes/A.md")
	}
}

// #476 AC4: a run that stops while it renames files takes back its renames, and
// leaves what another program wrote since cg copied the files.
func TestStoppedRenameKeepsAnotherProgramsEdit(t *testing.T) {
	for _, tt := range []struct {
		name, want string
		// second is what happens to the second file, notes/B.md, after the first rename.
		second func(t *testing.T, root string)
		// fail makes the second rename itself fail.
		fail bool
	}{
		{"replaced", "notes/B.md changed while cg was running", func(t *testing.T, root string) {
			t.Helper()
			if err := os.Rename(putFile(t, root, "notes/other", "theirs"), filepath.Join(root, "notes", "B.md")); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"rename fails", "renaming notes/B.md to notes/b.md: no", func(t *testing.T, root string) {
			t.Helper()
			putFile(t, root, "notes/B.md", "theirs") // the same file, with new content
		}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			if !ignoresCase(t, root) {
				t.Skip("case-sensitive file system: nothing is renamed")
			}
			m := noteManifest("demo", "notes/A.md", "notes/B.md")
			l := mustApply(t, root, copiesClone(t, m, "v1"), m)
			m = noteManifest("demo", "notes/a.md", "notes/b.md")
			clone, opts := copiesClone(t, m, "v2"), &ApplyOptions{Old: l}
			SettleRenames(root, clone, m, opts)
			defer func() { AfterWrite = nil }()
			AfterWrite = func(rel string) error {
				switch {
				case rel == "notes/a.md":
					tt.second(t, root)
				case rel == "notes/b.md" && tt.fail:
					return errors.New("no")
				}
				return nil
			}
			_, err := ApplyWith(root, clone, m, *opts)
			wantErr(t, err, tt.want)
			if got := readText(t, filepath.Join(root, "notes", "B.md")); got != "theirs" {
				t.Errorf("B.md = %q", got)
			}
			if got := names(t, root, "notes"); !slices.Contains(got, "A.md") {
				t.Errorf("on disk: %v", got)
			}
			if got := readText(t, filepath.Join(root, "notes", "A.md")); got != "v1" {
				t.Errorf("A.md = %q", got)
			}
		})
	}
}

// #472: a dropped skill file that is one file with another the extension still has,
// through a link of its own, stays, and cg says so once.
func TestDroppedSkillFileLinkedToAKeptFile(t *testing.T) {
	const file, tmpl, other = ".claude/skills/s/x.md", "docs/t.md", ".claude/skills/s/SKILL.md"
	for _, tt := range []struct {
		name      string
		link, to  string // link becomes a link to to
		symbolic  bool
		body      string // the template's new version
		dropSkill bool   // the new version ships no skill
	}{
		{"hard link to a template", file, tmpl, false, "v1", false},
		{"hard link to a template with new content", file, tmpl, false, "v2", false},
		{"hard link, whole skill dropped", file, tmpl, false, "v2", true},
		{"hard link to another skill file", file, other, false, "v1", false},
		{"symbolic link to a template", file, tmpl, true, "v1", false},
		{"symbolic link, whole skill dropped", file, tmpl, true, "v2", true},
		{"template is a symbolic link to it", tmpl, file, true, "v1", true}, // refused while the skill stays
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			clone := skillClone(t, "s", map[string]string{"x.md": "v1"})
			writeTree(t, clone, map[string]string{"t.md": "v1"})
			m := oneSkill("s")
			m.Contributes.Templates = []CopyContribution{{Src: "t.md", Dest: tmpl}}
			l, err := Apply(root, clone, m)
			if err != nil {
				t.Fatal(err)
			}
			link, to := filepath.Join(root, filepath.FromSlash(tt.link)), filepath.Join(root, filepath.FromSlash(tt.to))
			if err := os.Remove(link); err != nil {
				t.Fatal(err)
			}
			if tt.symbolic {
				rel, err := filepath.Rel(filepath.Dir(link), to)
				if err != nil {
					t.Fatal(err)
				}
				putLink(t, rel, root, tt.link)
			} else if err := os.Link(to, link); err != nil {
				t.Skipf("no hard links here: %v", err)
			}
			if err := os.Remove(filepath.Join(clone, "skills", "s", "x.md")); err != nil {
				t.Fatal(err)
			}
			writeTree(t, clone, map[string]string{"t.md": tt.body})
			if tt.dropSkill {
				m.Contributes.Skills = nil
			}
			report := &SkillReport{}
			next := updateFrom(t, root, clone, m, &ApplyOptions{Old: l, SkillReport: report})
			if !exists(filepath.Join(root, filepath.FromSlash(file))) {
				t.Error("the file was deleted")
			}
			if got := readText(t, filepath.Join(root, filepath.FromSlash(tmpl))); got != tt.body {
				t.Errorf("the template holds %q", got)
			}
			if containsDest(next.files(), file) {
				t.Error("the file is still recorded")
			}
			with := tt.to
			if with == file {
				with = tt.link
			}
			if len(report.Notices) != 1 || !strings.HasPrefix(report.Notices[0], "left "+file+": it was one file with "+with+",") {
				t.Errorf("notices: %q", report.Notices)
			}
		})
	}
}

// #472: a file that is left is named once also when it has two paths, or another
// name on disk, and not as unmanaged when another extension has it too.
func TestLeftSkillFileNamedOnce(t *testing.T) {
	const tmpl, unreadable = "docs/t.md", "?"
	for _, tt := range []struct {
		name      string
		linked    bool   // .claude/skills links to .agents/skills
		onDisk    string // the file's name on disk
		dropSkill bool
		other     string // a file another extension records
		kept      bool   // reported as that extension's, not as left
	}{
		{"linked targets", true, "x.md", false, "", false},
		{"linked targets, whole skill dropped", true, "x.md", true, "", false},
		{"another case on disk", false, "X.md", true, "", false},
		{"another extension's too", false, "x.md", false, ".claude/skills/s/x.md", true},
		{"another extension's too, whole skill dropped", false, "x.md", true, ".claude/skills/s/x.md", true},
		{"another extension has only the template", false, "x.md", false, tmpl, false},
		{"another extension has only the template, whole skill dropped", false, "x.md", true, tmpl, false},
		{"another extension's ledger can't be read", false, "x.md", false, unreadable, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root, targets, dir := t.TempDir(), []string{"claude"}, ".claude/skills/s"
			if tt.onDisk != "x.md" && !ignoresCase(t, root) {
				t.Skip("case-sensitive file system: another name is another file")
			}
			if tt.linked {
				putFile(t, root, ".agents/skills/keep", "")
				putLink(t, filepath.Join("..", ".agents", "skills"), root, ".claude/skills")
				targets, dir = []string{"agents", "claude"}, ".agents/skills/s"
			}
			clone := skillClone(t, "s", map[string]string{"x.md": "v1"})
			writeTree(t, clone, map[string]string{"t.md": "v1"})
			m := oneSkill("s")
			m.Contributes.Templates = []CopyContribution{{Src: "t.md", Dest: tmpl}}
			l, err := ApplyWith(root, clone, m, ApplyOptions{SkillTargets: targets})
			if err != nil {
				t.Fatal(err)
			}
			folder := filepath.Join(root, filepath.FromSlash(dir))
			if err := os.Remove(filepath.Join(folder, "x.md")); err != nil {
				t.Fatal(err)
			}
			if err := os.Link(filepath.Join(root, "docs", "t.md"), filepath.Join(folder, tt.onDisk)); err != nil {
				t.Skipf("no hard links here: %v", err)
			}
			if err := os.Remove(filepath.Join(clone, "skills", "s", "x.md")); err != nil {
				t.Fatal(err)
			}
			writeTree(t, clone, map[string]string{"t.md": "v2"})
			if tt.dropSkill {
				m.Contributes.Skills = nil
			}
			report := &SkillReport{}
			opts := &ApplyOptions{Old: l, SkillTargets: targets, SkillReport: report}
			notices, kept := 1, 0
			if tt.other != "" {
				opts.Others = map[string]InstallPaths{"b": {name: "b", copies: []string{tt.other}, Unreadable: tt.other == unreadable},
					"c": {name: "c", copies: []string{tmpl}}}
			}
			if tt.kept { // by b alone: c has only the template
				notices, kept = 0, 1
			}
			updateFrom(t, root, clone, m, opts)
			if !exists(filepath.Join(folder, "x.md")) {
				t.Error("the file was deleted")
			}
			if len(report.Notices) != notices || len(report.KeptFiles) != kept {
				t.Errorf("notices %q, kept %+v", report.Notices, report.KeptFiles)
			}
			if kept == 1 && len(report.KeptFiles) == 1 && (report.KeptFiles[0].Other != "b" || report.KeptFiles[0].Unreadable != (tt.other == unreadable)) {
				t.Errorf("kept %+v", report.KeptFiles)
			}
		})
	}
}

// #472: a dropped skill file that is a hard link to a skill file whose content
// changes doesn't make that one look edited.
func TestDroppedLinkToAChangedSkillFile(t *testing.T) {
	for _, tt := range []struct{ name, old, next string }{
		{"same name", "m.md", "m.md"},
		{"renamed by case", "M.md", "m.md"},
	} {
		for _, link := range []string{"a.md", "z.md"} { // before and after it in order
			t.Run(tt.name+", "+link, func(t *testing.T) {
				root := t.TempDir()
				if tt.old != tt.next && !ignoresCase(t, root) {
					t.Skip("case-sensitive file system: the two names are different files")
				}
				clone := skillClone(t, "s", map[string]string{tt.old: "v1", link: "other"})
				l, err := Apply(root, clone, oneSkill("s"))
				if err != nil {
					t.Fatal(err)
				}
				dir := filepath.Join(root, ".claude", "skills", "s")
				if err := os.Remove(filepath.Join(dir, link)); err != nil {
					t.Fatal(err)
				}
				if err := os.Link(filepath.Join(dir, tt.old), filepath.Join(dir, link)); err != nil {
					t.Skipf("no hard links here: %v", err)
				}
				next := skillClone(t, "s", map[string]string{tt.next: "v2"})
				report := &SkillReport{}
				updateFrom(t, root, next, oneSkill("s"), &ApplyOptions{Old: l, SkillReport: report})
				if got := readText(t, filepath.Join(dir, tt.next)); got != "v2" {
					t.Errorf("%s holds %q", tt.next, got)
				}
				if got := readText(t, filepath.Join(dir, link)); got != "v1" {
					t.Errorf("%s holds %q", link, got)
				}
				if n := strings.Count(joined(report), "left "); n != 1 {
					t.Errorf("notices: %q", report.Notices)
				}
			})
		}
	}
}

// #472: a skill file renamed only by case, on a file system where the user made the
// other name a link: two entries, so nothing is renamed and the old one is left.
func TestCaseRenameWithALinkOfTheOtherName(t *testing.T) {
	for _, mode := range []SkillMode{SkillsApply, SkillsRestore} {
		for _, symbolic := range []bool{false, true} {
			t.Run(fmt.Sprintf("restore %v, symbolic %v", mode == SkillsRestore, symbolic), func(t *testing.T) {
				root := t.TempDir()
				if ignoresCase(t, root) {
					t.Skip("case-insensitive file system: the two names are one entry")
				}
				l, err := Apply(root, skillClone(t, "s", map[string]string{"Foo.md": "v1"}), oneSkill("s"))
				if err != nil {
					t.Fatal(err)
				}
				dir := filepath.Join(root, ".claude", "skills", "s")
				old, now := filepath.Join(dir, "Foo.md"), filepath.Join(dir, "foo.md")
				if symbolic {
					if err := os.Rename(old, now); err != nil {
						t.Fatal(err)
					}
					putLink(t, "foo.md", root, ".claude/skills/s/Foo.md")
				} else if err := os.Link(old, now); err != nil {
					t.Skipf("no hard links here: %v", err)
				}
				report := &SkillReport{}
				next := updateFrom(t, root, skillClone(t, "s", map[string]string{"foo.md": "v2"}), oneSkill("s"),
					&ApplyOptions{Old: l, SkillMode: mode, SkillReport: report})
				if info, err := os.Lstat(now); err != nil || !info.Mode().IsRegular() || readText(t, now) != "v2" {
					t.Errorf("foo.md isn't the new version (%v)", err)
				}
				if _, err := os.Lstat(old); err != nil {
					t.Errorf("Foo.md is gone: %v", err)
				}
				if containsDest(next.files(), ".claude/skills/s/Foo.md") {
					t.Error("Foo.md is still recorded")
				}
				if len(report.Notices) != 1 || !strings.HasPrefix(report.Notices[0], "left .claude/skills/s/Foo.md: ") {
					t.Errorf("notices: %q", report.Notices)
				}
			})
		}
	}
}

// #472: another program makes the other name a file of its own after the plan: the
// rename would replace it, so the run stops, and undoing the run leaves it alone.
func TestSkillRenameStopsAtASecondEntry(t *testing.T) {
	root := t.TempDir()
	if ignoresCase(t, root) {
		t.Skip("case-insensitive file system: there is no second entry")
	}
	putFile(t, root, ".claude/skills/s/Foo.md", "v1")
	plan := &skillPlan{paths: []skillPathPlan{{dest: ".claude/skills/s/foo.md", op: opWrite, data: []byte("v2"), mode: 0o644, renameFrom: ".claude/skills/s/Foo.md"}}}
	snap := newSnapshot(root)
	if err := captureSkills(root, plan, snap); err != nil {
		t.Fatal(err)
	}
	putFile(t, root, ".claude/skills/s/foo.md", "theirs")
	err := applySkills(root, plan, &Ledger{Files: map[string]string{}}, snap, &SkillReport{})
	wantErr(t, snap.undo(err), "changed while cg was running")
	if got := readText(t, filepath.Join(root, ".claude", "skills", "s", "foo.md")); got != "theirs" {
		t.Errorf("foo.md holds %q", got)
	}
}

// #472: the notice doesn't call a template the user deleted one file with its link.
func TestLeftLinkToADeletedTemplate(t *testing.T) {
	root := t.TempDir()
	clone := skillClone(t, "s", map[string]string{"x.md": "v1"})
	writeTree(t, clone, map[string]string{"t.md": "v1"})
	m := oneSkill("s")
	m.Contributes.Templates = []CopyContribution{{Src: "t.md", Dest: "docs/t.md"}}
	l, err := Apply(root, clone, m)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(root, ".claude", "skills", "s", "x.md"), filepath.Join(root, "docs", "t.md"), filepath.Join(clone, "skills", "s", "x.md")} {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	putLink(t, "../../../docs/t.md", root, ".claude/skills/s/x.md")
	report := &SkillReport{}
	updateFrom(t, root, clone, m, &ApplyOptions{Old: l, SkillReport: report})
	if len(report.Notices) != 1 || !strings.Contains(report.Notices[0], "it is a link to docs/t.md, which the extension still has but which wasn't there") {
		t.Errorf("notices: %q", report.Notices)
	}
}

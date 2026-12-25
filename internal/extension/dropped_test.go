package extension

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// linkFile makes link, a file that is there, a link to the file to.
func linkFile(t *testing.T, root, to, link string, symbolic bool) {
	t.Helper()
	abs := func(rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }
	if err := os.Remove(abs(link)); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if symbolic {
		rel, err := filepath.Rel(filepath.Dir(abs(link)), abs(to))
		if err != nil {
			t.Fatal(err)
		}
		putLink(t, rel, root, link)
	} else if err := os.Link(abs(to), abs(link)); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
}

func mustApply(t *testing.T, root, clone string, m *Manifest, targets ...string) *Ledger {
	t.Helper()
	l, err := ApplyWith(root, clone, m, ApplyOptions{SkillTargets: targets})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// bothHooks is a manifest with each file as a hook wrapper and a git-hook script.
func bothHooks(names ...string) *Manifest {
	m := &Manifest{Manifest: 1, Name: "demo", Version: "1", Description: "d"}
	for _, n := range names {
		m.Contributes.Hooks = append(m.Contributes.Hooks, HookContribution{Event: "Stop", Wrapper: n})
		m.Contributes.GitHooks = append(m.Contributes.GitHooks, GitHookContribution{Hook: "pre-push", Script: n})
	}
	return m
}

// #504 R1: a dropped note or hook file that is a link to a file the extension
// still has stays, and cg says so once.
func TestDroppedFileLinkedToAKeptFile(t *testing.T) {
	hook := func(name string) string { return hooksDirRel + "/demo-" + name }
	git := func(name string) string { return ".cg/git-hooks/pre-push.d/demo-" + name }
	for _, tt := range []struct {
		name          string
		symbolic      bool
		old, next     *Manifest
		dropped, kept []string
	}{
		{"note, hard link", false, noteManifest("demo", "notes/x.md", "notes/y.md"), noteManifest("demo", "notes/y.md"), []string{"notes/x.md"}, []string{"notes/y.md"}},
		{"note, symbolic link", true, noteManifest("demo", "notes/x.md", "notes/y.md"), noteManifest("demo", "notes/y.md"), []string{"notes/x.md"}, []string{"notes/y.md"}},
		{"hooks, symbolic link", true, bothHooks("x.sh", "y.sh"), bothHooks("y.sh"), []string{hook("x.sh"), git("x.sh")}, []string{hook("y.sh"), git("y.sh")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root, clone := t.TempDir(), copiesClone(t, tt.old, "v1")
			writeTree(t, clone, map[string]string{"x.sh": "x", "y.sh": "y"})
			l := mustApply(t, root, clone, tt.old)
			for i := range tt.dropped {
				linkFile(t, root, tt.kept[i], tt.dropped[i], tt.symbolic)
			}
			report := &SkillReport{}
			var others map[string]InstallPaths
			if len(tt.next.Contributes.Hooks) > 0 { // it can't have hook files named after demo
				others = map[string]InstallPaths{"zed": {name: "zed", Unreadable: true}}
			}
			next := updateFrom(t, root, clone, tt.next, &ApplyOptions{Old: l, Others: others, SkillReport: report})
			if len(report.Notices) != len(tt.dropped) || len(report.KeptFiles) != 0 {
				t.Fatalf("notices %q, kept %+v", report.Notices, report.KeptFiles)
			}
			for i, d := range tt.dropped {
				if !onDisk(root, d) || containsDest(next.files(), d) {
					t.Errorf("%s was deleted or is still recorded", d)
				}
				if !strings.Contains(joined(report), "left "+d+": it was one file with "+tt.kept[i]+", which the extension still has") {
					t.Errorf("notices: %q", report.Notices)
				}
			}
			if len(tt.next.Contributes.Hooks) > 0 {
				if got := registered(t, root, "Stop"); !reflect.DeepEqual(got, []string{hook("y.sh")}) {
					t.Errorf("registered: %v", got)
				}
			}
		})
	}
}

// #504 R2: two names of a note that differ only by case, one a link to the other:
// the new version's name is the note, and the old one is a dropped file.
func TestCaseRenameOfALinkedNote(t *testing.T) {
	for _, tt := range []struct {
		name     string
		symbolic bool
		newLinks bool // the new name is the link
		body     string
		stays    bool
	}{
		{"hard link", false, true, "v1", true},
		{"hard link, new content", false, true, "v2", false}, // two files once it is written
		{"old name a symbolic link", true, false, "v2", true},
		{"new name a symbolic link", true, true, "v2", true},
	} {
		for _, skill := range []bool{false, true} { // the old name was a skill file's
			t.Run(tt.name+map[bool]string{true: ", from a skill"}[skill], func(t *testing.T) {
				root := t.TempDir()
				if ignoresCase(t, root) {
					t.Skip("case-insensitive file system: the two names are one entry")
				}
				dir := "notes"
				m := noteManifest("demo", "notes/Foo.md")
				clone := copiesClone(t, m, "v1")
				if skill {
					dir, m, clone = ".claude/skills/s", oneSkill("s"), skillClone(t, "s", map[string]string{"Foo.md": "v1"})
				}
				l := mustApply(t, root, clone, m)
				old, now := dir+"/Foo.md", dir+"/foo.md"
				if tt.newLinks {
					linkFile(t, root, old, now, tt.symbolic)
				} else {
					if err := os.Rename(filepath.Join(root, old), filepath.Join(root, now)); err != nil {
						t.Fatal(err)
					}
					linkFile(t, root, now, old, tt.symbolic)
				}
				m = noteManifest("demo", now)
				report := &SkillReport{}
				next := updateFrom(t, root, copiesClone(t, m, tt.body), m, &ApplyOptions{Old: l, SkillReport: report})
				if got := readText(t, filepath.Join(root, now)); got != tt.body {
					t.Errorf("%s holds %q", now, got)
				}
				if !reflect.DeepEqual(next.files(), []string{now}) || len(next.Pending) != 0 {
					t.Errorf("recorded %v, pending %v", next.files(), next.Pending)
				}
				stays := tt.stays || skill // the plan for skill files is made before anything is written
				if onDisk(root, old) != stays || strings.Count(joined(report), "left "+old+": ") != map[bool]int{true: 1}[stays] {
					t.Errorf("%s there: %v, notices %q", old, onDisk(root, old), report.Notices)
				}
			})
		}
	}
}

// #504 R2: the same for a note that becomes a file of a skill.
func TestCaseRenameOfALinkedNoteToASkillFile(t *testing.T) {
	root := t.TempDir()
	if ignoresCase(t, root) {
		t.Skip("case-insensitive file system: the two names are one entry")
	}
	const old, now = ".claude/skills/s/Foo.md", ".claude/skills/s/foo.md"
	m := noteManifest("demo", old)
	l := mustApply(t, root, copiesClone(t, m, "v1"), m)
	linkFile(t, root, old, now, false)
	report := &SkillReport{}
	next := updateFrom(t, root, skillClone(t, "s", map[string]string{"foo.md": "v1"}), oneSkill("s"), &ApplyOptions{Old: l, SkillReport: report})
	if !onDisk(root, old) || !onDisk(root, now) || containsDest(next.files(), old) || !containsDest(next.files(), now) {
		t.Errorf("recorded %v, on disk %v", next.files(), names(t, root, ".claude/skills/s"))
	}
	if n := strings.Count(joined(report), "left "+old+": it was one file with "+now); n != 1 || len(report.Notices) != 1 {
		t.Errorf("notices: %q", report.Notices)
	}
}

// #504 R3: only an extension that records a dropped file is named as having it.
// Where another one has just the file it is a link to, the file is left.
func TestDroppedFileLinkedToAnothersFile(t *testing.T) {
	const theirs = "notes/n.md"
	for _, skill := range []bool{false, true} {
		for _, shared := range []bool{false, true} { // b records the dropped file too
			for _, remove := range []bool{false, true} {
				root, dropped := t.TempDir(), "docs/x.md"
				m, next := noteManifest("demo", dropped, "docs/z.md"), noteManifest("demo", "docs/z.md")
				clone := copiesClone(t, m, "v1")
				if skill {
					dropped, m, next = ".claude/skills/s/x.md", oneSkill("s"), oneSkill("s")
					clone = skillClone(t, "s", map[string]string{"x.md": "v1"})
				}
				l := mustApply(t, root, clone, m)
				putFile(t, root, theirs, "v1")
				linkFile(t, root, theirs, dropped, false)
				others := map[string]InstallPaths{"demo": {name: "demo", copies: l.files()}, "c": {name: "c", copies: []string{theirs}}}
				if shared {
					others["b"] = InstallPaths{name: "b", copies: []string{dropped}}
				}
				report := &SkillReport{}
				opts := &ApplyOptions{Old: l, Others: others, ExtensionName: "demo", SkillReport: report}
				if remove {
					if err := RemoveSkills(root, l, opts, report); err != nil {
						t.Fatal(err)
					}
					if _, err := Reverse(root, KeepOthersFiles(root, l, others, report)); err != nil {
						t.Fatal(err)
					}
				} else {
					if skill {
						clone = skillClone(t, "s", nil)
					}
					updateFrom(t, root, clone, next, opts)
				}
				if !onDisk(root, dropped) || readText(t, filepath.Join(root, "notes", "n.md")) != "v1" {
					t.Errorf("skill %v, shared %v, remove %v: a file is gone", skill, shared, remove)
				}
				var kept []KeptFile
				notices := []string{"left " + dropped + ": it was one file with notes/n.md, which extension \"c\" has, so cg didn't delete it and no longer manages it"}
				if shared {
					kept, notices = []KeptFile{{Path: dropped, Other: "b"}}, nil
				}
				if !reflect.DeepEqual(report.KeptFiles, kept) || !reflect.DeepEqual(report.Notices, notices) {
					t.Errorf("skill %v, shared %v, remove %v: kept %+v, notices %q", skill, shared, remove, report.KeptFiles, report.Notices)
				}
			}
		}
	}
}

// #504 R4: a skill installed for two targets whose folders are one place has each
// file once: an update writes it once, whatever the user did to it before.
func TestLinkedTargetsHaveEachFileOnce(t *testing.T) {
	const folder = ".agents/skills/s/"
	for _, targets := range [][]string{{"claude", "agents"}, {"agents", "claude"}} {
		for _, tt := range []struct{ name, next, body, disk string }{ // disk is the user's version, "" for a deleted file
			{"renamed", "foo.md", "v1", "v1"},
			{"renamed, new content", "foo.md", "v2", "v1"},
			{"renamed, edited", "foo.md", "v2", "mine"},
			{"new content", "Foo.md", "v2", "v1"},
			{"edited", "Foo.md", "v2", "mine"},
			{"deleted", "Foo.md", "v2", ""},
			{"dropped", "", "", "v1"},
			{"dropped, edited", "", "", "mine"},
		} {
			t.Run(targets[0]+" first, "+tt.name, func(t *testing.T) {
				root := gitWorkspace(t)
				renamed := tt.next == "foo.md"
				if renamed && !ignoresCase(t, root) {
					t.Skip("case-sensitive file system: the two names are different files")
				}
				putFile(t, root, ".agents/skills/keep", "")
				putLink(t, filepath.Join("..", ".agents", "skills"), root, ".claude/skills")
				l := mustApply(t, root, skillClone(t, "s", map[string]string{"Foo.md": "v1"}), oneSkill("s"), targets...)
				file := filepath.Join(root, filepath.FromSlash(folder), "Foo.md")
				if tt.disk == "" {
					if err := os.Remove(file); err != nil {
						t.Fatal(err)
					}
				} else {
					putFile(t, root, folder+"Foo.md", tt.disk)
				}
				commitAll(t, root)
				files, want := map[string]string{}, []string{"SKILL.md"}
				if tt.next != "" {
					files[tt.next], want = tt.body, []string{"Foo.md", "SKILL.md"}
				}
				if renamed {
					want = []string{"SKILL.md", "foo.md"}
				}
				report := &SkillReport{}
				next := updateFrom(t, root, skillClone(t, "s", files), oneSkill("s"), &ApplyOptions{Old: l, SkillTargets: targets, SkillReport: report})
				if got := names(t, root, strings.TrimSuffix(folder, "/")); !reflect.DeepEqual(got, want) {
					t.Errorf("files: %v", got)
				}
				if len(next.files()) != 2*len(want) || len(next.Files) != 2*len(want) {
					t.Errorf("recorded %v, %v", next.files(), next.Files)
				}
				if tt.next != "" {
					if got := readText(t, filepath.Join(root, filepath.FromSlash(folder), tt.next)); got != tt.body {
						t.Errorf("%s holds %q", tt.next, got)
					}
				}
				notices := 0
				if tt.disk != "v1" {
					notices++
				}
				if renamed {
					notices++
					git(t, root, "mv", "--force", folder+"Foo.md", folder+"foo.md") // the command cg prints
					if !strings.Contains(joined(report), `git mv --force -- "`+folder+`Foo.md" "`+folder+`foo.md"`) {
						t.Errorf("no usable git mv: %q", report.Notices)
					}
				}
				if len(report.Notices) != notices {
					t.Errorf("notices: %q", report.Notices)
				}
			})
		}
	}
}

// #504 R4: the command after a rename of a folder by letter case names the old
// spelling and the new one, by the path git knows, in both orders of the targets.
func TestLinkedTargetsRenamedFolder(t *testing.T) {
	const folder = ".agents/skills/s/"
	for i := range 4 {
		root, orders := linkedTargets(t)
		if !ignoresCase(t, root) {
			t.Skip("case-sensitive file system: the two names are different folders")
		}
		targets, old := orders[i%2], "Refs/"+[]string{"a.md", "A.md"}[i/2] // the file's name can change too
		if err := os.Remove(filepath.Join(root, ".claude", "skills")); err != nil {
			t.Fatal(err)
		}
		putLink(t, filepath.Join("..", ".agents", "skills"), root, ".claude/skills")
		git(t, root, "init", "-q")
		git(t, root, "config", "user.name", "t")
		git(t, root, "config", "user.email", "t@example.com")
		l := mustApply(t, root, skillClone(t, "s", map[string]string{old: "v1"}), oneSkill("s"), targets...)
		commitAll(t, root)
		report := &SkillReport{}
		next := updateFrom(t, root, skillClone(t, "s", map[string]string{"refs/a.md": "v2"}), oneSkill("s"), &ApplyOptions{Old: l, SkillTargets: targets, SkillReport: report})
		if got := readText(t, filepath.Join(root, ".agents", "skills", "s", "refs", "a.md")); got != "v2" || len(next.files()) != 4 {
			t.Errorf("%v: a.md holds %q, recorded %v", targets, got, next.files())
		}
		if len(report.Notices) != 1 || !strings.Contains(report.Notices[0], `git mv --force -- "`+folder+old+`" "`+folder+`refs/a.md"`) {
			t.Errorf("%v: %q", targets, report.Notices)
		}
		git(t, root, "mv", "--force", "--", folder+old, folder+"refs/a.md")
	}
}

// #504 R2: the old name is a link to the new one, which isn't there yet.
func TestCaseRenameOfALinkToNothing(t *testing.T) {
	root := t.TempDir()
	if ignoresCase(t, root) {
		t.Skip("case-insensitive file system: the two names are one entry")
	}
	m := noteManifest("demo", "notes/Foo.md")
	l := mustApply(t, root, copiesClone(t, m, "v1"), m)
	if err := os.Remove(filepath.Join(root, "notes", "Foo.md")); err != nil {
		t.Fatal(err)
	}
	putLink(t, "foo.md", root, "notes/Foo.md")
	m = noteManifest("demo", "notes/foo.md")
	report := &SkillReport{}
	next := updateFrom(t, root, copiesClone(t, m, "v2"), m, &ApplyOptions{Old: l, SkillReport: report})
	if !onDisk(root, "notes/Foo.md") || !reflect.DeepEqual(next.files(), []string{"notes/foo.md"}) || strings.Count(joined(report), "left notes/Foo.md: ") != 1 {
		t.Errorf("recorded %v, notices %q", next.files(), report.Notices)
	}
}

// A folder the user made in a note's place isn't a link to the note's new name.
func TestCaseRenameWithAFolderInPlace(t *testing.T) {
	root := t.TempDir()
	if ignoresCase(t, root) {
		t.Skip("case-insensitive file system: the two names are one entry")
	}
	m := noteManifest("demo", "notes/Foo.md")
	l := mustApply(t, root, copiesClone(t, m, "v1"), m)
	if err := os.Remove(filepath.Join(root, "notes", "Foo.md")); err != nil {
		t.Fatal(err)
	}
	putFile(t, root, "notes/Foo.md/mine", "mine")
	m = noteManifest("demo", "notes/foo.md")
	report := &SkillReport{}
	next := updateFrom(t, root, copiesClone(t, m, "v2"), m, &ApplyOptions{Old: l, SkillReport: report})
	if readText(t, filepath.Join(root, "notes", "Foo.md", "mine")) != "mine" || !reflect.DeepEqual(next.files(), []string{"notes/foo.md"}) || len(report.Notices) != 0 {
		t.Errorf("recorded %v, notices %q", next.files(), report.Notices)
	}
}

// A folder of one target that is a link to the old spelling of the other's: there is
// no old name to rename from, and the update goes through.
func TestRenamedFolderThatIsALink(t *testing.T) {
	root := t.TempDir()
	if ignoresCase(t, root) {
		t.Skip("case-insensitive file system: the two names are one folder")
	}
	l := mustApply(t, root, skillClone(t, "s", map[string]string{"Refs/a.md": "v1"}), oneSkill("s"), "agents")
	putFile(t, root, ".claude/skills/s/keep", "")
	putLink(t, filepath.Join("..", "..", "..", ".agents", "skills", "s", "Refs"), root, ".claude/skills/s/refs")
	updateFrom(t, root, skillClone(t, "s", map[string]string{"refs/a.md": "v2"}), oneSkill("s"),
		&ApplyOptions{Old: l, SkillTargets: []string{"claude", "agents"}, Force: true})
	for _, d := range []string{".claude", ".agents"} {
		if got := readText(t, filepath.Join(root, d, "skills", "s", "refs", "a.md")); got != "v2" {
			t.Errorf("%s: %q", d, got)
		}
	}
}

// #504 R1: writing the new version separates a hard link to the file that stays, so
// the dropped one is a file of its own: unedited, it goes, as any dropped file.
func TestDroppedHardLinkThatWritingSeparates(t *testing.T) {
	wrapper, script := hooksDirRel+"/demo-", ".cg/git-hooks/pre-push.d/demo-"
	root, clone := t.TempDir(), t.TempDir()
	old, next := bothHooks("x.sh", "y.sh"), bothHooks("y.sh")
	old.Contributes.Notes = noteManifest("demo", "notes/x.md", "notes/y.md").Contributes.Notes
	next.Contributes.Notes = noteManifest("demo", "notes/y.md").Contributes.Notes
	writeTree(t, clone, map[string]string{"x.sh": "same", "y.sh": "same"})
	for _, n := range old.Contributes.Notes {
		writeTree(t, clone, map[string]string{n.Src: "v1"})
	}
	l := mustApply(t, root, clone, old)
	pairs := [][2]string{{"notes/y.md", "notes/x.md"}, {wrapper + "y.sh", wrapper + "x.sh"}, {script + "y.sh", script + "x.sh"}}
	for _, p := range pairs {
		linkFile(t, root, p[0], p[1], false)
	}
	for _, n := range next.Contributes.Notes {
		writeTree(t, clone, map[string]string{n.Src: "v2"})
	}
	report := &SkillReport{}
	updateFrom(t, root, clone, next, &ApplyOptions{Old: l, SkillReport: report})
	for _, p := range pairs {
		if !onDisk(root, p[0]) || onDisk(root, p[1]) {
			t.Errorf("%s there: %v, %s there: %v", p[0], onDisk(root, p[0]), p[1], onDisk(root, p[1]))
		}
	}
	if len(report.Notices) != 0 {
		t.Errorf("notices: %q", report.Notices)
	}
}

// #504 R4: a skill whose targets become one place after it was installed for one of
// them has its record there too.
func TestLinkedTargetAddedLater(t *testing.T) {
	root := t.TempDir()
	putFile(t, root, ".agents/skills/keep", "")
	putLink(t, filepath.Join("..", ".agents", "skills"), root, ".claude/skills")
	l := mustApply(t, root, skillClone(t, "s", map[string]string{"x.md": "v1"}), oneSkill("s"), "claude")
	next := updateFrom(t, root, skillClone(t, "s", map[string]string{"x.md": "v2"}), oneSkill("s"),
		&ApplyOptions{Old: l, SkillTargets: []string{"agents", "claude"}})
	if got := readText(t, filepath.Join(root, ".agents", "skills", "s", "x.md")); got != "v2" || len(next.files()) != 4 {
		t.Errorf("x.md holds %q, recorded %v", got, next.files())
	}
}

// #504 R1: hook files that are renamed by letter case, where the user made the new
// name a link to the old one: writing the new ones separates them, and the old
// ones, which cg never deleted here, stay and are named.
func TestCaseRenameOfLinkedHooks(t *testing.T) {
	root := t.TempDir()
	if ignoresCase(t, root) {
		t.Skip("case-insensitive file system: the two names are one entry")
	}
	m := bothHooks("Foo.sh")
	clone := t.TempDir()
	writeTree(t, clone, map[string]string{"Foo.sh": "v1", "foo.sh": "v2"})
	l := mustApply(t, root, clone, m)
	wrapper, script := hooksDirRel+"/demo-", ".cg/git-hooks/pre-push.d/demo-"
	linkFile(t, root, wrapper+"Foo.sh", wrapper+"foo.sh", false)
	linkFile(t, root, script+"Foo.sh", script+"foo.sh", false)
	report := &SkillReport{}
	next := updateFrom(t, root, clone, bothHooks("foo.sh"), &ApplyOptions{Old: l, SkillReport: report})
	for _, p := range []string{wrapper, script} {
		if readText(t, filepath.Join(root, p+"Foo.sh")) != "v1" || readText(t, filepath.Join(root, p+"foo.sh")) != "v2" {
			t.Errorf("%s: wrong content", p)
		}
		if strings.Count(joined(report), "left "+p+"Foo.sh: ") != 1 {
			t.Errorf("notices: %q", report.Notices)
		}
	}
	if !reflect.DeepEqual(next.files(), []string{script + "foo.sh", wrapper + "foo.sh"}) || !reflect.DeepEqual(registered(t, root, "Stop"), []string{wrapper + "foo.sh"}) {
		t.Errorf("recorded %v, registered %v", next.files(), registered(t, root, "Stop"))
	}
}

func linkedTargets(t *testing.T) (root string, orders [][]string) {
	t.Helper()
	root = t.TempDir()
	putFile(t, root, ".agents/skills/keep", "")
	folder := ".agents"
	if ignoresCase(t, root) {
		folder = ".Agents" // a link can spell the folder in another way
	}
	putLink(t, filepath.Join("..", folder, "skills"), root, ".claude/skills")
	return root, [][]string{{"claude", "agents"}, {"agents", "claude"}}
}

// #504 R4: a skill that moves from one target to the other, where both are one
// folder, gets a file the user deleted back: it isn't only recorded.
func TestLinkedTargetsMoveOfADeletedFile(t *testing.T) {
	root, _ := linkedTargets(t)
	l := mustApply(t, root, skillClone(t, "s", map[string]string{"x.md": "v1"}), oneSkill("s"), "claude")
	file := filepath.Join(root, ".agents", "skills", "s", "x.md")
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	git(t, root, "init", "-q") // a deleted file is asked about
	git(t, root, "config", "user.name", "t")
	git(t, root, "config", "user.email", "t@example.com")
	commitAll(t, root)
	next := updateFrom(t, root, skillClone(t, "s", map[string]string{"x.md": "v2"}), oneSkill("s"), &ApplyOptions{Old: l, SkillTargets: []string{"agents"}})
	if got := readText(t, file); got != "v2" || next.Files[".agents/skills/s/x.md"] == "" {
		t.Errorf("x.md holds %q, recorded %v", got, next.Files)
	}
}

// #504 R4: a failed update puts a dropped file back whose place became a folder,
// whichever path the plan has for it.
func TestLinkedTargetsUndo(t *testing.T) {
	for i := range 2 {
		root, orders := linkedTargets(t)
		targets := orders[i]
		l := mustApply(t, root, skillClone(t, "s", map[string]string{"x": "v1"}), oneSkill("s"), targets...)
		before := tree(t, filepath.Join(root, ".agents"))
		skillWriteHook = func(dest string) error {
			if strings.HasSuffix(dest, "/z.md") {
				return errors.New("disk full")
			}
			return nil
		}
		t.Cleanup(func() { skillWriteHook = nil })
		m := oneSkill("s")
		_, err := ApplyWith(root, skillClone(t, "s", map[string]string{"x/sub/y.md": "v2", "z.md": "v2"}), m, ApplyOptions{Old: l, SkillTargets: targets})
		skillWriteHook = nil
		wantErr(t, err, "disk full")
		if strings.Contains(err.Error(), "couldn't be put back") {
			t.Errorf("%v: %v", targets, err)
		}
		if after := tree(t, filepath.Join(root, ".agents")); !reflect.DeepEqual(after, before) {
			t.Errorf("%v: %v, was %v", targets, after, before)
		}
	}
}

// #504 R4: a note under one target's folder that becomes a file of a skill for both
// has its record under either path.
func TestLinkedTargetsNoteToSkillFile(t *testing.T) {
	for i := range 2 {
		root, orders := linkedTargets(t)
		m := noteManifest("demo", ".agents/skills/s/x.md")
		l := mustApply(t, root, copiesClone(t, m, "v1"), m)
		updateFrom(t, root, skillClone(t, "s", map[string]string{"x.md": "v2"}), oneSkill("s"), &ApplyOptions{Old: l, SkillTargets: orders[i]})
		if got := readText(t, filepath.Join(root, ".agents", "skills", "s", "x.md")); got != "v2" {
			t.Errorf("%v: %q", orders[i], got)
		}
	}
}

// #504 R5: removing a skill names the workspace's own file in it once.
func TestLinkedTargetsRemoveNamesAFileOnce(t *testing.T) {
	root, orders := linkedTargets(t)
	l := mustApply(t, root, skillClone(t, "s", nil), oneSkill("s"), orders[0]...)
	putFile(t, root, ".agents/skills/s/"+SkillLocalFile, "mine")
	report := &SkillReport{}
	if err := RemoveSkills(root, l, &ApplyOptions{ExtensionName: "demo"}, report); err != nil {
		t.Fatal(err)
	}
	if len(report.Notices) != 1 {
		t.Errorf("notices: %q", report.Notices)
	}
}

// #504 R4: two target folders of their own stay two, also when a file in one is a
// hard link to the other's and becomes a folder.
func TestHardLinkedSkillFilesAreTwo(t *testing.T) {
	root := t.TempDir()
	targets := []string{"claude", "agents"}
	l := mustApply(t, root, skillClone(t, "s", map[string]string{"x": "v1"}), oneSkill("s"), targets...)
	linkFile(t, root, ".claude/skills/s/x", ".agents/skills/s/x", false)
	updateFrom(t, root, skillClone(t, "s", map[string]string{"x/y.md": "v2"}), oneSkill("s"), &ApplyOptions{Old: l, SkillTargets: targets})
	for _, d := range []string{".claude", ".agents"} {
		if got := readText(t, filepath.Join(root, d, "skills", "s", "x", "y.md")); got != "v2" {
			t.Errorf("%s: %q", d, got)
		}
	}
}

package extension

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// #414 B1, B2: names with a control character, and Windows device names, are
// refused where cg installs, on every system, with the extension and the fix.
func TestCheckDestinationsRefusesNames(t *testing.T) {
	for dest, want := range map[string]string{
		"notes/a\x01.md":     "control character",
		"notes/a\nb/n.md":    "control character",
		"notes/a\x7f.md":     "control character",
		"notes/a\u0085.md":   "control character",
		"notes/nul":          "device",
		"notes/con.md":       "device",
		"notes/COM1.txt":     "device",
		"notes/lpt\u00b9.md": "device",
		"notes/aux/n.md":     "device",
		`notes\prn\n.md`:     "device",
		"notes/nul:x.md":     "device",
		"notes/console.md":   "",
		"notes/com10.md":     "",
		"notes/a.nul":        "",
		"notes/\u200bn.md":   "", // invisible, but not a control character
	} {
		note := noteManifest("demo", dest)
		tmpl := noteManifest("demo")
		tmpl.Contributes.Templates = note.Contributes.Notes
		for kind, m := range map[string]*Manifest{"note": note, "template": tmpl} {
			err := CheckDestinations(t.TempDir(), m, nil, "")
			if want == "" {
				if err != nil {
					t.Errorf("%s %q: %v", kind, dest, err)
				}
				continue
			}
			if err == nil {
				t.Errorf("%s %q isn't refused", kind, dest)
				continue
			}
			for _, part := range []string{want, "cg extension remove", "rename the file"} {
				if !strings.Contains(err.Error(), part) {
					t.Errorf("%s %q: err = %q, want %q in it", kind, dest, err, part)
				}
			}
			if strings.ContainsAny(err.Error(), "\x01\n\x7f\u0085") {
				t.Errorf("%s %q: the error isn't neutralised: %q", kind, dest, err)
			}
		}
		// `cg extension resolve` still works on what is installed (B5).
		if err := CheckCopyDestination(t.TempDir(), dest); err != nil && runtime.GOOS != "windows" {
			t.Errorf("resolve of %q: %v", dest, err)
		}
	}
}

// Hook files are refused for a control character only.
func TestCheckDestinationsRefusesHookNames(t *testing.T) {
	for script, refused := range map[string]bool{"a\x01.sh": true, "a\nb.sh": true, "nul": false, "x.sh": false} {
		wrapper, gitHook := noteManifest("demo"), noteManifest("demo")
		wrapper.Contributes.Hooks = []HookContribution{{Event: "SessionStart", Wrapper: "hooks/" + script}}
		gitHook.Contributes.GitHooks = []GitHookContribution{{Hook: "post-commit", Script: "git-hooks/" + script}}
		for kind, m := range map[string]*Manifest{"hook": wrapper, "git hook": gitHook} {
			err := CheckDestinations(t.TempDir(), m, nil, "")
			if (err != nil) != refused || refused && !strings.Contains(err.Error(), "control character") {
				t.Errorf("%s %q: err = %v, want refused %v", kind, script, err, refused)
			}
		}
	}
}

func TestSkillFileNamesAreRefused(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows can't have files with these names")
	}
	for _, f := range []string{"a\x01.md", "sub/con.md", "nul"} {
		root := t.TempDir()
		clone := skillClone(t, "demo", map[string]string{f: "x"})
		_, _, err := runSkills(t, root, clone, oneSkill("demo"), skillRunOpts{})
		if err == nil || !strings.Contains(err.Error(), "rename the file") {
			t.Errorf("%q: err = %v", f, err)
		}
		if got := tree(t, root); len(got) != 1 { // the folder itself
			t.Errorf("%q: written all the same: %v", f, got)
		}
	}
	// The skill's own name is a folder's.
	if _, _, err := runSkills(t, t.TempDir(), skillClone(t, "con", nil), oneSkill("con"), skillRunOpts{}); err == nil || !strings.Contains(err.Error(), "device") {
		t.Errorf("skill con: err = %v", err)
	}
}

const localRel = ".claude/skills/s/SKILL.local.md"

// wantLocalRefusal checks an error that names the skill file and SKILL.local.md.
func wantLocalRefusal(t *testing.T, what string, err error, file string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), file+" leads to "+localRel) {
		t.Errorf("%s: err = %v, want one naming %s and %s", what, err, file, localRel)
	}
}

// #414 B3: a skill file that is the workspace's SKILL.local.md under another
// name isn't written by an install or update, nor deleted by a remove or an
// update that drops it. A hard link stands in for a Windows short name.
func TestSkillFileThatIsSkillLocal(t *testing.T) {
	const file = ".claude/skills/s/a.md"
	hardLink := func(t *testing.T, root string) {
		t.Helper()
		if err := os.Remove(filepath.Join(root, filepath.FromSlash(file))); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		if err := os.Link(putFile(t, root, localRel, "mine"), filepath.Join(root, filepath.FromSlash(file))); err != nil {
			t.Skipf("no hard links here: %v", err)
		}
	}
	unchanged := func(t *testing.T, root string) {
		t.Helper()
		for _, rel := range []string{file, localRel} {
			if got := readText(t, filepath.Join(root, filepath.FromSlash(rel))); got != "mine" {
				t.Errorf("%s = %q", rel, got)
			}
		}
	}
	with := skillClone(t, "s", map[string]string{"a.md": "a"})
	without := skillClone(t, "s", nil)

	root := gitWorkspace(t)
	hardLink(t, root)
	_, _, err := runSkills(t, root, with, oneSkill("s"), skillRunOpts{force: true})
	wantLocalRefusal(t, "install", err, file)
	unchanged(t, root)

	root = gitWorkspace(t)
	l, _ := mustRunSkills(t, root, with, oneSkill("s"), skillRunOpts{})
	hardLink(t, root)
	commitAll(t, root)
	_, _, err = runSkills(t, root, with, oneSkill("s"), skillRunOpts{old: l, force: true})
	wantLocalRefusal(t, "update", err, file)
	_, _, err = runSkills(t, root, without, oneSkill("s"), skillRunOpts{old: l, force: true})
	wantLocalRefusal(t, "update that drops it", err, file)
	wantLocalRefusal(t, "remove", RemoveSkills(root, l, &ApplyOptions{Force: true}, &SkillReport{}), file)
	unchanged(t, root)
}

// B3 through a link: to the file, also one that isn't there yet, or to its
// folder. A SKILL.local.md that is itself a link is fine, and so is one in a
// folder below.
func TestSkillFileLinkedToSkillLocal(t *testing.T) {
	for name, tt := range map[string]struct {
		target, link string // a link in the workspace
		local        bool   // SKILL.local.md is there
		file         string
		refused      bool
	}{
		"a link to it":             {"SKILL.local.md", ".claude/skills/s/a.md", true, "a.md", true},
		"to where it would be":     {"SKILL.local.md", ".claude/skills/s/a.md", false, "a.md", true},
		"its folder":               {".", ".claude/skills/s/sub", true, "sub/SKILL.local.md", true},
		"its folder, without it":   {".", ".claude/skills/s/sub", false, "sub/skill.LOCAL.md", true},
		"its folder, another file": {".", ".claude/skills/s/sub", true, "sub/a.md", false},
		"another target's":         {filepath.Join("..", "..", "..", ".claude", "skills", "s"), ".agents/skills/s/sub", true, "", true},
		"it is a link itself":      {"SKILL.md", localRel, false, "SKILL.md", false},
		"a folder below":           {"b.md", ".claude/skills/s/other", true, "sub/SKILL.local.md", false},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			putFile(t, root, ".claude/skills/s/SKILL.md", "x")
			if tt.local {
				putFile(t, root, localRel, "mine")
			}
			putLink(t, tt.target, root, tt.link)
			rel := ".claude/skills/s/" + tt.file
			if tt.file == "" {
				rel = ".agents/skills/s/sub/SKILL.local.md"
			}
			c, err := newDestChecker(root)
			if err != nil {
				t.Fatal(err)
			}
			for what, err := range map[string]error{"install": c.check(rel, destSkill), "delete": c.checkSkillDelete(rel)} {
				// A name that only some systems take as the same is no reason
				// not to delete a file.
				if tt.refused && (what == "install" || !strings.Contains(rel, "LOCAL")) {
					wantLocalRefusal(t, what, err, rel)
				} else if err != nil {
					t.Errorf("%s: %v", what, err)
				}
			}
		})
	}
}

// A skill file whose name is SKILL.local.md on some systems only can be removed.
func TestRemoveASkillFileNamedLikeSkillLocal(t *testing.T) {
	const rel = ".claude/skills/s/SKILL.local\u200b.md"
	root := gitWorkspace(t)
	l, _ := mustRunSkills(t, root, skillClone(t, "s", map[string]string{"a.md": "a"}), oneSkill("s"), skillRunOpts{})
	if err := os.Rename(filepath.Join(root, ".claude", "skills", "s", "a.md"), filepath.Join(root, filepath.FromSlash(rel))); err != nil {
		t.Fatal(err)
	}
	for i, f := range l.Skills[0].Files {
		if strings.HasSuffix(f, "/a.md") {
			l.Skills[0].Files[i], l.Files[rel] = rel, l.Files[f]
			delete(l.Files, f)
		}
	}
	c, err := newDestChecker(root)
	if err != nil {
		t.Fatal(err)
	}
	wantLocalRefusal(t, "install", c.check(rel, destSkill), rel[:len(".claude/skills/s/SKILL.local")]+"?.md")
	if err := RemoveSkills(root, l, &ApplyOptions{}, &SkillReport{}); err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(root, filepath.FromSlash(rel))) {
		t.Error("the file is still there")
	}
}

// A broken folder of a target the skill isn't installed for stops nothing.
func TestSkillsWithABrokenOtherTarget(t *testing.T) {
	with := skillClone(t, "s", map[string]string{"a.md": "a"})
	root := gitWorkspace(t)
	l, _ := mustRunSkills(t, root, with, oneSkill("s"), skillRunOpts{})
	putLink(t, "skills", root, ".agents/skills") // a link to itself
	if _, _, err := runSkills(t, root, skillClone(t, "s", nil), oneSkill("s"), skillRunOpts{old: l}); err != nil {
		t.Errorf("update: %v", err)
	}
	if err := RemoveSkills(root, l, &ApplyOptions{}, &SkillReport{}); err != nil {
		t.Errorf("remove: %v", err)
	}
}

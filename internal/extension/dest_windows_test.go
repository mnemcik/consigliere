//go:build windows

package extension

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A junction counts as a link: one that leads outside the workspace is refused
// for hooks, one that stays inside works.
func TestHookFolderJunctionWindows(t *testing.T) {
	junction := func(target, link string) {
		t.Helper()
		if out, err := exec.CommandContext(t.Context(), "cmd.exe", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil { //nolint:gosec // fixed tool, test temp dirs
			t.Fatalf("mklink: %v: %s", err, out)
		}
	}
	root, outside := t.TempDir(), t.TempDir()
	putFile(t, root, ".claude/keep", "")
	putFile(t, outside, "keep", "")
	junction(outside, filepath.Join(root, ".claude", "hooks"))
	m := oneHookManifest()
	if _, err := Apply(root, makeClone(t, m), m); err == nil || !strings.Contains(err.Error(), "outside the workspace") {
		t.Errorf("err = %v", err)
	}
	if got := tree(t, outside); len(got) != 2 {
		t.Errorf("outside changed: %v", got)
	}

	root = t.TempDir()
	putFile(t, root, ".claude/keep", "")
	putFile(t, root, "shared/keep", "")
	junction(filepath.Join(root, "shared"), filepath.Join(root, ".claude", "hooks"))
	if _, err := Apply(root, makeClone(t, m), m); err != nil {
		t.Errorf("a junction inside the workspace: %v", err)
	}
	if err := CheckDestinations(root, noteManifest("b", "shared/a-x.sh"), nil, ""); err == nil {
		t.Error("the folder the junction leads to isn't reserved")
	}

	// One at the hook file itself is refused, and stays.
	root = t.TempDir()
	putFile(t, root, ".claude/hooks/keep", "")
	putFile(t, root, "shared/keep", "")
	at := filepath.Join(root, ".claude", "hooks", "demo-x.sh")
	junction(filepath.Join(root, "shared"), at)
	if _, err := Apply(root, makeClone(t, m), m); err == nil || !strings.Contains(err.Error(), "isn't a regular file") {
		t.Errorf("a junction at the hook: %v", err)
	}
	if _, err := os.Lstat(at); err != nil {
		t.Errorf("the junction is gone: %v", err)
	}
}

// #414 B3: the short name of SKILL.local.md is that file.
func TestSkillFileShortNameWindows(t *testing.T) {
	root := t.TempDir()
	local := putFile(t, root, localRel, "mine")
	out, err := exec.CommandContext(t.Context(), "cmd.exe", "/c", "dir", "/x", filepath.Dir(local)).CombinedOutput() //nolint:gosec // fixed tool, test temp dir
	if err != nil {
		t.Fatalf("dir /x: %v: %s", err, out)
	}
	short := ""
	for _, f := range strings.Fields(string(out)) {
		if strings.Contains(f, "~") && strings.HasPrefix(strings.ToUpper(f), "SKILL") {
			short = f
		}
	}
	if short == "" {
		t.Skip("this volume makes no short names")
	}
	rel := ".claude/skills/s/" + short
	c, err := newDestChecker(root)
	if err != nil {
		t.Fatal(err)
	}
	wantLocalRefusal(t, "install", c.check(rel, destSkill), rel)
	wantLocalRefusal(t, "delete", c.checkSkillDelete(rel), rel)
}

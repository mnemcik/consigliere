package extension

import (
	"os"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/workspace"
)

func TestLedgerSaveLoadRoundtrip(t *testing.T) {
	root := t.TempDir()
	l := &Ledger{
		Name:             "1password",
		Version:          "0.1.0",
		ClaudeMDSections: []string{"credentials-1password"},
		Notes:            []string{"notes/credentials-policy.md"},
		Hooks:            []LedgerHook{{Event: "SessionStart", Wrapper: hookDestRel("1password", "hooks/gate.sh")}},
		Templates:        []string{"templates/req.md"},
		Commands:         []CommandContribution{{Command: "secret get", Binary: "cg-1password"}},
		IndexRows:        []LedgerIndexRow{{File: "notes/INDEX.md", Marker: "ext:1password"}},
	}
	if err := l.Save(root); err != nil {
		t.Fatalf("Save: %v", err)
	}

	want := filepath.Join(root, ".cg", "ext", "1password.json")
	if LedgerPath(root, "1password") != want {
		t.Errorf("LedgerPath = %q, want %q", LedgerPath(root, "1password"), want)
	}

	got, err := LoadLedger(root, "1password")
	if err != nil {
		t.Fatalf("LoadLedger: %v", err)
	}
	if got == nil {
		t.Fatal("LoadLedger returned nil for an existing ledger")
	}
	if got.Name != l.Name || got.Version != l.Version {
		t.Errorf("name/version mismatch: %+v", got)
	}
	if len(got.ClaudeMDSections) != 1 || got.ClaudeMDSections[0] != "credentials-1password" {
		t.Errorf("sections roundtrip: %+v", got.ClaudeMDSections)
	}
	if len(got.Hooks) != 1 || got.Hooks[0].Event != "SessionStart" {
		t.Errorf("hooks roundtrip: %+v", got.Hooks)
	}
	if len(got.Commands) != 1 || got.Commands[0] != (CommandContribution{Command: "secret get", Binary: "cg-1password"}) {
		t.Errorf("commands roundtrip: %+v", got.Commands)
	}
}

func TestLoadLedgerMissingIsNotError(t *testing.T) {
	got, err := LoadLedger(t.TempDir(), "absent")
	if err != nil {
		t.Fatalf("expected no error for a missing ledger, got %v", err)
	}
	if got != nil {
		t.Errorf("expected nil ledger for a missing file, got %+v", got)
	}
}

// writeRawLedger writes body as the ledger file of extension "p", bypassing
// Save.
func writeRawLedger(t *testing.T, root, body string) {
	t.Helper()
	dir := filepath.Join(root, ".cg", "ext")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "p.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// cg sync reads the ledgers too, and a workspace can come from someone else.
func TestLoadLedgerTooBig(t *testing.T) {
	root := t.TempDir()
	at := LedgerPath(root, "foo")
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(at, workspace.MaxManagedBytes+1); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadLedger(root, "foo"); !workspace.Refused(err) {
		t.Errorf("error %v", err)
	}
	_, err := LoadInstalledLedger(root, &workspace.ExtensionRef{Name: "foo"})
	if err == nil || !strings.HasPrefix(err.Error(), ".cg/ext/foo.json can't be read (it is too big); restore it") {
		t.Errorf("error %v", err)
	}
	if runtime.GOOS == "windows" {
		return
	}
	if err := os.Remove(at); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/zero", at); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadLedger(root, "foo"); !workspace.Refused(err) {
		t.Errorf("a device: error %v", err)
	}
}

// #406 L1: an invalid name is refused before anything is read, so no path is
// built from it.
func TestLoadLedgerRefusesInvalidName(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"", "..", "../x", "a/b", `a\b`, "A", "x.y", "x y", "/abs"} {
		l, err := LoadLedger(root, name)
		if err == nil || l != nil {
			t.Errorf("LoadLedger(%q) = %v, %v; want a refusal", name, l, err)
			continue
		}
		if !strings.Contains(err.Error(), "isn't a valid extension name") {
			t.Errorf("LoadLedger(%q) error = %v", name, err)
		}
	}
}

// #406 L2–L4, L6: a ledger that fails a write rule is refused whole, naming the
// file, the field and the fix.
func TestLoadLedgerRefusesInvalidContent(t *testing.T) {
	cases := []struct{ field, body, want string }{
		{"name", `{"name":"other","version":"1"}`, `records the name "other", not "p"`},
		{"section id", `{"name":"p","claudeMdSections":["a b"]}`, "the section id"},
		{"gitignore id", `{"name":"p","gitignore":["../x"]}`, "the gitignore id"},
		{"command binary", `{"name":"p","commands":[{"command":"p run","binary":"../bin"}]}`, "the command binary"},
		{"launcher binary", `{"name":"p","launcher":[{"binary":"a/b"}]}`, "the launcher binary"},
		{"note", `{"name":"p","notes":["../outside.md"]}`, "the note"},
		{"template", `{"name":"p","templates":["/abs/t.md"]}`, "the template"},
		{"hook wrapper", `{"name":"p","hooks":[{"event":"Stop","wrapper":"../x.sh"}]}`, "the hook wrapper"},
		// A2: inside the workspace, but not the path an install writes.
		{"hook wrapper elsewhere", `{"name":"p","hooks":[{"event":"Stop","wrapper":".cg.json"}]}`, "the path an install writes"},
		{"hook wrapper of another extension", `{"name":"p","hooks":[{"event":"Stop","wrapper":".claude/hooks/other-guard.sh"}]}`, "the hook wrapper"},
		{"hook wrapper in a subdir", `{"name":"p","hooks":[{"event":"Stop","wrapper":".claude/hooks/p-a/b.sh"}]}`, "the hook wrapper"},
		{"git hook", `{"name":"p","gitHooks":["a/../../x"]}`, "the git hook"},
		{"git hook elsewhere", `{"name":"p","gitHooks":["CLAUDE.md"]}`, "the path an install writes"},
		{"git hook of another extension", `{"name":"p","gitHooks":[".cg/git-hooks/pre-push.d/other-x"]}`, "the git hook"},
		{"git hook bad hook dir", `{"name":"p","gitHooks":[".cg/git-hooks/../x.d/p-x"]}`, "the git hook"},
		{"file key", `{"name":"p","files":{"..\\x":"0000000000000000000000000000000000000000"}}`, "the file"},
		{"pending dest", `{"name":"p","pending":[{"dest":"../notes/x.md","base":"","upstream":""}]}`, "the pending file"},
		// A4: the recorded (untrimmed) value is checked too, also as Windows
		// resolves a segment's trailing spaces and dots.
		{"note trailing dots", `{"name":"p","notes":["x/../.. "]}`, "the note"},
		{"template dot segment", `{"name":"p","templates":["a/.../b"]}`, "the template"},
		{"index file", `{"name":"p","indexRows":[{"file":"","marker":"m"}]}`, "the index file"},
		{"skill", `{"name":"p","skills":[{"name":"Bad","targets":["claude"]}]}`, "isn't a valid skill name"},
	}
	for _, c := range cases {
		t.Run(c.field, func(t *testing.T) {
			root := t.TempDir()
			writeRawLedger(t, root, c.body)
			l, err := LoadLedger(root, "p")
			if err == nil || l != nil {
				t.Fatalf("LoadLedger = %v, %v; want a refusal", l, err)
			}
			msg := err.Error()
			if !strings.Contains(msg, c.want) || !strings.Contains(msg, ".cg/ext/p.json") {
				t.Errorf("error %q lacks %q or the ledger file", msg, c.want)
			}
		})
	}
}

// #406 L8: a ledger as cg writes it, including a "./" spelling the ledger keeps
// from a manifest, loads unchanged.
func TestLoadLedgerAcceptsWrittenLedger(t *testing.T) {
	root := t.TempDir()
	l := &Ledger{
		Name:             "p",
		Version:          "1.0.0",
		ClaudeMDSections: []string{"sec-1"},
		Gitignore:        []string{"ign"},
		Notes:            []string{"./notes/x.md", "notes/sub/./y.md"},
		Templates:        []string{"templates/t.md"},
		Hooks:            []LedgerHook{{Event: "Stop", Wrapper: hookDestRel("p", "hooks/w.sh")}},
		GitHooks:         []string{gitHookDestRel("p", GitHookContribution{Hook: "pre-push", Script: "git/check.sh"})},
		Commands:         []CommandContribution{{Command: "p run", Binary: "cg-p"}},
		Launcher:         []LauncherContribution{{Binary: "launch"}},
		IndexRows:        []LedgerIndexRow{{File: "notes/INDEX.md", Marker: "ext:p"}},
		Files:            map[string]string{"./notes/x.md": "abc"},
		Pending:          []PendingFile{{Dest: "templates/t.md"}},
	}
	if err := l.Save(root); err != nil {
		t.Fatal(err)
	}
	got, err := LoadLedger(root, "p")
	if err != nil || got == nil {
		t.Fatalf("LoadLedger = %v, %v", got, err)
	}
	if !reflect.DeepEqual(got, l) {
		t.Errorf("loaded %+v, want %+v", got, l)
	}
}

func TestValidWorkspacePath(t *testing.T) {
	for p, want := range map[string]bool{
		"x": true, "a/b": true, "./x": true, "a/./b": true, `a\b`: true,
		"": false, ".": false, "..": false, "../x": false, "a/../../x": false, `..\x`: false,
		"/x": false, `\x`: false, "C:/x": false, "C:x": false, `\\server\share`: false,
		// A4: surrounding whitespace is valid as long as the recorded value
		// itself stays inside; a segment Windows resolves to "", "." or ".."
		// is not.
		" x": true, "x ": true, " notes/x.md": true, "a b/c": true,
		"x/.. ": false, ".. ": false, "...": false, "a/. /b": false, "a/../.. ": false, " ": false,
	} {
		if got := validWorkspacePath(p); got != want {
			t.Errorf("validWorkspacePath(%q) = %v, want %v", p, got, want)
		}
	}
}

// #406 L5 (A3): a skill target this cg doesn't know doesn't refuse the ledger on
// load; the skill operations' full check still refuses it.
func TestLoadLedgerAcceptsUnknownSkillTarget(t *testing.T) {
	root := t.TempDir()
	writeRawLedger(t, root, `{"name":"p","skills":[{"name":"demo","targets":["claude","future-tool"],"files":[".claude/skills/demo/SKILL.md",".future/skills/demo/SKILL.md"]}]}`)
	l, err := LoadLedger(root, "p")
	if err != nil || l == nil {
		t.Fatalf("LoadLedger = %v, %v; want it loaded", l, err)
	}
	if err := validLedgerSkills(l); err == nil || !strings.Contains(err.Error(), "which this cg doesn't know") {
		t.Errorf("full skill check: err = %v, want the unknown target refused", err)
	}
	// Such a file must still be below a directory named after the skill, and
	// not the workspace's own file there.
	for _, f := range []string{"CLAUDE.md", ".future/skills/other/SKILL.md", ".future/skills/demo/SKILL.local.md"} {
		writeRawLedger(t, root, `{"name":"p","skills":[{"name":"demo","targets":["future-tool"],"files":["`+f+`"]}]}`)
		if _, err := LoadLedger(root, "p"); err == nil {
			t.Errorf("skill file %q of an unknown target loaded", f)
		}
	}
	// A file outside the workspace is refused on load even then.
	writeRawLedger(t, root, `{"name":"p","skills":[{"name":"demo","targets":["future-tool"],"files":["../x"]}]}`)
	if _, err := LoadLedger(root, "p"); err == nil {
		t.Error("a skill file outside the workspace loaded")
	}
}

// #406 A2: the install form checks the segment an install writes,
// <name>-<file>, so a script base such as "..." an install accepts loads.
func TestInstallFormChecksWrittenSegment(t *testing.T) {
	for _, base := range []string{"x..", " a.sh", "a b.sh"} {
		if !hookInstallForm("ext", hookDestRel("ext", "hooks/"+base)) {
			t.Errorf("hook wrapper with base %q refused", base)
		}
		g := GitHookContribution{Hook: "post-commit", Script: "git/" + base}
		if !gitHookInstallForm("ext", gitHookDestRel("ext", g)) {
			t.Errorf("git hook with base %q refused", base)
		}
	}
	for _, p := range []string{".claude/hooks/ext-a/b", ".claude/hooks/ext-", ".claude/hooks/ext-.", ".claude/hooks/ext- ", ".claude/hooks/ext-..", ".claude/hooks/other-x", `.claude/hooks/ext-a\b`} {
		if hookInstallForm("ext", p) {
			t.Errorf("hook wrapper %q accepted", p)
		}
	}
}

// #406 A5 H3: a ledger an older cg wrote with the raw base name still loads.
func TestLoadLedgerAcceptsOlderRawHookName(t *testing.T) {
	root := t.TempDir()
	writeRawLedger(t, root, `{"name":"p","hooks":[{"event":"Stop","wrapper":".claude/hooks/p- a.sh"}],"gitHooks":[".cg/git-hooks/pre-push.d/p-c.sh "]}`)
	if _, err := LoadLedger(root, "p"); err != nil {
		t.Errorf("older ledger refused: %v", err)
	}
}

// #406 A5 H3, #414 A7: on Windows an update from an older trailing-space install
// keeps the file it just installed, registered once under its new name; elsewhere
// the old name is a different file, and goes.
func TestUpdateFromOlderTrailingSpaceHookName(t *testing.T) {
	root := t.TempDir()
	m := &Manifest{Manifest: 1, Name: "p", Version: "1", Description: "d", Contributes: Contributions{
		Hooks:    []HookContribution{{Event: "Stop", Wrapper: "hooks/a.sh", Command: "c"}},
		GitHooks: []GitHookContribution{{Hook: "pre-push", Script: "git/c.sh"}},
	}}
	const wrapper, script = ".claude/hooks/p-a.sh", ".cg/git-hooks/pre-push.d/p-c.sh"
	old := &Ledger{Name: "p", Hooks: []LedgerHook{{Event: "Stop", Wrapper: wrapper + " "}}, GitHooks: []string{script + "."}}
	for _, f := range []string{wrapper + " ", script + "."} { // on Windows, the name without the end
		putFile(t, root, f, "old")
	}
	if err := registerHooks(root, []hookReg{{Event: "Stop", CommandRel: wrapper + " "}}); err != nil {
		t.Fatal(err)
	}
	l := update(t, root, old, m)
	if got := registered(t, root, "Stop"); !reflect.DeepEqual(got, []string{wrapper}) {
		t.Errorf("registered %q", got)
	}
	for _, f := range []string{wrapper, script} {
		if got := names(t, root, path.Dir(f)); !reflect.DeepEqual(got, []string{path.Base(f)}) {
			t.Errorf("in %s: %q", path.Dir(f), got)
		}
		if got := readText(t, filepath.Join(root, filepath.FromSlash(f))); got == "old" {
			t.Errorf("%s isn't updated", f)
		}
	}
	if !reflect.DeepEqual(l.files(), []string{script, wrapper}) {
		t.Errorf("ledger files %q", l.files())
	}
}

// #406 L5: a skill file is checked as Windows resolves it, so a segment that
// trims to ".." can't leave the skill's directory.
func TestLoadLedgerRefusesSkillFileLeavingDirOnWindows(t *testing.T) {
	root := t.TempDir()
	dir := SkillDir("claude", "demo")
	for _, f := range []string{dir + "/.. /.. /.. /x", dir + "/a/. /b", dir + "/..."} {
		writeRawLedger(t, root, `{"name":"p","skills":[{"name":"demo","targets":["claude"],"files":["`+f+`"]}]}`)
		if _, err := LoadLedger(root, "p"); err == nil {
			t.Errorf("skill file %q loaded", f)
		}
	}
	writeRawLedger(t, root, `{"name":"p","skills":[{"name":"demo","targets":["claude"],"files":["`+dir+`/SKILL.md","`+dir+`/a.b/c"]}]}`)
	if _, err := LoadLedger(root, "p"); err != nil {
		t.Errorf("valid skill files refused: %v", err)
	}
}

// #406 L5: the workspace's SKILL.local.md is refused as Windows resolves it,
// and a colon (a Windows stream name) is refused in a skill file.
func TestLoadLedgerRefusesSkillLocalVariants(t *testing.T) {
	root := t.TempDir()
	dir := SkillDir("claude", "demo")
	for _, f := range []string{"SKILL.local.md.", "SKILL.local.md .", "SKILL.local.md::$DATA", "skill.LOCAL.md", "a:b"} {
		writeRawLedger(t, root, `{"name":"p","skills":[{"name":"demo","targets":["claude"],"files":["`+dir+"/"+f+`"]}]}`)
		if _, err := LoadLedger(root, "p"); err == nil {
			t.Errorf("skill file %q loaded", f)
		}
		writeRawLedger(t, root, `{"name":"p","skills":[{"name":"demo","targets":["future-tool"],"files":[".future/skills/demo/`+f+`"]}]}`)
		if _, err := LoadLedger(root, "p"); err == nil {
			t.Errorf("unknown-target skill file %q loaded", f)
		}
	}
}

// #406 L5: for an unknown target, as for a known one, only the top-level
// SKILL.local.md is the workspace's; a nested one loads.
func TestLoadLedgerUnknownTargetNestedSkillLocal(t *testing.T) {
	root := t.TempDir()
	writeRawLedger(t, root, `{"name":"p","skills":[{"name":"demo","targets":["future-tool"],"files":[".future/skills/demo/sub/SKILL.local.md"]}]}`)
	if _, err := LoadLedger(root, "p"); err != nil {
		t.Errorf("nested SKILL.local.md refused: %v", err)
	}
}

// #414 C4: for an unknown target every folder named after the skill may be the
// skill's, so SKILL.local.md directly in any of them is the workspace's.
func TestLoadLedgerUnknownTargetSkillLocalInAnyNamedFolder(t *testing.T) {
	for f, ok := range map[string]bool{
		".future/demo/skills/demo/SKILL.local.md":     false,
		".future/demo/demo/SKILL.local.md":            false,
		".future/skills/demo/x/demo/skill.LOCAL.md":   false,
		".future/skills/demo/x/Demo/SKILL.local.md":   false,
		".future/skills/demo/SKILL\u200b.local.md":    false, // some systems ignore the character
		".future/demo/skills/demo/SKILL.md":           true,
		".future/demo/skills/demo/sub/SKILL.local.md": true,
		"demo/SKILL.md": false, // no target's folder above it, as before
	} {
		root := t.TempDir()
		writeRawLedger(t, root, `{"name":"p","skills":[{"name":"demo","targets":["future-tool"],"files":["`+f+`"]}]}`)
		if _, err := LoadLedger(root, "p"); (err == nil) != ok {
			t.Errorf("%s: err = %v, want loaded %v", f, err, ok)
		}
	}
	// Also when the skill has a known target too; with known ones only, an
	// extension may ship such a file.
	for targets, ok := range map[string]bool{`"claude","future-tool"`: false, `"claude"`: true} {
		root := t.TempDir()
		writeRawLedger(t, root, `{"name":"p","skills":[{"name":"demo","targets":[`+targets+`],"files":[".claude/skills/demo/demo/SKILL.local.md"]}]}`)
		_, err := LoadLedger(root, "p")
		if (err == nil) != ok {
			t.Errorf("targets %s: err = %v, want loaded %v", targets, err, ok)
		}
		if err != nil && !strings.Contains(err.Error(), "the workspace's own SKILL.local.md") {
			t.Errorf("targets %s: err = %v, want the reason", targets, err)
		}
	}
}

// #414 C3: no earlier source isn't the current folder.
func TestLegacyBasesWithoutASource(t *testing.T) {
	dir := makeClone(t, noteManifest("demo", "notes/a.md"))
	putFile(t, dir, "cg-extension.json", `{"manifest":1,"name":"demo","version":"1.0.0","description":"d","contributes":{"notes":[{"src":"n.md","dest":"notes/a.md"}]}}`)
	t.Chdir(dir)
	if got := LegacyBases(""); got != nil {
		t.Errorf("read the current folder: %v", got)
	}
	if got := LegacyBases(dir); len(got) != 1 {
		t.Errorf("bases of a real source: %v", got)
	}
}

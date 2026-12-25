package extension

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// makeClone builds a fake extension clone dir with the given manifest plus stub
// files for every referenced contribution path.
func makeClone(t *testing.T, m *Manifest) string {
	t.Helper()
	dir := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range m.Contributes.ClaudeMDSections {
		write(s.Path, "BODY:"+s.ID)
	}
	for _, n := range m.Contributes.Notes {
		write(n.Src, "note-body")
	}
	for _, tp := range m.Contributes.Templates {
		write(tp.Src, "template-body")
	}
	for _, h := range m.Contributes.Hooks {
		write(h.Wrapper, "#!/usr/bin/env bash\nexit 0\n")
	}
	for _, g := range m.Contributes.GitHooks {
		write(g.Script, "#!/bin/sh\nexit 0\n")
	}
	for _, g := range m.Contributes.Gitignore {
		write(g.Path, "\n/demo-cache/\n*.demo\n")
	}
	return dir
}

func fullManifest() *Manifest {
	return &Manifest{
		Manifest: 2, Name: "demo", Version: "1.0.0", Description: "d",
		Contributes: Contributions{
			ClaudeMDSections: []SectionContribution{{ID: "demo-rules", Path: "fragments/rules.md"}},
			Notes:            []CopyContribution{{Src: "notes/guide.md", Dest: "notes/demo-guide.md"}},
			Templates:        []CopyContribution{{Src: "tpl/t.md", Dest: "templates/demo.md"}},
			Hooks:            []HookContribution{{Event: "SessionStart", Wrapper: "hooks/gate.sh", Command: "cg-demo gate"}},
			Commands:         []CommandContribution{{Command: "demo", Binary: "cg-demo"}, {Command: "demo run", Binary: "cg-demo"}},
		},
	}
}

func TestApplyAndReverseAllContributions(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("# CLAUDE.md\n\nuser stuff\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := fullManifest()
	clone := makeClone(t, m)

	ledger, err := Apply(root, clone, m)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}

	// CLAUDE.md section present with the fragment body.
	claude, _ := os.ReadFile(filepath.Join(root, "CLAUDE.md"))
	if !strings.Contains(string(claude), "ext:demo:section:start=demo-rules") || !strings.Contains(string(claude), "BODY:demo-rules") {
		t.Errorf("section not applied:\n%s", claude)
	}
	// Note + template copied.
	assertFile(t, filepath.Join(root, "notes", "demo-guide.md"), "note-body")
	assertFile(t, filepath.Join(root, "templates", "demo.md"), "template-body")
	// Hook wrapper installed (name-prefixed) + executable + registered.
	hookPath := filepath.Join(root, ".claude", "hooks", "demo-gate.sh")
	info, err := os.Stat(hookPath)
	if err != nil {
		t.Fatalf("hook wrapper not installed: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode()&0o100 == 0 { // Windows has no executable bit
		t.Errorf("hook wrapper should be executable, mode=%v", info.Mode())
	}
	settings, _ := os.ReadFile(filepath.Join(root, ".claude", "settings.json"))
	if !strings.Contains(string(settings), ".claude/hooks/demo-gate.sh") {
		t.Errorf("hook not registered in settings.json:\n%s", settings)
	}
	// Ledger records everything.
	if len(ledger.ClaudeMDSections) != 1 || len(ledger.Notes) != 1 || len(ledger.Templates) != 1 ||
		len(ledger.Hooks) != 1 || len(ledger.Commands) != 2 || ledger.Commands[1].Command != "demo run" {
		t.Errorf("ledger incomplete: %+v", ledger)
	}

	// Reverse undoes all of it.
	if _, err := Reverse(root, ledger); err != nil {
		t.Fatalf("Reverse: %v", err)
	}
	claude, _ = os.ReadFile(filepath.Join(root, "CLAUDE.md"))
	if strings.Contains(string(claude), "ext:demo:section") {
		t.Errorf("section not reversed:\n%s", claude)
	}
	if string(claude) != "# CLAUDE.md\n\nuser stuff\n" {
		t.Errorf("CLAUDE.md not restored: %q", claude)
	}
	for _, p := range []string{
		filepath.Join(root, "notes", "demo-guide.md"),
		filepath.Join(root, "templates", "demo.md"),
		hookPath,
	} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s should be removed, stat err=%v", p, err)
		}
	}
	settings, _ = os.ReadFile(filepath.Join(root, ".claude", "settings.json"))
	if strings.Contains(string(settings), "gate.sh") {
		t.Errorf("hook not unregistered:\n%s", settings)
	}
}

func TestApplyRollsBackOnError(t *testing.T) {
	root := t.TempDir()
	const claudeBase = "# CLAUDE.md\n\nuser content\n"
	if err := os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte(claudeBase), 0o644); err != nil {
		t.Fatal(err)
	}
	m := fullManifest()
	clone := makeClone(t, m)
	// Break the hook by deleting its source so applyHook fails after sections,
	// notes, and templates already applied.
	if err := os.Remove(filepath.Join(clone, "hooks", "gate.sh")); err != nil {
		t.Fatal(err)
	}

	_, err := Apply(root, clone, m)
	if err == nil {
		t.Fatal("expected Apply to fail on the missing hook source")
	}
	// The section applied before the failure must be reversed (CLAUDE.md restored).
	claude, _ := os.ReadFile(filepath.Join(root, "CLAUDE.md"))
	if string(claude) != claudeBase {
		t.Errorf("CLAUDE.md not restored on rollback: %q", claude)
	}
	// Copied files applied before the failure must be removed.
	for _, p := range []string{
		filepath.Join(root, "notes", "demo-guide.md"),
		filepath.Join(root, "templates", "demo.md"),
	} {
		if _, statErr := os.Stat(p); !os.IsNotExist(statErr) {
			t.Errorf("%s should not exist after rollback, stat err=%v", p, statErr)
		}
	}
}

func TestReverseToleratesMissingArtifacts(t *testing.T) {
	root := t.TempDir()
	l := &Ledger{
		Name: "demo", Version: "1.0.0",
		ClaudeMDSections: []string{"gone"},
		Notes:            []string{"notes/gone.md"},
		Hooks:            []LedgerHook{{Event: "SessionStart", Wrapper: ".claude/hooks/gone.sh"}},
	}
	if _, err := Reverse(root, l); err != nil {
		t.Errorf("Reverse should tolerate already-absent artifacts, got %v", err)
	}
}

func TestOrphanLedger(t *testing.T) {
	old := &Ledger{
		Name:             "demo",
		ClaudeMDSections: []string{"a", "b"},
		Notes:            []string{"notes/x.md", "notes/y.md"},
		Templates:        []string{"templates/t.md"},
		Hooks:            []LedgerHook{{Event: "SessionStart", Wrapper: ".claude/hooks/demo-old.sh"}},
	}
	next := &Ledger{
		Name:             "demo",
		ClaudeMDSections: []string{"a"},                                                               // b dropped
		Notes:            []string{"notes/x.md"},                                                      // y dropped
		Templates:        []string{"templates/t.md"},                                                  // kept
		Hooks:            []LedgerHook{{Event: "SessionStart", Wrapper: ".claude/hooks/demo-new.sh"}}, // wrapper changed
	}
	orphan := OrphanLedger(t.TempDir(), old, next)
	if orphan == nil {
		t.Fatal("expected orphans")
	}
	if len(orphan.ClaudeMDSections) != 1 || orphan.ClaudeMDSections[0] != "b" {
		t.Errorf("section orphans wrong: %+v", orphan.ClaudeMDSections)
	}
	if len(orphan.Notes) != 1 || orphan.Notes[0] != "notes/y.md" {
		t.Errorf("note orphans wrong: %+v", orphan.Notes)
	}
	if len(orphan.Templates) != 0 {
		t.Errorf("kept template should not be orphaned: %+v", orphan.Templates)
	}
	if len(orphan.Hooks) != 1 || orphan.Hooks[0].Wrapper != ".claude/hooks/demo-old.sh" {
		t.Errorf("hook orphans wrong: %+v", orphan.Hooks)
	}

	gOld := &Ledger{Name: "demo", Gitignore: []string{"keep", "drop"}}
	gNext := &Ledger{Name: "demo", Gitignore: []string{"keep"}}
	if g := OrphanLedger(t.TempDir(), gOld, gNext); g == nil || len(g.Gitignore) != 1 || g.Gitignore[0] != "drop" {
		t.Errorf("gitignore orphans wrong: %+v", g)
	}

	// Identical ledgers produce no orphans; nil old is nil.
	if OrphanLedger(t.TempDir(), next, next) != nil {
		t.Error("identical ledgers should have no orphans")
	}
	if OrphanLedger(t.TempDir(), nil, next) != nil {
		t.Error("nil old should yield nil")
	}
}

func TestApplyDoesNotTouchWorkspaceOnFailure(t *testing.T) {
	// A failed Apply must leave a previously-applied install intact (the
	// caller applies the new manifest first, before reversing orphans).
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("# CLAUDE.md\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	good := fullManifest()
	clone := makeClone(t, good)
	prior, err := Apply(root, clone, good)
	if err != nil {
		t.Fatalf("initial apply: %v", err)
	}

	// A new manifest whose hook source is missing → Apply fails and self-rolls-back.
	broken := fullManifest()
	broken.Version = "2.0.0"
	brokenClone := makeClone(t, broken)
	if err := os.Remove(filepath.Join(brokenClone, "hooks", "gate.sh")); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(root, brokenClone, broken); err == nil {
		t.Fatal("expected failure")
	}

	// The prior install's artifacts must still be present (Apply rolled back only
	// its own partial work; the caller hadn't reversed the prior ledger yet).
	mustHave(t, prior, root)
}

func mustHave(t *testing.T, l *Ledger, root string) {
	t.Helper()
	for _, n := range l.Notes {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(n))); err != nil {
			t.Errorf("prior note %s should survive: %v", n, err)
		}
	}
	for _, h := range l.Hooks {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(h.Wrapper))); err != nil {
			t.Errorf("prior hook %s should survive: %v", h.Wrapper, err)
		}
	}
}

func assertFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Errorf("expected file %s: %v", path, err)
		return
	}
	if string(got) != want {
		t.Errorf("%s = %q, want %q", path, got, want)
	}
}

// A git-hook script lands in .cg/git-hooks/<hook>.d/ under an
// extension-prefixed name, executable, is recorded in the ledger, and is
// removed by Reverse; dropping it in an update makes it an orphan.
func TestApplyAndReverseGitHook(t *testing.T) {
	root := t.TempDir()
	m := &Manifest{
		Manifest: 1, Name: "demo", Version: "1.0.0", Description: "d",
		Contributes: Contributions{GitHooks: []GitHookContribution{{Hook: "post-commit", Script: "hooks/backup.sh"}}},
	}
	clone := makeClone(t, m)
	ledger, err := Apply(root, clone, m)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	want := ".cg/git-hooks/post-commit.d/demo-backup.sh"
	if len(ledger.GitHooks) != 1 || ledger.GitHooks[0] != want {
		t.Fatalf("ledger git hooks = %v, want [%s]", ledger.GitHooks, want)
	}
	info, err := os.Stat(filepath.Join(root, filepath.FromSlash(want)))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm()&0o100 == 0 { // Windows has no executable bit
		t.Errorf("script not executable: %v", info.Mode())
	}

	if orphan := OrphanLedger(root, ledger, &Ledger{Name: "demo"}); orphan == nil || len(orphan.GitHooks) != 1 {
		t.Errorf("dropped git hook not reported as orphan: %+v", orphan)
	}

	if _, err := Reverse(root, ledger); err != nil {
		t.Fatalf("Reverse: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(want))); !os.IsNotExist(err) {
		t.Errorf("script not removed: %v", err)
	}
}

func gitignoreManifest() *Manifest {
	return &Manifest{
		Manifest: 1, Name: "demo", Version: "1.0.0", Description: "d",
		Contributes: Contributions{
			Gitignore: []SectionContribution{{ID: "cache", Path: "gitignore/cache"}},
		},
	}
}

func TestApplyAndReverseGitignore(t *testing.T) {
	root := t.TempDir()
	const base = "# user rules\n.DS_Store\nnode_modules/\n"
	path := filepath.Join(root, ".gitignore")
	if err := os.WriteFile(path, []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	m := gitignoreManifest()
	clone := makeClone(t, m)

	ledger, err := Apply(root, clone, m)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	got, _ := os.ReadFile(path)
	want := base + "\n# ext:demo:gitignore:start=cache\n/demo-cache/\n*.demo\n# ext:demo:gitignore:end=cache\n"
	if string(got) != want {
		t.Errorf(".gitignore after apply:\n got: %q\nwant: %q", got, want)
	}
	if len(ledger.Gitignore) != 1 || ledger.Gitignore[0] != "cache" {
		t.Errorf("ledger gitignore = %+v", ledger.Gitignore)
	}

	// Reapplying (update) replaces the block in place rather than appending another.
	if _, err := Apply(root, clone, m); err != nil {
		t.Fatalf("reapply: %v", err)
	}
	got, _ = os.ReadFile(path)
	if string(got) != want {
		t.Errorf("reapply should be idempotent:\n got: %q\nwant: %q", got, want)
	}

	if _, err := Reverse(root, ledger); err != nil {
		t.Fatalf("Reverse: %v", err)
	}
	assertFile(t, path, base)
}

func TestReverseGitignoreDeletesFileItCreated(t *testing.T) {
	root := t.TempDir()
	m := gitignoreManifest()
	ledger, err := Apply(root, makeClone(t, m), m)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	path := filepath.Join(root, ".gitignore")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("Apply should create .gitignore: %v", err)
	}
	if _, err := Reverse(root, ledger); err != nil {
		t.Fatalf("Reverse: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf(".gitignore holding only the extension's block should be deleted, stat err=%v", err)
	}
}

func TestApplyRollsBackGitignoreOnError(t *testing.T) {
	root := t.TempDir()
	const base = ".DS_Store\n"
	path := filepath.Join(root, ".gitignore")
	if err := os.WriteFile(path, []byte(base), 0o644); err != nil {
		t.Fatal(err)
	}
	m := gitignoreManifest()
	m.Contributes.Templates = []CopyContribution{{Src: "tpl/t.md", Dest: "templates/demo.md"}}
	clone := makeClone(t, m)
	// Templates apply after gitignore blocks; a missing source fails the apply.
	if err := os.Remove(filepath.Join(clone, "tpl", "t.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(root, clone, m); err == nil {
		t.Fatal("expected Apply to fail on the missing template source")
	}
	assertFile(t, path, base)
}

// filterManifest has two wrappers in three hook entries, with filters.
func filterManifest() *Manifest {
	return &Manifest{
		Manifest: 2, Name: "demo", Version: "1.0.0", Description: "d",
		Contributes: Contributions{Hooks: []HookContribution{
			{Event: "PreToolUse", Matcher: "Bash", If: "Bash(gh pr *)", Wrapper: "hooks/guard.sh", Command: "cg-demo guard"},
			{Event: "PreToolUse", Matcher: "Bash", If: "Bash(gh api *)", Wrapper: "./hooks/guard.sh", Command: "cg-demo guard"},
			{Event: "SessionStart", Matcher: "compact|clear", Wrapper: "hooks/remind.sh", Command: "cg-demo remind"},
		}},
	}
}

// H11, H13: one copy per wrapper, one registration and ledger entry per hook
// entry, settings.json saved once.
func TestApplyHookFilters(t *testing.T) {
	root := t.TempDir()
	m := filterManifest()
	clone := makeClone(t, m)
	saves := countSaves(t)
	l, err := ApplyWith(root, clone, m, ApplyOptions{Force: true})
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if *saves != 1 {
		t.Errorf("settings.json saved %d times, want 1", *saves)
	}
	guard, remind := ".claude/hooks/demo-guard.sh", ".claude/hooks/demo-remind.sh"
	wantLedger := []LedgerHook{{"PreToolUse", guard}, {"PreToolUse", guard}, {"SessionStart", remind}}
	if !reflect.DeepEqual(l.Hooks, wantLedger) {
		t.Errorf("ledger hooks = %+v, want %+v", l.Hooks, wantLedger)
	}
	entries, err := os.ReadDir(filepath.Join(root, ".claude", "hooks"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Errorf("want 2 installed wrappers, got %d", len(entries))
	}
	pin := PinnedCommand
	wantPre := []map[string]any{group("Bash", pin(guard), "Bash(gh pr *)"), group("Bash", pin(guard), "Bash(gh api *)")}
	if got := groups(t, root, "PreToolUse"); !reflect.DeepEqual(got, wantPre) {
		t.Errorf("PreToolUse = %v\nwant %v", got, wantPre)
	}
	if got := groups(t, root, "SessionStart"); !reflect.DeepEqual(got, []map[string]any{group("compact|clear", pin(remind), "")}) {
		t.Errorf("SessionStart = %v", got)
	}

	// H14: remove takes every registration and both wrappers; the repeated
	// wrapper in the ledger is a no-op the second time.
	if _, err := Reverse(root, l); err != nil {
		t.Fatalf("Reverse: %v", err)
	}
	if hooks := readSettings(t, root)["hooks"].(map[string]any); len(hooks) != 0 {
		t.Errorf("hooks left after remove: %v", hooks)
	}
	if entries, _ := os.ReadDir(filepath.Join(root, ".claude", "hooks")); len(entries) != 0 {
		t.Errorf("wrappers left after remove: %v", entries)
	}
}

// update applies next over the install recorded in old, as `cg extension
// update` does: apply, then reverse what the new ledger no longer has.
func update(t *testing.T, root string, old *Ledger, next *Manifest) *Ledger {
	t.Helper()
	return updateFrom(t, root, makeClone(t, next), next, &ApplyOptions{Old: old, Force: true})
}

// updateFrom is update with the new version in clone and the given options.
func updateFrom(t *testing.T, root, clone string, next *Manifest, opts *ApplyOptions) *Ledger {
	t.Helper()
	SettleRenames(root, clone, next, opts)
	l, err := ApplyWith(root, clone, next, *opts)
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if orphan := OrphanLedger(root, opts.Old, l); orphan != nil {
		orphan = KeepOthersFiles(root, orphan, opts.Others, opts.SkillReport)
		if _, err := Reverse(root, orphan); err != nil {
			t.Fatalf("reverse orphans: %v", err)
		}
	}
	return l
}

// H12: an update with a changed filter, and one that drops an entry of a
// wrapper still in use and the last entry of another wrapper.
func TestUpdateHookFilters(t *testing.T) {
	root := t.TempDir()
	m := filterManifest()
	l, err := Apply(root, makeClone(t, m), m)
	if err != nil {
		t.Fatal(err)
	}
	guard, remind := PinnedCommand(".claude/hooks/demo-guard.sh"), ".claude/hooks/demo-remind.sh"

	changed := filterManifest()
	changed.Contributes.Hooks[0].If = "Bash(gh issue *)"
	l = update(t, root, l, changed)
	wantPre := []map[string]any{group("Bash", guard, "Bash(gh issue *)"), group("Bash", guard, "Bash(gh api *)")}
	if got := groups(t, root, "PreToolUse"); !reflect.DeepEqual(got, wantPre) {
		t.Errorf("after changed filter, PreToolUse = %v\nwant %v", got, wantPre)
	}

	dropped := filterManifest()
	dropped.Contributes.Hooks = dropped.Contributes.Hooks[1:2] // keep only the gh api entry
	l = update(t, root, l, dropped)
	if got := groups(t, root, "PreToolUse"); !reflect.DeepEqual(got, []map[string]any{group("Bash", guard, "Bash(gh api *)")}) {
		t.Errorf("after dropped entries, PreToolUse = %v", got)
	}
	if got := groups(t, root, "SessionStart"); len(got) != 0 {
		t.Errorf("dropped wrapper still registered: %v", got)
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(remind))); !os.IsNotExist(err) {
		t.Errorf("dropped wrapper still installed, stat err=%v", err)
	}
	if len(l.Hooks) != 1 {
		t.Errorf("ledger hooks = %+v", l.Hooks)
	}
}

// H10, U1: a v1 extension without filters writes the same settings.json as
// before (one unfiltered group with an empty matcher per entry).
func TestApplyV1HooksUnchanged(t *testing.T) {
	root := t.TempDir()
	m := &Manifest{Manifest: 1, Name: "demo", Version: "1.0.0", Description: "d",
		Contributes: Contributions{Hooks: []HookContribution{
			{Event: "SessionStart", Wrapper: "hooks/gate.sh", Command: "cg-demo gate"},
			{Event: "Stop", Wrapper: "hooks/stop.sh", Command: "cg-demo stop"},
		}}}
	if _, err := Apply(root, makeClone(t, m), m); err != nil {
		t.Fatal(err)
	}
	unfiltered := func(rel string) []any {
		return []any{map[string]any{"matcher": "", "hooks": []any{map[string]any{"type": "command", "command": PinnedCommand(rel)}}}}
	}
	want := map[string]any{"hooks": map[string]any{
		"SessionStart": unfiltered(".claude/hooks/demo-gate.sh"),
		"Stop":         unfiltered(".claude/hooks/demo-stop.sh"),
	}}
	if got := readSettings(t, root); !reflect.DeepEqual(got, want) {
		t.Errorf("settings = %v\nwant %v", got, want)
	}
}

// H13 rollback: two wrappers, the second one's source missing. The apply
// fails, settings.json is byte-identical and the first wrapper is gone.
func TestApplyHooksRollBack(t *testing.T) {
	root := t.TempDir()
	const seed = "{\n  \"hooks\": {}\n}\n"
	if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath(root), []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	m := filterManifest()
	clone := makeClone(t, m)
	if err := os.Remove(filepath.Join(clone, "hooks", "remind.sh")); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(root, clone, m); err == nil {
		t.Fatal("expected Apply to fail on the missing wrapper")
	}
	if got, _ := os.ReadFile(settingsPath(root)); string(got) != seed {
		t.Errorf("settings.json changed: %q", got)
	}
	if _, err := os.Stat(filepath.Join(root, ".claude", "hooks", "demo-guard.sh")); !os.IsNotExist(err) {
		t.Errorf("first wrapper left behind, stat err=%v", err)
	}
}

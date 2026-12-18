package cmd

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/manifest"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

func chdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir to %s: %v", dir, err)
	}
}

func TestInitInstallsClaudeIntegration(t *testing.T) {
	dir := t.TempDir()
	origDir, _ := os.Getwd()
	defer chdir(t, origDir)
	chdir(t, dir)
	forceInit = false

	if err := runInit(nil, nil); err != nil {
		t.Fatalf("init failed: %v", err)
	}

	// Hook wrappers + statusline exist and are executable.
	execFiles := []string{
		".claude/hooks/session-start-gate.sh",
		".claude/hooks/mark-session-dirty.sh",
		".claude/hooks/session-end.sh",
		".claude/hooks/pull-latest-main.sh",
		".claude/hooks/external-repo-push-policy.sh",
		".claude/statusline.sh",
	}
	for _, f := range execFiles {
		fi, err := os.Stat(filepath.Join(dir, f))
		if err != nil {
			t.Errorf("expected %s to exist: %v", f, err)
			continue
		}
		if runtime.GOOS != "windows" && fi.Mode()&0o100 == 0 { // Windows has no executable bit
			t.Errorf("%s should be executable, mode=%v", f, fi.Mode())
		}
	}

	// settings.json + gate template exist.
	for _, f := range []string{".claude/settings.json", ".claude/cg/session-gate.md"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("expected %s to exist: %v", f, err)
		}
	}

	// .cg.json wires the gate template.
	data, _ := os.ReadFile(filepath.Join(dir, ".cg.json"))
	var cfg map[string]any
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatal(err)
	}
	sess, _ := cfg["session"].(map[string]any)
	if sess == nil || sess["gateTemplate"] != gateTemplateRel {
		t.Errorf("expected session.gateTemplate wired in .cg.json, got %v", cfg["session"])
	}
}

func TestInitForcePreservesUserOwnedClaudeFiles(t *testing.T) {
	dir := t.TempDir()
	origDir, _ := os.Getwd()
	defer chdir(t, origDir)
	chdir(t, dir)
	forceInit = false
	if err := runInit(nil, nil); err != nil {
		t.Fatalf("init failed: %v", err)
	}

	// User edits settings.json + gate template, and a hook wrapper.
	settingsPath := filepath.Join(dir, ".claude", "settings.json")
	gatePath := filepath.Join(dir, ".claude", "cg", "session-gate.md")
	wrapperPath := filepath.Join(dir, ".claude", "hooks", "session-start-gate.sh")
	if err := os.WriteFile(settingsPath, []byte(`{"custom":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gatePath, []byte("MY custom gate"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wrapperPath, []byte("# clobber me\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	forceInit = true
	defer func() { forceInit = false }()
	if err := runInit(nil, nil); err != nil {
		t.Fatalf("re-init failed: %v", err)
	}

	// User-owned files preserved.
	if b, _ := os.ReadFile(settingsPath); string(b) != `{"custom":true}` {
		t.Errorf("settings.json should be preserved on --force, got %q", b)
	}
	if b, _ := os.ReadFile(gatePath); string(b) != "MY custom gate" {
		t.Errorf("gate template should be preserved on --force, got %q", b)
	}
	// Framework-owned wrapper rewritten.
	if b, _ := os.ReadFile(wrapperPath); string(b) == "# clobber me\n" {
		t.Error("hook wrapper should be rewritten on --force")
	}
}

func TestInitCreatesWorkspace(t *testing.T) {
	dir := t.TempDir()
	origDir, _ := os.Getwd()
	defer chdir(t, origDir)
	chdir(t, dir)

	if err := runInit(nil, nil); err != nil {
		t.Fatalf("init failed: %v", err)
	}

	// Verify .cg.json exists and is valid
	data, err := os.ReadFile(filepath.Join(dir, ".cg.json"))
	if err != nil {
		t.Fatalf("cannot read .cg.json: %v", err)
	}

	var cfg map[string]interface{}
	if err := json.Unmarshal(data, &cfg); err != nil {
		t.Fatalf("invalid JSON in .cg.json: %v", err)
	}

	if cfg["type"] != "consigliere" {
		t.Errorf("expected type 'consigliere', got %v", cfg["type"])
	}

	// init seeds the public registry under the built-in "cg" alias.
	regs, ok := cfg["registries"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected a registries map in .cg.json, got %v", cfg["registries"])
	}
	if regs["cg"] != extension.DefaultRegistryURL {
		t.Errorf("expected registries.cg == %q, got %v", extension.DefaultRegistryURL, regs["cg"])
	}

	// Verify directories exist
	expectedDirs := []string{"projects", "areas", "ideas", "notes", "insights", "templates", "templates/project"}
	for _, d := range expectedDirs {
		info, err := os.Stat(filepath.Join(dir, d))
		if err != nil {
			t.Errorf("directory %s not created: %v", d, err)
		} else if !info.IsDir() {
			t.Errorf("%s is not a directory", d)
		}
	}

	// Verify key files exist
	expectedFiles := []string{
		"CLAUDE.md",
		"PROFILE.md",
		"projects/TODO.md",
		"areas/INDEX.md",
		"ideas/BACKLOG.md",
		"notes/INDEX.md",
		"notes/claude-md-hygiene.md",
		"notes/project-structure.md",
		"notes/information-propagation.md",
		"notes/idea-to-project-workflow.md",
		"notes/session-end-capture.md",
		"notes/after-pr-checks.md",
		"notes/area-rules.md",
		"insights/DRAFTS.md",
		"templates/idea.md",
		"templates/note.md",
		"templates/project/README.md",
		"templates/project/resume.md",
		".claude/commands/match-project.md",
		".claude/commands/cg-init.md",
		".claude/commands/cg-sync.md",
		".claude/skills/wrap/SKILL.md",
	}
	for _, f := range expectedFiles {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("file %s not created: %v", f, err)
		}
	}
}

func TestInitSkipsExistingFiles(t *testing.T) {
	dir := t.TempDir()
	origDir, _ := os.Getwd()
	defer chdir(t, origDir)
	chdir(t, dir)

	// Create a custom PROFILE.md before init
	customContent := "# My Custom Profile\n"
	if err := os.WriteFile(filepath.Join(dir, "PROFILE.md"), []byte(customContent), 0o644); err != nil {
		t.Fatalf("cannot write PROFILE.md: %v", err)
	}

	if err := runInit(nil, nil); err != nil {
		t.Fatalf("init failed: %v", err)
	}

	// Verify custom PROFILE.md was preserved
	data, err := os.ReadFile(filepath.Join(dir, "PROFILE.md"))
	if err != nil {
		t.Fatalf("cannot read PROFILE.md: %v", err)
	}
	if string(data) != customContent {
		t.Errorf("PROFILE.md was overwritten, got: %s", string(data))
	}
}

func TestInitGuardExistingWorkspace(t *testing.T) {
	dir := t.TempDir()
	origDir, _ := os.Getwd()
	defer chdir(t, origDir)
	chdir(t, dir)

	// First init
	if err := runInit(nil, nil); err != nil {
		t.Fatalf("first init failed: %v", err)
	}

	// Second init without --force should not error (just print message)
	forceInit = false
	if err := runInit(nil, nil); err != nil {
		t.Fatalf("second init should not fail: %v", err)
	}
}

func TestInitSeedsManifest(t *testing.T) {
	dir := t.TempDir()
	origDir, _ := os.Getwd()
	defer chdir(t, origDir)
	chdir(t, dir)

	if err := runInit(nil, nil); err != nil {
		t.Fatalf("init failed: %v", err)
	}

	mf, err := manifest.Load(dir)
	if err != nil {
		t.Fatalf("loading manifest: %v", err)
	}
	if mf == nil {
		t.Fatal("expected manifest at .cg/manifest.json, got none")
	}
	if mf.SchemaVersion != manifest.SchemaVersion {
		t.Errorf("schemaVersion = %d, want %d", mf.SchemaVersion, manifest.SchemaVersion)
	}
	if mf.FrameworkVersion != Version {
		t.Errorf("frameworkVersion = %q, want %q (build Version)", mf.FrameworkVersion, Version)
	}
	if len(mf.Sections) == 0 {
		t.Fatal("expected the seeded manifest to record CLAUDE.md sections, got none")
	}
	// A known framework section should be tracked, and its recorded hash must
	// match the hash of that section as parsed from the on-disk CLAUDE.md —
	// i.e. on a fresh init the manifest agrees with the workspace (no drift).
	claudeMD, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
	if err != nil {
		t.Fatalf("cannot read CLAUDE.md: %v", err)
	}
	parsed := manifest.ParseSections(string(claudeMD))
	if _, ok := mf.Sections["session-start"]; !ok {
		t.Error("expected 'session-start' section to be tracked in the manifest")
	}
	for id, art := range mf.Sections {
		want := manifest.HashContent(parsed[id])
		if art.Hash != want {
			t.Errorf("section %q: manifest hash %q != on-disk hash %q (fresh init should not show drift)", id, art.Hash, want)
		}
	}

	// PR1 of load-on-demand ships the first framework note (claude-md-hygiene).
	// It must be copied into the workspace AND registered in the manifest, with
	// the recorded hash matching the on-disk file (no drift on a fresh init).
	// The .gitkeep alongside it must never be copied as a managed note.
	if mf.Notes == nil {
		t.Error("expected a non-nil notes map in the seeded manifest")
	}
	// Assert the hygiene note specifically rather than an exact total count:
	// later load-on-demand PRs ship more framework notes, and a count check
	// would force a churn edit here on each one. Presence + a matching hash is
	// the invariant that matters.
	const hygieneNote = "notes/claude-md-hygiene.md"
	hygieneArt, ok := mf.Notes[hygieneNote]
	if !ok {
		t.Fatalf("expected %q in the manifest notes, got %v", hygieneNote, mf.Notes)
	}
	hygieneOnDisk, rerr := os.ReadFile(filepath.Join(dir, filepath.FromSlash(hygieneNote)))
	if rerr != nil {
		t.Fatalf("expected %s on disk: %v", hygieneNote, rerr)
	}
	if want := manifest.HashContent(string(hygieneOnDisk)); hygieneArt.Hash != want {
		t.Errorf("note %q: manifest hash %q != on-disk hash %q (fresh init should not show drift)", hygieneNote, hygieneArt.Hash, want)
	}
	if _, err := os.Stat(filepath.Join(dir, "notes", ".gitkeep")); err == nil {
		t.Error("notes/.gitkeep must not be copied into the workspace")
	}

	// Every framework .claude/ file is recorded, with the hash of what is on disk.
	for _, f := range frameworkClaudeFiles {
		art, ok := mf.Files[f.dst]
		if !ok {
			t.Errorf("expected %q in the manifest files", f.dst)
			continue
		}
		onDisk, rerr := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.dst)))
		if rerr != nil {
			t.Errorf("expected %s on disk: %v", f.dst, rerr)
			continue
		}
		if want := manifest.HashContent(string(onDisk)); art.Hash != want {
			t.Errorf("file %q: manifest hash != on-disk hash (fresh init should not show drift)", f.dst)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "notes", "INDEX.md")); err != nil {
		t.Errorf("expected notes/INDEX.md to exist: %v", err)
	}
}

// Session badges are per-session runtime state (liveness comes from local
// mtimes), so the seeded .gitignore must keep them out of history.
func TestInitGitignoreExcludesSessionContext(t *testing.T) {
	dir := t.TempDir()
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	defer chdir(t, origDir)
	chdir(t, dir)

	if err := runInit(nil, nil); err != nil {
		t.Fatalf("init failed: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		t.Fatalf("cannot read .gitignore: %v", err)
	}
	want := filepath.ToSlash(session.ContextDirName) + "/"
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == want {
			return
		}
	}
	t.Errorf(".gitignore does not ignore %s:\n%s", want, data)
}

// TestInitForcePreservesConfiguredSettings: re-init rewrites .cg.json, but
// must keep what the workspace configured (custom index paths, worktree,
// session, push-policy and share settings) and default only what is missing.
func TestInitForcePreservesConfiguredSettings(t *testing.T) {
	dir := t.TempDir()
	origDir, _ := os.Getwd()
	defer chdir(t, origDir)
	chdir(t, dir)
	forceInit = false
	if err := runInit(nil, nil); err != nil {
		t.Fatalf("init failed: %v", err)
	}

	custom := "{\r\n" +
		`  "type": "consigliere", "version": "0.0.1",` + "\r\n" +
		`  "indexes": {"projects": "work/PROJECTS.md", "notes": "kb/NOTES.md"},` + "\r\n" +
		`  "worktree": {"root": "../wt", "branchPrefix": "s/", "landingBranch": "trunk", "landingStrategy": "local"},` + "\r\n" +
		`  "session": {"activeWindowMin": 7, "pruneDays": 3, "gateTemplate": "my/gate.md", "badgeFormat": "{project}", "statuslineUpstream": "bash ~/mine.sh"},` + "\r\n" +
		`  "pushPolicy": {"source": "my/policy.json"},` + "\r\n" +
		`  "registries": {"work": "https://example.com/index.json"},` + "\r\n" +
		`  "share": {"owner": "Me", "denylist": ["acme"], "audiences": {"team": {"repo": "git@example.com:s.git", "projects": {"p": {}}}}}` + "\r\n" +
		"}\r\n"
	if err := os.WriteFile(filepath.Join(dir, ".cg.json"), []byte(custom), 0o644); err != nil {
		t.Fatal(err)
	}

	forceInit = true
	defer func() { forceInit = false }()
	if err := runInit(nil, nil); err != nil {
		t.Fatalf("re-init failed: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(dir, ".cg.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got workspace.Config
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.Version != Version {
		t.Errorf("version = %q, want %q", got.Version, Version)
	}
	wantIdx := map[string]string{
		"projects": "work/PROJECTS.md",
		"notes":    "kb/NOTES.md",
		"areas":    "areas/INDEX.md",
		"ideas":    "ideas/BACKLOG.md",
		"insights": "insights/DRAFTS.md",
	}
	if !reflect.DeepEqual(got.Indexes, wantIdx) {
		t.Errorf("indexes = %v, want %v", got.Indexes, wantIdx)
	}
	wantWT := workspace.WorktreeConfig{Root: "../wt", BranchPrefix: "s/", LandingBranch: "trunk", LandingStrategy: "local"}
	if got.Worktree == nil || *got.Worktree != wantWT {
		t.Errorf("worktree = %+v, want %+v", got.Worktree, wantWT)
	}
	wantSess := workspace.SessionConfig{ActiveWindowMin: 7, PruneDays: 3, GateTemplate: "my/gate.md", BadgeFormat: "{project}", StatuslineUpstream: "bash ~/mine.sh"}
	if got.Session == nil || !reflect.DeepEqual(*got.Session, wantSess) {
		t.Errorf("session = %+v, want %+v", got.Session, wantSess)
	}
	if got.PushPolicy == nil || got.PushPolicy.Source != "my/policy.json" {
		t.Errorf("pushPolicy = %+v, want source my/policy.json", got.PushPolicy)
	}
	if got.Registries["work"].Raw() != "https://example.com/index.json" || got.Registries[extension.BuiltinRegistryAlias].Raw() != extension.DefaultRegistryURL {
		t.Errorf("registries = %v, want work kept and %q added", got.Registries, extension.BuiltinRegistryAlias)
	}
	if got.Share == nil || got.Share.Owner != "Me" || len(got.Share.Denylist) != 1 || got.Share.Audiences["team"].Repo.Raw() != "git@example.com:s.git" {
		t.Errorf("share = %+v, want it carried over", got.Share)
	}
}

// TestInitForceDefaultsMissingSettings: a sparse prior .cg.json gets the
// defaults for everything it leaves out, exactly as a fresh init would.
func TestInitForceDefaultsMissingSettings(t *testing.T) {
	got := initConfig(&workspace.Config{Type: workspace.TypeConsigliere, Version: "0.0.1", Indexes: map[string]string{"areas": ""}}, t.TempDir())
	fresh := initConfig(nil, t.TempDir())
	if !reflect.DeepEqual(got, fresh) {
		t.Errorf("sparse re-init = %+v, want fresh defaults %+v", got, fresh)
	}
}

func TestInitGitignoreExcludesLocalConfig(t *testing.T) {
	dir := t.TempDir()
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	defer chdir(t, origDir)
	chdir(t, dir)
	// An existing .gitignore (a clone, or an older workspace) gets the entry.
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("node_modules/"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := runInit(nil, nil); err != nil {
		t.Fatalf("init failed: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".gitignore"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "node_modules/\n\n" + localConfigIgnoreComment + "\n.cg.local.json\n"; string(data) != want {
		t.Errorf(".gitignore = %q, want %q", data, want)
	}
}

func TestInitTemplateGitignoreExcludesLocalConfig(t *testing.T) {
	data, err := embeddedFS.ReadFile("workspace/.gitignore")
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := ensureGitignoreEntry(writeTemp(t, ".gitignore", string(data)), ".cg.local.json", "#", true); err != nil || changed {
		t.Errorf("the template .gitignore should already ignore .cg.local.json (changed %v, err %v)", changed, err)
	}
}

func writeTemp(t *testing.T, name, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestEnsureGitignoreEntry(t *testing.T) {
	for _, tc := range []struct{ name, before, after string }{
		{"no file", "", "# c\nx.json\n"},
		{"trailing newline", "a\n", "a\n\n# c\nx.json\n"},
		{"blank line at end", "a\n\n", "a\n\n# c\nx.json\n"},
		{"no trailing newline", "a", "a\n\n# c\nx.json\n"},
		{"CRLF", "a\r\nb\r\n", "a\r\nb\r\n\r\n# c\r\nx.json\r\n"},
		{"already there", "a\nx.json\n", "a\nx.json\n"},
		{"anchored", "/x.json\r\n", "/x.json\r\n"},
		{"trailing space", "x.json  \n", "x.json  \n"},
		{"trailing tab is another pattern", "x.json\t\n", "x.json\t\n\n# c\nx.json\n"},
		{"leading space is another pattern", " x.json\n", " x.json\n\n# c\nx.json\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, ".gitignore")
			if tc.before != "" {
				if err := os.WriteFile(path, []byte(tc.before), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			// The dry run reports the same answer and writes nothing.
			would, err := ensureGitignoreEntry(dir, "x.json", "# c", false)
			if err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(path); string(got) != tc.before {
				t.Fatalf("dry run wrote %q", got)
			}
			changed, err := ensureGitignoreEntry(dir, "x.json", "# c", true)
			if err != nil {
				t.Fatal(err)
			}
			got, _ := os.ReadFile(path)
			if string(got) != tc.after || changed != (tc.before != tc.after) || would != changed {
				t.Errorf("got %q (changed %v), want %q", got, changed, tc.after)
			}
		})
	}
}

// A .gitignore that is a link is left alone, wherever it points: inside the
// workspace it could name .git/config.
func TestEnsureGitignoreEntryLeavesLinkAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need extra privileges on Windows")
	}
	dir := t.TempDir()
	for _, target := range []string{filepath.Join(t.TempDir(), "elsewhere"), filepath.Join(dir, "inside")} {
		if err := os.WriteFile(target, []byte("a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		gi := filepath.Join(dir, ".gitignore")
		_ = os.Remove(gi)
		if err := os.Symlink(target, gi); err != nil {
			t.Fatal(err)
		}
		if _, err := ensureGitignoreEntry(dir, "x.json", "# c", true); !errors.Is(err, errGitignoreLink) {
			t.Errorf("%s: err = %v, want errGitignoreLink", target, err)
		}
		if got, _ := os.ReadFile(target); string(got) != "a\n" {
			t.Errorf("%s changed: %q", target, got)
		}
	}
}

// cg init doesn't create the target of a dangling .gitignore link.
func TestInitLeavesDanglingGitignoreLinkAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need extra privileges on Windows")
	}
	dir := t.TempDir()
	target := filepath.Join(t.TempDir(), "nowhere")
	if err := os.Symlink(target, filepath.Join(dir, ".gitignore")); err != nil {
		t.Fatal(err)
	}
	origDir, _ := os.Getwd()
	defer chdir(t, origDir)
	chdir(t, dir)

	if err := runInit(nil, nil); err != nil {
		t.Fatalf("init failed: %v", err)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Errorf("init created the link's target %s (err %v)", target, err)
	}
}

// cg init leaves a .gitignore it may not write alone, with a warning.
func TestInitLeavesReadOnlyGitignoreAlone(t *testing.T) {
	dir := t.TempDir()
	origDir, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	defer chdir(t, origDir)
	chdir(t, dir)
	gi := filepath.Join(dir, ".gitignore")
	if err := os.WriteFile(gi, []byte("node_modules/\n"), 0o400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(gi, 0o600) })

	if err := runInit(nil, nil); err != nil {
		t.Fatalf("init failed: %v", err)
	}
	if data, _ := os.ReadFile(gi); string(data) != "node_modules/\n" {
		t.Errorf(".gitignore changed: %q", data)
	}
}

// S17, S18, S20: cg init creates both indexes without the # column, and a row
// added to the created project index is read by cg status, cg match and
// cg share.
func TestInitIndexesWithoutHashColumn(t *testing.T) {
	dir := t.TempDir()
	origDir, _ := os.Getwd()
	defer chdir(t, origDir)
	chdir(t, dir)
	forceInit = false
	if err := runInit(nil, nil); err != nil {
		t.Fatalf("init failed: %v", err)
	}

	todoPath := filepath.Join(dir, "projects", "TODO.md")
	todo := readFile(t, todoPath)
	const projectHeader = "| Project | Status | Areas | Folder |\n|---------|--------|-------|--------|\n"
	if n := strings.Count(todo, projectHeader); n != 2 {
		t.Errorf("projects/TODO.md has %d tables with header %q, want 2:\n%s", n, projectHeader, todo)
	}
	for _, heading := range []string{"## Active Projects\n", "## Standing Commitments\n"} {
		if !strings.Contains(todo, heading) {
			t.Errorf("projects/TODO.md lacks %q", heading)
		}
	}
	backlog := readFile(t, filepath.Join(dir, "ideas", "BACKLOG.md"))
	const ideaHeader = "| Idea | Status | Areas | Tags | One-liner |\n|------|--------|-------|------|-----------|\n"
	if !strings.Contains(backlog, ideaHeader) {
		t.Errorf("ideas/BACKLOG.md lacks header %q:\n%s", ideaHeader, backlog)
	}
	for name, content := range map[string]string{"projects/TODO.md": todo, "ideas/BACKLOG.md": backlog} {
		if strings.Contains(content, "| # |") {
			t.Errorf("%s still has a # column:\n%s", name, content)
		}
	}

	// S20: one row in each project table, as a session adds them.
	activeRow := "| OAuth Strategy | In Progress | `auth` | [oauth-strategy](oauth-strategy/) |\n"
	standingRow := "| Weekly Review | In Progress | `ops` | [weekly-review](weekly-review/) |\n"
	first := strings.Index(todo, projectHeader)
	second := strings.LastIndex(todo, projectHeader)
	if first < 0 || second <= first {
		t.Fatalf("cannot find both project tables in:\n%s", todo)
	}
	at1, at2 := first+len(projectHeader), second+len(projectHeader)
	todo = todo[:at1] + activeRow + todo[at1:at2] + standingRow + todo[at2:]
	if err := os.WriteFile(todoPath, []byte(todo), 0o644); err != nil {
		t.Fatal(err)
	}

	projects, err := parseProjectIndex(atPath(todoPath))
	if err != nil {
		t.Fatal(err)
	}
	want := []project{
		{Name: "OAuth Strategy", Status: "In Progress", Areas: "`auth`", Folder: "oauth-strategy", Section: "Active Projects"},
		{Name: "Weekly Review", Status: "In Progress", Areas: "`ops`", Folder: "weekly-review", Section: standingSection},
	}
	if !reflect.DeepEqual(projects, want) {
		t.Errorf("parseProjectIndex = %+v, want %+v", projects, want)
	}
	if got, want := projectsSummary(atPath(todoPath)), "Projects: 2 total, 1 active, 1 standing"; got != want {
		t.Errorf("projectsSummary = %q, want %q", got, want)
	}
	if p, err := indexedProjectAt(todoPath, "oauth-strategy"); err != nil || p.Status != "In Progress" {
		t.Errorf("indexedProject = %+v, %v; want the OAuth Strategy row", p, err)
	}

	var runErr error
	out := captureStdout(t, func() { runErr = runMatch(matchCmd, []string{"continue", "the", "oauth", "strategy", "work"}) })
	if runErr != nil {
		t.Fatal(runErr)
	}
	if !strings.Contains(out, "MATCH: OAuth Strategy\n") {
		t.Errorf("cg match output = %q, want a MATCH for OAuth Strategy", out)
	}
}

// S19: cg init, with or without --force, leaves existing indexes byte for
// byte unchanged, # column included.
func TestInitLeavesExistingIndexesUnchanged(t *testing.T) {
	for _, force := range []bool{false, true} {
		t.Run(map[bool]string{false: "init", true: "force"}[force], func(t *testing.T) {
			dir := t.TempDir()
			origDir, _ := os.Getwd()
			defer chdir(t, origDir)
			chdir(t, dir)
			forceInit = false
			defer func() { forceInit = false }()
			if force {
				if err := runInit(nil, nil); err != nil {
					t.Fatalf("first init failed: %v", err)
				}
			}

			existing := map[string]string{
				filepath.Join("projects", "TODO.md"): "## Active Projects\n\n| # | Project | Status | Areas | Folder |\n|---|---------|--------|-------|--------|\n| 1 | Pilot | In Progress | `a` | [pilot](pilot/) |\n",
				filepath.Join("ideas", "BACKLOG.md"): "## Index\n\n| # | Idea | Status | Areas | Tags | One-liner |\n|---|------|--------|-------|------|-----------|\n| 7 | [x](x.md) | raw | `a` | t | one |\n",
			}
			for rel, content := range existing {
				if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, rel)), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, rel), []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			forceInit = force
			if err := runInit(nil, nil); err != nil {
				t.Fatalf("init failed: %v", err)
			}
			for rel, content := range existing {
				if got := readFile(t, filepath.Join(dir, rel)); got != content {
					t.Errorf("%s changed:\n got %q\nwant %q", rel, got, content)
				}
			}
		})
	}
}

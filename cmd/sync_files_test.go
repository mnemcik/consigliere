package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/manifest"
	syncpkg "github.com/mnemcik/consigliere/internal/sync"
	"github.com/mnemcik/consigliere/internal/workspace"
	"github.com/mnemcik/consigliere/templates"
)

// The .claude/ files follow the same reconcile contract as notes: an untouched
// stale file is updated, a user-edited one is left alone, a missing new one is
// installed, and a file cg never recorded is only taken over when it already
// matches. Ids are real frameworkClaudeFiles entries so the install mode applies.
func TestApplySyncClaudeFilesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	const (
		skill   = ".claude/skills/wrap/SKILL.md"      // recorded, untouched, stale → updated
		command = ".claude/commands/cg-sync.md"       // recorded, user-edited → drifted
		hook    = ".claude/hooks/session-end.sh"      // recorded, untouched, stale → updated, stays executable
		fresh   = ".claude/commands/cg-init.md"       // not recorded, absent → installed
		foreign = ".claude/commands/match-project.md" // not recorded, different file on disk → drifted
		adopted = ".claude/statusline.sh"             // not recorded, already identical → recorded
	)
	write := func(id, body string, mode os.FileMode) {
		t.Helper()
		p := filepath.Join(dir, filepath.FromSlash(id))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(skill, "---\nname: wrap\n---\nskill v1\n", 0o644)
	write(command, "USER EDITED command\n", 0o644)
	write(hook, "#!/bin/sh\nhook v1\n", 0o755)
	write(foreign, "the user's own match-project\n", 0o644)
	write(adopted, "#!/bin/sh\nstatusline v2\n", 0o755)
	mustWrite(t, filepath.Join(dir, "CLAUDE.md"), "# CLAUDE.md\n")

	mf := &manifest.Manifest{
		SchemaVersion: manifest.SchemaVersion,
		Sections:      map[string]manifest.Artifact{},
		Notes:         map[string]manifest.Artifact{},
		Files: map[string]manifest.Artifact{
			skill:   {Hash: manifest.HashContent("---\nname: wrap\n---\nskill v1\n")},
			command: {Hash: manifest.HashContent("command v1\n")},
			hook:    {Hash: manifest.HashContent("#!/bin/sh\nhook v1\n")},
		},
	}

	fw := map[string][]byte{
		skill:   []byte("---\nname: wrap\n---\nskill v2\n"),
		command: []byte("command v2\n"),
		hook:    []byte("#!/bin/sh\nhook v2\n"),
		fresh:   []byte("cg-init v2\n"),
		foreign: []byte("match-project v2\n"),
		adopted: []byte("#!/bin/sh\nstatusline v2\n"),
	}

	report, err := buildSyncReport(dir, mf, "# CLAUDE.md\n", nil, hashFiles(fw))
	if err != nil {
		t.Fatalf("buildSyncReport: %v", err)
	}
	status := map[string]syncpkg.Status{}
	for _, it := range report.Items {
		if it.Kind == syncpkg.KindFile {
			status[it.ID] = it.Status
		}
	}
	want := map[string]syncpkg.Status{
		skill:   syncpkg.StatusUpdatable,
		command: syncpkg.StatusDrifted,
		hook:    syncpkg.StatusUpdatable,
		fresh:   syncpkg.StatusNew,
		foreign: syncpkg.StatusDrifted,
		adopted: syncpkg.StatusNew,
	}
	for id, w := range want {
		if status[id] != w {
			t.Errorf("%s: status %q, want %q", id, status[id], w)
		}
	}

	applied, err := applySync(dir, mf, report, nil, nil, fw)
	if err != nil {
		t.Fatalf("applySync: %v", err)
	}
	if len(applied.Files) != 4 {
		t.Errorf("applied files = %v, want skill, hook, fresh, adopted", applied.Files)
	}

	read := func(id string) string { return readFile(t, filepath.Join(dir, filepath.FromSlash(id))) }
	if got := read(skill); got != string(fw[skill]) {
		t.Errorf("skill not updated (frontmatter included): %q", got)
	}
	if got := read(command); got != "USER EDITED command\n" {
		t.Errorf("user-edited command was clobbered: %q", got)
	}
	if got := read(foreign); got != "the user's own match-project\n" {
		t.Errorf("unrecorded file that differs was clobbered: %q", got)
	}
	if got := read(fresh); got != string(fw[fresh]) {
		t.Errorf("new file not installed: %q", got)
	}
	fi, err := os.Stat(filepath.Join(dir, filepath.FromSlash(hook)))
	if err != nil || runtime.GOOS != "windows" && fi.Mode()&0o111 == 0 { // Windows has no executable bit
		t.Errorf("hook must stay executable after update: %v %v", fi.Mode(), err)
	}

	reloaded, err := manifest.Load(dir)
	if err != nil || reloaded == nil {
		t.Fatalf("reloading manifest: %v", err)
	}
	if _, ok := reloaded.Files[adopted]; !ok {
		t.Error("identical unrecorded file was not recorded, so its next update would read as drift")
	}
	if _, ok := reloaded.Files[foreign]; ok {
		t.Error("an unrecorded file that differs must stay unrecorded")
	}

	// Convergence: only the two files cg must not touch remain actionable.
	report2, err := buildSyncReport(dir, reloaded, "# CLAUDE.md\n", nil, hashFiles(fw))
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range report2.Items {
		leftAloneDrift := (it.ID == command || it.ID == foreign) && it.Status == syncpkg.StatusDrifted
		if it.Status != syncpkg.StatusUpToDate && !leftAloneDrift {
			t.Errorf("after apply, %s %s = %q", it.Kind, it.ID, it.Status)
		}
	}
}

// A workspace that declined Claude Code integration at init has none of the
// files and no records; sync must not install them.
func TestBuildSyncReportSkipsClaudeFilesWhenNotInstalled(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "CLAUDE.md"), "# CLAUDE.md\n")
	mf := &manifest.Manifest{SchemaVersion: manifest.SchemaVersion}

	fw, err := embeddedClaudeFileContents()
	if err != nil {
		t.Fatal(err)
	}
	report, err := buildSyncReport(dir, mf, "# CLAUDE.md\n", nil, hashFiles(fw))
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range report.Items {
		if it.Kind == syncpkg.KindFile {
			t.Errorf("opted-out workspace got file item %s (%s)", it.ID, it.Status)
		}
	}
}

// The case that started this: a workspace initialised before a skill shipped
// has the other .claude/ files but not the skill, and no file records at all.
// `cg sync --apply` must install the skill, and record the files it can prove
// are unedited, without touching the ones it can't.
func TestSyncInstallsSkillMissingFromOlderWorkspace(t *testing.T) {
	dir := t.TempDir()
	origDir, _ := os.Getwd()
	defer chdir(t, origDir)
	chdir(t, dir)
	forceInit = false
	if err := runInit(nil, nil); err != nil {
		t.Fatalf("init failed: %v", err)
	}

	// Rewind to a pre-tracking workspace: no file records, no wrap skill, and
	// one hook the user customised.
	mf, err := manifest.Load(dir)
	if err != nil || mf == nil {
		t.Fatalf("loading manifest: %v", err)
	}
	mf.Files = nil
	if err := mf.Save(dir); err != nil {
		t.Fatal(err)
	}
	skillPath := filepath.Join(dir, ".claude", "skills", "wrap", "SKILL.md")
	if err := os.Remove(skillPath); err != nil {
		t.Fatal(err)
	}
	hookPath := filepath.Join(dir, ".claude", "hooks", "pull-latest-main.sh")
	if err := os.WriteFile(hookPath, []byte("#!/bin/sh\n# mine\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// Most tests run as "dev", which has no order.
	syncApply, syncUnreleased = true, !syncpkg.IsPlainVersion(Version)
	defer func() { syncApply, syncUnreleased = false, false }()
	if err := runSync(nil, nil); err != nil {
		t.Fatalf("sync failed: %v", err)
	}

	want, err := embeddedFS.ReadFile("skills/wrap/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, skillPath); got != string(want) {
		t.Error("wrap skill was not installed by cg sync --apply")
	}
	if got := readFile(t, hookPath); got != "#!/bin/sh\n# mine\n" {
		t.Errorf("customised hook was clobbered: %q", got)
	}
	reloaded, err := manifest.Load(dir)
	if err != nil || reloaded == nil {
		t.Fatalf("reloading manifest: %v", err)
	}
	if _, ok := reloaded.Files[".claude/skills/wrap/SKILL.md"]; !ok {
		t.Error("installed skill not recorded")
	}
	if _, ok := reloaded.Files[".claude/hooks/pull-latest-main.sh"]; ok {
		t.Error("customised hook must not be recorded as cg's own")
	}
	if _, ok := reloaded.Files[".claude/commands/cg-sync.md"]; !ok {
		t.Error("unedited command not recorded")
	}
}

// A section that is on disk, byte-identical, but missing from the manifest is
// "new"; applying it must record it, not append a second copy.
func TestApplySyncNewSectionAlreadyOnDiskIsNotDuplicated(t *testing.T) {
	dir := t.TempDir()
	claude := "# CLAUDE.md\n<!-- cg:section:start=x -->\nbody\n<!-- cg:section:end=x -->\n"
	mustWrite(t, filepath.Join(dir, "CLAUDE.md"), claude)
	mf := &manifest.Manifest{
		SchemaVersion: manifest.SchemaVersion,
		Sections:      map[string]manifest.Artifact{},
		Notes:         map[string]manifest.Artifact{},
	}
	report, err := buildSyncReport(dir, mf, claude, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := applySync(dir, mf, report, manifest.ParseSections(claude), nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "CLAUDE.md")); got != claude {
		t.Errorf("CLAUDE.md changed; want the section recorded in place:\n%s", got)
	}
	if _, ok := mf.Sections["x"]; !ok {
		t.Error("section not recorded")
	}
}

// Every framework .claude/ file's current content must be in the generated
// history, which is how a contributor is made to regenerate it: a file changed
// without `go generate ./cmd` would leave its previous released version
// unknown, and every workspace still on that version would read as edited.
func TestClaudeFileHistoryCoversEmbed(t *testing.T) {
	for _, f := range frameworkClaudeFiles {
		data, err := embeddedFS.ReadFile(f.src)
		if err != nil {
			t.Fatalf("reading embedded %s: %v", f.src, err)
		}
		if !knownClaudeFileHash(f.dst, manifest.HashContent(string(data))) {
			t.Errorf("%s changed but claude_file_history_gen.go was not regenerated; run `go generate ./cmd`", f.src)
		}
	}
}

// withHistory adds a shipped version of src to the history for one test.
func withHistory(t *testing.T, src, content string) {
	t.Helper()
	orig := claudeFileHistory[src]
	claudeFileHistory[src] = append(append([]string(nil), orig...), manifest.HashContent(content))
	t.Cleanup(func() { claudeFileHistory[src] = orig })
}

// The motivating case: a workspace from before cg tracked .claude/ files still
// has an older shipped wrap skill, unedited. It has no record, but its bytes
// match a released version, so sync must update it rather than call it drifted.
func TestSyncUpdatesUnrecordedFileAtAShippedVersion(t *testing.T) {
	dir := t.TempDir()
	const id = ".claude/skills/wrap/SKILL.md"
	const old = "---\nname: wrap\n---\nwrap as cg v1.11.0 shipped it\n"
	withHistory(t, "skills/wrap/SKILL.md", old)
	mustWrite(t, filepath.Join(dir, "CLAUDE.md"), "# CLAUDE.md\n")
	if err := os.MkdirAll(filepath.Join(dir, ".claude", "skills", "wrap"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(dir, filepath.FromSlash(id)), old)
	mf := &manifest.Manifest{SchemaVersion: manifest.SchemaVersion, Sections: map[string]manifest.Artifact{}, Notes: map[string]manifest.Artifact{}}

	fw, err := embeddedClaudeFileContents()
	if err != nil {
		t.Fatal(err)
	}
	report, err := buildSyncReport(dir, mf, "# CLAUDE.md\n", nil, hashFiles(fw))
	if err != nil {
		t.Fatal(err)
	}
	if got := statusOf(report, id); got != syncpkg.StatusUpdatable {
		t.Fatalf("%s = %q, want updatable", id, got)
	}
	if _, err := applySync(dir, mf, report, nil, nil, fw); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, filepath.FromSlash(id))); got != string(fw[id]) {
		t.Error("shipped-version skill was not updated to the current one")
	}
}

// A file of the user's own at one of cg's paths does not opt the workspace in:
// sync must not install the rest of the integration on the strength of it.
func TestUsersOwnFileDoesNotOptIn(t *testing.T) {
	dir := t.TempDir()
	mustWrite(t, filepath.Join(dir, "CLAUDE.md"), "# CLAUDE.md\n")
	if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(dir, ".claude", "statusline.sh"), "#!/bin/sh\necho mine\n")
	mf := &manifest.Manifest{SchemaVersion: manifest.SchemaVersion}

	fw, err := embeddedClaudeFileContents()
	if err != nil {
		t.Fatal(err)
	}
	report, err := buildSyncReport(dir, mf, "# CLAUDE.md\n", nil, hashFiles(fw))
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range report.Items {
		if it.Kind == syncpkg.KindFile {
			t.Errorf("user's own statusline opted the workspace in: %s %s", it.ID, it.Status)
		}
	}
}

// After a drift is resolved by taking the framework copy, the record must move
// to that copy. Otherwise the next framework change reads as a user edit again.
func TestApplySyncRecordsTakenFrameworkCopy(t *testing.T) {
	dir := t.TempDir()
	const id = ".claude/hooks/session-end.sh"
	mustWrite(t, filepath.Join(dir, "CLAUDE.md"), "# CLAUDE.md\n")
	if err := os.MkdirAll(filepath.Join(dir, ".claude", "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(dir, filepath.FromSlash(id)), "v2\n") // the user took v2 by hand
	mf := &manifest.Manifest{
		SchemaVersion: manifest.SchemaVersion,
		Sections:      map[string]manifest.Artifact{},
		Notes:         map[string]manifest.Artifact{},
		Files:         map[string]manifest.Artifact{id: {Hash: manifest.HashContent("v1\n")}},
	}

	v2 := map[string][]byte{id: []byte("v2\n")}
	report, err := buildSyncReport(dir, mf, "# CLAUDE.md\n", nil, hashFiles(v2))
	if err != nil {
		t.Fatal(err)
	}
	if got := statusOf(report, id); got != syncpkg.StatusUpToDate {
		t.Fatalf("%s = %q, want up-to-date", id, got)
	}
	if _, err := applySync(dir, mf, report, nil, nil, v2); err != nil {
		t.Fatal(err)
	}

	v3 := map[string][]byte{id: []byte("v3\n")}
	report, err = buildSyncReport(dir, mf, "# CLAUDE.md\n", nil, hashFiles(v3))
	if err != nil {
		t.Fatal(err)
	}
	if got := statusOf(report, id); got != syncpkg.StatusUpdatable {
		t.Errorf("after taking v2, framework v3 gives %q, want updatable", got)
	}
}

// An unsafe target must fail the apply before anything is written: CLAUDE.md
// rewritten with the manifest left behind would turn untouched sections into
// drift on the next release.
func TestApplySyncChecksPathsBeforeWriting(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	claude := "# CLAUDE.md\n<!-- cg:section:start=s -->\nv1\n<!-- cg:section:end=s -->\n"
	mustWrite(t, filepath.Join(dir, "CLAUDE.md"), claude)
	if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, ".claude", "skills")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	mf := &manifest.Manifest{
		SchemaVersion: manifest.SchemaVersion,
		Sections:      map[string]manifest.Artifact{"s": {Hash: manifest.HashContent("v1")}},
		Notes:         map[string]manifest.Artifact{},
		// One recorded file: the workspace uses cg's .claude/ files, so the
		// skill is a candidate to install.
		Files: map[string]manifest.Artifact{".claude/statusline.sh": {Hash: manifest.HashContent("gone\n")}},
	}
	frameworkCLAUDE := "# CLAUDE.md\n<!-- cg:section:start=s -->\nv2\n<!-- cg:section:end=s -->\n"
	files := map[string][]byte{".claude/skills/wrap/SKILL.md": []byte("skill\n")}

	report, err := buildSyncReport(dir, mf, frameworkCLAUDE, nil, hashFiles(files))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := applySync(dir, mf, report, manifest.ParseSections(frameworkCLAUDE), nil, files); err == nil {
		t.Fatal("expected apply to refuse a target behind a symlink")
	}
	if got := readFile(t, filepath.Join(dir, "CLAUDE.md")); got != claude {
		t.Error("CLAUDE.md was written before the unsafe path was refused")
	}
	if _, err := os.Stat(filepath.Join(outside, "wrap", "SKILL.md")); err == nil {
		t.Error("wrote through the symlink")
	}
}

// statusOf returns the status of the item with id, or "" if absent.
func statusOf(r syncpkg.Report, id string) syncpkg.Status {
	for _, it := range r.Items {
		if it.ID == id {
			return it.Status
		}
	}
	return ""
}

// consigliere#122: after cg sync --apply, .cg.json carries the framework
// version the manifest records, so cg sync and cg status report it, and the
// rest of .cg.json survives byte for byte, including keys this binary does not
// model.
func TestSyncApplyRecordsVersionInCgJSON(t *testing.T) {
	dir := initForVersionTest(t)
	origVersion := Version
	Version = "1.25.0"
	defer func() { Version = origVersion }()
	cfgPath := filepath.Join(dir, workspace.ConfigFile)
	before := readFile(t, cfgPath)

	runSyncApply(t)

	if got, want := readFile(t, cfgPath), strings.Replace(before, `"version": "1.0.0"`, `"version": "1.25.0"`, 1); got != want {
		t.Errorf(".cg.json after sync\n%s\nwant only the version changed:\n%s", got, want)
	}
	if mf, err := manifest.Load(dir); err != nil || mf == nil || mf.FrameworkVersion != "1.25.0" {
		t.Errorf("manifest version: %+v, %v", mf, err)
	}
}

// A dev build has no release version, so it leaves .cg.json alone.
func TestSyncApplyDevBuildLeavesCgJSONVersion(t *testing.T) {
	dir := initForVersionTest(t)
	origVersion := Version
	Version = "dev"
	defer func() { Version = origVersion }()

	runSyncApply(t)

	if cfg, err := workspace.Detect(dir); err != nil || cfg == nil || cfg.Version != "1.0.0" {
		t.Errorf("dev build rewrote .cg.json version: %+v, %v", cfg, err)
	}
}

// initForVersionTest initialises a workspace in a temp dir (and chdirs there),
// sets its .cg.json version to 1.0.0 and adds a key Config does not model.
func initForVersionTest(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	origDir, _ := os.Getwd()
	t.Cleanup(func() { chdir(t, origDir) })
	chdir(t, dir)
	forceInit = false
	origVersion := Version
	Version = "1.0.0" // the workspace's
	err := runInit(nil, nil)
	Version = origVersion
	if err != nil {
		t.Fatalf("init failed: %v", err)
	}
	cfgPath := filepath.Join(dir, workspace.ConfigFile)
	cfg := readFile(t, cfgPath)
	cfg = regexp.MustCompile(`"version": "[^"]*"`).ReplaceAllString(cfg, `"version": "1.0.0"`)
	cfg = strings.Replace(cfg, `"type": "consigliere",`, `"type": "consigliere",`+"\n"+`  "futureBlock": {"keep": true},`, 1)
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func runSyncApply(t *testing.T) {
	t.Helper()
	// Most tests run as "dev", which has no order.
	syncApply, syncUnreleased = true, !syncpkg.IsPlainVersion(Version)
	defer func() { syncApply, syncUnreleased = false, false }()
	if err := runSync(nil, nil); err != nil {
		t.Fatalf("sync failed: %v", err)
	}
}

// A .cg.json whose version the patch cannot handle warns once and lets the
// already-written sync stand, instead of failing every run from then on.
func TestSyncApplyWarnsWhenVersionIsNotAString(t *testing.T) {
	dir := initForVersionTest(t)
	origVersion := Version
	Version = "1.25.0"
	defer func() { Version = origVersion }()
	cfgPath := filepath.Join(dir, workspace.ConfigFile)
	cfg := strings.Replace(readFile(t, cfgPath), `"version": "1.0.0"`, `"version": null`, 1)
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}

	runSyncApply(t) // fails the test if runSync returns an error

	if mf, err := manifest.Load(dir); err != nil || mf == nil || mf.FrameworkVersion != "1.25.0" {
		t.Errorf("sync did not complete: %+v, %v", mf, err)
	}
}

// A workspace made before `cg init` ignored .cg.local.json gets the entry
// from `cg sync`: listed by the dry run, added by --apply.
func TestSyncAddsLocalConfigIgnore(t *testing.T) {
	dir := initForVersionTest(t)
	gi := filepath.Join(dir, ".gitignore")
	before := strings.Replace(readFile(t, gi), ".cg.local.json\n", "", 1)
	if err := os.WriteFile(gi, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := runSync(nil, nil); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if got := readFile(t, gi); got != before {
		t.Fatalf("the dry run changed .gitignore:\n%s", got)
	}
	runSyncApply(t)
	if got := readFile(t, gi); !strings.Contains(got, "\n.cg.local.json\n") {
		t.Errorf("sync --apply did not add the entry:\n%s", got)
	}
}

// A .gitignore cg may not write is left alone with a warning: the rest of
// `cg sync --apply` still counts.
func TestSyncLeavesReadOnlyGitignoreAlone(t *testing.T) {
	dir := initForVersionTest(t)
	gi := filepath.Join(dir, ".gitignore")
	before := strings.Replace(readFile(t, gi), ".cg.local.json\n", "", 1)
	if err := os.WriteFile(gi, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(gi, 0o400); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(gi, 0o600) })

	runSyncApply(t)
	if got := readFile(t, gi); got != before {
		t.Errorf("sync --apply changed a read-only .gitignore:\n%s", got)
	}
}

// E1: cg sync names each framework hook wrapper .claude/settings.json doesn't
// call, in the dry run and with --apply, and never edits settings.json.
func TestSyncNamesUnwiredHookWrappers(t *testing.T) {
	dir := initForVersionTest(t)
	settings := filepath.Join(dir, ".claude", "settings.json")
	if out := captureStdout(t, func() {
		if err := runSync(nil, nil); err != nil {
			t.Fatal(err)
		}
	}); strings.Contains(out, "not wired") {
		t.Fatalf("a fresh workspace reported unwired hooks:\n%s", out)
	}

	// A workspace whose settings.json predates the repo-gate entry.
	old := regexp.MustCompile(`(?s),\s*\{\s*"matcher": "Write\|Edit\|NotebookEdit",\s*"hooks": \[\s*\{[^}]*repo-gate\.sh[^}]*\}\s*\]\s*\}`).
		ReplaceAllString(readFile(t, settings), "")
	if strings.Contains(old, "repo-gate") {
		t.Fatalf("test setup: entry not removed:\n%s", old)
	}
	if err := os.WriteFile(settings, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	want := ".claude/hooks/repo-gate.sh is not wired: add its entry to .claude/settings.json, as shown in " + hookWiringDocs
	for name, run := range map[string]func(){
		"dry run": func() {
			if err := runSync(nil, nil); err != nil {
				t.Fatal(err)
			}
		},
		"apply": func() { runSyncApply(t) },
	} {
		out := captureStdout(t, run)
		if strings.Count(out, "not wired") != 1 || !strings.Contains(out, want) {
			t.Errorf("%s: want one line %q, got:\n%s", name, want, out)
		}
		if got := readFile(t, settings); got != old {
			t.Errorf("%s edited settings.json", name)
		}
	}
}

// E1 edge cases: no settings.json references nothing; one that doesn't parse
// gives no notice.
func TestUnwiredHookWrappers(t *testing.T) {
	dir := t.TempDir()
	report := syncpkg.Report{Items: []syncpkg.Item{
		{Kind: syncpkg.KindFile, ID: ".claude/hooks/repo-gate.sh", Status: syncpkg.StatusNew},
		{Kind: syncpkg.KindFile, ID: ".claude/hooks/session-end.sh", Status: syncpkg.StatusUpToDate},
		{Kind: syncpkg.KindFile, ID: ".claude/hooks/gone.sh", Status: syncpkg.StatusRemoved},
		{Kind: syncpkg.KindFile, ID: ".claude/hooks/deleted.sh", Status: syncpkg.StatusMissing},
		{Kind: syncpkg.KindFile, ID: ".claude/statusline.sh", Status: syncpkg.StatusNew},
	}}
	if got := unwiredHookWrappers(dir, report); strings.Join(got, ",") != ".claude/hooks/repo-gate.sh,.claude/hooks/session-end.sh" {
		t.Errorf("no settings.json: %q", got)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWrite(t, filepath.Join(dir, ".claude", "settings.json"), `{"hooks":{"SessionEnd":[{"hooks":[{"type":"command","command":"$CLAUDE_PROJECT_DIR/.claude/hooks/session-end.sh"}]}]}}`)
	if got := unwiredHookWrappers(dir, report); strings.Join(got, ",") != ".claude/hooks/repo-gate.sh" {
		t.Errorf("session-end wired: %q", got)
	}
	mustWrite(t, filepath.Join(dir, ".claude", "settings.json"), `{not json`)
	if got := unwiredHookWrappers(dir, report); got != nil {
		t.Errorf("unparsable settings.json: %q", got)
	}
}

// G1: the template wires the repo-gate for Write, Edit and NotebookEdit with
// a 5-second timeout, beside the Bash push-policy entry.
func TestTemplateSettingsWiresRepoGate(t *testing.T) {
	data, err := templates.FS.ReadFile("workspace/.claude/settings.json")
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Command string `json:"command"`
				Timeout int    `json:"timeout"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatalf("template settings.json: %v", err)
	}
	found := false
	for _, g := range s.Hooks["PreToolUse"] {
		for _, h := range g.Hooks {
			if strings.HasSuffix(h.Command, "/.claude/hooks/repo-gate.sh") {
				found = g.Matcher == "Write|Edit|NotebookEdit" && h.Timeout == 5
			}
		}
	}
	if !found {
		t.Errorf("no PreToolUse Write|Edit|NotebookEdit entry for repo-gate.sh with timeout 5:\n%s", data)
	}
}

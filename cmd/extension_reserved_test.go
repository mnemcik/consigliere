package cmd

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// Tests for #440: reserved names and one source for each name. The scenario
// numbers are those of specs/gh-440-reserved-names/spec.md.

const (
	cgRepoURL    = "https://github.com/mnemcik/cg-extensions"
	otherRepoURL = "https://git.example.com/someone/cg-extensions"
)

// serveAs makes git read each address from the local repo it maps to, so a
// test can install from an https or ssh address without a network.
func serveAs(t *testing.T, repos map[string]string) {
	t.Helper()
	var b strings.Builder
	for url, dir := range repos {
		b.WriteString("[url \"" + filepath.ToSlash(dir) + "\"]\n\tinsteadOf = " + url + "\n\tinsteadOf = " + url + ".git\n")
	}
	p := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(p, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", p)
}

// recordedFrom makes ws's entry for name one that an older cg installed from
// otherRepoURL (served from the entry's own repo), with its source on this machine.
func recordedFrom(t *testing.T, ws, name string) {
	t.Helper()
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	ref := findRef(cfg.Extensions, name)
	if ref == nil {
		t.Fatalf("%s isn't installed", name)
	}
	ref.Repo = gitx.NewRepo(otherRepoURL)
	if _, err := extension.FetchTree(context.Background(), ref.Repo, ref.Commit); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Save(ws); err != nil {
		t.Fatal(err)
	}
}

func wantRefused(t *testing.T, ws string, before map[string]string, err error, out string, parts ...string) {
	t.Helper()
	wantConflict(t, err, out, parts...)
	assertUnchanged(t, ws, before)
}

// A1, A2, A3, B4: install takes a reserved name from cg's repository and from a
// local folder only; no option changes that.
func TestInstallReservedName(t *testing.T) {
	requireGit(t)
	for _, name := range []string{"cg", "cg-demo"} {
		repo := makeExtRepo(t, commandsManifest(name, "1.0.0", "demo"))
		serveAs(t, map[string]string{cgRepoURL: repo, "git@github.com:mnemcik/cg-extensions": repo, otherRepoURL: repo})
		for _, from := range []string{cgRepoURL, "git@github.com:mnemcik/cg-extensions.git", repo} {
			mustRunExt(t, t.TempDir(), newWorkspace(t), "install", from)
		}
		ws := newWorkspace(t)
		before := snapshotDir(t, ws)
		for _, opts := range [][]string{nil, {"--force", "--switch-source"}} {
			out, err := runExtCfg(t, t.TempDir(), ws, append([]string{"install", otherRepoURL}, opts...)...)
			wantRefused(t, ws, before, err, out, `"`+name+`"`, otherRepoURL, "names starting with cg- are for cg's own extensions")
		}
	}
}

// A4: another catalogue in place of cg's own gives its entries no right to the
// names.
func TestReservedNameFromAReplacedCatalogue(t *testing.T) {
	requireGit(t)
	serveAs(t, map[string]string{otherRepoURL: makeExtRepo(t, commandsManifest("cg-demo", "1.0.0", "demo"))})
	serveCatalogue(t, `{"name":"demo","repo":"`+otherRepoURL+`"}`)
	ws := newWorkspace(t)
	before := snapshotDir(t, ws)
	out, err := runExt(t, ws, "install", "cg/demo")
	wantRefused(t, ws, before, err, out, "cg-demo", otherRepoURL)
}

// serveCatalogue puts a catalogue with these entries in place of cg's own.
func serveCatalogue(t *testing.T, entries string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"version":1,"extensions":[` + entries + `]}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("CONSIGLIERE_EXTENSIONS_REGISTRY", srv.URL)
}

// A6: an extension that broke the rule before cg had it keeps working and can
// be removed; only what would install it again is refused.
func TestInstalledReservedNameKeepsWorking(t *testing.T) {
	requireGit(t)
	manifest := strings.Replace(commandsManifest("cg-demo", "1.0.0", "demo"), `"contributes": {`,
		`"contributes": { "git-hooks": [{ "hook": "post-commit", "script": "hooks/pc.sh" }],`, 1)
	cfgHome, ws := t.TempDir(), hooksWorkspace(t)
	repo := installRepo(t, cfgHome, ws, manifest)
	// A note changed on both sides, so there is something to resolve.
	const note = "notes/cg-demo.md"
	for _, dir := range []string{ws, repo} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(note)), []byte("changed in "+filepath.Base(dir)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	updateExtRepo(t, repo, strings.Replace(manifest, "1.0.0", "1.0.1", 1), "")
	mustRunExt(t, cfgHome, ws, "update", "cg-demo")
	plain := installRepo(t, cfgHome, ws, commandsManifest("plain", "1.0.0", "plain"))
	serveAs(t, map[string]string{otherRepoURL: repo})
	recordedFrom(t, ws, "cg-demo")
	updateExtRepo(t, repo, strings.Replace(manifest, "1.0.0", "1.1.0", 1), "")
	updateExtRepo(t, plain, commandsManifest("plain", "1.1.0", "plain"), "")

	if out := mustRunExt(t, cfgHome, ws, "list"); strings.Contains(out, "won't run") {
		t.Errorf("its command doesn't run:\n%s", out)
	}
	if got := ensureGitHooks(context.Background(), ws); len(got) > 0 {
		t.Errorf("its git hook isn't approved: %v", got)
	}
	if out := mustRunExt(t, cfgHome, ws, "pending"); !strings.Contains(out, note) {
		t.Errorf("%s isn't pending:\n%s", note, out)
	}
	mustRunExt(t, cfgHome, ws, "resolve", "cg-demo", note, "--take")
	if got := readFile(t, filepath.Join(ws, filepath.FromSlash(note))); got != "changed in "+filepath.Base(repo) {
		t.Errorf("after resolve --take the note is %q", got)
	}
	mustRunExt(t, cfgHome, ws, "update", "plain")
	if out, err := runInitForce(t, cfgHome, ws); err != nil {
		t.Errorf("cg init with its source here: %v\n%s", err, out)
	}

	before := snapshotDir(t, ws)
	parts := []string{"cg-demo", otherRepoURL, "cg extension remove cg-demo"}
	for _, args := range [][]string{{"update", "cg-demo"}, {"update"}, {"install", otherRepoURL, "--force"}} {
		out, err := runExtCfg(t, cfgHome, ws, args...)
		wantRefused(t, ws, before, err, out, parts...)
	}
	newHome := t.TempDir()
	for range 2 { // the fetched source must not count as restored
		out, err := runInitForce(t, newHome, ws)
		wantConflict(t, err, out, parts...)
	}
	mustRunExt(t, cfgHome, ws, "remove", "cg-demo")
	mustRunExt(t, cfgHome, ws, "update")
}

// A2, A3: update and a restore by cg init take a reserved name from cg's
// repository and from a local folder, also once that folder is gone.
func TestUpdateAndRestoreReservedName(t *testing.T) {
	requireGit(t)
	for _, local := range []bool{false, true} {
		repo := makeExtRepo(t, commandsManifest("cg-demo", "1.0.0", "demo"))
		serveAs(t, map[string]string{cgRepoURL: repo})
		from := cgRepoURL
		if local {
			from = repo
		}
		cfgHome, ws := t.TempDir(), newWorkspace(t)
		mustRunExt(t, cfgHome, ws, "install", from)
		updateExtRepo(t, repo, commandsManifest("cg-demo", "1.1.0", "demo"), "")
		if out := mustRunExt(t, cfgHome, ws, "update"); !strings.Contains(out, "v1.0.0 → v1.1.0") {
			t.Errorf("%s: not updated:\n%s", from, out)
		}
		wantRestored(t, t.TempDir(), ws, "cg-demo")
		if !local {
			continue
		}
		if err := os.RemoveAll(filepath.Join(cfgHome, "consigliere", "extensions", "trees")); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(repo, repo+"-gone"); err != nil {
			t.Fatal(err)
		}
		wantRestored(t, cfgHome, ws, "cg-demo")
	}
}

func wantRestored(t *testing.T, cfgHome, ws, name string) {
	t.Helper()
	if done := restoredBy(t, cfgHome, ws); !strings.Contains(done, `extension "`+name+`" v`) {
		t.Errorf("cg init didn't restore %s:\n%s", name, done)
	}
}

// A5: a restore from a local folder that is gone doesn't warn of its skill.
func TestRestoreReservedSkillWithoutItsFolder(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), newWorkspace(t)
	repo := installRepo(t, cfgHome, ws, skillsManifest("demo", "1.0.0", "cg-help"))
	if err := os.RemoveAll(filepath.Join(cfgHome, "consigliere", "extensions", "trees")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(repo, repo+"-gone"); err != nil {
		t.Fatal(err)
	}
	out, err := runInitForce(t, cfgHome, ws)
	if err != nil || strings.Contains(out, "warning: ") {
		t.Errorf("cg init: %v\n%s", err, out)
	}
}

// restoredBy runs cg init and returns the lines of its summary that name a
// restored extension. The summary goes to the real stdout.
func restoredBy(t *testing.T, cfgHome, ws string) string {
	t.Helper()
	var lines []string
	for line := range strings.Lines(captureStdout(t, func() {
		if out, err := runInitForce(t, cfgHome, ws); err != nil {
			t.Errorf("cg init: %v\n%s", err, out)
		}
	})) {
		if strings.Contains(line, "re-installed at") {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "")
}

// A6: a refused update or install leaves no source behind that the next cg init
// takes for restored.
func TestRefusedRunLeavesNoSource(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), newWorkspace(t)
	repo := installRepo(t, cfgHome, ws, commandsManifest("cg-demo", "1.0.0", "demo"))
	installRepo(t, cfgHome, ws, commandsManifest("plain", "1.0.0", "plain"))
	mono := makeMonorepo(t, map[string]string{"bad": commandsManifest("cg-bad", "1.0.0", "bad"), "good": commandsManifest("good", "1.0.0", "good")})
	const monoURL = "https://git.example.net/x/mono"
	serveAs(t, map[string]string{otherRepoURL: repo, monoURL: mono})
	recordedFrom(t, ws, "cg-demo")

	newHome := t.TempDir()
	for _, run := range []func() (string, error){
		func() (string, error) { return runInitForce(t, newHome, ws) },
		func() (string, error) { return runExtCfg(t, newHome, ws, "update") },
		func() (string, error) { return runInitForce(t, newHome, ws) },
	} {
		out, err := run()
		wantConflict(t, err, out, "cg-demo", otherRepoURL)
	}
	// A tree that was there before the run stays.
	out, err := runExtCfg(t, cfgHome, ws, "update")
	wantConflict(t, err, out, "cg-demo")
	if done := restoredBy(t, cfgHome, ws); done != "" {
		t.Errorf("a refused update removed a source it didn't fetch:\n%s", done)
	}
	mustRunExt(t, newHome, ws, "remove", "cg-demo")
	wantRestored(t, newHome, ws, "plain")

	// Another extension of the same repository at the same commit.
	ws = newWorkspace(t)
	mustRunExt(t, cfgHome, ws, "install", monoURL, "--path", "good")
	newHome = t.TempDir()
	out, err = runExtCfg(t, newHome, ws, "install", monoURL, "--path", "bad")
	wantConflict(t, err, out, "cg-bad")
	wantRestored(t, newHome, ws, "good")
}

// A run that fails while applying: the source stays only for an extension that
// was applied from it, and only when no other one would look restored by it.
func TestFailedApplyLeavesNoSource(t *testing.T) {
	requireGit(t)
	const url = "https://git.example.net/x/mono"
	manifests := func(version string) map[string]string {
		return map[string]string{"aa": commandsManifest("aa", version, "aa"), "bb": commandsManifest("bb", version, "bb")}
	}
	mono := makeMonorepo(t, manifests("1.0.0"))
	serveAs(t, map[string]string{url: mono})
	cfgHome, ws := t.TempDir(), newWorkspace(t)
	index := filepath.Join(ws, "notes", "INDEX.md")
	if err := os.MkdirAll(filepath.Dir(index), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(index, []byte("# Notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"aa", "bb"} {
		mustRunExt(t, cfgHome, ws, "install", url, "--path", name)
	}
	// fails runs args while name's block in the notes index is broken.
	fails := func(home, name string, args ...string) string {
		t.Helper()
		good := readFile(t, index)
		end := "<!-- ext:" + name + ":index:end -->\n"
		if !strings.Contains(good, end) {
			t.Fatalf("no block of %s in:\n%s", name, good)
		}
		if err := os.WriteFile(index, []byte(strings.Replace(good, end, "", 1)), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := runExtCfg(t, home, ws, args...)
		wantConflict(t, err, out, `"`+name+`"`, "markers are broken")
		if err := os.WriteFile(index, []byte(good), 0o600); err != nil {
			t.Fatal(err)
		}
		return err.Error()
	}
	restores := func(home string, names ...string) {
		t.Helper()
		done := restoredBy(t, home, ws)
		for _, name := range []string{"aa", "bb"} {
			want := slices.Contains(names, name)
			if got := strings.Contains(done, `extension "`+name+`" v`); got != want {
				t.Errorf("restored %s: %v, want %v", name, got, want)
			}
		}
	}

	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	oldCommit := findRef(cfg.Extensions, "aa").Commit
	newHome := t.TempDir()
	fails(newHome, "aa", "install", url, "--path", "aa")
	restores(newHome, "aa", "bb")
	// The second of two updates fails, and both record the commit it is at.
	newHome = t.TempDir()
	fails(newHome, "bb", "update")
	restores(newHome, "aa", "bb")
	// At a newer commit the first one moved there, and keeps working.
	for name, m := range manifests("1.1.0") {
		if err := os.WriteFile(filepath.Join(mono, name, "cg-extension.json"), []byte(m), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := gitx.Run(context.Background(), mono, "commit", "--quiet", "-am", "release"); err != nil {
		t.Fatal(err)
	}
	if msg := fails(cfgHome, "bb", "update"); strings.Contains(msg, `"aa"`) {
		t.Errorf("names aa, which keeps its source: %s", msg)
	}
	if out := mustRunExt(t, cfgHome, ws, "list"); !strings.Contains(out, "1.1.0") || !strings.Contains(out, "1.0.0") || strings.Contains(out, "won't run") {
		t.Errorf("after the first update:\n%s", out)
	}
	restores(cfgHome)

	// aa worked here, and bb already records the commit aa moves to, as in a
	// pulled .cg.json. aa loses its source again, and the error says so.
	mustRunExt(t, t.TempDir(), ws, "update", "bb")
	recordedAt(t, ws, "aa", oldCommit)
	oldHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", oldHome)
	if _, err := extension.FetchTree(context.Background(), gitx.NewRepo(url), oldCommit); err != nil {
		t.Fatal(err)
	}
	msg := fails(oldHome, "bb", "update")
	for _, want := range []string{`extension "aa" was applied`, "commands, launcher, git hooks", "its source was removed again", "run `cg init --force`"} {
		if !strings.Contains(msg, want) {
			t.Errorf("no %q in: %s", want, msg)
		}
	}
	restores(oldHome, "aa", "bb")

	// A source that can't be removed: the error says that, and not that it was.
	removeSource = func(string) error { return errors.New("in use") }
	t.Cleanup(func() { removeSource = os.RemoveAll })
	lastHome := t.TempDir()
	recordedAt(t, ws, "aa", oldCommit)
	t.Setenv("XDG_CONFIG_HOME", lastHome)
	if _, err := extension.FetchTree(context.Background(), gitx.NewRepo(url), oldCommit); err != nil {
		t.Fatal(err)
	}
	const kept = "(in use): remove it before the next cg init --force"
	if msg := fails(lastHome, "bb", "update"); !strings.Contains(msg, kept) || strings.Contains(msg, "was removed again") {
		t.Errorf("a source that stays: %s", msg)
	}
	good := readFile(t, index)
	mustWrite(t, index, strings.Replace(good, "<!-- ext:bb:index:end -->\n", "", 1))
	out, err := runInitForce(t, t.TempDir(), ws)
	wantConflict(t, err, out, kept)
	mustWrite(t, index, good)
	removeSource = os.RemoveAll
	if out := mustRunExt(t, oldHome, ws, "list"); strings.Contains(out, "won't run") || strings.Contains(out, "1.0.0") {
		t.Errorf("after cg init --force:\n%s", out)
	}
}

// recordedAt makes ws's entry for name one of version 1.0.0 at commit.
func recordedAt(t *testing.T, ws, name, commit string) {
	t.Helper()
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	ref := findRef(cfg.Extensions, name)
	if ref == nil {
		t.Fatalf("%s isn't installed", name)
	}
	ref.Commit, ref.Version = commit, "1.0.0"
	if err := cfg.Save(ws); err != nil {
		t.Fatal(err)
	}
}

// S20, on a machine without the source: the refusal names cg init --force only
// when that helps, which is when the skill is installed for Claude Code.
func TestFrameworkSkillHintsAtInit(t *testing.T) {
	requireGit(t)
	const hint = "run `cg init --force` first"
	cfgHome, ws := t.TempDir(), newWorkspace(t)
	setTargets(t, ws, "agents")
	repo := installRepo(t, cfgHome, ws, skillsManifest("demo", "1.0.0", "wrap"))
	releaseExtRepo(t, repo, skillsManifest("demo", "1.1.0", "wrap"))
	setTargets(t, ws, "claude")
	out, err := runExtCfg(t, t.TempDir(), ws, "update")
	wantConflict(t, err, out, `"wrap"`)
	if strings.Contains(err.Error(), "cg init") {
		t.Errorf("hints at cg init, which can't help: %v", err)
	}

	// Installed for Claude Code before the framework had a skill of that name.
	ledger := extension.LedgerPath(ws, "demo")
	text := strings.NewReplacer(`"agents"`, `"claude"`, ".agents/", ".claude/").Replace(readFile(t, ledger))
	if err := os.WriteFile(ledger, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ws, ".claude"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(ws, ".agents", "skills"), filepath.Join(ws, ".claude", "skills")); err != nil {
		t.Fatal(err)
	}
	newHome := t.TempDir()
	out, err = runExtCfg(t, newHome, ws, "update")
	wantConflict(t, err, out, `"wrap"`, hint)
	wantRestored(t, newHome, ws, "demo")
	// cg init also wrote the framework's skill over it, which is for the user to
	// settle: the same hint doesn't come again.
	out, err = runExtCfg(t, newHome, ws, "update")
	wantConflict(t, err, out, "commit or discard your change to .claude/skills/wrap/SKILL.md")
	if strings.Contains(err.Error(), "cg init") {
		t.Errorf("hints at cg init again: %v", err)
	}
}

// The refusal names `cg extension remove` only when the installed one breaks the rule.
func TestReservedNameHintSparesAGoodOne(t *testing.T) {
	requireGit(t)
	repo := makeExtRepo(t, commandsManifest("cg-demo", "1.0.0", "demo"))
	serveAs(t, map[string]string{cgRepoURL: repo, otherRepoURL: repo})
	ws := newWorkspace(t)
	mustRunExt(t, t.TempDir(), ws, "install", cgRepoURL)
	out, err := runExt(t, ws, "install", otherRepoURL, "--switch-source")
	wantConflict(t, err, out, otherRepoURL)
	if strings.Contains(err.Error(), "remove") {
		t.Errorf("offers to remove cg's own: %v", err)
	}
}

// A5: a skill named cg-… for Claude Code.
func TestReservedSkillPrefix(t *testing.T) {
	requireGit(t)
	const rule = "names starting with cg- are for cg's own"
	with := func(version string, skills ...string) string { return skillsManifest("demo", version, skills...) }
	repo := makeExtRepo(t, with("1.0.0", "cg-help"))
	serveAs(t, map[string]string{otherRepoURL: repo, cgRepoURL: repo})
	for _, from := range []string{repo, cgRepoURL} {
		mustRunExt(t, t.TempDir(), newWorkspace(t), "install", from)
	}
	cfgHome, ws := t.TempDir(), newWorkspace(t)
	before := snapshotDir(t, ws)
	out, err := runExtCfg(t, cfgHome, ws, "install", otherRepoURL, "--force")
	wantRefused(t, ws, before, err, out, `"cg-help"`, `"demo"`, rule)

	// For another target it's no concern of Claude Code's.
	agents := newWorkspace(t)
	setTargets(t, agents, "agents")
	mustRunExt(t, t.TempDir(), agents, "install", otherRepoURL)

	// Installed for that target, and Claude Code is a new one: cg init installs
	// it there with a warning, so the refusal without its source says so.
	setTargets(t, agents, "claude")
	releaseExtRepo(t, repo, with("1.0.1", "cg-help"))
	agentsHome := t.TempDir()
	out, err = runExtCfg(t, agentsHome, agents, "update")
	wantConflict(t, err, out, rule, "run `cg init --force` first")
	wantRestored(t, agentsHome, agents, "demo")
	mustRunExt(t, agentsHome, agents, "update")

	// Already shipped from the same source: a warning.
	mustRunExt(t, cfgHome, ws, "install", repo)
	recordedFrom(t, ws, "demo")
	releaseExtRepo(t, repo, with("1.1.0", "cg-help"))
	if out := mustRunExt(t, cfgHome, ws, "update", "demo"); !strings.Contains(out, "warning: ") || !strings.Contains(out, rule) {
		t.Errorf("no warning:\n%s", out)
	}
	// On a machine without its source cg can't tell, and says what to do.
	newHome := t.TempDir()
	releaseExtRepo(t, repo, with("1.1.1", "cg-help"))
	before = snapshotDir(t, ws)
	out, err = runExtCfg(t, newHome, ws, "update", "demo")
	wantRefused(t, ws, before, err, out, rule, "run `cg init --force` first")
	if out, err := runInitForce(t, newHome, ws); err != nil || !strings.Contains(out, rule) {
		t.Errorf("restore: %v\n%s", err, out)
	}
	mustRunExt(t, newHome, ws, "update", "demo")
	mustRunExt(t, cfgHome, ws, "update", "demo")
	// From another source that skill is new.
	third := "https://git.example.net/x/y"
	serveAs(t, map[string]string{otherRepoURL: repo, third: repo})
	before = snapshotDir(t, ws)
	out, err = runExtCfg(t, cfgHome, ws, "install", third, "--switch-source")
	wantRefused(t, ws, before, err, out, rule)
	// A second such skill is new too.
	releaseExtRepo(t, repo, with("1.2.0", "cg-help", "cg-more"))
	out, err = runExtCfg(t, cfgHome, ws, "update", "demo")
	wantRefused(t, ws, before, err, out, `"cg-more"`, rule)
}

// A5: a skill for another target lands in Claude Code's directory through a link.
func TestReservedSkillPrefixThroughALink(t *testing.T) {
	requireGit(t)
	for _, tc := range []struct {
		skill string
		dirs  []string // a link to a folder that isn't there yet comes to life
	}{
		{"cg-help", []string{".claude", ".agents/skills"}},
		{"cg-help", []string{".claude", ".agents"}},
		{"cg-help", []string{".claude"}},
		{"wrap", []string{".claude"}},
	} {
		skill := tc.skill
		serveAs(t, map[string]string{otherRepoURL: makeExtRepo(t, skillsManifest("demo", "1.0.0", skill))})
		ws := newWorkspace(t)
		setTargets(t, ws, "agents")
		for _, d := range tc.dirs {
			if err := os.MkdirAll(filepath.Join(ws, filepath.FromSlash(d)), 0o750); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Symlink(filepath.Join("..", ".agents", "skills"), filepath.Join(ws, ".claude", "skills")); err != nil {
			t.Skipf("no symlinks: %v", err)
		}
		out, err := runExt(t, ws, "install", otherRepoURL)
		wantConflict(t, err, out, `"`+skill+`"`, "for target claude")
	}
}

// B1, B2: a name installed from another source.
func TestInstallFromAnotherSource(t *testing.T) {
	requireGit(t)
	cfgHome := t.TempDir()
	ws, repo := installed(t, cfgHome)
	other := makeExtRepo(t, strings.Replace(testManifest, "0.2.0", "0.3.0", 1))
	note := filepath.Join(ws, "notes", "demo.md")
	if err := os.WriteFile(note, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := snapshotDir(t, ws)
	out, err := runExtCfg(t, cfgHome, ws, "install", other, "--force")
	wantRefused(t, ws, before, err, out, `"demo"`, filepath.Base(repo), filepath.Base(other), "--switch-source")

	mustRunExt(t, cfgHome, ws, "install", other, "--switch-source")
	if e := entryFor(t, ws); e.Version != "0.3.0" || !extension.SameSource(e.Repo, gitx.NewRepo(other)) {
		t.Errorf("not switched: %+v", e)
	}
	if got := readFile(t, note); got != "mine" {
		t.Errorf("the edited note is %q", got)
	}
	// Nothing to switch from: no effect.
	mustRunExt(t, cfgHome, ws, "install", other, "--switch-source")
	mustRunExt(t, cfgHome, newWorkspace(t), "install", other, "--switch-source")
}

// B3: another spelling, or another folder in the repository, is no other source.
func TestInstallFromAnotherSpelling(t *testing.T) {
	requireGit(t)
	mono := makeMonorepo(t, map[string]string{"old": testManifest, "new": testManifest})
	serveAs(t, map[string]string{"https://git.example.com/a/b": mono, "git@git.example.com:a/b": mono})
	cfgHome, ws := t.TempDir(), newWorkspace(t)
	mustRunExt(t, cfgHome, ws, "install", "https://git.example.com/a/b", "--path", "old")
	mustRunExt(t, cfgHome, ws, "install", "git@git.example.com:a/b.git", "--path", "old")
	mustRunExt(t, cfgHome, ws, "install", "https://git.example.com/a/b/", "--path", "new")
	if e := entryFor(t, ws); e.Path != "new" {
		t.Errorf("entry: %+v", e)
	}
}

// An entry without a commit is checked too: its manifest must have its name.
func TestInitRefusesAnotherNameWithoutACommit(t *testing.T) {
	requireGit(t)
	cfgHome := t.TempDir()
	ws, repo := installed(t, cfgHome)
	updateExtRepo(t, repo, strings.Replace(testManifest, `"name": "demo"`, `"name": "renamed"`, 1), "")
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Extensions[0].Commit = ""
	if err := cfg.Save(ws); err != nil {
		t.Fatal(err)
	}
	out, err := runInitForce(t, t.TempDir(), ws)
	wantConflict(t, err, out, `"renamed"`, `"demo"`)
	if l, lerr := extension.LoadLedger(ws, "renamed"); lerr != nil || l != nil {
		t.Errorf("ledger of the other name: %v %v", l, lerr)
	}
}

// D2, D3: the catalogue name and the installed name of one of cg's extensions.
func TestCatalogueNameAndInstalledName(t *testing.T) {
	requireGit(t)
	serveAs(t, map[string]string{cgRepoURL: makeMonorepo(t, map[string]string{"tmux": commandsManifest("cg-tmux", "1.0.0", "tmux")})})
	serveCatalogue(t, `{"name":"tmux","repo":"`+cgRepoURL+`","path":"tmux"}`)
	ws := newWorkspace(t)
	out, err := runExt(t, ws, "install", "cg/cg-tmux")
	wantConflict(t, err, out, "use cg/tmux")
	out, err = runExt(t, ws, "install", "cg/cg-other")
	wantConflict(t, err, out, "not found")
	if strings.Contains(err.Error(), "use cg/other") {
		t.Errorf("names an entry that isn't there: %v", err)
	}
	out = mustRunExt(t, t.TempDir(), ws, "install", "cg/tmux")
	for _, want := range []string{"Installed cg-tmux v1.0.0", "registry cg/tmux ("} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

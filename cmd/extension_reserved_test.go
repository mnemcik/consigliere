package cmd

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
// url (served from the entry's own repo), with its source on this machine.
func recordedFrom(t *testing.T, ws, name, url string) {
	t.Helper()
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	ref := findRef(cfg.Extensions, name)
	if ref == nil {
		t.Fatalf("%s isn't installed", name)
	}
	ref.Repo = gitx.NewRepo(url)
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
	plain := installRepo(t, cfgHome, ws, commandsManifest("plain", "1.0.0", "plain"))
	serveAs(t, map[string]string{otherRepoURL: repo})
	recordedFrom(t, ws, "cg-demo", otherRepoURL)
	updateExtRepo(t, repo, strings.Replace(manifest, "1.0.0", "1.1.0", 1), "")
	updateExtRepo(t, plain, commandsManifest("plain", "1.1.0", "plain"), "")

	if out := mustRunExt(t, cfgHome, ws, "list"); strings.Contains(out, "won't run") {
		t.Errorf("its command doesn't run:\n%s", out)
	}
	if got := ensureGitHooks(context.Background(), ws); len(got) > 0 {
		t.Errorf("its git hook isn't approved: %v", got)
	}
	mustRunExt(t, cfgHome, ws, "pending")
	mustRunExt(t, cfgHome, ws, "update", "plain")
	if out, err := runInitForce(t, cfgHome, ws); err != nil {
		t.Errorf("cg init with its source here: %v\n%s", err, out)
	}

	before := snapshotDir(t, ws)
	parts := []string{"cg-demo", otherRepoURL, "cg extension remove cg-demo"}
	for _, args := range [][]string{{"update", "cg-demo"}, {"update"}, {"install", otherRepoURL}} {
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

	// Already shipped from the same source: a warning.
	mustRunExt(t, cfgHome, ws, "install", repo)
	recordedFrom(t, ws, "demo", otherRepoURL)
	releaseExtRepo(t, repo, with("1.1.0", "cg-help"))
	if out := mustRunExt(t, cfgHome, ws, "update", "demo"); !strings.Contains(out, "warning: ") || !strings.Contains(out, rule) {
		t.Errorf("no warning:\n%s", out)
	}
	if out, err := runInitForce(t, t.TempDir(), ws); err != nil || !strings.Contains(out, rule) {
		t.Errorf("restore: %v\n%s", err, out)
	}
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

// A restore that stops on a manifest it can't use fetches it again next time,
// rather than taking its source for present.
func TestInitRefusesAnInvalidManifestAgain(t *testing.T) {
	requireGit(t)
	cfgHome := t.TempDir()
	ws, repo := installed(t, cfgHome)
	updateExtRepo(t, repo, strings.Replace(testManifest, `"name": "demo"`, `"name": "Not Valid"`, 1), "")
	pinToHead(t, ws, map[string]string{"demo": repo}, "demo")
	home := t.TempDir()
	for range 2 {
		out, err := runInitForce(t, home, ws)
		wantConflict(t, err, out, "invalid cg-extension.json")
	}
}

// The same when the tree was fetched for another entry of that repo, one that
// records no commit.
func TestInitStoppedByALegacyEntryRestoresThePinnedOne(t *testing.T) {
	requireGit(t)
	repo := makeMonorepo(t, map[string]string{
		"bad": strings.Replace(testManifest, `"name": "demo"`, `"name": "Not Valid"`, 1), "demo": testManifest,
	})
	ws := newWorkspace(t)
	mustRunExt(t, t.TempDir(), ws, "install", repo, "--path", "demo")
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	demo := cfg.Extensions[0]
	legacy := demo
	legacy.Name, legacy.Path, legacy.Commit = "bad", "bad", ""
	cfg.Extensions = []workspace.ExtensionRef{legacy, demo}
	if err := cfg.Save(ws); err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	out, err := runInitForce(t, home, ws)
	wantConflict(t, err, out, "invalid cg-extension.json")
	if _, serr := os.Stat(extension.SourceRoot(&demo)); !os.IsNotExist(serr) {
		t.Errorf("the tree of demo is left: %v", serr)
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

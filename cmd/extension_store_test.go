package cmd

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/workspace"
)

const gitHookManifest = `{"manifest":1,"name":"demo","version":"1.0.0","description":"d","contributes":{"git-hooks":[{"hook":"post-commit","script":"hooks/x.sh"}]}}`

// commitFile overwrites rel in repo with body and commits it.
func commitFile(t *testing.T, repo, rel, body string) {
	t.Helper()
	p := filepath.Join(repo, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := gitx.Run(ctx, repo, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := gitx.Run(ctx, repo, "commit", "--quiet", "-m", "change "+rel); err != nil {
		t.Fatal(err)
	}
}

// resolvedPath is p as a direct install records a local repo: absolute, with
// symlinks resolved (macOS temp dirs live under the /var → /private/var link).
func resolvedPath(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func entryFor(t *testing.T, ws string) workspace.ExtensionRef {
	const name = "demo"
	t.Helper()
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	for i := range cfg.Extensions {
		if cfg.Extensions[i].Name == name {
			return cfg.Extensions[i]
		}
	}
	t.Fatalf("extension %q not recorded in %s", name, ws)
	return workspace.ExtensionRef{}
}

// #162 (1): updating an extension in one workspace must not change what
// another workspace on the same machine reads, including the git-hook script
// its approval is checked against.
func TestExtUpdateInOneWorkspaceLeavesAnotherAlone(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	cfgHome := t.TempDir()
	wsA := newGitRepo(t, filepath.Join(t.TempDir(), "a"), ".", `{"type":"consigliere","version":"1.3.0"}`)
	wsB := newGitRepo(t, filepath.Join(t.TempDir(), "b"), ".", `{"type":"consigliere","version":"1.3.0"}`)
	repo := makeExtRepo(t, gitHookManifest)

	for _, ws := range []string{wsA, wsB} {
		if out, err := runExtCfg(t, cfgHome, ws, "install", repo); err != nil {
			t.Fatalf("install in %s: %v\n%s", ws, err, out)
		}
	}
	before := entryFor(t, wsA)
	trustedBefore, err := extension.TrustedGitHookScripts(context.Background(), wsA, []workspace.ExtensionRef{before})
	if err != nil {
		t.Fatal(err)
	}

	commitFile(t, repo, "hooks/x.sh", "#!/bin/sh\necho v2\n")
	if out, err := runExtCfg(t, cfgHome, wsB, "update", "demo"); err != nil {
		t.Fatalf("update in B: %v\n%s", err, out)
	}

	b := entryFor(t, wsB)
	if b.Commit == before.Commit {
		t.Fatalf("B should have moved to the new commit, still at %s", b.Commit)
	}
	if got := readFile(t, filepath.Join(extension.SourceRoot(&b), "hooks", "x.sh")); got != "#!/bin/sh\necho v2\n" {
		t.Errorf("B reads %q, want the new script", got)
	}
	after := entryFor(t, wsA)
	if after.Commit != before.Commit {
		t.Errorf("A's recorded commit changed from %s to %s", before.Commit, after.Commit)
	}
	if got := readFile(t, filepath.Join(extension.SourceRoot(&after), "hooks", "x.sh")); got != "#!/bin/sh\nexit 0\n" {
		t.Errorf("A's source changed under it: %q", got)
	}
	trustedAfter, err := extension.TrustedGitHookScripts(context.Background(), wsA, []workspace.ExtensionRef{after})
	if err != nil {
		t.Fatal(err)
	}
	key := ".cg/git-hooks/post-commit.d/demo-x.sh"
	if trustedBefore[key] == "" || trustedAfter[key] != trustedBefore[key] {
		t.Errorf("A's approved script id changed: before %q, after %q", trustedBefore[key], trustedAfter[key])
	}
}

// #162 (2): a re-install on a new machine applies the recorded commit, not
// whatever the default branch holds by then.
func TestInitReinstallUsesRecordedCommit(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	cfgHome := t.TempDir()
	ws := newWorkspace(t)
	if err := os.WriteFile(filepath.Join(ws, "CLAUDE.md"), []byte("# CLAUDE.md\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := makeExtRepo(t, testManifest)
	if _, err := runExtCfg(t, cfgHome, ws, "install", repo); err != nil {
		t.Fatalf("install: %v", err)
	}
	recorded := entryFor(t, ws).Commit

	commitFile(t, repo, "notes/demo.md", "upstream moved on")
	// A new machine: no store. The workspace's own files, committed with it,
	// are as installed.
	if err := os.RemoveAll(filepath.Join(cfgHome, "consigliere", "extensions")); err != nil {
		t.Fatal(err)
	}

	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Chdir(ws)
	forceInit = true
	t.Cleanup(func() { forceInit = false })
	rootCmd.SetArgs([]string{"init", "--force"})
	rootCmd.SetOut(new(bytes.Buffer))
	rootCmd.SetErr(new(bytes.Buffer))
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("init --force: %v", err)
	}

	if got := entryFor(t, ws).Commit; got != recorded {
		t.Errorf("commit after re-install = %s, want the recorded %s", got, recorded)
	}
	if got := readFile(t, filepath.Join(ws, "notes", "demo.md")); got != "note notes/demo.md" {
		t.Errorf("re-installed note = %q, want the recorded commit's content", got)
	}
}

// #162 (3): extensions with the same name from different repos don't share a
// source directory, so installing one can't replace the other.
func TestSameNameFromDifferentReposDoesNotCollide(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	cfgHome := t.TempDir()
	ws1, ws2 := newWorkspace(t), newWorkspace(t)
	// Same directory name, different repos: only the URL hash tells them apart.
	sameName := func() string {
		dst := filepath.Join(t.TempDir(), "cg-extensions")
		if err := os.Rename(makeExtRepo(t, testManifest), dst); err != nil {
			t.Fatal(err)
		}
		return dst
	}
	repo1, repo2 := sameName(), sameName()
	commitFile(t, repo2, "notes/demo.md", "the other demo")

	if _, err := runExtCfg(t, cfgHome, ws1, "install", repo1); err != nil {
		t.Fatalf("install repo1: %v", err)
	}
	if _, err := runExtCfg(t, cfgHome, ws2, "install", repo2); err != nil {
		t.Fatalf("install repo2: %v", err)
	}
	src1, src2 := sourceFor(t, ws1, "demo"), sourceFor(t, ws2, "demo")
	if src1 == src2 {
		t.Fatalf("both repos map to one source: %s", src1)
	}
	if got := readFile(t, filepath.Join(src1, "notes", "demo.md")); got != "note notes/demo.md" {
		t.Errorf("repo1's source was replaced: %q", got)
	}
}

// An entry recorded before the store (no commit) still reads the legacy clone,
// and its next update records a commit.
func TestLegacyEntryReadsCloneUntilUpdated(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	cfgHome := t.TempDir()
	ws := newWorkspace(t)
	repo := makeExtRepo(t, testManifest)
	if _, err := runExtCfg(t, cfgHome, ws, "install", repo); err != nil {
		t.Fatalf("install: %v", err)
	}
	cfg, _ := workspace.Detect(ws)
	cfg.Extensions[0].Commit = ""
	if err := cfg.Save(ws); err != nil {
		t.Fatal(err)
	}
	legacy := entryFor(t, ws)
	if got, want := extension.SourceRoot(&legacy), legacyCloneDir(cfgHome); got != want {
		t.Errorf("legacy entry reads %s, want the legacy clone %s", got, want)
	}

	if _, err := runExtCfg(t, cfgHome, ws, "update", "demo"); err != nil {
		t.Fatalf("update: %v", err)
	}
	if c := entryFor(t, ws).Commit; !extension.ValidCommit(c) {
		t.Errorf("update recorded no commit: %q", c)
	}
}

// A tampered commit in .cg.json never becomes part of a store path.
func TestTamperedCommitFallsBackToLegacyPath(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, c := range []string{"../../../etc", "abc", "HEAD", "0123456789abcdef0123456789abcdef0123456/"} {
		ref := workspace.ExtensionRef{Name: "demo", Repo: gitx.NewRepo("https://example.com/x.git"), Commit: c}
		if got := extension.SourceRoot(&ref); got != extension.CloneDir("demo") {
			t.Errorf("commit %q: SourceRoot = %s, want the legacy path", c, got)
		}
	}
}

// A relative local repo path is keyed by the repo it names, not by the string:
// ../ext from two directories must not share a mirror.
func TestRelativeLocalRepoPathsDoNotShareAMirror(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	cfgHome := t.TempDir()
	install := func(manifestBody string) string {
		parent := t.TempDir()
		if err := os.Rename(makeExtRepo(t, manifestBody), filepath.Join(parent, "ext")); err != nil {
			t.Fatal(err)
		}
		ws := filepath.Join(parent, "ws")
		if err := os.Mkdir(ws, 0o755); err != nil {
			t.Fatal(err)
		}
		cfg := workspace.Config{Type: workspace.TypeConsigliere, Version: "1.3.0"}
		if err := cfg.Save(ws); err != nil {
			t.Fatal(err)
		}
		if out, err := runExtCfg(t, cfgHome, ws, "install", "../ext"); err != nil {
			t.Fatalf("install ../ext: %v\n%s", err, out)
		}
		return ws
	}
	ws1 := install(testManifest)
	ws2 := install(strings.Replace(testManifest, `"version": "0.2.0"`, `"version": "9.0.0"`, 1))

	if v := entryFor(t, ws2).Version; v != "9.0.0" {
		t.Errorf("second ../ext installed v%s, want its own v9.0.0", v)
	}
	if r1, r2 := entryFor(t, ws1).Repo, entryFor(t, ws2).Repo; r1.Raw() == r2.Raw() || !filepath.IsAbs(r1.Raw()) {
		t.Errorf("recorded repos %q and %q: want two distinct absolute paths", r1, r2)
	}
}

// oldStoreName is the name an older cg gave repo in the store.
func oldStoreName(repo string) string {
	sum := sha256.Sum256([]byte(repo))
	return filepath.Base(repo) + "-" + hex.EncodeToString(sum[:6])
}

// asOldEntry gives the store's mirror of repo and its tree at commit the names
// an older cg would have given those of owner, and returns the tree's path. Both
// are local repos with names that need no cleaning.
func asOldEntry(t *testing.T, cfgHome, repo, owner, commit string) string {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	store := filepath.Join(cfgHome, "consigliere", "extensions")
	tree := filepath.Join(store, "trees", oldStoreName(owner)+"@"+commit)
	for from, to := range map[string]string{
		extension.MirrorDir(gitx.NewRepo(repo)):       filepath.Join(store, "mirrors", oldStoreName(owner)+".git"),
		extension.TreeDir(gitx.NewRepo(repo), commit): tree,
	} {
		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}
	return tree
}

// extRepoForStore creates an extension repo with a command in a folder called
// ext, and returns its path resolved as an install records it.
func extRepoForStore(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(resolvedPath(t, t.TempDir()), "ext")
	if err := os.Rename(makeExtRepo(t, storeCommandManifest), dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

// initForce runs cg init --force in ws.
func initForce(t *testing.T, cfgHome, ws string) error {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Chdir(ws)
	forceInit = true
	t.Cleanup(func() { forceInit = false })
	rootCmd.SetArgs([]string{"init", "--force"})
	rootCmd.SetOut(new(bytes.Buffer))
	rootCmd.SetErr(new(bytes.Buffer))
	return rootCmd.Execute()
}

const storeCommandManifest = `{"manifest":2,"name":"demo","version":"1.0.0","description":"d","contributes":{"commands":[{"command":"demo","binary":"cg-demo"}]}}`

// An entry in the store that has a repo's old name but belongs to another repo
// is used by none of install, cg init and the extension's commands.
func TestOldStoreEntryOfAnotherRepoIsNotUsed(t *testing.T) {
	requireGit(t)
	cfgHome := t.TempDir()
	other, repo := extRepoForStore(t), extRepoForStore(t)
	commitFile(t, other, "bin/cg-demo", "#!/bin/sh\necho other\n")
	commitFile(t, repo, "bin/cg-demo", "#!/bin/sh\necho own\n")

	wsOther, ws := newWorkspace(t), newWorkspace(t)
	if out, err := runExtCfg(t, cfgHome, wsOther, "install", other); err != nil {
		t.Fatalf("install other: %v\n%s", err, out)
	}
	otherCommit := entryFor(t, wsOther).Commit
	oldTree := asOldEntry(t, cfgHome, other, repo, otherCommit)

	if out, err := runExtCfg(t, cfgHome, ws, "install", repo); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	own := func(when string) {
		t.Helper()
		if got := readFile(t, mustDispatch(t, "demo").path); got != "#!/bin/sh\necho own\n" {
			t.Errorf("%s, cg demo runs %q", when, got)
		}
	}
	own("after the install")

	// cg init restores the recorded commit from the repo itself.
	ref := entryFor(t, ws)
	for _, dir := range []string{extension.MirrorDir(ref.Repo), extension.SourceRoot(&ref)} {
		if err := os.RemoveAll(dir); err != nil {
			t.Fatal(err)
		}
	}
	if err := initForce(t, cfgHome, ws); err != nil {
		t.Fatalf("init --force: %v", err)
	}
	own("after cg init")

	// An entry that records the repo with the other one's commit.
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Extensions[0].Commit = otherCommit
	if err := cfg.Save(ws); err != nil {
		t.Fatal(err)
	}
	dispatchErr(t, []string{"demo"}, "can't read its manifest")
	if err := initForce(t, cfgHome, ws); err == nil || !strings.Contains(err.Error(), "is not on any branch or tag") {
		t.Errorf("init --force = %v, want the commit refused", err)
	}
	if got := readFile(t, filepath.Join(oldTree, "bin", "cg-demo")); got != "#!/bin/sh\necho other\n" {
		t.Errorf("the other repo's tree changed: %q", got)
	}
}

// What an older cg put in the store keeps working where it is, without the
// remote.
func TestOldStoreEntriesKeepWorking(t *testing.T) {
	requireGit(t)
	cfgHome := t.TempDir()
	ws := newWorkspace(t)
	repo := extRepoForStore(t)
	if out, err := runExtCfg(t, cfgHome, ws, "install", repo); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	tree := asOldEntry(t, cfgHome, repo, repo, entryFor(t, ws).Commit)
	if err := os.Rename(repo, repo+"-gone"); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(tree, "bin", "cg-demo")
	if got := mustDispatch(t, "demo").path; got != want {
		t.Errorf("cg demo runs %s, want %s", got, want)
	}
	if err := initForce(t, cfgHome, ws); err != nil {
		t.Fatalf("init --force: %v", err)
	}
	if got := mustDispatch(t, "demo").path; got != want {
		t.Errorf("after cg init, cg demo runs %s, want %s", got, want)
	}
}

// A cg init that fails removes the trees it made, never one that was there
// before, also when the run fetches the old tree's commit.
func TestFailedInitKeepsAnOldTree(t *testing.T) {
	requireGit(t)
	cfgHome := t.TempDir()
	ws := newWorkspace(t)
	repo := extRepoForStore(t)
	if out, err := runExtCfg(t, cfgHome, ws, "install", repo); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	asOldEntry(t, cfgHome, repo, repo, entryFor(t, ws).Commit)

	// The workspace records a commit whose old tree is there and which the old
	// mirror doesn't hold yet, and an extension that can't be restored.
	commitFile(t, repo, "bin/cg-demo", "#!/bin/sh\necho v2\n")
	next, err := gitx.Run(context.Background(), repo, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	oldTree := filepath.Join(cfgHome, "consigliere", "extensions", "trees", oldStoreName(repo)+"@"+next)
	if err := os.MkdirAll(oldTree, 0o755); err != nil { //nolint:gosec // test temp dir
		t.Fatal(err)
	}
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Extensions[0].Commit = next
	broken := cfg.Extensions[0]
	broken.Name, broken.Commit = "broken", strings.Repeat("0", 40)
	cfg.Extensions = append(cfg.Extensions, broken)
	if err := cfg.Save(ws); err != nil {
		t.Fatal(err)
	}

	if err := initForce(t, cfgHome, ws); err == nil || !strings.Contains(err.Error(), "is not on any branch or tag") {
		t.Fatalf("init --force = %v, want the second extension refused", err)
	}
	if _, err := os.Stat(oldTree); err != nil {
		t.Errorf("the old tree was removed: %v", err)
	}
	ref := cfg.Extensions[0]
	if got := extension.SourceRoot(&ref); got == oldTree || pathExists(got) {
		t.Errorf("source after the failed run = %s, want a new tree, removed again", got)
	}
}

// Without git cg can't check an old tree, and says so.
func TestOldStoreEntryWithoutGit(t *testing.T) {
	requireGit(t)
	cfgHome := t.TempDir()
	ws := newWorkspace(t)
	repo := extRepoForStore(t)
	if out, err := runExtCfg(t, cfgHome, ws, "install", repo); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	e := entryFor(t, ws)
	path := os.Getenv("PATH")

	// A tree with the new name needs no git, so git isn't to blame here.
	manifest := filepath.Join(extension.SourceRoot(&e), extension.ManifestFile)
	if err := os.Rename(manifest, manifest+".away"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	dispatchErr(t, []string{"demo"}, "can't read its manifest")
	if err := os.Rename(manifest+".away", manifest); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", path)
	asOldEntry(t, cfgHome, repo, repo, e.Commit)
	t.Setenv("PATH", t.TempDir())
	dispatchErr(t, []string{"demo"}, "git isn't on PATH")
}

// An old mirror with damaged objects doesn't keep an extension from being
// restored or updated.
func TestDamagedOldMirror(t *testing.T) {
	requireGit(t)
	for name, restore := range map[string]func(t *testing.T, cfgHome, ws string) error{
		"init --force": initForce,
		"update": func(t *testing.T, cfgHome, ws string) error {
			t.Helper()
			_, err := runExtCfg(t, cfgHome, ws, "update", "demo")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			cfgHome := t.TempDir()
			ws := newWorkspace(t)
			repo := extRepoForStore(t)
			if out, err := runExtCfg(t, cfgHome, ws, "install", repo); err != nil {
				t.Fatalf("install: %v\n%s", err, out)
			}
			e := entryFor(t, ws)
			asOldEntry(t, cfgHome, repo, repo, e.Commit)
			mirror := filepath.Join(cfgHome, "consigliere", "extensions", "mirrors", oldStoreName(repo)+".git")
			// Every object is cut short.
			err := filepath.WalkDir(filepath.Join(mirror, "objects"), func(p string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return err
				}
				if err := os.Chmod(p, 0o644); err != nil { //nolint:gosec // test temp dir; git writes objects read-only
					return err
				}
				return os.Truncate(p, 20)
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := extension.SourceRoot(&e); pathExists(got) {
				t.Fatalf("source = %s, want none before the restore", got)
			}
			if err := restore(t, cfgHome, ws); err != nil {
				t.Fatal(err)
			}
			e = entryFor(t, ws)
			if got := extension.SourceRoot(&e); !pathExists(filepath.Join(got, extension.ManifestFile)) {
				t.Errorf("no source at %s after the restore", got)
			}
		})
	}
}

// Without the remote, an update of an extension with old entries says that the
// fetch failed, and the extension keeps working from them.
func TestOldStoreEntriesWhenTheFetchFails(t *testing.T) {
	requireGit(t)
	cfgHome := t.TempDir()
	ws := newWorkspace(t)
	repo := extRepoForStore(t)
	if out, err := runExtCfg(t, cfgHome, ws, "install", repo); err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	before := entryFor(t, ws)
	tree := asOldEntry(t, cfgHome, repo, repo, before.Commit)
	if err := os.Rename(repo, repo+"-gone"); err != nil {
		t.Fatal(err)
	}
	out, err := runExtCfg(t, cfgHome, ws, "update", "demo")
	if err == nil || !strings.Contains(err.Error(), "fetching ") || !strings.Contains(err.Error(), "git fetch") {
		t.Errorf("update = %v, want an error that names the fetch\n%s", err, out)
	}
	if e := entryFor(t, ws); e.Commit != before.Commit {
		t.Errorf("the recorded commit changed from %s to %s", before.Commit, e.Commit)
	}
	want := filepath.Join(tree, "bin", "cg-demo")
	if got := mustDispatch(t, "demo").path; got != want {
		t.Errorf("cg demo runs %s, want %s", got, want)
	}
	if err := initForce(t, cfgHome, ws); err != nil {
		t.Errorf("init --force: %v", err)
	}
}

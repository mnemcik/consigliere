package extension

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/workspace"
)

func TestRepoKeyIsSafeAndDistinct(t *testing.T) {
	seen := map[string]string{}
	for _, repo := range []string{
		"https://github.com/mnemcik/cg-extensions",
		"https://github.com/mnemcik/cg-extensions.git",
		"git@github.com:acme/cg-extensions.git",
		"ssh://git@github-work/example-org/cg-extensions.git",
		"/tmp/../../etc",
		"C:\\Users\\x\\ext",
		"..",
		"",
	} {
		k := repoKey(repo)
		if strings.ContainsAny(k, `/\:.`) || k == "" {
			t.Errorf("repoKey(%q) = %q: not a safe single path segment", repo, k)
		}
		if prev, ok := seen[k]; ok {
			t.Errorf("repoKey(%q) = repoKey(%q) = %q", repo, prev, k)
		}
		seen[k] = repo
	}
	if got := repoKey("https://github.com/mnemcik/cg-extensions"); !strings.HasPrefix(got, "cg-extensions-") {
		t.Errorf("readable part missing: %q", got)
	}
}

// The key's hash is long enough to belong to one repo, a long readable part is
// cut, and an older cg's key is still the one it wrote.
func TestRepoKeyLengths(t *testing.T) {
	const repo = "https://github.com/mnemcik/cg-extensions"
	if got, want := oldRepoKey(repo), "cg-extensions-d78dc91b89e7"; got != want {
		t.Errorf("oldRepoKey = %q, want %q", got, want)
	}
	if got := repoKey(repo); !strings.HasPrefix(got, "cg-extensions-d78dc91b89e7") || len(got) != len("cg-extensions-")+40 {
		t.Errorf("repoKey = %q, want 40 hex characters after the name", got)
	}
	long := "https://github.com/o/" + strings.Repeat("a", 39) + "-" + strings.Repeat("b", 60)
	if got := repoKey(long); !strings.HasPrefix(got, strings.Repeat("a", 39)+"-") || len(got) != 39+1+40 {
		t.Errorf("repoKey of a long name = %q", got)
	}
	if got := oldRepoKey(long); len(got) != 100+1+12 {
		t.Errorf("oldRepoKey of a long name = %q, want the whole name", got)
	}
}

// asOldEntry gives the store's mirror of repo, and its tree at commit, the names
// an older cg would have given those of owner. It returns the new paths.
func asOldEntry(t *testing.T, repo, owner gitx.Repo, commit string) (mirror, tree string) {
	t.Helper()
	mirror, tree = mirrorPath(oldRepoKey(owner.Raw())), treePath(oldRepoKey(owner.Raw()), commit)
	for from, to := range map[string]string{
		mirrorPath(repoKey(repo.Raw())):       mirror,
		treePath(repoKey(repo.Raw()), commit): tree,
	} {
		if err := os.Rename(from, to); err != nil {
			t.Fatal(err)
		}
	}
	return mirror, tree
}

// stored puts repo's mirror and its tree at the default branch in the store.
func stored(t *testing.T, repo gitx.Repo) (commit string) {
	t.Helper()
	ctx := context.Background()
	mirror, err := EnsureMirror(ctx, repo, true)
	if err != nil {
		t.Fatal(err)
	}
	if commit, err = ResolveCommit(ctx, mirror, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureTree(ctx, repo, mirror, commit); err != nil {
		t.Fatal(err)
	}
	return commit
}

// An older cg's entries stay in use where they are, without the remote.
func TestOldStoreEntriesStayInUse(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx := context.Background()
	dir := newRepo(t)
	repo := gitx.NewRepo(dir)
	commit := stored(t, repo)
	mirror, tree := asOldEntry(t, repo, repo, commit)
	if err := os.Rename(dir, dir+"-gone"); err != nil {
		t.Fatal(err)
	}

	if got, err := EnsureMirror(ctx, repo, false); err != nil || got != mirror {
		t.Errorf("EnsureMirror = %s, %v, want %s", got, err, mirror)
	}
	if got, err := FetchTree(ctx, repo, commit); err != nil || got != tree {
		t.Errorf("FetchTree = %s, %v, want %s", got, err, tree)
	}
	if got, created, err := ExportTree(ctx, repo, mirror, commit); err != nil || got != tree || created {
		t.Errorf("ExportTree = %s, %v, %v, want %s, not created", got, created, err, tree)
	}

	// Without the tree, the old mirror still provides it.
	if err := os.RemoveAll(tree); err != nil {
		t.Fatal(err)
	}
	if got, err := FetchTree(ctx, repo, commit); err != nil || got != treePath(repoKey(repo.Raw()), commit) {
		t.Errorf("FetchTree from the old mirror = %s, %v", got, err)
	}
}

// An entry with a repo's old name that belongs to another repo isn't used for
// it, and stays as it is.
func TestOldStoreEntryOfAnotherRepo(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx := context.Background()
	otherDir, dir := newRepo(t), newRepo(t)
	commitOnBranch(t, dir, "own")
	other, repo := gitx.NewRepo(otherDir), gitx.NewRepo(dir)
	if _, err := gitx.Run(ctx, otherDir, "commit", "--quiet", "--allow-empty", "-m", "only in other"); err != nil {
		t.Fatal(err)
	}
	commit := stored(t, other)
	blob, err := gitx.Run(ctx, otherDir, "rev-parse", "HEAD:f")
	if err != nil {
		t.Fatal(err)
	}
	mirror, tree := asOldEntry(t, other, repo, commit)
	ref := &workspace.ExtensionRef{Name: "demo", Repo: repo, Commit: commit}

	if got := SourceRoot(ref); got == tree || dirExists(got) {
		t.Errorf("SourceRoot = %s, want a tree that doesn't exist yet", got)
	}
	if b, err := BlobContent(ctx, ref, blob); err == nil {
		t.Errorf("BlobContent read %q from another repo's mirror", b)
	}
	if got, err := FetchTree(ctx, repo, commit); err == nil {
		t.Errorf("FetchTree = %s for a commit the repo doesn't have", got)
	}
	got, err := EnsureMirror(ctx, repo, true)
	if err != nil || got != mirrorPath(repoKey(repo.Raw())) {
		t.Fatalf("EnsureMirror = %s, %v, want one of its own", got, err)
	}
	if HasCommit(ctx, got, commit) {
		t.Error("the repo's own mirror holds the other repo's commit")
	}
	if !mirrorOf(mirror, other) || !dirExists(tree) {
		t.Error("the other repo's entry was changed")
	}
}

// A tree with an old name is used only while its mirror is there and holds its
// commit, and the answer doesn't change within a run.
func TestOldTreeWithoutItsCommit(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	ctx := context.Background()
	t.Run("no mirror", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		repo := gitx.NewRepo(newRepo(t))
		commit := stored(t, repo)
		mirror, tree := asOldEntry(t, repo, repo, commit)
		if err := os.RemoveAll(mirror); err != nil {
			t.Fatal(err)
		}
		if got, err := FetchTree(ctx, repo, commit); err != nil || got == tree {
			t.Errorf("FetchTree = %s, %v, want a new tree", got, err)
		}
	})
	t.Run("commit missing until the next fetch", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		dir := newRepo(t)
		repo := gitx.NewRepo(dir)
		first := stored(t, repo)
		mirror, _ := asOldEntry(t, repo, repo, first)
		if _, err := gitx.Run(ctx, dir, "commit", "--quiet", "--allow-empty", "-m", "next"); err != nil {
			t.Fatal(err)
		}
		next, err := gitx.Run(ctx, dir, "rev-parse", "HEAD")
		if err != nil {
			t.Fatal(err)
		}
		old := treePath(oldRepoKey(repo.Raw()), next)
		if err := os.MkdirAll(old, 0o755); err != nil { //nolint:gosec // test temp dir
			t.Fatal(err)
		}
		before := TreeDir(repo, next)
		if before == old {
			t.Fatal("used a tree whose commit its mirror doesn't hold")
		}
		got, err := FetchTree(ctx, repo, next)
		if err != nil || got != before {
			t.Errorf("FetchTree = %s, %v, want %s", got, err, before)
		}
		if HasCommit(ctx, mirror, next) {
			t.Error("the old mirror was fetched into")
		}
		if _, err := gitx.Run(ctx, mirror, "fetch", "--quiet", "origin"); err != nil { // as an older cg does
			t.Fatal(err)
		}
		if err := os.RemoveAll(got); err != nil {
			t.Fatal(err)
		}
		if again := TreeDir(repo, next); again != before {
			t.Errorf("TreeDir changed within the run to %s", again)
		}
	})
}

// The store works for a repo with the longest name GitHub allows, also where
// paths are limited (Windows): fetching twice, exporting, and git reading a file.
func TestStoreWithALongRepoName(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx := context.Background()
	short, err := os.MkdirTemp("", "r") // t.TempDir would make the repo's own paths too long
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(short) })
	dir := filepath.Join(short, strings.Repeat("n", 100))
	if err := os.Rename(newRepo(t), dir); err != nil {
		t.Fatal(err)
	}
	repo := gitx.NewRepo(dir)
	stored(t, repo)
	if _, err := gitx.Run(ctx, dir, "commit", "--quiet", "--allow-empty", "-m", "next"); err != nil {
		t.Fatal(err)
	}
	commit := stored(t, repo) // fetches into the mirror at its final place
	tree := TreeDir(repo, commit)
	if _, err := gitx.Run(ctx, "", "hash-object", "--no-filters", "--", filepath.Join(tree, "f")); err != nil {
		t.Errorf("git can't read a file of the tree: %v", err)
	}
	if got, err := FetchTree(ctx, repo, commit); err != nil || got != tree {
		t.Errorf("FetchTree = %s, %v, want %s", got, err, tree)
	}
}

func TestValidCommit(t *testing.T) {
	for c, want := range map[string]bool{
		strings.Repeat("a", 40):         true,
		strings.Repeat("0", 64):         true,
		strings.Repeat("a", 39):         false,
		strings.Repeat("A", 40):         false,
		strings.Repeat("a", 41):         false,
		"HEAD":                          false,
		"../" + strings.Repeat("a", 37): false,
	} {
		if got := ValidCommit(c); got != want {
			t.Errorf("ValidCommit(%q) = %v, want %v", c, got, want)
		}
	}
}

// A tree is exported once per commit, keeps executable bits, and isn't
// touched again: a second EnsureTree for the same commit returns it as is.
func TestEnsureTreeExportsOnceWithModes(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx := context.Background()
	repo := t.TempDir()
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"config", "user.email", "t@example.com"},
		{"config", "user.name", "test"},
	} {
		if _, err := gitx.Run(ctx, repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(repo, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "bin", "tool"), []byte("#!/bin/sh\n"), 0o755); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, ".cg-index"), []byte("a tracked file with an awkward name"), 0o644); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "-A"}, {"commit", "--quiet", "-m", "x"}} {
		if _, err := gitx.Run(ctx, repo, args...); err != nil {
			t.Fatal(err)
		}
	}

	mirror, err := EnsureMirror(ctx, gitx.NewRepo(repo), true)
	if err != nil {
		t.Fatal(err)
	}
	commit, err := ResolveCommit(ctx, mirror, "")
	if err != nil {
		t.Fatal(err)
	}
	tree, err := EnsureTree(ctx, gitx.NewRepo(repo), mirror, commit)
	if err != nil {
		t.Fatal(err)
	}
	if tree != TreeDir(gitx.NewRepo(repo), commit) {
		t.Errorf("tree at %s, want %s", tree, TreeDir(gitx.NewRepo(repo), commit))
	}
	if b, err := os.ReadFile(filepath.Join(tree, ".cg-index")); err != nil || string(b) != "a tracked file with an awkward name" { //nolint:gosec // test temp dir
		t.Errorf("tracked .cg-index = %q (err %v)", b, err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(tree, "bin", "tool"))
		if err != nil || info.Mode().Perm()&0o111 == 0 {
			t.Errorf("bin/tool lost its executable bit (err %v)", err)
		}
	}
	entries, _ := os.ReadDir(filepath.Dir(tree))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".staging-") {
			t.Errorf("staging left behind: %s", e.Name())
		}
	}

	// A marker proves the second call leaves the existing tree alone.
	marker := filepath.Join(tree, "marker")
	if err := os.WriteFile(marker, nil, 0o644); err != nil { //nolint:gosec // test temp dir
		t.Fatal(err)
	}
	if again, err := EnsureTree(ctx, gitx.NewRepo(repo), mirror, commit); err != nil || again != tree {
		t.Fatalf("second EnsureTree = %s, %v", again, err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Error("second EnsureTree rewrote the existing tree")
	}

	if _, err := ResolveCommit(ctx, mirror, "no-such-ref"); err == nil {
		t.Error("resolving a missing ref should fail")
	}
	if _, err := EnsureTree(ctx, gitx.NewRepo(repo), mirror, "../escape"); err == nil {
		t.Error("an invalid commit must be refused")
	}
}

// newRepo creates a repo with one commit on main and returns its path.
func newRepo(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	repo := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		if _, err := gitx.Run(ctx, repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "--quiet", "--initial-branch=main")
	run("config", "user.email", "t@example.com")
	run("config", "user.name", "test")
	if err := os.WriteFile(filepath.Join(repo, "f"), []byte("main"), 0o644); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	run("add", "-A")
	run("commit", "--quiet", "-m", "main")
	return repo
}

// commitOnBranch commits a change on a new branch and returns its commit,
// leaving main checked out.
func commitOnBranch(t *testing.T, repo, branch string) string {
	t.Helper()
	ctx := context.Background()
	for _, args := range [][]string{{"checkout", "--quiet", "-b", branch}} {
		if _, err := gitx.Run(ctx, repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "f"), []byte(branch), 0o644); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	for _, args := range [][]string{{"commit", "--quiet", "-am", branch}, {"checkout", "--quiet", "main"}} {
		if _, err := gitx.Run(ctx, repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	sha, err := gitx.Run(ctx, repo, "rev-parse", branch)
	if err != nil {
		t.Fatal(err)
	}
	return sha
}

// A commit published only under a non-branch ref (GitHub's refs/pull/*, which
// carry unmerged fork code) is never fetched, so it can't be installed.
func TestStoreIgnoresPullRefs(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx := context.Background()
	repo := newRepo(t)
	fork := commitOnBranch(t, repo, "fork")
	for _, args := range [][]string{{"update-ref", "refs/pull/1/head", fork}, {"branch", "--quiet", "-D", "fork"}} {
		if _, err := gitx.Run(ctx, repo, args...); err != nil {
			t.Fatal(err)
		}
	}

	mirror, err := EnsureMirror(ctx, gitx.NewRepo(repo), true)
	if err != nil {
		t.Fatal(err)
	}
	if HasCommit(ctx, mirror, fork) {
		t.Error("the mirror fetched a commit that is only under refs/pull/")
	}
	if _, err := ResolveCommit(ctx, mirror, fork); err == nil {
		t.Error("--ref <fork commit> resolved")
	}
	if _, err := FetchTree(ctx, gitx.NewRepo(repo), fork); err == nil {
		t.Error("a recorded fork commit was restored")
	}
}

// A commit the mirror still holds after upstream deleted its branch is no
// longer published, so it isn't installed either.
func TestStoreRefusesUnreachableCommit(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx := context.Background()
	repo := newRepo(t)
	gone := commitOnBranch(t, repo, "short-lived")
	mirror, err := EnsureMirror(ctx, gitx.NewRepo(repo), true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gitx.Run(ctx, repo, "branch", "--quiet", "-D", "short-lived"); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureMirror(ctx, gitx.NewRepo(repo), true); err != nil {
		t.Fatal(err)
	}
	if !HasCommit(ctx, mirror, gone) {
		t.Skip("the mirror already dropped the object; nothing to check")
	}
	if _, err := ResolveCommit(ctx, mirror, gone); err == nil {
		t.Error("an unreachable commit resolved")
	}
	if _, err := FetchTree(ctx, gitx.NewRepo(repo), gone); err == nil {
		t.Error("an unreachable recorded commit was restored")
	}
}

// After upstream renames its default branch, "" resolves to the new one.
func TestStoreFollowsDefaultBranchRename(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx := context.Background()
	repo := newRepo(t)
	mirror, err := EnsureMirror(ctx, gitx.NewRepo(repo), true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gitx.Run(ctx, repo, "branch", "--quiet", "-m", "main", "trunk"); err != nil {
		t.Fatal(err)
	}
	if _, err := EnsureMirror(ctx, gitx.NewRepo(repo), true); err != nil {
		t.Fatal(err)
	}
	want, _ := gitx.Run(ctx, repo, "rev-parse", "trunk")
	if got, err := ResolveCommit(ctx, mirror, ""); err != nil || got != want {
		t.Errorf("default branch resolves to %q (err %v), want trunk's %s", got, err, want)
	}
}

// A tree holds the repo's own bytes whatever the user's git config says: with
// core.autocrlf on (Git for Windows' default) a checkout would write CRLF, which
// breaks a shell script and makes the tree differ from machine to machine.
func TestEnsureTreeIgnoresAutocrlf(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx := context.Background()
	repo := newRepo(t)
	script := "#!/bin/sh\necho ok\n"
	if err := os.WriteFile(filepath.Join(repo, "hook.sh"), []byte(script), 0o644); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "-A"}, {"commit", "--quiet", "-m", "script"}} {
		if _, err := gitx.Run(ctx, repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	cfg := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(cfg, []byte("[core]\n\tautocrlf = true\n"), 0o644); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", cfg)

	mirror, err := EnsureMirror(ctx, gitx.NewRepo(repo), true)
	if err != nil {
		t.Fatal(err)
	}
	commit, err := ResolveCommit(ctx, mirror, "")
	if err != nil {
		t.Fatal(err)
	}
	tree, err := EnsureTree(ctx, gitx.NewRepo(repo), mirror, commit)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(tree, "hook.sh"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != script {
		t.Errorf("tree holds %q, want the repo's bytes %q", got, script)
	}
}

// A store directory's readable name never carries a repo's credentials: cg
// prints store paths, and a URL with no path would otherwise be named after
// its userinfo.
func TestRepoKeyHidesCredentials(t *testing.T) {
	for _, repo := range []string{
		"https://user:s3cr3t@git.example",
		"https://user:s3cr3t@git.example/",
		"x::user:s3cr3t@host",
		"https://user:s3cr3t@git.example/r.git",
	} {
		if k := repoKey(repo); strings.Contains(strings.ToLower(k), "s3cr3t") {
			t.Errorf("repoKey(%q) = %q", repo, k)
		}
	}
	if repoKey("https://u:a@h") == repoKey("https://u:b@h") {
		t.Error("repos differing only in credentials share a key")
	}
}

// Values with no credential in their last segment keep the readable part they
// had before credentials were hidden, so an older cg's mirrors and trees are found.
func TestRepoKeyUnchangedWithoutCredentials(t *testing.T) {
	for repo, prefix := range map[string]string{
		"https://github.com/o/r.git":             "r-",
		"git@github.com:o/r.git":                 "r-",
		"codecommit::us-east-1://myrepo":         "myrepo-",
		"persistent-https::https://host/o/r.git": "r-",
		"x::/local/path/r":                       "r-",
		"https://user:tok@host/o/r.git":          "r-",
		"/abs/path/ext":                          "ext-",
	} {
		if k := repoKey(repo); !strings.HasPrefix(k, prefix) {
			t.Errorf("repoKey(%q) = %q, want prefix %q", repo, k, prefix)
		}
	}
}

// The store's git commands work on the repo's own mirror, also when the
// environment names another repository, as it does in a git hook.
func TestStoreIgnoresTheEnvironmentsRepository(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx := context.Background()
	otherDir, dir := newRepo(t), newRepo(t)
	if _, err := gitx.Run(ctx, otherDir, "commit", "--quiet", "--allow-empty", "-m", "only in other"); err != nil {
		t.Fatal(err)
	}
	foreign, err := gitx.Run(ctx, otherDir, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	own, err := gitx.Run(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gitx.Run(ctx, otherDir, "tag", "v9.0.0"); err != nil {
		t.Fatal(err)
	}
	// The state of the environment's repository: its settings, index and refs.
	otherState := func() string {
		t.Helper()
		refs, err := gitx.RunClean(ctx, otherDir, "for-each-ref")
		if err != nil {
			t.Fatal(err)
		}
		state := refs
		for _, f := range []string{"config", "index", "HEAD"} {
			b, err := os.ReadFile(filepath.Join(otherDir, ".git", f)) //nolint:gosec // test temp dir
			if err != nil {
				t.Fatal(err)
			}
			state += "\n" + f + ":\n" + string(b)
		}
		return state
	}
	before := otherState()
	// A namespace of the repo itself, whose main is another commit.
	side := commitOnBranch(t, dir, "side")
	if _, err := gitx.Run(ctx, dir, "update-ref", "refs/namespaces/ns/refs/heads/main", side); err != nil {
		t.Fatal(err)
	}
	objects := t.TempDir()
	t.Setenv("GIT_DIR", filepath.Join(otherDir, ".git"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(otherDir, ".git", "index"))
	t.Setenv("GIT_OBJECT_DIRECTORY", objects)
	t.Setenv("GIT_NAMESPACE", "ns")

	repo := gitx.NewRepo(dir)
	if commit := stored(t, repo); commit != own {
		t.Errorf("stored %s, want the repo's %s", commit, own)
	}
	if got, err := FetchTree(ctx, repo, foreign); err == nil {
		t.Errorf("FetchTree = %s for a commit of the environment's repository", got)
	}
	if got := gitx.LatestTag(ctx, MirrorDir(repo)); got != "" {
		t.Errorf("LatestTag = %q, from the environment's repository", got)
	}
	if after := otherState(); after != before {
		t.Errorf("the environment's repository changed from\n%q\nto\n%q", before, after)
	}
	if left, err := os.ReadDir(objects); err != nil || len(left) > 0 {
		t.Errorf("objects written to the environment's folder: %v (err %v)", left, err)
	}

	// A damaged mirror inside another repository doesn't stand for that one.
	enclosing := filepath.Join(otherDir, "mirror.git")
	if err := os.MkdirAll(enclosing, 0o755); err != nil { //nolint:gosec // test temp dir
		t.Fatal(err)
	}
	if HasCommit(ctx, enclosing, foreign) {
		t.Error("read the repository around a damaged mirror")
	}
	odd := filepath.Join(otherDir, "a"+string(os.PathListSeparator)+"b", "mirror.git")
	if err := os.MkdirAll(odd, 0o755); err != nil { //nolint:gosec // test temp dir
		t.Fatal(err)
	}
	if HasCommit(ctx, odd, foreign) {
		t.Error("read the repository around a damaged mirror whose path holds a list separator")
	}
	link := filepath.Join(t.TempDir(), "link.git")
	if err := os.Symlink(enclosing, link); err != nil {
		t.Skipf("can't create a link: %v", err)
	}
	if HasCommit(ctx, link, foreign) {
		t.Error("read the repository around a damaged mirror that is a link")
	}
}

// Old entries stay in use whatever the current folder's repository and the
// user's git settings are.
func TestOldStoreEntriesInAnyFolder(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	ctx := context.Background()
	for name, setUp := range map[string]func(t *testing.T){
		"a repository git can't read": func(t *testing.T) {
			dir := newRepo(t)
			if err := os.WriteFile(filepath.Join(dir, ".git", "config"), []byte("[broken\n"), 0o644); err != nil { //nolint:gosec // test fixture
				t.Fatal(err)
			}
			t.Chdir(dir)
		},
		"bare repositories only when named": func(t *testing.T) {
			settings := filepath.Join(t.TempDir(), "gitconfig")
			if err := os.WriteFile(settings, []byte("[safe]\n\tbareRepository = explicit\n"), 0o644); err != nil { //nolint:gosec // test fixture
				t.Fatal(err)
			}
			t.Setenv("GIT_CONFIG_GLOBAL", settings)
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			repo := gitx.NewRepo(newRepo(t))
			commit := stored(t, repo)
			blob, err := gitx.Run(ctx, repo.Raw(), "rev-parse", "HEAD:f")
			if err != nil {
				t.Fatal(err)
			}
			mirror, tree := asOldEntry(t, repo, repo, commit)
			setUp(t)
			ref := &workspace.ExtensionRef{Name: "demo", Repo: repo, Commit: commit}
			if got := SourceRoot(ref); got != tree {
				t.Errorf("SourceRoot = %s, want %s", got, tree)
			}
			if got, err := EnsureMirror(ctx, repo, false); err != nil || got != mirror {
				t.Errorf("EnsureMirror = %s, %v, want %s", got, err, mirror)
			}
			if b, err := BlobContent(ctx, ref, blob); err != nil || string(b) != "main" {
				t.Errorf("BlobContent = %q, %v", b, err)
			}
			if got, err := EnsureMirror(ctx, repo, true); err != nil || got != mirrorPath(repoKey(repo.Raw())) {
				t.Errorf("EnsureMirror = %s, %v, want a new one", got, err)
			}
		})
	}
}

// git's check of who owns a repository applies to the store's mirrors.
func TestStoreKeepsGitsOwnerCheck(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx := context.Background()
	repo := gitx.NewRepo(newRepo(t))
	commit := stored(t, repo)
	blob, err := gitx.Run(ctx, repo.Raw(), "rev-parse", "HEAD:f")
	if err != nil {
		t.Fatal(err)
	}
	mirror := MirrorDir(repo)
	ref := &workspace.ExtensionRef{Name: "demo", Repo: repo, Commit: commit}

	// No safe.directory: CI machines may turn the check off for every folder.
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(t.TempDir(), "none"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_TEST_ASSUME_DIFFERENT_OWNER", "1")
	if HasCommit(ctx, mirror, commit) {
		t.Error("used another user's mirror")
	}
	if b, err := BlobContent(ctx, ref, blob); err == nil {
		t.Errorf("BlobContent read %q from another user's mirror", b)
	}
	old, tree := asOldEntry(t, repo, repo, commit)
	if mirrorOf(old, repo) || SourceRoot(ref) == tree {
		t.Error("another user's old mirror counts as the repo's")
	}
}

// A damaged old mirror isn't used, nor the repository around it: cg makes its
// own.
func TestDamagedOldMirrorIsReplaced(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx := context.Background()
	repo := gitx.NewRepo(newRepo(t))
	commit := stored(t, repo)
	mirror, tree := asOldEntry(t, repo, repo, commit)
	if err := os.Remove(filepath.Join(mirror, "HEAD")); err != nil {
		t.Fatal(err)
	}
	// The store lies in a repository with the same remote.
	home := os.Getenv("XDG_CONFIG_HOME")
	for _, args := range [][]string{{"init", "--quiet"}, {"remote", "add", "origin", repo.Raw()}, {"fetch", "--quiet", "origin"}} {
		if _, err := gitx.Run(ctx, home, args...); err != nil {
			t.Fatal(err)
		}
	}
	if mirrorOf(mirror, repo) {
		t.Error("a damaged mirror counts as the repo's")
	}
	if got, err := FetchTree(ctx, repo, commit); err != nil || got == tree {
		t.Errorf("FetchTree = %s, %v, want a new tree", got, err)
	}
	if got := MirrorDir(repo); got != mirrorPath(repoKey(repo.Raw())) || !mirrorOf(got, repo) {
		t.Errorf("MirrorDir = %s, want a new mirror", got)
	}
}

// The store may be reached through a link, and an old mirror gives way to a
// newer one or when it records a second URL.
func TestWhichMirrorIsUsed(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	ctx := context.Background()
	setUp := func(t *testing.T) (repo gitx.Repo, old string) {
		t.Helper()
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		repo = gitx.NewRepo(newRepo(t))
		commit := stored(t, repo)
		old, _ = asOldEntry(t, repo, repo, commit)
		if got := MirrorDir(repo); got != old {
			t.Fatalf("MirrorDir = %s, want the old %s", got, old)
		}
		return repo, old
	}
	t.Run("a newer one", func(t *testing.T) {
		repo, old := setUp(t)
		dir := mirrorPath(repoKey(repo.Raw()))
		if _, err := gitx.Run(ctx, "", "clone", "--quiet", "--bare", old, dir); err != nil {
			t.Fatal(err)
		}
		if got := MirrorDir(repo); got != dir {
			t.Errorf("MirrorDir = %s, want %s", got, dir)
		}
	})
	t.Run("a second URL", func(t *testing.T) {
		repo, old := setUp(t)
		config := filepath.Join(old, "config")
		if _, err := gitx.Run(ctx, "", "config", "--file", config, "remote.origin.url", "https://example.com/other"); err != nil {
			t.Fatal(err)
		}
		if _, err := gitx.Run(ctx, "", "config", "--file", config, "--add", "remote.origin.url", repo.Raw()); err != nil {
			t.Fatal(err)
		}
		if got := MirrorDir(repo); got == old {
			t.Error("used a mirror that records another URL first")
		}
	})
	t.Run("through a link", func(t *testing.T) {
		home := t.TempDir()
		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(home, link); err != nil {
			t.Skipf("can't create a link: %v", err)
		}
		t.Setenv("XDG_CONFIG_HOME", link)
		repo := gitx.NewRepo(newRepo(t))
		commit := stored(t, repo)
		old, tree := asOldEntry(t, repo, repo, commit)
		if got := MirrorDir(repo); got != old {
			t.Errorf("MirrorDir = %s, want %s", got, old)
		}
		if got, err := FetchTree(ctx, repo, commit); err != nil || got != tree {
			t.Errorf("FetchTree = %s, %v, want %s", got, err, tree)
		}
	})
}

// Without a mirror, an old file version is read from the clone an entry had
// before the store.
func TestBlobContentFromALegacyClone(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx := context.Background()
	repo := gitx.NewRepo(newRepo(t))
	blob, err := gitx.Run(ctx, repo.Raw(), "rev-parse", "HEAD:f")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gitx.Run(ctx, "", "clone", "--quiet", repo.Raw(), CloneDir("demo")); err != nil {
		t.Fatal(err)
	}
	b, err := BlobContent(ctx, &workspace.ExtensionRef{Name: "demo", Repo: repo}, blob)
	if err != nil || string(b) != "main" {
		t.Errorf("BlobContent = %q, %v", b, err)
	}
}

// A setting given to a git command that runs cg, as an alias does, reaches cg's
// git commands too. One that allows only named bare repositories changes nothing.
func TestStoreWithBareRepositoriesOnlyWhenNamed(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	repo := gitx.NewRepo(newRepo(t))
	t.Setenv("GIT_CONFIG_PARAMETERS", "'safe.bareRepository=explicit'")
	commit := stored(t, repo)
	if mirror := MirrorDir(repo); !HasCommit(context.Background(), mirror, commit) || !mirrorOf(mirror, repo) {
		t.Error("can't use the store's own mirror")
	}
}

// git looks in a .git folder first, so its owner check would be about that
// repository and not the mirror around it.
func TestMirrorHoldingAnotherRepositoryIsNotUsed(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ctx := context.Background()
	repo := gitx.NewRepo(newRepo(t))
	commit := stored(t, repo)
	mirror := MirrorDir(repo)
	if _, err := gitx.Run(ctx, "", "init", "--quiet", "--bare", filepath.Join(mirror, ".git")); err != nil {
		t.Fatal(err)
	}
	if HasCommit(ctx, mirror, commit) {
		t.Error("used a mirror that git wouldn't find there")
	}
}

// damagePack packs a mirror's objects and overwrites the pack's contents. git
// still takes the mirror for a repository, but can't read or fetch into it.
func damagePack(t *testing.T, mirror string) {
	t.Helper()
	if _, err := gitx.Run(context.Background(), mirror, "repack", "-a", "-d", "-q"); err != nil {
		t.Fatal(err)
	}
	packs, err := filepath.Glob(filepath.Join(mirror, "objects", "pack", "*.pack"))
	if err != nil || len(packs) != 1 {
		t.Fatalf("packs = %v, %v, want one", packs, err)
	}
	b, err := os.ReadFile(packs[0])
	if err != nil {
		t.Fatal(err)
	}
	const header, trailer = 12, 20
	for i := header; i < len(b)-trailer; i++ {
		b[i] ^= 0x55
	}
	if err := os.Chmod(packs[0], 0o644); err != nil { //nolint:gosec // test temp dir; git writes packs read-only
		t.Fatal(err)
	}
	if err := os.WriteFile(packs[0], b, 0o644); err != nil { //nolint:gosec // test temp dir
		t.Fatal(err)
	}
}

// An older cg's mirror is only read. What has to be fetched goes into a new one,
// whatever is wrong with the old one.
func TestOldMirrorIsOnlyRead(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	ctx := context.Background()
	// setUp stores a commit that isn't the tip of its branch any more, as an
	// older cg would.
	setUp := func(t *testing.T) (repo gitx.Repo, commit, old, tree string) {
		t.Helper()
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		dir := newRepo(t)
		repo = gitx.NewRepo(dir)
		commit = stored(t, repo)
		if _, err := gitx.Run(ctx, dir, "commit", "--quiet", "--allow-empty", "-m", "next"); err != nil {
			t.Fatal(err)
		}
		if _, err := EnsureMirror(ctx, repo, true); err != nil {
			t.Fatal(err)
		}
		old, tree = asOldEntry(t, repo, repo, commit)
		return repo, commit, old, tree
	}
	// empty empties the object rev names in mirror.
	empty := func(t *testing.T, mirror, rev string) {
		t.Helper()
		id, err := gitx.Run(ctx, mirror, "rev-parse", rev)
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(mirror, "objects", id[:2], id[2:])
		if err := os.Chmod(p, 0o644); err != nil { //nolint:gosec // test temp dir; git writes objects read-only
			t.Fatal(err)
		}
		if err := os.Truncate(p, 0); err != nil {
			t.Fatal(err)
		}
	}
	restored := func(t *testing.T, repo gitx.Repo, commit, old string) {
		t.Helper()
		want := treePath(repoKey(repo.Raw()), commit)
		if got, err := FetchTree(ctx, repo, commit); err != nil || got != want || !dirExists(want) {
			t.Errorf("FetchTree = %s, %v, want a new tree %s", got, err, want)
		}
		if dir := MirrorDir(repo); dir == old || !HasCommit(ctx, dir, commit) {
			t.Errorf("MirrorDir = %s, want a new mirror with the commit", dir)
		}
		if !dirExists(old) {
			t.Error("the old mirror is gone")
		}
	}
	t.Run("damaged commit", func(t *testing.T) {
		repo, commit, old, _ := setUp(t)
		empty(t, old, commit)
		if !mirrorOf(old, repo) {
			t.Fatal("the damage shows in the check; the test needs one that doesn't")
		}
		restored(t, repo, commit, old)
	})
	t.Run("damaged pack", func(t *testing.T) {
		repo, commit, old, _ := setUp(t)
		damagePack(t, old)
		restored(t, repo, commit, old)
	})
	t.Run("damaged file", func(t *testing.T) {
		repo, commit, old, tree := setUp(t)
		empty(t, old, commit+":f")
		if got := TreeDir(repo, commit); got != tree {
			t.Fatalf("TreeDir = %s, want the old %s", got, tree)
		}
		if err := os.RemoveAll(tree); err != nil {
			t.Fatal(err)
		}
		restored(t, repo, commit, old)
	})
	t.Run("a version upstream dropped", func(t *testing.T) {
		repo, commit, old, tree := setUp(t)
		blob, err := gitx.Run(ctx, repo.Raw(), "rev-parse", commit+":f")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(repo.Raw(), "f"), []byte("new"), 0o644); err != nil { //nolint:gosec // test fixture
			t.Fatal(err)
		}
		for _, args := range [][]string{{"checkout", "--quiet", "--orphan", "new"}, {"commit", "--quiet", "-a", "-m", "new"}, {"branch", "-D", "main"}} {
			if _, err := gitx.Run(ctx, repo.Raw(), args...); err != nil {
				t.Fatal(err)
			}
		}
		dir, err := EnsureMirror(ctx, repo, true)
		if err != nil || dir == old || HasCommit(ctx, dir, commit) {
			t.Fatalf("EnsureMirror = %s, %v, want a new mirror without the commit", dir, err)
		}
		if got := TreeDir(repo, commit); got != tree {
			t.Errorf("TreeDir = %s, want the old %s", got, tree)
		}
		ref := &workspace.ExtensionRef{Name: "demo", Repo: repo, Commit: commit}
		if b, err := BlobContent(ctx, ref, blob); err != nil || string(b) != "main" {
			t.Errorf("BlobContent = %q, %v", b, err)
		}
	})
	t.Run("repository out of reach", func(t *testing.T) {
		repo, commit, old, tree := setUp(t)
		if err := os.Rename(repo.Raw(), repo.Raw()+".away"); err != nil {
			t.Fatal(err)
		}
		if dir, err := EnsureMirror(ctx, repo, true); err == nil {
			t.Errorf("EnsureMirror = %s, want an error", dir)
		}
		if left, err := os.ReadDir(filepath.Dir(old)); err != nil || len(left) != 1 {
			t.Errorf("the mirrors folder holds %v, %v, want only the old mirror", left, err)
		}
		if got := TreeDir(repo, commit); got != tree {
			t.Errorf("TreeDir = %s, want the old %s", got, tree)
		}

		// Both reasons are named when the old mirror can't provide the tree either.
		if err := os.RemoveAll(tree); err != nil {
			t.Fatal(err)
		}
		empty(t, old, commit+":f")
		_, err := FetchTree(ctx, repo, commit)
		if err == nil || !strings.Contains(err.Error(), "git fetch") || !strings.Contains(err.Error(), "checkout-index") {
			t.Errorf("FetchTree = %v, want an error that names the fetch and the export", err)
		}
	})
}

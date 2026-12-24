package gitx

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// initRepo creates a git repo at a temp dir with one commit on branch "main"
// and returns its (symlink-resolved) path. It skips the test if git is missing
// or the platform is one we don't exercise git integration on.
func initRepo(t *testing.T) (ctx context.Context, dir string) {
	t.Helper()
	if !Available() {
		t.Skip("git not available on PATH")
	}
	ctx = context.Background()
	dir = t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	mustRun(t, ctx, dir, "init", "--initial-branch=main")
	mustRun(t, ctx, dir, "config", "user.email", "test@example.com")
	mustRun(t, ctx, dir, "config", "user.name", "Test")
	mustRun(t, ctx, dir, "config", "commit.gpgsign", "false")
	mustRun(t, ctx, dir, "commit", "--allow-empty", "-m", "init")
	return ctx, dir
}

func mustRun(t *testing.T, ctx context.Context, dir string, args ...string) string {
	t.Helper()
	out, err := Run(ctx, dir, args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return out
}

func TestRunError(t *testing.T) {
	if !Available() {
		t.Skip("git not available")
	}
	if _, err := Run(context.Background(), t.TempDir(), "rev-parse", "HEAD"); err == nil {
		t.Error("expected error running git in a non-repo dir")
	}
}

func TestCommonRoot(t *testing.T) {
	ctx, dir := initRepo(t)
	root, err := CommonRoot(ctx, dir)
	if err != nil {
		t.Fatalf("CommonRoot: %v", err)
	}
	if resolved, _ := filepath.EvalSymlinks(root); resolved != dir {
		t.Errorf("CommonRoot = %q, want %q", root, dir)
	}
}

func TestRefExistsAndAncestor(t *testing.T) {
	ctx, dir := initRepo(t)
	if !RefExists(ctx, dir, "refs/heads/main") {
		t.Error("expected refs/heads/main to exist")
	}
	if RefExists(ctx, dir, "refs/heads/nope") {
		t.Error("did not expect refs/heads/nope to exist")
	}
	if !IsAncestor(ctx, dir, "HEAD", "HEAD") {
		t.Error("HEAD should be an ancestor of itself")
	}
}

func TestWorktreePaths(t *testing.T) {
	ctx, dir := initRepo(t)
	paths, err := WorktreePaths(ctx, dir)
	if err != nil {
		t.Fatalf("WorktreePaths: %v", err)
	}
	found := false
	for _, p := range paths {
		if resolved, _ := filepath.EvalSymlinks(p); resolved == dir {
			found = true
		}
	}
	if !found {
		t.Errorf("WorktreePaths %v did not include the main worktree %q", paths, dir)
	}
}

// WorktreeList reads what comes after an ordinary path, which isn't Misread, with
// a bare main worktree too.
func TestWorktreeListFields(t *testing.T) {
	ctx, dir := initRepo(t)
	bare := filepath.Join(t.TempDir(), "bare.git")
	wt := filepath.Join(t.TempDir(), "wt")
	for _, c := range [][]string{
		{dir, "clone", "--quiet", "--bare", dir, bare},
		{bare, "worktree", "add", "--quiet", "--detach", wt},
		{bare, "worktree", "lock", wt},
	} {
		if _, err := Run(ctx, c[0], c[1:]...); err != nil {
			t.Fatal(err)
		}
	}
	list, err := WorktreeList(ctx, bare)
	if err != nil || len(list) != 2 {
		t.Fatalf("got %+v, %v", list, err)
	}
	if b, w := list[0], list[1]; filepath.Base(b.Path) != "bare.git" || b.Head != "" || b.Misread || w.Misread ||
		filepath.Base(w.Path) != "wt" || len(w.Head) < 40 || !w.Detached || !w.Locked ||
		!b.Bare || w.Bare || w.Prunable {
		t.Errorf("got %+v", list)
	}
}

func TestWorktreeAddNew(t *testing.T) {
	ctx, dir := initRepo(t)
	wt := dir + "--feature"
	if err := WorktreeAddNew(ctx, dir, wt, "session/feature", "HEAD"); err != nil {
		t.Fatalf("WorktreeAddNew: %v", err)
	}
	if !RefExists(ctx, dir, "refs/heads/session/feature") {
		t.Error("expected session/feature branch to exist after add")
	}
	// Confirm git sees the new worktree.
	paths, err := WorktreePaths(ctx, dir)
	if err != nil {
		t.Fatalf("WorktreePaths: %v", err)
	}
	if len(paths) < 2 {
		t.Errorf("expected at least 2 worktrees after add, got %v", paths)
	}
}

// RunClean ignores the caller's GIT_DIR and friends: it answers for the
// repository at dir.
func TestRunCleanIgnoresRepoVariables(t *testing.T) {
	ctx, repo := initRepo(t)
	_, other := initRepo(t)
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	got, err := RunClean(ctx, repo, "rev-parse", "--show-toplevel")
	if err != nil {
		t.Fatal(err)
	}
	if g, _ := filepath.EvalSymlinks(OSPath(got)); g != repo {
		t.Errorf("RunClean toplevel = %q, want %q", got, repo)
	}
	// Run, by contrast, follows them.
	if got, err := Run(ctx, repo, "rev-parse", "--show-toplevel"); err == nil {
		if g, _ := filepath.EvalSymlinks(OSPath(got)); g == repo {
			t.Error("Run ignored GIT_WORK_TREE; the test proves nothing")
		}
	}
}

// RunClean removes every variable git lists, not only a fixed few:
// GIT_OBJECT_DIRECTORY is one only git's own list names.
func TestRunCleanUsesGitsList(t *testing.T) {
	ctx, repo := initRepo(t)
	t.Setenv("GIT_OBJECT_DIRECTORY", filepath.Join(t.TempDir(), "no-objects"))
	if _, err := RunClean(ctx, repo, "rev-parse", "--verify", "HEAD^{commit}"); err != nil {
		t.Errorf("RunClean followed GIT_OBJECT_DIRECTORY: %v", err)
	}
	if _, err := Run(ctx, repo, "rev-parse", "--verify", "HEAD^{commit}"); err == nil {
		t.Error("Run ignored GIT_OBJECT_DIRECTORY; the test proves nothing")
	}
}

// ClearRepoEnv removes git's repository variables from the process
// environment, and without any GIT_* variable it starts no git.
func TestClearRepoEnv(t *testing.T) {
	if !Available() {
		t.Skip("git not available on PATH")
	}
	t.Setenv("GIT_DIR", t.TempDir())
	t.Setenv("GIT_WORK_TREE", t.TempDir())
	if err := ClearRepoEnv(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"GIT_DIR", "GIT_WORK_TREE"} {
		if _, set := os.LookupEnv(v); set {
			t.Errorf("%s still set", v)
		}
	}
	t.Setenv("PATH", t.TempDir()) // no git: the fast path mustn't need it
	if err := ClearRepoEnv(context.Background()); err != nil {
		t.Errorf("without GIT_* variables: %v", err)
	}
}

func TestClearPathspecs(t *testing.T) {
	t.Setenv("GIT_GLOB_PATHSPECS", "1")
	if err := ClearPathspecs(); err != nil {
		t.Fatal(err)
	}
	if _, set := os.LookupEnv("GIT_GLOB_PATHSPECS"); set {
		t.Error("still set")
	}
}

// ClearRepoLocation drops what chooses a repository and keeps the settings.
func TestClearRepoLocation(t *testing.T) {
	if !Available() {
		t.Skip("git not available on PATH")
	}
	gone := []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_CONFIG"}
	for _, v := range gone {
		t.Setenv(v, filepath.Join(t.TempDir(), "none"))
	}
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "test.key")
	t.Setenv("GIT_CONFIG_VALUE_0", "here")
	t.Setenv("GIT_CONFIG_PARAMETERS", "'test.other'='there'")
	if err := ClearRepoLocation(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, v := range gone {
		if _, set := os.LookupEnv(v); set {
			t.Errorf("%s still set", v)
		}
	}
	for key, want := range map[string]string{"test.key": "here", "test.other": "there"} {
		if got, err := Run(context.Background(), t.TempDir(), "config", "--get", key); err != nil || got != want {
			t.Errorf("%s = %q, %v", key, got, err)
		}
	}
}

// hasGitVar matches names as the platform does: case-insensitively on
// Windows.
func TestHasGitVar(t *testing.T) {
	if hasGitVar([]string{"PATH=/bin", "HOME=/h"}) {
		t.Error("no GIT_* variable reported as one")
	}
	if !hasGitVar([]string{"GIT_DIR=/x"}) {
		t.Error("GIT_DIR not seen")
	}
	if got, want := hasGitVar([]string{"Git_Dir=/x"}), runtime.GOOS == "windows"; got != want {
		t.Errorf("Git_Dir seen = %v, want %v on %s", got, want, runtime.GOOS)
	}
}

// cleanEnv drops git's pathspec variables: cg's own pathspecs mean what they
// say whatever the caller's environment.
func TestCleanEnvDropsPathspecVars(t *testing.T) {
	if !Available() {
		t.Skip("git not available on PATH")
	}
	for _, v := range pathspecEnv {
		t.Setenv(v, "1")
	}
	env, err := cleanEnv(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, kv := range env {
		for _, v := range pathspecEnv {
			if strings.HasPrefix(kv, v+"=") {
				t.Errorf("%s kept", v)
			}
		}
	}
}

// overdue has ended, but stops no command: what git exits with is its own code,
// as on Windows, where an ended command exits with 1.
type overdue struct{ context.Context }

func (overdue) Err() error { return context.DeadlineExceeded }

func TestAsk(t *testing.T) {
	ctx, dir := initRepo(t)
	missing := []string{"rev-parse", "--verify", "--quiet", "refs/heads/none"}
	if yes, err := Ask(ctx, dir, "rev-parse", "--git-dir"); !yes || err != nil {
		t.Errorf("%v, %v", yes, err)
	}
	if yes, err := Ask(ctx, dir, missing...); yes || err != nil {
		t.Errorf("no: %v, %v", yes, err)
	}
	if _, err := Ask(ctx, dir, "merge-base", "--is-ancestor", "none", "HEAD"); err == nil {
		t.Error("a failure is an answer")
	}
	if _, err := Ask(overdue{ctx}, dir, missing...); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("after the time: %v", err)
	}
}

package worktree

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// setupOutside builds a repository outside any workspace: a bare origin whose
// default branch is master, and a clone of it (origin/HEAD set by the clone).
func setupOutside(t *testing.T) (ctx context.Context, root string) {
	t.Helper()
	if !gitx.Available() {
		t.Skip("git not available on PATH")
	}
	ctx = context.Background()
	base := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(base); err == nil {
		base = resolved
	}
	origin := filepath.Join(base, "origin.git")
	mustGit(t, ctx, "", "init", "--bare", "--initial-branch=master", origin)
	seed := filepath.Join(base, "seed")
	mustGit(t, ctx, "", "init", "--initial-branch=master", seed)
	gitIdentity(t, ctx, seed)
	mustGit(t, ctx, seed, "commit", "--allow-empty", "-m", "init")
	mustGit(t, ctx, seed, "push", "--quiet", origin, "master")
	root = filepath.Join(base, "repo")
	mustGit(t, ctx, "", "clone", "--quiet", origin, root)
	gitIdentity(t, ctx, root)
	return ctx, root
}

// setupNoOrigin is a repository with no remote, on master.
func setupNoOrigin(t *testing.T) (ctx context.Context, root string) {
	t.Helper()
	if !gitx.Available() {
		t.Skip("git not available on PATH")
	}
	ctx = context.Background()
	root = t.TempDir()
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	mustGit(t, ctx, "", "init", "--initial-branch=master", root)
	gitIdentity(t, ctx, root)
	mustGit(t, ctx, root, "commit", "--allow-empty", "-m", "init")
	return ctx, root
}

func gitIdentity(t *testing.T, ctx context.Context, dir string) {
	t.Helper()
	mustGit(t, ctx, dir, "config", "user.email", "test@example.com")
	mustGit(t, ctx, dir, "config", "user.name", "Test")
	mustGit(t, ctx, dir, "config", "commit.gpgsign", "false")
}

func writeCgJSON(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, workspace.ConfigFile), []byte(`{"type":"consigliere"}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

func wantExitMsg(t *testing.T, err error, code int, contains string) {
	t.Helper()
	var coded *cgerr.CodedError
	if !errors.As(err, &coded) || coded.ExitCode() != code {
		t.Fatalf("want exit %d, got %v", code, err)
	}
	if contains != "" && !strings.Contains(err.Error(), contains) {
		t.Fatalf("error %q does not mention %q", err, contains)
	}
}

// W1, W2, W3, Q1: outside or inside, and the default strategy.
func TestResolveRepo(t *testing.T) {
	t.Run("outside with origin: pr", func(t *testing.T) {
		ctx, root := setupOutside(t)
		r, err := ResolveRepo(ctx, root)
		if err != nil {
			t.Fatal(err)
		}
		if !r.Outside || r.Strategy != workspace.StrategyPR || r.Root != root {
			t.Fatalf("got %+v", r)
		}
	})
	t.Run("outside without origin: local", func(t *testing.T) {
		ctx, root := setupNoOrigin(t)
		r, err := ResolveRepo(ctx, root)
		if err != nil {
			t.Fatal(err)
		}
		if !r.Outside || r.Strategy != workspace.StrategyLocal {
			t.Fatalf("got %+v", r)
		}
	})
	t.Run("workspace at the root: inside, today's default", func(t *testing.T) {
		ctx, root := setupOutside(t)
		writeCgJSON(t, root)
		r, err := ResolveRepo(ctx, root)
		if err != nil {
			t.Fatal(err)
		}
		if r.Outside || r.Strategy != workspace.DefaultLandingStrategy {
			t.Fatalf("got %+v", r)
		}
	})
	t.Run("nested workspace below the toplevel counts as inside (Q1)", func(t *testing.T) {
		ctx, root := setupOutside(t)
		nested := filepath.Join(root, "sub", "ws")
		writeCgJSON(t, nested)
		deeper := filepath.Join(nested, "x")
		if err := os.MkdirAll(deeper, 0o755); err != nil {
			t.Fatal(err)
		}
		r, err := ResolveRepo(ctx, deeper)
		if err != nil {
			t.Fatal(err)
		}
		if r.Outside || r.Strategy != workspace.DefaultLandingStrategy {
			t.Fatalf("got %+v", r)
		}
		// From the repository's top level the nested workspace isn't found.
		if r, _ := ResolveRepo(ctx, root); !r.Outside {
			t.Fatalf("from the toplevel: got %+v", r)
		}
	})
	t.Run("a workspace above the repository does not count", func(t *testing.T) {
		ctx, root := setupOutside(t)
		writeCgJSON(t, filepath.Dir(root))
		if r, _ := ResolveRepo(ctx, root); !r.Outside {
			t.Fatalf("got %+v", r)
		}
	})
}

// W1, Q2, Q3: the landing branch outside a workspace.
func TestOutsideLandingBranch(t *testing.T) {
	t.Run("origin/HEAD", func(t *testing.T) {
		ctx, root := setupOutside(t)
		b, err := OutsideLandingBranch(ctx, root)
		if err != nil || b != "master" {
			t.Fatalf("got %q, %v", b, err)
		}
	})
	t.Run("origin/HEAD unset is a usage error naming the fix", func(t *testing.T) {
		ctx, root := setupOutside(t)
		mustGit(t, ctx, root, "remote", "set-head", "origin", "-d")
		_, err := OutsideLandingBranch(ctx, root)
		wantExitMsg(t, err, cgerr.ExitUsage, "remote set-head origin --auto")
		if gitx.RefExists(ctx, root, "refs/remotes/origin/HEAD") {
			t.Error("cg wrote origin/HEAD")
		}
	})
	t.Run("no origin: the main worktree's branch", func(t *testing.T) {
		ctx, root := setupNoOrigin(t)
		b, err := OutsideLandingBranch(ctx, root)
		if err != nil || b != "master" {
			t.Fatalf("got %q, %v", b, err)
		}
	})
	t.Run("no origin, detached main worktree", func(t *testing.T) {
		ctx, root := setupNoOrigin(t)
		mustGit(t, ctx, root, "checkout", "--quiet", "--detach")
		_, err := OutsideLandingBranch(ctx, root)
		wantExitMsg(t, err, cgerr.ExitUsage, "detached")
	})
	// The remote sets origin/HEAD, and the name reaches git's and gh's argv:
	// one that isn't a plain branch name is refused.
	t.Run("origin/HEAD naming an option-like branch", func(t *testing.T) {
		ctx, root := setupOutside(t)
		mustGit(t, ctx, root, "update-ref", "refs/remotes/origin/-x", "HEAD")
		mustGit(t, ctx, root, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/-x")
		_, err := OutsideLandingBranch(ctx, root)
		wantExitMsg(t, err, cgerr.ExitUsage, "not a branch name")
	})
	t.Run("no origin, a tag shares the branch's name", func(t *testing.T) {
		ctx, root := setupNoOrigin(t)
		mustGit(t, ctx, root, "tag", "master")
		b, err := OutsideLandingBranch(ctx, root)
		if err != nil || b != "master" {
			t.Fatalf("got %q, %v", b, err)
		}
	})
	t.Run("no origin, main worktree on an option-like branch", func(t *testing.T) {
		ctx, root := setupNoOrigin(t)
		mustGit(t, ctx, root, "update-ref", "refs/heads/-x", "HEAD")
		mustGit(t, ctx, root, "symbolic-ref", "HEAD", "refs/heads/-x")
		_, err := OutsideLandingBranch(ctx, root)
		wantExitMsg(t, err, cgerr.ExitUsage, "not a branch name")
	})
}

// W8: --branch names.
func TestValidBranchName(t *testing.T) {
	ctx, root := setupOutside(t)
	if err := ValidBranchName(ctx, root, "feat/x", "master"); err != nil {
		t.Errorf("feat/x: %v", err)
	}
	for _, bad := range []string{"", "-x", "a..b", "@{-1}", "has space", "master"} {
		if err := ValidBranchName(ctx, root, bad, "master"); err == nil {
			t.Errorf("%q accepted", bad)
		} else {
			wantExitMsg(t, err, cgerr.ExitUsage, "")
		}
	}
}

func outsideOpts(root string) Options {
	return Options{Root: root, BranchPrefix: "session/", LandingBranch: "master"}
}

// fakeGh puts a gh on PATH that records its arguments and prints a PR URL.
func fakeGh(t *testing.T) (argsFile string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake gh is a shell script")
	}
	bin := t.TempDir()
	argsFile = filepath.Join(bin, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + argsFile + "'\necho https://example.com/pull/1\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil { //nolint:gosec // test script
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return argsFile
}

// W8, Q4: a --branch naming another session's prefixed branch keeps the
// path's slug in list and land, and a reuse with another --branch is refused.
func TestBranchWorktreeSlugAndReuse(t *testing.T) {
	ctx, root := setupOutside(t)
	opt := outsideOpts(root)
	var log bytes.Buffer
	path, err := CreateOn(ctx, "s2", "session/other", opt, &log)
	if err != nil {
		t.Fatalf("create: %v\n%s", err, log.String())
	}
	entries, err := ListOutside(ctx, opt)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Branch == "session/other" && e.Slug != "s2" {
			t.Errorf("slug %q, want the path's s2", e.Slug)
		}
	}
	// land's <sha> slug tolerance takes the path's slug too.
	_, err = Land(ctx, &LandOptions{WorktreeDir: path, BranchPrefix: "session/", LandingBranch: "master",
		Strategy: workspace.StrategyLocal, AnyBranch: true, TargetSHA: "s2"}, &log)
	if err != nil {
		t.Fatalf("land s2: %v\n%s", err, log.String())
	}

	_, err = CreateOn(ctx, "s2", "feat/y", opt, &log)
	wantExitMsg(t, err, cgerr.ExitUsage, "not feat/y")
	if _, err := CreateOn(ctx, "s2", "session/other", opt, &log); err != nil {
		t.Errorf("reuse with the same --branch: %v", err)
	}
	if _, err := CreateOn(ctx, "s2", "", opt, &log); err != nil {
		t.Errorf("reuse without --branch: %v", err)
	}
	mustGit(t, ctx, path, "checkout", "--quiet", "--detach")
	_, err = CreateOn(ctx, "s2", "session/other", opt, &log)
	wantExitMsg(t, err, cgerr.ExitUsage, "detached")
	// A registered worktree whose directory is gone is not called detached.
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if _, err = CreateOn(ctx, "s2", "session/other", opt, &log); err == nil || !strings.Contains(err.Error(), "can't be read") {
		t.Errorf("missing directory: %v", err)
	}
}

// W8, Q4, W2: a --branch worktree is created off the landing branch, lands
// with pr against it, and is removed with the same refusals.
func TestBranchWorktreeLifecycle(t *testing.T) {
	ctx, root := setupOutside(t)
	argsFile := fakeGh(t)
	opt := outsideOpts(root)
	var log bytes.Buffer
	path, err := CreateOn(ctx, "x", "feat/x", opt, &log)
	if err != nil {
		t.Fatalf("create: %v\n%s", err, log.String())
	}
	if path != root+"--x" {
		t.Fatalf("path %q (W6)", path)
	}
	if b, _ := gitx.SymbolicRefShort(ctx, path); b != "feat/x" {
		t.Fatalf("branch %q", b)
	}
	if gitx.RefExists(ctx, root, "refs/heads/session/x") {
		t.Error("session/x created too")
	}

	entries, err := ListOutside(ctx, opt)
	if err != nil {
		t.Fatal(err)
	}
	marked := false
	for _, e := range entries {
		if e.Branch == "feat/x" {
			marked = e.Slug == "x" && e.Ahead == 0
		}
		if e.Branch == "master" && e.IsSession() {
			t.Errorf("main worktree marked as a session worktree: %+v", e)
		}
	}
	if !marked {
		t.Errorf("feat/x worktree not marked as session x: %+v", entries)
	}

	mustGit(t, ctx, path, "commit", "--allow-empty", "-m", "work")
	// Without AnyBranch (inside a workspace) the branch is refused.
	_, err = Land(ctx, &LandOptions{WorktreeDir: path, BranchPrefix: "session/", LandingBranch: "master", Strategy: workspace.StrategyPR}, &log)
	wantExitMsg(t, err, cgerr.ExitUsage, "refusing")
	res, err := Land(ctx, &LandOptions{WorktreeDir: path, BranchPrefix: "session/", LandingBranch: "master", Strategy: workspace.StrategyPR, AnyBranch: true}, &log)
	if err != nil {
		t.Fatalf("land: %v\n%s", err, log.String())
	}
	if res.PRURL != "https://example.com/pull/1" {
		t.Fatalf("result %+v", res)
	}
	args, _ := os.ReadFile(argsFile) //nolint:gosec // test file
	if !strings.Contains(string(args), "pr create --base master --head feat/x") {
		t.Errorf("gh args %q", args)
	}

	// remove: the branch is the one checked out there; unlanded commits refuse.
	rm := outsideOpts(root)
	branch, err := CheckedOutBranch(ctx, root, rm.Path("x"), "master")
	if err != nil || branch != "feat/x" {
		t.Fatalf("CheckedOutBranch %q, %v", branch, err)
	}
	wantExitMsg(t, RemoveOn(ctx, "x", branch, rm, &log), cgerr.ExitDirty, "unlanded")
	// Landed, but a dirty tree still refuses.
	mustGit(t, ctx, root, "push", "--quiet", "origin", "feat/x:master")
	if err := os.WriteFile(filepath.Join(path, "untracked"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	wantExitMsg(t, RemoveOn(ctx, "x", branch, rm, &log), cgerr.ExitDirty, "uncommitted")
	if err := os.Remove(filepath.Join(path, "untracked")); err != nil {
		t.Fatal(err)
	}
	if err := RemoveOn(ctx, "x", branch, rm, &log); err != nil {
		t.Fatalf("remove: %v\n%s", err, log.String())
	}
	if gitx.RefExists(ctx, root, "refs/heads/feat/x") {
		t.Error("feat/x not deleted")
	}
}

// Q4: the landing branch is never landed from, nor removed with a worktree.
func TestOutsideLandingBranchRefusals(t *testing.T) {
	ctx, root := setupOutside(t)
	mustGit(t, ctx, root, "checkout", "--quiet", "-b", "other")
	path := root + "--y"
	mustGit(t, ctx, root, "worktree", "add", "--quiet", path, "master")
	var log bytes.Buffer
	_, err := Land(ctx, &LandOptions{WorktreeDir: path, BranchPrefix: "session/", LandingBranch: "master", Strategy: workspace.StrategyPR, AnyBranch: true}, &log)
	wantExitMsg(t, err, cgerr.ExitUsage, "landing branch")
	_, err = CheckedOutBranch(ctx, root, path, "master")
	wantExitMsg(t, err, cgerr.ExitUsage, "landing branch")
	// The main worktree is not "<repo>--<slug>": its non-session branch is refused.
	_, err = Land(ctx, &LandOptions{WorktreeDir: root, BranchPrefix: "session/", LandingBranch: "master", Strategy: workspace.StrategyPR, AnyBranch: true}, &log)
	wantExitMsg(t, err, cgerr.ExitUsage, "refusing")
}

// W3: no origin lands locally onto the main worktree's branch (master).
func TestOutsideLocalLand(t *testing.T) {
	ctx, root := setupNoOrigin(t)
	opt := outsideOpts(root)
	opt.Local = true
	var log bytes.Buffer
	path, err := Create(ctx, "z", opt, &log)
	if err != nil {
		t.Fatalf("create: %v\n%s", err, log.String())
	}
	mustGit(t, ctx, path, "commit", "--allow-empty", "-m", "work")
	res, err := Land(ctx, &LandOptions{WorktreeDir: path, BranchPrefix: "session/", LandingBranch: "master", Strategy: workspace.StrategyLocal, AnyBranch: true}, &log)
	if err != nil {
		t.Fatalf("land: %v\n%s", err, log.String())
	}
	if head, _ := gitx.RevParse(ctx, root, "master"); head != res.SHA {
		t.Errorf("master at %s, landed %s", head, res.SHA)
	}
}

// A landing branch with the session prefix (origin/HEAD naming
// `session/release`) is never taken for a session branch: land refuses it,
// and list gives it no slug.
func TestOutsidePrefixedLandingBranch(t *testing.T) {
	ctx, root := setupNoOrigin(t)
	mustGit(t, ctx, root, "checkout", "--quiet", "-b", "session/release")
	var log bytes.Buffer
	_, err := Land(ctx, &LandOptions{WorktreeDir: root, BranchPrefix: "session/", LandingBranch: "session/release", Strategy: workspace.StrategyLocal, AnyBranch: true}, &log)
	wantExitMsg(t, err, cgerr.ExitUsage, "landing branch")
	opt := outsideOpts(root)
	opt.LandingBranch = "session/release"
	entries, err := ListOutside(ctx, opt)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Branch == "session/release" && e.Slug != "" {
			t.Errorf("landing branch listed as session %q", e.Slug)
		}
	}
}

// A detached worktree whose derived session branch is the landing branch
// (`<repo>--release`, landing branch `session/release`) is refused, not
// given that branch.
func TestOutsideDetachedLandingBranch(t *testing.T) {
	ctx, root := setupNoOrigin(t)
	path := root + "--release"
	mustGit(t, ctx, root, "worktree", "add", "--quiet", "--detach", path)
	var log bytes.Buffer
	_, err := Land(ctx, &LandOptions{WorktreeDir: path, BranchPrefix: "session/", LandingBranch: "session/release", Strategy: workspace.StrategyLocal, AnyBranch: true}, &log)
	wantExitMsg(t, err, cgerr.ExitUsage, "landing branch")
	if gitx.RefExists(ctx, root, "refs/heads/session/release") {
		t.Error("created the landing branch")
	}
}

// land <slug> from a subdirectory of a --branch worktree still takes the
// path's slug as this worktree's.
func TestOutsideLandSlugFromSubdir(t *testing.T) {
	ctx, root := setupNoOrigin(t)
	path := root + "--topic"
	mustGit(t, ctx, root, "worktree", "add", "--quiet", "-b", "feat/x", path)
	mustGit(t, ctx, path, "commit", "--allow-empty", "-m", "work")
	sub := filepath.Join(path, "src")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	_, err := Land(ctx, &LandOptions{WorktreeDir: sub, BranchPrefix: "session/", LandingBranch: "master", Strategy: workspace.StrategyLocal, AnyBranch: true, TargetSHA: "topic"}, &log)
	if err != nil {
		t.Fatalf("land topic from a subdirectory: %v\n%s", err, log.String())
	}
	if !strings.Contains(log.String(), "is this worktree's slug") {
		t.Errorf("slug not recognised: %s", log.String())
	}
}

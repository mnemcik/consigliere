package cmd

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
)

// outsideRepo is a clone outside any workspace whose origin's default branch
// is master (origin/HEAD set by the clone), and its bare origin.
func outsideRepo(t *testing.T) (repo, origin string) {
	t.Helper()
	requireGit(t)
	ctx := context.Background()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	origin = filepath.Join(base, "origin.git")
	seed := filepath.Join(base, "seed")
	repo = filepath.Join(base, "repo")
	for _, c := range []struct {
		dir  string
		args []string
	}{
		{"", []string{"init", "--quiet", "--bare", "--initial-branch=master", origin}},
		{"", []string{"init", "--quiet", "--initial-branch=master", seed}},
		{seed, []string{"-c", "user.email=t@example.com", "-c", "user.name=test", "commit", "--quiet", "--no-gpg-sign", "--allow-empty", "-m", "init"}},
		{seed, []string{"push", "--quiet", origin, "master"}},
		{"", []string{"clone", "--quiet", origin, repo}},
		{repo, []string{"config", "user.email", "t@example.com"}},
		{repo, []string{"config", "user.name", "test"}},
		{repo, []string{"config", "commit.gpgsign", "false"}},
	} {
		if _, err := gitx.RunClean(ctx, c.dir, c.args...); err != nil {
			t.Fatalf("git %v: %v", c.args, err)
		}
	}
	return repo, origin
}

// cgFakeGh puts a gh on PATH that records its arguments and prints a PR URL.
func cgFakeGh(t *testing.T) (argsFile string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake gh is a shell script")
	}
	bin := t.TempDir()
	argsFile = filepath.Join(bin, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '" + argsFile + "'\necho https://example.com/pull/7\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil { //nolint:gosec // test script
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return argsFile
}

// W1, W2, W6, W7: create, land, list and remove outside a workspace, with
// --repo from an unrelated cwd for create, list and remove.
func TestWorktreeOutsideWorkspace(t *testing.T) {
	repo, _ := outsideRepo(t)
	argsFile := cgFakeGh(t)
	elsewhere := t.TempDir()

	out, err := runCg(t, elsewhere, "worktree", "create", "--repo", repo, "one")
	if err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	path := strings.TrimSpace(lastLine(out))
	if !samePath(path, repo+"--one") {
		t.Fatalf("path %q, want %s--one (W6)", path, repo)
	}
	ctx := context.Background()
	if b, _ := gitx.SymbolicRefShort(ctx, path); b != "session/one" {
		t.Fatalf("branch %q, want session/one (W6)", b)
	}
	if base, _ := gitx.RevParse(ctx, path, "HEAD"); base == "" {
		t.Fatal("no HEAD")
	} else if m, _ := gitx.RevParse(ctx, repo, "origin/master"); m != base {
		t.Errorf("created off %s, want origin/master %s (W1)", base, m)
	}

	out, err = runCg(t, elsewhere, "worktree", "list", "--repo", repo)
	if err != nil || !strings.Contains(out, "one") || !strings.Contains(out, "session/one") {
		t.Fatalf("list: %v\n%s", err, out)
	}

	if _, err := gitx.Run(ctx, path, "commit", "--quiet", "--allow-empty", "-m", "work"); err != nil {
		t.Fatal(err)
	}
	out, err = runCg(t, path, "worktree", "land")
	if err != nil {
		t.Fatalf("land: %v\n%s", err, out)
	}
	if strings.TrimSpace(lastLine(out)) != "https://example.com/pull/7" {
		t.Fatalf("land printed %q, want the PR URL (W2)", out)
	}
	args, _ := os.ReadFile(argsFile) //nolint:gosec // test file
	if !strings.Contains(string(args), "pr create --base=master --head=session/one") {
		t.Errorf("gh args %q", args)
	}

	// The PR isn't merged: remove refuses for unlanded commits.
	if out, err := runCg(t, elsewhere, "worktree", "remove", "--repo", repo, "one"); err == nil || !strings.Contains(out, "unlanded") {
		t.Fatalf("remove of an unlanded worktree: %v\n%s", err, out)
	}
	if out, err := runCg(t, elsewhere, "worktree", "remove", "--repo", repo, "--force", "one"); err != nil {
		t.Fatalf("remove --force: %v\n%s", err, out)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("worktree left at %s", path)
	}
}

// W2: --strategy direct-to-main lands directly; --strategy local is refused.
func TestWorktreeOutsideStrategies(t *testing.T) {
	repo, origin := outsideRepo(t)
	t.Setenv("PATH", t.TempDir()+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := runCg(t, repo, "worktree", "create", "two")
	if err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	path := strings.TrimSpace(lastLine(out))
	ctx := context.Background()
	if _, err := gitx.Run(ctx, path, "commit", "--quiet", "--allow-empty", "-m", "work"); err != nil {
		t.Fatal(err)
	}
	if out, err := runCg(t, path, "worktree", "land", "--strategy", "local"); err == nil {
		t.Fatalf("--strategy local accepted:\n%s", out)
	}
	out, err = runCg(t, path, "worktree", "land", "--strategy", "direct-to-main")
	if err != nil {
		t.Fatalf("land direct: %v\n%s", err, out)
	}
	head, _ := gitx.RevParse(ctx, path, "HEAD")
	if got, _ := gitx.Run(ctx, origin, "rev-parse", "master"); got != head {
		t.Errorf("origin master %s, want %s", got, head)
	}
}

// W4: pr without gh on PATH fails with a usage error naming gh.
func TestWorktreeOutsideLandNeedsGh(t *testing.T) {
	repo, _ := outsideRepo(t)
	out, err := runCg(t, repo, "worktree", "create", "three")
	if err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	path := strings.TrimSpace(lastLine(out))
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Skip(err)
	}
	t.Setenv("PATH", filepath.Dir(gitPath)+string(os.PathListSeparator)+t.TempDir())
	if _, lerr := exec.LookPath("gh"); lerr == nil {
		t.Skip("gh sits next to git on this machine")
	}
	out, err = runCg(t, path, "worktree", "land")
	if err == nil || !strings.Contains(out+err.Error(), "gh") {
		t.Fatalf("land without gh: %v\n%s", err, out)
	}
}

// W1, Q2: an unset origin/HEAD fails every command with the fix named.
func TestWorktreeOutsideNoOriginHead(t *testing.T) {
	repo, _ := outsideRepo(t)
	if _, err := gitx.Run(context.Background(), repo, "remote", "set-head", "origin", "-d"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"create", "x"}, {"list"}, {"remove", "x"}} {
		out, err := runCg(t, repo, append([]string{"worktree"}, args...)...)
		if err == nil || !strings.Contains(out+err.Error(), "remote set-head origin --auto") {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
	}
}

// W8: --branch outside a workspace; refused inside one and for the landing
// branch.
func TestWorktreeCreateBranchFlag(t *testing.T) {
	repo, _ := outsideRepo(t)
	if out, err := runCg(t, repo, "worktree", "create", "--branch", "master", "x"); err == nil {
		t.Fatalf("--branch master accepted:\n%s", out)
	}
	out, err := runCg(t, repo, "worktree", "create", "--branch", "feat/y", "y")
	if err != nil {
		t.Fatalf("create --branch: %v\n%s", err, out)
	}
	if b, _ := gitx.SymbolicRefShort(context.Background(), repo+"--y"); b != "feat/y" {
		t.Fatalf("branch %q", b)
	}
	out, err = runCg(t, repo, "worktree", "list")
	if err != nil || !strings.Contains(out, "y ") || !strings.Contains(out, "feat/y") {
		t.Fatalf("list does not mark the --branch worktree: %v\n%s", err, out)
	}
	if out, err := runCg(t, repo, "worktree", "remove", "y"); err != nil {
		t.Fatalf("remove: %v\n%s", err, out)
	}
	if gitx.RefExists(context.Background(), repo, "refs/heads/feat/y") {
		t.Error("feat/y not deleted")
	}

	ws := gitWorkspace(t)
	if out, err := runCg(t, ws, "worktree", "create", "--branch", "feat/z", "z"); err == nil || !strings.Contains(out+err.Error(), "outside a workspace") {
		t.Fatalf("--branch inside a workspace: %v\n%s", err, out)
	}
}

// W7: --repo outside a git repository is a usage error; the session's badge
// root is the workspace's, not --repo's.
func TestWorktreeRepoFlag(t *testing.T) {
	if out, err := runCg(t, t.TempDir(), "worktree", "list", "--repo", t.TempDir()); err == nil || !strings.Contains(out+err.Error(), "not inside a git repository") {
		t.Fatalf("--repo outside git: %v\n%s", err, out)
	}
	repo, _ := outsideRepo(t)
	ws := gitWorkspace(t)
	if err := session.WriteContext(ws, "s1", session.Claim{Area: "a", Project: "p"}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CG_SESSION_ID", "s1")
	out, err := runCg(t, ws, "worktree", "create", "--repo", repo, "ext")
	if err != nil {
		t.Fatalf("create --repo: %v\n%s", err, out)
	}
	if got := recordedWorktree(t, ws, "s1"); got != "" {
		t.Errorf("an external worktree was recorded as the session's: %q", got)
	}
	if _, err := os.Stat(session.ContextFile(repo, "s1")); !os.IsNotExist(err) {
		t.Errorf("state written under the external repo: %v", err)
	}
}

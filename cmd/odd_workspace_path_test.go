package cmd

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/session"
)

func skipOddNames(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a folder name can't end in a space or have a line break on Windows")
	}
}

// A8: the worktree commands work in a workspace whose folder name ends in a space.
func TestWorktreeCommandsSpaceAtTheEnd(t *testing.T) {
	skipOddNames(t)
	repo := namesWorkspaceAt(t, filepath.Join(t.TempDir(), "ws "))
	mustGit(t, context.Background(), repo, "branch", "-M", "main")
	mustGit(t, context.Background(), repo, "config", "user.name", "t")
	mustGit(t, context.Background(), repo, "config", "user.email", "t@example.com")
	run := func(dir string, args ...string) string {
		t.Helper()
		out, err := runCg(t, dir, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	run(repo, "worktree", "create", "one")
	wt := repo + "--one"
	wantLines(t, run(repo, "worktree", "list"), session.Neutralise(repo)+"\n", session.Neutralise(wt)+"\n")

	writeFile(t, wt, "projects/api/resume.md", "x")
	t.Setenv("CG_SESSION_ID", "s1")
	out, errOut, err := runCgSplit(t, repo, "session", "set-context", "--area", "ops", "--project", "api")
	if err != nil || errOut != "" && strings.Contains(errOut, "couldn't check") || !strings.Contains(out, "api is paused") {
		t.Errorf("set-context: %v\n%s\n%s", err, out, errOut)
	}
	if err := os.RemoveAll(filepath.Join(wt, "projects", "api")); err != nil {
		t.Fatal(err)
	}

	writeFile(t, wt, "note.md", "x")
	commitAll(t, wt)
	run(wt, "worktree", "land")
	if _, err := os.Stat(filepath.Join(repo, "note.md")); err != nil {
		t.Errorf("the main checkout wasn't updated: %v", err)
	}
	run(repo, "worktree", "remove", "one")
	if _, err := os.Stat(wt); err == nil {
		t.Error("the worktree is still there")
	}
}

func TestWorktreeCommandsLineBreak(t *testing.T) {
	skipOddNames(t)
	repo := namesWorkspaceAt(t, filepath.Join(t.TempDir(), "ws\nx"))
	out, err := runCg(t, repo, "worktree", "list")
	if err != nil {
		t.Fatal(err)
	}
	wantLines(t, out, session.Neutralise(repo)+"\n")
	if out, err := runCg(t, repo, "worktree", "create", "one"); err == nil || !strings.Contains(err.Error()+out, "characters cg doesn't print") {
		t.Errorf("create: %v\n%s", err, out)
	}
	wt := filepath.Join(filepath.Dir(repo), "wt")
	mustGit(t, context.Background(), repo, "worktree", "add", "--quiet", "-b", "wt", wt)
	writeFile(t, wt, "projects/api/resume.md", "x")
	out, errOut, err := runCgSplit(t, repo, "active")
	if err != nil || errOut != "" || !strings.HasPrefix(out, "api\t") {
		t.Errorf("active: %v\n%s\n%s", err, out, errOut)
	}
}

// Run from another worktree, a rename reaches a main checkout whose folder name ends
// in a space, with the files there that git doesn't track.
func TestMigrateNamesApplyMainEndsInSpace(t *testing.T) {
	skipOddNames(t)
	repo := namesWorkspaceAt(t, filepath.Join(t.TempDir(), "ws "))
	ctx := context.Background()
	mustGit(t, ctx, repo, "branch", "-M", "main")
	mustGit(t, ctx, repo, "config", "user.name", "t")
	mustGit(t, ctx, repo, "config", "user.email", "t@example.com")
	writeFile(t, repo, "projects/My Project/draft.md", "mine")
	if out, err := runCg(t, repo, "migrate", "names", "--apply"); err == nil {
		t.Errorf("run in that checkout, it doesn't refuse:\n%s", out)
	}
	wt := filepath.Join(filepath.Dir(repo), "wt")
	mustGit(t, ctx, repo, "worktree", "add", "--quiet", "-b", "wt", wt)
	if out, err := runCg(t, wt, "migrate", "names", "--apply"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	wantRenamed(t, repo, "main")
	for _, file := range []string{"README.md", "draft.md"} {
		if _, err := os.Stat(filepath.Join(repo, "projects", "my-project", file)); err != nil {
			t.Error(err)
		}
	}
}

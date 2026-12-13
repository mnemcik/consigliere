package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// set-context outside a workspace names the directory it ran in neutralised.
func TestSetContextOutsideWorkspaceNeutralisesCwd(t *testing.T) {
	skipControlDirs(t)
	clearSessionEnv(t)
	unsetEnv(t, envWorkspace)
	name := "d\x1b[2J\nx"
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := runSession(t, dir, "", "set-context", "--session-id", "s1", "--area", "a", "--project", "p")
	if err == nil {
		t.Fatal("set-context outside a workspace succeeded")
	}
	if msg := err.Error(); !strings.Contains(msg, "not inside a Consigliere workspace: ") ||
		!strings.Contains(msg, "d?[2J?x") || strings.ContainsAny(msg, "\x1b\n") {
		t.Errorf("error = %q", msg)
	}
}

// set-context --worktree refuses a path that isn't one of the repository's
// worktrees, naming it and the repository neutralised.
func TestSetContextWorktreeRefusalNeutralised(t *testing.T) {
	requireGit(t)
	clearSessionEnv(t)
	unsetEnv(t, envWorkspace)
	ws := gitWorkspace(t)
	name := "no\u202ehere" // a variable: gocritic misreads the escape as a separator
	_, err := runCg(t, ws, "session", "set-context", "--session-id", "s1", "--worktree", filepath.Join(ws, name))
	if err == nil {
		t.Fatal("set-context --worktree accepted a path that is no worktree")
	}
	if msg := err.Error(); !strings.Contains(msg, "no?here is not one of the session repository's linked worktrees") || strings.Contains(msg, "\u202e") {
		t.Errorf("error = %q", msg)
	}
}

// cg worktree list prints each worktree's branch and path neutralised.
func TestWorktreeListNeutralises(t *testing.T) {
	requireGit(t)
	clearSessionEnv(t)
	unsetEnv(t, envWorkspace)
	ws := gitWorkspace(t)
	name := "w\u202et"
	wt := filepath.Join(filepath.Dir(ws), name)
	mustGit(t, context.Background(), ws, "worktree", "add", "--quiet", "-b", "b\u202ex", wt)
	out, err := runCg(t, ws, "worktree", "list")
	if err != nil {
		t.Fatalf("list: %v\n%s", err, out)
	}
	if !strings.Contains(out, "b?x") || !strings.Contains(out, "w?t") || strings.Contains(out, "\u202e") {
		t.Errorf("list = %q", out)
	}
}

// A --repo that isn't inside a git repository is named neutralised.
func TestWorktreeRepoErrorNeutralised(t *testing.T) {
	requireGit(t)
	clearSessionEnv(t)
	unsetEnv(t, envWorkspace)
	ws := gitWorkspace(t)
	name := "r\u202ep"
	_, err := runCg(t, ws, "worktree", "list", "--repo", filepath.Join(t.TempDir(), name))
	if err == nil {
		t.Fatal("list --repo outside a repository succeeded")
	}
	// The part cg formats; git's wrapped error after it is neutralised where
	// cg prints errors.
	head, _, _ := strings.Cut(err.Error(), ": git ")
	if !strings.HasSuffix(head, "r?p is not inside a git repository") || strings.Contains(head, "\u202e") {
		t.Errorf("error = %q", err.Error())
	}
}

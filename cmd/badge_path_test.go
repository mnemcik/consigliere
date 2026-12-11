package cmd

import (
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/session"
)

// skipControlDirs skips on Windows, which can't create a directory name with
// a control character.
func skipControlDirs(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Windows can't create a directory name with a control character")
	}
}

// set-context's "Session badge set" line prints the badge file path, which
// holds the workspace root, neutralised: a newline in the directory name
// can't split the line.
func TestSetContextNeutralisesBadgePath(t *testing.T) {
	skipControlDirs(t)
	clearSessionEnv(t)
	name := "ws\nx\x1b[2J"
	repo := newGitRepo(t, filepath.Join(t.TempDir(), name), ".", `{"type":"consigliere"}`)
	out, err := runSession(t, repo, "", "set-context", "--session-id", "s1", "--area", "a", "--project", "p")
	if err != nil {
		t.Fatalf("set-context: %v\n%s", err, out)
	}
	want := "Session badge set: [a/p] (" + session.Neutralise(session.ContextFile(repo, "s1")) + ")\n"
	if !strings.Contains(out, want) || !strings.Contains(want, "ws?x?[2J") || strings.Contains(out, "\x1b") {
		t.Errorf("confirmation = %q, want it to hold %q", out, want)
	}
}

// set-context --worktree's "Session worktree set" line prints the worktree
// path and the badge file path neutralised.
func TestSetContextNeutralisesWorktreePaths(t *testing.T) {
	skipControlDirs(t)
	requireGit(t)
	clearSessionEnv(t)
	wsName, wtName := "ws\x1b[2J", "wt\x07y"
	ws := newGitRepo(t, filepath.Join(t.TempDir(), wsName), ".", `{"type":"consigliere"}`)
	wt := filepath.Join(t.TempDir(), wtName)
	mustGit(t, context.Background(), ws, "worktree", "add", "--quiet", "-b", "own", wt)
	out, err := runCg(t, ws, "session", "set-context", "--session-id", "s1", "--area", "a", "--project", "p", "--worktree", wt)
	if err != nil {
		t.Fatalf("set-context --worktree: %v\n%s", err, out)
	}
	if strings.ContainsAny(out, "\x1b\x07") {
		t.Errorf("output holds a control character: %q", out)
	}
	var line string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasPrefix(l, "Session worktree set: ") {
			line = l
		}
	}
	if !strings.Contains(line, "wt?y (") || !strings.Contains(line, "ws?[2J") {
		t.Errorf("worktree line = %q\n%s", line, out)
	}
	if got := recordedWorktree(t, ws, "s1"); !samePath(got, wt) {
		t.Errorf("recorded %q, want the real path %q", got, wt)
	}
}

// cg worktree create's warning about another live session prints the
// repository path neutralised. The repository is another workspace whose
// worktree root is a printable path, so create isn't refused first.
func TestWorktreeWarningNeutralisesRepoPath(t *testing.T) {
	skipControlDirs(t)
	requireGit(t)
	clearSessionEnv(t)
	unsetEnv(t, envWorkspace)
	ws := gitWorkspace(t)
	prefix, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg, _ := json.Marshal(map[string]any{"type": "consigliere", "worktree": map[string]any{"root": filepath.Join(prefix, "e")}})
	extName := "e\x1b[2Jx"
	ext := newGitRepo(t, filepath.Join(t.TempDir(), extName), ".", string(cfg))
	mustGit(t, context.Background(), ext, "branch", "-M", "main") // the landing branch, whatever git's default
	t.Setenv(envWorkspace, ws)
	t.Setenv("CG_SESSION_ID", "s1")
	if err := session.WriteContext(ws, "s1", session.Claim{Area: "a", Project: "p"}); err != nil {
		t.Fatal(err)
	}
	if err := session.WriteContext(ws, "other", session.Claim{Area: "a", Project: "p2"}); err != nil {
		t.Fatal(err)
	}
	if err := session.AddRepoWorktree(ws, "other", session.RepoWorktree{Repo: ext, Path: "/elsewhere/a", Branch: "b"}); err != nil {
		t.Fatal(err)
	}
	_, stderr, err := runCgSplit(t, ext, "worktree", "create", "x")
	if err != nil {
		t.Fatalf("create: %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "live session other (project p2) also has a worktree of ") ||
		!strings.Contains(stderr, "e?[2Jx: ") || strings.Contains(stderr, "\x1b") {
		t.Errorf("warning = %q", stderr)
	}
}

// The note about remotes that a local landing never pushes to prints the
// remote names neutralised (git accepts invisible characters in them).
func TestWorktreeRemoteNoteNeutralisesNames(t *testing.T) {
	requireGit(t)
	clearSessionEnv(t)
	unsetEnv(t, envWorkspace)
	ws := gitWorkspace(t)
	mustGit(t, context.Background(), ws, "remote", "add", "up\u202estream", "https://example.invalid/r.git")
	_, stderr, err := runCgSplit(t, ws, "worktree", "create", "x")
	if err != nil {
		t.Fatalf("create: %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "other remotes (up?stream) are not pushed to") || strings.Contains(stderr, "\u202e") {
		t.Errorf("note = %q", stderr)
	}
}

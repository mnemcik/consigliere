package cmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
)

// runHook runs `cg <args…>` in dir with payload as the hook's stdin JSON.
func runHook(t *testing.T, dir string, payload map[string]any, args ...string) string {
	t.Helper()
	b, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	rootCmd.SetIn(strings.NewReader(string(b)))
	t.Cleanup(func() { rootCmd.SetIn(nil) })
	out, err := runCg(t, dir, args...)
	if err != nil {
		t.Fatalf("cg %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(out)
}

func bashPayload(id, cwd, command string) map[string]any {
	p := map[string]any{"tool_name": "Bash", "cwd": cwd, "tool_input": map[string]any{"command": command}}
	if id != "" {
		p["session_id"] = id
	}
	return p
}

func pushGate(t *testing.T, id, cwd, command string) string {
	t.Helper()
	return runHook(t, cwd, bashPayload(id, cwd, command), "push-policy", "gate")
}

func decision(out string) string {
	for _, d := range []string{"allow", "deny"} {
		if strings.Contains(out, `"permissionDecision":"`+d+`"`) {
			return d
		}
	}
	return out
}

// policyWorkspace is a committed workspace whose area file declares the given
// table rows.
func policyWorkspace(t *testing.T, rows string) string {
	t.Helper()
	ws := newWorkspace(t)
	if err := os.MkdirAll(filepath.Join(ws, "areas"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "areas", "x.md"), []byte(rows), 0o644); err != nil {
		t.Fatal(err)
	}
	gitCommitAll(t, ws)
	r, err := filepath.EvalSymlinks(ws)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// externalClone is a primary clone outside any workspace with an origin URL
// naming slug (never contacted), on main.
func externalClone(t *testing.T, slug string) string {
	t.Helper()
	requireGit(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir = filepath.Join(dir, "ext")
	ctx := context.Background()
	for _, args := range [][]string{
		{"init", "--quiet", "--initial-branch=main", dir},
		{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "--quiet", "--no-gpg-sign", "--allow-empty", "-m", "init"},
		{"-C", dir, "remote", "add", "origin", "git@github.com:" + slug + ".git"},
		{"-C", dir, "branch", "feature"},
		{"-C", dir, "update-ref", "refs/remotes/origin/main", "refs/heads/main"},
		{"-C", dir, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main"},
	} {
		if _, err := gitx.RunClean(ctx, "", args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	return dir
}

// L5, Q15, Q16: the push gate reads the session's workspace, never the hook
// cwd's: CG_WORKSPACE, else $CLAUDE_PROJECT_DIR.
func TestPushGateSessionWorkspace(t *testing.T) {
	ws := policyWorkspace(t, "| org/pr-repo | pr |\n")
	direct := policyWorkspace(t, "| org/pr-repo | direct |\n")
	ext := externalClone(t, "org/pr-repo")

	// Today's behaviour without a session workspace: silence outside one.
	if out := pushGate(t, "", ext, "git push origin HEAD:main"); out != "" {
		t.Fatalf("no workspace: %s", out)
	}
	t.Setenv("CLAUDE_PROJECT_DIR", ws)
	for cmd, want := range map[string]string{
		"git push origin HEAD:main":                                     "deny",
		"git push origin feature":                                       "allow",
		"cg worktree land --strategy direct-to-main":                    "deny",
		"cg worktree land":                                              "",
		"cd " + filepath.ToSlash(ext) + " && git push origin HEAD:main": "deny",
	} {
		if got := decision(pushGate(t, "", ext, cmd)); got != want {
			t.Errorf("%q with CLAUDE_PROJECT_DIR: got %q, want %q", cmd, got, want)
		}
	}
	// A cwd inside another workspace: the session's tables still win (Q15).
	if got := decision(pushGate(t, "", direct, "cd "+filepath.ToSlash(ext)+" && git push origin HEAD:main")); got != "deny" {
		t.Errorf("cwd in another workspace: got %q, want deny", got)
	}
	// CG_WORKSPACE takes precedence over CLAUDE_PROJECT_DIR.
	t.Setenv(envWorkspace, direct)
	if got := decision(pushGate(t, "", ext, "git push origin HEAD:main")); got != "allow" {
		t.Errorf("CG_WORKSPACE: got %q, want allow", got)
	}
	// A CG_WORKSPACE whose .cg.json is broken stays the workspace (#568): this
	// one declares nothing.
	broken := t.TempDir()
	if err := os.WriteFile(filepath.Join(broken, ".cg.json"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(envWorkspace, broken)
	if got, _ := hookMessage(t, pushGate(t, "", ext, "git push origin HEAD:main")); got != "" {
		t.Errorf("broken CG_WORKSPACE: got %q, want no answer from CLAUDE_PROJECT_DIR's tables", got)
	}
	// Without CLAUDE_PROJECT_DIR, the cwd's workspace (one a clone could
	// plant) doesn't stand in for it: its allow is not given.
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	if got := decision(pushGate(t, "", direct, "cd "+filepath.ToSlash(ext)+" && git push origin HEAD:main")); got == "allow" {
		t.Errorf("broken CG_WORKSPACE, cwd in another workspace: got the cwd workspace's allow")
	}
}

// G1: in a primary clone the repo-gate's deny comes first and alone, even
// where the push gate would allow; the retry gets the push decision.
func TestPushGateRunsRepoGateFirst(t *testing.T) {
	ws := policyWorkspace(t, "| org/direct-repo | direct |\n| org/pr-repo | pr |\n")
	t.Setenv("CLAUDE_PROJECT_DIR", ws)
	const cmd = "git add -A && git commit -m x && git push"

	ext := externalClone(t, "org/direct-repo")
	out := pushGate(t, "s1", ext, cmd)
	if decision(out) != "deny" || !strings.Contains(out, "cg worktree create --repo") {
		t.Fatalf("direct repo, first call: %s", out)
	}
	if got := decision(pushGate(t, "s1", ext, cmd)); got != "allow" {
		t.Errorf("direct repo, retry: got %q, want the push gate's allow", got)
	}
	if _, err := os.Stat(session.RepoGateFile(ws, "s1")); err != nil {
		t.Errorf("state not under the workspace's badge root: %v", err)
	}

	pr := externalClone(t, "org/pr-repo")
	if _, err := gitx.Run(context.Background(), pr, "checkout", "--quiet", "feature"); err != nil {
		t.Fatal(err)
	}
	if out := pushGate(t, "s1", pr, cmd); decision(out) != "deny" || !strings.Contains(out, "primary clone") {
		t.Fatalf("pr repo feature branch, first call: %s", out)
	}
	if got := decision(pushGate(t, "s1", pr, cmd)); got != "allow" {
		t.Errorf("pr repo feature branch, retry: got %q, want allow", got)
	}
}

// G7 inside the push gate: an unwritable state directory means no repo-gate
// output, and the push decision still runs.
func TestPushGateRepoGateFailsOpen(t *testing.T) {
	ws := policyWorkspace(t, "| org/pr-repo | pr |\n")
	t.Setenv("CLAUDE_PROJECT_DIR", ws)
	if err := os.MkdirAll(filepath.Dir(session.ContextDir(ws)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(session.ContextDir(ws), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	ext := externalClone(t, "org/pr-repo")
	out := pushGate(t, "s1", ext, "git add x && git push origin HEAD:main")
	if decision(out) != "deny" || strings.Contains(out, "primary clone") {
		t.Fatalf("want the push deny only, got %s", out)
	}
}

// G1, G5, G8, Q15: `cg session repo-gate` for Write, Edit and NotebookEdit.
func TestSessionRepoGateCommand(t *testing.T) {
	ws := policyWorkspace(t, "")
	ext := externalClone(t, "org/x")
	other := policyWorkspace(t, "")
	linked := ws + "--a"
	if _, err := gitx.Run(context.Background(), ws, "worktree", "add", "--quiet", "-b", "session/a", linked); err != nil {
		t.Fatal(err)
	}
	payload := func(id, cwd, tool, path string) map[string]any {
		key := "file_path"
		if tool == "NotebookEdit" {
			key = "notebook_path"
		}
		return map[string]any{"session_id": id, "cwd": cwd, "tool_name": tool, "tool_input": map[string]any{key: path}}
	}
	gate := func(dir string, p map[string]any) string {
		return runHook(t, dir, p, "session", "repo-gate")
	}

	// No session workspace at all: no output.
	if out := gate(ext, payload("s1", ext, "Write", filepath.Join(ext, "f"))); out != "" {
		t.Fatalf("no workspace: %s", out)
	}
	// The session runs in a worktree of the workspace: state under the badge root.
	t.Setenv("CLAUDE_PROJECT_DIR", linked)
	if out := gate(linked, payload("s1", linked, "Write", filepath.Join(ext, "f"))); decision(out) != "deny" {
		t.Fatalf("first write: %s", out)
	}
	if _, err := os.Stat(session.RepoGateFile(ws, "s1")); err != nil {
		t.Errorf("state not under the badge root %s: %v", ws, err)
	}
	if out := gate(linked, payload("s1", linked, "Edit", filepath.Join(ext, "f"))); out != "" {
		t.Errorf("retry: %s", out)
	}
	// G8, Q15: the hook cwd inside another workspace keeps the session's own.
	if out := gate(other, payload("s1", other, "NotebookEdit", filepath.Join(other, "n.ipynb"))); decision(out) != "deny" {
		t.Errorf("another workspace with CLAUDE_PROJECT_DIR: %s", out)
	}
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	t.Setenv(envWorkspace, ws)
	if out := gate(other, payload("s2", other, "Write", filepath.Join(other, "a.md"))); decision(out) != "deny" {
		t.Errorf("another workspace with CG_WORKSPACE: %s", out)
	}
	// The workspace's own checkouts: no output.
	for _, p := range []string{filepath.Join(ws, "a.md"), filepath.Join(linked, "a.md")} {
		if out := gate(ws, payload("s3", ws, "Write", p)); out != "" {
			t.Errorf("%s: %s", p, out)
		}
	}
	// Malformed input: no output, no error.
	rootCmd.SetIn(strings.NewReader("{not json"))
	t.Cleanup(func() { rootCmd.SetIn(nil) })
	if out, err := runCg(t, ws, "session", "repo-gate"); err != nil || strings.TrimSpace(out) != "" {
		t.Errorf("malformed: %v %q", err, out)
	}
}

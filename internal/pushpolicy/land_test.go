package pushpolicy

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitx"
)

// gitRepo makes a repository at dir whose origin URL names slug (no network:
// the gate only reads the URL).
func gitRepo(t *testing.T, dir, slug string) string {
	t.Helper()
	if !gitx.Available() {
		t.Skip("git not available")
	}
	ctx := context.Background()
	for _, args := range [][]string{
		{"init", "--quiet", "--initial-branch=main", dir},
		{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "--quiet", "--allow-empty", "-m", "init"},
		{"-C", dir, "remote", "add", "origin", "git@github.com:" + slug + ".git"},
	} {
		if _, err := gitx.Run(ctx, "", args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	return dir
}

func landAreas(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeArea(t, dir, "a.md", "| org/pr-repo | pr |\n| org/direct-repo | direct |\n")
	return dir
}

func gate(t *testing.T, areas, cwd, command string) string {
	t.Helper()
	out, emit := Gate(context.Background(), areas, GateInput{ToolName: "Bash", Command: command, SessionCWD: cwd})
	if !emit {
		return ""
	}
	return out
}

func wantDecision(t *testing.T, got, want, command string) {
	t.Helper()
	switch {
	case want == "" && got != "":
		t.Errorf("%q: want no output, got %s", command, got)
	case want != "" && !strings.Contains(got, `"permissionDecision":"`+want+`"`):
		t.Errorf("%q: want %s, got %q", command, want, got)
	}
}

// L1–L4, L6: `cg worktree land` against repos declared pr, direct and not at
// all, with the strategy from the flag (both spellings), the target repo's
// .cg.json, or the default.
func TestGateWorktreeLand(t *testing.T) {
	areas := landAreas(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outside := gitRepo(t, filepath.Join(base, "ext"), "org/pr-repo")
	direct := gitRepo(t, filepath.Join(base, "dir"), "org/direct-repo")
	undeclared := gitRepo(t, filepath.Join(base, "und"), "org/other")
	configured := gitRepo(t, filepath.Join(base, "cfg"), "org/pr-repo")
	if err := os.WriteFile(filepath.Join(configured, ".cg.json"),
		[]byte(`{"type":"consigliere","worktree":{"landingStrategy":"direct-to-main"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	inside := gitRepo(t, filepath.Join(base, "ws"), "org/pr-repo")
	if err := os.WriteFile(filepath.Join(inside, ".cg.json"), []byte(`{"type":"consigliere"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(base, "ext--s")
	if _, err := gitx.Run(context.Background(), outside, "worktree", "add", "--quiet", "-b", "session/s", linked); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		cwd, command, want string
	}{
		// Outside a workspace the default is pr (W2): no output (L3).
		{outside, "cg worktree land", ""},
		{outside, "cg worktree land --strategy pr", ""},
		{outside, "cg worktree land --strategy direct-to-main", "deny"},
		{outside, "cg worktree land --strategy=direct-to-main", "deny"},
		{outside, "cg --no-auto-update worktree land --strategy direct-to-main", "deny"},
		{base, "cd " + outside + " && cg worktree land --strategy direct-to-main", "deny"},
		{base, "cd ext && cg worktree land --strategy direct-to-main", "deny"}, // relative to the hook's cwd
		{linked, "cg worktree land --strategy direct-to-main", "deny"},         // by origin, from <repo>--<slug>
		{linked, "cg worktree land", ""},
		// The target repo's .cg.json, and the default inside a workspace.
		{configured, "cg worktree land", "deny"},
		{configured, "cg worktree land --strategy pr", ""},
		{inside, "cg worktree land", "deny"},
		// direct and undeclared repos: no output.
		{direct, "cg worktree land --strategy direct-to-main", ""},
		{undeclared, "cg worktree land --strategy direct-to-main", ""},
		// A land deny wins over a push allow in the same command.
		{outside, "git push origin feature && cg worktree land --strategy direct-to-main", "deny"},
		// Not a land: `cg worktree list`, quoted text.
		{outside, "cg worktree list", ""},
		{outside, "echo cg-worktree-land", ""},
		{configured, `git commit -m "docs: run cg worktree land after review"`, ""}, // quoted (L6)
		{outside, `git commit -m "cg worktree land" && cg worktree land --strategy direct-to-main`, "deny"},
		// git push decisions unchanged (U2).
		{outside, "git push origin feature", "allow"},
		{outside, "git push origin HEAD:main", "deny"},
		{direct, "git push origin HEAD:main", "allow"},
	}
	for _, tc := range cases {
		wantDecision(t, gate(t, areas, tc.cwd, tc.command), tc.want, tc.command+" in "+filepath.Base(tc.cwd))
	}
	if d := gate(t, areas, outside, "cg worktree land --strategy direct-to-main"); !strings.Contains(d, "org/pr-repo") ||
		!strings.Contains(d, "PR-only") || !strings.Contains(d, "--strategy pr") {
		t.Errorf("deny reason does not name the repo, its policy and the fix: %s", d)
	}
}

func TestLandStrategyFlag(t *testing.T) {
	cases := map[string]string{
		"cg worktree land":                                                "",
		"cg worktree land --strategy pr":                                  "pr",
		"cg worktree land --strategy=local":                               "local",
		"cg worktree land abc --strategy 'direct-to-main'":                "direct-to-main",
		"cd x && cg worktree land --strategy pr && echo ok":               "pr",
		"cg worktree land && git push --strategy direct-to-main":          "",
		"cg worktree land --strategy pr --strategy direct-to-main":        "direct-to-main",
		"cg worktree land --strategy=direct-to-main --strategy pr":        "pr",
		`git commit -m "x; cg worktree land --strategy pr"`:               "",
		`cg worktree land --strategy direct-to-main -x "y --strategy pr"`: "direct-to-main",
		`echo "a && b" && cg worktree land --strategy=pr`:                 "pr",
	}
	for cmd, want := range cases {
		if got := landStrategyFlag(cmd); got != want {
			t.Errorf("landStrategyFlag(%q) = %q, want %q", cmd, got, want)
		}
	}
}

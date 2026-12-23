package gitx

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBranchDeleteAt(t *testing.T) {
	if !Available() {
		t.Skip("git not available on PATH")
	}
	ctx := context.Background()
	const branch = "session/x.y"
	for _, c := range []struct {
		name  string
		setup func(t *testing.T, git func(args ...string) string, dir string)
		want  string // in the error; "" when the branch goes
	}{
		{"at the commit", func(*testing.T, func(...string) string, string) {}, ""},
		{"moved", func(_ *testing.T, git func(...string) string, _ string) {
			git("branch", "--force", branch, "main")
		}, "update-ref"},
		{"checked out in another worktree", func(t *testing.T, git func(...string) string, _ string) {
			git("worktree", "add", "--quiet", filepath.Join(t.TempDir(), "wt"), branch)
		}, "checked out"},
		{"being rebased in another worktree", func(t *testing.T, git func(...string) string, dir string) {
			wt := filepath.Join(t.TempDir(), "wt")
			git("worktree", "add", "--quiet", wt, branch)
			// main and the branch both add f: the rebase stops at a conflict.
			if _, err := Run(ctx, wt, "rebase", "main"); err == nil {
				t.Fatal("the rebase didn't stop")
			}
		}, "in progress"},
		{"being bisected here", func(_ *testing.T, git func(...string) string, _ string) {
			git("switch", "--quiet", branch)
			git("bisect", "start", "HEAD", "HEAD~1")
			git("switch", "--quiet", "--detach")
		}, "in progress"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			git := func(args ...string) string {
				t.Helper()
				out, err := Run(ctx, dir, append([]string{"-c", "user.name=T", "-c", "user.email=t@example.com"}, args...)...)
				if err != nil {
					t.Fatal(err)
				}
				return out
			}
			commit := func(content string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, "f"), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
				git("add", "f")
				git("commit", "--quiet", "-m", content)
			}
			git("init", "--quiet", "--initial-branch=main")
			git("config", "user.name", "T")
			git("config", "user.email", "t@example.com")
			git("commit", "--quiet", "--allow-empty", "-m", "start")
			git("switch", "--quiet", "-c", branch)
			commit("theirs\n")
			tip := strings.TrimSpace(git("rev-parse", "HEAD"))
			git("switch", "--quiet", "main")
			commit("ours\n")
			git("config", "branch."+branch+".description", "gone with it")
			git("config", "branch.session/xzy.description", "stays")
			git("config", "branch."+branch+".z.description", "stays too")
			c.setup(t, git, dir)

			err := BranchDeleteAt(ctx, dir, branch, tip)
			if err == nil {
				for range 2 { // the second time there is nothing to remove
					if err := BranchForgetConfig(ctx, dir, branch); err != nil {
						t.Error(err)
					}
				}
			}
			config := git("config", "--local", "--list")
			gone := c.want == ""
			if gone != (err == nil) || (err != nil && !strings.Contains(err.Error(), c.want)) {
				t.Errorf("got %v, want %q", err, c.want)
			}
			if RefExists(ctx, dir, "refs/heads/"+branch) == gone {
				t.Errorf("the branch is there: %v", !gone)
			}
			if strings.Contains(config, "gone with it") == gone || strings.Count(config, "stays") != 2 {
				t.Errorf("configuration:\n%s", config)
			}
		})
	}
}

package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitx"
)

// Part D of the spec for #434: which removals look at the backup a pause pushed
// to origin. The local branch was reset past the pause's commit, so only a
// workspace that lands directly may delete it (D1, D6), and only from a session
// of that workspace, without --force (D5).
func TestWorktreeRemoveBackup(t *testing.T) {
	const deleted, kept = "deleted the backup session/one on origin", "kept session/one on origin"
	for name, tc := range map[string]struct {
		config string
		from   string // "" for the workspace itself
		env    bool   // CG_WORKSPACE names the workspace
		force  bool
		want   string // what cg says about origin, "" for nothing
	}{
		"direct":                       {config: `{"landingBranch":"master"}`, want: deleted},
		"direct, from CG_WORKSPACE":    {config: `{"landingBranch":"master"}`, from: "elsewhere", env: true, want: deleted},
		"pull requests":                {config: `{"landingBranch":"master","landingStrategy":"pr"}`, want: kept},
		"local":                        {config: `{"landingBranch":"master","landingStrategy":"local"}`},
		"another prefix":               {config: `{"landingBranch":"master","branchPrefix":"s/"}`},
		"force":                        {config: `{"landingBranch":"master"}`, force: true},
		"a session of no workspace":    {config: `{"landingBranch":"master"}`, from: "elsewhere"},
		"a repository, no workspace":   {},
		"a session of another project": {config: `{"landingBranch":"master"}`, from: "workspace"},
	} {
		t.Run(name, func(t *testing.T) {
			clearSessionEnv(t)
			unsetEnv(t, envWorkspace)
			repo, _ := outsideRepo(t)
			if tc.config != "" {
				writeKeepFile(t, filepath.Join(repo, ".cg.json"), `{"type":"consigliere","version":"1.0.0","worktree":`+tc.config+`}`)
			}
			from := repo
			switch tc.from {
			case "elsewhere":
				from = t.TempDir()
			case "workspace":
				from = gitWorkspace(t)
			}
			if tc.env {
				t.Setenv(envWorkspace, repo)
			}
			out, err := runCg(t, repo, "worktree", "create", "one")
			if err != nil {
				t.Fatalf("create: %v\n%s", err, out)
			}
			wt := strings.TrimSpace(lastLine(out))
			writeKeepFile(t, filepath.Join(wt, "projects", "p", "resume.md"), "cursor")
			ctx := context.Background()
			for _, args := range [][]string{
				{"add", "--", "projects/p/resume.md"},
				{"commit", "--quiet", "-m", "WIP pause"},
				{"push", "--quiet", "origin", "HEAD:refs/heads/session/one"},
				{"reset", "--quiet", "--hard", "origin/master"},
			} {
				if _, err := gitx.RunClean(ctx, wt, args...); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{"worktree", "remove", "--repo", repo}
			if tc.force {
				args = append(args, "--force")
			}
			_, stderr, err := runCgSplit(t, from, append(args, "one")...)
			if err != nil {
				t.Fatalf("%v\n%s", err, stderr)
			}
			if _, err := os.Stat(wt); !os.IsNotExist(err) {
				t.Errorf("the worktree is still there: %v", err)
			}
			if said := strings.Contains(stderr, "on origin"); said != (tc.want != "") || !strings.Contains(stderr, tc.want) {
				t.Errorf("want %q in\n%s", tc.want, stderr)
			}
			_, err = gitx.RemoteBranchCommit(ctx, repo, "origin", "session/one")
			if gone := errors.Is(err, gitx.ErrNoRemoteBranch); gone != (tc.want == deleted) || err != nil && !gone {
				t.Errorf("gone %v, %v", gone, err)
			}
		})
	}
}

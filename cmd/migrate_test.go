package cmd

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/pflag"
)

func runMigrateCmd(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	t.Chdir(dir)
	migrateCmd.SilenceUsage = false
	migrateCmd.Flags().VisitAll(func(f *pflag.Flag) {
		_ = f.Value.Set(f.DefValue)
		f.Changed = false
	})
	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(buf)
	rootCmd.SetArgs(append([]string{"migrate", "--no-auto-update"}, args...))
	err := rootCmd.Execute()
	return buf.String(), err
}

const migrateItem = "# Idea\n\n## Meta\n\n- **Status:** raw\n\n## What\n"

// cg migrate acts on the worktree it runs in: a workspace-wide rewrite
// started from a session worktree must not land in the main checkout.
func TestMigrateDryRunThenApplyInLinkedWorktree(t *testing.T) {
	repo := newGitRepo(t, filepath.Join(t.TempDir(), "ws"), ".", `{"type":"consigliere"}`)
	writeFile(t, repo, "ideas/one.md", migrateItem)
	ctx := context.Background()
	mustGit(t, ctx, repo, "add", "-A")
	mustGit(t, ctx, repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--quiet", "-m", "item")
	wt := addWorktree(t, repo)
	// Git for Windows checks the items out with CRLF (core.autocrlf), and
	// migrate keeps a file's line endings, so compare with LF.
	readFile := func(t *testing.T, p string) string {
		t.Helper()
		return strings.ReplaceAll(readFile(t, p), "\r\n", "\n")
	}

	out, err := runMigrateCmd(t, wt)
	if err != nil {
		t.Fatalf("dry run: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Items to convert: 1") || !strings.Contains(out, "Dry run: nothing written") {
		t.Errorf("dry-run output:\n%s", out)
	}
	if got := readFile(t, filepath.Join(wt, "ideas", "one.md")); got != migrateItem {
		t.Fatalf("dry run wrote:\n%s", got)
	}

	if out, err := runMigrateCmd(t, wt, "--apply"); err != nil {
		t.Fatalf("apply: %v\n%s", err, out)
	}
	if got := readFile(t, filepath.Join(wt, "ideas", "one.md")); !strings.HasPrefix(got, "---\ntitle: Idea\nstatus: raw\n---\n") {
		t.Errorf("worktree item not converted:\n%s", got)
	}
	if got := readFile(t, filepath.Join(repo, "ideas", "one.md")); got != migrateItem {
		t.Errorf("main checkout was rewritten:\n%s", got)
	}
}

func TestMigrateApplyRefusesDirtyTree(t *testing.T) {
	repo := newGitRepo(t, filepath.Join(t.TempDir(), "ws"), ".", `{"type":"consigliere"}`)
	writeFile(t, repo, "ideas/one.md", migrateItem)
	mustGit(t, context.Background(), repo, "add", "ideas/one.md") // staged, not committed

	out, err := runMigrateCmd(t, repo, "--apply")
	if err == nil || !strings.Contains(err.Error(), "uncommitted changes") {
		t.Fatalf("want a dirty-tree refusal, got %v\n%s", err, out)
	}
	if got := readFile(t, filepath.Join(repo, "ideas", "one.md")); got != migrateItem {
		t.Errorf("file rewritten despite the refusal:\n%s", got)
	}
}

// #414 C1, C2: cg migrate --apply changes nothing when an installed extension's
// ledger can't be used, and never an extension's note under another spelling.
func TestMigrateReadsInstalledLedgers(t *testing.T) {
	repo := newGitRepo(t, filepath.Join(t.TempDir(), "ws"), ".", `{"type":"consigliere","extensions":[{"name":"demo"}]}`)
	writeFile(t, repo, "ideas/one.md", migrateItem)
	writeFile(t, repo, "notes/x.md", migrateItem)
	writeFile(t, repo, ".cg/ext/demo.json", `{"name":"other"}`)
	commit := func() {
		t.Helper()
		ctx := context.Background()
		mustGit(t, ctx, repo, "add", "-A")
		mustGit(t, ctx, repo, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--quiet", "-m", "x")
	}
	commit()
	out, err := runMigrateCmd(t, repo, "--apply")
	if err == nil || !strings.Contains(err.Error(), ".cg/ext/demo.json") {
		t.Fatalf("err = %v, want one naming the ledger\n%s", err, out)
	}
	if got := readFile(t, filepath.Join(repo, "ideas", "one.md")); got != migrateItem {
		t.Errorf("changed all the same:\n%s", got)
	}

	writeFile(t, repo, ".cg/ext/demo.json", `{"name":"demo","notes":["./notes/x.md"]}`)
	commit()
	if out, err := runMigrateCmd(t, repo, "--apply"); err != nil {
		t.Fatalf("apply: %v\n%s", err, out)
	}
	if got := readFile(t, filepath.Join(repo, "notes", "x.md")); got != migrateItem {
		t.Errorf("the extension's note was converted:\n%s", got)
	}
	if got := readFile(t, filepath.Join(repo, "ideas", "one.md")); !strings.HasPrefix(got, "---\n") {
		t.Errorf("the item wasn't converted:\n%s", got)
	}
}

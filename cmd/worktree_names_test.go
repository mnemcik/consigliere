package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/workspace"
)

// A branch from before cg migrate names --apply lands with the new names.
func TestWorktreeLandAfterMigrateNames(t *testing.T) {
	repo, _ := applyWorkspace(t, workspace.StrategyDirectToMain)
	out, err := runCg(t, repo, "worktree", "create", "work")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	wt := repo + "--work"
	writeFile(t, wt, "projects/My Project/plan.md", "see areas/Ops.md\n")
	index := gitOut(t, wt, "show", "HEAD:projects/TODO.md") + "\n"
	writeFile(t, wt, "projects/TODO.md", strings.ReplaceAll(index, "in-progress", "done"))
	commitAll(t, wt)
	if out, err := runCg(t, repo, "migrate", "names", "--apply"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := runCg(t, wt, "worktree", "land"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := gitOut(t, repo, "show", "origin/main:projects/my-project/plan.md"); got != "see areas/ops.md" {
		t.Errorf("plan.md: %q", got)
	}
	// The row is rewritten also where only the index's form says what is a name.
	if got := gitOut(t, repo, "show", "origin/main:projects/TODO.md"); !strings.Contains(got, "| P | done | `ops`, `home` | [My Project](my-project/) |") {
		t.Errorf("index:\n%s", got)
	}
	if got := gitOut(t, repo, "ls-tree", "-r", "--name-only", "origin/main", "projects"); strings.Contains(got, "My Project") {
		t.Errorf("the old folder is back:\n%s", got)
	}
	// Files git tracks aren't moved out of an old folder, whatever the
	// environment says about paths.
	writeFile(t, wt, "notes/n.md", "x\n")
	commitAll(t, wt)
	writeFile(t, wt, "projects/My Project/again.md", "x\n")
	mustGit(t, context.Background(), wt, "add", "--", "projects/My Project/again.md")
	t.Setenv("GIT_LITERAL_PATHSPECS", "1")
	if out, err := runCg(t, wt, "worktree", "land"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(wt, "projects", "My Project", "again.md")); err != nil {
		t.Error(err)
	}
}

func TestLandNames(t *testing.T) {
	requireGit(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mustGit(t, context.Background(), dir, "init", "--quiet")
	inner := filepath.Join(dir, "ws", "notes")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := landNames(context.Background(), inner); got != nil {
		t.Errorf("outside a workspace: %+v", got)
	}
	writeFile(t, dir, "ws/.cg.json", `{"type":"consigliere"}`)
	if got := landNames(context.Background(), inner); got == nil || got.Root != filepath.Join(dir, "ws") {
		t.Errorf("a workspace in a folder of its repository: %+v", got)
	}
	writeFile(t, dir, ".cg.json", `{"type":"consigliere"}`)
	if got := landNames(context.Background(), inner); got == nil || got.Root != dir {
		t.Errorf("at the top: %+v", got)
	}
}

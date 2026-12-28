package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// B12 to B16: a project paused under its old name is resumed, paused, resumed
// and landed under the new one, with one claim, one cursor and one folder.
func TestPausedProjectUnderItsNewName(t *testing.T) {
	repo, _ := applyWorkspace(t, workspace.StrategyDirectToMain)
	clearSessionEnv(t)
	startedIn(t, repo)
	run := func(dir string, args ...string) string {
		t.Helper()
		out, err := runCg(t, dir, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	inSession := func(id string, args ...string) string {
		t.Helper()
		t.Setenv("CG_SESSION_ID", id)
		out, err := runSession(t, repo, "", args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	badges := func(want string) {
		t.Helper()
		got, _ := filepath.Glob(filepath.Join(session.ContextDir(repo), "*.json"))
		if len(got) != 1 || filepath.Base(got[0]) != want+".json" {
			t.Errorf("badges %q, want only %s", got, want)
		}
	}
	run(repo, "worktree", "create", "work")
	wt := repo + "--work"
	cursor := filepath.Join(wt, "projects", "My Project", "resume.md")

	inSession("sA", "set-context", "--area", "ops", "--project", "My Project")
	writeFile(t, wt, "projects/My Project/resume.md", "first\n")
	writeFile(t, wt, "projects/My Project/plan.md", "work\n")
	commitAll(t, wt)
	inSession("sA", "pause")
	run(repo, "migrate", "names", "--apply")

	out := inSession("sB", "set-context", "--area", "ops", "--project", "my-project")
	for _, want := range []string{"released session sA", "cg worktree create work", cursor,
		`still has the old name "My Project": work in that folder and don't create one named my-project; it is usually renamed when that branch lands`} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	badges("sB")

	writeFile(t, wt, "projects/My Project/resume.md", "second\n")
	commitAll(t, wt)
	inSession("sB", "pause")
	if out := inSession("sC", "active"); strings.Count(out, "\n") != 1 || !strings.HasPrefix(out, "my-project\t") || !strings.Contains(out, "\tsB\tpaused") {
		t.Errorf("active:\n%s", out)
	}
	out = inSession("sC", "set-context", "--area", "ops", "--project", "My Project")
	if !strings.Contains(out, "released session sB") || !strings.Contains(out, "this project was renamed to my-project") {
		t.Errorf("with the old name:\n%s", out)
	}
	inSession("sC", "set-context", "--area", "ops", "--project", "my-project")
	badges("sC")

	mustGit(t, context.Background(), wt, "rm", "--quiet", "-f", "--", "projects/My Project/resume.md")
	mustGit(t, context.Background(), wt, "commit", "--quiet", "-m", "resume")
	run(wt, "worktree", "land")
	got := gitOut(t, repo, "ls-tree", "-r", "--name-only", "origin/main", "projects")
	if strings.Contains(got, "My Project") || strings.Contains(got, "resume.md") || !strings.Contains(got, "projects/my-project/plan.md") {
		t.Errorf("landed:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(wt, "projects", "My Project")); err == nil {
		t.Error("the old folder is left in the worktree")
	}
	badges("sC")
}

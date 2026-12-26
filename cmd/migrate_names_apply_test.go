package cmd

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// applyWorkspace is namesWorkspace with a committer. With origin, it is on the
// branch main of a bare repository there, and lands as strategy says.
func applyWorkspace(t *testing.T, strategy string) (repo, origin string) {
	t.Helper()
	ctx := context.Background()
	repo = namesWorkspace(t)
	mustGit(t, ctx, repo, "config", "user.name", "Someone Else")
	mustGit(t, ctx, repo, "config", "user.email", "someone@example.com")
	mustGit(t, ctx, repo, "config", "commit.gpgsign", "false")
	mustGit(t, ctx, repo, "branch", "-M", "main")
	if strategy == "" {
		return repo, ""
	}
	writeFile(t, repo, ".cg.json", `{"type":"consigliere","worktree":{"landingStrategy":"`+strategy+`","landingBranch":"main"}}`)
	commitAll(t, repo)
	origin = filepath.Join(filepath.Dir(repo), "origin.git")
	mustGit(t, ctx, "", "init", "--quiet", "--bare", "--initial-branch=main", origin)
	mustGit(t, ctx, repo, "remote", "add", "origin", origin)
	mustGit(t, ctx, repo, "push", "--quiet", "-u", "origin", "main")
	return repo, origin
}

func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := gitx.RunClean(context.Background(), dir, args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return out
}

// wantRenamed checks what the rename of applyWorkspace gives at rev.
func wantRenamed(t *testing.T, repo, rev string) {
	t.Helper()
	const want = ".cg.json\n.cg/renames.json\nareas/INDEX.md\nareas/ops.md\nideas/i.md\nprojects/TODO.md\nprojects/my-project/README.md"
	if got := gitOut(t, repo, "ls-tree", "-r", "--name-only", rev); got != want {
		t.Errorf("%s has\n%s", rev, got)
	}
	for file, text := range map[string]string{
		"projects/TODO.md": "| P | in-progress | `ops`, `home` | [My Project](my-project/) |",
		"areas/INDEX.md":   "| [Ops](ops.md) | x |",
		"ideas/i.md":       "---\nareas: [ops]\n---\nSee [P](../projects/my-project/README.md).",
	} {
		if got := gitOut(t, repo, "show", rev+":"+file); !strings.Contains(got, text) {
			t.Errorf("%s at %s:\n%s", file, rev, got)
		}
	}
}

// A1, A5, A9, A10, A26.
func TestMigrateNamesApplyLocal(t *testing.T) {
	repo, _ := applyWorkspace(t, "")
	writeFile(t, repo, "projects/My Project/.DS_Store", "x")
	writeFile(t, repo, "projects/My Project/local/n.txt", "x")
	hook := filepath.Join(repo, ".git", "hooks", "pre-commit")
	writeFile(t, repo, ".git/hooks/pre-commit", "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(hook, 0o755); err != nil { //nolint:gosec // a hook has to be executable
		t.Fatal(err)
	}
	out, _, err := runCgSplit(t, repo, "migrate", "names", "--apply")
	if err != nil {
		t.Fatal(err)
	}
	head := gitOut(t, repo, "rev-parse", "HEAD")
	wantLines(t, out, "Renamed 1 project and 1 area to the new name rule.\n", "  project \"My Project\" is now my-project\n", "  area \"Ops\" is now ops\n",
		"References rewritten: 5, in 3 files. The record of renames: .cg/renames.json\n", "moved to the new folders in the main checkout: 2\n",
		"  projects/TODO.md:5: project \"My Project\"\n", "To take it back: git revert "+head+"\n", "The next run renames again")
	wantRenamed(t, repo, "main")
	if s := gitOut(t, repo, "log", "-1", "--format=%an <%ae> %P"); s != "Someone Else <someone@example.com> "+gitOut(t, repo, "rev-parse", "HEAD~1") {
		t.Errorf("commit by %s", s)
	}
	if s := gitOut(t, repo, "status", "--porcelain", "-uall"); s != "?? projects/my-project/.DS_Store\n?? projects/my-project/local/n.txt" {
		t.Errorf("status:\n%s", s)
	}
	if _, err := os.Stat(filepath.Join(repo, "projects", "My Project")); err == nil {
		t.Error("the old folder stays")
	}
	out, _, err = runCgSplit(t, repo, "migrate", "names")
	if err != nil || out != "Every project folder and area file has a valid name.\n" {
		t.Errorf("then the list says %q, %v", out, err)
	}
	out, _, err = runCgSplit(t, repo, "migrate", "names", "--apply")
	if err != nil || out != "Nothing to rename on the landing branch.\n" || gitOut(t, repo, "rev-parse", "HEAD") != head {
		t.Errorf("a second run says %q, %v", out, err)
	}
	// The way back that the output gives.
	mustGit(t, context.Background(), repo, "revert", "--no-edit", head)
	if _, err := os.Stat(filepath.Join(repo, "projects", "My Project", "README.md")); err != nil {
		t.Error(err)
	}
}

// A6, A29: from another worktree, whose own item stays.
func TestMigrateNamesApplyFromWorktree(t *testing.T) {
	repo, _ := applyWorkspace(t, "")
	wt := addWorktree(t, repo)
	writeFile(t, wt, "projects/Only Here/README.md", "x")
	commitAll(t, wt)
	writeFile(t, wt, "projects/My Project/untracked", "x")
	before, tip := snapshotDir(t, wt), gitOut(t, wt, "rev-parse", "HEAD")
	out, _, err := runCgSplit(t, wt, "migrate", "names", "--apply")
	if err != nil {
		t.Fatal(err)
	}
	wantRenamed(t, repo, "main")
	wantLines(t, out, "Not on the landing branch. Each is renamed by a run after its branch has landed:\n  project \"Only Here\" in "+session.QuotePath(wt)+"\n")
	assertUnchanged(t, wt, before)
	if gitOut(t, wt, "rev-parse", "HEAD") != tip {
		t.Error("the worktree's branch moved")
	}
}

// An uncommitted change in the main checkout that the rename would touch:
// nothing changes, with the code of cg worktree land.
func TestMigrateNamesApplyBlocked(t *testing.T) {
	repo, _ := applyWorkspace(t, "")
	writeFile(t, repo, "ideas/i.md", "being edited")
	before, tip := snapshotDir(t, repo), gitOut(t, repo, "rev-parse", "main")
	_, _, err := runCgSplit(t, repo, "migrate", "names", "--apply")
	if exitCode(err) != cgerr.ExitLandingBlocked || !strings.Contains(err.Error(), "then re-run 'cg migrate names --apply'") {
		t.Errorf("err %v, code %d", err, exitCode(err))
	}
	if gitOut(t, repo, "rev-parse", "main") != tip {
		t.Error("main moved")
	}
	if got := snapshotDir(t, repo); got["ideas/i.md"] != before["ideas/i.md"] || got["areas/Ops.md"] == "" {
		t.Error("the checkout changed")
	}
}

// An ignored file where the new folder goes stops the run before it lands: any
// later update of the checkout would replace it.
func TestMigrateNamesApplyKeepsIgnoredFiles(t *testing.T) {
	for _, strategy := range []string{"", "direct" + "-to-main", "pr"} {
		repo, origin := applyWorkspace(t, strategy)
		cgFakeGh(t)
		writeFile(t, repo, ".gitignore", "projects/mine/\n")
		commitAll(t, repo)
		if strategy != "" {
			mustGit(t, context.Background(), repo, "push", "--quiet")
		}
		writeFile(t, repo, "projects/mine/README.md", "PRECIOUS")
		if strategy == "" {
			origin = repo
		}
		tip, refs := gitOut(t, repo, "rev-parse", "main"), gitOut(t, origin, "for-each-ref")
		_, _, err := runCgSplit(t, repo, "migrate", "names", "--apply", "--name", "p-51e3=mine")
		if exitCode(err) != cgerr.ExitLandingBlocked || !strings.Contains(err.Error(), "projects/mine/README.md") || !strings.Contains(err.Error(), "read them as data") {
			t.Errorf("%q: err %v", strategy, err)
		}
		if gitOut(t, repo, "rev-parse", "main") != tip || gitOut(t, origin, "for-each-ref") != refs {
			t.Errorf("%q: something landed", strategy)
		}
		if b, err := os.ReadFile(filepath.Join(repo, "projects", "mine", "README.md")); err != nil || string(b) != "PRECIOUS" { //nolint:gosec // the test's own file
			t.Errorf("%q: the file has %q, %v", strategy, b, err)
		}
	}
}

// A7a: where git doesn't give the path of the main checkout, --apply refuses, and
// the list still works.
func TestMigrateNamesApplyGitFolderElsewhere(t *testing.T) {
	ctx := context.Background()
	separate := func(gitDir string) func(*testing.T, string, string) string {
		return func(t *testing.T, repo, _ string) string {
			dir := filepath.Join(filepath.Dir(repo), filepath.FromSlash(gitDir))
			if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil { //nolint:gosec // test folder
				t.Fatal(err)
			}
			mustGit(t, ctx, repo, "init", "--quiet", "--separate-git-dir", dir)
			return repo
		}
	}
	for name, setUp := range map[string]func(t *testing.T, repo, origin string) string{
		"separate git folder":             separate("elsewhere.git"),
		"separate git folder called .git": separate("store/.git"),
		"submodule": func(t *testing.T, repo, origin string) string {
			super := filepath.Join(filepath.Dir(repo), "super")
			mustGit(t, ctx, "", "init", "--quiet", super)
			mustGit(t, ctx, super, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", origin, "sub")
			return filepath.Join(super, "sub")
		},
	} {
		t.Run(name, func(t *testing.T) {
			repo, origin := applyWorkspace(t, "direct"+"-to-main")
			repo = setUp(t, repo, origin)
			other := filepath.Join(filepath.Dir(origin), "other")
			mustGit(t, ctx, repo, "worktree", "add", "--quiet", "-b", "other", other)
			refs := gitOut(t, repo, "for-each-ref")
			tip := gitOut(t, origin, "for-each-ref")
			for _, dir := range []string{repo, other} {
				if _, _, err := runCgSplit(t, dir, "migrate", "names", "--apply"); exitCode(err) != 1 || !strings.Contains(err.Error(), session.RenameDocs) {
					t.Errorf("%s: %v", dir, err)
				}
				if out, _, err := runCgSplit(t, dir, "migrate", "names"); err != nil || !strings.Contains(out, "p-51e3") {
					t.Errorf("%s: the list: %v\n%s", dir, err, out)
				}
			}
			if gitOut(t, repo, "for-each-ref") != refs || gitOut(t, origin, "for-each-ref") != tip {
				t.Error("something changed")
			}
		})
	}
}

// A main checkout on a branch without the workspace is where git says, so the
// rename goes on, and files in its way there still count.
func TestMigrateNamesApplyMainCheckoutWithoutWorkspace(t *testing.T) {
	ctx := context.Background()
	repo, _ := applyWorkspace(t, "")
	mustGit(t, ctx, repo, "switch", "--quiet", "--orphan", "pages")
	mustGit(t, ctx, repo, "commit", "--quiet", "--allow-empty", "-m", "pages")
	other := filepath.Join(filepath.Dir(repo), "other")
	mustGit(t, ctx, repo, "worktree", "add", "--quiet", other, "main")
	named := []string{"migrate", "names", "--apply", "--name", "p-51e3=mine"}
	writeFile(t, repo, "projects/mine/README.md", "kept\n")
	if _, _, err := runCgSplit(t, other, named...); exitCode(err) != cgerr.ExitLandingBlocked || !strings.Contains(err.Error(), "projects/mine/README.md") {
		t.Errorf("a file in the way: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(repo, "projects")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runCgSplit(t, other, named...); err != nil {
		t.Fatal(err)
	}
	if out := gitOut(t, repo, "ls-tree", "--name-only", "main", "projects/mine"); out == "" {
		t.Error("nothing was renamed")
	}
}

// With core.worktree, the folder git lists isn't the main checkout either, also
// when it has a workspace.
func TestMigrateNamesApplyCoreWorktree(t *testing.T) {
	ctx := context.Background()
	repo, _ := applyWorkspace(t, "")
	other := filepath.Join(filepath.Dir(repo), "other")
	mustGit(t, ctx, repo, "worktree", "add", "--quiet", "-b", "other", other)
	actual := filepath.Join(filepath.Dir(repo), "actual")
	if err := os.Mkdir(actual, 0o755); err != nil { //nolint:gosec // test folder
		t.Fatal(err)
	}
	writeFile(t, actual, ".cg.json", `{"type":"consigliere"}`)
	mustGit(t, ctx, repo, "config", "extensions.worktreeConfig", "true")
	mustGit(t, ctx, repo, "config", "--worktree", "core.worktree", actual)
	refs := gitOut(t, other, "for-each-ref")
	// Also as in a git alias, which gets git's own variables, and with settings
	// from the environment.
	for _, env := range [][2]string{{}, {"GIT_DIR", filepath.Join(repo, ".git", "worktrees", "other")}, {"GIT_CONFIG_PARAMETERS", "'core.bare'='true'"},
		{"GIT_CONFIG_PARAMETERS", "'core.worktree'=''"}} {
		if env[0] != "" {
			t.Setenv(env[0], env[1])
		}
		if _, _, err := runCgSplit(t, other, "migrate", "names", "--apply"); exitCode(err) != 1 || !strings.Contains(err.Error(), session.RenameDocs) {
			t.Errorf("with %q: %v", env, err)
		}
	}
	if err := os.Unsetenv("GIT_CONFIG_PARAMETERS"); err != nil {
		t.Fatal(err)
	}
	if gitOut(t, other, "for-each-ref") != refs {
		t.Error("something changed")
	}
}

// git calls a worktree prunable that it only can't reach now. A file in the way
// there can't be seen, so nothing lands; a deleted worktree doesn't count.
func TestMigrateNamesApplyUnreachableWorktree(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs permissions that hold")
	}
	ctx := context.Background()
	repo, origin := applyWorkspace(t, "direct"+"-to-main")
	mustGit(t, ctx, repo, "switch", "--quiet", "-c", "side")
	other := filepath.Join(filepath.Dir(repo), "other")
	mustGit(t, ctx, repo, "worktree", "add", "--quiet", other, "main")
	tip := gitOut(t, origin, "rev-parse", "main")
	if err := os.Chmod(other, 0); err != nil {
		t.Fatal(err)
	}
	_, _, err := runCgSplit(t, repo, "migrate", "names", "--apply")
	if err := os.Chmod(other, 0o755); err != nil { //nolint:gosec // as it was
		t.Fatal(err)
	}
	if err == nil || gitOut(t, origin, "rev-parse", "main") != tip {
		t.Errorf("landed: %v", err)
	}
	if err := os.RemoveAll(other); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); err != nil {
		t.Error(err)
	}
}

// Run in a repository inside the workspace that isn't a workspace itself, it is
// still the workspace that is renamed.
func TestMigrateNamesApplyFromNestedRepository(t *testing.T) {
	ctx := context.Background()
	repo, _ := applyWorkspace(t, "")
	nested := filepath.Join(repo, "nested")
	mustGit(t, ctx, "", "clone", "--quiet", "--shared", "--no-checkout", repo, nested)
	refs := gitOut(t, nested, "for-each-ref")
	if _, _, err := runCgSplit(t, nested, "migrate", "names", "--apply"); err != nil {
		t.Fatal(err)
	}
	wantRenamed(t, repo, "main")
	if gitOut(t, nested, "for-each-ref") != refs {
		t.Error("the nested repository changed")
	}
}

// A lock that stays leaves nothing behind, so that running it again works, also
// when the old folder has a file git doesn't track. What the user staged stays.
func TestMigrateNamesApplyAfterALock(t *testing.T) {
	ctx := context.Background()
	repo, _ := applyWorkspace(t, "")
	writeFile(t, repo, "projects/My Project/.DS_Store", "x")
	writeFile(t, repo, "staged", "mine")
	mustGit(t, ctx, repo, "add", "staged")
	writeFile(t, repo, "other", "one")
	mustGit(t, ctx, repo, "add", "other")
	mustGit(t, ctx, repo, "commit", "--quiet", "-m", "other", "--", "other")
	writeFile(t, repo, "other", "two")
	mustGit(t, ctx, repo, "config", "merge.autoStash", "true")
	before := gitOut(t, repo, "status", "--porcelain")
	lock := filepath.Join(repo, ".git", "refs", "heads", "main.lock")
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); exitCode(err) != cgerr.ExitLandingBlocked {
		t.Errorf("locked: %v", err)
	}
	if got := gitOut(t, repo, "status", "--porcelain"); got != before {
		t.Errorf("left in the checkout:\n%s", got)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); err != nil {
		t.Fatal(err)
	}
	if gitOut(t, repo, "ls-tree", "--name-only", "main", "projects/my-project") == "" {
		t.Error("nothing was renamed")
	}
	if got := gitOut(t, repo, "status", "--porcelain", "staged", "other"); got != "M other\nA  staged" {
		t.Errorf("the user's own changes: %q", got)
	}
}

// When git can't write a folder it stops half-way. That isn't tried again, and
// the message says that something is left.
func TestMigrateNamesApplyCannotWrite(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs permissions that hold")
	}
	repo, _ := applyWorkspace(t, "")
	projects := filepath.Join(repo, "projects")
	if err := os.Chmod(projects, 0o555); err != nil { //nolint:gosec // the test's own folder
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(projects, 0o755) }) //nolint:gosec // so that it can be removed
	if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); exitCode(err) != cgerr.ExitLandingBlocked || !strings.Contains(err.Error(), "it stopped half-way") {
		t.Error(err)
	}
}

// A repository of another user is used when the environment says it is safe.
func TestMigrateNamesApplySafeDirectoryFromEnvironment(t *testing.T) {
	repo, _ := applyWorkspace(t, "")
	writeFile(t, repo, "projects/My Project/untracked", "x")
	env := map[string]string{"GIT_TEST_ASSUME_DIFFERENT_OWNER": "1", "GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "safe.directory", "GIT_CONFIG_VALUE_0": "*"}
	for k, v := range env {
		t.Setenv(k, v)
	}
	if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "projects", "my-project", "untracked")); err != nil {
		t.Errorf("the untracked file stayed behind: %v", err)
	}
}

// The commit is made by who the environment says, as with git itself.
func TestMigrateNamesApplyIdentityFromEnvironment(t *testing.T) {
	repo, _ := applyWorkspace(t, "")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "user.email")
	t.Setenv("GIT_CONFIG_VALUE_0", "environment@example.com")
	if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); err != nil {
		t.Fatal(err)
	}
	if got := gitOut(t, repo, "log", "-1", "--format=%ae", "main"); got != "environment@example.com" {
		t.Errorf("the commit is by %s", got)
	}
}

// The folder next to a separate git folder can have a workspace too.
func TestMigrateNamesApplyGitFolderInAnotherWorkspace(t *testing.T) {
	repo, _ := applyWorkspace(t, "")
	store := filepath.Join(filepath.Dir(repo), "store")
	writeFile(t, store, ".cg.json", `{"type":"consigliere","worktree":{"landingStrategy":"unknown"}}`)
	mustGit(t, context.Background(), repo, "init", "--quiet", "--separate-git-dir", filepath.Join(store, ".git"))
	if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); exitCode(err) != 1 || !strings.Contains(err.Error(), session.RenameDocs) {
		t.Error(err)
	}
	// Its settings don't count for the list either, which reads the landing branch.
	mustGit(t, context.Background(), repo, "switch", "--quiet", "--orphan", "other")
	writeFile(t, repo, ".cg.json", `{"type":"consigliere","worktree":{"landingBranch":"main"}}`)
	if out, _, err := runCgSplit(t, repo, "migrate", "names"); err != nil || !strings.Contains(out, "p-51e3") {
		t.Errorf("the list: %v\n%s", err, out)
	}
}

// A bare repository isn't refused, and what is in the folder it is in doesn't
// count as its settings.
func TestMigrateNamesApplyBareRepository(t *testing.T) {
	ctx := context.Background()
	_, origin := applyWorkspace(t, "direct"+"-to-main")
	base := filepath.Join(filepath.Dir(origin), "bare")
	writeFile(t, base, ".cg.json", `{"type":"consigliere","worktree":{"landingStrategy":"local"}}`)
	bare, tree := filepath.Join(base, "repo.git"), filepath.Join(base, "tree")
	mustGit(t, ctx, "", "clone", "--quiet", "--bare", origin, bare)
	mustGit(t, ctx, bare, "config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	mustGit(t, ctx, bare, "config", "user.name", "Someone Else")
	mustGit(t, ctx, bare, "config", "user.email", "someone@example.com")
	mustGit(t, ctx, bare, "config", "commit.gpgsign", "false")
	mustGit(t, ctx, bare, "config", "core.bare", "yes")
	mustGit(t, ctx, bare, "worktree", "add", "--quiet", tree, "main")
	tip := gitOut(t, origin, "rev-parse", "main")
	if _, _, err := runCgSplit(t, tree, "migrate", "names", "--apply"); err != nil {
		t.Fatal(err)
	}
	if gitOut(t, origin, "rev-parse", "main") == tip {
		t.Error("nothing landed at origin")
	}
}

// A workspace in a folder of its repository lands by its own settings.
func TestMigrateNamesApplyNestedWorkspace(t *testing.T) {
	repo, origin := applyWorkspace(t, "direct"+"-to-main")
	cgFakeGh(t)
	mustGit(t, context.Background(), repo, "rm", "--quiet", ".cg.json") // one at the top would be the workspace
	writeFile(t, repo, "vault/.cg.json", `{"type":"consigliere","worktree":{"landingStrategy":"pr","branchPrefix":"mine/"}}`)
	writeFile(t, repo, "vault/projects/Nested One/README.md", "x")
	commitAll(t, repo)
	mustGit(t, context.Background(), repo, "push", "--quiet")
	tip := gitOut(t, origin, "rev-parse", "main")
	if _, _, err := runCgSplit(t, filepath.Join(repo, "vault"), "migrate", "names", "--apply"); err != nil {
		t.Fatal(err)
	}
	if gitOut(t, origin, "rev-parse", "main") != tip {
		t.Error("pushed to main")
	}
	if got := gitOut(t, origin, "ls-tree", "-r", "--name-only", "mine/cg-rename-names", "vault/projects/"); got != "vault/projects/nested-one/README.md" {
		t.Errorf("the branch has %s", got)
	}
}

// A9: git's push hooks run.
func TestMigrateNamesApplyPushHook(t *testing.T) {
	repo, origin := applyWorkspace(t, "direct"+"-to-main")
	tip := gitOut(t, origin, "rev-parse", "main")
	writeFile(t, repo, ".git/hooks/pre-push", "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(filepath.Join(repo, ".git", "hooks", "pre-push"), 0o755); err != nil { //nolint:gosec // a hook has to be executable
		t.Fatal(err)
	}
	if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); exitCode(err) != cgerr.ExitPushFail || gitOut(t, origin, "rev-parse", "main") != tip {
		t.Errorf("err %v, code %d", err, exitCode(err))
	}
}

// A2, by pushing.
func TestMigrateNamesApplyPushes(t *testing.T) {
	repo, origin := applyWorkspace(t, "direct"+"-to-main")
	// origin is ahead: the rename is made on its tip.
	other := filepath.Join(filepath.Dir(repo), "other")
	mustGit(t, context.Background(), "", "clone", "--quiet", origin, other)
	writeFile(t, other, "areas/INDEX.md", "| Area | Tags |\n|---|---|\n| [Ops](Ops.md) | x |\n| new |\n")
	commitAll(t, other)
	mustGit(t, context.Background(), other, "push", "--quiet")
	out, _, err := runCgSplit(t, repo, "migrate", "names", "--apply")
	if err != nil {
		t.Fatal(err)
	}
	wantRenamed(t, origin, "main")
	if !strings.Contains(gitOut(t, origin, "show", "main:areas/INDEX.md"), "| new |") {
		t.Error("the other push is lost")
	}
	if a, b := gitOut(t, repo, "rev-parse", "HEAD"), gitOut(t, origin, "rev-parse", "main"); a != b {
		t.Errorf("the main checkout is at %s, origin at %s", a, b)
	}
	wantLines(t, out, "Commit: "+gitOut(t, origin, "rev-parse", "main")+"\n")
}

func TestMigrateNamesApplyRemoteFails(t *testing.T) {
	repo, origin := applyWorkspace(t, "direct"+"-to-main")
	tip := gitOut(t, repo, "rev-parse", "main")
	for url, code := range map[string]int{"https://127.0.0.1:1/x": cgerr.ExitRemote, origin + ".gone": cgerr.ExitUsage} {
		mustGit(t, context.Background(), repo, "remote", "set-url", "origin", url)
		if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); exitCode(err) != code {
			t.Errorf("%s: err %v, code %d, want %d", url, err, exitCode(err), code)
		}
	}
	mustGit(t, context.Background(), repo, "remote", "set-url", "origin", origin)
	if runtime.GOOS != "windows" {
		writeFile(t, origin, "hooks/pre-receive", "#!/bin/sh\nexit 1\n")
		if err := os.Chmod(filepath.Join(origin, "hooks", "pre-receive"), 0o755); err != nil { //nolint:gosec // a hook has to be executable
			t.Fatal(err)
		}
		if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); exitCode(err) != cgerr.ExitPushFail {
			t.Errorf("refused push: err %v, code %d", err, exitCode(err))
		}
	}
	if gitOut(t, repo, "rev-parse", "main") != tip || gitOut(t, origin, "rev-parse", "main") != tip {
		t.Error("main moved")
	}
}

// A2, through a pull request.
func TestMigrateNamesApplyPullRequest(t *testing.T) {
	repo, origin := applyWorkspace(t, "pr")
	argsFile := cgFakeGh(t)
	const branch = "session/cg-rename-names"
	before := snapshotDir(t, filepath.Join(repo, "projects"))
	tip := gitOut(t, origin, "rev-parse", "main")
	out, _, err := runCgSplit(t, repo, "migrate", "names", "--apply")
	if err != nil {
		t.Fatal(err)
	}
	wantRenamed(t, origin, branch)
	wantLines(t, out, "Opened a pull request that renames 1 project and 1 area to the new name rule.\n", "Pull request: https://example.com/pull/7\n",
		"The main checkout doesn't have the rename yet.",
		"Nothing is renamed until it is merged.")
	if strings.Contains(out, "git revert") {
		t.Error("says to revert a commit that isn't on the landing branch")
	}
	args, err := os.ReadFile(argsFile) //nolint:gosec // the test's own file
	if err != nil || !strings.Contains(string(args), "--base=main --head="+branch+" --title=Rename 1 project and 1 area to the new name rule --body=- project my-project") {
		t.Errorf("gh %s, %v", args, err)
	}
	assertUnchanged(t, filepath.Join(repo, "projects"), before)
	if gitOut(t, origin, "rev-parse", "main") != tip || gitOut(t, repo, "branch", "--list", branch) != "" {
		t.Error("main moved, or there is a local branch")
	}

	// The branch exists: on origin, then only here.
	head := gitOut(t, origin, "rev-parse", branch)
	refused := func(where string) {
		t.Helper()
		if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); exitCode(err) != cgerr.ExitUsage || !strings.Contains(err.Error(), where) {
			t.Errorf("err %v, code %d; want %q", err, exitCode(err), where)
		}
	}
	refused("on origin")
	if gitOut(t, origin, "rev-parse", branch) != head {
		t.Error("the branch was replaced")
	}
	mustGit(t, context.Background(), repo, "push", "--quiet", "origin", ":"+branch)
	mustGit(t, context.Background(), repo, "branch", branch)
	refused("exists here")
}

// A4: gh fails, so the pushed branch goes again and the next run works.
func TestMigrateNamesApplyPullRequestFails(t *testing.T) {
	repo, origin := applyWorkspace(t, "pr")
	cgFakeGh(t)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\n[ \"$2\" = view ] && { echo https://example.com/pull/1; exit 0; }\necho no >&2\nexit 1\n"), 0o755); err != nil { //nolint:gosec // test script
		t.Fatal(err)
	}
	path := os.Getenv("PATH")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+path)
	_, _, err := runCgSplit(t, repo, "migrate", "names", "--apply")
	if exitCode(err) != cgerr.ExitPushFail || !strings.Contains(err.Error(), "no; its branch was deleted again") {
		t.Errorf("err %v, code %d", err, exitCode(err))
	}
	if b := gitOut(t, origin, "branch", "--list"); b != "* main" {
		t.Errorf("origin has %s", b)
	}
	t.Setenv("PATH", path)
	if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); err != nil {
		t.Errorf("the next run: %v", err)
	}
}

// A7.
func TestMigrateNamesApplyWithoutGit(t *testing.T) {
	requireGit(t)
	ws := t.TempDir()
	writeFile(t, ws, ".cg.json", `{"type":"consigliere"}`)
	writeFile(t, ws, "projects/My Project/README.md", "x")
	for _, want := range []string{"isn't in git", "no commit yet"} {
		_, _, err := runCgSplit(t, ws, "migrate", "names", "--apply")
		if err == nil || exitCode(err) != uncoded || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), session.RenameDocs) {
			t.Errorf("err %v, want %q", err, want)
		}
		if _, err := os.Stat(filepath.Join(ws, "projects", "My Project", "README.md")); err != nil {
			t.Error(err)
		}
		mustGit(t, context.Background(), ws, "init", "--quiet")
	}
}

// A17: an item that is on the landing branch and in no checkout.
func TestMigrateNamesOnlyOnTheLandingBranch(t *testing.T) {
	repo, _ := applyWorkspace(t, "")
	mustGit(t, context.Background(), repo, "checkout", "--quiet", "-b", "other")
	mustGit(t, context.Background(), repo, "rm", "--quiet", "-r", "projects/My Project")
	commitAll(t, repo)
	out, _, err := runCgSplit(t, repo, "migrate", "names")
	if err != nil {
		t.Fatal(err)
	}
	wantLines(t, out, "project \"My Project\": rename to my-project\n  id: p-51e3\n", "  in: the landing branch main, and in no worktree\n  used by: not searched")
	if _, _, err = runCgSplit(t, repo, "migrate", "names", "--apply"); err != nil {
		t.Fatal(err)
	}
	wantRenamed(t, repo, "main")
}

// A19, A20.
func TestMigrateNamesApplyWithName(t *testing.T) {
	repo, _ := applyWorkspace(t, "")
	writeFile(t, repo, "projects/###/README.md", "x")
	commitAll(t, repo)
	out, _, err := runCgSplit(t, repo, "migrate", "names", "--apply", "--name", "p-51e3=mine")
	if err != nil {
		t.Fatal(err)
	}
	wantLines(t, out, "  project \"My Project\" is now mine\n", "\nNot renamed:\n  project p-", "    give it a name: cg migrate names --apply --name p-")
	i := strings.Index(out, "--name p-") + len("--name ")
	id := out[i : i+strings.IndexByte(out[i:], '=')]
	if out, _, err = runCgSplit(t, repo, "migrate", "names", "--apply", "--name", id+"=hashes"); err != nil {
		t.Fatal(err)
	}
	wantLines(t, out, "  project \"###\" is now hashes\n")
}

// S1, S3: nothing printed can act on a terminal, and no command has an old name.
func TestMigrateNamesApplyNeutralisesOutput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder name can't hold control characters on Windows")
	}
	repo, _ := applyWorkspace(t, "")
	writeFile(t, repo, "projects/e\x1b[2J\n$(id)/README.md", "x")
	writeFile(t, repo, "projects/\x1b#/README.md", "x")
	writeFile(t, repo, "projects/#\x1b/README.md", "x")
	commitAll(t, repo)
	out, errOut, err := runCgSplit(t, repo, "migrate", "names", "--apply")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out+errOut, "\x1b") {
		t.Errorf("raw name in the output: %q", out+errOut)
	}
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, "cg migrate") && strings.ContainsAny(l, "$#?") {
			t.Errorf("a command with a name in it: %q", l)
		}
	}
}

// aliasLanding makes the landing branch main an alias of trunk, which is checked out.
func aliasLanding(t *testing.T, repo string) {
	t.Helper()
	mustGit(t, context.Background(), repo, "branch", "-m", "main", "trunk")
	mustGit(t, context.Background(), repo, "symbolic-ref", "refs/heads/main", "refs/heads/trunk")
}

// #520: a rename lands on the branch that the landing branch is an alias of.
func TestMigrateNamesApplyOnAlias(t *testing.T) {
	for _, strategy := range []string{"", workspace.StrategyDirectToMain} {
		t.Run("strategy "+strategy, func(t *testing.T) {
			repo, origin := applyWorkspace(t, strategy)
			aliasLanding(t, repo)
			if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); err != nil {
				t.Fatal(err)
			}
			wantRenamed(t, repo, "HEAD")
			if origin != "" {
				wantRenamed(t, origin, "main")
			}
			if got := gitOut(t, repo, "status", "--porcelain"); got != "" {
				t.Errorf("status:\n%s", got)
			}
			if got := gitOut(t, repo, "symbolic-ref", "HEAD"); got != "refs/heads/trunk" {
				t.Errorf("HEAD is on %s", got)
			}
		})
	}
}

// #520: a file in the way counts in every checkout of that branch.
func TestMigrateNamesApplyOnAliasBlocked(t *testing.T) {
	ctx := context.Background()
	for _, strategy := range []string{"", workspace.StrategyDirectToMain} {
		t.Run("strategy "+strategy, func(t *testing.T) {
			repo, _ := applyWorkspace(t, strategy)
			aliasLanding(t, repo)
			mustGit(t, ctx, repo, "switch", "--quiet", "-c", "side")
			other := filepath.Join(filepath.Dir(repo), "other")
			mustGit(t, ctx, repo, "worktree", "add", "--quiet", other, "trunk")
			writeFile(t, other, "projects/mine/README.md", "kept\n")
			refs := gitOut(t, repo, "for-each-ref")
			_, _, err := runCgSplit(t, repo, "migrate", "names", "--apply", "--name", "p-51e3=mine")
			if exitCode(err) != cgerr.ExitLandingBlocked || !strings.Contains(err.Error(), "projects/mine/README.md") {
				t.Errorf("err %v, code %d", err, exitCode(err))
			}
			if gitOut(t, repo, "for-each-ref") != refs {
				t.Error("something moved")
			}
		})
	}
}

// #520: with an alias of a tag, nothing is renamed, whatever the strategy.
func TestMigrateNamesApplyOnAliasOfTag(t *testing.T) {
	for _, strategy := range []string{"", workspace.StrategyDirectToMain, workspace.StrategyPR} {
		t.Run("strategy "+strategy, func(t *testing.T) {
			if strategy == workspace.StrategyPR {
				cgFakeGh(t)
			}
			repo, _ := applyWorkspace(t, strategy)
			aliasLanding(t, repo)
			mustGit(t, context.Background(), repo, "tag", "v1")
			mustGit(t, context.Background(), repo, "symbolic-ref", "refs/heads/main", "refs/tags/v1")
			refs := gitOut(t, repo, "for-each-ref")
			_, _, err := runCgSplit(t, repo, "migrate", "names", "--apply")
			if exitCode(err) != cgerr.ExitUsage || !strings.Contains(err.Error(), "which is not a branch") {
				t.Errorf("err %v, code %d", err, exitCode(err))
			}
			if gitOut(t, repo, "for-each-ref") != refs || gitOut(t, repo, "status", "--porcelain") != "" {
				t.Error("something changed")
			}
		})
	}
}

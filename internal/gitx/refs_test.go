package gitx

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// The branches HEAD and origin/HEAD name are read by their full names, whatever tags
// are called like them.
func TestBranchNamesBesideTags(t *testing.T) {
	ctx, dir := initRepo(t)
	mustRun(t, ctx, dir, "update-ref", OriginRef("main"), "HEAD")
	mustRun(t, ctx, dir, "symbolic-ref", OriginRef("HEAD"), OriginRef("main"))
	for _, tag := range []string{"main", "origin/main", "heads/main"} {
		mustRun(t, ctx, dir, "tag", tag)
	}
	if b, err := HeadBranch(ctx, dir); err != nil || b != "main" {
		t.Errorf("HeadBranch = %q, %v", b, err)
	}
	if b := DefaultBranch(ctx, dir); b != "main" {
		t.Errorf("DefaultBranch = %q", b)
	}
}

func TestDefaultBranchFallsBack(t *testing.T) {
	ctx, dir := initRepo(t)
	if b := DefaultBranch(ctx, dir); b != "main" {
		t.Errorf("DefaultBranch = %q", b)
	}
}

func TestBranchNamesAreExact(t *testing.T) {
	const name = "x\u00a0"
	ctx, dir := initRepo(t)
	mustRun(t, ctx, dir, "switch", "--quiet", "-c", name)
	mustRun(t, ctx, dir, "update-ref", OriginRef(name), "HEAD")
	mustRun(t, ctx, dir, "symbolic-ref", OriginRef("HEAD"), OriginRef(name))
	if b, err := HeadBranch(ctx, dir); err != nil || b != name {
		t.Errorf("HeadBranch = %q, %v", b, err)
	}
	if b, err := RemoteHead(ctx, dir); err != nil || b != name {
		t.Errorf("RemoteHead = %q, %v", b, err)
	}
	list, err := WorktreeList(ctx, dir)
	if err != nil || len(list) != 1 || list[0].Branch != name || list[0].Misread {
		t.Errorf("WorktreeList = %+v, %v", list, err)
	}
	if err := branchUnused(ctx, dir, BranchRef(name)); err == nil {
		t.Error("the checked-out branch counts as unused")
	}
	if err := branchUnused(ctx, dir, BranchRef("x")); err != nil {
		t.Errorf("another branch counts as used: %v", err)
	}
}

func TestRefTip(t *testing.T) {
	ctx, dir := initRepo(t)
	at := mustRun(t, ctx, dir, "rev-parse", "HEAD")
	mustRun(t, ctx, dir, "symbolic-ref", "refs/heads/alias", "refs/heads/main")
	mustRun(t, ctx, dir, "tag", "refs/heads/tagged")
	for ref, want := range map[string]string{"refs/heads/main": at, "refs/heads/alias": at, "refs/heads/tagged": "", "refs/heads/none": ""} {
		if got, err := RefTip(ctx, dir, ref); err != nil || got != want {
			t.Errorf("RefTip(%s) = %q, %v, want %q", ref, got, err, want)
		}
		if got := RefExists(ctx, dir, ref); got != (want != "") {
			t.Errorf("RefExists(%s) = %v", ref, got)
		}
	}
	if got, err := RefTarget(ctx, dir, "refs/heads/alias"); err != nil || got != "refs/heads/main" {
		t.Errorf("RefTarget = %q", got)
	}
	if _, err := RefTip(context.Background(), dir, "refs/heads/a\nb"); err == nil {
		t.Error("a name with a line break was accepted")
	}
}

func TestHistoryErrorIsGitsOwn(t *testing.T) {
	ctx, dir := initRepo(t)
	_, err := LogOneline(ctx, dir, strings.Repeat("1", 40)+"..HEAD")
	if err == nil || strings.Contains(err.Error(), "hint:") || !strings.HasPrefix(err.Error(), "git log ") {
		t.Errorf("error = %v", err)
	}
	if _, err := LogOneline(ctx, dir, "HEAD"); err != nil {
		t.Error(err)
	}
}

// Both ways to tell give the same answer: git's own, and the one for a git that
// can't show a single step.
func TestHasNextStep(t *testing.T) {
	ctx, dir := initRepo(t)
	to := "refs/heads/main"
	for _, name := range []string{"1", "2", "3", "4", "5", "6", "7\u00a0"} {
		if _, err := Run(ctx, dir, "symbolic-ref", "refs/heads/"+name, to); err != nil {
			t.Fatal(err)
		}
		to = "refs/heads/" + name
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "refs", "heads", "damaged"), []byte("damaged\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"7\u00a0": true, "6": true, "1": true, "main": false, "damaged": false, "absent": false} {
		ref := "refs/heads/" + name
		if got, err := aliasFile(ctx, dir, ref); err != nil || got != want {
			t.Errorf("aliasFile(%s) = %v, %v, want %v", ref, got, err, want)
		}
		if got, err := hasNextStep(ctx, dir, ref); err != nil || got != want {
			t.Errorf("hasNextStep(%s) = %v, %v, want %v", ref, got, err, want)
		}
	}
	if err := os.Symlink("main", filepath.Join(dir, ".git", "refs", "heads", "linked")); err != nil {
		t.Logf("no links here: %v", err)
	} else if got, err := aliasFile(ctx, dir, "refs/heads/linked"); err != nil || !got {
		t.Errorf("aliasFile of a link = %v, %v", got, err)
	}
	if got, err := RefTarget(ctx, dir, "refs/heads/damaged"); err != nil || got != "refs/heads/damaged" {
		t.Errorf("RefTarget of a damaged ref = %q, %v", got, err)
	}
	ended, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := RefTarget(ended, dir, "refs/heads/main"); !errors.Is(err, context.Canceled) {
		t.Errorf("RefTarget after the end = %v", err)
	}
}

// An answer that isn't one of git's own tells nothing.
func TestHasNextStepWithoutAnAnswer(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for git is a shell script")
	}
	ctx, dir := initRepo(t)
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do [ \"$a\" = --no-recurse ] && exit 2; done\nexec '" + git + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if _, err := hasNextStep(ctx, dir, "refs/heads/main"); err == nil {
		t.Error("want an error")
	}
}

// Commits and their trees are read as they are recorded.
func TestCommitsAsRecorded(t *testing.T) {
	ctx, dir := initRepo(t)
	git := func(args ...string) string {
		t.Helper()
		out, err := Run(ctx, dir, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if err := os.WriteFile(filepath.Join(dir, "recorded.txt"), []byte("r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	empty := git("commit-tree", "-m", "shown", git("hash-object", "-t", "tree", "-w", "--stdin"))
	git("add", "recorded.txt")
	id := git("commit-tree", "-m", "recorded", git("write-tree"))
	git("replace", id, empty)
	got, err := ReadCommits(ctx, dir, []string{id})
	if err != nil || !strings.HasSuffix(string(got[id]), "\n\nrecorded\n") {
		t.Errorf("ReadCommits = %q, %v", got, err)
	}
	has := func(list []TreeEntry) bool {
		return slices.ContainsFunc(list, func(e TreeEntry) bool { return e.Path == "recorded.txt" })
	}
	list, err := ListTree(ctx, dir, id)
	if err != nil || !has(list) {
		t.Errorf("ListTree = %v, %v", list, err)
	}
	added, err := AddedFiles(ctx, dir, []string{id})
	if err != nil || !has(added) {
		t.Errorf("AddedFiles = %v, %v", added, err)
	}
	index := &TreeIndex{Dir: dir, File: filepath.Join(t.TempDir(), "index")}
	if err := index.Read(ctx, id); err != nil {
		t.Fatal(err)
	}
	tree, err := index.Edit(ctx, nil, nil)
	if list, lerr := ListTree(ctx, dir, tree); err != nil || lerr != nil || !has(list) {
		t.Errorf("TreeIndex = %v, %v, %v", list, err, lerr)
	}
}

func TestLocalBranch(t *testing.T) {
	ctx, dir := initRepo(t)
	mustRun(t, ctx, dir, "tag", "v1")
	for _, a := range [][2]string{
		{"one", "refs/heads/main"}, {"two", "refs/heads/one"}, {"dangling", "refs/heads/gone"}, {"tagged", "refs/tags/v1"},
	} {
		mustRun(t, ctx, dir, "symbolic-ref", "refs/heads/"+a[0], a[1])
	}
	for from, to := range map[string]string{"here": "there", "there": "here"} {
		if err := os.WriteFile(filepath.Join(dir, ".git", "refs", "heads", from), []byte("ref: refs/heads/"+to+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]string{"main": "main", "one": "main", "two": "main", "dangling": "gone", "none": "none"} {
		if got, err := LocalBranch(ctx, dir, name); err != nil || got != want {
			t.Errorf("LocalBranch(%s) = %q, %v, want %q", name, got, err, want)
		}
	}
	for name, says := range map[string]string{"tagged": "which is not a branch", "here": "can't tell which ref"} {
		if got, err := LocalBranch(ctx, dir, name); err == nil || !strings.Contains(err.Error(), says) {
			t.Errorf("LocalBranch(%s) = %q, %v, want an error with %q", name, got, err, says)
		}
	}
}

// Two spellings are one branch where the disk opens one file by both.
func TestSameBranch(t *testing.T) {
	ctx, dir := initRepo(t)
	const composed, decomposed = "caf\u00e9", "cafe\u0301"
	mustRun(t, ctx, dir, "branch", "other")
	mustRun(t, ctx, dir, "branch", composed)
	opens := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, ".git", "refs", "heads", name))
		return err == nil
	}
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"main", "main", true},
		{"gone", "gone", true},
		{"main", "other", false},
		{"", "main", false},
		{"Main", "main", opens("Main")},
		{composed, decomposed, opens(composed) && opens(decomposed)},
		{"Gone", "gone", false},
	} {
		if got, err := SameBranch(ctx, dir, c.a, c.b); err != nil || got != c.want {
			t.Errorf("SameBranch(%q, %q) = %v, %v, want %v", c.a, c.b, got, err, c.want)
		}
	}
}

// A file that can't be looked at is no answer.
func TestSameBranchCannotTell(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user can't look into")
	}
	ctx, dir := initRepo(t)
	mustRun(t, ctx, dir, "branch", "team/x")
	folder := filepath.Join(dir, ".git", "refs", "heads", "team")
	if err := os.Chmod(folder, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) }) //nolint:gosec // a folder
	if same, err := SameBranch(ctx, dir, "team/X", "team/x"); err == nil || same {
		t.Errorf("SameBranch = %v, %v, want an error", same, err)
	}
}

// Every worktree counts: one that got the branch by an alias of it, one that is
// rebasing it, by which name ever, and one whose folder is missing.
func TestUseOf(t *testing.T) {
	ctx, dir := initRepo(t)
	mustRun(t, ctx, dir, "commit", "--quiet", "--allow-empty", "-m", "two")
	mustRun(t, ctx, dir, "symbolic-ref", "refs/heads/alias", "refs/heads/main")
	mustRun(t, ctx, dir, "symbolic-ref", "refs/heads/dangling", "refs/tags/none")
	folder := t.TempDir()
	check := func(when string, at int, rebasing ...string) {
		t.Helper()
		use, err := UseOf(ctx, dir, "main")
		if err != nil {
			t.Fatal(err)
		}
		got := make([]string, 0, len(use.Rebasing))
		for _, r := range use.Rebasing {
			name := filepath.Base(r.Path)
			if r.Locked {
				name += ", locked"
			}
			got = append(got, name)
		}
		slices.Sort(got)
		if len(use.At) != at || !slices.Equal(got, rebasing) {
			t.Errorf("%s: %d worktrees and rebases in %q, want %d and %q", when, len(use.At), got, at, rebasing)
		}
	}
	rebase := func(at string, onto ...string) {
		t.Helper()
		if _, err := RunEnv(ctx, at, []string{"GIT_SEQUENCE_EDITOR=true"}, append([]string{"rebase", "-i", "--exec", "false", "HEAD~1"}, onto...)...); err == nil {
			t.Fatal("expected the rebase to stop")
		}
	}
	one, two := filepath.Join(folder, "one"), filepath.Join(folder, "two")
	check("one checkout", 1)
	mustRun(t, ctx, dir, "worktree", "add", "--quiet", one, "alias")
	mustRun(t, ctx, dir, "worktree", "add", "--quiet", two, "alias")
	check("three checkouts", 3)
	rebase(one, "alias")
	check("a rebase", 2, "one")
	rebase(two)
	check("two rebases", 1, "one", "two")
	mustRun(t, ctx, two, "checkout", "--quiet", "--ignore-other-worktrees", "main")
	check("back on the branch", 2, "one", "two")
	mustRun(t, ctx, two, "rebase", "--quit")
	mustRun(t, ctx, two, "switch", "--quiet", "--detach")
	mustRun(t, ctx, dir, "worktree", "lock", one)
	if err := os.RemoveAll(one); err != nil {
		t.Fatal(err)
	}
	check("a folder that is away", 1, "one, locked")
	mustRun(t, ctx, dir, "worktree", "unlock", one)
	mustRun(t, ctx, dir, "worktree", "prune")
	check("pruned", 1)
}

// A rebase that can't be told apart from one of the branch is an error, not "none".
func TestUseOfCannotTell(t *testing.T) {
	for name, c := range map[string]struct {
		recorded string // the name the rebase was started by; "" makes it unreadable
		fails    bool
	}{
		"unreadable":        {"", true},
		"a circle":          {"refs/heads/circle", true},
		"an alias of a tag": {"refs/heads/tagged", false},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, dir := initRepo(t)
			mustRun(t, ctx, dir, "symbolic-ref", "refs/heads/circle", "refs/heads/circle2")
			mustRun(t, ctx, dir, "symbolic-ref", "refs/heads/circle2", "refs/heads/circle")
			mustRun(t, ctx, dir, "symbolic-ref", "refs/heads/tagged", "refs/tags/v1")
			file := filepath.Join(dir, ".git", "rebase-merge", "head-name")
			folder := filepath.Dir(file)
			if c.recorded == "" {
				folder = file // a folder where the file should be
			}
			if err := os.MkdirAll(folder, 0o700); err != nil {
				t.Fatal(err)
			}
			if c.recorded != "" {
				if err := os.WriteFile(file, []byte(c.recorded+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if use, err := UseOf(ctx, dir, "main"); (err != nil) != c.fails || len(use.Rebasing) != 0 {
				t.Errorf("got %+v, %v; want an error: %v", use, err, c.fails)
			}
		})
	}
}

// What git left over of a worktree has no path, and git prunes it.
func TestUseOfLeftoverFolder(t *testing.T) {
	// The maintenance that git starts in the background after a commit prunes too.
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "maintenance.auto")
	t.Setenv("GIT_CONFIG_VALUE_0", "false")
	ctx, dir := initRepo(t)
	folder := filepath.Join(dir, ".git", "worktrees", "left")
	if err := os.MkdirAll(filepath.Join(folder, "rebase-merge"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "rebase-merge", "head-name"), []byte("refs/heads/main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	use, err := UseOf(ctx, dir, "main")
	if err != nil || len(use.Rebasing) != 1 || !use.Rebasing[0].Prunable {
		t.Fatalf("got %+v, %v; want one rebase, prunable", use, err)
	}
	mustRun(t, ctx, dir, "worktree", "prune")
	if use, err := UseOf(ctx, dir, "main"); err != nil || len(use.Rebasing) != 0 {
		t.Errorf("after git worktree prune: %+v, %v", use, err)
	}
}

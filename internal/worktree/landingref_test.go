package worktree

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// tagged is setupWorkspace with a second commit on the landing branch, and a tag at
// the first one: "main" on origin, or "origin/main" here.
func tagged(t *testing.T, remote bool) (ctx context.Context, root string) {
	t.Helper()
	ctx, root = setupWorkspace(t)
	if remote {
		mustGit(t, ctx, root, "push", "--quiet", "origin", "refs/heads/main:refs/tags/main")
	} else {
		mustGit(t, ctx, root, "tag", "origin/main")
	}
	commitFile(t, ctx, root, "second.txt", "2\n", "second")
	mustGit(t, ctx, root, "push", "--quiet", "origin", "refs/heads/main")
	return ctx, root
}

func onOrigin(t *testing.T, ctx context.Context, root, ref string) string {
	t.Helper()
	out, err := gitx.Run(ctx, root, "ls-remote", "origin", ref)
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range strings.Split(out, "\n") {
		if id, name, _ := strings.Cut(l, "\t"); name == ref {
			return id
		}
	}
	return ""
}

// mainTip reads the local main by its whole name.
func mainTip(t *testing.T, ctx context.Context, dir string) string {
	t.Helper()
	at, err := gitx.RefTip(ctx, dir, "refs/heads/main")
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func TestCreateAndListUseTheLandingBranch(t *testing.T) {
	for _, remote := range []bool{false, true} {
		t.Run(fmt.Sprintf("tag on origin %v", remote), func(t *testing.T) { createAndList(t, remote) })
	}
}

func createAndList(t *testing.T, remote bool) {
	ctx, root := tagged(t, remote)
	// Another clone lands, so the fetch has something to bring.
	other := filepath.Join(t.TempDir(), "other")
	url, err := gitx.RemoteURL(ctx, root, "origin")
	if err != nil {
		t.Fatal(err)
	}
	mustGit(t, ctx, "", "clone", "--quiet", "--branch=main", "--no-tags", url, other)
	mustGit(t, ctx, other, "config", "user.email", "test@example.com")
	mustGit(t, ctx, other, "config", "user.name", "Test")
	mustGit(t, ctx, other, "config", "commit.gpgsign", "false")
	mustGit(t, ctx, other, "switch", "--quiet", "-C", "main", "refs/remotes/origin/main")
	commitFile(t, ctx, other, "third.txt", "3\n", "third")
	mustGit(t, ctx, other, "push", "--quiet", "origin", "HEAD:refs/heads/main")

	opt := defaultOpts(root)
	wt, err := Create(ctx, "one", opt, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := headSHA(t, ctx, wt), headSHA(t, ctx, other); got != want {
		t.Errorf("the new branch starts at %s, want the landing branch's %s", got, want)
	}
	for key, want := range map[string]string{"remote": "origin", "merge": "refs/heads/main"} {
		if got, _ := gitx.Run(ctx, root, "config", "branch.session/one."+key); got != want {
			t.Errorf("branch.session/one.%s = %q, want %q", key, got, want)
		}
	}
	commitFile(t, ctx, wt, "work.txt", "w\n", "work")
	list, err := List(ctx, opt)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range list {
		if e.Slug == "one" && e.Ahead != 1 {
			t.Errorf("ahead = %d, want 1", e.Ahead)
		}
	}

	// Work that is only in the tag isn't on the landing branch.
	mustGit(t, ctx, root, "tag", "--force", "origin/main", "session/one")
	var log bytes.Buffer
	_, err = Create(ctx, "one", opt, &log)
	wantExit(t, err, cgerr.ExitDirty, &log)
	mustGit(t, ctx, root, "worktree", "remove", wt)
	_, err = Create(ctx, "one", opt, &log)
	wantExit(t, err, cgerr.ExitDirty, &log)
}

func TestLandUsesTheLandingBranch(t *testing.T) {
	for _, c := range []struct {
		name  string
		moved bool // the landing branch moves before the push
		out   bool // no worktree has it checked out
		tag   bool // the tag is on origin
	}{
		{name: "at once"},
		{name: "after a rejected push", moved: true},
		{name: "checked out nowhere", out: true},
		{name: "tag on origin", tag: true},
		{name: "tag on origin, after a rejected push", tag: true, moved: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, root := tagged(t, c.tag)
			tag := onOrigin(t, ctx, root, "refs/tags/main")
			wt := defaultOpts(root).Path("l")
			mustGit(t, ctx, root, "worktree", "add", "--quiet", "--no-track", "-b", "session/l", wt, "refs/remotes/origin/main")
			commitFile(t, ctx, wt, "work.txt", "w\n", "work")
			before := mainTip(t, ctx, root)
			if c.moved {
				commitFile(t, ctx, root, "third.txt", "3\n", "third")
				mustGit(t, ctx, root, "push", "--quiet", "origin", "refs/heads/main")
				before = mainTip(t, ctx, root)
			}
			if c.out {
				mustGit(t, ctx, root, "switch", "--quiet", "-c", "elsewhere")
			}
			var log bytes.Buffer
			res, err := Land(ctx, landOpts(wt), &log)
			if err != nil {
				t.Fatalf("%v\n%s", err, log.String())
			}
			if at := onOrigin(t, ctx, root, "refs/heads/main"); at != res.SHA || !gitx.IsAncestor(ctx, root, before, at) {
				t.Errorf("origin's main is at %s; landed %s on top of %s", at, res.SHA, before)
			}
			if at := mainTip(t, ctx, root); at != res.SHA {
				t.Errorf("the local main is at %s, want %s\n%s", at, res.SHA, log.String())
			}
			if at := onOrigin(t, ctx, root, "refs/tags/main"); at != tag {
				t.Errorf("the tag on origin moved from %s to %s", tag, at)
			}
			if !strings.Contains(log.String(), "is on origin/main") || strings.Contains(log.String(), "push rejected") != c.moved {
				t.Errorf("log = %s", log.String())
			}
		})
	}
}

// Without this clone's copy of the landing branch, a command stops only where it
// needs the copy, and never takes a tag for it.
func TestWithoutACopyOfTheLandingBranch(t *testing.T) {
	ctx, root := setupWorkspace(t)
	opt := defaultOpts(root)
	var log bytes.Buffer
	for _, slug := range []string{"paused", "ahead", "land"} {
		wt, err := Create(ctx, slug, opt, &log)
		if err != nil {
			t.Fatal(err)
		}
		if slug == "paused" {
			pauseIn(t, ctx, wt)
		} else {
			commitFile(t, ctx, wt, slug, "x\n", slug)
		}
		if slug != "land" {
			mustGit(t, ctx, root, "worktree", "remove", wt)
		}
	}
	mustGit(t, ctx, root, "config", "remote.origin.fetch", "+refs/heads/dev:refs/remotes/origin/dev")
	mustGit(t, ctx, root, "update-ref", "-d", "refs/remotes/origin/main")
	mustGit(t, ctx, root, "tag", "refs/remotes/origin/main", "session/ahead")
	before := onOrigin(t, ctx, root, "refs/heads/main")

	const says = "no copy of the landing branch main"
	_, err := Create(ctx, "new", opt, &log)
	wantExitMsg(t, err, cgerr.ExitUsage, says)
	wantExitMsg(t, err, cgerr.ExitUsage, "run `git -C "+session.ShellWord(root)+" remote set-branches --add origin main`")
	if gitx.RefExists(ctx, root, "refs/heads/session/new") {
		t.Error("a refused create made the branch")
	}
	_, err = Create(ctx, "ahead", opt, &log)
	wantExitMsg(t, err, cgerr.ExitUsage, says)
	_, err = Land(ctx, landOpts(opt.Path("land")), &log)
	wantExitMsg(t, err, cgerr.ExitUsage, says)
	mustGit(t, ctx, opt.Path("land"), "switch", "--quiet", "--detach")
	mustGit(t, ctx, root, "branch", "-D", "session/land")
	_, err = Land(ctx, landOpts(opt.Path("land")), &log)
	wantExitMsg(t, err, cgerr.ExitUsage, says)
	if gitx.RefExists(ctx, root, "refs/heads/session/land") {
		t.Error("a refused land made the branch")
	}
	if at := onOrigin(t, ctx, root, "refs/heads/main"); at != before {
		t.Error("a refused land pushed")
	}
	list, err := List(ctx, opt)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range list {
		if e.Ahead != -1 {
			t.Errorf("%s: ahead = %d, want unknown", e.Path, e.Ahead)
		}
	}

	if _, err := Create(ctx, "paused", opt, &log); err != nil {
		t.Errorf("attaching the paused branch: %v", err)
	}
	force := opt
	force.Force = true
	if _, err := Create(ctx, "ahead", force, &log); err != nil {
		t.Errorf("attaching with --force: %v", err)
	}

	// What the error says to run helps.
	mustGit(t, ctx, root, "remote", "set-branches", "--add", "origin", "main")
	if _, err := Create(ctx, "new", opt, &log); err != nil {
		t.Errorf("after the fix the error names: %v", err)
	}
	mustGit(t, ctx, root, "switch", "--quiet", "-c", "elsewhere")
	res, err := Land(ctx, landOpts(opt.Path("land")), &log)
	if err != nil {
		t.Fatalf("after the fix the error names: %v", err)
	}
	if at := mainTip(t, ctx, root); at != res.SHA {
		t.Errorf("the local main is at %s, want %s", at, res.SHA)
	}
}

// Every alias of the landing branch counts as the landing branch.
func TestRemoveKeepsAliasesOfTheLandingBranch(t *testing.T) {
	for _, landing := range []string{"main", "session/a", "top"} {
		for _, local := range []bool{false, true} {
			for _, force := range []bool{false, true} {
				ctx, root := setupWorkspace(t)
				mustGit(t, ctx, root, "symbolic-ref", "refs/heads/session/a", "refs/heads/main")
				mustGit(t, ctx, root, "symbolic-ref", "refs/heads/top", "refs/heads/session/a")
				opt := defaultOpts(root)
				opt.LandingBranch, opt.Local, opt.Force = landing, local, force
				err := Remove(ctx, "a", opt, &bytes.Buffer{})
				wantExitMsg(t, err, cgerr.ExitDirty, "is the landing branch")
				for _, ref := range []string{"refs/heads/session/a", "refs/heads/top"} {
					if got, err := gitx.RefTarget(ctx, root, ref); err != nil || got != "refs/heads/main" {
						t.Errorf("landing %s, local %v, force %v: %s leads to %s", landing, local, force, ref, got)
					}
				}
			}
		}
	}
}

// An alias that git can't follow to its end stays, whatever it leads to.
func TestRemoveKeepsAnAliasGitCannotFollow(t *testing.T) {
	for _, force := range []bool{false, true} {
		ctx, root := setupWorkspace(t)
		to := "refs/heads/main"
		for _, name := range []string{"1", "2", "3", "4", "5", "6", "session/a"} {
			mustGit(t, ctx, root, "symbolic-ref", "refs/heads/"+name, to)
			to = "refs/heads/" + name
		}
		opt := defaultOpts(root)
		opt.Force = force
		wantExitMsg(t, Remove(ctx, "a", opt, &bytes.Buffer{}), cgerr.ExitDirty, "can't tell which ref refs/heads/session/a leads to")
		got, err := os.ReadFile(filepath.Join(root, ".git", "refs", "heads", "session", "a"))
		if err != nil || string(got) != "ref: refs/heads/6\n" {
			t.Errorf("force %v: session/a is %q, %v", force, got, err)
		}
	}
}

// What has landed goes by the history the commits record.
func TestLandedByRecordedHistory(t *testing.T) {
	ctx, root := setupWorkspace(t)
	opt := defaultOpts(root)
	wt, err := Create(ctx, "h", opt, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	commitFile(t, ctx, wt, "work.txt", "w\n", "work")
	line := headSHA(t, ctx, root) + " " + headSHA(t, ctx, wt) + "\n"
	info := filepath.Join(root, ".git", "info")
	if err := os.MkdirAll(info, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(info, "grafts"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	_, err = Create(ctx, "h", opt, &log)
	wantExit(t, err, cgerr.ExitDirty, &log)
	list, err := List(ctx, opt)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range list {
		if e.Slug == "h" && e.Ahead != 1 {
			t.Errorf("ahead = %d, want 1", e.Ahead)
		}
	}
	wantKept(t, Remove(ctx, "h", opt, &log), wt)
}

// A branch is the one git names, to the last character.
func TestRemoveTakesTheBranchGitNames(t *testing.T) {
	const near, exact = "feat/x", "feat/x\u00a0"
	ctx, root := setupWorkspace(t)
	opt := defaultOpts(root)
	mustGit(t, ctx, root, "branch", near)
	path := opt.Path("x")
	mustGit(t, ctx, root, "worktree", "add", "--quiet", "-b", exact, path, "main")
	branch, err := CheckedOutBranch(ctx, root, path, "main")
	if err != nil || branch != exact {
		t.Fatalf("CheckedOutBranch = %q, %v, want %q", branch, err, exact)
	}
	if err := RemoveOn(ctx, "x", branch, opt, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if !gitx.RefExists(ctx, root, "refs/heads/"+near) || gitx.RefExists(ctx, root, "refs/heads/"+exact) {
		t.Error("want only the worktree's own branch removed")
	}
}

// prePush makes script the hook that git runs before a push from root.
func prePush(t *testing.T, ctx context.Context, root, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "pre-push"), []byte("#!/bin/sh\n"+script), 0o755); err != nil { //nolint:gosec // a hook
		t.Fatal(err)
	}
	mustGit(t, ctx, root, "config", "core.hooksPath", filepath.ToSlash(dir))
}

// another is a commit on top of origin's main that only origin's branch "next" has.
func another(t *testing.T, ctx context.Context, root string) string {
	t.Helper()
	main := onOrigin(t, ctx, root, "refs/heads/main")
	id, err := gitx.CommitTree(ctx, root, main+"^{tree}", main, "another")
	if err != nil {
		t.Fatal(err)
	}
	mustGit(t, ctx, root, "push", "--quiet", "origin", id+":refs/heads/next")
	return id
}

func originDir(t *testing.T, ctx context.Context, root string) string {
	t.Helper()
	dir, err := gitx.RemoteURL(ctx, root, "origin")
	if err != nil {
		t.Fatal(err)
	}
	return filepath.ToSlash(dir)
}

// The landing branch moves between the first fetch and the push.
func TestLandFetchesTheLandingBranchAgain(t *testing.T) {
	ctx, root := tagged(t, true)
	wt, err := Create(ctx, "l", defaultOpts(root), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	commitFile(t, ctx, wt, "work.txt", "w\n", "work")
	id, origin := another(t, ctx, root), originDir(t, ctx, root)
	mark := filepath.ToSlash(filepath.Join(t.TempDir(), "mark"))
	prePush(t, ctx, root, "[ -e '"+mark+"' ] || { : > '"+mark+"'; git --git-dir='"+origin+"' update-ref refs/heads/main "+id+"; }\n")
	var fetched []string
	saved := verifyFetch
	verifyFetch = func(ctx context.Context, dir, remote string, refspecs ...string) error {
		fetched = append(fetched, refspecs...)
		return saved(ctx, dir, remote, refspecs...)
	}
	t.Cleanup(func() { verifyFetch = saved })
	var log bytes.Buffer
	res, err := Land(ctx, landOpts(wt), &log)
	if err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	if at := onOrigin(t, ctx, root, "refs/heads/main"); at != res.SHA || !gitx.IsAncestor(ctx, root, id, at) {
		t.Errorf("origin's main is at %s; landed %s on top of %s", at, res.SHA, id)
	}
	if n := strings.Count(log.String(), "push rejected"); n != 1 {
		t.Errorf("%d rejected pushes, want 1:\n%s", n, log.String())
	}
	if len(fetched) != 1 || fetched[0] != "refs/heads/main" {
		t.Errorf("after the push, land fetched %v", fetched)
	}
	if got := landingWord("main"); got != "refs/heads/main" {
		t.Errorf("a printed command has %s", got)
	}
}

// The first fetch of a land brings the renames on the landing branch.
func TestLandFetchesRenames(t *testing.T) {
	for _, strategy := range []string{workspace.StrategyDirectToMain, workspace.StrategyPR} {
		t.Run(strategy, func(t *testing.T) {
			if strategy == workspace.StrategyPR {
				ghList(t, noPR)
			}
			r := newRenamed(t, strategy)
			before := r.git(r.root, "rev-parse", "refs/heads/main")
			r.commit(r.wt, "mine", map[string]string{"projects/Old One/a.md": "a\n"})
			r.rename(oldProject)
			r.git(r.root, "push", "--quiet", "origin", before+":refs/tags/main")
			r.git(r.root, "update-ref", "refs/remotes/origin/main", before)
			r.mustLand()
			r.has("projects/new-one/a.md", "a\n")
			if strings.Contains(r.log.String(), "push rejected") {
				t.Errorf("the first fetch didn't bring the landing branch:\n%s", r.log.String())
			}
		})
	}
}

// cg pushes the commit it checked, by its ID.
func TestPushesTheCommitByItsID(t *testing.T) {
	pushed := func(t *testing.T, ctx context.Context, root string) (check func(ref string)) {
		file := filepath.ToSlash(filepath.Join(t.TempDir(), "pushed"))
		prePush(t, ctx, root, "cat > '"+file+"'\n")
		return func(ref string) {
			t.Helper()
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			// What was given to git, the commit, the ref there, and what it was at.
			if f := strings.Fields(string(data)); len(f) != 4 || f[0] != f[1]+"^{commit}" || f[2] != ref || onOrigin(t, ctx, root, ref) != f[1] {
				t.Errorf("pushed %q", data)
			}
		}
	}
	t.Run("landing branch", func(t *testing.T) {
		r := newRenamed(t, workspace.StrategyDirectToMain)
		r.commit(r.wt, "mine", map[string]string{"notes/a.md": "a\n"})
		check := pushed(t, r.ctx, r.root)
		r.mustLand()
		check("refs/heads/main")
	})
	t.Run("pull request", func(t *testing.T) {
		ghList(t, noPR)
		r := newRenamed(t, workspace.StrategyPR)
		r.commit(r.wt, "mine", map[string]string{"projects/Old One/a.md": "a\n"})
		check := pushed(t, r.ctx, r.root)
		r.mustLand()
		check("refs/heads/session/s")
		r.rename(oldProject)
		r.mustLand()
		r.said("replacing its earlier commits")
		check("refs/heads/session/s")
	})
}

// What the landing branch has already goes by the history the commits record, also
// when the session's commits are put on top of it.
func TestLandKeepsCommitsByRecordedHistory(t *testing.T) {
	// withMine has git show the session's commit as part of the commit id.
	withMine := func(t *testing.T, ctx context.Context, root, id, mine string) {
		t.Helper()
		other, err := gitx.Run(ctx, root, "commit-tree", "-p", id+"^", "-p", mine, "-m", "shown", id+"^{tree}")
		if err != nil {
			t.Fatal(err)
		}
		mustGit(t, ctx, root, "replace", id, other)
	}
	t.Run("rebase", func(t *testing.T) {
		ctx, root := setupWorkspace(t)
		wt, err := Create(ctx, "h", defaultOpts(root), &bytes.Buffer{})
		if err != nil {
			t.Fatal(err)
		}
		commitFile(t, ctx, wt, "work.txt", "w\n", "work")
		id := another(t, ctx, root)
		mustGit(t, ctx, root, "--git-dir="+originDir(t, ctx, root), "update-ref", "refs/heads/main", id)
		withMine(t, ctx, root, id, headSHA(t, ctx, wt))
		var log bytes.Buffer
		if _, err := Land(ctx, landOpts(wt), &log); err != nil {
			t.Fatalf("%v\n%s", err, log.String())
		}
		mustGit(t, ctx, root, "cat-file", "-e", onOrigin(t, ctx, root, "refs/heads/main")+":work.txt")
	})
	t.Run("rename", func(t *testing.T) {
		r := newRenamed(t, workspace.StrategyLocal)
		r.commit(r.wt, "mine", map[string]string{"projects/Old One/a.md": "a\n"})
		r.rename(oldProject)
		withMine(t, r.ctx, r.root, r.git(r.root, "rev-parse", "refs/heads/main"), headSHA(t, r.ctx, r.wt))
		r.mustLand()
		r.has("projects/new-one/a.md", "a\n")
	})
	// alone has git show main's last commit without parents, with the files of shown.
	alone := func(r *renamed, shown string) {
		r.t.Helper()
		main := r.git(r.root, "rev-parse", "refs/heads/main")
		r.git(r.root, "replace", main, r.git(r.root, "commit-tree", "-m", "shown", shown+"^{tree}"))
	}
	t.Run("rename and a later commit", func(t *testing.T) {
		r := newRenamed(t, workspace.StrategyLocal)
		r.commit(r.wt, "mine", map[string]string{"projects/Old One/a.md": "a\n"})
		r.rename(oldProject)
		r.commit(r.root, "later", map[string]string{"notes/n.md": "a\nb\nC\n"})
		alone(r, "refs/heads/main^")
		r.mustLand()
		r.git(r.root, "replace", "-d", r.git(r.root, "for-each-ref", "--format=%(refname:lstrip=2)", "refs/replace"))
		r.has("projects/new-one/a.md", "a\n")
		r.has("notes/n.md", "a\nb\nC\n")
	})
	t.Run("the commit where the branch starts", func(t *testing.T) {
		r := newRenamed(t, workspace.StrategyLocal)
		start := r.git(r.root, "rev-parse", "refs/heads/main")
		r.commit(r.wt, "mine", map[string]string{"projects/Old One/a.md": "a\n"})
		r.commit(r.root, "later", map[string]string{"notes/n.md": "a\nb\nC\n"})
		r.git(r.root, "replace", start, r.git(r.root, "commit-tree", "-m", "shown", "refs/heads/main^{tree}"))
		r.rename(oldProject)
		r.mustLand()
		r.has("projects/new-one/a.md", "a\n")
		r.has("notes/n.md", "a\nb\nC\n")
	})
	t.Run("a newer item with the old name", func(t *testing.T) {
		r := newRenamed(t, workspace.StrategyLocal)
		r.rename(oldProject)
		r.commit(r.root, "newer", map[string]string{"projects/Old One/README.md": "# Newer\n"})
		r.git(r.wt, "merge", "--quiet", "--ff-only", "refs/heads/main")
		r.commit(r.wt, "mine", map[string]string{"projects/Old One/a.md": "a\n"})
		r.commit(r.root, "later", map[string]string{"notes/n.md": "a\nb\nC\n"})
		alone(r, "refs/heads/main")
		r.mustLand()
		r.has("projects/Old One/a.md", "a\n")
		r.asBefore()
	})
	t.Run("a rebase finished by hand", func(t *testing.T) {
		ghList(t, noPR)
		r := newRenamed(t, workspace.StrategyPR)
		r.commit(r.wt, "plan", map[string]string{"projects/Old One/plan.md": "MINE\n"})
		r.mustLand()
		r.commit(r.root, "theirs", map[string]string{"projects/Old One/plan.md": "THEIRS\n"})
		r.rename(oldProject)
		wantExit(t, r.land(), cgerr.ExitConflict, &r.log)
		r.write(r.wt, map[string]string{"projects/new-one/plan.md": "BOTH\n"})
		r.git(r.wt, "add", "projects/new-one/plan.md")
		r.git(r.wt, "-c", "core.editor=true", "rebase", "--continue")
		r.commit(r.root, "someone else", map[string]string{"notes/n.md": "a\nb\nC\n"})
		r.push()
		alone(r, "refs/heads/main")
		r.mustLand()
		r.has("projects/new-one/plan.md", "BOTH\n")
	})
}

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

// tip reads a ref by its whole name.
func tip(t *testing.T, ctx context.Context, dir, ref string) string {
	t.Helper()
	at, err := gitx.RefTip(ctx, dir, ref)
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
			before := tip(t, ctx, root, "refs/heads/main")
			if c.moved {
				commitFile(t, ctx, root, "third.txt", "3\n", "third")
				mustGit(t, ctx, root, "push", "--quiet", "origin", "refs/heads/main")
				before = tip(t, ctx, root, "refs/heads/main")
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
			if at := tip(t, ctx, root, "refs/heads/main"); at != res.SHA {
				t.Errorf("the local main is at %s, want %s\n%s", at, res.SHA, log.String())
			}
			if at := onOrigin(t, ctx, root, "refs/tags/main"); at != tag {
				t.Errorf("the tag on origin moved from %s to %s", tag, at)
			}
			if !strings.Contains(log.String(), "is on origin/main") {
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
	if at := tip(t, ctx, root, "refs/heads/main"); at != res.SHA {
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
		if got, err := gitx.Run(ctx, root, "symbolic-ref", "--no-recurse", "refs/heads/session/a"); err != nil || got != "refs/heads/6" {
			t.Errorf("force %v: session/a leads to %q, %v", force, got, err)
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

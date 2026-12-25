package gitx

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A push with a lease replaces only the commit that was looked at.
func TestPushWithALease(t *testing.T) {
	ctx, dir := initRepo(t)
	origin := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := Run(ctx, dir, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	git("init", "--quiet", "--bare", origin)
	git("remote", "add", "origin", origin)
	commit := func() string {
		return git("commit-tree", "-m", "x", "HEAD^{tree}")
	}
	git("commit", "--quiet", "--allow-empty", "-m", "a")
	first := git("rev-parse", "HEAD")
	git("push", "--quiet", "origin", "HEAD:refs/heads/s")
	theirs := commit()
	git("push", "--quiet", "--force", "origin", theirs+":refs/heads/s")
	git("commit", "--quiet", "--allow-empty", "--amend", "-m", "b")
	mine := git("rev-parse", "HEAD")
	if err := PushWith(ctx, dir, "origin", mine, "s", PushOptions{Lease: &first}); err == nil {
		t.Error("replaced a commit that came later")
	}
	if at, err := RemoteBranchCommit(ctx, dir, "origin", "s"); err != nil || at != theirs {
		t.Errorf("at %s, %v", at, err)
	}
	if err := PushWith(ctx, dir, "origin", mine, "s", PushOptions{Lease: &theirs}); err != nil {
		t.Error(err)
	}
	if at, err := RemoteBranchCommit(ctx, dir, "origin", "s"); err != nil || at != mine {
		t.Errorf("at %s, %v", at, err)
	}
}

// The commit with the ID is pushed, whatever git is set to show for it.
func TestPushSendsTheCommitWithTheID(t *testing.T) {
	ctx, dir := initRepo(t)
	origin := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := Run(ctx, dir, args...)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	git("init", "--quiet", "--bare", origin)
	git("remote", "add", "origin", origin)
	id := git("commit-tree", "-m", "this", "HEAD^{tree}")
	git("-c", "user.name=t", "-c", "user.email=t@example.com", "tag", "-a", "-m", "x", "--no-sign", "shown",
		git("commit-tree", "-m", "other", "HEAD^{tree}"))
	git("replace", "--force", id, "refs/tags/shown")
	if err := Push(ctx, dir, "origin", id, "s"); err != nil {
		t.Fatal(err)
	}
	if at, err := RemoteBranchCommit(ctx, dir, "origin", "s"); err != nil || at != id {
		t.Errorf("at %s, %v; want %s", at, err, id)
	}
}

// A name with a space, or one git would quote, is one name.
func TestConflictedFiles(t *testing.T) {
	ctx, dir := initRepo(t)
	const name = "a b \u00e9.md"
	run := func(args ...string) {
		t.Helper()
		if _, err := Run(ctx, dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	commit := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		run("add", "--", name)
		run("commit", "--quiet", "-m", text)
	}
	commit("start\n")
	run("branch", "other")
	commit("one\n")
	run("branch", "one")
	run("checkout", "--quiet", "other")
	commit("two\n")
	if got, err := ConflictedFiles(ctx, dir); err != nil || got != nil {
		t.Errorf("before: %q, %v", got, err)
	}
	if err := Rebase(ctx, dir, "one"); err == nil {
		t.Fatal("no conflict")
	}
	if got, err := ConflictedFiles(ctx, dir); err != nil || !slices.Equal(got, []string{name}) {
		t.Errorf("%q, %v", got, err)
	}
}

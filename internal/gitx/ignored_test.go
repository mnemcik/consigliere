package gitx

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

func put(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, n := range names {
		p := filepath.Join(root, filepath.FromSlash(n))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("*\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func ignoredRepo(t *testing.T) (ctx context.Context, dir string) {
	t.Helper()
	if !Available() {
		t.Skip("git not available on PATH")
	}
	ctx, dir = context.Background(), t.TempDir()
	put(t, dir, "src/tracked", "mixed/sub/tracked")
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"add", "."},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--quiet", "--no-gpg-sign", "-m", "init"},
	} {
		if _, err := RunClean(ctx, dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "info", "exclude"), []byte("*.env\nbuild/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return ctx, dir
}

// B12: a folder with nothing but ignored files is one path, the topmost one.
func TestWorktreeIgnoredGroups(t *testing.T) {
	ctx, dir := ignoredRepo(t)
	put(t, dir,
		"a.env", "build/x/y", "src/b.env", "src/build/z", // as git lists them
		"cache/.gitignore", "cache/v/one", "cache/v/two", // ignores its own contents
		"src/deep/er/c.env", "src/deep/d.env", // no rule matches the folder
		"mixed/sub/e.env", "mixed/only/f.env", // tracked files beside
		"open/new", "open/g.env", "open/in/h.env") // an untracked file beside
	before, err := os.Stat(filepath.Join(dir, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	// Makes git status want to refresh the index.
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(dir, "src", "tracked"), past, past); err != nil {
		t.Fatal(err)
	}
	got, err := WorktreeIgnored(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got.Paths)
	want := []string{"a.env", "build/", "cache/", "mixed/only/", "mixed/sub/e.env", "open/g.env", "open/in/", "src/b.env", "src/build/", "src/deep/"}
	if !slices.Equal(got.Paths, want) {
		t.Errorf("got  %q\nwant %q", got.Paths, want)
	}
	if got.Submodule != "" {
		t.Errorf("submodule = %q", got.Submodule)
	}
	if after, err := os.Stat(filepath.Join(dir, ".git", "index")); err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("the index was written (%v)", err)
	}
}

// git never reports a .git entry below the top level, so a repository there, or what
// is left of one, is listed by cg.
func TestWorktreeIgnoredNestedGit(t *testing.T) {
	ctx, dir := ignoredRepo(t)
	if _, err := RunClean(ctx, dir, "init", "--quiet", "src"); err != nil { // beside a tracked file
		t.Fatal(err)
	}
	put(t, dir, "odd/.git/note", "file/.git", "file/a.env", "build/in/.git/HEAD", "mixed/sub/deep/.git/note")
	if _, err := RunClean(ctx, dir, "init", "--quiet", "untracked"); err != nil { // git reports only the folder
		t.Fatal(err)
	}
	put(t, dir, "untracked/new", "untracked/b.env")
	got, err := WorktreeIgnored(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got.Paths)
	want := []string{"build/", "file/", "mixed/sub/deep/", "odd/", "src/.git/", "untracked/"}
	if !slices.Equal(got.Paths, want) {
		t.Errorf("got  %q\nwant %q", got.Paths, want)
	}
}

// A folder that was deleted since its parent was read has nothing to list.
func TestNestedGitGone(t *testing.T) {
	dir := t.TempDir()
	if got, err := nestedGit(dir, "gone", nil); err != nil || got != nil {
		t.Errorf("got %q, %v", got, err)
	}
	if _, err := nestedGit(filepath.Join(dir, "gone"), "", nil); err == nil {
		t.Error("a missing worktree lists nothing without an error")
	}
}

// An ignored folder doesn't hide another one whose name differs only in case, on a
// disk that has both.
func TestWorktreeIgnoredNestedGitOtherCase(t *testing.T) {
	saved := foldsCase
	foldsCase = true
	t.Cleanup(func() { foldsCase = saved })
	ctx, dir := ignoredRepo(t)
	put(t, dir, "build/x")
	if _, err := os.Lstat(filepath.Join(dir, "Build")); err == nil {
		t.Skip("this disk ignores case")
	}
	put(t, dir, "Build/tracked", "Build/.git/note")
	if _, err := RunClean(ctx, dir, "-c", "core.ignorecase=false", "add", "Build/tracked"); err != nil {
		t.Fatal(err)
	}
	got, err := WorktreeIgnored(ctx, dir)
	if err != nil || !slices.Contains(got.Paths, "Build/.git/") {
		t.Errorf("got %q, %v", got.Paths, err)
	}
}

// The listing is about the repository at dir, also when the environment names another.
func TestWorktreeIgnoredOtherRepository(t *testing.T) {
	ctx, dir := ignoredRepo(t)
	put(t, dir, "a.env")
	_, other := ignoredRepo(t)
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(other, "none"))
	got, err := WorktreeIgnored(ctx, dir)
	if err != nil || !slices.Equal(got.Paths, []string{"a.env"}) || len(got.Uncommitted) > 0 {
		t.Errorf("got %+v, %v", got, err)
	}
}

// Only the worktree's own .git is left out at the top level.
func TestWorktreeIgnoredTopLevelOtherCase(t *testing.T) {
	ctx, dir := ignoredRepo(t)
	if _, err := os.Lstat(filepath.Join(dir, ".GIT")); err == nil {
		t.Skip("this disk ignores case")
	}
	put(t, dir, ".GIT/note")
	if _, err := RunClean(ctx, dir, "config", "core.ignorecase", "true"); err != nil {
		t.Fatal(err)
	}
	got, err := WorktreeIgnored(ctx, dir)
	if err != nil || !slices.Equal(got.Paths, []string{".GIT/"}) {
		t.Errorf("got %q, %v", got.Paths, err)
	}
}

// The listing starts no program that the repository's config names.
func TestWorktreeIgnoredNoMonitor(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script")
	}
	ctx, dir := ignoredRepo(t)
	ran := filepath.Join(t.TempDir(), "ran")
	monitor := filepath.Join(t.TempDir(), "monitor")
	if err := os.WriteFile(monitor, []byte("#!/bin/sh\n: >'"+ran+"'\nexit 1\n"), 0o700); err != nil { //nolint:gosec // a script
		t.Fatal(err)
	}
	if _, err := RunClean(ctx, dir, "config", "core.fsmonitor", monitor); err != nil {
		t.Fatal(err)
	}
	if _, err := StatusPorcelain(ctx, dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(ran); err != nil {
		t.Fatalf("a plain git status didn't start it: %v", err)
	}
	if _, err := WorktreeIgnored(ctx, dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the listing started the file monitor")
	}
}

// git skips a folder it can't read; cg doesn't say then that it listed everything.
// One that is ignored as a whole is listed.
func TestWorktreeIgnoredUnreadable(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("permissions don't stop reading here")
	}
	ctx, dir := ignoredRepo(t)
	put(t, dir, "build/x", "shut/a.env")
	lock := func(name string) {
		p := filepath.Join(dir, name)
		if err := os.Chmod(p, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(p, 0o700) }) //nolint:gosec // a folder needs x to be deleted
	}
	lock("build")
	if got, err := WorktreeIgnored(ctx, dir); err != nil || !slices.Contains(got.Paths, "build/") {
		t.Errorf("ignored folder: %q, %v", got.Paths, err)
	}
	lock("shut")
	if got, err := WorktreeIgnored(ctx, dir); err == nil {
		t.Errorf("other folder: %q, want an error", got.Paths)
	}
}

// A folder that isn't a worktree's own top level gets no answer.
func TestWorktreeIgnoredNeedsTopLevel(t *testing.T) {
	ctx, dir := ignoredRepo(t)
	if got, err := WorktreeIgnored(ctx, filepath.Join(dir, "src")); err == nil {
		t.Errorf("got %v, want an error", got)
	}
}

func TestWorktreeIgnoredSubmodule(t *testing.T) {
	ctx, dir := ignoredRepo(t)
	head, err := RevParse(ctx, dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RunClean(ctx, dir, "update-index", "--add", "--cacheinfo", "160000,"+head+",lib/sub"); err != nil {
		t.Fatal(err)
	}
	check := func(want bool, when string) {
		t.Helper()
		got, err := WorktreeIgnored(ctx, dir)
		if err != nil || (got.Submodule != "") != want {
			t.Errorf("%s: submodule = %q, %v", when, got.Submodule, err)
		}
	}
	check(false, "no folder")
	if err := os.MkdirAll(filepath.Join(dir, "lib", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	check(false, "empty folder")
	put(t, dir, "lib/sub/file")
	check(true, "folder with a file")
	if err := os.RemoveAll(filepath.Join(dir, "lib", "sub")); err != nil {
		t.Fatal(err)
	}
	put(t, dir, ".git/modules/sub/HEAD")
	check(true, "own submodule repository")
}

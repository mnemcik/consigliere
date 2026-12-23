package gitx

import (
	"context"
	"os"
	"path/filepath"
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

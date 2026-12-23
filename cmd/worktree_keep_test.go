package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
)

// keepFixture is an outside repository whose ignore rules (info/exclude,
// shared by its worktrees) ignore build/ and *.env, a worktree "one" of it
// created with cg, and a holding root for the test.
func keepFixture(t *testing.T) (repo, wt, kept string) {
	t.Helper()
	repo, _ = outsideRepo(t)
	if err := os.WriteFile(filepath.Join(repo, ".git", "info", "exclude"), []byte("build/\n*.env\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	kept = filepath.Join(t.TempDir(), "kept-worktree-files")
	setKeptRoot(t, func() (string, error) { return kept, nil })
	out, err := runCg(t, t.TempDir(), "worktree", "create", "--repo", repo, "one")
	if err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	return repo, strings.TrimSpace(lastLine(out)), kept
}

func setKeptRoot(t *testing.T, f func() (string, error)) {
	t.Helper()
	prev := keptFilesRoot
	keptFilesRoot = f
	t.Cleanup(func() { keptFilesRoot = prev })
}

func writeKeepFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func exitCode(err error) int {
	var coded interface{ ExitCode() int }
	if errors.As(err, &coded) {
		return coded.ExitCode()
	}
	return -1
}

// C14 of the spec for #434: --keep-ignored is --check-ignored under its old name.
// It says so, takes --discard, makes no holding folder, and its refusal says that
// the worktree is kept and what updates the wrap skill.
func TestWorktreeRemoveKeepIgnored(t *testing.T) {
	repo, wt, kept := keepFixture(t)
	writeKeepFile(t, filepath.Join(wt, "a.env"), "1")
	writeKeepFile(t, filepath.Join(wt, "build", "out"), "1")
	remove := func(args ...string) (stdout, stderr string, err error) {
		return runCgSplit(t, t.TempDir(), append(append([]string{"worktree", "remove", "--repo", repo}, args...), "--", "one")...)
	}
	const old, sync = "--keep-ignored is deprecated", "cg sync updates the wrap skill"

	stdout, stderr, err := remove("--keep-ignored", "--discard", "build")
	if exitCode(err) != cgerr.ExitDirty || !strings.HasPrefix(err.Error(), "undecided ignored files in worktree") || stdout != "" {
		t.Errorf("%v\nstdout %q", err, stdout)
	}
	for _, want := range []string{old, "undecided\ta.env\t", "the worktree is kept", sync} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr)
		}
	}
	for _, f := range []string{"a.env", filepath.Join("build", "out")} {
		if _, err := os.Stat(filepath.Join(wt, f)); err != nil {
			t.Error(err)
		}
	}
	// The current spelling refuses the same way and mentions neither.
	if _, stderr, err = remove("--check-ignored"); exitCode(err) != cgerr.ExitDirty || strings.Contains(stderr, old) || strings.Contains(stderr, sync) {
		t.Errorf("--check-ignored: %v\n%s", err, stderr)
	}

	stdout, stderr, err = remove("--keep-ignored", "--discard", "build", "--discard", "a.env")
	if err != nil || stdout != "" || !strings.Contains(stderr, old) || strings.Contains(stderr, sync) {
		t.Errorf("%v\nstdout %q\nstderr %q", err, stdout, stderr)
	}
	if _, err := os.Lstat(wt); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("worktree still there: %v", err)
	}
	if _, err := os.Lstat(kept); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a holding folder was made: %v", err)
	}
}

// With only an unlanded branch left there is no worktree to call kept.
func TestWorktreeRemoveKeepIgnoredBranchOnly(t *testing.T) {
	repo, wt, _ := keepFixture(t)
	ctx := context.Background()
	for _, args := range [][]string{
		{"-C", wt, "commit", "--quiet", "--allow-empty", "-m", "later"},
		{"worktree", "remove", wt},
	} {
		if _, err := gitx.RunClean(ctx, repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	writeKeepFile(t, filepath.Join(wt, "a.txt"), "a folder that isn't a worktree")
	_, stderr, err := runCgSplit(t, t.TempDir(), "worktree", "remove", "--repo", repo, "--keep-ignored", "one")
	if exitCode(err) != cgerr.ExitDirty || strings.Contains(stderr, "is kept") || !strings.Contains(stderr, "cg sync updates") {
		t.Errorf("%v\n%s", err, stderr)
	}
}

// C16: every cg worktree create and remove run still deletes the holding folders
// of an earlier cg whose name's time is more than 14 days old, and only those.
func TestWorktreeKeptRetention(t *testing.T) {
	repo, _ := outsideRepo(t)
	kept := t.TempDir()
	setKeptRoot(t, func() (string, error) { return kept, nil })
	folder := func(days int, slug string) string {
		return time.Now().UTC().AddDate(0, 0, days).Format("20060102T150405Z") + "-repo--" + slug
	}
	old := folder(-15, "old")
	fresh := folder(-13, "fresh")

	for _, args := range [][]string{
		{"worktree", "create", "--repo", repo, "one"},
		{"worktree", "remove", "--repo", repo, "one"},
	} {
		for _, d := range []string{old, fresh, "other"} {
			writeKeepFile(t, filepath.Join(kept, d, "f"), "x")
		}
		if out, err := runCg(t, t.TempDir(), args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		if _, err := os.Lstat(filepath.Join(kept, old)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%v left the expired folder: %v", args[1], err)
		}
		for _, d := range []string{fresh, "other"} {
			if _, err := os.Lstat(filepath.Join(kept, d)); err != nil {
				t.Errorf("%v touched %s: %v", args[1], d, err)
			}
		}
	}
}

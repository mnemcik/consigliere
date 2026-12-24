package cmd

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/mnemcik/consigliere/internal/gitx"
)

// B1: one line per path on stdout, from anywhere, also inside the worktree; notes
// go to stderr.
func TestWorktreeIgnored(t *testing.T) {
	repo, wt, _ := keepFixture(t)
	// It asks nothing about the landing branch.
	if _, err := gitx.RunClean(t.Context(), repo, "remote", "set-head", "origin", "--delete"); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, err := runCgSplit(t, t.TempDir(), "worktree", "ignored", "--repo", repo, "--", "one")
	if err != nil || stdout != "" || stderr != "" {
		t.Fatalf("nothing ignored: %v, stdout %q, stderr %q", err, stdout, stderr)
	}
	writeKeepFile(t, filepath.Join(repo, "same.env"), "1")
	writeKeepFile(t, filepath.Join(wt, "same.env"), "1")
	writeKeepFile(t, filepath.Join(wt, "build", "out"), "1")
	writeKeepFile(t, filepath.Join(wt, "uncommitted"), "1")
	if _, err := gitx.RunClean(t.Context(), repo, "worktree", "lock", wt); err != nil {
		t.Fatal(err)
	}
	want := "undecided\tbuild/\tundecided in it: out\nidentical\tsame.env\tthe main checkout has the same\n"
	for _, tc := range []struct {
		dir  string
		args []string
	}{
		{t.TempDir(), []string{"worktree", "ignored", "--repo", repo, "--", "one"}},
		{wt, []string{"worktree", "ignored", "one"}},
	} {
		stdout, stderr, err := runCgSplit(t, tc.dir, tc.args...)
		if err != nil || stdout != want || !strings.HasPrefix(stderr, "note: the worktree is locked") {
			t.Errorf("%v: %v\nstdout %q\nwant   %q\nstderr %q", tc.args, err, stdout, want, stderr)
		}
	}
	if _, _, err := runCgSplit(t, repo, "worktree", "ignored", "two"); exitCode(err) != 1 {
		t.Errorf("no such worktree: %v", err)
	}
}

// A GIT_DIR of the caller's doesn't send the list, or the removal that checks it,
// to another repository.
func TestWorktreeIgnoredOtherGitDir(t *testing.T) {
	repo, wt, _ := keepFixture(t)
	writeKeepFile(t, filepath.Join(wt, "b.env"), "1")
	other := t.TempDir()
	if _, err := gitx.RunClean(t.Context(), other, "init", "--quiet"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	stdout, _, err := runCgSplit(t, t.TempDir(), "worktree", "ignored", "--repo", repo, "--", "one")
	if err != nil || !strings.HasPrefix(stdout, "undecided\tb.env\t") {
		t.Errorf("ignored: %v, stdout %q", err, stdout)
	}
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	_, stderr, err := runCgSplit(t, t.TempDir(), "worktree", "remove", "--force", "--check-ignored", "--repo", repo, "--", "one")
	if exitCode(err) != 2 || !strings.Contains(stderr, "undecided\tb.env\t") {
		t.Errorf("remove: %v, stderr %q", err, stderr)
	}
}

// An ignore rule that only the environment carries hides no file from the check.
func TestWorktreeRemoveCheckIgnoredEnvRule(t *testing.T) {
	repo, wt, _ := keepFixture(t)
	writeKeepFile(t, filepath.Join(wt, "a.secret"), "1")
	rules := filepath.Join(t.TempDir(), "rules")
	writeKeepFile(t, rules, "*.secret\n")
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.excludesFile")
	t.Setenv("GIT_CONFIG_VALUE_0", rules)
	_, stderr, err := runCgSplit(t, t.TempDir(), "worktree", "remove", "--check-ignored", "--repo", repo, "--", "one")
	if exitCode(err) != 2 || !strings.Contains(stderr, "undecided\ta.secret\t") {
		t.Errorf("%v, stderr %q", err, stderr)
	}
	if _, err := os.Stat(filepath.Join(wt, "a.secret")); err != nil {
		t.Error(err)
	}
}

// B1: a note on stderr says that a submodule makes the check refuse.
func TestWorktreeIgnoredSubmoduleNote(t *testing.T) {
	repo, wt, _ := keepFixture(t)
	head, err := gitx.RevParse(t.Context(), wt, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gitx.RunClean(t.Context(), wt, "update-index", "--add", "--cacheinfo", "160000,"+head+",lib/sub"); err != nil {
		t.Fatal(err)
	}
	writeKeepFile(t, filepath.Join(wt, "lib", "sub", "file"), "1")
	stdout, stderr, err := runCgSplit(t, t.TempDir(), "worktree", "ignored", "--repo", repo, "--", "one")
	want := "note: git doesn't list ignored files in submodules, so cg worktree remove --check-ignored refuses the worktree: submodule lib/sub has files\n"
	if err != nil || stdout != "" || stderr != want {
		t.Errorf("%v, stdout %q, stderr %q", err, stdout, stderr)
	}
}

// A note names the changed files that git was told not to report, also with a GIT_DIR
// of the caller's, and the removal refuses for them.
func TestWorktreeIgnoredHiddenEdit(t *testing.T) {
	repo, wt, _ := keepFixture(t)
	writeKeepFile(t, filepath.Join(wt, "settings"), "1\n")
	writeKeepFile(t, filepath.Join(wt, "build", "out"), "1")
	for _, args := range [][]string{
		{"add", "settings"},
		{"commit", "--quiet", "-m", "settings"},
		{"push", "--quiet", "origin", "HEAD:master"},
		{"update-index", "--skip-worktree", "settings"},
	} {
		if _, err := gitx.RunClean(t.Context(), wt, args...); err != nil {
			t.Fatal(err)
		}
	}
	list := []string{"worktree", "ignored", "--repo", repo, "--", "one"}
	before, stderr, err := runCgSplit(t, t.TempDir(), list...)
	if err != nil || stderr != "" {
		t.Fatalf("no edit: %v, stderr %q", err, stderr)
	}
	writeKeepFile(t, filepath.Join(wt, "settings"), "2\n")
	other := t.TempDir()
	if _, err := gitx.RunClean(t.Context(), other, "init", "--quiet"); err != nil {
		t.Fatal(err)
	}
	const note = "note: git was told not to report changes in these changed files, so cg worktree remove refuses the worktree:\n  settings\n"
	for _, gitDir := range []string{"", filepath.Join(other, ".git")} {
		if gitDir != "" {
			t.Setenv("GIT_DIR", gitDir)
		}
		stdout, stderr, err := runCgSplit(t, t.TempDir(), list...)
		if err != nil || stdout != before || stderr != note {
			t.Errorf("GIT_DIR %q: %v\nstdout %q\nwant   %q\nstderr %q", gitDir, err, stdout, before, stderr)
		}
		if gitDir != "" { // the command before took it out of the environment
			t.Setenv("GIT_DIR", gitDir)
		}
		_, stderr, err = runCgSplit(t, t.TempDir(), "worktree", "remove", "--check-ignored", "--discard", "build", "--repo", repo, "--", "one")
		if exitCode(err) != 2 || !strings.Contains(stderr, "told not to report:\nsettings\n") {
			t.Errorf("GIT_DIR %q: remove: %v, stderr %q", gitDir, err, stderr)
		}
	}
	if got, err := os.ReadFile(filepath.Join(wt, "settings")); err != nil || string(got) != "2\n" { //nolint:gosec // the test's own file
		t.Errorf("the edit is now %q, %v", got, err)
	}
}

// failWriter fails like a full disk.
type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("disk full") }

func TestWorktreeIgnoredWriteFails(t *testing.T) {
	repo, wt, _ := keepFixture(t)
	writeKeepFile(t, filepath.Join(wt, "b.env"), "1")
	worktreeRepo = repo
	t.Cleanup(func() { worktreeRepo = "" })
	cmd := &cobra.Command{}
	cmd.SetContext(t.Context())
	cmd.SetOut(failWriter{})
	if err := runWorktreeIgnored(cmd, []string{"one"}); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Errorf("stdout: %v", err)
	}
	if _, err := gitx.RunClean(t.Context(), repo, "worktree", "lock", wt); err != nil {
		t.Fatal(err)
	}
	cmd.SetOut(io.Discard)
	cmd.SetErr(failWriter{})
	if err := runWorktreeIgnored(cmd, []string{"one"}); err == nil || !strings.Contains(err.Error(), "disk full") {
		t.Errorf("stderr: %v", err)
	}
}

// B6, B13: the flags reach the check, and wrong combinations are usage errors.
func TestWorktreeRemoveCheckIgnoredFlags(t *testing.T) {
	repo, wt, _ := keepFixture(t)
	writeKeepFile(t, filepath.Join(wt, "a,b.env"), "1")
	writeKeepFile(t, filepath.Join(wt, "build", "out"), "1")
	remove := func(args ...string) (stdout, stderr string, err error) {
		return runCgSplit(t, t.TempDir(), append(append([]string{"worktree", "remove", "--repo", repo}, args...), "--", "one")...)
	}
	for _, args := range [][]string{{"--discard", "build"}, {"--check-ignored", "--keep-ignored"}, {"--check-ignored", "--keep-ignored", "--discard", "build"}} {
		if _, _, err := remove(args...); exitCode(err) != 1 {
			t.Errorf("%v: %v, want exit 1", args, err)
		}
	}
	stdout, stderr, err := remove("--check-ignored", "--discard", "build")
	if exitCode(err) != 2 || !strings.HasPrefix(err.Error(), "undecided ignored files in worktree") || stdout != "" || !strings.Contains(stderr, "undecided\ta,b.env\t") {
		t.Errorf("%v\nstdout %q\nstderr %q", err, stdout, stderr)
	}
	if _, err := os.Stat(filepath.Join(wt, "build", "out")); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, err = remove("--check-ignored", "--discard", "build", "--discard", "a,b.env")
	if err != nil || stdout != "" || !strings.Contains(stderr, "  a,b.env: named with --discard\n") {
		t.Errorf("%v\nstdout %q\nstderr %q", err, stdout, stderr)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("the worktree is still there: %v", err)
	}
}

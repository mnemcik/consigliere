package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/keptfiles"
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

func holdingFolders(t *testing.T, kept string) []string {
	t.Helper()
	entries, err := os.ReadDir(kept)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func exitCode(err error) int {
	var coded interface{ ExitCode() int }
	if errors.As(err, &coded) {
		return coded.ExitCode()
	}
	return -1
}

// K1, K2: --keep-ignored moves the ignored paths into a new holding folder
// named <time>-<repo>--<slug>, keeping their relative paths, prints the folder
// and the paths, and removes the worktree and its branch.
func TestWorktreeRemoveKeepIgnored(t *testing.T) {
	repo, wt, kept := keepFixture(t)
	writeKeepFile(t, filepath.Join(wt, ".env"), "SECRET=1")
	writeKeepFile(t, filepath.Join(wt, "build", "out", "bin"), "binary")
	writeKeepFile(t, filepath.Join(wt, "notes", "a.env"), "notes")

	stdout, stderr, err := runCgSplit(t, t.TempDir(), "worktree", "remove", "--repo", repo, "--keep-ignored", "--", "one")
	if err != nil {
		t.Fatalf("remove: %v\n%s%s", err, stdout, stderr)
	}
	folders := holdingFolders(t, kept)
	if len(folders) != 1 || !strings.HasSuffix(folders[0], "-repo--one") {
		t.Fatalf("holding folders %v, want one <time>-repo--one", folders)
	}
	if _, err := time.Parse("20060102T150405Z", strings.TrimSuffix(folders[0], "-repo--one")); err != nil {
		t.Errorf("folder name %q: %v", folders[0], err)
	}
	dst := filepath.Join(kept, folders[0])
	for rel, want := range map[string]string{".env": "SECRET=1", "build/out/bin": "binary", "notes/a.env": "notes"} {
		got, err := os.ReadFile(filepath.Join(dst, filepath.FromSlash(rel)))
		if err != nil || string(got) != want {
			t.Errorf("kept %s = %q, %v; want %q", rel, got, err, want)
		}
	}
	for _, line := range []string{"kept ignored files in " + dst + ":", "  .env", "  build/", "  notes/a.env"} {
		if !strings.Contains(stdout, line+"\n") {
			t.Errorf("stdout lacks %q:\n%s", line, stdout)
		}
	}
	if _, err := os.Lstat(wt); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("worktree still there: %v", err)
	}
	if out, _ := runCg(t, repo, "worktree", "list"); strings.Contains(out, "session/one") {
		t.Errorf("branch or worktree left:\n%s", out)
	}
}

// K3: with nothing ignored, nothing is moved and no folder is created; without
// --keep-ignored, ignored files go with the worktree, as before.
func TestWorktreeRemoveKeepIgnoredNothing(t *testing.T) {
	repo, _, kept := keepFixture(t)
	stdout, stderr, err := runCgSplit(t, t.TempDir(), "worktree", "remove", "--repo", repo, "--keep-ignored", "one")
	if err != nil {
		t.Fatalf("remove: %v\n%s%s", err, stdout, stderr)
	}
	if strings.Contains(stdout, "kept") {
		t.Errorf("stdout mentions keeping:\n%s", stdout)
	}
	if _, err := os.Lstat(kept); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("holding root created with nothing to keep: %v", err)
	}

	out, err := runCg(t, t.TempDir(), "worktree", "create", "--repo", repo, "two")
	if err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	writeKeepFile(t, filepath.Join(strings.TrimSpace(lastLine(out)), "x.env"), "x")
	if out, err := runCg(t, t.TempDir(), "worktree", "remove", "--repo", repo, "two"); err != nil {
		t.Fatalf("remove without the flag: %v\n%s", err, out)
	}
	if got := holdingFolders(t, kept); len(got) != 0 {
		t.Errorf("kept %v without --keep-ignored", got)
	}
}

// K4: no home directory: nothing kept, the removal refused (exit 2), the
// worktree and its ignored files left as they were.
func TestWorktreeRemoveKeepIgnoredNoHome(t *testing.T) {
	repo, wt, _ := keepFixture(t)
	setKeptRoot(t, func() (string, error) { return "", keptfiles.ErrNoHome })
	writeKeepFile(t, filepath.Join(wt, ".env"), "SECRET=1")

	out, err := runCg(t, t.TempDir(), "worktree", "remove", "--repo", repo, "--keep-ignored", "one")
	if exitCode(err) != cgerr.ExitDirty {
		t.Fatalf("remove: err %v (exit %d), want exit 2\n%s", err, exitCode(err), out)
	}
	if !strings.Contains(err.Error(), "no home directory") {
		t.Errorf("error %q doesn't say why", err)
	}
	if got, err := os.ReadFile(filepath.Join(wt, ".env")); err != nil || string(got) != "SECRET=1" {
		t.Errorf(".env after the refusal = %q, %v", got, err)
	}
}

// K5: keeping runs only after every refusing check passed: a dirty worktree
// is refused with its ignored files untouched and no folder created.
func TestWorktreeRemoveKeepIgnoredAfterChecks(t *testing.T) {
	repo, wt, kept := keepFixture(t)
	writeKeepFile(t, filepath.Join(wt, ".env"), "SECRET=1")
	writeKeepFile(t, filepath.Join(wt, "untracked.txt"), "u")

	out, err := runCg(t, t.TempDir(), "worktree", "remove", "--repo", repo, "--keep-ignored", "one")
	if exitCode(err) != cgerr.ExitDirty || !strings.Contains(out, "untracked.txt") {
		t.Fatalf("remove of a dirty worktree: err %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(wt, ".env")); err != nil {
		t.Errorf(".env moved before the refusal: %v", err)
	}
	if got := holdingFolders(t, kept); len(got) != 0 {
		t.Errorf("folders %v created before the refusal", got)
	}
}

// K8: every cg worktree create and remove run deletes holding folders whose
// name's time is more than 14 days old, and only those.
func TestWorktreeKeptRetention(t *testing.T) {
	repo, _ := outsideRepo(t)
	kept := t.TempDir()
	setKeptRoot(t, func() (string, error) { return kept, nil })
	now := time.Now()
	old := keptfiles.FolderName(now.AddDate(0, 0, -15), "repo", "old")
	fresh := keptfiles.FolderName(now.AddDate(0, 0, -13), "repo", "fresh")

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

// K10: when git refuses the removal after the keep (a locked worktree), the
// kept paths move back into the worktree and the holding folder goes.
func TestWorktreeRemoveKeepIgnoredGitRefuses(t *testing.T) {
	repo, wt, kept := keepFixture(t)
	writeKeepFile(t, filepath.Join(wt, ".env"), "SECRET=1")
	writeKeepFile(t, filepath.Join(wt, "build", "bin"), "binary")
	if _, err := gitx.RunClean(context.Background(), repo, "worktree", "lock", wt); err != nil {
		t.Fatalf("lock: %v", err)
	}

	out, err := runCg(t, t.TempDir(), "worktree", "remove", "--repo", repo, "--keep-ignored", "one")
	if err == nil {
		t.Fatalf("remove of a locked worktree succeeded:\n%s", out)
	}
	for rel, want := range map[string]string{".env": "SECRET=1", "build/bin": "binary"} {
		got, err := os.ReadFile(filepath.Join(wt, filepath.FromSlash(rel)))
		if err != nil || string(got) != want {
			t.Errorf("%s after the refusal = %q, %v; want it back in the worktree", rel, got, err)
		}
	}
	if !strings.Contains(out, "moved the kept ignored files back") {
		t.Errorf("output doesn't say the files moved back:\n%s", out)
	}
	if got := holdingFolders(t, kept); len(got) != 0 {
		t.Errorf("holding folders %v left after moving back", got)
	}
}

// K7 through the command: a path that can't be kept (here: the holding
// folder can't be created new) refuses with exit 2 before the worktree is
// deleted, and names no folder this run didn't create.
func TestWorktreeRemoveKeepIgnoredKeepFails(t *testing.T) {
	repo, wt, kept := keepFixture(t)
	writeKeepFile(t, filepath.Join(wt, ".env"), "SECRET=1")
	at := time.Now().UTC().Truncate(time.Second) // a fixed date would expire under the run's own prune
	prev := keptNow
	keptNow = func() time.Time { return at }
	t.Cleanup(func() { keptNow = prev })
	taken := filepath.Join(kept, keptfiles.FolderName(at, "repo", "one"))
	if err := os.MkdirAll(taken, 0o700); err != nil {
		t.Fatal(err)
	}

	out, err := runCg(t, t.TempDir(), "worktree", "remove", "--repo", repo, "--keep-ignored", "one")
	if exitCode(err) != cgerr.ExitDirty {
		t.Fatalf("remove: err %v (exit %d), want exit 2\n%s", err, exitCode(err), out)
	}
	if strings.Contains(out, "kept nothing") || strings.Contains(out, "kept ignored files in") {
		t.Errorf("output names a folder this run didn't create:\n%s", out)
	}
	if got, err := os.ReadFile(filepath.Join(wt, ".env")); err != nil || string(got) != "SECRET=1" {
		t.Errorf(".env after the refusal = %q, %v", got, err)
	}
}

// K10, the other half: when git fails partway through deleting (here a
// read-only tracked directory it can't empty), it has already unregistered
// the worktree; the kept files stay in the holding folder rather than move
// back into what is left.
func TestWorktreeRemoveKeepIgnoredGitFailsPartway(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX directory permissions and a non-root user")
	}
	repo, _ := outsideRepo(t)
	ctx := context.Background()
	writeKeepFile(t, filepath.Join(repo, "sub", "f"), "tracked")
	for _, args := range [][]string{{"add", "sub/f"}, {"commit", "--quiet", "-m", "sub"}, {"push", "--quiet", "origin", "master"}} {
		if _, err := gitx.RunClean(ctx, repo, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, ".git", "info", "exclude"), []byte("*.env\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	kept := filepath.Join(t.TempDir(), "kept")
	setKeptRoot(t, func() (string, error) { return kept, nil })
	out, err := runCg(t, t.TempDir(), "worktree", "create", "--repo", repo, "one")
	if err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	wt := strings.TrimSpace(lastLine(out))
	writeKeepFile(t, filepath.Join(wt, "a.env"), "SECRET=1")
	if err := os.Chmod(filepath.Join(wt, "sub"), 0o555); err != nil { //nolint:gosec // a read-only directory is the case under test
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(wt, "sub"), 0o755) }) //nolint:gosec // restore for cleanup

	out, err = runCg(t, t.TempDir(), "worktree", "remove", "--repo", repo, "--keep-ignored", "one")
	if err == nil {
		t.Fatalf("remove succeeded:\n%s", out)
	}
	if !strings.Contains(out, "not undoing") {
		t.Errorf("output doesn't say it left the files kept:\n%s", out)
	}
	folders := holdingFolders(t, kept)
	if len(folders) != 1 {
		t.Fatalf("holding folders %v, want one", folders)
	}
	if got, err := os.ReadFile(filepath.Join(kept, folders[0], "a.env")); err != nil || string(got) != "SECRET=1" {
		t.Errorf("kept a.env = %q, %v; want it still in the holding folder", got, err)
	}
	if _, err := os.Lstat(filepath.Join(wt, "a.env")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a.env moved back into the half-deleted worktree: %v", err)
	}
}

// A holding folder root inside the worktree (XDG_CONFIG_HOME pointing into
// it) would be deleted with the worktree: nothing is kept, the removal is
// refused, and the files stay.
func TestWorktreeRemoveKeepIgnoredRootInsideWorktree(t *testing.T) {
	repo, wt, _ := keepFixture(t)
	writeKeepFile(t, filepath.Join(wt, ".env"), "SECRET=1")
	inside := filepath.Join(wt, "build", "cfg", "consigliere", "kept-worktree-files")
	setKeptRoot(t, func() (string, error) { return inside, nil })

	out, err := runCg(t, t.TempDir(), "worktree", "remove", "--repo", repo, "--keep-ignored", "one")
	if exitCode(err) != cgerr.ExitDirty || !strings.Contains(err.Error(), "inside the worktree") {
		t.Fatalf("remove: err %v (exit %d), want exit 2 naming the worktree\n%s", err, exitCode(err), out)
	}
	if got, err := os.ReadFile(filepath.Join(wt, ".env")); err != nil || string(got) != "SECRET=1" {
		t.Errorf(".env after the refusal = %q, %v", got, err)
	}
	if _, err := os.Lstat(filepath.Join(wt, "build")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("something was created inside the worktree: %v", err)
	}
}

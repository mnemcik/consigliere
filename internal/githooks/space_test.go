package githooks

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/gitx"
)

// oldGit makes git one before 2.36, which doesn't know -z for the list of worktrees.
func oldGit(t *testing.T) {
	t.Helper()
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	old := t.TempDir()
	t.Setenv("CG_TEST_GIT", gitPath)
	script := "#!/bin/sh\ncase \" $* \" in *' worktree list '*' -z '*) exit 129;; esac\nexec \"$CG_TEST_GIT\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(old, "git"), []byte(script), 0o700); err != nil { //nolint:gosec // it has to run
		t.Fatal(err)
	}
	t.Setenv("PATH", old+string(filepath.ListSeparator)+os.Getenv("PATH"))
}

// A separate git folder, or the workspace, whose name ends in a space.
func TestMainWorktreeSpaceAtTheEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder name can't end in a space on Windows")
	}
	if !gitx.Available() {
		t.Skip("git not available on PATH")
	}
	ctx := context.Background()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, dirs := range map[string][2]string{
		"git folder": {"store ", "work"}, "workspace": {"store2", "work2 "}, "both": {"store3 ", "work3 "},
	} {
		t.Run(name, func(t *testing.T) {
			work := filepath.Join(base, dirs[1])
			if _, err := gitx.Run(ctx, base, "init", "--quiet", "--separate-git-dir", filepath.Join(base, dirs[0]), work); err != nil {
				t.Fatal(err)
			}
			if got, err := MainWorktree(ctx, work); err != nil || got != work {
				t.Errorf("MainWorktree = %q, %v; want %q", got, err, work)
			}
			oldGit(t)
			if list, err := gitx.WorktreeList(ctx, work); err != nil || list[0].Misread != strings.HasSuffix(dirs[0], " ") {
				t.Fatalf("the stand-in for an older git: %+v, %v", list, err)
			}
			if got, err := MainWorktree(ctx, work); err != nil || got != work {
				t.Errorf("with git before 2.36: MainWorktree = %q, %v; want %q", got, err, work)
			}
		})
	}
}

// The approved-scripts list is read by line, so a workspace whose path has a
// control character gets no approval and no hook, and loses the ones it had.
func TestEnsureControlCharacterInTheRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder name can't hold a control character on Windows")
	}
	for name, end := range map[string]string{
		"line break": "\nx", "line break at the end": "\n", "escape": "\x1b[2J",
		"like an entry of git's list": "\nHEAD 1\nbranch x\n\nworktree y",
	} {
		for i := range 4 {
			separate, old := i%2 == 1, i > 1
			t.Run(fmt.Sprintf("%s, separate git folder %v, old git %v", name, separate, old), func(t *testing.T) {
				ctx, root := repo(t)
				gitDir := filepath.Join(root, ".git")
				if separate {
					gitDir = filepath.Join(filepath.Dir(root), "store")
					git(t, ctx, root, "init", "--quiet", "--separate-git-dir", gitDir)
				}
				script(t, root, "post-commit", "a", filepath.Join(t.TempDir(), "log"))
				const own = "#!/bin/sh\nexit 0\n"
				if err := os.WriteFile(filepath.Join(gitDir, "hooks", "post-commit"), []byte(own), 0o700); err != nil { //nolint:gosec // a hook
					t.Fatal(err)
				}
				ensure(t, ctx, root)
				allow := filepath.Join(gitDir, AllowFile)
				if !strings.Contains(read(t, allow), "post-commit.d/a") {
					t.Fatal("the script isn't approved at the start")
				}
				odd := root + end
				if err := os.Rename(root, odd); err != nil {
					t.Fatal(err)
				}
				if !separate {
					gitDir = filepath.Join(odd, ".git")
					allow = filepath.Join(gitDir, AllowFile)
				}
				if old {
					git(t, ctx, filepath.Dir(root), "init", "--quiet", root) // where a cut path leads
					oldGit(t)
				}
				_, err := Ensure(ctx, odd, time.Minute, trusting(trustAll(t, ctx, odd)))
				if err == nil || !strings.Contains(err.Error(), "control character") {
					t.Errorf("Ensure = %v; want the reason", err)
				}
				if got := read(t, allow); got != "root "+root+"\n" {
					t.Errorf("the list is %q; want no approval, and not the new path", got)
				}
				if got := read(t, filepath.Join(gitDir, "hooks", "post-commit")); got != own {
					t.Errorf("the hook is %.60q; want the user's own back", got)
				}
			})
		}
	}
}

// The main worktree is found on every git, also when its path or the one of a
// separate git folder has a line break.
func TestMainWorktreeLineBreak(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder name can't hold a line break on Windows")
	}
	ctx, root := repo(t)
	base := filepath.Dir(root)
	odd, separate := base+"/odd\nx", base+"/sep\nx"
	git(t, ctx, base, "init", "--quiet", odd)
	git(t, ctx, base, "init", "--quiet", "--separate-git-dir", base+"/store\nx", separate)
	for _, old := range []bool{false, true} {
		if old {
			oldGit(t)
		}
		for _, want := range []string{root, odd, separate} {
			if got, err := MainWorktree(ctx, want); err != nil || got != want {
				t.Errorf("old git %v: MainWorktree = %q, %v; want %q", old, got, err, want)
			}
		}
	}
}

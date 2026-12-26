package githooks

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitx"
)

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
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	// Git before 2.36 doesn't know -z for the list of worktrees.
	old := t.TempDir()
	t.Setenv("CG_TEST_GIT", gitPath)
	script := "#!/bin/sh\ncase \" $* \" in *' worktree list '*' -z '*) exit 129;; esac\nexec \"$CG_TEST_GIT\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(old, "git"), []byte(script), 0o700); err != nil { //nolint:gosec // it has to run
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
			t.Setenv("PATH", old+string(filepath.ListSeparator)+os.Getenv("PATH"))
			if list, err := gitx.WorktreeList(ctx, work); err != nil || list[0].Misread != strings.HasSuffix(dirs[0], " ") {
				t.Fatalf("the stand-in for an older git: %+v, %v", list, err)
			}
			if got, err := MainWorktree(ctx, work); err != nil || got != work {
				t.Errorf("with git before 2.36: MainWorktree = %q, %v; want %q", got, err, work)
			}
		})
	}
}

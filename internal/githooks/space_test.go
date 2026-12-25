package githooks

import (
	"context"
	"path/filepath"
	"runtime"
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
		})
	}
}

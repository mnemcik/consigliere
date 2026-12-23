package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
)

// A10: --merged-head takes a full commit ID only, and at the branch's last
// commit it lets an unlanded worktree of another repository go, unforced.
func TestWorktreeRemoveMergedHead(t *testing.T) {
	ctx := context.Background()
	repo, _ := outsideRepo(t)
	elsewhere := t.TempDir()
	out, err := runCg(t, elsewhere, "worktree", "create", "--repo", repo, "one")
	if err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	wt := strings.TrimSpace(lastLine(out))
	if err := os.WriteFile(filepath.Join(wt, "f.txt"), []byte("f\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "f.txt"}, {"commit", "--quiet", "-m", "work"}} {
		if _, err := gitx.RunClean(ctx, wt, args...); err != nil {
			t.Fatal(err)
		}
	}
	tip, err := gitx.RunClean(ctx, wt, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	remove := func(head string) (string, error) {
		return runCg(t, elsewhere, "worktree", "remove", "--repo", repo, "--merged-head", head, "--", "one")
	}
	for _, bad := range []string{"", tip[:12], "HEAD", tip + "0", strings.ToUpper(tip[:39]) + "G"} {
		if out, err := remove(bad); exitCode(err) != cgerr.ExitUsage {
			t.Errorf("--merged-head %q: %v\n%s", bad, err, out)
		}
	}
	if out, err := remove(strings.Repeat("0", 40)); exitCode(err) != cgerr.ExitDirty || !strings.Contains(out, tip) {
		t.Errorf("--merged-head at another commit: %v\n%s", err, out)
	}
	if _, err := os.Stat(wt); err != nil {
		t.Fatalf("a refusal removed the worktree: %v", err)
	}
	if out, err := remove(tip); err != nil {
		t.Fatalf("remove: %v\n%s", err, out)
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Error("the worktree is still there")
	}
}

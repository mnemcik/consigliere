package gitx

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// A ref that is there but broken is not absent, and one that a ref above or below
// it rules out is.
func TestRefAbsent(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--quiet", "--allow-empty", "-m", "x"},
		{"branch", "loose"},
		{"branch", "packed"},
		{"branch", "above/x"},
		{"pack-refs", "--all"},
		{"update-ref", "refs/heads/loose", "HEAD"},
		{"tag", "refs/heads/tagged"},
	} {
		if _, err := Run(ctx, dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, ".git", "refs", "heads", "broken"), []byte("broken\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"loose": false, "packed": false, "broken": false, "none": true, "tagged": true,
		"loose/below": true, "packed/far/below": true, "above": true, "broken/below": false} {
		ref := "refs/heads/" + name
		if got := refAbsent(ctx, dir, ref); got != want {
			t.Errorf("refAbsent(%s) = %v", name, got)
		}
	}
}

// A ref read under another spelling is an error or absent, never that ref.
func TestRefCommitSpelling(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--quiet", "--allow-empty", "-m", "x"},
		{"branch", "loose"},
	} {
		if _, err := Run(ctx, dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := RefCommit(ctx, dir, "refs/heads/loose"); err != nil || got == "" {
		t.Errorf("loose: %q, %v", got, err)
	}
	if got, _ := RefCommit(ctx, dir, "refs/heads/LOOSE"); got != "" {
		t.Errorf("LOOSE: %q", got)
	}
}

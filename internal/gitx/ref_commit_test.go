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

// A git that can't run is no answer.
func TestSameRefCannotTell(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	if same, err := SameRef(context.Background(), gone, "refs/heads/one", "refs/heads/two"); err == nil {
		t.Errorf("SameRef = %v, want an error", same)
	}
}

// Two names are the same ref when git can open one by the other.
func TestSameRef(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	composed, decomposed := "refs/heads/caf\u00e9", "refs/heads/cafe\u0301"
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--quiet", "--allow-empty", "-m", "x"},
		{"branch", "one"},
		{"branch", "two"},
	} {
		if _, err := Run(ctx, dir, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Another name for one, as only the disk knows.
	heads := filepath.Join(dir, ".git", "refs", "heads")
	if err := os.Link(filepath.Join(heads, "one"), filepath.Join(heads, "linked")); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"refs/heads/one", "refs/heads/one", true},
		{"refs/heads/one", "refs/heads/ONE", true},
		{"refs/heads/one", "refs/heads/two", false},
		{"refs/heads/one", "refs/heads/none", false},
		{"refs/heads/none", "refs/heads/one/below", false},
		{composed, decomposed, true},
		{"refs/heads/one", "refs/heads/linked", true},
	} {
		if got, err := SameRef(ctx, dir, c.a, c.b); err != nil || got != c.want {
			t.Errorf("SameRef(%q, %q) = %v, %v", c.a, c.b, got, err)
		}
	}
}

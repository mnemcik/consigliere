package gitx

import (
	"os"
	"path/filepath"
	"testing"
)

// The user's hooks are for the checkout's index, not for a private one.
func TestTreeIndexRunsNoHook(t *testing.T) {
	ctx, dir := initRepo(t)
	ran := filepath.Join(t.TempDir(), "ran")
	hook := "#!/bin/sh\necho x > '" + filepath.ToSlash(ran) + "'\n"
	hooks := filepath.Join(dir, ".git", "hooks")
	if err := os.MkdirAll(hooks, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hooks, "post-index-change"), []byte(hook), 0o755); err != nil { //nolint:gosec // a hook is run
		t.Fatal(err)
	}
	x := &TreeIndex{Dir: dir, File: filepath.Join(t.TempDir(), "index")}
	if _, err := Run(ctx, dir, "commit", "--quiet", "--allow-empty", "-m", "x"); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(ran)
	if err := x.Read(ctx, "HEAD"); err != nil {
		t.Fatal(err)
	}
	if _, err := x.Edit(ctx, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ran); err == nil {
		t.Error("the hook ran")
	}
}

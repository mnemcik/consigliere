package cmd

import (
	"os"
	"testing"
)

// TestMain clears the variables a session started with `cg` (or an agent)
// sets, so tests run from inside such a session don't consult the developer's
// own workspace or session state. Tests that need them set them with
// t.Setenv. It also points the root of the old holding folders at a temporary
// directory, so cg worktree create and remove never prune the developer's own.
func TestMain(m *testing.M) {
	kept, err := os.MkdirTemp("", "cg-kept-")
	if err != nil {
		panic(err)
	}
	keptFilesRoot = func() (string, error) { return kept, nil }
	for _, k := range []string{envWorkspace, envCommand, envExtensionWorkspace, envSessionWorktree, "CG_SESSION_ID", "CLAUDE_CODE_SESSION_ID", "CLAUDE_PROJECT_DIR"} {
		_ = os.Unsetenv(k)
	}
	code := m.Run()
	_ = os.RemoveAll(kept)
	os.Exit(code)
}

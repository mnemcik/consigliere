package cmd

import (
	"os"
	"testing"
	"time"
)

// envTestAsCg makes the test binary run as cg, after the time it holds.
const envTestAsCg = "CG_TEST_AS_CG"

// TestMain clears the variables a session started with `cg` (or an agent)
// sets, so tests run from inside such a session don't consult the developer's
// own workspace or session state. Tests that need them set them with
// t.Setenv. It also points the root of the old holding folders at a temporary
// directory, so cg worktree create and remove never prune the developer's own.
func TestMain(m *testing.M) {
	// Started by a test as cg itself, such as the run that a session start leaves
	// behind.
	if os.Getenv(envTestAsCg) != "" {
		if d, err := time.ParseDuration(os.Getenv(envTestAsCg)); err == nil {
			time.Sleep(d)
		}
		if Execute() != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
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

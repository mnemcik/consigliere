package cmd

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/worktree"
)

// envTestAsCg makes the test binary run as cg, after the time it holds.
const envTestAsCg = "CG_TEST_AS_CG"

// envTestPrintProject makes the test binary print what commandProject returns and
// OTHER, and end: a native program that TestProjectIsPassedOn starts from bash.
const envTestPrintProject = "CG_TEST_PRINT_PROJECT"

// envTestVersion is the version of that cg.
const envTestVersion = "CG_TEST_VERSION"

// envTestLockWait is how long that cg waits for a lock.
const envTestLockWait = "CG_TEST_LOCK_WAIT"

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
		if d, err := time.ParseDuration(os.Getenv(envTestLockWait)); err == nil {
			worktree.LockWait, worktree.UpdateWait = d, d
		}
		if v := os.Getenv(envTestVersion); v != "" {
			Version = v
		}
		// As main does.
		err := Execute()
		var coded interface{ ExitCode() int }
		switch {
		case errors.As(err, &coded):
			os.Exit(coded.ExitCode())
		case err != nil:
			os.Exit(1)
		}
		os.Exit(0)
	}
	if os.Getenv(envTestPrintProject) != "" {
		fmt.Printf("<%s|%s>\n", commandProject(), os.Getenv("OTHER"))
		os.Exit(0)
	}
	kept, err := os.MkdirTemp("", "cg-kept-")
	if err != nil {
		panic(err)
	}
	keptFilesRoot = func() (string, error) { return kept, nil }
	for _, k := range []string{envWorkspace, envCommand, envExtensionWorkspace, envSessionWorktree, "CG_LOCK_HELD", "CG_SESSION_ID", "CLAUDE_CODE_SESSION_ID", "CLAUDE_PROJECT_DIR", envSessionProject, "CLAUDE_ENV_FILE"} {
		_ = os.Unsetenv(k)
	}
	// No test writes to the developer's own config folder, where cg remembers
	// the workspaces a session was started in.
	config, err := os.MkdirTemp("", "cg-config-")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("XDG_CONFIG_HOME", config)
	code := m.Run()
	_ = os.RemoveAll(config)
	_ = os.RemoveAll(kept)
	os.Exit(code)
}

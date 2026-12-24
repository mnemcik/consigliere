package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
)

// envTestAsGit makes the test binary run as the git at the path it holds, except
// that one call fails: the one with the number in envTestGitFail, or each with the
// arguments in it. It writes each call to
// the file in envTestGitLog.
const (
	envTestAsGit   = "CG_TEST_AS_GIT"
	envTestGitFail = "CG_TEST_GIT_FAIL"
	envTestGitLog  = "CG_TEST_GIT_LOG"
)

func asGit(git string) int {
	log := os.Getenv(envTestGitLog)
	f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // the test's own file
	if err != nil {
		return 70
	}
	_, werr := fmt.Fprintln(f, strings.Join(os.Args[1:], " "))
	calls, rerr := os.ReadFile(log) //nolint:gosec // the test's own file
	if errors.Join(werr, f.Close(), rerr) != nil {
		return 70
	}
	if fail := os.Getenv(envTestGitFail); fail == strconv.Itoa(strings.Count(string(calls), "\n")) || fail == strings.Join(os.Args[1:], " ") {
		_, _ = fmt.Fprintln(os.Stderr, "git was made to fail")
		return 66
	}
	_ = os.Unsetenv(envTestAsGit)
	cmd := exec.CommandContext(context.Background(), git, os.Args[1:]...) //nolint:gosec // the real git
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		return exit.ExitCode()
	case err != nil:
		return 70
	}
	return 0
}

// failingGit puts a git first in PATH that fails as envTestGitFail says, and returns a function
// that takes it away again and gives the calls it got.
func failingGit(t *testing.T, bin, fail string) (calls func() []string) {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	log, path := filepath.Join(t.TempDir(), "log"), os.Getenv("PATH")
	t.Setenv(envTestAsGit, git)
	t.Setenv(envTestGitFail, fail)
	t.Setenv(envTestGitLog, log)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+path)
	return func() []string {
		t.Setenv("PATH", path)
		b, err := os.ReadFile(log) //nolint:gosec // the test's own file
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
}

// testBinaryAsGit is a folder with the test binary under git's name.
func testBinaryAsGit(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	name := "git"
	if runtime.GOOS == "windows" {
		name = "git.exe"
	}
	in, err := os.Open(self) //nolint:gosec // the test binary
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = in.Close() }()
	out, err := os.OpenFile(filepath.Join(bin, name), os.O_CREATE|os.O_WRONLY, 0o700) //nolint:gosec // it has to run
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(out, in)
	if err := errors.Join(err, out.Close()); err != nil {
		t.Fatal(err)
	}
	return bin
}

// hookWorkspaceFixture is a workspace whose extension demo has a post-commit
// script, beside a hook of the user's own. The git folder is gitDir.
func hookWorkspaceFixture(t *testing.T, separate bool) (ws, gitDir string) {
	t.Helper()
	const script = "#!/bin/sh\nexit 0\n"
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	source := extension.CloneDir("demo")
	writeFile(t, source, "cg-extension.json", `{"manifest":1,"name":"demo","version":"1.0.0","description":"d","contributes":{"git-hooks":[{"hook":"post-commit","script":"x.sh"}]}}`)
	writeFile(t, source, "x.sh", script)
	base := t.TempDir()
	ws, gitDir = filepath.Join(base, "ws"), filepath.Join(base, "ws", ".git")
	args := []string{"init", "--quiet"}
	if separate {
		gitDir = filepath.Join(base, "elsewhere.git")
		args = append(args, "--separate-git-dir", gitDir)
	}
	mustGit(t, context.Background(), "", append(args, ws)...)
	writeFile(t, ws, ".cg.json", demoInstalled)
	writeFile(t, ws, ".cg/git-hooks/post-commit.d/demo-x.sh", script)
	writeFile(t, gitDir, "hooks/post-commit", "#!/bin/sh\necho mine\n")
	return ws, gitDir
}

const demoInstalled = `{"type":"consigliere","extensions":[{"name":"demo","version":"1.0.0","source":"direct","repo":"r"}]}`

// hookState is what the hooks folder and the approved-scripts list hold.
func hookState(t *testing.T, gitDir string) string {
	t.Helper()
	var b strings.Builder
	for _, f := range []string{"hooks/post-commit", "hooks/post-commit.pre-cg", "cg-hooks.allow"} {
		body, err := os.ReadFile(filepath.Join(gitDir, filepath.FromSlash(f)))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
		fmt.Fprintf(&b, "== %s\n%s", f, body)
	}
	return b.String()
}

// Whichever git call of a check fails, the hooks stay as they are and the user is
// told; the next check works (#185).
func TestFailedGitCallLeavesHooksAlone(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	bin := testBinaryAsGit(t)
	for _, separate := range []bool{false, true} {
		t.Run(fmt.Sprintf("separate git folder %v", separate), func(t *testing.T) {
			ctx := context.Background()
			ws, gitDir := hookWorkspaceFixture(t, separate)
			fresh := hookState(t, gitDir)
			check := func(n int, want string) (calls []string) {
				got := failingGit(t, bin, strconv.Itoa(n))
				msgs := ensureGitHooks(ctx, ws)
				calls = got()
				if n > len(calls) {
					if len(msgs) > 0 {
						t.Fatalf("no call failed: %v", msgs)
					}
					return calls
				}
				if state := hookState(t, gitDir); state != want {
					t.Errorf("after a failed git %s:\n%s", calls[n-1], state)
				}
				quiet := strings.HasPrefix(calls[n-1], "worktree list")
				if quiet != (len(msgs) == 0) {
					t.Errorf("messages after a failed git %s: %v", calls[n-1], msgs)
				}
				return calls
			}
			failAll := func(want string) {
				for n := 1; ; n++ {
					if calls := check(n, want); n > len(calls) {
						if n < 6 {
							t.Fatalf("only %d calls: %v", n-1, calls)
						}
						return
					}
				}
			}
			failAll(fresh) // the last check, in which none fails, installs
			installed := hookState(t, gitDir)
			if !strings.Contains(installed, "cg-git-hook-dispatcher") || !strings.Contains(installed, "pre-cg\n#!/bin/sh\necho mine") {
				t.Fatalf("not installed:\n%s", installed)
			}
			failAll(installed)

			writeFile(t, ws, ".cg.json", "{")
			if msgs := ensureGitHooks(ctx, ws); len(msgs) != 1 || !strings.Contains(msgs[0], ".cg.json") {
				t.Errorf("messages for a damaged .cg.json: %v", msgs)
			}
			if state := hookState(t, gitDir); state != installed {
				t.Errorf("after a damaged .cg.json:\n%s", state)
			}
		})
	}
}

// When git can't say whether core.hooksPath is set, an approval that ended is off
// the list, and a new one isn't on it.
func TestFailedHooksPathCallKeepsNoEndedApproval(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	ctx, bin := context.Background(), testBinaryAsGit(t)
	ws, gitDir := hookWorkspaceFixture(t, false)
	mustGit(t, ctx, ws, "config", "user.name", "t") // git config has something to read
	if msgs := ensureGitHooks(ctx, ws); len(msgs) > 0 {
		t.Fatal(msgs)
	}
	writeFile(t, ws, ".cg.json", `{"type":"consigliere"}`)
	calls := failingGit(t, bin, "config --get core.hooksPath")
	msgs := ensureGitHooks(ctx, ws)
	calls()
	if list := readFile(t, filepath.Join(gitDir, "cg-hooks.allow")); len(msgs) == 0 || strings.Contains(list, "demo-x.sh") {
		t.Errorf("ended approval: messages %v, list:\n%s", msgs, list)
	}
	writeFile(t, ws, ".cg.json", demoInstalled)
	calls = failingGit(t, bin, "config --get core.hooksPath")
	msgs = ensureGitHooks(ctx, ws)
	calls()
	if list := readFile(t, filepath.Join(gitDir, "cg-hooks.allow")); len(msgs) == 0 || strings.Contains(list, "demo-x.sh") {
		t.Errorf("new approval: messages %v, list:\n%s", msgs, list)
	}
	if msgs := ensureGitHooks(ctx, ws); len(msgs) > 0 {
		t.Errorf("the next check: %v", msgs)
	}
	if list := readFile(t, filepath.Join(gitDir, "cg-hooks.allow")); !strings.Contains(list, "demo-x.sh") {
		t.Errorf("list after the next check:\n%s", list)
	}
}

// What the user is told when the lock is taken, can't be used, or a hook can't be
// read.
func TestGitHookLockMessages(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	ctx := context.Background()
	ws, gitDir := hookWorkspaceFixture(t, false)
	lock := filepath.Join(gitDir, "cg-hooks.lock")
	fresh := hookState(t, gitDir)
	check := func(want string) {
		t.Helper()
		if msgs := ensureGitHooksWithin(ctx, ws, 0); len(msgs) != 1 || !strings.Contains(msgs[0], want) {
			t.Errorf("messages %v, want one with %q", msgs, want)
		}
	}

	release, busy, err := session.TryLockFile(lock)
	if err != nil || busy {
		t.Fatalf("taking the lock: %v, busy=%v", err, busy)
	}
	check("the next session start checks them again")
	release()
	if state := hookState(t, gitDir); state != fresh {
		t.Errorf("changed while the lock was taken:\n%s", state)
	}

	if err := os.RemoveAll(lock); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(lock, 0o750); err != nil {
		t.Fatal(err)
	}
	check("without protection against another cg command")
	if msgs := ensureGitHooksWithin(ctx, ws, 0); len(msgs) > 0 {
		t.Errorf("nothing to do without the lock: %v", msgs)
	}

	hook := filepath.Join(gitDir, "hooks", "post-commit")
	if err := errors.Join(os.Remove(hook), os.Mkdir(hook, 0o750)); err != nil {
		t.Fatal(err)
	}
	check("post-commit hook: left as it is")
}

// A session start waits for the hooks' lock only as long as its hook has time.
func TestGitHooksWaitAtStart(t *testing.T) {
	if got := gitHooksWaitAtStart(time.Now()); got != gitHooksWait {
		t.Errorf("at the start: %v", got)
	}
	if got := gitHooksWaitAtStart(time.Now().Add(-namesLimits.hook + 2*time.Second)); got > 2*time.Second || got < 0 {
		t.Errorf("2 seconds before the limit: %v", got)
	}
	if got := gitHooksWaitAtStart(time.Now().Add(-time.Minute)); got > 0 {
		t.Errorf("past the limit: %v", got)
	}
}

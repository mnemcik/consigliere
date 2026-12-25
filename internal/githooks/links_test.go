package githooks

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// symlink makes a symbolic link, or skips the test where that isn't possible.
func symlink(t *testing.T, to, link string) {
	t.Helper()
	if err := os.Symlink(to, link); err != nil {
		t.Skipf("no symbolic links: %v", err)
	}
}

// blockingHook is a user's hook that prints its arguments and input, and fails.
const blockingHook = "#!/bin/sh\necho \"mine $*\"\ncat\nexit 3\n"

// startHook starts a hook the way git does, with input and one argument.
func startHook(t *testing.T, ctx context.Context, root, hook, input string) (out string, code int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	in := filepath.Join(t.TempDir(), "in")
	if err := os.WriteFile(in, []byte(input), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, "git", "-C", root, "hook", "run", "--to-stdin="+in, hook, "--", "arg") //nolint:gosec // test repository
	b, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("%s didn't end:\n%s", hook, b)
	}
	if err != nil && cmd.ProcessState == nil {
		t.Fatal(err)
	}
	return string(b), cmd.ProcessState.ExitCode()
}

// A hook of the user's that is a link to another hook runs the user's code,
// whichever of the two cg took over (#511).
func TestLinkedHookRunsUsersCode(t *testing.T) {
	for name, tc := range map[string]struct {
		links   map[string]string // hook: what it is a link to; the user's file is pre-commit
		scripts []string
	}{
		"the hook it leads to":       {map[string]string{"pre-push": "pre-commit"}, []string{"pre-commit"}},
		"the link":                   {map[string]string{"pre-push": "pre-commit"}, []string{"pre-push"}},
		"both":                       {map[string]string{"pre-push": "pre-commit"}, []string{"pre-commit", "pre-push"}},
		"absolute link":              {map[string]string{"pre-push": "ABS/pre-commit"}, []string{"pre-commit", "pre-push"}},
		"through a folder":           {map[string]string{"pre-push": "../hooks/pre-commit"}, []string{"pre-commit"}},
		"two links, the last":        {map[string]string{"pre-push": "pre-rebase", "pre-rebase": "pre-commit"}, []string{"pre-commit"}},
		"two links, the one between": {map[string]string{"pre-push": "pre-rebase", "pre-rebase": "pre-commit"}, []string{"pre-rebase"}},
		"two links, all":             {map[string]string{"pre-push": "pre-rebase", "pre-rebase": "pre-commit"}, []string{"pre-commit", "pre-push", "pre-rebase"}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, root := repo(t)
			file := hookPath(t, ctx, root, "pre-commit")
			writeHook(t, file, blockingHook)
			for hook, to := range tc.links {
				to = filepath.FromSlash(strings.Replace(to, "ABS", filepath.ToSlash(filepath.Dir(file)), 1))
				symlink(t, to, hookPath(t, ctx, root, hook))
			}
			log := filepath.Join(t.TempDir(), "log")
			for _, hook := range tc.scripts {
				script(t, root, hook, "script-"+hook, log)
			}
			ensure(t, ctx, root)
			for _, hook := range []string{"pre-commit", "pre-push"} {
				_ = os.Remove(log)
				out, code := startHook(t, ctx, root, hook, "line\n")
				if out != "mine arg\nline\n" || code != 3 {
					t.Errorf("%s: exit code %d, output %q", hook, code, out)
				}
				want := ""
				for _, s := range tc.scripts {
					if s == hook {
						want = "script-" + hook + " arg\nline\n"
					}
				}
				if got := read(t, log); got != want {
					t.Errorf("%s: scripts got %q, want %q", hook, got, want)
				}
			}
			ensureNone(t, ctx, root)
			for hook, to := range tc.links {
				to = filepath.FromSlash(strings.Replace(to, "ABS", filepath.ToSlash(filepath.Dir(file)), 1))
				if got, err := os.Readlink(hookPath(t, ctx, root, hook)); err != nil || got != to {
					t.Errorf("%s: link to %q, %v", hook, got, err)
				}
			}
			if mustRead(t, file) != blockingHook {
				t.Errorf("not put back:\n%s", hookFiles(t, root))
			}
		})
	}
}

func ensureNone(t *testing.T, ctx context.Context, root string) {
	t.Helper()
	if _, err := Ensure(ctx, root, time.Minute, trusting(nil)); err != nil {
		t.Fatal(err)
	}
}

// A kept link that leads back to the hook ends neither in a loop nor as a link to
// itself, and the hook can be installed again (#511).
func TestKeptLinkThatLeadsBack(t *testing.T) {
	for name, through := range map[string]string{"directly": "", "through another link": "other"} {
		for _, installed := range []bool{false, true} {
			t.Run(name+map[bool]string{false: ", no hook", true: ", dispatcher"}[installed], func(t *testing.T) {
				ctx, root := repo(t)
				own := hookPath(t, ctx, root, "post-commit")
				to := "post-commit"
				if through != "" {
					symlink(t, to, hookPath(t, ctx, root, through))
					to = through
				}
				symlink(t, to, own+preSuffix)
				log := filepath.Join(t.TempDir(), "log")
				script(t, root, "post-commit", "a", log)
				if installed {
					ensure(t, ctx, root)
					if out, code := startHook(t, ctx, root, "post-commit", ""); out != "" || code != 0 || read(t, log) != "a arg\n" {
						t.Errorf("exit code %d, output %q, log %q", code, out, read(t, log))
					}
				}
				ensureNone(t, ctx, root)
				if exists(own) || exists(own+preSuffix) {
					t.Errorf("left behind:\n%s", hookFiles(t, root))
				}
				ensure(t, ctx, root)
				if mustRead(t, own) != dispatcher {
					t.Error("not installed afterwards")
				}
			})
		}
	}
}

// A hook of one line runs, also when the shell takes errexit from the environment:
// looking for a dispatcher's second line must not end the search.
func TestOneLineHookWithErrexit(t *testing.T) {
	ctx, root := repo(t)
	own := hookPath(t, ctx, root, "pre-commit")
	writeHook(t, own, userHook)
	script(t, root, "pre-commit", "a", filepath.Join(t.TempDir(), "log"))
	ensure(t, ctx, root)
	writeHook(t, own+preSuffix, "echo mine; exit 3") // no line end
	cmd := exec.CommandContext(ctx, "sh", "-e", own) //nolint:gosec // test repository
	cmd.Dir = root
	out, _ := cmd.CombinedOutput()
	if string(out) != "mine\n" || cmd.ProcessState.ExitCode() != 3 {
		t.Errorf("exit code %d, output %q", cmd.ProcessState.ExitCode(), out)
	}
}

// Two hooks whose kept links lead to each other: no user's code is left to run.
func TestKeptLinksInACircle(t *testing.T) {
	ctx, root := repo(t)
	log := filepath.Join(t.TempDir(), "log")
	for _, hook := range []string{"pre-commit", "pre-push"} {
		script(t, root, hook, hook, log)
	}
	ensure(t, ctx, root)
	symlink(t, "pre-push", hookPath(t, ctx, root, "pre-commit")+preSuffix)
	symlink(t, "pre-commit", hookPath(t, ctx, root, "pre-push")+preSuffix)
	if out, code := startHook(t, ctx, root, "pre-push", ""); out != "" || code != 0 || read(t, log) != "pre-push arg\n" {
		t.Errorf("exit code %d, output %q, log %q", code, out, read(t, log))
	}
}

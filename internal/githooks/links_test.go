package githooks

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
const blockingHook = "#!/bin/sh\necho \"mine $* $own\"\ncat\nexit 3\n"

// startHook starts a hook as git does, with input and one argument.
func startHook(t *testing.T, ctx context.Context, root, hook, input string) (out string, code int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", filepath.ToSlash(hookPath(t, ctx, root, hook)), "arg") //nolint:gosec // test repository
	cmd.Dir = root
	cmd.Stdin = strings.NewReader(input)
	cmd.Env = append(os.Environ(), "own=theirs")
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
				if out != "mine arg theirs\nline\n" || code != 3 {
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

// Only a link that really leads back is deleted, and also one that does so by other
// letter case where the disk ignores that.
func TestLeadsToAsTheSystemDoes(t *testing.T) {
	for _, installed := range []bool{false, true} {
		ctx, root := repo(t)
		own := hookPath(t, ctx, root, "post-commit")
		team := filepath.Join(t.TempDir(), "team")
		if err := os.MkdirAll(filepath.Join(team, "sub"), 0o755); err != nil {
			t.Fatal(err)
		}
		writeHook(t, filepath.Join(team, "post-commit"), userHook)
		symlink(t, filepath.Join(team, "sub"), filepath.Join(filepath.Dir(own), "shared"))
		// Not this post-commit, though it is once "shared/.." is dropped.
		to := filepath.FromSlash("shared/../post-commit")
		symlink(t, to, own+preSuffix)
		if runtime.GOOS != "windows" && mustRead(t, own+preSuffix) != userHook {
			t.Fatal("the link doesn't lead to the user's hook")
		}
		script(t, root, "post-commit", "a", filepath.Join(t.TempDir(), "log"))
		if installed {
			ensure(t, ctx, root)
		}
		ensureNone(t, ctx, root)
		if runtime.GOOS != "windows" { // Windows drops "shared/.." itself
			if got, err := os.Readlink(own); err != nil || got != to {
				t.Errorf("dispatcher %v: link to %q, %v", installed, got, err)
			}
		}

		ctx, root = repo(t)
		own = hookPath(t, ctx, root, "post-commit")
		writeHook(t, own, userHook)
		upper := filepath.Join(filepath.Dir(own), "Post-Commit")
		ignored := exists(upper)
		if err := os.Remove(own); err != nil {
			t.Fatal(err)
		}
		symlink(t, "Post-Commit", own+preSuffix)
		script(t, root, "post-commit", "a", filepath.Join(t.TempDir(), "log"))
		if installed {
			ensure(t, ctx, root)
		}
		ensureNone(t, ctx, root)
		if exists(own) == ignored || exists(own+preSuffix) {
			t.Errorf("dispatcher %v, letter case ignored %v:\n%s", installed, ignored, hookFiles(t, root))
		}
	}
}

// A hook that ends in its second line, without a line end, runs, also when the
// shell takes errexit from the environment: looking for a dispatcher's second line
// must not end the search.
func TestShortHookWithErrexit(t *testing.T) {
	ctx, root := repo(t)
	own := hookPath(t, ctx, root, "pre-commit")
	writeHook(t, own, userHook)
	script(t, root, "pre-commit", "a", filepath.Join(t.TempDir(), "log"))
	ensure(t, ctx, root)
	writeHook(t, own+preSuffix, "#!/bin/sh\necho mine; exit 3")
	cmd := exec.CommandContext(ctx, "sh", "-e", own) //nolint:gosec // test repository
	cmd.Dir = root
	out, _ := cmd.CombinedOutput()
	if string(out) != "mine\n" || cmd.ProcessState.ExitCode() != 3 {
		t.Errorf("exit code %d, output %q", cmd.ProcessState.ExitCode(), out)
	}
}

// A script that two hooks share through a link sees one name for both. When it goes
// by that name to start the other hook, cg stops it; a hook that isn't a link may
// start itself as often as it likes (#511).
func TestLinkedHookThatStartsItself(t *testing.T) {
	ctx, root := repo(t)
	log := filepath.Join(t.TempDir(), "log")
	// Ends by itself after 15 runs, so that the test ends without the limit too.
	shared := "#!/bin/sh\necho run >> \"" + filepath.ToSlash(log) + "\"\n" +
		"[ $(wc -l < \"" + filepath.ToSlash(log) + "\") -ge 15 ] && exit 0\n" +
		"case \"${0##*/}\" in\npre-push*) echo push checks ;;\n*) sh \"${0%/*}/$NEXT\" ;;\nesac\n"
	writeHook(t, hookPath(t, ctx, root, "pre-commit"), shared)
	symlink(t, "pre-commit", hookPath(t, ctx, root, "pre-push"))
	script(t, root, "pre-commit", "a", filepath.Join(t.TempDir(), "log"))
	ensure(t, ctx, root)

	t.Setenv("NEXT", "pre-push")
	out, code := startHook(t, ctx, root, "pre-commit", "")
	// pre-commit itself isn't reached through a link, so it isn't counted.
	if runs := strings.Count(read(t, log), "run"); runs != 11 || code != 1 {
		t.Errorf("%d runs, exit code %d", runs, code)
	}
	if strings.Count(out, "cg: ") != 1 || !strings.Contains(out, "your pre-push hook") || !strings.Contains(out, "a copy of the script") {
		t.Errorf("output %q", out)
	}

	_ = os.Remove(log)
	t.Setenv("NEXT", "pre-commit")
	out, code = startHook(t, ctx, root, "pre-commit", "")
	if runs := strings.Count(read(t, log), "run"); runs != 15 || code != 0 || out != "" {
		t.Errorf("not a link: %d runs, exit code %d, output %q", runs, code, out)
	}
}

// The count is for what the user's hook starts: an approved script doesn't get it,
// and a value that cg didn't write counts as none (#511).
func TestLinkedHookCountIsOnlyForTheHook(t *testing.T) {
	ctx, root := repo(t)
	log := filepath.Join(t.TempDir(), "log")
	writeHook(t, hookPath(t, ctx, root, "pre-commit"), "#!/bin/sh\necho \"hook $CG_LINKED_HOOKS\"\n")
	symlink(t, "pre-commit", hookPath(t, ctx, root, "pre-push"))
	for _, hook := range []string{"pre-commit", "pre-push"} {
		script(t, root, hook, "a", log)
		body := "#!/bin/sh\necho \"script ${CG_LINKED_HOOKS-none}\"\n"
		if err := os.WriteFile(filepath.Join(root, DirRel, hook+".d", "a"), []byte(body), 0o755); err != nil { //nolint:gosec // test hook
			t.Fatal(err)
		}
	}
	ensure(t, ctx, root)
	if out, code := startHook(t, ctx, root, "pre-push", ""); out != "hook 1\nscript none\n" || code != 0 {
		t.Errorf("exit code %d, output %q", code, out)
	}
	t.Setenv("CG_LINKED_HOOKS", "junk")
	if out, code := startHook(t, ctx, root, "pre-push", ""); out != "hook 1\nscript junk\n" || code != 0 {
		t.Errorf("a value of the user's: exit code %d, output %q", code, out)
	}
	for value, want := range map[string]string{"3": "hook 4\n", "08": "hook 1\n", "1 2": "hook 1\n", "a[$(echo ran >&2)0]": "hook 1\n"} {
		t.Setenv("CG_LINKED_HOOKS", value)
		out, code := startHook(t, ctx, root, "pre-push", "")
		if !strings.HasPrefix(out, want) || code != 0 {
			t.Errorf("%q: exit code %d, output %q", value, code, out)
		}
	}
}

// When the link that leads back can't be deleted, the next run tries again, and
// nothing has changed.
func TestLinkThatLeadsBackStaysForTheNextRun(t *testing.T) {
	for _, to := range []string{"post-commit", "Post-Commit"} {
		ctx, root := repo(t)
		own := hookPath(t, ctx, root, "post-commit")
		symlink(t, to, own+preSuffix)
		if to != "post-commit" && !ignoresCase(t, filepath.Dir(own)) {
			continue // that link leads to another name
		}
		removeFile = func(string) error { return errors.New("no") }
		t.Cleanup(func() { removeFile = os.Remove })
		if changed, err := uninstall(own, true); err == nil || changed {
			t.Errorf("%s: changed %v, error %v", to, changed, err)
		}
		if exists(own) || !exists(own+preSuffix) {
			t.Errorf("%s: not as before:\n%s", to, hookFiles(t, root))
		}
		removeFile = os.Remove
		ensureNone(t, ctx, root)
		if exists(own) || exists(own+preSuffix) {
			t.Errorf("%s: left behind:\n%s", to, hookFiles(t, root))
		}
	}
}

func ignoresCase(t *testing.T, dir string) bool {
	t.Helper()
	file := filepath.Join(dir, "letter-case")
	writeHook(t, file, "")
	defer func() { _ = os.Remove(file) }()
	return exists(filepath.Join(dir, "Letter-Case"))
}

// The link that leads back never gets the hook's name, so a run that is cut off
// leaves no link to itself.
func TestLinkThatLeadsBackIsNotMoved(t *testing.T) {
	ctx, root := repo(t)
	own := hookPath(t, ctx, root, "post-commit")
	symlink(t, "post-commit", own+preSuffix)
	renameFile = func(from, to string) error {
		if to == own {
			t.Errorf("moved %s", from)
		}
		return os.Rename(from, to)
	}
	t.Cleanup(func() { renameFile = os.Rename })
	ensureNone(t, ctx, root)
	if exists(own) || exists(own+preSuffix) {
		t.Errorf("left behind:\n%s", hookFiles(t, root))
	}
}

// A hook kept under the name that git started comes first, also when a link took
// the dispatcher's place (#511).
func TestOwnKeptHookComesFirst(t *testing.T) {
	for _, both := range []bool{false, true} {
		ctx, root := repo(t)
		log := filepath.Join(t.TempDir(), "log")
		if both {
			writeHook(t, hookPath(t, ctx, root, "pre-commit"), blockingHook)
		}
		own := hookPath(t, ctx, root, "pre-push")
		writeHook(t, own, "#!/bin/sh\necho own; exit 4\n")
		script(t, root, "pre-commit", "a", log)
		script(t, root, "pre-push", "b", log)
		ensure(t, ctx, root)
		if err := os.Remove(own); err != nil {
			t.Fatal(err)
		}
		symlink(t, "pre-commit", own)
		if out, code := startHook(t, ctx, root, "pre-push", ""); out != "own\n" || code != 4 {
			t.Errorf("a hook beside the target %v: exit code %d, output %q", both, code, out)
		}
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

package githooks

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/session"
)

const userHook = "#!/bin/sh\necho mine\n"

func writeHook(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil { //nolint:gosec // test hook
		t.Fatal(err)
	}
}

func mustRead(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // test file
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// together runs n calls of f at once and fails the test for each error.
func together(t *testing.T, n int, f func(i int) error) {
	t.Helper()
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := f(i); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if t.Failed() {
		t.FailNow()
	}
}

// hookRepo is a repository with a user's own post-commit hook and one script for
// that hook, which trusted approves.
func hookRepo(t *testing.T) (ctx context.Context, root, own string, trusted map[string]string) {
	t.Helper()
	ctx, root = repo(t)
	own = hookPath(t, ctx, root, "post-commit")
	writeHook(t, own, userHook)
	script(t, root, "post-commit", "a", filepath.Join(t.TempDir(), "log"))
	return ctx, root, own, trustAll(t, ctx, root)
}

// holdLock takes the lock of the git hooks as another cg would.
func holdLock(t *testing.T, root string) (release func()) {
	t.Helper()
	release, busy, err := session.TryLockFile(filepath.Join(root, ".git", "cg-hooks.lock"))
	if err != nil || busy {
		t.Fatalf("taking the lock: %v, busy=%v", err, busy)
	}
	return release
}

// hookFiles is what the hooks folder and the approved-scripts list hold.
func hookFiles(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	dir := filepath.Join(root, ".git", "hooks")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b.WriteString(e.Name() + ": " + read(t, filepath.Join(dir, e.Name())) + "\n")
	}
	return b.String() + "list: " + read(t, filepath.Join(root, ".git", AllowFile))
}

// Runs that install and runs that remove, at once: the user's hook is never lost.
func TestConcurrentInstallAndRemoval(t *testing.T) {
	ctx, root, own, trusted := hookRepo(t)
	for round := 0; round < 8; round++ {
		together(t, 4, func(i int) error {
			ids := trusted
			if i%2 == 1 {
				ids = nil
			}
			_, err := Ensure(ctx, root, time.Minute, trusting(ids))
			return err
		})
		if read(t, own) != userHook && read(t, own+preSuffix) != userHook {
			t.Fatalf("round %d: user hook lost:\n%s", round, hookFiles(t, root))
		}
		if _, err := Ensure(ctx, root, time.Minute, trusting(trusted)); err != nil {
			t.Fatal(err)
		}
		if mustRead(t, own) != dispatcher || mustRead(t, own+preSuffix) != userHook {
			t.Fatalf("round %d: not installed:\n%s", round, hookFiles(t, root))
		}
		if _, err := Ensure(ctx, root, time.Minute, trusting(nil)); err != nil {
			t.Fatal(err)
		}
		if mustRead(t, own) != userHook || exists(own+preSuffix) {
			t.Fatalf("round %d: not removed:\n%s", round, hookFiles(t, root))
		}
	}
}

// A move of the user's hook that was cut off leaves one file under both names. A
// check finishes it, whichever way it goes.
func TestCutOffMoveIsFinished(t *testing.T) {
	for _, install := range []bool{true, false} {
		ctx, root, own, trusted := hookRepo(t)
		if err := os.Link(own, own+preSuffix); err != nil {
			t.Fatal(err)
		}
		if !install {
			trusted = nil
		}
		if _, err := Ensure(ctx, root, time.Minute, trusting(trusted)); err != nil {
			t.Fatal(err)
		}
		if install && (mustRead(t, own) != dispatcher || mustRead(t, own+preSuffix) != userHook) {
			t.Errorf("not installed:\n%s", hookFiles(t, root))
		}
		if !install && (mustRead(t, own) != userHook || exists(own+preSuffix)) {
			t.Errorf("not removed:\n%s", hookFiles(t, root))
		}
	}
}

// Everything else at both names is left alone, and so is a cut-off move without the
// lock: another run can be in the middle of it.
func TestHookAtBothNamesIsKept(t *testing.T) {
	for name, tc := range map[string]struct {
		noLock bool
		setup  func(own string) error
	}{
		"two files": {setup: func(own string) error {
			return os.WriteFile(own+preSuffix, []byte("#!/bin/sh\necho other\n"), 0o755) //nolint:gosec // test hook
		}},
		"kept name is a link": {setup: func(own string) error { return os.Symlink(own, own+preSuffix) }},
		"hook is a link": {setup: func(own string) error {
			return errors.Join(os.Rename(own, own+preSuffix), os.Symlink(own+preSuffix, own))
		}},
		"no lock": {noLock: true, setup: func(own string) error { return os.Link(own, own+preSuffix) }},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, root, own, trusted := hookRepo(t)
			if err := tc.setup(own); err != nil {
				t.Skipf("setup: %v", err)
			}
			if tc.noLock {
				blockLock(t, root)
			}
			before := mustRead(t, own) + mustRead(t, own+preSuffix)
			_, err := Ensure(ctx, root, time.Minute, trusting(trusted))
			if err == nil || !strings.Contains(err.Error(), "move one of them away") {
				t.Errorf("installing: %v", err)
			}
			if _, err := Ensure(ctx, root, time.Minute, trusting(nil)); err != nil {
				t.Errorf("removing: %v", err)
			}
			if got := mustRead(t, own) + mustRead(t, own+preSuffix); got != before {
				t.Errorf("changed:\n%s", hookFiles(t, root))
			}
		})
	}
}

// While another process has the lock a check changes nothing, and one that gets its
// turn acts on what is trusted then.
func TestEnsureWaitsForItsTurn(t *testing.T) {
	ctx, root, own, trusted := hookRepo(t)
	release := holdLock(t, root)
	before := hookFiles(t, root)
	var asked, gone atomic.Bool
	var trust Trust = func(context.Context, string) (map[string]string, error) {
		asked.Store(true)
		if gone.Load() {
			return nil, nil
		}
		return trusted, nil
	}
	if _, err := Ensure(ctx, root, 100*time.Millisecond, trust); !errors.Is(err, ErrBusy) {
		t.Errorf("Ensure while the lock is held = %v, want ErrBusy", err)
	}
	if asked.Load() {
		t.Error("read what is trusted before its turn")
	}
	if got := hookFiles(t, root); got != before {
		t.Errorf("changed without its turn:\n%s", got)
	}

	done := make(chan error, 1)
	go func() {
		_, err := Ensure(ctx, root, time.Minute, trust)
		done <- err
	}()
	time.Sleep(300 * time.Millisecond)
	gone.Store(true) // the extension went meanwhile
	release()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if mustRead(t, own) != userHook {
		t.Errorf("acted on what was trusted before its turn:\n%s", hookFiles(t, root))
	}

	// No time left, and the lock is free.
	if _, err := Ensure(ctx, root, -time.Second, trusting(trusted)); err != nil {
		t.Errorf("with no time left: %v", err)
	}
	if mustRead(t, own) != dispatcher {
		t.Error("not installed with no time left")
	}
}

// blockLock makes the lock file one that can't be opened.
func blockLock(t *testing.T, root string) {
	t.Helper()
	if err := os.Mkdir(filepath.Join(root, ".git", "cg-hooks.lock"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// Without a lock a check does its work, and says so only when it changed something.
func TestEnsureWithoutLock(t *testing.T) {
	ctx, root, own, trusted := hookRepo(t)
	blockLock(t, root)
	res, err := Ensure(ctx, root, time.Minute, trusting(trusted))
	if err != nil || res.Unprotected == nil {
		t.Errorf("first check: %+v, %v", res, err)
	}
	if mustRead(t, own) != dispatcher || mustRead(t, own+preSuffix) != userHook {
		t.Errorf("not installed:\n%s", hookFiles(t, root))
	}
	if res, err = Ensure(ctx, root, time.Minute, trusting(trusted)); err != nil || res.Unprotected != nil {
		t.Errorf("nothing to do: %+v, %v", res, err)
	}
	if res, err = Ensure(ctx, root, time.Minute, trusting(nil)); err != nil || res.Unprotected == nil {
		t.Errorf("removal: %+v, %v", res, err)
	}
	if mustRead(t, own) != userHook || exists(own+preSuffix) {
		t.Errorf("not removed:\n%s", hookFiles(t, root))
	}
}

// A hook that can't be read stops nothing but its own change.
func TestUnreadableHookIsSkipped(t *testing.T) {
	ctx, root, own, trusted := hookRepo(t)
	other := hookPath(t, ctx, root, "pre-push")
	if err := os.Mkdir(other, 0o755); err != nil { // no script needs it
		t.Fatal(err)
	}
	res, err := Ensure(ctx, root, time.Minute, trusting(trusted))
	if err != nil || len(res.Skipped) > 0 {
		t.Errorf("a hook no script needs: %+v, %v", res, err)
	}
	if mustRead(t, own) != dispatcher {
		t.Error("the other hook wasn't installed")
	}

	script(t, root, "pre-push", "b", filepath.Join(t.TempDir(), "log"))
	script(t, root, "pre-rebase", "c", filepath.Join(t.TempDir(), "log"))
	res, err = Ensure(ctx, root, time.Minute, trusting(trustAll(t, ctx, root)))
	if err != nil || len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0].Error(), "pre-push") {
		t.Errorf("a hook a script needs: %+v, %v", res, err)
	}
	if mustRead(t, hookPath(t, ctx, root, "pre-rebase")) != dispatcher {
		t.Error("the hook after it wasn't installed")
	}

	// The user's hook that was moved aside can't be read: the dispatcher stays.
	if err := errors.Join(os.Remove(own+preSuffix), os.Mkdir(own+preSuffix, 0o755)); err != nil {
		t.Fatal(err)
	}
	res, err = Ensure(ctx, root, time.Minute, trusting(nil))
	if err != nil || len(res.Skipped) != 1 || !strings.Contains(res.Skipped[0].Error(), "post-commit") {
		t.Errorf("removal: %+v, %v", res, err)
	}
	if mustRead(t, own) != dispatcher || exists(hookPath(t, ctx, root, "pre-rebase")) {
		t.Errorf("after the removal:\n%s", hookFiles(t, root))
	}
}

// A script that can't be read is no script that isn't approved.
func TestUnreadableScriptStopsTheCheck(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("mode bits don't stop this user from reading")
	}
	ctx, root, _, trusted := hookRepo(t)
	ensure(t, ctx, root)
	before := hookFiles(t, root)
	file := filepath.Join(root, DirRel, "post-commit.d", "a")
	if err := os.Chmod(file, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := Ensure(ctx, root, time.Minute, trusting(trusted)); err == nil {
		t.Error("no error")
	}
	if got := hookFiles(t, root); got != before {
		t.Errorf("changed:\n%s", got)
	}
}

func isDispatcher(path string) bool {
	kind, _, err := readHook(path)
	return err == nil && kind == ownHook
}

// A symbolic link is the user's, also when it leads to a file that became cg's
// dispatcher.
func TestLinkToDispatcherIsKept(t *testing.T) {
	setup := func(t *testing.T) (ctx context.Context, root, link string) {
		ctx, root = repo(t)
		writeHook(t, hookPath(t, ctx, root, "pre-commit"), userHook)
		link = hookPath(t, ctx, root, "post-commit")
		if err := os.Symlink("pre-commit", link); err != nil {
			t.Skipf("no symbolic links: %v", err)
		}
		return ctx, root, link
	}
	kept := func(t *testing.T, link string) {
		t.Helper()
		if to, err := os.Readlink(link); err != nil || to != "pre-commit" {
			t.Errorf("the user's link: %q, %v", to, err)
		}
	}
	log := filepath.Join(t.TempDir(), "log")
	t.Run("no script for the link's hook", func(t *testing.T) {
		ctx, root, link := setup(t)
		script(t, root, "pre-commit", "a", log)
		ensure(t, ctx, root)
		ensure(t, ctx, root)
		kept(t, link)
	})
	t.Run("moved aside and put back", func(t *testing.T) {
		ctx, root, link := setup(t)
		script(t, root, "post-commit", "a", log)
		ensure(t, ctx, root)
		script(t, root, "pre-commit", "a", log)
		ensure(t, ctx, root)
		kept(t, link+preSuffix)
		if err := os.Remove(filepath.Join(root, DirRel, "post-commit.d", "a")); err != nil {
			t.Fatal(err)
		}
		ensure(t, ctx, root)
		kept(t, link)
	})
}

// A read-only hook is moved and put back like any other; on Windows a rename can't
// replace such a file.
func TestReadOnlyHook(t *testing.T) {
	ctx, root, own, trusted := hookRepo(t)
	if err := os.Chmod(own, 0o444); err != nil { //nolint:gosec // the case under test
		t.Fatal(err)
	}
	if _, err := Ensure(ctx, root, time.Minute, trusting(trusted)); err != nil {
		t.Fatal(err)
	}
	if mustRead(t, own) != dispatcher || mustRead(t, own+preSuffix) != userHook {
		t.Fatalf("not installed:\n%s", hookFiles(t, root))
	}
	if _, err := Ensure(ctx, root, time.Minute, trusting(nil)); err != nil {
		t.Fatal(err)
	}
	if mustRead(t, own) != userHook || exists(own+preSuffix) {
		t.Errorf("not put back:\n%s", hookFiles(t, root))
	}
}

// Only git's answer that core.hooksPath isn't set counts as that; an empty value doesn't.
func TestEmptyHooksPathIsSet(t *testing.T) {
	ctx, root, own, trusted := hookRepo(t)
	git(t, ctx, root, "config", "core.hooksPath", "")
	if _, err := Ensure(ctx, root, time.Minute, trusting(trusted)); !errors.Is(err, ErrHooksPath) {
		t.Errorf("Ensure = %v, want ErrHooksPath", err)
	}
	if mustRead(t, own) != userHook {
		t.Error("installed a dispatcher")
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// A hook of the user's that only mentions the marker is the user's, at both names.
func TestHookThatMentionsMarkerIsKept(t *testing.T) {
	for name, mine := range map[string]string{
		"further down":           "#!/bin/sh\n# not a " + marker + "\n" + marker + "\nexit 1\n",
		"return inside the line": "#!/bin/sh\n# cg-git-\rhook-dispatcher\nexit 1\n",
	} {
		t.Run(name, func(t *testing.T) { keepsHook(t, mine) })
	}
}

func keepsHook(t *testing.T, mine string) {
	t.Helper()
	ctx, root, own, trusted := hookRepo(t)
	writeHook(t, own, mine)
	if _, err := Ensure(ctx, root, time.Minute, trusting(nil)); err != nil {
		t.Fatal(err)
	}
	if mustRead(t, own) != mine {
		t.Fatal("removed the user's hook at the hook's name")
	}
	if _, err := Ensure(ctx, root, time.Minute, trusting(trusted)); err != nil {
		t.Fatal(err)
	}
	if mustRead(t, own) != dispatcher || mustRead(t, own+preSuffix) != mine {
		t.Fatalf("not installed:\n%s", hookFiles(t, root))
	}
	if _, err := Ensure(ctx, root, time.Minute, trusting(nil)); err != nil {
		t.Fatal(err)
	}
	if mustRead(t, own) != mine || exists(own+preSuffix) {
		t.Errorf("not put back:\n%s", hookFiles(t, root))
	}
}

// failStep lets the n-th call of one of the steps that move a hook fail.
func failStep(t *testing.T, step *func(string) error, n int) {
	t.Helper()
	orig := *step
	t.Cleanup(func() { *step = orig })
	*step = func(path string) error {
		n--
		if n == 0 {
			return errors.New("made to fail")
		}
		return orig(path)
	}
}

// When the dispatcher can't be put in place, a hook that is a link is back at its
// name: git takes a missing hook for one that passes.
func TestFailedInstallPutsLinkBack(t *testing.T) {
	ctx, root, own, trusted := hookRepo(t)
	target := own + ".mine"
	if err := os.Rename(own, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, own); err != nil {
		t.Skipf("no symbolic links: %v", err)
	}
	orig := renameFile
	t.Cleanup(func() { renameFile = orig })
	renameFile = func(from, to string) error {
		if to == own && strings.Contains(from, ".cg-tmp-") {
			return errors.New("made to fail")
		}
		return orig(from, to)
	}
	if _, err := Ensure(ctx, root, time.Minute, trusting(trusted)); err == nil {
		t.Error("no error")
	}
	if to, err := os.Readlink(own); err != nil || to != target || exists(own+preSuffix) {
		t.Errorf("link %q, %v:\n%s", to, err, hookFiles(t, root))
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(own), ".*cg-tmp-*")); len(left) > 0 {
		t.Errorf("temp files left: %v", left)
	}
}

// A lookup that fails doesn't say that there is no hook to put back.
func TestFailedLookupKeepsDispatcher(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a name that is too long fails in another way")
	}
	path := filepath.Join(t.TempDir(), strings.Repeat("h", 252)) // with .pre-cg, too long
	writeHook(t, path, dispatcher)
	changed, err := uninstall(path, true)
	var unread *unreadableError
	if changed || !errors.As(err, &unread) {
		t.Errorf("uninstall = %v, %v", changed, err)
	}
	if !isDispatcher(path) {
		t.Error("the dispatcher is gone")
	}
	writeHook(t, path, userHook)
	if changed, err := uninstall(path, true); changed || err != nil {
		t.Errorf("uninstall beside a hook of the user's = %v, %v", changed, err)
	}
}

// Where git has no work tree there is nothing to check and nothing to say.
func TestNoWorkTreeIsSilent(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	bare, pointer := filepath.Join(dir, "bare.git"), filepath.Join(dir, "pointer")
	git(t, ctx, dir, "init", "--quiet", "--bare", bare)
	if err := os.Mkdir(pointer, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pointer, ".git"), []byte("gitdir: "+filepath.ToSlash(bare)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{bare, pointer} {
		if res, err := Ensure(ctx, d, time.Minute, trusting(nil)); err != nil || res.Root != "" {
			t.Errorf("%s: %+v, %v", d, res, err)
		}
	}
}

// A dispatcher at the kept name goes at once when there is no hook.
func TestLeftoverDispatcherGoesAtOnce(t *testing.T) {
	ctx, root, own, _ := hookRepo(t)
	if err := os.Remove(own); err != nil {
		t.Fatal(err)
	}
	writeHook(t, own+preSuffix, dispatcher)
	if _, err := Ensure(ctx, root, time.Minute, trusting(nil)); err != nil {
		t.Fatal(err)
	}
	if exists(own) || exists(own+preSuffix) {
		t.Errorf("left behind:\n%s", hookFiles(t, root))
	}
}

// A removal without the lock that stops halfway still says that it wasn't
// protected.
func TestHalfRemovalCountsAsChange(t *testing.T) {
	for name, tc := range map[string]struct {
		setup func(own string) error
		fails int // which removal
	}{
		"no hook": {fails: 1, setup: func(own string) error { return os.Rename(own, own+preSuffix) }},
		"two dispatchers": {fails: 2, setup: func(own string) error {
			return errors.Join(
				os.WriteFile(own, []byte(dispatcher), 0o755),           //nolint:gosec // test hook
				os.WriteFile(own+preSuffix, []byte(dispatcher), 0o755), //nolint:gosec // test hook
			)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, root, own, _ := hookRepo(t)
			blockLock(t, root)
			// The list is written now, so that only the hook changes below.
			if _, err := Ensure(ctx, root, time.Minute, trusting(nil)); err != nil {
				t.Fatal(err)
			}
			if err := tc.setup(own); err != nil {
				t.Fatal(err)
			}
			failStep(t, &removeFile, tc.fails)
			res, err := Ensure(ctx, root, time.Minute, trusting(nil))
			if err == nil || res.Unprotected == nil {
				t.Errorf("Ensure = %+v, %v", res, err)
			}
		})
	}
}

// A dispatcher that an editor saved with Windows line ends or a byte order mark is
// still cg's own.
func TestEditedDispatcherIsOwn(t *testing.T) {
	for name, body := range map[string]string{
		"line ends":       strings.ReplaceAll(dispatcher, "\n", "\r\n"),
		"byte order mark": "\ufeff" + dispatcher,
	} {
		t.Run(name, func(t *testing.T) {
			ctx, root, own, trusted := hookRepo(t)
			writeHook(t, own, body)
			if _, err := Ensure(ctx, root, time.Minute, trusting(trusted)); err != nil {
				t.Fatal(err)
			}
			if mustRead(t, own) != dispatcher || exists(own+preSuffix) {
				t.Errorf("not written anew:\n%s", hookFiles(t, root))
			}
			writeHook(t, own, body)
			if _, err := Ensure(ctx, root, time.Minute, trusting(nil)); err != nil {
				t.Fatal(err)
			}
			if exists(own) {
				t.Errorf("not removed:\n%s", hookFiles(t, root))
			}
		})
	}
}

// With GIT_DIR and GIT_WORK_TREE set, git knows the work tree from outside it too.
func TestWorkTreeFromOutside(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	tree, gitDir := filepath.Join(dir, "ws"), filepath.Join(dir, "elsewhere.git")
	git(t, ctx, dir, "init", "--quiet", "--separate-git-dir", gitDir, tree)
	t.Setenv("GIT_DIR", gitDir)
	t.Setenv("GIT_WORK_TREE", tree)
	root, err := MainWorktree(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	got, err1 := os.Stat(root)
	want, err2 := os.Stat(tree)
	if err1 != nil || err2 != nil || !os.SameFile(got, want) {
		t.Errorf("MainWorktree = %q, want %q", root, tree)
	}
}

// The dispatcher is written before the user's hook moves: when that fails, the hook
// hasn't moved.
func TestFailedWriteLeavesLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a name that is too long fails in another way")
	}
	// Short enough with .pre-cg, too long as a temp file.
	path := filepath.Join(t.TempDir(), strings.Repeat("h", 245))
	if err := os.Symlink("mine", path); err != nil {
		t.Fatal(err)
	}
	moved := false
	orig := renameFile
	t.Cleanup(func() { renameFile = orig })
	renameFile = func(from, to string) error {
		moved = true
		return orig(from, to)
	}
	if changed, err := install(path, true); changed || err == nil {
		t.Errorf("install = %v, %v", changed, err)
	}
	if to, err := os.Readlink(path); moved || err != nil || to != "mine" {
		t.Errorf("moved %v, link %q, %v", moved, to, err)
	}
}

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

	"github.com/mnemcik/consigliere/internal/gitbash"
	"github.com/mnemcik/consigliere/internal/gitx"
)

// hookScript writes an executable script with the given body for hook.
func hookScript(t *testing.T, root, hook, name, body string) {
	t.Helper()
	dir := filepath.Join(root, DirRel, hook+".d")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeHook(t, filepath.Join(dir, name), "#!/bin/sh\n"+body+"\n")
}

// runDispatcher starts the installed hook as git would, with exactly this input,
// and returns what it printed. ignorePipe starts it with SIGPIPE ignored.
func runDispatcher(t *testing.T, ctx context.Context, root, hook, input string, ignorePipe bool, args ...string) (string, error) {
	t.Helper()
	sh := "sh"
	if runtime.GOOS == "windows" {
		found, ok := gitbash.Find(root)
		if !ok {
			t.Skip("Git Bash not found")
		}
		sh = found
	}
	args = append([]string{filepath.ToSlash(hookPath(t, ctx, root, hook))}, args...)
	if ignorePipe {
		args = append([]string{"-c", `trap '' PIPE; exec "$0" "$@"`}, args...)
	}
	cmd := exec.CommandContext(ctx, sh, args...) //nolint:gosec // test hook
	cmd.Dir = root
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// #500: the dispatcher runs everything also where no temporary file can be made.
func TestDispatcherNeedsNoTemporaryFolder(t *testing.T) {
	ctx, root := repo(t)
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	writeHook(t, hookPath(t, ctx, root, "post-commit"), "#!/bin/sh\necho mine >> \""+log+"\"\n")
	script(t, root, "post-commit", "a", log)
	script(t, root, "pre-commit", "check", log)
	ensure(t, ctx, root)

	// macOS's mktemp doesn't go by TMPDIR; git on Windows can put its own folders
	// before this one in PATH.
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	writeHook(t, filepath.Join(bin, "mktemp"), "#!/bin/sh\necho 'mktemp: not permitted' >&2\nexit 1\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TMPDIR", filepath.Join(dir, "missing"))
	git(t, ctx, root, "commit", "--quiet", "--allow-empty", "-m", "one")
	if got, want := read(t, log), "check \nmine\na \n"; got != want {
		t.Errorf("ran %q, want %q", got, want)
	}
}

// Every script, and the user's own hook, gets the input byte for byte.
func TestDispatcherPassesInputExactly(t *testing.T) {
	ctx, root := repo(t)
	dir := t.TempDir()
	save := func(name string) string { return `cat > "` + filepath.Join(dir, name) + `"` }
	writeHook(t, hookPath(t, ctx, root, "post-rewrite"), "#!/bin/sh\n"+save("mine")+"\n")
	hookScript(t, root, "post-rewrite", "a", save("a"))
	hookScript(t, root, "post-rewrite", "b", save("b"))
	hookScript(t, root, "post-rewrite", "c",
		`while read -r line; do last=$line; done; printf '%s' "$last" > "`+filepath.Join(dir, "last")+`"`)
	hookScript(t, root, "post-rewrite", "d", `printf '%s' "${input-unset}" > "`+filepath.Join(dir, "env")+`"`)
	ensure(t, ctx, root)
	t.Setenv("input", "from outside")
	for _, tc := range []struct{ name, input, last string }{
		{"one line", "old new\n", "old new"},
		{"several lines", "1 2\n%s \\n 'x' \"y\" $HOME\n\xff\xc3 z\n", "\xff\xc3 z"},
		{"line ends at the end", "1 2\n\n\n", ""},
		{"no line end", "1 2\n3 4", "1 2"},
		{"empty", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, f := range []string{"mine", "a", "b", "last", "env"} {
				_ = os.Remove(filepath.Join(dir, f))
			}
			if out, err := runDispatcher(t, ctx, root, "post-rewrite", tc.input, false, "amend"); err != nil || out != "" {
				t.Errorf("%v, printed %q", err, out)
			}
			for _, f := range []string{"mine", "a", "b"} {
				if got := mustRead(t, filepath.Join(dir, f)); got != tc.input {
					t.Errorf("%s got %q, want %q", f, got, tc.input)
				}
			}
			if got := mustRead(t, filepath.Join(dir, "last")); got != tc.last {
				t.Errorf("while read saw %q last, want %q", got, tc.last)
			}
			if got := mustRead(t, filepath.Join(dir, "env")); got != "unset" {
				t.Errorf("a script found the input in its environment: %q", got)
			}
		})
	}
}

// Bash takes allexport from an exported SHELLOPTS, other shells don't. The input
// stays out of the scripts' environment all the same.
func TestDispatcherNeverExportsInput(t *testing.T) {
	ctx, root := repo(t)
	env := filepath.Join(t.TempDir(), "env")
	hookScript(t, root, "post-rewrite", "a", `printf '%s' "${input-unset}" > "`+env+`"`)
	ensure(t, ctx, root)
	t.Setenv("SHELLOPTS", "allexport")
	// The output isn't checked: Bash 3.2 itself complains about this SHELLOPTS.
	if out, err := runDispatcher(t, ctx, root, "post-rewrite", "old new\n", false); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := mustRead(t, env); got != "unset" {
		t.Errorf("a script found the input in its environment: %q", got)
	}
}

// A script that leaves a large input unread disturbs neither the next one nor the
// output.
func TestDispatcherWithUnreadInput(t *testing.T) {
	ctx, root := repo(t)
	got := filepath.Join(t.TempDir(), "got")
	hookScript(t, root, "pre-push", "a", "exit 0")
	hookScript(t, root, "pre-push", "b", `cat > "`+got+`"`)
	ensure(t, ctx, root)
	input := strings.Repeat("refs/heads/x 0123456789 refs/heads/x 0123456789\n", 4000) // more than a pipe holds
	for _, tc := range []struct {
		name, shellopts string
		ignorePipe      bool
	}{
		{"as usual", "", false},
		{"SIGPIPE ignored", "", true},
		{"pipefail", "pipefail", false}, // Bash takes it from there, other shells don't
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.ignorePipe && runtime.GOOS == "windows" {
				t.Skip("no SIGPIPE to ignore on Windows")
			}
			if tc.shellopts != "" {
				t.Setenv("SHELLOPTS", tc.shellopts)
			}
			_ = os.Remove(got)
			out, err := runDispatcher(t, ctx, root, "pre-push", input, tc.ignorePipe, "origin", "url")
			if err != nil || out != "" {
				t.Errorf("%v, printed %q", err, out)
			}
			if b := mustRead(t, got); b != input {
				t.Errorf("the second script got %d bytes, want %d", len(b), len(input))
			}
		})
	}
}

// The result of a pre-push script that doesn't read its input is what counts, and
// the exit code is that of the last one that failed.
func TestDispatcherExitCode(t *testing.T) {
	ctx, root := repo(t)
	remote := filepath.Join(filepath.Dir(root), "remote.git")
	git(t, ctx, "", "init", "--quiet", "--bare", remote)
	hookScript(t, root, "pre-push", "a", "exit 0")
	ensure(t, ctx, root)
	git(t, ctx, root, "push", "--quiet", remote, "main:refs/heads/one")

	hookScript(t, root, "pre-push", "b", "exit 3")
	hookScript(t, root, "pre-push", "c", "exit 5")
	hookScript(t, root, "pre-push", "d", "exit 0")
	ensure(t, ctx, root)
	if _, err := gitx.Run(ctx, root, "push", "--quiet", remote, "main:refs/heads/two"); err == nil {
		t.Error("the push went through despite a failing pre-push script")
	}
	_, err := runDispatcher(t, ctx, root, "pre-push", "x\n", false)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 5 {
		t.Errorf("got %v, want exit code 5", err)
	}
}

// The dispatcher of an earlier release is replaced, and the user's own hook kept.
func TestEnsureReplacesReleasedDispatcher(t *testing.T) {
	ctx, root := repo(t)
	old, err := os.ReadFile(filepath.Join("testdata", "dispatcher-2.12.0.sh"))
	if err != nil {
		t.Fatal(err)
	}
	own := hookPath(t, ctx, root, "post-commit")
	writeHook(t, own, string(old))
	writeHook(t, own+preSuffix, userHook)
	script(t, root, "post-commit", "a", filepath.Join(t.TempDir(), "log"))
	ensure(t, ctx, root)
	if got := mustRead(t, own); got != dispatcher {
		t.Errorf("not replaced:\n%s", got)
	}
	if got := mustRead(t, own+preSuffix); got != userHook {
		t.Errorf("the user's hook is now %q", got)
	}
}

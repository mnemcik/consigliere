package worktree

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
)

func TestValidSlug(t *testing.T) {
	good := []string{"a", "a1", "my-slug", "feat.x", "x_y-1"}
	bad := []string{"", "-x", ".x", "_x", "Upper", "has space", "a/b"}
	for _, s := range good {
		if !ValidSlug(s) {
			t.Errorf("expected %q to be valid", s)
		}
	}
	for _, s := range bad {
		if ValidSlug(s) {
			t.Errorf("expected %q to be invalid", s)
		}
	}
}

func TestWorktreePath(t *testing.T) {
	// abs turns a Unix-style absolute path into one that is absolute on this OS.
	abs := func(p string) string {
		if runtime.GOOS == "windows" {
			return `C:` + filepath.FromSlash(p)
		}
		return p
	}
	tests := []struct {
		name string
		opt  Options
		slug string
		want string
	}{
		{"default prefix = root", Options{Root: abs("/ws")}, "x", abs("/ws--x")},
		{"absolute prefix", Options{Root: abs("/ws"), Prefix: abs("/other")}, "x", abs("/other--x")},
		{"relative prefix resolved against root", Options{Root: abs("/ws"), Prefix: "wt"}, "x", abs("/ws/wt--x")},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.opt.worktreePath(tc.slug); got != tc.want {
				t.Errorf("worktreePath = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCreateInvalidSlug(t *testing.T) {
	// No git needed: validation happens before any git call.
	_, err := Create(context.Background(), "Bad Slug", Options{}, &bytes.Buffer{})
	var coded *cgerr.CodedError
	if !errors.As(err, &coded) || coded.ExitCode() != cgerr.ExitUsage {
		t.Fatalf("expected ExitUsage coded error, got %v", err)
	}
}

// setupWorkspace builds a bare "origin" with a main branch and a clone acting as
// the main workspace root, returning (ctx, root). Skips when git is unavailable.
func setupWorkspace(t *testing.T) (ctx context.Context, root string) {
	t.Helper()
	if !gitx.Available() {
		t.Skip("git not available on PATH")
	}
	ctx = context.Background()
	base := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(base); err == nil {
		base = resolved
	}

	origin := filepath.Join(base, "origin.git")
	mustGit(t, ctx, "", "init", "--bare", "--initial-branch=main", origin)

	root = filepath.Join(base, "ws")
	mustGit(t, ctx, "", "clone", "--quiet", origin, root)
	mustGit(t, ctx, root, "config", "user.email", "test@example.com")
	mustGit(t, ctx, root, "config", "user.name", "Test")
	mustGit(t, ctx, root, "config", "commit.gpgsign", "false")
	mustGit(t, ctx, root, "commit", "--allow-empty", "-m", "init")
	mustGit(t, ctx, root, "push", "--quiet", "-u", "origin", "main")
	return ctx, root
}

func mustGit(t *testing.T, ctx context.Context, dir string, args ...string) {
	t.Helper()
	if _, err := gitx.Run(ctx, dir, args...); err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
}

func defaultOpts(root string) Options {
	return Options{Root: root, BranchPrefix: "session/", LandingBranch: "main"}
}

func TestCreateFresh(t *testing.T) {
	ctx, root := setupWorkspace(t)
	var log bytes.Buffer

	path, err := Create(ctx, "feature", defaultOpts(root), &log)
	if err != nil {
		t.Fatalf("Create: %v\nlog: %s", err, log.String())
	}
	want := root + "--feature"
	if path != want {
		t.Errorf("path = %q, want %q", path, want)
	}
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		t.Errorf("expected worktree dir at %q", path)
	}
	if !gitx.RefExists(ctx, root, "refs/heads/session/feature") {
		t.Error("expected branch session/feature to exist")
	}
}

func TestCreateReuseClean(t *testing.T) {
	ctx, root := setupWorkspace(t)
	var log bytes.Buffer
	if _, err := Create(ctx, "reuse", defaultOpts(root), &log); err != nil {
		t.Fatalf("first Create: %v", err)
	}
	// Second call on a clean worktree should reuse, not error.
	path, err := Create(ctx, "reuse", defaultOpts(root), &log)
	if err != nil {
		t.Fatalf("second Create: %v", err)
	}
	if path != root+"--reuse" {
		t.Errorf("path = %q, want %q", path, root+"--reuse")
	}
}

func TestCreateUnlandedBlocksWithoutForce(t *testing.T) {
	ctx, root := setupWorkspace(t)
	var log bytes.Buffer
	path, err := Create(ctx, "wip", defaultOpts(root), &log)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	// Make an unlanded commit in the worktree.
	mustGit(t, ctx, path, "commit", "--allow-empty", "-m", "wip work")

	// Re-create without force → ExitDirty.
	_, err = Create(ctx, "wip", defaultOpts(root), &log)
	var coded *cgerr.CodedError
	if !errors.As(err, &coded) || coded.ExitCode() != cgerr.ExitDirty {
		t.Fatalf("expected ExitDirty, got %v", err)
	}

	// With force → reuse succeeds.
	opts := defaultOpts(root)
	opts.Force = true
	if _, err := Create(ctx, "wip", opts, &log); err != nil {
		t.Fatalf("Create --force: %v", err)
	}
}

// The unlanded-commits hint neutralises the worktree path, quotes
// it in the command, and gives no command for a path that neutralising changed.
func TestCreateUnlandedHintPath(t *testing.T) {
	cases := map[string]bool{"my ws": true} // prefix base name → command expected
	if runtime.GOOS != "windows" {          // Windows refuses control characters in names
		// A newline isn't tried: git worktree list can't name such a
		// worktree, so Create never reaches this hint for it.
		cases["ws\tx"] = false
		cases["ws\x1b[2J"] = false
	}
	for base, printable := range cases {
		ctx, root := setupWorkspace(t)
		opts := defaultOpts(root)
		opts.Prefix = filepath.Join(filepath.Dir(root), base)
		var log bytes.Buffer
		path, err := Create(ctx, "wip", opts, &log)
		if err != nil {
			t.Fatalf("%q: Create: %v\n%s", base, err, log.String())
		}
		if strings.Contains(log.String(), path) != printable || !strings.Contains(log.String(), session.Neutralise(path)) {
			t.Errorf("%q: creating log not neutralised:\n%s", base, log.String())
		}
		// A commit subject can hold any character too.
		mustGit(t, ctx, path, "commit", "--allow-empty", "-m", "wip \x1b[2J work")
		log.Reset()
		_, err = Create(ctx, "wip", opts, &log)
		var coded *cgerr.CodedError
		if !errors.As(err, &coded) || coded.ExitCode() != cgerr.ExitDirty {
			t.Fatalf("%q: expected ExitDirty, got %v", base, err)
		}
		out := log.String() + err.Error()
		shown := session.Neutralise(path)
		if strings.Contains(out, path) != printable || !strings.Contains(out, shown) {
			t.Errorf("%q: path not neutralised (want %q):\n%s", base, shown, out)
		}
		cmd := "(cd " + session.ShellWord(path) + " && cg worktree land)"
		if strings.Contains(log.String(), cmd) != printable {
			t.Errorf("%q: command %q present=%v, want %v:\n%s", base, cmd, !printable, printable, log.String())
		}
		if strings.Contains(out, "\x1b") || !strings.Contains(log.String(), "wip ?[2J work") {
			t.Errorf("%q: commit subject not neutralised:\n%q", base, log.String())
		}
		if !printable && (strings.Contains(log.String(), "(cd ") || !strings.Contains(log.String(), "no command is given")) {
			t.Errorf("%q: a command is still given:\n%s", base, log.String())
		}
	}
}

// An error CreateOn returns reads neutralised and still carries its exit code.
func TestCreateOnErrorNeutralised(t *testing.T) {
	err := neutralError{err: cgerr.New(cgerr.ExitDirty, "at %s", "/x/a\x1b[2Jb")}
	if got := err.Error(); got != "at /x/a?[2Jb" {
		t.Errorf("Error() = %q", got)
	}
	// A multi-line error keeps its line breaks; one inside the prefix (in this
	// worktree's path or a sibling's) or the branch doesn't.
	ml := neutralError{
		err: errors.New("fatal: '/x/a\nb--s' exists\nused at '/x/a\nb--t'\nbranch 'p\nq/s'\nhint: \x1b[2J"),
		raw: []string{"/x/a\nb", "p\nq/s"},
	}
	if got, want := ml.Error(), "fatal: '/x/a?b--s' exists\nused at '/x/a?b--t'\nbranch 'p?q/s'\nhint: ?[2J"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	var coded *cgerr.CodedError
	if !errors.As(error(err), &coded) || coded.ExitCode() != cgerr.ExitDirty {
		t.Errorf("exit code lost: %v", err)
	}
}

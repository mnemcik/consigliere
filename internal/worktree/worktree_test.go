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

// The unlanded-commits hint quotes the worktree path in its command, and the
// commit subjects it lists are neutralised.
func TestCreateUnlandedHintPath(t *testing.T) {
	ctx, root := setupWorkspace(t)
	opts := defaultOpts(root)
	opts.Prefix = filepath.Join(filepath.Dir(root), "my ws")
	var log bytes.Buffer
	path, err := Create(ctx, "wip", opts, &log)
	if err != nil {
		t.Fatalf("Create: %v\n%s", err, log.String())
	}
	// A commit subject can hold any character.
	mustGit(t, ctx, path, "commit", "--allow-empty", "-m", "wip \x1b[2J work")
	log.Reset()
	_, err = Create(ctx, "wip", opts, &log)
	var coded *cgerr.CodedError
	if !errors.As(err, &coded) || coded.ExitCode() != cgerr.ExitDirty {
		t.Fatalf("expected ExitDirty, got %v", err)
	}
	if cmd := "(cd " + session.ShellWord(path) + " && cg worktree land)"; !strings.Contains(log.String(), cmd) {
		t.Errorf("hint lacks %q:\n%s", cmd, log.String())
	}
	if out := log.String() + err.Error(); strings.Contains(out, "\x1b") || !strings.Contains(log.String(), "wip ?[2J work") {
		t.Errorf("commit subject not neutralised:\n%q", out)
	}
}

// A worktree path that neutralising would change is refused before any git
// call, with the path neutralised in the error.
func TestCreateRefusesUnprintablePath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows refuses control characters in names")
	}
	for _, base := range []string{"ws\tx", "ws\x1b[2J", "ws\nfake line"} {
		ctx, root := setupWorkspace(t)
		opts := defaultOpts(root)
		opts.Prefix = filepath.Join(filepath.Dir(root), base)
		path := opts.Path("wip")
		var log bytes.Buffer
		_, err := Create(ctx, "wip", opts, &log)
		var coded *cgerr.CodedError
		if !errors.As(err, &coded) || coded.ExitCode() != cgerr.ExitUsage {
			t.Fatalf("%q: expected ExitUsage, got %v", base, err)
		}
		out := log.String() + err.Error()
		if strings.Contains(out, path) || !strings.Contains(err.Error(), session.Neutralise(path)) {
			t.Errorf("%q: path not neutralised:\n%q", base, out)
		}
		if _, serr := os.Stat(path); !errors.Is(serr, os.ErrNotExist) {
			t.Errorf("%q: worktree was created (%v)", base, serr)
		}
		if br, _ := gitx.Run(ctx, root, "branch", "--list", "session/wip"); br != "" {
			t.Errorf("%q: branch was created: %q", base, br)
		}
	}
}

// The branch carries worktree.branchPrefix from .cg.json: messages print it
// neutralised, and the branch-delete hint quotes it, or gives no command for
// a name that neutralising changed.
func TestCreateOrphanBranchHint(t *testing.T) {
	for prefix, printable := range map[string]bool{"a$(b)/": true, "x\u202e/": false} {
		ctx, root := setupWorkspace(t)
		opts := defaultOpts(root)
		opts.BranchPrefix = prefix
		var log bytes.Buffer
		path, err := Create(ctx, "s", opts, &log)
		if err != nil {
			t.Fatalf("%q: Create: %v\n%s", prefix, err, log.String())
		}
		mustGit(t, ctx, path, "commit", "--allow-empty", "-m", "wip")
		mustGit(t, ctx, root, "worktree", "remove", path)
		branch := prefix + "s"
		log.Reset()
		_, err = Create(ctx, "s", opts, &log)
		var coded *cgerr.CodedError
		if !errors.As(err, &coded) || coded.ExitCode() != cgerr.ExitDirty {
			t.Fatalf("%q: expected ExitDirty, got %v", prefix, err)
		}
		out := log.String() + err.Error()
		if strings.Contains(out, branch) != printable || !strings.Contains(out, session.Neutralise(branch)) {
			t.Errorf("%q: branch not neutralised:\n%q", prefix, out)
		}
		cmd := "git branch -D " + session.ShellWord(branch) + ")"
		if strings.Contains(log.String(), cmd) != printable {
			t.Errorf("%q: command %q present=%v, want %v:\n%s", prefix, cmd, !printable, printable, log.String())
		}
		if !printable && (strings.Contains(log.String(), "(git branch -D ") || !strings.Contains(log.String(), "no command is given")) {
			t.Errorf("%q: a command is still given:\n%s", prefix, log.String())
		}
	}
}

// An error CreateOn returns reads neutralised and still carries its exit code.
func TestCreateOnErrorNeutralised(t *testing.T) {
	err := neutralError{err: cgerr.New(cgerr.ExitDirty, "at %s", "/x/a\x1b[2Jb")}
	if got := err.Error(); got != "at /x/a?[2Jb" {
		t.Errorf("Error() = %q", got)
	}
	// A multi-line error stays on one line, its line breaks shown as " | ",
	// so a line break inside a value it quotes (the prefix, the branch, a
	// sibling's path) can't start a line either.
	ml := neutralError{err: errors.New("fatal: '/w\nx\ny/s' is not valid\nhint: \x1b[2J")}
	if got, want := ml.Error(), "fatal: '/w | x | y/s' is not valid | hint: ?[2J"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	var coded *cgerr.CodedError
	if !errors.As(error(err), &coded) || coded.ExitCode() != cgerr.ExitDirty {
		t.Errorf("exit code lost: %v", err)
	}
}

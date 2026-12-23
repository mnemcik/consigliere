package worktree

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/ignored"
)

const openFiles = "undecided ignored files in worktree"

// guardFixture is a workspace that ignores build/, tmp/, *.env and .DS_Store, with
// a landed worktree "one", and options to remove it with the check.
func guardFixture(t *testing.T) (ctx context.Context, root, wt string, opt *RemoveOptions) {
	t.Helper()
	ctx, root = setupWorkspace(t)
	if err := os.WriteFile(filepath.Join(root, ".git", "info", "exclude"), []byte("build/\ntmp/\n*.env\n.DS_Store\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wt, err := Create(ctx, "one", defaultOpts(root), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	return ctx, root, wt, &RemoveOptions{Options: defaultOpts(root), CheckIgnored: true}
}

func putFile(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// refused runs the removal, which must keep the worktree, the branch and every
// ignored file, and returns its message and what it logged.
func refused(t *testing.T, ctx context.Context, wt string, opt *RemoveOptions) (msg, log string) {
	t.Helper()
	before, err := gitx.WorktreeIgnored(ctx, wt)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err = RemoveWith(ctx, "one", opt, &out)
	wantKept(t, err, wt)
	after, lerr := gitx.WorktreeIgnored(ctx, wt)
	if lerr != nil || strings.Join(before.Paths, "\n") != strings.Join(after.Paths, "\n") {
		t.Errorf("ignored files before %q, after %q (%v)", before.Paths, after.Paths, lerr)
	}
	if !gitx.RefExists(ctx, opt.Root, "refs/heads/session/one") {
		t.Error("the branch is gone")
	}
	return err.Error(), out.String()
}

func removed(t *testing.T, ctx context.Context, wt string, opt *RemoveOptions) (log string) {
	t.Helper()
	var out bytes.Buffer
	if err := RemoveWith(ctx, "one", opt, &out); err != nil {
		t.Fatalf("remove: %v\n%s", err, out.String())
	}
	if _, err := os.Stat(wt); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the worktree is still there: %v", err)
	}
	return out.String()
}

// B6.4, B7: an undecided path stops the removal, also a forced one, and lists all
// of them as cg worktree ignored does; decided ones go and are named.
func TestRemoveCheckIgnored(t *testing.T) {
	ctx, root, wt, opt := guardFixture(t)
	putFile(t, root, "a.env", "same")
	putFile(t, wt, "a.env", "same")
	putFile(t, wt, "b.env", "only here")
	putFile(t, wt, ".DS_Store", "x")
	putFile(t, wt, "build/out", "x")
	for _, force := range []bool{false, true} {
		opt.Force = force
		msg, log := refused(t, ctx, wt, opt)
		if !strings.HasPrefix(msg, openFiles) {
			t.Errorf("force %v: message %q", force, msg)
		}
		for _, line := range []string{"undecided\tb.env\tnot in the main checkout\n", "undecided\tbuild/\tundecided in it: out\n"} {
			if !strings.Contains(log, line) {
				t.Errorf("force %v: log lacks %q:\n%s", force, line, log)
			}
		}
		if strings.Contains(log, "a.env") || strings.Contains(log, ".DS_Store") {
			t.Errorf("force %v: the log names decided paths:\n%s", force, log)
		}
	}
	opt.Force = false
	opt.Discard = []string{"b.env"}
	if msg, log := refused(t, ctx, wt, opt); !strings.HasPrefix(msg, openFiles) || strings.Contains(log, "b.env") {
		t.Errorf("one of two named: %q\n%s", msg, log)
	}
	opt.Discard = []string{"b.env", "build"}
	log := removed(t, ctx, wt, opt)
	for _, line := range []string{
		"  a.env: the main checkout has the same\n", "  .DS_Store: Finder's view settings\n",
		"  b.env: named with --discard\n", "  build/: named with --discard\n",
	} {
		if !strings.Contains(log, line) {
			t.Errorf("log lacks %q:\n%s", line, log)
		}
	}
}

// B7: with no ignored file the worktree goes, and nothing is listed.
func TestRemoveCheckIgnoredNothing(t *testing.T) {
	ctx, _, wt, opt := guardFixture(t)
	if log := removed(t, ctx, wt, opt); strings.Contains(log, "ignored") {
		t.Errorf("log:\n%s", log)
	}
}

// B6: the order of the refusals. Only the last one has the message the wrap
// matches.
func TestRemoveCheckIgnoredOrder(t *testing.T) {
	ctx, root, wt, opt := guardFixture(t)
	putFile(t, wt, "b.env", "only here")
	own, err := gitx.RunClean(ctx, wt, "rev-parse", "--absolute-git-dir")
	if err != nil {
		t.Fatal(err)
	}
	modules := filepath.Join(gitx.OSPath(own), "modules")
	putFile(t, modules, "sub/HEAD", "x")
	mustGit(t, ctx, root, "worktree", "lock", wt)
	opt.Discard = []string{"nothing"}

	expect := func(want string) {
		t.Helper()
		for _, force := range []bool{false, true} {
			opt.Force = force
			msg, _ := refused(t, ctx, wt, opt)
			if !strings.Contains(msg, want) || strings.HasPrefix(msg, openFiles) != (want == openFiles) {
				t.Errorf("force %v: message %q, want %q", force, msg, want)
			}
		}
	}
	expect("is locked")
	mustGit(t, ctx, root, "worktree", "unlock", wt)
	expect("has a submodule")
	if err := os.RemoveAll(modules); err != nil {
		t.Fatal(err)
	}
	expect("--discard nothing is not one of")
	opt.Discard = nil
	expect(openFiles)
}

// Unlanded and uncommitted work is reported before the ignored files.
func TestRemoveCheckIgnoredComesLast(t *testing.T) {
	ctx, _, wt, opt := guardFixture(t)
	putFile(t, wt, "b.env", "only here")
	putFile(t, wt, "new", "x")
	if msg, _ := refused(t, ctx, wt, opt); !strings.HasPrefix(msg, "uncommitted changes") {
		t.Errorf("message %q", msg)
	}
	mustGit(t, ctx, wt, "add", "new")
	mustGit(t, ctx, wt, "commit", "-m", "new")
	if msg, _ := refused(t, ctx, wt, opt); !strings.HasPrefix(msg, "unlanded commits") {
		t.Errorf("message %q", msg)
	}
}

// B8, B9: a named folder covers what is in it, also what came later. Any other
// undecided file that appeared since the listing stops the removal.
func TestRemoveCheckIgnoredLateFiles(t *testing.T) {
	ctx, root, wt, opt := guardFixture(t)
	putFile(t, wt, "build/out", "x")
	report, err := Ignored(ctx, "one", opt.Options)
	if err != nil || len(report.Paths) != 1 || report.Paths[0].Class != ignored.Undecided {
		t.Fatalf("report = %+v, %v", report, err)
	}
	opt.Discard = []string{"build/"}
	putFile(t, wt, "build/late/note", "x")
	putFile(t, wt, "late.env", "x")
	if msg, log := refused(t, ctx, wt, opt); !strings.HasPrefix(msg, openFiles) || !strings.Contains(log, "late.env") || strings.Contains(log, "build") {
		t.Errorf("message %q, log:\n%s", msg, log)
	}
	putFile(t, root, "late.env", "x") // identical now
	removed(t, ctx, wt, opt)
}

// B8 is about listed paths: a path inside one isn't listed.
func TestRemoveDiscardInsideFolder(t *testing.T) {
	ctx, _, wt, opt := guardFixture(t)
	putFile(t, wt, "build/out", "x")
	opt.Discard = []string{"build/out"}
	if msg, _ := refused(t, ctx, wt, opt); !strings.HasPrefix(msg, "--discard build/out") {
		t.Errorf("message %q", msg)
	}
}

// A repository of its own inside a tracked folder, which git doesn't report, stops
// the removal like any other undecided path.
func TestRemoveCheckIgnoredNestedRepository(t *testing.T) {
	ctx, root := setupWorkspace(t)
	putFile(t, root, "lib/tracked", "x")
	mustGit(t, ctx, root, "add", "lib")
	mustGit(t, ctx, root, "commit", "-m", "lib")
	mustGit(t, ctx, root, "push", "origin", "HEAD")
	wt, err := Create(ctx, "one", defaultOpts(root), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	mustGit(t, ctx, "", "init", "--quiet", filepath.Join(wt, "lib"))
	opt := &RemoveOptions{Options: defaultOpts(root), CheckIgnored: true}
	if msg, log := refused(t, ctx, wt, opt); !strings.HasPrefix(msg, openFiles) || !strings.Contains(log, "undecided\tlib/.git/\t") {
		t.Errorf("message %q, log:\n%s", msg, log)
	}
	// --force skips the check for uncommitted work, not this one, also for a
	// repository in an untracked folder.
	mustGit(t, ctx, "", "init", "--quiet", filepath.Join(wt, "new"))
	putFile(t, wt, "new/file", "x")
	putFile(t, wt, "new/a.env", "x")
	putFile(t, wt, "new/CACHEDIR.TAG", "Signature: 8a477f597d28d172789f06886806bc55")
	opt.Force, opt.Discard = true, []string{"lib/.git"}
	if msg, log := refused(t, ctx, wt, opt); !strings.HasPrefix(msg, openFiles) || !strings.Contains(log, "undecided\tnew/\t") {
		t.Errorf("message %q, log:\n%s", msg, log)
	}
	opt.Discard = []string{"lib/.git", "new"}
	removed(t, ctx, wt, opt)
}

// A step of the caller's before the removal would take the check's place.
func TestRemoveCheckIgnoredWithBefore(t *testing.T) {
	ctx, _, wt, opt := guardFixture(t)
	opt.Before = func(string) (func() error, error) {
		t.Error("the step ran")
		return nil, nil
	}
	err := RemoveWith(ctx, "one", opt, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "can't be combined") {
		t.Errorf("got %v", err)
	}
	if _, err := os.Stat(wt); err != nil {
		t.Error(err)
	}
}

// ignoreFromEnv ignores *.secret by a setting that only the environment carries, as
// git passes one from its own command line on.
func ignoreFromEnv(t *testing.T) {
	t.Helper()
	rules := filepath.Join(t.TempDir(), "rules")
	if err := os.WriteFile(rules, []byte("*.secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.excludesFile")
	t.Setenv("GIT_CONFIG_VALUE_0", rules)
}

// B6, B14: the listing sees the same rules as the check for uncommitted work, so a
// file that is ignored for one is ignored for both.
func TestRemoveIgnoredByEnvironment(t *testing.T) {
	ctx, _, wt, opt := guardFixture(t)
	putFile(t, wt, "a.secret", "x")
	ignoreFromEnv(t)
	if msg, log := refused(t, ctx, wt, opt); !strings.HasPrefix(msg, openFiles) || !strings.Contains(log, "undecided\ta.secret\t") {
		t.Errorf("message %q, log:\n%s", msg, log)
	}
	opt.CheckIgnored = false
	if log := removed(t, ctx, wt, opt); !strings.Contains(log, "ignored files that go with it:\n  a.secret\n") {
		t.Errorf("log:\n%s", log)
	}
}

// B6: a file that appears after the check for uncommitted work, and isn't ignored,
// stops the removal too, unless --force lets such files go.
func TestRemoveCheckIgnoredLateUncommitted(t *testing.T) {
	ctx, _, wt, opt := guardFixture(t)
	saved := listIgnored
	t.Cleanup(func() { listIgnored = saved })
	listIgnored = func(ctx context.Context, dir string) (gitx.IgnoredFiles, error) {
		putFile(t, dir, "late", "x")
		files, err := saved(ctx, dir)
		files.Uncommitted = append(files.Uncommitted, "two\nlines")
		return files, err
	}
	if msg, log := refused(t, ctx, wt, opt); !strings.HasPrefix(msg, "uncommitted changes in worktree") || !strings.Contains(log, "\nlate\n") || strings.Contains(log, "two\nlines") {
		t.Errorf("message %q, log:\n%s", msg, log)
	}
	opt.Force = true
	removed(t, ctx, wt, opt)
}

// B14: a removal without the check deletes ignored files as before, and names them.
func TestRemovePlainNamesIgnored(t *testing.T) {
	ctx, _, wt, opt := guardFixture(t)
	opt.CheckIgnored = false
	putFile(t, wt, "b.env", "only here")
	putFile(t, wt, "build/out", "x")
	if log := removed(t, ctx, wt, opt); !strings.Contains(log, "ignored files that go with it:\n  b.env\n  build/\n") {
		t.Errorf("log:\n%s", log)
	}
}

// B14, B7: the paths are printed before git starts, so also when it then fails.
func TestRemoveNamesIgnoredBeforeGitFails(t *testing.T) {
	for _, check := range []bool{false, true} {
		ctx, root, wt, opt := guardFixture(t)
		opt.CheckIgnored = check
		putFile(t, root, "a.env", "same")
		putFile(t, wt, "a.env", "same")
		saved := worktreeRemove
		t.Cleanup(func() { worktreeRemove = saved })
		worktreeRemove = func(context.Context, string, string, bool) error {
			return errors.Join(os.Remove(filepath.Join(wt, "a.env")), errors.New("stopped partway"))
		}
		var out bytes.Buffer
		if err := RemoveWith(ctx, "one", opt, &out); err == nil || !strings.Contains(err.Error(), "stopped partway") {
			t.Fatalf("check %v: %v", check, err)
		}
		if !strings.Contains(out.String(), "ignored files that go with it:\n  a.env") {
			t.Errorf("check %v: log:\n%s", check, out.String())
		}
		worktreeRemove = saved
	}
}

// B14, B6: when the ignored files can't be listed, a removal without the check
// warns and goes on, and one with it refuses.
func TestRemoveIgnoredNotListed(t *testing.T) {
	ctx, _, wt, opt := guardFixture(t)
	putFile(t, wt, "b.env", "only here")
	opt.Force = true
	restore := listIgnored
	t.Cleanup(func() { listIgnored = restore })
	listIgnored = func(context.Context, string) (gitx.IgnoredFiles, error) {
		return gitx.IgnoredFiles{}, errors.New("no list today")
	}
	if msg, _ := refused(t, ctx, wt, opt); !strings.Contains(msg, "no list today") || strings.HasPrefix(msg, openFiles) {
		t.Errorf("message %q", msg)
	}
	opt.CheckIgnored = false
	if log := removed(t, ctx, wt, opt); !strings.Contains(log, "warning: can't list the ignored files") {
		t.Errorf("log:\n%s", log)
	}
}

// B1, B5: the report says what stands in the way, needs a worktree, and calls
// nothing identical in a bare repository.
func TestIgnoredReport(t *testing.T) {
	ctx, root, wt, opt := guardFixture(t)
	putFile(t, root, "a.env", "same")
	putFile(t, wt, "a.env", "same")
	mustGit(t, ctx, root, "worktree", "lock", wt)
	r, err := Ignored(ctx, "one", opt.Options)
	if err != nil || !r.Locked || len(r.Paths) != 1 || r.Paths[0].Class != ignored.Identical {
		t.Errorf("report = %+v, %v", r, err)
	}
	var coded *cgerr.CodedError
	if _, err := Ignored(ctx, "two", opt.Options); !errors.As(err, &coded) || coded.ExitCode() != 1 {
		t.Errorf("no worktree: %v", err)
	}

	bare := filepath.Join(t.TempDir(), "bare.git")
	mustGit(t, ctx, "", "clone", "--quiet", "--bare", root, bare)
	mustGit(t, ctx, bare, "worktree", "add", "--quiet", bare+"--one", "session/one")
	putFile(t, bare, "info/exclude", "*.env\n")
	putFile(t, bare, "a.env", "same")
	putFile(t, bare+"--one", "a.env", "same")
	r, err = Ignored(ctx, "one", defaultOpts(bare))
	if err != nil || len(r.Paths) != 1 || r.Paths[0].Class != ignored.Undecided {
		t.Errorf("bare: report = %+v, %v", r, err)
	}
}

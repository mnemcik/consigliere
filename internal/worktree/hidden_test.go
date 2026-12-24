package worktree

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/gitx"
)

// hiddenFixture is a workspace, with the git setting when one is given, and a landed
// worktree "one" that has the files a.txt and b.txt.
func hiddenFixture(t *testing.T, config ...string) (ctx context.Context, wt string, opt *RemoveOptions) {
	t.Helper()
	ctx, root := setupWorkspace(t)
	putFile(t, root, "a.txt", "1\n")
	putFile(t, root, "b.txt", "1\n")
	mustGit(t, ctx, root, "add", "a.txt", "b.txt")
	mustGit(t, ctx, root, "commit", "--quiet", "-m", "two files")
	mustGit(t, ctx, root, "push", "--quiet", "origin", "HEAD:main")
	if len(config) > 0 {
		mustGit(t, ctx, root, append([]string{"config"}, config...)...)
	}
	wt, err := Create(ctx, "one", defaultOpts(root), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	return ctx, wt, &RemoveOptions{Options: defaultOpts(root)}
}

func gitOut(t *testing.T, ctx context.Context, dir string, args ...string) string {
	t.Helper()
	out, err := gitx.Run(ctx, dir, args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return out
}

func readFile(t *testing.T, root, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, name)) //nolint:gosec // the test's own file
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A1, A6: an edit in a marked file stops the removal, which names the file and keeps
// edit and mark. After what the message says to run, git reports the edit. --force
// deletes it.
func TestRemoveHiddenEdit(t *testing.T) {
	for _, marks := range [][]string{{"--skip-worktree"}, {"--assume-unchanged"}, {"--skip-worktree", "--assume-unchanged"}} {
		t.Run(strings.Join(marks, " "), func(t *testing.T) {
			ctx, wt, opt := hiddenFixture(t)
			for _, m := range marks {
				mustGit(t, ctx, wt, "update-index", m, "a.txt")
			}
			putFile(t, wt, "a.txt", "2\n")
			// As a person's edit would be. Once the mark is gone, git doesn't notice
			// one of the same size made in the second of the checkout.
			later := time.Now().Add(time.Minute)
			if err := os.Chtimes(filepath.Join(wt, "a.txt"), later, later); err != nil {
				t.Fatal(err)
			}
			marked := gitOut(t, ctx, wt, "ls-files", "-v")
			for _, check := range []bool{false, true} {
				opt.CheckIgnored = check
				msg, log := refused(t, ctx, wt, opt)
				if !strings.HasPrefix(msg, "uncommitted changes in worktree") ||
					!strings.Contains(log, "told not to report:\na.txt\n") || strings.Contains(log, "b.txt") {
					t.Errorf("check %v: %s\n%s", check, msg, log)
				}
				if got := readFile(t, wt, "a.txt"); got != "2\n" {
					t.Errorf("the edit is now %q", got)
				}
				if got := gitOut(t, ctx, wt, "ls-files", "-v"); got != marked {
					t.Errorf("marks before:\n%s\nafter:\n%s", marked, got)
				}
			}

			putFile(t, wt, "new.txt", "x")
			if _, log := refused(t, ctx, wt, opt); !strings.Contains(log, "?? new.txt") || !strings.Contains(log, "\na.txt\n") {
				t.Errorf("not both lists:\n%s", log)
			}
			for _, undo := range []string{"--no-skip-worktree", "--no-assume-unchanged"} {
				mustGit(t, ctx, wt, "update-index", undo, "--", "a.txt")
			}
			if got, err := gitx.StatusPorcelain(ctx, wt); err != nil || !strings.Contains(got, "a.txt") {
				t.Errorf("git status after the undo: %q, %v", got, err)
			}
			for _, m := range marks {
				mustGit(t, ctx, wt, "update-index", m, "a.txt")
			}
			opt.Force = true
			removed(t, ctx, wt, opt)
		})
	}
}

// A2, A3: a marked file without an edit, or not on disk, doesn't stop it.
func TestRemoveMarkedWithoutEdit(t *testing.T) {
	ctx, wt, opt := hiddenFixture(t)
	mustGit(t, ctx, wt, "update-index", "--skip-worktree", "a.txt")
	mustGit(t, ctx, wt, "update-index", "--assume-unchanged", "b.txt")
	if err := os.Remove(filepath.Join(wt, "b.txt")); err != nil {
		t.Fatal(err)
	}
	removed(t, ctx, wt, opt)
}

// A2: core.ignoreStat marks every file git checks out.
func TestRemoveIgnoreStat(t *testing.T) {
	ctx, wt, opt := hiddenFixture(t, "core.ignoreStat", "true")
	if got := gitOut(t, ctx, wt, "ls-files", "-v", "a.txt", "b.txt"); !strings.Contains(got, "h a.txt") || !strings.Contains(got, "h b.txt") {
		t.Fatalf("not marked:\n%s", got)
	}
	putFile(t, wt, "b.txt", "2\n")
	if _, log := refused(t, ctx, wt, opt); !strings.Contains(log, "told not to report:\nb.txt\n") {
		t.Errorf("log:\n%s", log)
	}
	putFile(t, wt, "b.txt", "1\n")
	removed(t, ctx, wt, opt)
}

// A3: a sparse checkout marks the files it leaves out.
func TestRemoveSparse(t *testing.T) {
	ctx, wt, opt := hiddenFixture(t)
	mustGit(t, ctx, wt, "sparse-checkout", "set", "--no-cone", "/a.txt")
	if got := gitOut(t, ctx, wt, "ls-files", "-v", "b.txt"); !strings.Contains(got, "S b.txt") {
		t.Fatalf("not left out: %s", got)
	}
	removed(t, ctx, wt, opt)
}

// C3, A7: when the check fails, nothing is deleted, and the report fails.
func TestRemoveHiddenCheckFails(t *testing.T) {
	ctx, wt, opt := hiddenFixture(t)
	restore := hiddenEdits
	t.Cleanup(func() { hiddenEdits = restore })
	hiddenEdits = func(context.Context, string) ([]string, error) { return nil, errors.New("no answer today") }
	if err := RemoveWith(ctx, "one", opt, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "no answer today") {
		t.Errorf("remove: %v", err)
	}
	if _, err := os.Stat(filepath.Join(wt, "a.txt")); err != nil {
		t.Error(err)
	}
	if _, err := Ignored(ctx, "one", opt.Options); err == nil || !strings.Contains(err.Error(), "no answer today") {
		t.Errorf("ignored: %v", err)
	}
	opt.Force = true
	removed(t, ctx, wt, opt)
}

// An edit made while the ignored files are listed is found before git deletes it, and
// nothing is deleted when that look fails.
func TestRemoveLateHiddenEdit(t *testing.T) {
	for _, check := range []bool{false, true} {
		ctx, wt, opt := hiddenFixture(t)
		opt.CheckIgnored = check
		gitOut(t, ctx, wt, "update-index", "--skip-worktree", "a.txt")
		savedList, savedEdits := listIgnored, hiddenEdits
		t.Cleanup(func() { listIgnored, hiddenEdits = savedList, savedEdits })
		late := func() { putFile(t, wt, "a.txt", "2\n") }
		listIgnored = func(ctx context.Context, dir string) (gitx.IgnoredFiles, error) {
			late()
			return savedList(ctx, dir)
		}
		if msg, log := refused(t, ctx, wt, opt); !strings.HasPrefix(msg, "uncommitted changes in worktree") || !strings.Contains(log, "told not to report:\na.txt\n") {
			t.Errorf("check %v: %s\n%s", check, msg, log)
		}
		if got := readFile(t, wt, "a.txt"); got != "2\n" {
			t.Errorf("check %v: the edit is now %q", check, got)
		}

		putFile(t, wt, "a.txt", "1\n")
		late = func() {
			hiddenEdits = func(context.Context, string) ([]string, error) { return nil, errors.New("no answer today") }
		}
		if err := RemoveWith(ctx, "one", opt, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "no answer today") {
			t.Errorf("check %v: %v", check, err)
		}
		if _, err := os.Stat(filepath.Join(wt, "a.txt")); err != nil {
			t.Error(err)
		}
		listIgnored, hiddenEdits = savedList, savedEdits
		removed(t, ctx, wt, opt)
	}
}

// A new file made while the ignored files are listed is found before git deletes it, also
// when git's settings leave new files out.
func TestRemoveLateNewFile(t *testing.T) {
	for _, check := range []bool{false, true} {
		ctx, wt, opt := hiddenFixture(t)
		opt.CheckIgnored = check
		gitOut(t, ctx, wt, "config", "status.showUntrackedFiles", "no")
		saved := listIgnored
		t.Cleanup(func() { listIgnored = saved })
		listIgnored = func(ctx context.Context, dir string) (gitx.IgnoredFiles, error) {
			files, err := saved(ctx, dir)
			putFile(t, wt, "late.txt", "x") // after the list, so that it isn't in it
			return files, err
		}
		if msg, log := refused(t, ctx, wt, opt); !strings.HasPrefix(msg, "uncommitted changes in worktree") || !strings.Contains(log, "late.txt") {
			t.Errorf("check %v: %s\n%s", check, msg, log)
		}
		listIgnored = saved
	}
}

package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
)

// history builds commits with one git fast-import: file modes come from the
// history, not the disk, so the cases are the same on every platform.
type history struct {
	in    strings.Builder
	marks int
	tips  map[string]int // branch → its last commit's mark
}

// on adds a commit to branch with files, each "path=content", "path!=content"
// (executable) or "-path" (deleted).
func (h *history) on(branch string, files ...string) *history {
	h.commit(branch, 0, files)
	return h
}

// merge adds a merge of other to branch, with files as on.
func (h *history) merge(branch, other string, files ...string) *history {
	h.commit(branch, h.tips[other], files)
	return h
}

// fork starts branch at another branch's last commit.
func (h *history) fork(branch, from string) *history {
	h.tips[branch] = h.tips[from]
	return h
}

func (h *history) commit(branch string, other int, files []string) {
	h.marks++
	fmt.Fprintf(&h.in, "commit refs/heads/%s\nmark :%d\ncommitter T <t@example.com> %d +0000\ndata 1\nc\n",
		branch, h.marks, 1700000000+h.marks)
	if from := h.tips[branch]; from != 0 {
		fmt.Fprintf(&h.in, "from :%d\n", from)
	}
	if other != 0 {
		fmt.Fprintf(&h.in, "merge :%d\n", other)
	}
	for _, f := range files {
		if path, ok := strings.CutPrefix(f, "-"); ok {
			fmt.Fprintf(&h.in, "D %s\n", path)
			continue
		}
		path, content, _ := strings.Cut(f, "=")
		mode := "100644"
		if p, ok := strings.CutSuffix(path, "!"); ok {
			path, mode = p, "100755"
		}
		fmt.Fprintf(&h.in, "M %s inline %s\ndata %d\n%s\n", mode, path, len(content), content)
	}
	h.tips[branch] = h.marks
}

// start is a history whose main and b share a commit with files a and k.
func start() *history {
	h := &history{tips: map[string]int{}}
	return h.on("main", "a=a0", "k=k0").fork("b", "main")
}

// write creates the repository.
func (h *history) write(ctx context.Context, t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	mustGit(t, ctx, dir, "init", "--quiet", "--initial-branch=main")
	if _, err := gitx.RunInput(ctx, dir, strings.NewReader(h.in.String()), "fast-import", "--quiet", "--force"); err != nil {
		t.Fatalf("fast-import: %v\n%s", err, h.in.String())
	}
	return dir
}

// A1–A8: what counts as landed. main's commits hold what a merge put there.
func TestJudgeLanded(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available on PATH")
	}
	for _, c := range []struct {
		name   string
		h      *history
		landed bool
		why    string // in the refusal
	}{
		{"A1 squash merge", start().on("b", "a=a1").on("b", "n=n1").on("main", "a=a1", "n=n1"), true, ""},
		{"A1 rebase merge", start().on("b", "a=a1").on("b", "n=n1").on("main", "o=o1").on("main", "a=a1").on("main", "n=n1"), true, ""},
		{"A1 landed by a merge commit on main", start().on("b", "a=a1").fork("x", "main").on("x", "a=a1").merge("main", "x", "a=a1"), true, ""},
		{"A1 renamed file", start().on("b", "-a", "z=a0").on("main", "-a", "z=a0"), true, ""},
		{"A1 paths git would quote", start().on("b", "dir with space/é.txt=x").on("main", "dir with space/é.txt=x"), true, ""},
		{"A2 main changed the files again", start().on("b", "a=a1").on("main", "a=a1").on("main", "a=a2"), false, `"a" as the branch`},
		{"A2 main changed other files", start().on("b", "a=a1").on("main", "a=a1").on("main", "k=k1", "o=o1"), true, ""},
		{"A2 the refusal counts the files", start().on("b", "a=a1", "k=k1", "n=n1").on("main", "n=n1"), false, `"a" and 1 more`},
		{"A2 main put a file back as it was", start().on("b", "a=a1").on("main", "a=a1").on("main", "a=a0"), false, "doesn't have"},
		{"A2 main put it back and brought it in again", start().on("b", "a=a1").on("main", "a=a1").on("main", "a=a0").on("main", "a=a1"), true, ""},
		{"A2 main put a file back as it was, then changed it", start().on("b", "a=a1").on("main", "a=a1").on("main", "a=a0").on("main", "a=a2"), false, "doesn't have"},
		{"A12 main deleted the same file and undid it", start().on("b", "-k").on("main", "-k").on("main", "k=k0"), false, "doesn't have"},
		{"A12 main deletes a file the branch added", start().on("b", "n=n1", "a=a1").on("main", "n=n1", "a=a1").on("main", "-n"), false, "doesn't have"},
		{"A12 a mode change made and undone", start().on("b", "a!=a0").on("main", "a!=a0").on("main", "a=a0"), false, "doesn't have"},
		{"A12 undone after another edit of the file", start().on("b", "a=x1\ny").on("main", "a=x1\ny").on("main", "a=x1\ny2").on("main", "a=x0\ny2"), false, "doesn't have"},
		{"A12 undone to a version from after the fork", start().on("b", "-k").on("main", "k=k1").on("main", "-k").on("main", "k=k1"), false, "doesn't have"},
		{"A3 newer commit", start().on("b", "a=a1").on("main", "a=a1").on("b", "a=a2"), false, "doesn't have"},
		{"A3 newer commit, another file", start().on("b", "a=a1").on("main", "a=a1").on("b", "n=n1"), false, "doesn't have"},
		{"never merged", start().on("b", "a=a1").on("main", "k=k1"), false, "doesn't have"},
		{"main has nothing new", start().on("b", "a=a1"), false, "doesn't have"},
		{"nothing new on main, commits cancel out", start().on("b", "a=a1").on("b", "a=a0"), false, "nothing shows"},
		{"A4 one file put back", start().on("b", "a=a1").on("main", "a=a1").on("b", "a=a0"), false, "nothing shows"},
		{"A4 one of several put back", start().on("b", "a=a1", "k=k1").on("main", "a=a1", "k=k1").on("b", "a=a0"), false, "doesn't have"},
		{"A4 put back after a rebase merge", start().on("b", "k=k1").on("b", "a=a1").on("main", "k=k1").on("main", "a=a1").on("b", "a=a0"), false, "doesn't have"},
		{"A4 put back after two pull requests", start().on("b", "k=k1").on("main", "k=k1").on("b", "a=a1").on("main", "a=a1").on("b", "a=a0"), false, "doesn't have"},
		{"A4 put back, the merge combined another change", start().on("b", "k=k1").on("b", "a=a1").on("main", "a=a-other").on("main", "k=k1", "a=a-both").on("b", "a=a0"), false, "doesn't have"},
		{"A4 put back, combined between two landings", start().on("b", "k=k1").on("main", "k=k1").on("b", "a=a1").on("main", "a=a-other").on("main", "a=a-both").on("b", "a=a0"), false, "doesn't have"},
		{"A4 added file deleted again after landing", start().on("b", "k=k1").on("b", "n=n1").on("main", "k=k1").on("main", "n=n1").on("b", "-n"), false, "doesn't have"},
		{"put back and landed", start().on("b", "k=k1").on("b", "a=a1").on("b", "a=a0").on("main", "k=k1"), true, ""},
		{"put back, landed and changed since", start().on("b", "k=k1").on("b", "a=a1").on("b", "a=a0").on("main", "k=k1").on("main", "a=a2"), false, "doesn't have"},
		{"A5 whitespace differs", start().on("b", "a=x y").on("main", "a=x  y"), false, "doesn't have"},
		{"A5 mode differs", start().on("b", "a!=a1").on("main", "a=a1"), false, "doesn't have"},
		{"A5 only the mode changed, not landed", start().on("b", "a!=a0").on("main", "k=k1"), false, "doesn't have"},
		{"A5 only the mode changed, landed", start().on("b", "a!=a0").on("main", "a!=a0"), true, ""},
		{"A5 one path of two", start().on("b", "a=a1", "k=k1").on("main", "a=a1", "k=k2"), false, "doesn't have"},
		{"A6 file added and deleted before the merge", start().on("b", "n=n1").on("b", "-n", "a=a1").on("main", "a=a1"), true, ""},
		{"A6 main gets a file of that name later", start().on("b", "n=n1").on("b", "-n", "a=a1").on("main", "a=a1").on("main", "n=other"), false, "doesn't have"},
		{"A7 only empty commits", start().on("b").on("main", "a=a1"), false, "nothing shows"},
		{"A7 commits cancel out", start().on("b", "a=a1").on("b", "a=a0").on("main", "k=k1"), false, "nothing shows"},
		{"A8 updated from main by a merge", start().on("b", "a=a1").on("main", "k=k1").merge("b", "main", "k=k1").on("main", "a=a1"), true, ""},
		{"A8 updated twice", start().on("b", "a=a1").on("main", "k=k1").merge("b", "main", "k=k1").on("b", "n=n1").on("main", "k=k2").merge("b", "main", "k=k2").on("main", "a=a1", "n=n1"), true, ""},
		{"A8 updated, not merged", start().on("b", "a=a1").on("main", "k=k1").merge("b", "main", "k=k1").on("main", "o=o1"), false, "doesn't have"},
		{"A8 conflict resolved in the merge, landed", start().on("b", "a=a1").on("main", "a=a2").merge("b", "main", "a=a12").on("main", "a=a12"), true, ""},
		{"A8 conflict resolved in the merge, not landed", start().on("b", "a=a1", "n=n1").on("main", "a=a2").merge("b", "main", "a=a12").on("main", "n=n1"), false, "doesn't have"},
		{"A8 the merge dropped main's change, not landed", start().on("b", "a=a1").on("main", "k=k1").merge("b", "main").on("main", "a=a1"), false, `"k"`},
		{"A8 the merge dropped main's change, landed", start().on("b", "a=a1").on("main", "k=k1").merge("b", "main").on("main", "a=a1", "k=k0"), true, ""},
		{"A8 put back after landing and a merge", start().on("b", "a=a1", "k=k1").on("main", "a=a1", "k=k1").merge("b", "main").on("b", "a=a0").on("main", "o=o1"), false, `"a"`},
		{"A8 put back, merged from before the landing", start().on("main", "o=o1").on("b", "a=a1", "k=k1").merge("b", "main", "o=o1").on("main", "a=a1", "k=k1").on("b", "a=a0"), false, `"a"`},
		{"A8 another branch merged in and put back", start().fork("x", "main").on("x", "a=a1").on("b", "k=k1").merge("b", "x").on("main", "a=a1", "k=k1"), false, `"a"`},
		{"A12 made in a merge, landed, undone", start().on("b", "a=a1").on("main", "o=o1").merge("b", "main", "o=o1", "k=k1").
			on("main", "a=a1", "k=k1").merge("b", "main").on("b", "n=n1").on("main", "k=k0").on("main", "n=n1"), false, `"k"`},
		{"A12 dropped in a merge, landed, brought back", start().on("b", "a=a1").on("main", "k=k1").merge("b", "main").
			on("main", "a=a1", "k=k0").merge("b", "main").on("b", "n=n1").on("main", "k=k1").on("main", "n=n1"), false, `"k"`},
		{"A12 made in a commit, landed, undone", start().on("b", "k=k1").on("main", "k=k1").merge("b", "main").
			on("b", "n=n1").on("main", "k=k0").on("main", "n=n1"), false, `"k"`},
		{"A8 what a merge brought in changes later", start().on("b", "a=a1").on("main", "k=k1").merge("b", "main", "k=k1").
			on("main", "k=k2").on("main", "a=a1"), true, ""},
		{"A8 updated, then nothing left of its own", start().on("b", "a=a1").on("main", "k=k1").merge("b", "main", "k=k1", "a=a0").on("main", "o=o1"), false, "nothing shows"},
		{"unrelated history merged in", start().on("u", "u=u1").merge("b", "u", "u=u1").on("main", "u=u1"), false, "isn't here"},
		{"unrelated history", start().on("other", "a=a1").fork("b", "other").on("b", "a=a2").on("main", "a=a2"), false, "isn't here"},
		{"A1 the tip is an ancestor", start().on("b", "a=a1").fork("main", "b").on("main", "k=k1"), true, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			// b may have no commit of its own yet.
			dir := c.h.write(ctx, t)
			v := judgeRefs(t, ctx, dir, "refs/heads/b", "refs/heads/main", "")
			if v.landed != c.landed || !strings.Contains(v.why, c.why) {
				t.Fatalf("got %+v, want landed %v, why %q", v, c.landed, c.why)
			}
			if c.landed {
				// A1: the log names the commit it compared with.
				main, err := gitx.RevParse(ctx, dir, "refs/heads/main")
				if err != nil {
					t.Fatal(err)
				}
				if v.by != "" && !strings.Contains(v.by, main) {
					t.Errorf("%q doesn't name %s", v.by, main)
				}
				return
			}
			// A10: the merged pull request's last commit proves it instead,
			// and only at exactly that commit.
			tip, err := gitx.RevParse(ctx, dir, "refs/heads/b")
			if err != nil {
				t.Fatal(err)
			}
			if v := judgeRefs(t, ctx, dir, "refs/heads/b", "refs/heads/main", tip); !v.landed || !strings.Contains(v.by, tip) {
				t.Errorf("--merged-head at the tip: %+v", v)
			}
			older, err := gitx.RevParse(ctx, dir, "refs/heads/b^")
			if err != nil {
				t.Fatal(err)
			}
			if v := judgeRefs(t, ctx, dir, "refs/heads/b", "refs/heads/main", older); v.landed ||
				!strings.Contains(v.why, "not the one named with --merged-head") || !strings.Contains(v.why, c.why) {
				t.Errorf("--merged-head at another commit: %+v", v)
			}
		})
	}
}

// A11: in a shallow clone without the commit both sides share, nothing is
// landed; with it, the check works.
func TestJudgeLandedShallow(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available on PATH")
	}
	ctx := context.Background()
	src := start().on("b", "a=a1").on("main", "a=a1").write(ctx, t)
	for depth, landed := range map[string]bool{"1": false, "2": true} {
		dst := filepath.Join(t.TempDir(), "clone")
		mustGit(t, ctx, "", "clone", "--quiet", "--no-single-branch", "--depth="+depth, "file://"+filepath.ToSlash(src), dst)
		v := judgeRefs(t, ctx, dst, "refs/remotes/origin/b", "refs/remotes/origin/main", "")
		if v.landed != landed {
			t.Errorf("depth %s: %+v, want landed %v", depth, v, landed)
		}
	}
}

// Names Windows doesn't allow in a repository are read as they are too.
func TestParsePathsOddNames(t *testing.T) {
	id := strings.Repeat("a", 40)
	for _, name := range []string{"a\tb", "a\nb", ":100644 x", id, " a ", `"a"`} {
		for _, commit := range []string{"", id + "\x00"} {
			got, err := parsePaths([]byte(commit + ":000000 100644 0 1 A\x00" + name + "\x00"))
			if err != nil || len(got) != 1 || got[0] != name {
				t.Errorf("%q: %q, %v", name, got, err)
			}
		}
	}
}

func TestParsePathsRefusesUnknown(t *testing.T) {
	id := strings.Repeat("a", 40)
	for _, bad := range []string{
		"x\x00",
		id + "\n\x00", // a line git passes through
		id + "\x00:100644 100644 1 2 M\x00",
		id + "\x00:100644 100644 1 2\x00a\x00",
		id + "\x00\x00",
	} {
		if got, err := parsePaths([]byte(bad)); err == nil {
			t.Errorf("%q parsed as %q", bad, got)
		}
	}
}

// squashFixture is a workspace whose session worktree wt for slug has two
// commits, squash-merged on origin's main by someone else.
func squashFixture(t *testing.T, slug string) (ctx context.Context, root, wt string) {
	t.Helper()
	ctx, root = setupWorkspace(t)
	wt, err := Create(ctx, slug, defaultOpts(root), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	commitFile(t, ctx, wt, "one.txt", "1\n", "one")
	commitFile(t, ctx, wt, "two.txt", "2\n", "two")
	mustGit(t, ctx, root, "merge", "--quiet", "--squash", "session/"+slug)
	mustGit(t, ctx, root, "commit", "--quiet", "-m", "squashed")
	commitFile(t, ctx, root, "later.txt", "later\n", "later")
	mustGit(t, ctx, root, "push", "--quiet", "origin", "main")
	return ctx, root, wt
}

func wantKept(t *testing.T, err error, wt string) {
	t.Helper()
	var coded *cgerr.CodedError
	if !errors.As(err, &coded) || coded.ExitCode() != cgerr.ExitDirty {
		t.Fatalf("got %v, want ExitDirty", err)
	}
	if _, serr := os.Stat(wt); serr != nil {
		t.Fatalf("the worktree is gone: %v", serr)
	}
}

// A1, A2: remove takes a squash-merged worktree and its branch, unforced, and
// names the proof.
func TestRemoveSquashMerged(t *testing.T) {
	ctx, root, wt := squashFixture(t, "sq1")
	compared, err := gitx.RevParse(ctx, root, "main")
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	if err := Remove(ctx, "sq1", defaultOpts(root), &log); err != nil {
		t.Fatalf("Remove: %v\n%s", err, log.String())
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Error("the worktree is still there")
	}
	if gitx.RefExists(ctx, root, "refs/heads/session/sq1") {
		t.Error("the branch is still there")
	}
	if !strings.Contains(log.String(), compared) {
		t.Errorf("the log doesn't name %s:\n%s", compared, log.String())
	}
}

// A9, A10: neither the check nor --merged-head lets a dirty worktree go.
func TestRemoveSquashMergedDirty(t *testing.T) {
	ctx, root, wt := squashFixture(t, "sq2")
	tip, err := gitx.RevParse(ctx, root, "refs/heads/session/sq2")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "note.txt"), []byte("n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, head := range []string{"", tip} {
		opt := RemoveOptions{Options: defaultOpts(root), MergedHead: head}
		var log bytes.Buffer
		wantKept(t, RemoveWith(ctx, "sq2", &opt, &log), wt)
		if !strings.Contains(log.String(), "note.txt") {
			t.Errorf("merged head %q: the log doesn't name note.txt:\n%s", head, log.String())
		}
	}
}

// A3, A8, A10: a commit after the merge refuses and the refusal names the
// flag; the flag at an older commit doesn't help, at the tip it does.
func TestRemoveMergedHead(t *testing.T) {
	ctx, root, wt := squashFixture(t, "sq3")
	merged, err := gitx.RevParse(ctx, wt, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	commitFile(t, ctx, wt, "three.txt", "3\n", "after the merge")
	opt := RemoveOptions{Options: defaultOpts(root)}
	for _, head := range []string{"", merged} {
		opt.MergedHead = head
		var log bytes.Buffer
		wantKept(t, RemoveWith(ctx, "sq3", &opt, &log), wt)
		if !strings.Contains(log.String(), "--merged-head <commit>") || !strings.Contains(log.String(), "after the merge") {
			t.Errorf("merged head %q: log:\n%s", head, log.String())
		}
	}
	if opt.MergedHead, err = gitx.RevParse(ctx, wt, "HEAD"); err != nil {
		t.Fatal(err)
	}
	if err := RemoveWith(ctx, "sq3", &opt, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
}

// afterChecks runs do once in the next removal, after the checks for unlanded and
// uncommitted work and before the worktree goes: when it lists the ignored files.
func afterChecks(t *testing.T, do func()) {
	t.Helper()
	saved := listIgnored
	t.Cleanup(func() { listIgnored = saved })
	listIgnored = func(ctx context.Context, dir string) (gitx.IgnoredFiles, error) {
		listIgnored = saved
		do()
		return saved(ctx, dir)
	}
}

// A3: a commit made while the removal runs is judged by nobody, so it stops the
// removal before the worktree goes.
func TestRemoveBranchMoves(t *testing.T) {
	for _, landed := range []string{"squash", "ancestor"} {
		t.Run(landed, func(t *testing.T) {
			var ctx context.Context
			var root, wt string
			if landed == "squash" {
				ctx, root, wt = squashFixture(t, "mv")
			} else {
				ctx, root = setupWorkspace(t)
				var err error
				if wt, err = Create(ctx, "mv", defaultOpts(root), &bytes.Buffer{}); err != nil {
					t.Fatal(err)
				}
			}
			afterChecks(t, func() { commitFile(t, ctx, wt, "late.txt", "late\n", "late") })
			err := Remove(ctx, "mv", defaultOpts(root), &bytes.Buffer{})
			wantKept(t, err, wt)
			if WorktreeGone(err) {
				t.Error("WorktreeGone says there is no worktree")
			}
			if !gitx.RefExists(ctx, root, "refs/heads/session/mv") {
				t.Error("the branch is gone")
			}
		})
	}
}

// onLine is a log that runs do once, when a line starting with prefix is
// written: between two steps of a removal.
type onLine struct {
	prefix string
	do     func()
}

func (l *onLine) Write(p []byte) (int, error) {
	if l.do != nil && strings.HasPrefix(string(p), l.prefix) {
		do := l.do
		l.do = nil
		do()
	}
	return len(p), nil
}

// The same once the worktree is gone, up to the deletion itself: the branch
// stays. A branch that disappears isn't reported as deleted.
func TestRemoveBranchMovesLate(t *testing.T) {
	for _, c := range []struct {
		name, line string
		git        []string // what another process does
		kept       bool
	}{
		{"before the last check", "no worktree at", []string{"branch", "--force", "session/late", "main"}, true},
		{"after the last check", "deleting branch", []string{"branch", "--force", "session/late", "main"}, true},
		{"gone before the last check", "no worktree at", []string{"branch", "-D", "session/late"}, false},
		{"gone after the last check", "deleting branch", []string{"branch", "-D", "session/late"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, root, wt := squashFixture(t, "late")
			mustGit(t, ctx, root, "worktree", "remove", wt)
			moved := &onLine{prefix: c.line, do: func() { mustGit(t, ctx, root, c.git...) }}
			err := Remove(ctx, "late", defaultOpts(root), moved)
			wantExitMsg(t, err, cgerr.ExitDirty, "its worktree is gone")
			if !WorktreeGone(err) {
				t.Error("WorktreeGone says there is a worktree")
			}
			if moved.do != nil || gitx.RefExists(ctx, root, "refs/heads/session/late") != c.kept {
				t.Errorf("the branch wasn't changed, or its presence isn't %v", c.kept)
			}
		})
	}
}

// A branch that appears once the worktree is gone is kept too.
func TestRemoveBranchAppearsLate(t *testing.T) {
	ctx, root := setupWorkspace(t)
	appears := &onLine{prefix: "no worktree at", do: func() { mustGit(t, ctx, root, "branch", "session/new", "main") }}
	wantExitMsg(t, Remove(ctx, "new", defaultOpts(root), appears), cgerr.ExitDirty, "changed or disappeared")
	if !gitx.RefExists(ctx, root, "refs/heads/session/new") {
		t.Error("the branch is gone")
	}
}

// judgeRefs is judgeLanded for two refs.
func judgeRefs(t *testing.T, ctx context.Context, dir, branchRef, landingRef, mergedHead string) verdict {
	t.Helper()
	tip, err := gitx.RefCommit(ctx, dir, branchRef)
	if err != nil {
		t.Fatal(err)
	}
	landing, err := gitx.RefCommit(ctx, dir, landingRef)
	if err != nil {
		t.Fatal(err)
	}
	return judgeLanded(ctx, dir, tip, landing, mergedHead)
}

// Neither a tag nor a stale landing branch stands in for the real one, whatever
// a tag is called and wherever it is; nor does a tag for the branch.
func TestRemoveIgnoresTags(t *testing.T) {
	for _, c := range []struct {
		name  string
		local bool
		setup func(t *testing.T, ctx context.Context, root, wt string)
	}{
		{"origin/main", false, func(t *testing.T, ctx context.Context, root, _ string) {
			mustGit(t, ctx, root, "tag", "origin/main", "session/tag")
		}},
		{"the whole name, no tracking branch", false, func(t *testing.T, ctx context.Context, root, _ string) {
			mustGit(t, ctx, root, "config", "remote.origin.fetch", "+refs/heads/none:refs/remotes/origin/none")
			mustGit(t, ctx, root, "update-ref", "-d", "refs/remotes/origin/main")
			mustGit(t, ctx, root, "tag", "refs/remotes/origin/main", "session/tag")
		}},
		{"main on the remote, which undid the work since", false, func(t *testing.T, ctx context.Context, root, _ string) {
			commitFile(t, ctx, root, "one.txt", "1\n", "squashed")
			mustGit(t, ctx, root, "push", "--quiet", "origin", "main")
			mustGit(t, ctx, root, "push", "--quiet", "origin", "main:refs/tags/main")
			mustGit(t, ctx, root, "rm", "--quiet", "one.txt")
			mustGit(t, ctx, root, "commit", "--quiet", "-m", "undone")
			mustGit(t, ctx, root, "push", "--quiet", "origin", "HEAD:refs/heads/main")
			mustGit(t, ctx, root, "update-ref", "refs/remotes/origin/main", "HEAD~1")
		}},
		{"the whole name, lands locally, no landing branch", true, func(t *testing.T, ctx context.Context, root, _ string) {
			mustGit(t, ctx, root, "tag", "refs/heads/main", "session/tag")
			mustGit(t, ctx, root, "switch", "--quiet", "--detach")
			mustGit(t, ctx, root, "update-ref", "-d", "refs/heads/main")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, root := setupWorkspace(t)
			opt := defaultOpts(root)
			wt, err := Create(ctx, "tag", opt, &bytes.Buffer{})
			if err != nil {
				t.Fatal(err)
			}
			commitFile(t, ctx, wt, "one.txt", "1\n", "one")
			c.setup(t, ctx, root, wt)
			opt.Local = c.local
			var log bytes.Buffer
			wantKept(t, Remove(ctx, "tag", opt, &log), wt)
			if !strings.Contains(log.String(), "--merged-head <commit>") {
				t.Errorf("log:\n%s", log.String())
			}
		})
	}
}

// A name from the configuration can't add commands to the ones cg gives git.
func TestRemoveRefusesBranchNameWithLineBreak(t *testing.T) {
	ctx, root, _ := squashFixture(t, "lb")
	mustGit(t, ctx, root, "branch", "other")
	opt := defaultOpts(root)
	opt.BranchPrefix = "x\ndelete refs/heads/other\nverify refs/heads/"
	var coded *cgerr.CodedError
	if err := Remove(ctx, "none", opt, &bytes.Buffer{}); !errors.As(err, &coded) || coded.ExitCode() != cgerr.ExitUsage {
		t.Errorf("got %v, want ExitUsage", err)
	}
	if _, err := gitx.RefCommit(ctx, root, "refs/heads/"+opt.BranchPrefix+"none"); err == nil {
		t.Error("RefCommit accepted the name")
	}
	if !gitx.RefExists(ctx, root, "refs/heads/other") {
		t.Error("the other branch is gone")
	}
}

// Nothing the clone is set up with makes a removal lose work that didn't land:
// a fetch that writes to the branch, a landing branch that is only another name
// for it, or a replacement of the landing commit.
func TestRemoveIgnoresCloneSetup(t *testing.T) {
	for _, c := range []struct {
		name  string
		local bool
		setup func(t *testing.T, ctx context.Context, root string)
	}{
		{"tracking branch is symbolic", false, func(t *testing.T, ctx context.Context, root string) {
			mustGit(t, ctx, root, "symbolic-ref", "refs/remotes/origin/main", "refs/heads/session/cs")
		}},
		{"fetch configuration", false, func(t *testing.T, ctx context.Context, root string) {
			mustGit(t, ctx, root, "config", "remote.origin.fetch", "+refs/heads/main:refs/heads/session/cs")
		}},
		{"landing branch is symbolic", true, func(t *testing.T, ctx context.Context, root string) {
			mustGit(t, ctx, root, "switch", "--quiet", "--detach")
			mustGit(t, ctx, root, "symbolic-ref", "refs/heads/main", "refs/heads/session/cs")
		}},
		{"replaced commit", false, func(t *testing.T, ctx context.Context, root string) {
			commitFile(t, ctx, root, "two.txt", "2\n", "two")
			mustGit(t, ctx, root, "push", "--quiet", "origin", "main")
			mustGit(t, ctx, root, "replace", "main", "session/cs")
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx, root := setupWorkspace(t)
			opt := defaultOpts(root)
			wt, err := Create(ctx, "cs", opt, &bytes.Buffer{})
			if err != nil {
				t.Fatal(err)
			}
			commitFile(t, ctx, wt, "one.txt", "1\n", "one")
			mustGit(t, ctx, wt, "switch", "--quiet", "--detach")
			tip, err := gitx.RefCommit(ctx, root, "refs/heads/session/cs")
			if err != nil {
				t.Fatal(err)
			}
			c.setup(t, ctx, root)
			opt.Local = c.local
			var log bytes.Buffer
			wantKept(t, Remove(ctx, "cs", opt, &log), wt)
			if now, err := gitx.RefCommit(ctx, root, "refs/heads/session/cs"); err != nil || now != tip {
				t.Errorf("branch at %q (%v), want %s\n%s", now, err, tip, log.String())
			}
		})
	}
}

// A tag on the remote that can't exist next to a local one doesn't matter.
func TestRemoveFetchesNoTags(t *testing.T) {
	ctx, root, _ := squashFixture(t, "ft")
	mustGit(t, ctx, root, "push", "--quiet", "origin", "origin/main:refs/tags/v1/x")
	mustGit(t, ctx, root, "tag", "v1", "main~1")
	// Only a commit that is new here brings its tags along.
	mustGit(t, ctx, root, "update-ref", "-d", "refs/remotes/origin/main")
	var log bytes.Buffer
	if err := Remove(ctx, "ft", defaultOpts(root), &log); err != nil {
		t.Errorf("%v\n%s", err, log.String())
	}
}

// origin lost its landing branch, and has a tag with that branch's whole name.
func TestRemoveRefusesWithoutRemoteLandingBranch(t *testing.T) {
	ctx, root, wt := squashFixture(t, "nl")
	origin, err := gitx.Run(ctx, root, "remote", "get-url", "origin")
	if err != nil {
		t.Fatal(err)
	}
	mustGit(t, ctx, root, "push", "--quiet", "origin", "session/nl:refs/tags/refs/heads/main")
	mustGit(t, ctx, origin, "update-ref", "-d", "refs/heads/main")
	var log bytes.Buffer
	err = Remove(ctx, "nl", defaultOpts(root), &log)
	if err == nil || !strings.Contains(err.Error(), "origin has no branch main") {
		t.Errorf("err = %v\n%s", err, log.String())
	}
	if _, serr := os.Stat(wt); serr != nil {
		t.Errorf("the worktree is gone: %v", serr)
	}
}

// A branch git can't read is not a branch that doesn't exist.
func TestRemoveRefusesUnreadableBranch(t *testing.T) {
	for name, content := range map[string]string{
		"broken":         "broken\n",
		"missing commit": strings.Repeat("1", 40) + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			ctx, root, wt := squashFixture(t, "ur")
			mustGit(t, ctx, wt, "switch", "--quiet", "--detach")
			ref := filepath.Join(root, ".git", "refs", "heads", "session", "ur")
			if err := os.WriteFile(ref, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			opt := defaultOpts(root)
			for _, opt.Local = range []bool{false, true} {
				var log bytes.Buffer
				wantKept(t, Remove(ctx, "ur", opt, &log), wt)
				if !strings.Contains(log.String(), "can't read branch session/ur") {
					t.Errorf("local %v: log:\n%s", opt.Local, log.String())
				}
			}
		})
	}
}

// Nor is a local landing branch git can't read.
func TestRemoveRefusesUnreadableLandingBranch(t *testing.T) {
	ctx, root, wt := squashFixture(t, "ul")
	if err := os.WriteFile(filepath.Join(root, ".git", "refs", "heads", "main"), []byte("broken\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	opt := defaultOpts(root)
	opt.Local = true
	for _, opt.Force = range []bool{false, true} {
		var log bytes.Buffer
		wantKept(t, Remove(ctx, "ul", opt, &log), wt)
		if !strings.Contains(log.String(), "can't read the landing branch") {
			t.Errorf("log:\n%s", log.String())
		}
	}
}

// create and remove take the same prefixes.
func TestRemoveTakesUnusualPrefix(t *testing.T) {
	ctx, root := setupWorkspace(t)
	opt := defaultOpts(root)
	mustGit(t, ctx, root, "branch", "session/other")
	// Session/ next to session/: one folder where the disk ignores case.
	for _, opt.BranchPrefix = range []string{"\u00a0s/", "Session/"} {
		if _, err := Create(ctx, "us", opt, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		var log bytes.Buffer
		if err := Remove(ctx, "us", opt, &log); err != nil {
			t.Errorf("%q: %v\n%s", opt.BranchPrefix, err, log.String())
		}
	}
}

// A branch called session keeps git from creating session/x, and is no reason to
// say that session/x can't be read.
func TestRemoveNextToConflictingBranch(t *testing.T) {
	for _, force := range []bool{false, true} {
		ctx, root, wt := squashFixture(t, "df")
		mustGit(t, ctx, wt, "switch", "--quiet", "--detach")
		mustGit(t, ctx, root, "branch", "-D", "session/df")
		mustGit(t, ctx, root, "branch", "session")
		opt := defaultOpts(root)
		opt.Force = force
		var log bytes.Buffer
		if err := Remove(ctx, "df", opt, &log); err != nil || !strings.Contains(log.String(), "no branch session/df") {
			t.Errorf("force %v: %v\n%s", force, err, log.String())
		}
	}
}

// A tag with the branch's whole name isn't the branch: there is none, so only
// the worktree goes.
func TestRemoveIgnoresTagNamedLikeBranch(t *testing.T) {
	ctx, root, wt := squashFixture(t, "tb")
	mustGit(t, ctx, wt, "switch", "--quiet", "--detach")
	mustGit(t, ctx, root, "tag", "refs/heads/session/tb", "session/tb")
	mustGit(t, ctx, root, "update-ref", "-d", "refs/heads/session/tb")
	var log bytes.Buffer
	if err := Remove(ctx, "tb", defaultOpts(root), &log); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	if !strings.Contains(log.String(), "no branch session/tb") {
		t.Errorf("log:\n%s", log.String())
	}
}

// A branch whose configuration can't be removed is deleted all the same, and
// reported so.
func TestRemoveConfigLocked(t *testing.T) {
	ctx, root, wt := squashFixture(t, "cfg")
	mustGit(t, ctx, root, "config", "branch.session/cfg.description", "d")
	if err := os.WriteFile(filepath.Join(root, ".git", "config.lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	if err := Remove(ctx, "cfg", defaultOpts(root), &log); err != nil {
		t.Fatalf("%v\n%s", err, log.String())
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) || gitx.RefExists(ctx, root, "refs/heads/session/cfg") {
		t.Error("the worktree or the branch is still there")
	}
	if !strings.Contains(log.String(), "warning: could not remove the configuration") {
		t.Errorf("log:\n%s", log.String())
	}
}

// A11: when git can't list the unlanded commits, the refusal still says why
// and names the flag.
func TestRemoveUnreadableHistory(t *testing.T) {
	ctx, root, wt := squashFixture(t, "bad")
	parent, err := gitx.RevParse(ctx, wt, "HEAD~1")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(root, ".git", "objects", parent[:2], parent[2:])); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	wantKept(t, Remove(ctx, "bad", defaultOpts(root), &log), wt)
	if !strings.Contains(log.String(), "can't list them") || !strings.Contains(log.String(), "--merged-head <commit>") {
		t.Errorf("log:\n%s", log.String())
	}
}

// A branch that appears only after the check was judged by nobody either: the
// removal keeps it.
func TestRemoveBranchAppears(t *testing.T) {
	ctx, root, wt := squashFixture(t, "ap")
	mustGit(t, ctx, wt, "switch", "--quiet", "--detach")
	mustGit(t, ctx, root, "branch", "-D", "session/ap")
	afterChecks(t, func() { mustGit(t, ctx, root, "branch", "session/ap", "main") })
	wantKept(t, Remove(ctx, "ap", defaultOpts(root), &bytes.Buffer{}), wt)
	if !gitx.RefExists(ctx, root, "refs/heads/session/ap") {
		t.Error("the branch is gone")
	}
}

// TestJudgeLandedRandom runs the check over random histories in a real
// repository: files of several lines, changed, put back and deleted on both
// sides, landings, and updates of the branch by merges. It must never accept a
// branch when main lacks a line the branch contributed (world.missing), and
// must accept every one that main has just taken in.
func TestJudgeLandedRandom(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available on PATH")
	}
	n := 100 // enough to catch a broken rule; more with CG_TEST_HISTORIES
	if v, err := strconv.Atoi(os.Getenv("CG_TEST_HISTORIES")); err == nil {
		n = v
	}
	ctx := context.Background()
	h := &history{tips: map[string]int{}}
	worlds := make([]*world, n)
	for i := range worlds {
		worlds[i] = newWorld(h, i)
	}
	dir := h.write(ctx, t)
	var accepted, missing, fresh atomic.Int32
	t.Run("histories", func(t *testing.T) {
		for i := range runtime.NumCPU() {
			t.Run(strconv.Itoa(i), func(t *testing.T) {
				t.Parallel()
				for j := i; j < n; j += runtime.NumCPU() {
					w := worlds[j]
					v := judgeRefs(t, ctx, dir, "refs/heads/"+w.b, "refs/heads/"+w.main, "")
					lost := w.missing()
					if v.landed {
						accepted.Add(1)
					}
					if lost != "" {
						missing.Add(1)
					}
					if v.landed && lost != "" {
						t.Errorf("history %d: accepted, but main lacks %s\n%s", j, lost, strings.Join(w.log, "\n"))
					}
					if w.justLanded {
						fresh.Add(1)
						if !v.landed {
							t.Errorf("history %d: just landed, but refused: %s\n%s", j, v.why, strings.Join(w.log, "\n"))
						}
					}
				}
			})
		}
	})
	if accepted.Load() == 0 || missing.Load() == 0 || fresh.Load() == 0 {
		t.Errorf("of %d histories, %d accepted, %d with missing work, %d just landed: the test shows nothing", n, accepted.Load(), missing.Load(), fresh.Load())
	}
	t.Logf("%d histories: %d accepted, %d with missing work, %d just landed", n, accepted.Load(), missing.Load(), fresh.Load())
}

const (
	worldFiles = 2
	worldLines = 3
)

// tree is each file's lines; a file that is absent has "" for all of them.
type tree [worldFiles][worldLines]string

// world is a random history of a landing branch and a branch, by line.
type world struct {
	r          *rand.Rand
	h          *history
	main, b    string
	onMain     tree
	onBranch   tree
	fromMain   tree                         // what the branch last had from main
	touched    [worldFiles][worldLines]bool // lines the branch changed since
	wrote      [worldFiles][worldLines]bool // lines whose version the branch made, landed since or not
	given      [worldFiles]bool             // files it changed, then took from main in an update
	mainHad    []tree
	branchHad  []tree
	justLanded bool
	log        []string
}

func newWorld(h *history, seed int) *world {
	w := &world{r: rand.New(rand.NewPCG(uint64(seed), 434)), h: h, main: fmt.Sprintf("m%d", seed), b: fmt.Sprintf("b%d", seed)} //nolint:gosec // not for security
	for f := range w.onMain {
		if f == 0 || w.r.IntN(4) > 0 { // the last file may not exist yet
			for l := range w.onMain[f] {
				w.onMain[f][l] = w.fresh()
			}
		}
	}
	w.put(w.main, "", &tree{}, &w.onMain)
	h.fork(w.b, w.main)
	w.onBranch, w.fromMain = w.onMain, w.onMain
	w.mainHad, w.branchHad = []tree{w.onMain}, []tree{w.onMain}
	w.edit()
	for range 2 + w.r.IntN(14) {
		switch w.r.IntN(8) {
		case 0, 1:
			w.edit()
		case 2:
			w.update()
		case 3, 4:
			w.land()
		default:
			w.others()
		}
	}
	return w
}

func (w *world) fresh() string { return fmt.Sprintf("v%d", w.r.Uint32()) }

// put commits to on a branch that has from, as a merge of other when given.
func (w *world) put(branch, other string, from, to *tree) {
	var files []string
	for f := range to {
		switch {
		case to[f] == from[f]:
		case to[f][0] == "":
			files = append(files, fmt.Sprintf("-f%d", f))
		default:
			files = append(files, fmt.Sprintf("f%d=%s", f, strings.Join(to[f][:], "\n")))
		}
	}
	if other != "" {
		w.h.merge(branch, other, files...)
	} else {
		w.h.on(branch, files...)
	}
	w.log = append(w.log, fmt.Sprintf("%s %s %v", branch, other, *to))
}

// change returns from with one change: a new line, an earlier version of a file or a
// line, a deletion, or what the other side has.
func (w *world) change(from *tree, had []tree, other *tree) tree {
	t := *from
	f, l := w.r.IntN(worldFiles), w.r.IntN(worldLines)
	old := had[w.r.IntN(len(had))]
	switch k := w.r.IntN(10); {
	case k == 0:
		t[f] = [worldLines]string{}
	case k == 1:
		t[f] = old[f]
	case k <= 4 && other != nil:
		t[f] = other[f]
	case t[f][0] == "":
		for l := range t[f] {
			t[f][l] = w.fresh()
		}
	case k == 5 && old[f][l] != "":
		t[f][l] = old[f][l]
	case k == 6 && other != nil && other[f][l] != "":
		t[f][l] = other[f][l]
	default:
		t[f][l] = w.fresh()
	}
	return t
}

// edit is a commit on the branch.
func (w *world) edit() {
	to := w.change(&w.onBranch, w.branchHad, nil)
	for f := range to {
		for l := range to[f] {
			if to[f][l] != w.onBranch[f][l] {
				w.touched[f][l], w.wrote[f][l] = true, true
			}
		}
	}
	w.put(w.b, "", &w.onBranch, &to)
	w.onBranch, w.justLanded = to, false
	w.branchHad = append(w.branchHad, to)
}

// others is someone else's commit on main.
func (w *world) others() {
	to := w.change(&w.onMain, w.mainHad, &w.onBranch)
	w.put(w.main, "", &w.onMain, &to)
	w.onMain, w.justLanded = to, false
	w.mainHad = append(w.mainHad, to)
}

// update merges main into the branch. Where both changed a file it takes one
// side's. Now and then it drops main's change, or makes one of its own.
func (w *world) update() {
	to := w.onBranch
	for f := range to {
		mine, theirs := w.onBranch[f] != w.fromMain[f], w.onMain[f] != w.fromMain[f]
		if theirs && (!mine || w.r.IntN(2) == 0) && w.r.IntN(8) > 0 {
			to[f] = w.onMain[f]
			w.given[f] = w.given[f] || mine || w.touched[f] != [worldLines]bool{}
			w.touched[f] = [worldLines]bool{}
		}
	}
	if w.r.IntN(4) == 0 {
		to = w.change(&to, w.branchHad, nil)
	}
	for f := range to {
		for l := range to[f] {
			switch {
			case to[f][l] != w.onMain[f][l]:
				w.wrote[f][l] = true
			case to[f][l] != w.onBranch[f][l]:
				w.wrote[f][l] = false // now main's version
			}
		}
	}
	w.put(w.b, w.main, &w.onBranch, &to)
	w.onBranch, w.fromMain, w.justLanded = to, w.onMain, false
	w.branchHad = append(w.branchHad, to)
}

// land puts every file the branch contributed to on main as the branch has it.
// The check may still refuse for a file the branch changed and then took from
// main, when main has changed it since: it can't tell that from work to land.
func (w *world) land() {
	to, own := w.onMain, false
	for f := range to {
		if w.onBranch[f] != w.fromMain[f] || w.touched[f] != [worldLines]bool{} {
			to[f] = w.onBranch[f]
		}
		own = own || w.onBranch[f] != w.fromMain[f]
	}
	w.put(w.main, "", &w.onMain, &to)
	w.onMain, w.justLanded = to, own
	for f := range to {
		if w.given[f] && to[f] != w.onBranch[f] {
			w.justLanded = false
		}
	}
	w.mainHad = append(w.mainHad, to)
}

// missing names a line whose version the branch made and main doesn't have now,
// or "".
func (w *world) missing() string {
	for f := range w.onBranch {
		for l, v := range w.onBranch[f] {
			if v != w.onMain[f][l] && w.wrote[f][l] {
				return fmt.Sprintf("line %d of f%d, %q", l, f, v)
			}
		}
	}
	return ""
}

// The landing branch is never the one to remove, also under another spelling,
// which opens the same ref where the disk ignores case.
func TestRemoveRefusesLandingBranch(t *testing.T) {
	for _, landing := range []string{"session/lb", "Session/LB"} {
		for _, force := range []bool{false, true} {
			ctx, root := setupWorkspace(t)
			opt := defaultOpts(root)
			wt, err := Create(ctx, "lb", opt, &bytes.Buffer{})
			if err != nil {
				t.Fatal(err)
			}
			commitFile(t, ctx, wt, "one.txt", "1\n", "one")
			opt.Local, opt.LandingBranch, opt.Force = true, landing, force
			wantKept(t, Remove(ctx, "lb", opt, &bytes.Buffer{}), wt)
			if !gitx.RefExists(ctx, root, "refs/heads/session/lb") {
				t.Errorf("%s, force %v: the branch is gone", landing, force)
			}
		}
	}
}

// A local landing branch whose name ends with a Unicode space, named or as an
// alias, is read as any other.
func TestRemoveWithUnicodeSpaceInLanding(t *testing.T) {
	for _, alias := range []bool{false, true} {
		ctx, root := setupWorkspace(t)
		opt := defaultOpts(root)
		opt.Local = true
		mustGit(t, ctx, root, "branch", "-m", "main", "trunk\u00a0")
		if alias {
			mustGit(t, ctx, root, "symbolic-ref", "refs/heads/main", "refs/heads/trunk\u00a0")
		} else {
			opt.LandingBranch = "trunk\u00a0"
		}
		if _, err := Create(ctx, "sp", opt, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		var log bytes.Buffer
		if err := Remove(ctx, "sp", opt, &log); err != nil {
			t.Errorf("alias %v: %v\n%s", alias, err, log.String())
		}
	}
}

// Nor when its name is encoded another way, with or without a file of its own.
func TestRemoveRefusesLandingBranchInOtherEncoding(t *testing.T) {
	for _, packed := range []bool{false, true} {
		ctx, root := setupWorkspace(t)
		opt := defaultOpts(root)
		opt.BranchPrefix = "cafe\u0301/"
		wt, err := Create(ctx, "s1", opt, &bytes.Buffer{})
		if err != nil {
			t.Fatal(err)
		}
		commitFile(t, ctx, wt, "one.txt", "1\n", "one")
		if packed {
			mustGit(t, ctx, root, "pack-refs", "--all")
		}
		opt.Local, opt.LandingBranch = true, "caf\u00e9/s1"
		wantKept(t, Remove(ctx, "s1", opt, &bytes.Buffer{}), wt)
	}
}

// Nor is it removed under the name it has as an alias, or when it is an alias of
// something that isn't a plain branch.
func TestRemoveRefusesLandingAliasItself(t *testing.T) {
	for _, c := range []struct{ landing, to string }{
		{"session/la", "refs/heads/trunk"},
		{"main", "refs/worktree/x"},
		{"main", "refs/heads/session/la"},
		{"main", "refs/heads/Session/LA"},
	} {
		for _, force := range []bool{false, true} {
			ctx, root := setupWorkspace(t)
			opt := defaultOpts(root)
			wt, err := Create(ctx, "la", opt, &bytes.Buffer{})
			if err != nil {
				t.Fatal(err)
			}
			mustGit(t, ctx, wt, "switch", "--quiet", "--detach")
			mustGit(t, ctx, root, "switch", "--quiet", "--detach")
			mustGit(t, ctx, root, "branch", "trunk")
			mustGit(t, ctx, root, "symbolic-ref", "refs/heads/"+c.landing, c.to)
			opt.Local, opt.LandingBranch, opt.Force = true, c.landing, force
			wantKept(t, Remove(ctx, "la", opt, &bytes.Buffer{}), wt)
		}
	}
}

// A landing branch that is an alias of another one works like that one.
func TestRemoveWithLandingAlias(t *testing.T) {
	ctx, root := setupWorkspace(t)
	mustGit(t, ctx, root, "branch", "-m", "main", "trunk")
	mustGit(t, ctx, root, "symbolic-ref", "refs/heads/main", "refs/heads/trunk")
	opt := defaultOpts(root)
	opt.Local = true
	wt, err := Create(ctx, "al", opt, &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	commitFile(t, ctx, wt, "one.txt", "1\n", "one")
	wantKept(t, Remove(ctx, "al", opt, &bytes.Buffer{}), wt)
	mustGit(t, ctx, root, "merge", "--quiet", "--squash", "session/al")
	mustGit(t, ctx, root, "commit", "--quiet", "-m", "squashed")
	var log bytes.Buffer
	if err := Remove(ctx, "al", opt, &log); err != nil {
		t.Errorf("%v\n%s", err, log.String())
	}
}

package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
		{"A2 main changed the files again", start().on("b", "a=a1").on("main", "a=a1").on("main", "a=a2").on("main", "-a"), true, ""},
		{"A2 main put a file back as it was", start().on("b", "a=a1").on("main", "a=a1").on("main", "a=a0"), false, "no commit"},
		{"A2 main put it back and brought it in again", start().on("b", "a=a1").on("main", "a=a1").on("main", "a=a0").on("main", "a=a1").on("main", "a=a2"), true, ""},
		{"A2 main put a file back as it was, then changed it", start().on("b", "a=a1").on("main", "a=a1").on("main", "a=a0").on("main", "a=a2"), false, "no commit"},
		{"A12 main deleted the same file and undid it", start().on("b", "-k").on("main", "-k").on("main", "k=k0"), false, "no commit"},
		{"A12 main deletes a file the branch added", start().on("b", "n=n1", "a=a1").on("main", "n=n1", "a=a1").on("main", "-n"), false, "no commit"},
		{"A12 a mode change made and undone", start().on("b", "a!=a0").on("main", "a!=a0").on("main", "a=a0"), false, "no commit"},
		{"A3 newer commit", start().on("b", "a=a1").on("main", "a=a1").on("b", "a=a2"), false, "no commit"},
		{"A3 newer commit, another file", start().on("b", "a=a1").on("main", "a=a1").on("b", "n=n1"), false, "no commit"},
		{"never merged", start().on("b", "a=a1").on("main", "k=k1"), false, "no commit"},
		{"main has nothing new", start().on("b", "a=a1"), false, "no commit"},
		{"A4 one file put back", start().on("b", "a=a1").on("main", "a=a1").on("b", "a=a0"), false, "no commit"},
		{"A4 one of several put back", start().on("b", "a=a1", "k=k1").on("main", "a=a1", "k=k1").on("b", "a=a0"), false, "no commit"},
		{"A4 put back after a rebase merge", start().on("b", "k=k1").on("b", "a=a1").on("main", "k=k1").on("main", "a=a1").on("b", "a=a0"), false, "no commit"},
		{"A4 put back after two pull requests", start().on("b", "k=k1").on("main", "k=k1").on("b", "a=a1").on("main", "a=a1").on("b", "a=a0"), false, "no commit"},
		{"A4 put back, the merge combined another change", start().on("b", "k=k1").on("b", "a=a1").on("main", "a=a-other").on("main", "k=k1", "a=a-both").on("b", "a=a0"), false, "no commit"},
		{"A4 put back, combined between two landings", start().on("b", "k=k1").on("main", "k=k1").on("b", "a=a1").on("main", "a=a-other").on("main", "a=a-both").on("b", "a=a0"), false, "no commit"},
		{"A4 added file deleted again after landing", start().on("b", "k=k1").on("b", "n=n1").on("main", "k=k1").on("main", "n=n1").on("b", "-n"), false, "no commit"},
		{"put back and landed", start().on("b", "k=k1").on("b", "a=a1").on("b", "a=a0").on("main", "k=k1"), true, ""},
		{"put back, landed and changed since", start().on("b", "k=k1").on("b", "a=a1").on("b", "a=a0").on("main", "k=k1").on("main", "a=a2"), false, "no commit"},
		{"A5 whitespace differs", start().on("b", "a=x y").on("main", "a=x  y"), false, "no commit"},
		{"A5 mode differs", start().on("b", "a!=a1").on("main", "a=a1"), false, "no commit"},
		{"A5 only the mode changed, not landed", start().on("b", "a!=a0").on("main", "k=k1"), false, "no commit"},
		{"A5 only the mode changed, landed", start().on("b", "a!=a0").on("main", "a!=a0"), true, ""},
		{"A5 one path of two", start().on("b", "a=a1", "k=k1").on("main", "a=a1", "k=k2"), false, "no commit"},
		{"A6 file added and deleted before the merge", start().on("b", "n=n1").on("b", "-n", "a=a1").on("main", "a=a1"), true, ""},
		{"A6 main gets a file of that name later", start().on("b", "n=n1").on("b", "-n", "a=a1").on("main", "a=a1").on("main", "n=other"), false, "no commit"},
		{"A7 only empty commits", start().on("b").on("main", "a=a1"), false, "no commit"},
		{"A7 commits cancel out", start().on("b", "a=a1").on("b", "a=a0").on("main", "k=k1"), false, "no commit"},
		{"A8 updated from main by a merge", start().on("b", "a=a1").on("main", "k=k1").merge("b", "main", "k=k1").on("main", "a=a1"), false, "merge commits"},
		{"unrelated history", start().on("other", "a=a1").fork("b", "other").on("b", "a=a2").on("main", "a=a2"), false, "isn't here"},
		{"A1 the tip is an ancestor", start().on("b", "a=a1").fork("main", "b").on("main", "k=k1"), true, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			// b may have no commit of its own yet.
			dir := c.h.write(ctx, t)
			v := judgeLanded(ctx, dir, "refs/heads/b", "refs/heads/main", "")
			if v.landed != c.landed || !strings.Contains(v.why, c.why) {
				t.Fatalf("got %+v, want landed %v, why %q", v, c.landed, c.why)
			}
			if c.landed {
				return
			}
			// A10: the merged pull request's last commit proves it instead,
			// and only at exactly that commit.
			tip, err := gitx.RevParse(ctx, dir, "refs/heads/b")
			if err != nil {
				t.Fatal(err)
			}
			if v := judgeLanded(ctx, dir, "refs/heads/b", "refs/heads/main", tip); !v.landed || !strings.Contains(v.by, tip) {
				t.Errorf("--merged-head at the tip: %+v", v)
			}
			older, err := gitx.RevParse(ctx, dir, "refs/heads/b^")
			if err != nil {
				t.Fatal(err)
			}
			if v := judgeLanded(ctx, dir, "refs/heads/b", "refs/heads/main", older); v.landed ||
				!strings.Contains(v.why, "not the one named with --merged-head") || !strings.Contains(v.why, c.why) {
				t.Errorf("--merged-head at another commit: %+v", v)
			}
		})
	}
}

// A1: the log names the commit that has the work, not a later one.
func TestJudgeLandedNamesCommit(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available on PATH")
	}
	ctx := context.Background()
	dir := start().on("b", "a=a1").on("main", "k=k1").on("main", "a=a1").on("main", "k=k2").write(ctx, t)
	want, err := gitx.RevParse(ctx, dir, "main~1")
	if err != nil {
		t.Fatal(err)
	}
	if v := judgeLanded(ctx, dir, "refs/heads/b", "refs/heads/main", ""); !v.landed || !strings.Contains(v.by, want) {
		t.Fatalf("got %+v, want commit %s", v, want)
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
		v := judgeLanded(ctx, dst, "refs/remotes/origin/b", "refs/remotes/origin/main", "")
		if v.landed != landed {
			t.Errorf("depth %s: %+v, want landed %v", depth, v, landed)
		}
	}
}

// Names Windows doesn't allow in a repository are read as they are too.
func TestParseChangesOddNames(t *testing.T) {
	id := strings.Repeat("a", 40)
	for _, name := range []string{"a\tb", "a\nb", ":100644 x", id, " a ", `"a"`} {
		got, err := parseChanges([]byte(id + "\x00:000000 100644 0 1 A\x00" + name + "\x00"))
		if err != nil || len(got) != 1 || len(got[0].changes) != 1 || got[0].changes[0].path != name {
			t.Errorf("%q: %+v, %v", name, got, err)
		}
	}
}

func TestParseChangesRefusesUnknown(t *testing.T) {
	id := strings.Repeat("a", 40)
	for _, bad := range []string{
		"x\x00",
		":100644 100644 1 2 M\x00a\x00", // no commit before it
		id + "\x00:100644 100644 1 2 M\x00",
		id + "\x00:100644 100644 1 2\x00a\x00",
		id + "\x00\x00",
	} {
		if got, err := parseChanges([]byte(bad)); err == nil {
			t.Errorf("%q parsed as %+v", bad, got)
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
	commitFile(t, ctx, root, "one.txt", "changed since\n", "later")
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
	squashed, err := gitx.RevParse(ctx, root, "main~1")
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
	if !strings.Contains(log.String(), squashed) {
		t.Errorf("the log doesn't name %s:\n%s", squashed, log.String())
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

// A3: a commit made while the removal runs is judged by nobody, so it stops the
// removal before the worktree goes, with the earlier step undone.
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
			undone := false
			opt := RemoveOptions{Options: defaultOpts(root), Before: func(path string) (func() error, error) {
				commitFile(t, ctx, path, "late.txt", "late\n", "late")
				return func() error { undone = true; return nil }, nil
			}}
			wantKept(t, RemoveWith(ctx, "mv", &opt, &bytes.Buffer{}), wt)
			if !undone {
				t.Error("the step before the removal wasn't undone")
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

// The same once the worktree is gone: the branch stays.
func TestRemoveBranchMovesLate(t *testing.T) {
	ctx, root, wt := squashFixture(t, "late")
	mustGit(t, ctx, root, "worktree", "remove", wt)
	moved := &onLine{prefix: "no worktree at", do: func() {
		mustGit(t, ctx, root, "branch", "--force", "session/late", "main")
	}}
	err := Remove(ctx, "late", defaultOpts(root), moved)
	wantExitMsg(t, err, cgerr.ExitDirty, "changed or disappeared")
	if moved.do != nil || !gitx.RefExists(ctx, root, "refs/heads/session/late") {
		t.Error("the branch wasn't moved, or is gone")
	}
}

// A branch that appears only after the check was judged by nobody either: the
// removal keeps it.
func TestRemoveBranchAppears(t *testing.T) {
	ctx, root, wt := squashFixture(t, "ap")
	mustGit(t, ctx, wt, "switch", "--quiet", "--detach")
	mustGit(t, ctx, root, "branch", "-D", "session/ap")
	opt := RemoveOptions{Options: defaultOpts(root), Before: func(string) (func() error, error) {
		mustGit(t, ctx, root, "branch", "session/ap", "main")
		return nil, nil
	}}
	wantKept(t, RemoveWith(ctx, "ap", &opt, &bytes.Buffer{}), wt)
	if !gitx.RefExists(ctx, root, "refs/heads/session/ap") {
		t.Error("the branch is gone")
	}
}

// TestProvedByRandom runs provedBy over random histories and compares it with
// what really landed: it must never accept a branch whose removal would
// lose something (world.lost). New versions are unique, as most edits' content
// is, but both sides also put paths back as they were, and main also makes the
// branch's change on its own.
func TestProvedByRandom(t *testing.T) {
	const runs = 200_000
	r := rand.New(rand.NewPCG(434, 339)) //nolint:gosec // a fixed seed, so a failure repeats
	accepted, landedAll := 0, 0
	for i := range runs {
		w := newWorld(r)
		for range 2 + r.IntN(9) {
			w.act()
		}
		if len(w.branch) == 0 {
			continue
		}
		all := w.landed != nil && maps.Equal(w.landed, w.tipState)
		lost := w.lost()
		if all {
			landedAll++
		}
		if got := provedBy(w.branch, w.main); got != "" {
			accepted++
			if lost != "" {
				t.Fatalf("run %d: accepted by %s, but %s would be lost: last landed %v, now %v\nbranch %+v\nmain %+v", i, got, lost, w.landed, w.tipState, w.branch, w.main)
			}
		}
	}
	// Guards the test itself: histories that land must be common, and mostly
	// recognised, else the check above says little.
	if landedAll < runs/10 || accepted < landedAll/2 {
		t.Errorf("%d of %d histories landed, %d recognised", landedAll, runs, accepted)
	}
}

// world is a random history: a branch without merges and the landing branch,
// both from the same commit.
type world struct {
	r            *rand.Rand
	next         int
	base         map[string]version
	tipState     map[string]version
	mainState    map[string]version
	seen         map[string][]version // versions a path has had on the branch
	branch, main []commitChanges
	landed       map[string]version // the branch's versions at its last landing, nil before one
}

// lost returns a path the branch changed whose version there was in no landing
// and isn't on main now, or "". One that main had on its own counts only when
// main undid it: otherwise main replaced it with something newer.
func (w *world) lost() string {
	for _, c := range w.branch {
		for _, ch := range c.changes {
			v := w.tipState[ch.path]
			had := slices.ContainsFunc(w.main, func(m commitChanges) bool {
				return slices.ContainsFunc(m.changes, func(on change) bool { return on.path == ch.path && on.new == v })
			})
			if w.mainState[ch.path] != v && (w.landed == nil || w.landed[ch.path] != v) &&
				(!had || w.mainState[ch.path] == w.base[ch.path]) {
				return ch.path
			}
		}
	}
	return ""
}

func newWorld(r *rand.Rand) *world {
	w := &world{r: r, base: map[string]version{}, tipState: map[string]version{}, mainState: map[string]version{}, seen: map[string][]version{}}
	for _, p := range []string{"a", "b", "c"}[:1+r.IntN(3)] {
		v := w.fresh()
		if r.IntN(3) == 0 {
			v = "absent"
		}
		w.base[p], w.tipState[p], w.mainState[p] = v, v, v
		w.seen[p] = []version{v}
	}
	return w
}

func (w *world) fresh() version {
	w.next++
	return version(fmt.Sprintf("v%d", w.next))
}

// commit applies to to state and returns the commit, or none when nothing
// changes.
func (w *world) commit(state, to map[string]version) (commitChanges, bool) {
	w.next++
	c := commitChanges{commit: fmt.Sprintf("c%d", w.next)}
	for p, v := range to {
		if state[p] != v {
			c.changes = append(c.changes, change{path: p, old: state[p], new: v})
			state[p] = v
		}
	}
	return c, len(c.changes) > 0
}

func (w *world) act() {
	switch w.r.IntN(6) {
	case 0, 1, 2: // a commit on the branch, putting paths back now and then
		to := map[string]version{}
		for p := range w.base {
			switch w.r.IntN(4) {
			case 0:
				to[p] = w.fresh()
			case 1:
				to[p] = w.seen[p][w.r.IntN(len(w.seen[p]))]
			}
		}
		if c, ok := w.commit(w.tipState, to); ok {
			w.branch = append(w.branch, c)
			for p, v := range to {
				w.seen[p] = append(w.seen[p], v)
			}
		}
	case 3: // someone else's change on main
		for p := range w.base {
			if w.r.IntN(2) == 0 {
				v := w.fresh()
				switch w.r.IntN(4) {
				case 0:
					v = w.tipState[p] // the branch's change, made on its own
				case 1:
					v = w.base[p] // undone
				}
				w.land(map[string]version{p: v})
				return
			}
		}
	case 4: // squash merge
		w.land(w.merged(w.base, w.tipState))
		w.landed = maps.Clone(w.tipState)
	case 5: // rebase merge
		for _, c := range w.branch {
			from, to := map[string]version{}, map[string]version{}
			for _, ch := range c.changes {
				from[ch.path], to[ch.path] = ch.old, ch.new
			}
			w.land(w.merged(from, to))
		}
		w.landed = maps.Clone(w.tipState)
	}
}

func (w *world) land(to map[string]version) {
	if c, ok := w.commit(w.mainState, to); ok {
		w.main = append(w.main, c)
	}
}

// merged is what a three-way merge puts on main for a change from from to to.
// Where main changed the path too, the result is a new combined version, or
// one side's when a person resolves it so.
func (w *world) merged(from, to map[string]version) map[string]version {
	out := map[string]version{}
	for p, v := range to {
		switch on := w.mainState[p]; {
		case v == from[p] || v == on: // nothing to bring in
		case on == from[p]:
			out[p] = v
		default:
			switch w.r.IntN(3) {
			case 0:
				out[p] = v
			case 1:
				out[p] = w.fresh()
			}
		}
	}
	return out
}

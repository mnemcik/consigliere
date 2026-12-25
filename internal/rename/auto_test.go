package rename

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/session"
)

// until ends when the file at path is there.
type until struct {
	context.Context
	path string
}

func (u until) Err() error {
	if _, err := os.Lstat(u.path); err != nil {
		return nil //nolint:nilerr // it goes on
	}
	return context.DeadlineExceeded
}

func (u until) Done() <-chan struct{} {
	c := make(chan struct{})
	if u.Err() != nil {
		close(c)
	}
	return c
}

// When the time ends, moving stops before the next file. It is said only when
// something wasn't done, and no file is called unignored without git's answer.
func TestTidyStopsInTime(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		files      []string
		moved      int
		unfinished bool
	}{
		"files left":             {[]string{"a", "b", "sub/c"}, 1, true},
		"all moved":              {[]string{"a"}, 1, false},
		"an ignored one, by git": {[]string{"a.env"}, 1, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, write := tidyFixture(t)
			write(".gitignore", "*.env\n")
			for _, f := range c.files {
				write("projects/Old One/"+f, "x")
			}
			ctx := until{r.ctx, filepath.Join(r.dir, "projects", "new", c.files[0])}
			moved, stays, unignored := Tidy(ctx, r.dir, oldToNew)
			if n, unfinished := CountStays(stays); moved != c.moved || n != 0 || unfinished != c.unfinished || len(unignored) != 0 {
				t.Errorf("moved %d, stays %+v, unignored %q", moved, stays, unignored)
			}
			for _, f := range c.files[1:] {
				if r.read("projects/Old One/"+f) != "x" {
					t.Errorf("%s was moved", f)
				}
			}
		})
	}
	r, write := tidyFixture(t)
	write("projects/Old One/a", "x")
	ended, cancel := context.WithCancel(r.ctx)
	cancel()
	moved, stays, _ := Tidy(ended, r.dir, oldToNew)
	if n, unfinished := CountStays(stays); moved != 0 || n != 0 || !unfinished {
		t.Errorf("without time: moved %d, stays %+v", moved, stays)
	}
}

// A new project in an old folder stays after a pull, also before its first commit.
func TestTidyMainLeavesANewProject(t *testing.T) {
	t.Parallel()
	r, write := tidyFixture(t)
	head := r.git("rev-parse", "HEAD")
	write("projects/Old One/notes", "x")
	write("projects/Old One/README.md", "new")
	if d := TidyMain(r.ctx, r.ctx, r.dir, head, oldToNew); d != (AutoDone{Stays: 1}) || r.read("projects/Old One/notes") != "x" {
		t.Errorf("%+v", d)
	}
	if err := os.Remove(filepath.Join(r.dir, "projects", "Old One", "README.md")); err != nil {
		t.Fatal(err)
	}
	if d := TidyMain(r.ctx, r.ctx, r.dir, head, oldToNew); d != (AutoDone{Moved: 1}) || r.read("projects/new/notes") != "x" {
		t.Errorf("without it: %+v", d)
	}
}

// When it can't be found out where the files are, that is said, but only for
// projects: an area is one file, and git tracks it.
func TestTidyMainWithoutAnAnswer(t *testing.T) {
	t.Parallel()
	r, _ := tidyFixture(t)
	head := r.git("rev-parse", "HEAD")
	ended, cancel := context.WithCancel(r.ctx)
	cancel()
	area := []session.Rename{{Kind: session.RenameArea, Old: "Old", New: "new"}}
	if d := TidyMain(r.ctx, ended, r.dir, head, oldToNew); d != (AutoDone{Unfinished: true}) {
		t.Errorf("no time: %+v", d)
	}
	if d := TidyMain(r.ctx, r.ctx, r.dir, strings.Repeat("1", 40), oldToNew); d != (AutoDone{Unfinished: true}) {
		t.Errorf("git fails: %+v", d)
	}
	if d := TidyMain(r.ctx, ended, r.dir, head, area); d != (AutoDone{}) {
		t.Errorf("an area: %+v", d)
	}
}

func TestAutoFile(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	file := filepath.Join(r.dir, ".git", autoFile)
	if err := (&Auto{Said: "x"}).Write(r.ctx, r.dir); err != nil {
		t.Fatal(err)
	}
	if got := ReadAuto(r.ctx, r.dir); got.Said != "x" {
		t.Errorf("%+v", got)
	}
	for _, text := range []string{"", "{", `{"said":"x","done":3}`, `{"said":"` + strings.Repeat("a", maxAutoBytes) + `"}`} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := ReadAuto(r.ctx, r.dir); got.Said != "" || got.Done != nil {
			t.Errorf("%.20q: %+v", text, got)
		}
	}
	if left, _ := filepath.Glob(file + ".*"); len(left) != 0 {
		t.Errorf("left: %q", left)
	}
	if runtime.GOOS == "windows" {
		return // making links needs a privilege
	}
	elsewhere := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(elsewhere, []byte(`{"said":"x"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.Remove(file), os.Symlink(elsewhere, file)); err != nil {
		t.Fatal(err)
	}
	if got := ReadAuto(r.ctx, r.dir); got.Said != "" {
		t.Error("a link was followed")
	}
}

func TestFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := Failure(ctx, errors.New("commit 0123abcdef can't be signed"))
	if b := Failure(ctx, errors.New("commit fedcba9876 can't be signed")); a != b || KindOf(a) != FailedOther {
		t.Errorf("%q and %q", a, b)
	}
	if b := Failure(ctx, errors.New("another reason")); a == b || strings.Contains(b, "reason") {
		t.Errorf("%q", b)
	}
	for code, want := range map[int]FailureKind{cgerr.ExitUsage: FailedOther, cgerr.ExitPushFail: FailedBusy, cgerr.ExitAssertFail: FailedUnsure,
		cgerr.ExitLandingBlocked: FailedBlocked, cgerr.ExitRemote: FailedRemote} {
		if got := KindOf(Failure(ctx, cgerr.New(code, "x"))); got != want {
			t.Errorf("code %d: %s, want %s", code, got, want)
		}
	}
	ended, cancel := context.WithCancel(ctx)
	cancel()
	if got := KindOf(Failure(ended, errors.New("x"))); got != FailedTimeout {
		t.Errorf("%s", got)
	}
	if got := KindOf(Failure(ended, cgerr.New(cgerr.ExitAssertFail, "x"))); got != FailedUnsure {
		t.Errorf("a push that succeeded before the time was over: %s", got)
	}
}

// Only what the record gained counts, and only while the new name is in use and
// the old one isn't. The old one was an item before: a record that names another
// folder leads nowhere.
func TestNewRenames(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	rec := func(es ...session.Rename) string {
		b, err := (&session.Renames{Entries: es}).Marshal()
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	p := func(old, renamed string) session.Rename {
		return session.Rename{Kind: session.RenameProject, Old: old, New: renamed}
	}
	first := r.commit(map[string]any{"projects/one/README.md": "x", "projects/Two/README.md": "x", "projects/Three/README.md": "x", "projects/Four/README.md": "x", session.RenamesFile: rec(p("One", "one"))})
	second := r.commit(map[string]any{"projects/Two/README.md": nil, "projects/Four/README.md": nil, "projects/two/README.md": "x", "projects/three/README.md": "x", "projects/local/README.md": "x",
		session.RenamesFile: rec(p("One", "one"), p("Two", "two"), p("Three", "three"), p("Four", "four"), p("Local", "local"))})
	if got, err := NewRenames(r.ctx, r.dir, first, second); err != nil || !slices.Equal(got, []session.Rename{p("Two", "two")}) {
		t.Errorf("%+v, %v", got, err)
	}
	broken := r.commit(map[string]any{session.RenamesFile: "{"})
	for _, c := range [][2]string{{"", second}, {second, ""}, {second, second}, {second, broken}, {broken, second}} {
		if got, err := NewRenames(r.ctx, r.dir, c[0], c[1]); err != nil || len(got) != 0 {
			t.Errorf("%v: %+v, %v", c, got, err)
		}
	}
	ended, cancel := context.WithCancel(r.ctx)
	cancel()
	if _, err := NewRenames(ended, r.dir, first, second); err == nil {
		t.Error("without time, no error")
	}
}

// A record that isn't valid has no entries. One that git couldn't read isn't
// known, so that is no "nothing to do".
func TestUnreadRecord(t *testing.T) {
	t.Parallel()
	if err := unread(errors.New("not JSON")); err != nil {
		t.Error(err)
	}
	r := newRepo(t)
	id := r.commit(map[string]any{session.RenamesFile: "{}"})
	tree, err := ReadTree(r.ctx, r.dir, id)
	if err != nil {
		t.Fatal(err)
	}
	ended, cancel := context.WithCancel(r.ctx)
	cancel()
	if _, err := tree.Record(ended); unread(err) == nil {
		t.Errorf("%v counts as read", err)
	}
}

// endsAfterLanding is a lander whose landing leaves a file, for until.
type endsAfterLanding struct {
	*repo
	mark string
}

func (l endsAfterLanding) Land(ctx context.Context, commit, parent, title, body string) (Landed, error) {
	res, err := l.repo.Land(ctx, commit, parent, title, body)
	return res, errors.Join(err, os.WriteFile(l.mark, nil, 0o600))
}

// The time ends right after the landing: the rename counts, and it is known that
// files can have stayed.
func TestApplyWithoutTimeForTheFiles(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.commit(map[string]any{"projects/My Project/README.md": "x"})
	mark := filepath.Join(t.TempDir(), "landed")
	o := r.options()
	o.Lander = endsAfterLanding{r, mark}
	rep, err := Apply(until{r.ctx, mark}, o)
	if err != nil {
		t.Fatal(err)
	}
	if n, unfinished := CountStays(rep.Stays); len(rep.Renamed) != 1 || rep.Pending || n != 0 || !unfinished {
		t.Errorf("%+v", rep)
	}
}

// A main checkout on a branch without a commit is only behind.
func TestMainCheckoutWithoutACommit(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	commit := r.git("rev-parse", "main")
	r.git("symbolic-ref", "HEAD", "refs/heads/unborn")
	if dir, behind, err := mainCheckout(r.ctx, r.dir, commit); dir != "" || !behind || err != nil {
		t.Errorf("%q, %v, %v", dir, behind, err)
	}
}

// What the main checkout has goes by the history the commits record.
func TestMainCheckoutByRecordedHistory(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	commit := r.git("commit-tree", "-m", "elsewhere", "main^{tree}")
	info := filepath.Join(r.dir, ".git", "info")
	if err := os.MkdirAll(info, 0o755); err != nil {
		t.Fatal(err)
	}
	line := r.git("rev-parse", "main") + " " + commit + "\n"
	if err := os.WriteFile(filepath.Join(info, "grafts"), []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
	if dir, behind, err := mainCheckout(r.ctx, r.dir, commit); dir != "" || !behind || err != nil {
		t.Errorf("%q, %v, %v", dir, behind, err)
	}
}

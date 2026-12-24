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

// What stayed is tried again for its exact path, and only while it is what a run
// left.
func TestMoveAgain(t *testing.T) {
	t.Parallel()
	r, write := tidyFixture(t)
	write("projects/Old One/a", "mine")
	write("projects/Old One/deep/b", "mine")
	write("projects/new/a", "theirs")
	write("projects/new/deep", "a file")
	_, stays, _ := Tidy(r.ctx, r.dir, oldToNew)
	want := []Move{{"projects/Old One/a", "projects/new/a"}, {"projects/Old One/deep/b", "projects/new/deep/b"}}
	left := Again(stays)
	if !slices.Equal(left, want) {
		t.Fatalf("left %+v", left)
	}
	// Still in the way.
	if moved, _, again := MoveAgain(r.ctx, r.dir, left); moved != 0 || !slices.Equal(again, want) || r.read("projects/new/a") != "theirs" {
		t.Errorf("moved %d, left %+v", moved, again)
	}
	write("projects/Old One/later", "x")
	for _, p := range []string{"a", "deep"} {
		if err := os.Remove(filepath.Join(r.dir, "projects", "new", p)); err != nil {
			t.Fatal(err)
		}
	}
	if moved, _, again := MoveAgain(r.ctx, r.dir, left); moved != 2 || len(again) != 0 || r.read("projects/new/deep/b") != "mine" ||
		r.read("projects/Old One/later") != "x" {
		t.Errorf("moved %d, left %+v", moved, again)
	}
	if _, err := os.Lstat(filepath.Join(r.dir, "projects", "Old One", "deep")); err == nil {
		t.Error("an emptied folder stays")
	}
	// Gone, or in use again: no longer tried.
	write("projects/Old One/a", "tracked")
	r.git("add", "projects/Old One/a")
	if err := os.Remove(filepath.Join(r.dir, "projects", "new", "a")); err != nil {
		t.Fatal(err)
	}
	if moved, _, again := MoveAgain(r.ctx, r.dir, left); moved != 0 || len(again) != 0 || r.read("projects/Old One/a") != "tracked" {
		t.Errorf("moved %d, left %+v", moved, again)
	}
}

// Without git's answer nothing moves, and what wasn't tried comes first next time.
func TestMoveAgainWithoutTime(t *testing.T) {
	t.Parallel()
	r, write := tidyFixture(t)
	write("projects/Old One/a", "x")
	moves := []Move{{"projects/Old One/a", "projects/new/a"}}
	ended, cancel := context.WithCancel(r.ctx)
	cancel()
	if moved, _, left := MoveAgain(ended, r.dir, moves); moved != 0 || !slices.Equal(left, moves) || r.read("projects/Old One/a") != "x" {
		t.Errorf("moved %d, left %+v", moved, left)
	}
	if moved, stays, _ := Tidy(ended, r.dir, oldToNew); moved != 0 || len(stays) == 0 {
		t.Errorf("Tidy moved %d, stays %+v", moved, stays)
	}
}

// The file in the git folder can be damaged: nothing outside the folders of
// projects and areas moves.
func TestMoveAgainRefusesOtherPaths(t *testing.T) {
	t.Parallel()
	r, write := tidyFixture(t)
	write("notes/n", "x")
	write("projects/Old One/x", "x")
	for _, m := range []Move{
		{"notes/n", "notes/m"},
		{"projects/Old One/x", "notes/new/x"},
		{"projects/../notes/n", "projects/new/n"},
		{"projects/Old One/x", "projects/new/../../notes/x"},
		{"projects/Old One/x", "projects/new"},
		{"projects", "projects"},
		{"", ""},
		{"/projects/Old One/x", "/projects/new/x"},
	} {
		if moved, _, left := MoveAgain(r.ctx, r.dir, []Move{m}); moved != 0 || len(left) != 0 {
			t.Errorf("%+v: moved %d, left %+v", m, moved, left)
		}
	}
	if r.read("notes/n") != "x" || r.read("projects/Old One/x") != "x" {
		t.Error("a file moved")
	}
}

func TestAutoFile(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	file := filepath.Join(r.dir, ".git", autoFile)
	many := make([]Move, maxMoves+5)
	if err := (&Auto{Said: "x", Left: many}).Write(r.ctx, r.dir); err != nil {
		t.Fatal(err)
	}
	if got := ReadAuto(r.ctx, r.dir); got.Said != "x" || len(got.Left) != maxMoves {
		t.Errorf("%q, %d left", got.Said, len(got.Left))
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
}

// Only what the record gained counts, and only while the new name is in use and
// the old one isn't.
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
	first := r.commit(map[string]any{"projects/one/README.md": "x", session.RenamesFile: rec(p("One", "one"))})
	second := r.commit(map[string]any{"projects/two/README.md": "x", "projects/three/README.md": "x", "projects/Three/README.md": "x",
		session.RenamesFile: rec(p("One", "one"), p("Two", "two"), p("Three", "three"), p("Four", "four"))})
	if got := NewRenames(r.ctx, r.dir, first, second); !slices.Equal(got, []session.Rename{p("Two", "two")}) {
		t.Errorf("%+v", got)
	}
	broken := r.commit(map[string]any{session.RenamesFile: "{"})
	for _, c := range [][2]string{{"", second}, {second, ""}, {second, second}, {second, broken}, {broken, second}} {
		if got := NewRenames(r.ctx, r.dir, c[0], c[1]); len(got) != 0 {
			t.Errorf("%v: %+v", c, got)
		}
	}
}

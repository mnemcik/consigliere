package notice

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/worktree"
)

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := gitx.Run(context.Background(), dir, append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return out
}

func commit(t *testing.T, dir string) string {
	t.Helper()
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "c")
	return git(t, dir, "rev-parse", "HEAD")
}

func newRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	commit(t, dir)
	return dir
}

func write(t *testing.T, dir, hash, user string) {
	t.Helper()
	if err := Write(context.Background(), dir, &Record{Commit: hash, User: user, Claude: "for Claude"}); err != nil {
		t.Fatal(err)
	}
}

func wantTaken(t *testing.T, dir, user string) {
	t.Helper()
	got := ""
	if r := Take(context.Background(), dir); r != nil {
		got = r.User
		if r.Claude != "for Claude" {
			t.Errorf("for Claude: %q", r.Claude)
		}
	}
	if got != user {
		t.Errorf("taken: %q, want %q", got, user)
	}
}

func recordPath(dir string) string { return filepath.Join(dir, ".git", file) }

// It waits for the commit in the main checkout, also when it is taken from a
// worktree that has the commit, and is taken once.
func TestTakeOnceTheMainCheckoutHasTheCommit(t *testing.T) {
	repo := newRepo(t)
	wt := filepath.Join(t.TempDir(), "wt")
	git(t, repo, "worktree", "add", "-q", "-b", "session", wt)
	c := commit(t, wt)
	write(t, wt, c, "one")
	wantTaken(t, wt, "")
	wantTaken(t, repo, "")
	git(t, repo, "merge", "-q", "--ff-only", "session")
	commit(t, repo) // one that comes after it does too
	wantTaken(t, wt, "one")
	wantTaken(t, repo, "")
	wantTaken(t, wt, "")
}

func TestWriteReplaces(t *testing.T) {
	repo := newRepo(t)
	gone := strings.Repeat("a", 40) // a commit that was dropped
	write(t, repo, gone, "one")
	wantTaken(t, repo, "")
	write(t, repo, git(t, repo, "rev-parse", "HEAD"), "two")
	wantTaken(t, repo, "two")
	wantTaken(t, repo, "")
}

func TestTakenByOneOfMany(t *testing.T) {
	repo := newRepo(t)
	write(t, repo, git(t, repo, "rev-parse", "HEAD"), "one")
	var wg sync.WaitGroup
	taken := make(chan *Record, 8)
	for range cap(taken) {
		wg.Go(func() {
			if r := Take(context.Background(), repo); r != nil {
				taken <- r
			}
		})
	}
	wg.Wait()
	if len(taken) != 1 {
		t.Errorf("%d took it", len(taken))
	}
}

func TestTakeDoesNotWait(t *testing.T) {
	repo := newRepo(t)
	write(t, repo, git(t, repo, "rev-parse", "HEAD"), "one")
	release, err := worktree.TryLockNotice(filepath.Join(repo, ".git"))
	if err != nil {
		t.Fatal(err)
	}
	wantTaken(t, repo, "")
	release()
	wantTaken(t, repo, "one")
}

func TestBrokenRecordsAreNone(t *testing.T) {
	repo := newRepo(t)
	head := git(t, repo, "rev-parse", "HEAD")
	valid := func(commit, user string) []byte {
		data, err := json.Marshal(Record{Commit: commit, User: user, Claude: "for Claude"})
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	for name, data := range map[string][]byte{
		"not JSON":        []byte("{"),
		"empty":           nil,
		"a short hash":    valid(head[:12], "x"),
		"a branch":        valid("main", "x"),
		"an option":       valid("--all", "x"),
		"a line after it": valid(head+"\n", "x"),
		"without a text":  valid(head, ""),
		"too big":         valid(head, strings.Repeat("x", maxBytes)),
	} {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(recordPath(repo), data, 0o600); err != nil {
				t.Fatal(err)
			}
			wantTaken(t, repo, "")
			if _, err := os.Stat(recordPath(repo)); err != nil {
				t.Error(err)
			}
		})
	}
	for _, r := range []Record{{Commit: head[:12], User: "x"}, {Commit: "main", User: "x"}, {Commit: head}, {Commit: head, User: strings.Repeat("x", maxBytes)}} {
		if err := Write(context.Background(), repo, &r); err == nil {
			t.Errorf("a record for %q was written", r.Commit)
		}
	}
}

func TestLinkedRecordIsNone(t *testing.T) {
	repo := newRepo(t)
	write(t, repo, git(t, repo, "rev-parse", "HEAD"), "one")
	other := filepath.Join(t.TempDir(), "other.json")
	if err := os.Rename(recordPath(repo), other); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, recordPath(repo)); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	wantTaken(t, repo, "")
	if _, err := os.Stat(other); err != nil {
		t.Error(err)
	}
}

// A cloned repository can track a folder that git takes for a bare repository.
func TestRecordInATrackedFolderIsNone(t *testing.T) {
	repo := newRepo(t)
	head := git(t, repo, "rev-parse", "HEAD")
	dir := filepath.Join(repo, "ws")
	git(t, repo, "init", "-q", "--bare", "ws")
	data, err := json.Marshal(Record{Commit: head, User: "x", Claude: "for Claude"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, file), data, 0o600); err != nil {
		t.Fatal(err)
	}
	wantTaken(t, dir, "")
	if _, err := os.Stat(filepath.Join(dir, "cg-notice.lock")); !os.IsNotExist(err) {
		t.Errorf("a lock file was left (%v)", err)
	}
	if err := Write(context.Background(), dir, &Record{Commit: head, User: "x"}); err == nil {
		t.Error("a record was written there")
	}
}

// Where the main checkout isn't beside the git folder, a record would never be shown.
func TestWriteRefusesOtherLayouts(t *testing.T) {
	refused := func(t *testing.T, dir, common string) {
		t.Helper()
		if err := Write(context.Background(), dir, &Record{Commit: git(t, dir, "rev-parse", "HEAD"), User: "x"}); err == nil {
			t.Error("a record was written")
		}
		if _, err := os.Stat(filepath.Join(common, file)); !os.IsNotExist(err) {
			t.Errorf("there is one (%v)", err)
		}
	}
	t.Run("separate git folder", func(t *testing.T) {
		dir, common := t.TempDir(), filepath.Join(t.TempDir(), "store")
		git(t, dir, "init", "-q", "--separate-git-dir", common)
		commit(t, dir)
		refused(t, dir, common)
	})
	t.Run("worktree of a bare repository", func(t *testing.T) {
		common, wt := filepath.Join(t.TempDir(), "own.git"), filepath.Join(t.TempDir(), "wt")
		git(t, newRepo(t), "clone", "-q", "--bare", ".", common)
		git(t, common, "worktree", "add", "-q", wt)
		refused(t, wt, common)
	})
	t.Run("submodule", func(t *testing.T) {
		repo := newRepo(t)
		git(t, repo, "-c", "protocol.file.allow=always", "submodule", "add", "-q", newRepo(t), "sub")
		refused(t, filepath.Join(repo, "sub"), filepath.Join(repo, ".git", "modules", "sub"))
	})
}

func TestTakeOutsideARepository(t *testing.T) { wantTaken(t, t.TempDir(), "") }

// #599, point 3: git gives the shared git folder relative to the folder a link
// leads to.
func TestSubfolderThroughALink(t *testing.T) {
	repo := newRepo(t)
	sub := filepath.Join(repo, "a", "ws")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(sub, link); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	head := git(t, repo, "rev-parse", "HEAD")
	for _, dirs := range [][2]string{{link, sub}, {sub, link}, {link, link}} {
		write(t, dirs[0], head, "one")
		wantTaken(t, dirs[1], "one")
		wantTaken(t, dirs[1], "")
	}
}

func TestReplaceTakesOver(t *testing.T) {
	ctx := context.Background()
	repo := newRepo(t)
	one := git(t, repo, "rev-parse", "HEAD")
	two := commit(t, repo)
	next := func(c, section string) func(*Record) *Record {
		return func(old *Record) *Record {
			r := &Record{Commit: c, User: "u", Claude: "for Claude", Sections: []string{section}, Commits: []string{c}}
			if old != nil {
				r.Sections, r.Commits = append(r.Sections, old.Sections...), append(r.Commits, old.Commits...)
			}
			return r
		}
	}
	for _, r := range []func(*Record) *Record{next(one, "a"), next(two, "b")} {
		if err := Replace(ctx, repo, r); err != nil {
			t.Fatal(err)
		}
	}
	got := Take(ctx, repo)
	if got == nil || strings.Join(got.Sections, " ") != "b a" || strings.Join(got.Commits, " ") != two+" "+one {
		t.Errorf("taken: %+v", got)
	}
	// Shown, so there is nothing to take over. A commit that is no hash isn't.
	if err := Replace(ctx, repo, func(old *Record) *Record {
		if old != nil {
			t.Errorf("not shown: %+v", old)
		}
		return &Record{Commit: one, User: "u", Commits: []string{"--all", one}}
	}); err != nil {
		t.Fatal(err)
	}
	if got := Take(ctx, repo); got == nil || strings.Join(got.Commits, " ") != one {
		t.Errorf("taken: %+v", got)
	}
	if err := Replace(ctx, repo, next("main", "a")); err == nil {
		t.Error("a record for a branch was written")
	}
}

func TestResolvedKeepsWhatItCannotResolve(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	if got := resolved(gone); got != gone {
		t.Errorf("%q", got)
	}
}

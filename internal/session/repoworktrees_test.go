package session

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// rawState reads a state file as a generic map.
func rawState(t *testing.T, root, id string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(ContextFile(root, id))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// R1: entries are added with '/' separators, other fields are kept, and an
// entry with the same path is replaced.
func TestAddRepoWorktree(t *testing.T) {
	root := t.TempDir()
	if err := WriteContext(root, "s1", Claim{Area: "a", Project: "p"}); err != nil {
		t.Fatal(err)
	}
	if err := SetWorktree(root, "s1", filepath.Join(root, "ws--own")); err != nil {
		t.Fatal(err)
	}
	ext := filepath.Join(root, "ext")
	one := RepoWorktree{Repo: ext, Path: filepath.Join(root, "ext--one"), Branch: "session/one"}
	two := RepoWorktree{Repo: ext, Path: filepath.Join(root, "ext--two"), Branch: "feat/two"}
	for _, e := range []RepoWorktree{one, two, {Repo: ext, Path: one.Path, Branch: "session/again"}} {
		if err := AddRepoWorktree(root, "s1", e); err != nil {
			t.Fatal(err)
		}
	}
	c, err := ReadContext(root, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if c.Area != "a" || c.Project != "p" || c.Worktree != filepath.Join(root, "ws--own") {
		t.Errorf("other fields changed: %+v", c)
	}
	want := []RepoWorktree{two, {Repo: ext, Path: one.Path, Branch: "session/again"}}
	if !reflect.DeepEqual(c.RepoWorktrees, want) {
		t.Errorf("entries = %+v, want %+v", c.RepoWorktrees, want)
	}
	for _, el := range rawState(t, root, "s1")[keyRepoWorktrees].([]any) {
		for _, k := range []string{"repo", "path"} {
			if v := el.(map[string]any)[k].(string); strings.Contains(v, `\`) {
				t.Errorf("%s stored with backslashes: %q", k, v)
			}
		}
	}
	if err := AddRepoWorktree(root, "../x", one); err == nil {
		t.Error("an invalid session ID was accepted")
	}
}

// R1: a malformed value under the key is replaced, never fatal.
func TestAddRepoWorktreeReplacesMalformed(t *testing.T) {
	root := t.TempDir()
	writeCtx(t, root, "s1", `{"area":"a","project":"p","repoWorktrees":"junk"}`)
	e := RepoWorktree{Repo: "/r", Path: "/r--x", Branch: "session/x"}
	if err := AddRepoWorktree(root, "s1", e); err != nil {
		t.Fatal(err)
	}
	c, _ := ReadContext(root, "s1")
	if len(c.RepoWorktrees) != 1 || c.Project != "p" {
		t.Errorf("got %+v", c)
	}
}

// R5: clearing removes every entry for the path in every session's file and
// deletes an array left empty; other entries and files stay.
func TestClearRepoWorktreeAll(t *testing.T) {
	root := t.TempDir()
	x := RepoWorktree{Repo: "/r", Path: "/r--x", Branch: "session/x"}
	y := RepoWorktree{Repo: "/r", Path: "/r--y", Branch: "session/y"}
	for _, a := range []struct {
		id string
		e  RepoWorktree
	}{{"s1", x}, {"s1", y}, {"s2", x}} {
		if err := AddRepoWorktree(root, a.id, a.e); err != nil {
			t.Fatal(err)
		}
	}
	writeCtx(t, root, "s3", `{"area":"a","project":"p"}`)
	before3, _ := os.ReadFile(ContextFile(root, "s3"))
	if err := ClearRepoWorktreeAll(root, `/r--x`); err != nil {
		t.Fatal(err)
	}
	osY := RepoWorktree{Repo: filepath.FromSlash(y.Repo), Path: filepath.FromSlash(y.Path), Branch: y.Branch} // ReadContext returns the OS form
	if c, _ := ReadContext(root, "s1"); !reflect.DeepEqual(c.RepoWorktrees, []RepoWorktree{osY}) {
		t.Errorf("s1 entries = %+v, want only y", c.RepoWorktrees)
	}
	if _, ok := rawState(t, root, "s2")[keyRepoWorktrees]; ok {
		t.Error("s2's empty array was kept")
	}
	if after3, _ := os.ReadFile(ContextFile(root, "s3")); !bytes.Equal(after3, before3) {
		t.Error("a file without the entry was rewritten")
	}
	if cleared, err := ClearRepoWorktree(root, "none", "/r--y"); cleared || err != nil {
		t.Errorf("missing file: cleared=%v err=%v", cleared, err)
	}
	if _, err := os.Stat(ContextFile(root, "none")); !os.IsNotExist(err) {
		t.Error("a missing file was created")
	}
	if err := ClearRepoWorktreeAll(filepath.Join(root, "nothing"), "/r--y"); err != nil {
		t.Errorf("no session-context directory: %v", err)
	}
}

// R6: the key never changes the badge, and a malformed value never costs it.
func TestRepoWorktreesDontChangeBadge(t *testing.T) {
	root := t.TempDir()
	writeCtx(t, root, "plain", `{"area":"a","project":"p","dirty":true}`)
	writeCtx(t, root, "with", `{"area":"a","project":"p","dirty":true,"repoWorktrees":[{"repo":"/r","path":"/r--x","branch":"b"}]}`)
	writeCtx(t, root, "bad", `{"area":"a","project":"p","dirty":true,"repoWorktrees":{"x":1}}`)
	writeCtx(t, root, "badel", `{"area":"a","project":"p","dirty":true,"repoWorktrees":[1,{"path":""},{"repo":"/r","path":"/r--z"}]}`)
	writeCtx(t, root, "only", `{"repoWorktrees":[{"repo":"/r","path":"/r--x","branch":"b"}]}`)
	ctx := context.Background()
	want := Statusline(ctx, root, StatuslineInput{SessionID: "plain"}, "", "")
	if want == "" {
		t.Fatal("no badge for the plain file")
	}
	for _, id := range []string{"with", "bad", "badel"} {
		if got := Statusline(ctx, root, StatuslineInput{SessionID: id}, "", ""); got != want {
			t.Errorf("%s: badge %q, want %q", id, got, want)
		}
	}
	if got := Statusline(ctx, root, StatuslineInput{SessionID: "only"}, "", ""); got != "" {
		t.Errorf("a file with only repoWorktrees shows %q", got)
	}
	if c, _ := ReadContext(root, "badel"); len(c.RepoWorktrees) != 1 || c.RepoWorktrees[0].Path != filepath.FromSlash("/r--z") {
		t.Errorf("lenient parse: %+v", c.RepoWorktrees)
	}
}

// V1: other live sessions recording a worktree of the repo, with and without
// a project; not the caller, not a stale badge, not another repo.
func TestRepoWorktreeHolders(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	set := func(id, content string, age time.Duration) {
		writeCtx(t, root, id, content)
		mt := now.Add(-age)
		if err := os.Chtimes(ContextFile(root, id), mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	rw := func(repo, path string) string {
		return `"repoWorktrees":[{"repo":"` + repo + `","path":"` + path + `","branch":"b"}]`
	}
	set("live", `{"project":"p",`+rw("/r", "/r--a")+`}`, time.Minute)
	set("noproj", `{`+rw("/r", "/r--b")+`}`, time.Minute)
	set("me", `{"project":"m",`+rw("/r", "/r--c")+`}`, time.Minute)
	set("stale", `{"project":"q",`+rw("/r", "/r--d")+`}`, 5*time.Hour)
	set("dirty", `{"project":"d","dirty":true,`+rw("/r", "/r--e")+`}`, 5*time.Hour)
	set("other", `{"project":"o",`+rw("/s", "/s--f")+`}`, time.Minute)
	got, err := RepoWorktreeHolders(root, "/r", ActiveOptions{
		Now: now, ActiveWindow: 4 * time.Hour, DirtyWindow: 48 * time.Hour, ExcludeSessionID: "me",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []RepoWorktreeHolder{
		{SessionID: "dirty", Project: "d", Paths: []string{filepath.FromSlash("/r--e")}},
		{SessionID: "live", Project: "p", Paths: []string{filepath.FromSlash("/r--a")}},
		{SessionID: "noproj", Paths: []string{filepath.FromSlash("/r--b")}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	if got, err := RepoWorktreeHolders(filepath.Join(root, "none"), "/r", ActiveOptions{Now: now}); got != nil || err != nil {
		t.Errorf("no directory: %v %v", got, err)
	}
}

// R5, R6: clearing a record keeps the file's modification time, so a stale
// session doesn't count as live again.
func TestClearRepoWorktreeKeepsMTime(t *testing.T) {
	root := t.TempDir()
	if err := AddRepoWorktree(root, "s1", RepoWorktree{Repo: "/r", Path: "/r--x", Branch: "b"}); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-10 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(ContextFile(root, "s1"), old, old); err != nil {
		t.Fatal(err)
	}
	if err := ClearRepoWorktreeAll(root, "/r--x"); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(ContextFile(root, "s1"))
	if err != nil {
		t.Fatal(err)
	}
	if !fi.ModTime().Equal(old) {
		t.Errorf("mtime %v, want %v", fi.ModTime(), old)
	}
	if c, _ := ReadContext(root, "s1"); len(c.RepoWorktrees) != 0 {
		t.Errorf("entry left: %+v", c.RepoWorktrees)
	}
}

// R5: without the badge lock (another writer holds it past lockWait), the
// clear still runs but doesn't restore the modification time, so it can't
// roll back a newer time an unlocked writer set.
func TestClearRepoWorktreeUnlockedKeepsFreshMTime(t *testing.T) {
	root := t.TempDir()
	if err := AddRepoWorktree(root, "s1", RepoWorktree{Repo: "/r", Path: "/r--x", Branch: "b"}); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-10 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(ContextFile(root, "s1"), old, old); err != nil {
		t.Fatal(err)
	}
	held := acquireBadgeLock(lockFile(root, "s1"))
	if held == nil {
		t.Fatal("could not take the lock")
	}
	defer unlockFile(held)
	saved := lockWait
	lockWait = 20 * time.Millisecond
	t.Cleanup(func() { lockWait = saved })
	if cleared, err := ClearRepoWorktree(root, "s1", "/r--x"); !cleared || err != nil {
		t.Fatalf("cleared=%v err=%v", cleared, err)
	}
	fi, err := os.Stat(ContextFile(root, "s1"))
	if err != nil {
		t.Fatal(err)
	}
	if fi.ModTime().Equal(old) {
		t.Error("the old time was restored without the lock")
	}
}

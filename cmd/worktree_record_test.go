package cmd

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

	"github.com/mnemcik/consigliere/internal/session"
)

// runCgSplit is runCg with stdout and stderr apart.
func runCgSplit(t *testing.T, dir string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	if _, err := runCg(t, dir, "--version"); err != nil { // resets the worktree flags
		t.Fatal(err)
	}
	// That run leaves --version set; clear it so a later test that runs bare
	// cg doesn't print the version instead.
	t.Cleanup(func() {
		if f := rootCmd.Flags().Lookup("version"); f != nil {
			_ = f.Value.Set(f.DefValue)
			f.Changed = false
		}
	})
	var out, errb bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errb)
	rootCmd.SetArgs(args)
	err = rootCmd.Execute()
	return out.String(), errb.String(), err
}

// repoWorktrees returns the external worktrees session s1's state file under
// ws records.
func repoWorktrees(t *testing.T, ws string) []session.RepoWorktree {
	t.Helper()
	c, err := session.ReadContext(ws, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if c == nil {
		return nil
	}
	return c.RepoWorktrees
}

// recordFixture is a workspace whose session s1 holds a claim, and an external
// repository outside any workspace. CG_SESSION_ID and CG_WORKSPACE are unset.
func recordFixture(t *testing.T) (ws, ext string) {
	t.Helper()
	requireGit(t)
	clearSessionEnv(t)
	unsetEnv(t, envWorkspace)
	ext, _ = outsideRepo(t)
	ws = gitWorkspace(t)
	if err := session.WriteContext(ws, "s1", session.Claim{Area: "a", Project: "p"}); err != nil {
		t.Fatal(err)
	}
	return ws, ext
}

// R1, R2: create in an external repo records {repo, path, branch} under the
// session's workspace, from the external repo (CG_WORKSPACE) and with --repo
// from the workspace; reuse replaces the entry; the worktree key and a
// worktree of the workspace repo are never recorded there.
func TestWorktreeCreateRecordsExternal(t *testing.T) {
	t.Run("from the external repo", func(t *testing.T) {
		ws, ext := recordFixture(t)
		t.Setenv("CLAUDE_CODE_SESSION_ID", "s1")
		t.Setenv(envWorkspace, ws)
		out, err := runCg(t, ext, "worktree", "create", "x")
		if err != nil {
			t.Fatalf("create: %v\n%s", err, out)
		}
		path := strings.TrimSpace(lastLine(out))
		want := []session.RepoWorktree{{Repo: ext, Path: recordPath(path), Branch: "session/x"}}
		if got := repoWorktrees(t, ws); !reflect.DeepEqual(got, want) {
			t.Fatalf("recorded %+v, want %+v", got, want)
		}
		if out, err := runCg(t, ext, "worktree", "create", "x"); err != nil {
			t.Fatalf("reuse: %v\n%s", err, out)
		}
		if got := repoWorktrees(t, ws); !reflect.DeepEqual(got, want) {
			t.Errorf("after reuse, recorded %+v, want %+v", got, want)
		}
		if got := recordedWorktree(t, ws, "s1"); got != "" {
			t.Errorf("the worktree key was written: %q", got)
		}
		// A worktree of the workspace repo goes to the worktree key only.
		if out, err := runCg(t, ws, "worktree", "create", "own"); err != nil {
			t.Fatalf("create own: %v\n%s", err, out)
		}
		if got := repoWorktrees(t, ws); !reflect.DeepEqual(got, want) {
			t.Errorf("a workspace worktree changed repoWorktrees: %+v", got)
		}
		if got := recordedWorktree(t, ws, "s1"); !strings.HasSuffix(filepath.ToSlash(got), "--own") {
			t.Errorf("worktree key = %q", got)
		}
	})
	t.Run("with --repo from the workspace", func(t *testing.T) {
		ws, ext := recordFixture(t)
		t.Setenv("CG_SESSION_ID", "s1")
		out, err := runCg(t, ws, "worktree", "create", "--repo", ext, "--branch", "feat/y", "y")
		if err != nil {
			t.Fatalf("create: %v\n%s", err, out)
		}
		got := repoWorktrees(t, ws)
		if len(got) != 1 || got[0].Branch != "feat/y" || got[0].Repo != ext || !samePath(got[0].Path, filepath.Join(filepath.Dir(ext), "repo--y")) {
			t.Errorf("recorded %+v", got)
		}
	})
	t.Run("a workspace worktree whose root samePath can't resolve", func(t *testing.T) {
		ws, _ := recordFixture(t)
		t.Setenv("CG_SESSION_ID", "s1")
		out, err := runCg(t, ws, "worktree", "create", "own")
		if err != nil {
			t.Fatalf("create own: %v\n%s", err, out)
		}
		path := strings.TrimSpace(lastLine(out))
		t.Chdir(ws)
		var errb bytes.Buffer
		// A root spelled so samePath can't resolve it (as a bind mount or a
		// junction can be): the worktree is still the session repo's.
		recordRepoWorktree(context.Background(), &errb, &worktreeTarget{root: filepath.Join(ws, "missing")}, path)
		if got := repoWorktrees(t, ws); len(got) != 0 {
			t.Errorf("a workspace worktree was recorded as external: %+v (%s)", got, errb.String())
		}
	})
	t.Run("another workspace counts as external", func(t *testing.T) {
		ws, _ := recordFixture(t)
		other := gitWorkspace(t)
		t.Setenv("CG_SESSION_ID", "s1")
		t.Setenv(envWorkspace, ws)
		if out, err := runCg(t, other, "worktree", "create", "z"); err != nil {
			t.Fatalf("create: %v\n%s", err, out)
		}
		if got := repoWorktrees(t, ws); len(got) != 1 || got[0].Repo != other {
			t.Errorf("recorded %+v, want one entry for %s", got, other)
		}
	})
}

// R3: without a session ID or a session workspace the worktree is created,
// one note says it isn't recorded, and no state is written.
func TestWorktreeCreateExternalNotRecorded(t *testing.T) {
	t.Run("no session ID", func(t *testing.T) {
		ws, ext := recordFixture(t)
		t.Setenv(envWorkspace, ws)
		stdout, stderr, err := runCgSplit(t, ext, "worktree", "create", "x")
		if err != nil || strings.TrimSpace(stdout) == "" {
			t.Fatalf("create: %v\n%s%s", err, stdout, stderr)
		}
		if strings.Count(stderr, "not recorded") != 1 || !strings.Contains(stderr, "no session ID") {
			t.Errorf("stderr:\n%s", stderr)
		}
	})
	t.Run("no session workspace", func(t *testing.T) {
		_, ext := recordFixture(t)
		t.Setenv("CG_SESSION_ID", "s1")
		stdout, stderr, err := runCgSplit(t, ext, "worktree", "create", "x")
		if err != nil || strings.TrimSpace(stdout) == "" {
			t.Fatalf("create: %v\n%s%s", err, stdout, stderr)
		}
		if strings.Count(stderr, "not recorded") != 1 || !strings.Contains(stderr, "no session workspace") {
			t.Errorf("stderr:\n%s", stderr)
		}
		if _, err := os.Stat(session.ContextDir(ext)); !os.IsNotExist(err) {
			t.Error("state written under the external repo")
		}
	})
	t.Run("a workspace via --repo, no session workspace", func(t *testing.T) {
		recordFixture(t)
		other := gitWorkspace(t)
		t.Setenv("CG_SESSION_ID", "s1")
		stdout, stderr, err := runCgSplit(t, t.TempDir(), "worktree", "create", "--repo", other, "x")
		if err != nil || strings.TrimSpace(stdout) == "" {
			t.Fatalf("create: %v\n%s%s", err, stdout, stderr)
		}
		if strings.Count(stderr, "not recorded") != 1 || !strings.Contains(stderr, "no session workspace") {
			t.Errorf("stderr:\n%s", stderr)
		}
		if _, err := os.Stat(session.ContextDir(other)); !os.IsNotExist(err) {
			t.Error("state written under the target workspace")
		}
	})
	t.Run("workspace worktree: no note", func(t *testing.T) {
		ws, _ := recordFixture(t)
		_, stderr, err := runCgSplit(t, ws, "worktree", "create", "own")
		if err != nil || strings.Contains(stderr, "not recorded") {
			t.Errorf("err %v, stderr:\n%s", err, stderr)
		}
	})
}

// R4: a failed record write is a warning; create exits 0 with the path.
func TestWorktreeCreateExternalRecordFailure(t *testing.T) {
	ws, ext := recordFixture(t)
	t.Setenv("CG_SESSION_ID", "s1")
	t.Setenv(envWorkspace, ws)
	dir := session.ContextDir(ws)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("not a directory"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout, stderr, err := runCgSplit(t, ext, "worktree", "create", "x")
	if err != nil {
		t.Fatalf("create: %v\n%s", err, stderr)
	}
	if !strings.HasSuffix(strings.TrimSpace(stdout), "repo--x") {
		t.Errorf("stdout %q, want the path", stdout)
	}
	if !strings.Contains(stderr, "warning: could not record the worktree for session s1") {
		t.Errorf("stderr:\n%s", stderr)
	}
}

// R5: remove clears the entry from every session's file and drops an array
// left empty; other entries stay.
func TestWorktreeRemoveClearsExternalRecords(t *testing.T) {
	ws, ext := recordFixture(t)
	t.Setenv("CG_SESSION_ID", "s1")
	t.Setenv(envWorkspace, ws)
	for _, slug := range []string{"x", "y"} {
		if out, err := runCg(t, ext, "worktree", "create", slug); err != nil {
			t.Fatalf("create %s: %v\n%s", slug, err, out)
		}
	}
	x := repoWorktrees(t, ws)[0]
	if err := session.AddRepoWorktree(ws, "other", x); err != nil {
		t.Fatal(err)
	}
	if out, err := runCg(t, ws, "worktree", "remove", "--repo", ext, "x"); err != nil {
		t.Fatalf("remove: %v\n%s", err, out)
	}
	if got := repoWorktrees(t, ws); len(got) != 1 || !strings.HasSuffix(filepath.ToSlash(got[0].Path), "repo--y") {
		t.Errorf("s1 after remove: %+v", got)
	}
	data, err := os.ReadFile(session.ContextFile(ws, "other"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	if _, ok := m["repoWorktrees"]; ok {
		t.Errorf("other's empty array kept: %s", data)
	}
}

// The record goes too when only the branch is left, here because a bisect
// started from it: the worktree is gone, so the path is free for another one.
func TestWorktreeRemoveClearsRecordWhenBranchStays(t *testing.T) {
	ws, ext := recordFixture(t)
	t.Setenv("CG_SESSION_ID", "s1")
	t.Setenv(envWorkspace, ws)
	if out, err := runCg(t, ext, "worktree", "create", "x"); err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	x := repoWorktrees(t, ws)[0]
	if err := os.WriteFile(filepath.Join(ext, ".git", "BISECT_START"), []byte(x.Branch+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := runCg(t, ws, "worktree", "remove", "--repo", ext, "x"); err == nil || !strings.Contains(out+err.Error(), "bisect") {
		t.Fatalf("remove: %v\n%s", err, out)
	}
	if _, err := os.Stat(x.Path); !os.IsNotExist(err) {
		t.Errorf("the worktree is still there: %v", err)
	}
	if got := repoWorktrees(t, ws); len(got) != 0 {
		t.Errorf("records after remove: %+v", got)
	}
}

// V1: create warns about another live session of the workspace recording a
// worktree of the same repo (with or without a project); not about a stale
// one, the caller, or another repo.
func TestWorktreeCreateWarnsAboutOtherSessions(t *testing.T) {
	ws, ext := recordFixture(t)
	t.Setenv("CG_SESSION_ID", "s1")
	t.Setenv(envWorkspace, ws)
	add := func(id, project, repo, path string, age time.Duration) {
		if project != "" {
			if err := session.WriteContext(ws, id, session.Claim{Area: "a", Project: project}); err != nil {
				t.Fatal(err)
			}
		}
		if err := session.AddRepoWorktree(ws, id, session.RepoWorktree{Repo: repo, Path: path, Branch: "b"}); err != nil {
			t.Fatal(err)
		}
		mt := time.Now().Add(-age)
		if err := os.Chtimes(session.ContextFile(ws, id), mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	add("live", "p2", ext, "/elsewhere/repo--a", time.Minute)
	add("noproj", "", ext, "/elsewhere/repo--b", time.Minute)
	add("stale", "p3", ext, "/elsewhere/repo--c", 10*time.Hour)
	add("s1", "", ext, "/elsewhere/repo--d", time.Minute)
	add("otherrepo", "p4", "/some/other", "/some/other--e", time.Minute)
	_, stderr, err := runCgSplit(t, ext, "worktree", "create", "x")
	if err != nil {
		t.Fatalf("create: %v\n%s", err, stderr)
	}
	var warns []string
	for _, l := range strings.Split(stderr, "\n") {
		if strings.HasPrefix(l, "warning: live session") {
			warns = append(warns, l)
		}
	}
	if len(warns) != 2 ||
		!strings.Contains(warns[0], "live session live (project p2)") || !strings.Contains(warns[0], filepath.FromSlash("/elsewhere/repo--a")) ||
		!strings.Contains(warns[1], "live session noproj also") {
		t.Errorf("warnings:\n%s", strings.Join(warns, "\n"))
	}
}

// V3: list --session prints the session's records from any directory, and
// nothing without records or a session.
func TestWorktreeListSession(t *testing.T) {
	ws, ext := recordFixture(t)
	t.Setenv(envWorkspace, ws)
	elsewhere := t.TempDir()
	if stdout, stderr, err := runCgSplit(t, elsewhere, "worktree", "list", "--session"); err != nil || stdout != "" {
		t.Errorf("no session: %v %q %q", err, stdout, stderr)
	}
	t.Setenv("CG_SESSION_ID", "s1")
	if stdout, _, err := runCgSplit(t, elsewhere, "worktree", "list", "--session"); err != nil || stdout != "" {
		t.Errorf("no records: %v %q", err, stdout)
	}
	if out, err := runCg(t, ws, "worktree", "create", "--repo", ext, "x"); err != nil {
		t.Fatalf("create: %v\n%s", err, out)
	}
	stdout, _, err := runCgSplit(t, elsewhere, "worktree", "list", "--session")
	if err != nil {
		t.Fatal(err)
	}
	// Columns are matched in order, not split on spaces: a path may hold one.
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	row := func(line string, cols ...string) bool {
		for i, c := range cols {
			if !strings.HasPrefix(line, c) {
				return false
			}
			line = line[len(c):]
			if i < len(cols)-1 {
				if !strings.HasPrefix(line, "  ") {
					return false
				}
				line = strings.TrimLeft(line, " ")
			}
		}
		return line == ""
	}
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "REPO ") ||
		!row(lines[1], ext, "session/x", recordPath(filepath.Join(filepath.Dir(ext), "repo--x"))) {
		t.Errorf("list --session:\n%s", stdout)
	}
	if _, _, err := runCgSplit(t, ws, "worktree", "list", "--session", "--repo", ext); err == nil {
		t.Error("--session with --repo was accepted")
	}
}

// V2, R6: cg active --json adds repo_worktrees only where recorded; the
// default output is unchanged by the key.
func TestActiveRepoWorktrees(t *testing.T) {
	repo, liveAt, _, _ := activeFixture(t)
	before, _, err := runActiveCmd(t, repo)
	if err != nil {
		t.Fatal(err)
	}
	beforeAll, _, err := runActiveCmd(t, repo, "--all")
	if err != nil {
		t.Fatal(err)
	}
	writeBadge(t, repo, "live", `{"area":"a","project":"p","dirty":false,"worktree":"/w/ws--p","repoWorktrees":[{"repo":"/r","path":"/r--x","branch":"session/x"}]}`, liveAt)
	writeBadge(t, repo, "np", `{"dirty":false,"repoWorktrees":[{"repo":"/r","path":"/r--y","branch":""}]}`, liveAt)
	if after, _, _ := runActiveCmd(t, repo); after != before {
		t.Errorf("default output changed:\n%s\nwant\n%s", after, before)
	}
	if after, _, _ := runActiveCmd(t, repo, "--all"); after != beforeAll {
		t.Errorf("--all output changed:\n%s\nwant\n%s", after, beforeAll)
	}
	out, _, err := runActiveCmd(t, repo, "--json")
	if err != nil {
		t.Fatal(err)
	}
	recs, raw := decodeActive(t, out)
	for i, r := range recs {
		v, has := raw[i]["repo_worktrees"]
		switch {
		case r.SessionID == "live":
			want := []any{map[string]any{"repo": filepath.FromSlash("/r"), "path": filepath.FromSlash("/r--x"), "branch": "session/x"}}
			if !reflect.DeepEqual(v, want) {
				t.Errorf("live: repo_worktrees = %v, want %v", v, want)
			}
		case has:
			t.Errorf("%s/%s has repo_worktrees %v", r.SessionID, r.Project, v)
		}
	}
}

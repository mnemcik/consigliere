package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// brokenGit makes git fail in the repository at repo, until mend is called.
func brokenGit(t *testing.T, repo string) (mend func()) {
	t.Helper()
	head := filepath.Join(repo, ".git", "HEAD")
	if err := os.Rename(head, head+".away"); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := os.Rename(head+".away", head); err != nil {
			t.Fatal(err)
		}
	}
}

// A4, A6 and A8: the commands when cg can't look for paused projects, and once it can.
func TestCommandsWhenPausesCantBeLookedUp(t *testing.T) {
	repo, _ := applyWorkspace(t, workspace.StrategyDirectToMain)
	clearSessionEnv(t)
	startedIn(t, repo)
	t.Cleanup(func() { activeSlugs, activeJSON, activeAll = false, false, false })
	cg := func(id string, args ...string) (out, errOut string) {
		t.Helper()
		t.Setenv("CG_SESSION_ID", id)
		activeSlugs, activeJSON, activeAll = false, false, false
		out, errOut, err := runCgSplit(t, repo, args...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, errOut)
		}
		return out, errOut
	}
	claim := func(id, project string) (out, errOut string) {
		t.Helper()
		return cg(id, "session", "set-context", "--area", "ops", "--project", project)
	}
	hasBadge := func(id string) bool {
		_, err := os.Stat(session.ContextFile(repo, id))
		return err == nil
	}
	const warning = "couldn't check every worktree for paused"

	if out, err := runCg(t, repo, "worktree", "create", "work"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	claim("sA", "api")
	writeFile(t, repo+"--work", "projects/api/resume.md", "cursor\n")
	cg("sA", "session", "pause")
	old := time.Now().Add(-300 * time.Hour) // outside every window
	if err := os.Chtimes(session.ContextFile(repo, "sA"), old, old); err != nil {
		t.Fatal(err)
	}

	mend := brokenGit(t, repo)
	for _, args := range [][]string{{"active"}, {"active", "--slugs"}, {"active", "--json"}, {"active", "--all"}, {"active", "--all", "--json"}} {
		out, errOut := cg("sB", args...)
		if strings.Count(errOut, warning) != 1 || strings.Contains(out, warning) {
			t.Errorf("%v: stdout %q, stderr %q", args, out, errOut)
		}
		switch {
		case args[len(args)-1] == "--json":
			var recs []struct{ Project, State string }
			if err := json.Unmarshal([]byte(out), &recs); err != nil || len(recs) != 1 || recs[0].State != "paused" {
				t.Errorf("%v: %v\n%s", args, err, out)
			}
		case args[len(args)-1] == "--slugs":
			if out != "" {
				t.Errorf("a paused project is no live one: %q", out)
			}
		case !strings.HasPrefix(out, "api\t") || !strings.HasSuffix(out, "\tsA\tpaused\n"):
			t.Errorf("%v: %q", args, out)
		}
	}
	if out := runHook(t, repo, map[string]any{"session_id": "sA", "cwd": repo}, "session", "end"); out != "" {
		t.Errorf("session end printed %q", out)
	}
	if !hasBadge("sA") {
		t.Error("session end deleted the pausing session's badge")
	}
	out, errOut := claim("sB", "api")
	if strings.Count(errOut, warning) != 1 || !strings.Contains(errOut, "work on api (git failed") || !strings.Contains(errOut, "run this command again") {
		t.Errorf("set-context: stderr %q", errOut)
	}
	if !strings.Contains(out, "Session badge set") || strings.Contains(out, "is paused") || !hasBadge("sA") || !hasBadge("sB") {
		t.Errorf("set-context: %q", out)
	}
	// What is found is still shown.
	writeFile(t, repo, "projects/own/resume.md", "cursor\n")
	if out, errOut := claim("sC", "own"); !strings.Contains(out, "Project own is paused") || !strings.Contains(errOut, warning) {
		t.Errorf("a pause in the own checkout: %q, %q", out, errOut)
	}
	mend()

	// A5: one lookup serves the whole command.
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", trace)
	out, errOut = claim("sB", "api")
	if errOut != "" || !strings.Contains(out, "released session sA") || !strings.Contains(out, "cg worktree create work") || hasBadge("sA") {
		t.Errorf("run again: %q, %q", out, errOut)
	}
	data, err := os.ReadFile(trace) //nolint:gosec // the test's own file
	if n := strings.Count(string(data), "built-in: git worktree list"); err != nil || n != 1 {
		t.Errorf("listed the worktrees %d times, %v\n%s", n, err, data)
	}
}

// A2: no repository, so no other worktree a pause could be in.
func TestNoPauseWarningOutsideGit(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, ".cg.json", `{"type":"consigliere","version":"1"}`)
	clearSessionEnv(t)
	t.Setenv("CG_SESSION_ID", "s1")
	for _, args := range [][]string{
		{"session", "set-context", "--area", "ops", "--project", "api"}, {"active"},
	} {
		if _, errOut, err := runCgSplit(t, ws, args...); err != nil || strings.Contains(errOut, "couldn't check") {
			t.Errorf("%v: %v, %q", args, err, errOut)
		}
	}
	// Another session: one that has recorded its project gets no lookup.
	if out := runHook(t, ws, map[string]any{"prompt": "go on", "session_id": "s2", "cwd": ws}, "session", "start-gate"); !strings.Contains(out, "SESSION-START") || strings.Contains(out, "couldn't check") {
		t.Errorf("gate:\n%s", out)
	}
	if out := runHook(t, ws, map[string]any{"session_id": "s1", "cwd": ws}, "session", "end"); out != "" {
		t.Errorf("end: %q", out)
	}
}

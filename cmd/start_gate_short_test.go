package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A1, A4, A5 of #558: set-context makes the gate short, release and pause
// bring the whole text back, and a paused project is found through the
// commands the short form names.
func TestStartGateShortAfterSetContext(t *testing.T) {
	requireGit(t)
	clearSessionEnv(t)
	ws := gitWorkspace(t)
	unsetEnv(t, envWorkspace)
	wt := addBranchWorktree(t, ws, "work")
	other := addBranchWorktree(t, ws, "paused")
	writeFile(t, other, "projects/waiting/resume.md", "cursor\n")

	trace := filepath.Join(t.TempDir(), "trace")
	gate := func() string {
		t.Helper()
		return runHook(t, wt, map[string]any{"prompt": "go on", "session_id": "s1", "cwd": wt}, "session", "start-gate")
	}
	run := func(args ...string) string {
		t.Helper()
		out, err := runCg(t, wt, args...)
		if err != nil {
			t.Fatalf("cg %v: %v\n%s", args, err, out)
		}
		return out
	}
	claim := func() {
		t.Helper()
		run("session", "set-context", "--session-id", "s1", "--area", "ops", "--project", "api")
	}

	whole := gate()
	if !strings.Contains(whole, "SESSION-START") || !strings.Contains(whole, "waiting: ") {
		t.Fatalf("not the whole text with the paused project:\n%s", whole)
	}

	claim()
	t.Setenv("GIT_TRACE", trace)
	short := gate()
	t.Setenv("GIT_TRACE", "")
	want := "<user-prompt-submit-hook>\n" +
		"Session: area \"ops\", project \"api\". For other work, or to resume a paused project (cg active lists them), run:\n" +
		"  cg session set-context --session-id s1 --area <area-slug> --project <project-slug>\n" +
		"</user-prompt-submit-hook>"
	if short != want {
		t.Errorf("short form:\n%s\nwant:\n%s", short, want)
	}
	data, err := os.ReadFile(trace) //nolint:gosec // the test's own file
	if err != nil || !strings.Contains(string(data), "rev-parse") || strings.Contains(string(data), "git worktree list") {
		t.Errorf("the short form looked for paused projects, or git wasn't traced (%v):\n%s", err, data)
	}
	if out := run("active"); !strings.Contains(out, "waiting") {
		t.Errorf("cg active doesn't list the paused project:\n%s", out)
	}

	run("session", "pause", "--session-id", "s1")
	if got := gate(); got != whole {
		t.Errorf("after pause:\n%s", got)
	}
	claim()
	if got := gate(); got != want {
		t.Errorf("claimed again:\n%s", got)
	}
	run("session", "release", "--session-id", "s1")
	if got := gate(); got != whole {
		t.Errorf("after release:\n%s", got)
	}

	if out := run("session", "set-context", "--session-id", "s1", "--area", "ops", "--project", "waiting"); !strings.Contains(out, "Project waiting is paused") {
		t.Errorf("set-context doesn't say how to resume:\n%s", out)
	}
}

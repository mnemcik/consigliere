package cmd

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/session"
)

// #343 O2, O3, O4, O7: cg active's text and --slugs output neutralise badge
// values and paused directory names; --json keeps the stored values.
func TestActiveNeutralisesValues(t *testing.T) {
	requireGit(t)
	repo, liveAt, _, pausedAt := activeFixture(t)
	minute := func(tm time.Time) string { return tm.Format("2006-01-02 15:04") }
	const project = "p\x1b[2Jx\ty\nz"
	writeBadge(t, repo, "esc", `{"area":"a\tb","project":"p\u001b[2Jx\ty\nz","dirty":false}`, liveAt)
	// Two projects that differ only in replaced characters stay two lines.
	writeBadge(t, repo, "bel", `{"area":"a","project":"q\u0007","dirty":false}`, liveAt)
	writeBadge(t, repo, "nul", `{"area":"a","project":"q\u0000","dirty":false}`, liveAt)
	if runtime.GOOS != "windows" { // Windows can't create such a directory name
		dir := "r\x1bs"
		writeFile(t, repo, "projects/"+dir+"/resume.md", "cursor\n")
		f := filepath.Join(repo, "projects", dir, "resume.md")
		if err := os.Chtimes(f, pausedAt, pausedAt); err != nil {
			t.Fatal(err)
		}
	}

	out, errOut, err := runActiveCmd(t, repo)
	if err != nil {
		t.Fatalf("cg active: %v\n%s", err, errOut)
	}
	if strings.ContainsAny(out, "\x1b\x00\x07") {
		t.Errorf("text output holds a control character: %q", out)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	for _, l := range lines {
		if n := strings.Count(l, "\t"); n != 5 {
			t.Errorf("line %q has %d tabs, want 5", l, n)
		}
	}
	want := "p?[2Jx?y?z\ta?b\tfalse\t" + minute(liveAt) + "\tesc\tlive"
	if !strings.Contains(out, want+"\n") {
		t.Errorf("text output lacks %q:\n%q", want, out)
	}
	if runtime.GOOS != "windows" && !strings.Contains(out, "r?s\t\tfalse\t"+minute(pausedAt)+"\t\tpaused\n") {
		t.Errorf("paused entry not neutralised:\n%q", out)
	}

	out, errOut, err = runActiveCmd(t, repo, "--slugs")
	if err != nil {
		t.Fatalf("--slugs: %v\n%s", err, errOut)
	}
	if got := strings.Count(out, "q?\n"); got != 2 || !strings.Contains(out, "p?[2Jx?y?z\n") || strings.ContainsAny(out, "\x1b\x00\x07\t") {
		t.Errorf("--slugs = %q", out)
	}

	out, errOut, err = runActiveCmd(t, repo, "--json")
	if err != nil {
		t.Fatalf("--json: %v\n%s", err, errOut)
	}
	recs, _ := decodeActive(t, out)
	found := false
	for _, r := range recs {
		if r.SessionID == "esc" {
			found = r.Project == project && r.Area == "a\tb"
		}
	}
	if !found {
		t.Errorf("--json lost the stored values: %+v", recs)
	}
}

// #343 O6, Q3: set-context's confirmation line and resume notice print the
// values neutralised.
func TestSetContextNeutralisesEcho(t *testing.T) {
	clearSessionEnv(t)
	repo := newGitRepo(t, filepath.Join(t.TempDir(), "ws"), ".", `{"type":"consigliere"}`)
	out, err := runSession(t, repo, "", "set-context", "--session-id", "s1", "--area", "a\x1b[2J", "--project", "p\x07")
	if err != nil {
		t.Fatalf("set-context: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Session badge set: [a?[2J/p?]") || strings.ContainsAny(out, "\x1b\x07") {
		t.Errorf("confirmation = %q", out)
	}

	const paused = "p\u200bq" // path-safe, holds an invisible character
	writeFile(t, repo, "projects/"+paused+"/resume.md", "cursor\n")
	out, err = runSession(t, repo, "", "set-context", "--session-id", "s2", "--area", "a", "--project", paused)
	if err != nil {
		t.Fatalf("set-context: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Project p?q is paused") || strings.Contains(out, "\u200b") ||
		!strings.Contains(out, filepath.Join("projects", "p?q", "resume.md")) {
		t.Errorf("resume notice = %q", out)
	}
	// "?" is a git pathspec wildcard: the printed commands use literal
	// pathspecs, so they can't remove another project's cursor (pxq).
	var cmdLine string
	for _, l := range strings.Split(out, "\n") {
		if strings.Contains(l, " rm -f -- ") {
			cmdLine = l
		}
	}
	if !strings.HasPrefix(cmdLine, "      git --literal-pathspecs -C ") ||
		!strings.Contains(cmdLine, " && git --literal-pathspecs -C ") ||
		strings.Count(cmdLine, "git --literal-pathspecs -C ") != 2 {
		t.Errorf("resume notice commands aren't literal: %q", cmdLine)
	}

	// A path that prints unchanged keeps today's command.
	writeFile(t, repo, "projects/plain/resume.md", "cursor\n")
	out, err = runSession(t, repo, "", "set-context", "--session-id", "s3", "--area", "a", "--project", "plain")
	if err != nil {
		t.Fatalf("set-context: %v\n%s", err, out)
	}
	if strings.Contains(out, "--literal-pathspecs") || strings.Count(out, "git -C ") != 2 {
		t.Errorf("plain resume notice changed: %q", out)
	}
}

// #343 O6, Q2: cg worktree create's warning about another session and
// cg worktree list --session neutralise badge values.
func TestWorktreeNeutralisesBadgeValues(t *testing.T) {
	ws, ext := recordFixture(t)
	t.Setenv(envWorkspace, ws)
	t.Setenv("CG_SESSION_ID", "s1")
	if err := session.WriteContext(ws, "other", session.Claim{Area: "a", Project: "p\x1b[2J"}); err != nil {
		t.Fatal(err)
	}
	if err := session.AddRepoWorktree(ws, "other", session.RepoWorktree{Repo: ext, Path: "/elsewhere/r\x1b--a", Branch: "b"}); err != nil {
		t.Fatal(err)
	}
	if err := session.AddRepoWorktree(ws, "s1", session.RepoWorktree{Repo: ext + "\x07", Path: "/elsewhere/s\x1b--b", Branch: "br\x1b"}); err != nil {
		t.Fatal(err)
	}
	_, stderr, err := runCgSplit(t, ext, "worktree", "create", "x")
	if err != nil {
		t.Fatalf("create: %v\n%s", err, stderr)
	}
	if !strings.Contains(stderr, "live session other (project p?[2J)") ||
		!strings.Contains(stderr, filepath.FromSlash("/elsewhere/r?--a")) || strings.Contains(stderr, "\x1b") {
		t.Errorf("warning = %q", stderr)
	}

	stdout, _, err := runCgSplit(t, t.TempDir(), "worktree", "list", "--session")
	if err != nil {
		t.Fatal(err)
	}
	if strings.ContainsAny(stdout, "\x1b\x07") || !strings.Contains(stdout, "br?") ||
		!strings.Contains(stdout, filepath.FromSlash("/elsewhere/s?--b")) {
		t.Errorf("list --session = %q", stdout)
	}
}

// #343 review: a newline in a checkout path (here the workspace root) can't
// break a line of the resume notice; every value is neutralised before it is
// formatted.
func TestResumeNoticeNewlineInPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows can't create a directory name with a newline")
	}
	clearSessionEnv(t)
	name := "ws\nx"
	repo := newGitRepo(t, filepath.Join(t.TempDir(), name), ".", `{"type":"consigliere"}`)
	writeFile(t, repo, "projects/p/resume.md", "cursor\n")
	out, err := runSession(t, repo, "", "set-context", "--session-id", "s1", "--area", "a", "--project", "p")
	if err != nil {
		t.Fatalf("set-context: %v\n%s", err, out)
	}
	var pickup, cmdLine string
	for _, l := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(l, "  - read its pickup context: "):
			pickup = l
		case strings.Contains(l, " rm -f -- "):
			cmdLine = l
		}
	}
	want := filepath.Join("ws?x", "projects", "p", "resume.md") + "'"
	if !strings.HasSuffix(pickup, want) || !strings.HasSuffix(cmdLine, want) ||
		!strings.HasPrefix(cmdLine, "      git --literal-pathspecs -C ") {
		t.Errorf("resume notice split by a newline:\n%s", out)
	}
}

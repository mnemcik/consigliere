package cmd

import (
	"bytes"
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

// #343 O6, Q3: set-context's refusal and resume notice print values
// neutralised. Since #343 N3 refuses non-names, a value holding a control
// character reaches only the error, and the resume notice is fed a paused
// directory name directly.
func TestSetContextNeutralisesEcho(t *testing.T) {
	clearSessionEnv(t)
	repo := newGitRepo(t, filepath.Join(t.TempDir(), "ws"), ".", `{"type":"consigliere"}`)
	out, err := runSession(t, repo, "", "set-context", "--session-id", "s1", "--area", "a\x1b[2J", "--project", "p\x07")
	if err == nil || !strings.Contains(err.Error(), `"a?[2J"`) || strings.ContainsAny(err.Error()+out, "\x1b\x07") {
		t.Errorf("refusal = %v, output %q", err, out)
	}

	const paused = "p\u200bq" // path-safe, holds an invisible character
	writeFile(t, repo, "projects/"+paused+"/resume.md", "cursor\n")
	resumes, err := session.FindResume(repo, paused)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	printResumeNotice(&buf, paused, resumes, "session/")
	out = buf.String()
	if !strings.Contains(out, "Project p?q is paused") || strings.Contains(out, "\u200b") ||
		!strings.Contains(out, filepath.Join("projects", "p?q", "resume.md")) {
		t.Errorf("resume notice = %q", out)
	}
	// "?" is a git pathspec wildcard, and a literal "?" could name another
	// real file: no command is printed for a path neutralising changed.
	if strings.Contains(out, " rm -f -- ") ||
		!strings.Contains(out, "      '"+filepath.Join(repo, "projects", "p?q", "resume.md")+"': its path holds characters cg doesn't print (shown as ?), so no command is given;\n"+
			"      delete that file and commit the deletion by hand\n") {
		t.Errorf("resume notice for a changed path: %q", out)
	}

	// A path that prints unchanged keeps today's command.
	writeFile(t, repo, "projects/plain/resume.md", "cursor\n")
	out, err = runSession(t, repo, "", "set-context", "--session-id", "s3", "--area", "a", "--project", "plain")
	if err != nil {
		t.Fatalf("set-context: %v\n%s", err, out)
	}
	if strings.Contains(out, "by hand") || strings.Count(out, "git -C ") != 2 {
		t.Errorf("plain resume notice changed: %q", out)
	}
}

// #343 O6, Q2: cg worktree create's warning about another session and
// cg worktree list --session neutralise badge values.
func TestWorktreeNeutralisesBadgeValues(t *testing.T) {
	ws, ext := recordFixture(t)
	t.Setenv(envWorkspace, ws)
	t.Setenv("CG_SESSION_ID", "s1")
	// Written directly: set-context and WriteContext refuse such a value (#343 N1).
	writeBadge(t, ws, "other", `{"area":"a","project":"p\u001b[2J","dirty":false}`, time.Now())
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
	var pickup, byHand string
	for _, l := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(l, "  - read its pickup context: "):
			pickup = l
		case strings.Contains(l, "no command is given"):
			byHand = l
		}
	}
	want := filepath.Join("ws?x", "projects", "p", "resume.md") + "'"
	if !strings.HasSuffix(pickup, want) || !strings.Contains(byHand, want+": its path") ||
		strings.Contains(out, " rm -f -- ") {
		t.Errorf("resume notice split by a newline:\n%s", out)
	}
}

// #343 review: a newline (or another control character) in a checkout
// directory doesn't split the "move into", "another pause cursor" and
// "re-enter" lines; the values are neutralised before formatting.
func TestResumeNoticeNewlineInCheckoutDir(t *testing.T) {
	var out bytes.Buffer
	printResumeNotice(&out, "p", []session.Resume{
		{Project: "p", File: "/a\nb/projects/p/resume.md", Checkout: session.Checkout{Dir: "/a\nb", Branch: "session/p\x1bfix"}},
		{Project: "p", File: "/c\nd/projects/p/resume.md", Checkout: session.Checkout{Dir: "/c\nd", Branch: "session/q"}},
	}, "session/")
	got := out.String()
	for _, want := range []string{
		"  - re-enter its worktree: cg worktree create p?fix\n",
		"  - move into '/a?b' and do all further work there",
		"  - another pause cursor for it is in '/c?d'\n",
		"  - read its pickup context: '/a?b/projects/p/resume.md'\n",
		"  - read its pickup context: '/c?d/projects/p/resume.md'\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("notice lacks %q:\n%s", want, got)
		}
	}
	if strings.ContainsAny(got, "\x1b") || strings.Contains(got, " rm -f -- ") {
		t.Errorf("notice holds a raw value or a command for a changed path:\n%s", got)
	}
	for _, l := range strings.Split(strings.TrimSuffix(got, "\n"), "\n") {
		if !strings.HasPrefix(l, "  ") && !strings.HasPrefix(l, "Project ") {
			t.Errorf("line split off: %q", l)
		}
	}
}

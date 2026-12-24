package cmd

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/session"
)

func TestPrintResumeNotice(t *testing.T) {
	var none bytes.Buffer
	printResumeNotice(&none, "p", nil, "session/")
	if none.Len() != 0 {
		t.Errorf("not paused: printed %q", none.String())
	}

	// The session slug (p-fix) differs from the project slug (p): the command
	// to re-enter the worktree must use the session slug.
	var out bytes.Buffer
	printResumeNotice(&out, "p", []session.Resume{{
		Project: "p", Folder: "p",
		File:     "/ws--p-fix/projects/p/resume.md",
		Checkout: session.Checkout{Dir: "/ws--p-fix", Branch: "session/p-fix"},
	}}, "session/")
	got := out.String()
	for _, want := range []string{
		"cg worktree create p-fix",
		"/ws--p-fix/projects/p/resume.md",
		`git --literal-pathspecs -C '/ws--p-fix' rm -f -- '/ws--p-fix/projects/p/resume.md'`,
		`drop pause cursor' -- '/ws--p-fix/projects/p/resume.md'`,
		`move into '/ws--p-fix'`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("notice lacks %q:\n%s", want, got)
		}
	}

	// In the caller's own checkout there is nothing to re-enter; a branch
	// outside the session prefix gets the directory, not a create command.
	out.Reset()
	printResumeNotice(&out, "p", []session.Resume{
		{Project: "p", Folder: "p", File: "/ws/projects/p/resume.md", Checkout: session.Checkout{Dir: "/ws", Branch: "main", Own: true}},
		{Project: "p", Folder: "p", File: "/other/projects/p/resume.md", Checkout: session.Checkout{Dir: "/other", Branch: "feature"}},
	}, "session/")
	got = out.String()
	if strings.Contains(got, "cg worktree create") {
		t.Errorf("no session worktree: must not print a create command:\n%s", got)
	}
	if !strings.Contains(got, `move into '/other'`) {
		t.Errorf("notice lacks the other checkout:\n%s", got)
	}
	// Every cursor gets its own deletion, in its own checkout.
	for _, want := range []string{`git --literal-pathspecs -C '/ws' rm -f -- '/ws/projects/p/resume.md'`, `git --literal-pathspecs -C '/other' rm -f -- '/other/projects/p/resume.md'`} {
		if !strings.Contains(got, want) {
			t.Errorf("notice lacks %q:\n%s", want, got)
		}
	}
	// A path with a space stays one argument.
	out.Reset()
	printResumeNotice(&out, "p", []session.Resume{{Project: "p", Folder: "p", File: "/my ws/projects/p/resume.md",
		Checkout: session.Checkout{Dir: "/my ws", Own: true}}}, "session/")
	if !strings.Contains(out.String(), `rm -f -- '/my ws/projects/p/resume.md'`) {
		t.Errorf("path with a space must be quoted:\n%s", out.String())
	}
}

// A branch name is the repository's to choose, so the slug derived from it is
// printed as a command only when cg worktree create would accept it: nothing
// in a printed re-enter line can be read by a shell as more than one plain word.
func TestResumeNoticeReEnterOnlyForValidSlug(t *testing.T) {
	for _, branch := range []string{
		"session/x;touch${IFS}pwned",
		"session/x$(id)",
		"session/x`id`",
		"session/x|id",
		"session/x&&id",
		"session/x'y",
		`session/x"y`,
		"session/x>y",
		"session/x y",
		"session/-rf",
		"session/X",
		"session/a/b",
		"session/",
	} {
		var out bytes.Buffer
		printResumeNotice(&out, "p", []session.Resume{{Project: "p", Folder: "p", File: "/ws--x/projects/p/resume.md",
			Checkout: session.Checkout{Dir: "/ws--x", Branch: branch}}}, "session/")
		got := out.String()
		if strings.Contains(got, "cg worktree create") {
			t.Errorf("branch %q: printed a re-enter command:\n%s", branch, got)
		}
		if !strings.Contains(got, "no re-enter command is given") || !strings.Contains(got, "move into '/ws--x'") {
			t.Errorf("branch %q: notice lacks the no-command line or the directory:\n%s", branch, got)
		}
	}
	for _, slug := range []string{"p-fix", "a.b_c", "0x"} {
		var out bytes.Buffer
		printResumeNotice(&out, "p", []session.Resume{{Project: "p", Folder: "p", File: "/ws--x/projects/p/resume.md",
			Checkout: session.Checkout{Dir: "/ws--x", Branch: "session/" + slug}}}, "session/")
		if want := "  - re-enter its worktree: cg worktree create " + slug + "\n"; !strings.Contains(out.String(), want) {
			t.Errorf("valid slug %q: notice lacks %q:\n%s", slug, want, out.String())
		}
	}
}

// The quoted path must reach the program unchanged through a real POSIX
// shell: no expansion of $, backticks or quotes, no word splitting.
func TestShellQuoteRoundTrip(t *testing.T) {
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh on PATH")
	}
	t.Setenv("HOME", "/expanded")
	for _, p := range []string{
		"/plain/path",
		"/my ws/x",
		"/$HOME/x",
		"/`echo pwned`/x",
		`/it's "quoted"/x`,
		`C:\Users\me\ws`,
		"/100%/x",
		"",
		"/two\nlines",
	} {
		out, err := exec.CommandContext(t.Context(), sh, "-c", "printf '%s' "+shellQuote(p)).Output() //nolint:gosec // test drives sh with fixed inputs
		if err != nil || string(out) != p {
			t.Errorf("sh got %q (%v) for %q via %s", out, err, p, shellQuote(p))
		}
	}
}

package cmd

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/session"
)

// cobra prints a command's error through the output filter Execute
// installs: an escape in a value shows as "?", and cobra's own layout (the
// suggestion's tab, the help line) is kept.
func TestErrorsPrintedThroughOutputWriter(t *testing.T) {
	clearSessionEnv(t)
	unsetEnv(t, envWorkspace)
	ws := gitWorkspace(t)
	if _, err := runCg(t, ws, "--version"); err != nil { // resets the worktree flags
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if f := rootCmd.Flags().Lookup("version"); f != nil {
			_ = f.Value.Set(f.DefValue)
			f.Changed = false
		}
		rootCmd.SetErr(nil)
	})
	var b bytes.Buffer
	rootCmd.SetErr(session.NewOutputWriter(&b))
	name := "r\x1b[2Jp"
	rootCmd.SetArgs([]string{"worktree", "list", "--repo", filepath.Join(t.TempDir(), name)})
	if err := rootCmd.Execute(); err == nil {
		t.Fatal("list --repo outside a repository succeeded")
	}
	if out := b.String(); !strings.Contains(out, "Error: --repo ") || !strings.Contains(out, "r?[2Jp") || strings.Contains(out, "\x1b") {
		t.Errorf("error printed as %q", out)
	}

	b.Reset()
	rootCmd.SetArgs([]string{"worktre"})
	if err := rootCmd.Execute(); err == nil {
		t.Fatal("an unknown command succeeded")
	}
	if out := b.String(); !strings.Contains(out, "\tworktree") || !strings.Contains(out, "Run 'cg --help' for usage.") {
		t.Errorf("cobra's error output changed: %q", out)
	}
}

// The status line prints its own colours past the output filter that
// Execute installs.
func TestStatuslineBypassesOutputWriter(t *testing.T) {
	clearSessionEnv(t)
	repo := newGitRepo(t, filepath.Join(t.TempDir(), "ws"), ".", `{"type":"consigliere"}`)
	if out, err := runSession(t, repo, "", "set-context", "--session-id", "s1", "--area", "a", "--project", "p"); err != nil {
		t.Fatalf("set-context: %v\n%s", err, out)
	}
	var b bytes.Buffer
	rootCmd.SetOut(session.NewOutputWriter(&b))
	t.Cleanup(func() { rootCmd.SetOut(nil) })
	rootCmd.SetIn(strings.NewReader(`{"session_id":"s1","cwd":"` + filepath.ToSlash(repo) + `"}`))
	rootCmd.SetArgs([]string{"session", "statusline"})
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("statusline: %v", err)
	}
	if !strings.Contains(b.String(), "\x1b[1;") || !strings.Contains(b.String(), "[a/p]") {
		t.Errorf("status line = %q, want the coloured badge", b.String())
	}
}

// Hook output neutralises each line and treats a CRLF as one line break.
func TestEmitHookOutputCRLF(t *testing.T) {
	var b bytes.Buffer
	emitHookOutput(&b, "", "one\r\ntwo\x1b\r\nend\r")
	var got struct {
		HookSpecificOutput struct {
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(b.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if want := "one\ntwo?\nend?"; got.HookSpecificOutput.AdditionalContext != want {
		t.Errorf("got %q, want %q", got.HookSpecificOutput.AdditionalContext, want)
	}
}

// An extension name that starts with "-" gets no command: it would read as
// an option.
func TestUpdateAdviceOptionLikeName(t *testing.T) {
	if got := updateAdvice("-rf"); strings.Contains(got, "`cg extension update") {
		t.Errorf("updateAdvice gave a command: %q", got)
	}
	if got := updateAdvice("ext"); got != "run `cg extension update ext`" {
		t.Errorf("updateAdvice(ext) = %q", got)
	}
}

// A pending file whose extension name or path starts with "-" gets no
// suggested command; an ordinary one gets it quoted.
func TestPrintFileOutcomesOptionLike(t *testing.T) {
	for _, tc := range []struct {
		name, dest string
		command    bool
	}{
		{"ext", "docs/a.md", true},
		{"-x", "docs/a.md", false},
		{"ext", "-x/a.md", false},
	} {
		var b bytes.Buffer
		printFileOutcomes(&b, tc.name, &reapplyResult{Pending: []extension.PendingFile{{Dest: tc.dest}}})
		if got := strings.Contains(b.String(), "`cg extension diff"); got != tc.command {
			t.Errorf("%s %s: command given = %v:\n%s", tc.name, tc.dest, got, b.String())
		}
	}
}

// An install argument that isn't a qualified name is neutralised in the
// error's example too, so a line break in it can't start a line.
func TestInstallBadNameNeutralised(t *testing.T) {
	requireGit(t)
	ws := newWorkspace(t)
	_, err := runCg(t, ws, "extension", "install", "bad\nFAKE")
	if err == nil {
		t.Fatal("install succeeded")
	}
	if strings.Contains(err.Error(), "\nFAKE") {
		t.Errorf("error carries the raw line break: %q", err)
	}
}

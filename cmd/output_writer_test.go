package cmd

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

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

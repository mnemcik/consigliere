package cmd

import (
	"bytes"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/session"
)

// printError prints a command's error as cobra does, each line neutralised
// with the line breaks kept.
func TestPrintErrorNeutralises(t *testing.T) {
	var b bytes.Buffer
	rootCmd.SetErr(&b)
	t.Cleanup(func() { rootCmd.SetErr(nil) })
	printError(errors.New("open /w/x\x1b[2J: no such file\nsecond \u202eline"))
	if want := "Error: open /w/x?[2J: no such file\nsecond ?line\n"; b.String() != want {
		t.Errorf("printed %q, want %q", b.String(), want)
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

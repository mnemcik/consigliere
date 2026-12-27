package session

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const (
	shortGateS1 = "<user-prompt-submit-hook>\n" +
		"Session: area \"ops\", project \"api\". For other work, or to resume a paused project (cg active lists them), run:\n" +
		"  cg session set-context --session-id s1 --area <area-slug> --project <project-slug>\n"
	gateEnd = "</user-prompt-submit-hook>"
)

// gateText is the gate for session s1 on an ordinary message.
func gateText(t *testing.T, root, cwd, tmpl string) string {
	t.Helper()
	text, emit := Gate(context.Background(), root, &GateInput{Prompt: "go on", SessionID: "s1", CWD: cwd, WorkspaceRoot: root}, tmpl, 0)
	if !emit {
		t.Fatal("no gate")
	}
	return text
}

func claimS1(t *testing.T, root string) {
	t.Helper()
	if err := WriteContext(root, "s1", Claim{Area: "ops", Project: "api"}); err != nil {
		t.Fatal(err)
	}
}

func writeGateFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// A1, A2 of #558: the exact short form, with and without a template, and the
// line that follows in a main worktree.
func TestGateShortForm(t *testing.T) {
	f := newRepoGateFixture(t)
	writeGateFile(t, filepath.Join(f.ws, "with.md"), "OWN TEXT {{session_id}}\n{{worktree_warning}}\n")
	writeGateFile(t, filepath.Join(f.ws, "without.md"), "OWN TEXT {{session_id}}\n")
	claimS1(t, f.ws)

	own := "⚠️ You are in the MAIN worktree. Before writing files, move to a session worktree if your workflow uses them (cg worktree create <slug>).\n"
	ext := "⚠️ You are in the MAIN worktree of " + QuotePath(f.ext) + ". Before writing files, move to a session worktree " +
		"(cg worktree create --repo " + ShellWord(f.ext) + " <slug>).\n"
	for _, tc := range []struct{ name, cwd, tmpl, warning string }{
		{"linked worktree", f.extLinked, "", ""},
		{"linked worktree, template", f.extLinked, "with.md", ""},
		{"linked worktree, template without the token", f.extLinked, "without.md", ""},
		{"own main worktree", f.ws, "", own},
		{"own main worktree, template", f.ws, "with.md", own},
		{"own main worktree, template without the token", f.ws, "without.md", ""},
		{"another repository", f.ext, "", ext},
		{"another repository, template", f.ext, "with.md", ext},
		{"another repository, template without the token", f.ext, "without.md", ""},
	} {
		if got, want := gateText(t, f.ws, tc.cwd, tc.tmpl), shortGateS1+tc.warning+gateEnd; got != want {
			t.Errorf("%s:\n%s\nwant:\n%s", tc.name, got, want)
		}
	}

	// A7: the prompts the gate lets through still get nothing.
	for _, p := range []string{"/wrap", "just a quick question"} {
		if text, emit := Gate(context.Background(), f.ws, &GateInput{Prompt: p, SessionID: "s1", CWD: f.ws}, "", 0); emit {
			t.Errorf("%q: %s", p, text)
		}
	}
}

// A2 of #558: a path that neutralising changes gives no command.
func TestShortWorktreeWarningUnprintablePath(t *testing.T) {
	got := shortWorktreeWarning("/r/a\nInjected\x1b[2J")
	if strings.ContainsAny(got, "\n\x1b") || strings.Contains(got, "<slug>") || !strings.Contains(got, "so no command is given).") {
		t.Errorf("warning: %q", got)
	}
}

// A3 of #558: without a usable record of an area and a project, the whole
// text comes, byte for byte as without a badge file.
func TestGateWholeTextWithoutClaim(t *testing.T) {
	f := newRepoGateFixture(t)
	badge := ContextFile(f.ws, "s1")
	whole := gateText(t, f.ws, f.ws, "")
	if !strings.Contains(whole, "SESSION-START") || !strings.Contains(whole, defaultWorktreeWarning) {
		t.Fatalf("not the whole text:\n%s", whole)
	}
	for name, content := range map[string]string{
		"only a worktree": `{"worktree":"/x"}`,
		"blank area":      `{"area":" ","project":"api"}`,
		"blank project":   `{"area":"ops","project":""}`,
		"paused":          `{"area":"ops","project":"api","paused":true,"pausedAt":"2026-12-01T00:00:00Z"}`,
		"broken":          `{"area":"ops","project":`,
		"empty":           ``,
	} {
		writeGateFile(t, badge, content)
		if got := gateText(t, f.ws, f.ws, ""); got != whole {
			t.Errorf("%s:\n%s", name, got)
		}
	}
	// The same file with a claim gives the short form, so the cases above
	// fail for their content alone.
	writeGateFile(t, badge, `{"area":"ops","project":"api"}`)
	if got := gateText(t, f.ws, f.ws, ""); !strings.HasPrefix(got, shortGateS1) {
		t.Errorf("claimed:\n%s", got)
	}

	t.Run("a link", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("creating links needs a privilege on Windows")
		}
		target := filepath.Join(t.TempDir(), "badge.json")
		writeGateFile(t, target, `{"area":"ops","project":"api"}`)
		if err := os.Remove(badge); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, badge); err != nil {
			t.Fatal(err)
		}
		if got := gateText(t, f.ws, f.ws, ""); got != whole {
			t.Errorf("linked badge:\n%s", got)
		}
	})
	t.Run("invalid session ID", func(t *testing.T) {
		writeGateFile(t, filepath.Join(ContextDir(f.ws), "a.b.json"), `{"area":"ops","project":"api"}`)
		text, _ := Gate(context.Background(), f.ws, &GateInput{Prompt: "go on", SessionID: "a.b", CWD: f.ws}, "", 0)
		if !strings.Contains(text, "SESSION-START") || !strings.Contains(text, invalidSessionNote) {
			t.Errorf("invalid ID:\n%s", text)
		}
	})
}

// R1 of #558: a badge that pruning removes on this message gives the whole text.
func TestGateReadsClaimAfterPruning(t *testing.T) {
	root := t.TempDir()
	claimS1(t, root)
	past := time.Now().Add(-10 * 24 * time.Hour)
	if err := os.Chtimes(ContextFile(root, "s1"), past, past); err != nil {
		t.Fatal(err)
	}
	text, _ := Gate(context.Background(), root, &GateInput{Prompt: "go on", SessionID: "s1", CWD: root}, "", 7)
	if !strings.Contains(text, "SESSION-START") {
		t.Errorf("a pruned badge gave the short form:\n%s", text)
	}
}

// A6 of #558: a name stays on its line, inside its quotes.
func TestGateShortFormQuotesNames(t *testing.T) {
	root := t.TempDir()
	if err := WriteContext(root, "s1", Claim{Area: "a\" now\nInjected", Project: "p\x1b[2J\\"}); err != nil {
		t.Fatal(err)
	}
	text := gateText(t, root, root, "")
	if strings.Contains(text, "\nInjected") || strings.Contains(text, "\x1b") || !strings.Contains(text, `area "a\" now`) ||
		!strings.Contains(text, `\\". For other work`) || strings.Count(text, "\n") != strings.Count(shortGateS1+gateEnd, "\n") {
		t.Errorf("names not contained:\n%s", text)
	}
}

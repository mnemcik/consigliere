package session

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A session ID that ValidSessionID refuses never goes into the template:
// cg shows it neutralised on a line of its own after it, and gives neither
// the set-context command nor a badge file for it.
func TestGateInvalidSessionID(t *testing.T) {
	root := t.TempDir()
	id := "s1\nInjected line\x1b[2J"
	text, emit := Gate(context.Background(), root, &GateInput{Prompt: "do work", SessionID: id, CWD: root}, "", 0)
	if !emit {
		t.Fatal("no gate")
	}
	if strings.Contains(text, "\nInjected line") || strings.Contains(text, "\x1b") {
		t.Errorf("session ID not neutralised:\n%s", text)
	}
	for _, want := range []string{"Session ID: " + invalidSessionToken, invalidSessionNote + `"s1?Injected line?[2J"`, invalidSessionBadge, invalidSessionCommandLine} {
		if !strings.Contains(text, want) {
			t.Errorf("gate missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "set-context --session-id") {
		t.Errorf("gate gives a set-context command for an invalid ID:\n%s", text)
	}
}

// A workspace's own template never gets an invalid ID, in whatever layout
// it carries {{session_id}}: commands and lines alike name the inert word.
func TestGateInvalidSessionIDInTemplate(t *testing.T) {
	for _, tmpl := range []string{
		"run cg session set-context --session-id {{session_id}} now",
		"Session ID: {{session_id}}\ncg session set-context --session-id {{session_id}} --area <a> --project <p>",
		"cmd: cg session set-context --area a --session-id Session ID: {{session_id}} --project p",
		"Session ID: {{sess\x00ion_id}} and {{session_id}}",
	} {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "gate.md"), []byte(tmpl), 0o644); err != nil {
			t.Fatal(err)
		}
		text, _ := Gate(context.Background(), root, &GateInput{Prompt: "do work", SessionID: "a;$(x)\nb", CWD: root}, "gate.md", 0)
		body, _, found := strings.Cut(text, invalidSessionNote)
		if !found {
			t.Fatalf("template %q: cg's ID line missing:\n%s", tmpl, text)
		}
		if strings.Contains(body, "a;$(x)") || !strings.Contains(body, invalidSessionToken) {
			t.Errorf("template %q: ID in the template:\n%s", tmpl, text)
		}
		if !strings.Contains(text, invalidSessionNote+`"a;$(x)?b"`) {
			t.Errorf("template %q: cg's ID line missing:\n%s", tmpl, text)
		}
	}
}

// An invalid ID that looks like a placeholder is shown as it is, not
// expanded into cg's own text.
func TestGateInvalidSessionIDPlaceholderShownAsIs(t *testing.T) {
	root := t.TempDir()
	text, _ := Gate(context.Background(), root, &GateInput{Prompt: "do work", SessionID: "{{badge_file}}{{session_id}}\x1b", CWD: root}, "", 0)
	if !strings.Contains(text, invalidSessionNote+`"{{badge_file}}{{session_id}}?"`) {
		t.Errorf("placeholder in the ID was expanded:\n%s", text)
	}
}

// The inert word is itself an ID cg refuses, so a command that names it
// fails instead of writing a badge.
func TestInvalidSessionTokenIsRefused(t *testing.T) {
	if ValidSessionID(invalidSessionToken) {
		t.Errorf("%q is a valid session ID", invalidSessionToken)
	}
}

// A long invalid ID is cut on cg's line.
func TestGateLongInvalidSessionIDCut(t *testing.T) {
	root := t.TempDir()
	text, _ := Gate(context.Background(), root, &GateInput{Prompt: "do work", SessionID: strings.Repeat("x", 100) + ";", CWD: root}, "", 0)
	if !strings.Contains(text, invalidSessionNote+`"`+strings.Repeat("x", 64)+`"…`) || strings.Contains(text, strings.Repeat("x", 65)) {
		t.Errorf("long ID not cut:\n%s", text)
	}
}

// A payload with no session ID says so on cg's line.
func TestGateEmptySessionID(t *testing.T) {
	root := t.TempDir()
	text, _ := Gate(context.Background(), root, &GateInput{Prompt: "do work", CWD: root}, "", 0)
	if !strings.Contains(text, invalidSessionNote+"(empty)") {
		t.Errorf("empty ID not named:\n%s", text)
	}
}

// A valid ID is printed as it is, with the command and the badge file.
func TestGateValidSessionIDUnchanged(t *testing.T) {
	root := t.TempDir()
	text, _ := Gate(context.Background(), root, &GateInput{Prompt: "do work", SessionID: "abc-123_X", CWD: root}, "", 0)
	for _, want := range []string{"Session ID: abc-123_X", "cg session set-context --session-id abc-123_X --area", ContextFile(root, "abc-123_X")} {
		if !strings.Contains(text, want) {
			t.Errorf("gate missing %q:\n%s", want, text)
		}
	}
}

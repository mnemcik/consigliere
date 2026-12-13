package session

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A session ID that ValidSessionID refuses is printed neutralised, and the
// gate gives neither the set-context command nor a badge file for it.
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
	for _, want := range []string{"Session ID: s1?Injected line?[2J", invalidSessionBadge, invalidSessionCommandLine} {
		if !strings.Contains(text, want) {
			t.Errorf("gate missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "set-context --session-id") {
		t.Errorf("gate gives a set-context command for an invalid ID:\n%s", text)
	}
}

// A workspace's own template that carries its own set-context command, in
// any layout, never gets an invalid ID in it: the command names an inert
// placeholder, and the ID shows only on the Session ID line.
func TestGateInvalidSessionIDInTemplate(t *testing.T) {
	for _, tmpl := range []string{
		"run cg session set-context --session-id {{session_id}} now",
		"Session ID: {{session_id}}\ncg session set-context --session-id {{session_id}} --area <a> --project <p>",
	} {
		root := t.TempDir()
		if err := os.WriteFile(filepath.Join(root, "gate.md"), []byte(tmpl), 0o644); err != nil {
			t.Fatal(err)
		}
		text, _ := Gate(context.Background(), root, &GateInput{Prompt: "do work", SessionID: "a;$(x)\nb", CWD: root}, "gate.md", 0)
		if !strings.Contains(text, "--session-id "+invalidSessionToken) || strings.Contains(text, "--session-id a") {
			t.Errorf("template %q: command carries the ID:\n%s", tmpl, text)
		}
		if strings.Contains(tmpl, "Session ID:") && !strings.Contains(text, "Session ID: a;$(x)?b (not one cg accepts)") {
			t.Errorf("template %q: ID line missing:\n%s", tmpl, text)
		}
	}
}

// An invalid ID that looks like a placeholder is shown as it is, not
// expanded into cg's own text.
func TestGateInvalidSessionIDPlaceholderShownAsIs(t *testing.T) {
	root := t.TempDir()
	text, _ := Gate(context.Background(), root, &GateInput{Prompt: "do work", SessionID: "{{badge_file}}{{session_id}}\x1b", CWD: root}, "", 0)
	if !strings.Contains(text, "Session ID: {{badge_file}}{{session_id}}? (not one cg accepts)") {
		t.Errorf("placeholder in the ID was expanded:\n%s", text)
	}
}

// A template that carries the marker's text can't pull the invalid ID into
// its own command.
func TestGateTemplateCannotCarryMarker(t *testing.T) {
	root := t.TempDir()
	tmpl := "Session ID: {{session_id}}\nrun cg session set-context --session-id " + invalidSessionMark + " now"
	if err := os.WriteFile(filepath.Join(root, "gate.md"), []byte(tmpl), 0o644); err != nil {
		t.Fatal(err)
	}
	text, _ := Gate(context.Background(), root, &GateInput{Prompt: "do work", SessionID: "a;b", CWD: root}, "gate.md", 0)
	if strings.Contains(text, "--session-id a;b") || strings.Contains(text, "\x00") {
		t.Errorf("template's marker carried the ID:\n%s", text)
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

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

// A workspace's own template with its own set-context command gets the
// neutralised ID: the line can't be split.
func TestGateInvalidSessionIDInTemplate(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "gate.md"), []byte("run cg session set-context --session-id {{session_id}} now"), 0o644); err != nil {
		t.Fatal(err)
	}
	text, _ := Gate(context.Background(), root, &GateInput{Prompt: "do work", SessionID: "a\nb", CWD: root}, "gate.md", 0)
	if !strings.Contains(text, "--session-id a?b now") {
		t.Errorf("template ID not neutralised:\n%s", text)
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

package cmd

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/workspace"
)

// The tests of R5 and A5 (specs/gh-586-link-targets): a folder with all three markers,
// one of them a link to a share, and no .cg.json. It may be a workspace of its own.

// markedFolder gives dir the three markers of a workspace. linked, one of them or
// "areas", is a link to a share, "" for none.
func markedFolder(t *testing.T, dir, linked string) {
	t.Helper()
	for _, m := range []string{"CLAUDE.md", "areas/INDEX.md", "projects/TODO.md"} {
		if m != linked && !strings.HasPrefix(m, linked+"/") {
			writeFile(t, dir, m, "x")
		}
	}
	if linked == "" {
		return
	}
	at := filepath.Join(dir, filepath.FromSlash(linked))
	if err := os.MkdirAll(filepath.Dir(at), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(`\\localhost\no-share\`+filepath.Base(at), at); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
}

// The folder's own policy refuses, and nothing is allowed. A workspace around it doesn't
// count. A folder that lacks a marker changes nothing.
func TestPushGateMarkerOnAShare(t *testing.T) {
	ext := externalClone(t, "org/r")
	row := func(policy string) string { return "| org/r | " + policy + " |\n" }
	for name, tc := range map[string]struct {
		around, own   string // policies: "" for no workspace around it, or for none of its own
		linked        string // the marker that is a link
		missing       bool   // projects/TODO.md is
		main, feature string // the decisions
	}{
		"own pr, nothing around it":      {own: "pr", linked: "CLAUDE.md", main: "deny"},
		"own direct, nothing around it":  {own: "direct", linked: "CLAUDE.md"},
		"own pr, allowed around it":      {around: "direct", own: "pr", linked: "CLAUDE.md", main: "deny"},
		"own direct, refused around it":  {around: "pr", own: "direct", linked: "CLAUDE.md"},
		"no policy, refused around it":   {around: "pr", linked: "CLAUDE.md"},
		"no policy, allowed around it":   {around: "direct", linked: "CLAUDE.md"},
		"a linked index":                 {own: "pr", linked: "areas/INDEX.md", main: "deny"},
		"one missing, nothing around it": {own: "pr", linked: "CLAUDE.md", missing: true},
		"one missing, refused around it": {around: "pr", linked: "CLAUDE.md", missing: true, main: "deny", feature: "allow"},
		"none linked, refused around it": {around: "pr"},
		"none linked, own pr":            {own: "pr", main: "deny", feature: "allow"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.around != "" {
				dir = policyWorkspace(t, row(tc.around))
			}
			dir = filepath.Join(dir, "inner")
			if tc.own != "" {
				writeFile(t, dir, "areas/own.md", row(tc.own))
			}
			markedFolder(t, dir, tc.linked)
			if tc.missing {
				if err := os.Remove(filepath.Join(dir, "projects", "TODO.md")); err != nil {
					t.Fatal(err)
				}
			}
			file := filepath.Join(dir, filepath.FromSlash(tc.linked))
			for _, project := range []string{dir, filepath.Join(dir, "projects")} {
				setHookEnv(t, "", project)
				for command, want := range map[string]string{
					"git push origin main": tc.main, directLand: tc.main, "git push origin feature": tc.feature, "ls": "",
				} {
					got, message := hookMessage(t, pushGate(t, "", ext, command))
					if got != want {
						t.Errorf("%q: got %q, want %q", command, got, want)
					}
					if command == "ls" || tc.linked == "" || tc.missing {
						if message != "" {
							t.Errorf("%q: message %q, want none", command, message)
						}
					} else if !strings.Contains(message, file) || !strings.Contains(message, "still refuse") {
						t.Errorf("%q: message %q, want it to name %s", command, message, file)
					}
				}
			}
		})
	}
}

// A project folder that can't be looked at isn't such a folder: the refusals of the
// workspace around it still count (specs/gh-568-unreadable-settings, R2).
func TestPushGateMarkersUnseen(t *testing.T) {
	ext, ws := externalClone(t, "org/r"), policyWorkspace(t, "| org/r | pr |\n")
	a, b := filepath.Join(ws, "a"), filepath.Join(ws, "b")
	for at, target := range map[string]string{a: b, b: a} { // each leads to the other
		if out, err := exec.CommandContext(t.Context(), "cmd", "/c", "mklink", "/J", at, target).CombinedOutput(); err != nil { //nolint:gosec // a test fixture
			t.Fatalf("junction: %v %s", err, out)
		}
	}
	var lookup *workspace.LookupError
	if _, err := workspace.Inspect(a); !errors.As(err, &lookup) {
		t.Fatalf("the folder can be looked at: %v", err)
	}
	setHookEnv(t, "", a)
	for command, want := range map[string]string{"git push origin main": "deny", "git push origin feature": ""} {
		if got, message := hookMessage(t, pushGate(t, "", ext, command)); got != want || message != "" {
			t.Errorf("%q: got %q, want %q, message %q", command, got, want, message)
		}
	}
}

// Nor is one where the lookup of a marker fails, whether a marker that cg doesn't follow
// comes before it or after it.
func TestPushGateOneMarkerUnseen(t *testing.T) {
	ext := externalClone(t, "org/r")
	for _, linked := range []string{"CLAUDE.md", "projects/TODO.md"} {
		t.Run(linked, func(t *testing.T) {
			dir := filepath.Join(policyWorkspace(t, "| org/r | pr |\n"), "inner")
			markedFolder(t, dir, linked)
			areas := filepath.Join(dir, "areas")
			icacls := func(args ...string) {
				if out, err := exec.CommandContext(context.Background(), "icacls", append([]string{areas}, args...)...).CombinedOutput(); err != nil { //nolint:gosec // the test's own folder
					t.Fatalf("icacls %v: %v %s", args, err, out)
				}
			}
			icacls("/deny", "*S-1-1-0:(OI)(CI)(RX)") // everyone
			t.Cleanup(func() { icacls("/remove:d", "*S-1-1-0") })
			if _, err := os.Lstat(filepath.Join(areas, "INDEX.md")); err == nil || errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("the index can be looked up: %v", err)
			}
			setHookEnv(t, "", dir)
			for command, want := range map[string]string{"git push origin main": "deny", "git push origin feature": ""} {
				if got, message := hookMessage(t, pushGate(t, "", ext, command)); got != want || message != "" {
					t.Errorf("%q: got %q, want %q, message %q", command, got, want, message)
				}
			}
		})
	}
}

// A linked areas folder isn't read. cg says so, and refuses a landing that it can't
// place, as for area files that can't be read.
func TestPushGateAreasOnAShare(t *testing.T) {
	ext, dir := externalClone(t, "org/r"), t.TempDir()
	markedFolder(t, dir, "areas")
	setHookEnv(t, "", dir)
	for command, want := range map[string]string{
		"git push origin main": "",
		`cg worktree --repo "a;b" land --strategy direct-to-main`: "deny",
	} {
		got, message := hookMessage(t, pushGate(t, "", ext, command))
		if got != want || !strings.Contains(message, filepath.Join(dir, "areas", "INDEX.md")) || !strings.Contains(message, "can't be read either") {
			t.Errorf("%q: got %q, want %q, message %q", command, got, want, message)
		}
	}
}

// The reminder of the repo-gate comes in such a folder too, and session start names the
// file. For the session commands the folder is still no workspace.
func TestOtherHooksMarkerOnAShare(t *testing.T) {
	clearSessionEnv(t)
	dir := t.TempDir()
	markedFolder(t, dir, "CLAUDE.md")
	setHookEnv(t, "", dir)
	ext := externalClone(t, "org/r")
	write := map[string]any{"session_id": "w", "cwd": dir, "tool_name": "Write",
		"tool_input": map[string]any{"file_path": filepath.Join(ext, "f.txt")}}
	if out := runHook(t, dir, write, "session", "repo-gate"); decision(out) != "deny" {
		t.Errorf("a write: %q, want the reminder", out)
	}
	if out := pushGate(t, "b", ext, "git add a"); decision(out) != "deny" {
		t.Errorf("an add: %q, want the reminder", out)
	}
	out := runHook(t, dir, map[string]any{"session_id": "s"}, "session", "pull-latest")
	if _, message := hookMessage(t, out); !strings.Contains(message, filepath.Join(dir, "CLAUDE.md")) {
		t.Errorf("session start doesn't name the file: %q", out)
	}
	if v := viewSession(dir, dir); v.commands != "" || v.repo != "" {
		t.Errorf("the commands take the folder for a workspace: %+v", v)
	}
}

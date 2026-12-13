package extension

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLedgerSaveLoadRoundtrip(t *testing.T) {
	root := t.TempDir()
	l := &Ledger{
		Name:             "1password",
		Version:          "0.1.0",
		ClaudeMDSections: []string{"credentials-1password"},
		Notes:            []string{"notes/credentials-policy.md"},
		Hooks:            []LedgerHook{{Event: "SessionStart", Wrapper: ".claude/hooks/gate.sh"}},
		Templates:        []string{"templates/req.md"},
		Commands:         []CommandContribution{{Command: "secret get", Binary: "cg-1password"}},
		IndexRows:        []LedgerIndexRow{{File: "notes/INDEX.md", Marker: "ext:1password"}},
	}
	if err := l.Save(root); err != nil {
		t.Fatalf("Save: %v", err)
	}

	want := filepath.Join(root, ".cg", "ext", "1password.json")
	if LedgerPath(root, "1password") != want {
		t.Errorf("LedgerPath = %q, want %q", LedgerPath(root, "1password"), want)
	}

	got, err := LoadLedger(root, "1password")
	if err != nil {
		t.Fatalf("LoadLedger: %v", err)
	}
	if got == nil {
		t.Fatal("LoadLedger returned nil for an existing ledger")
	}
	if got.Name != l.Name || got.Version != l.Version {
		t.Errorf("name/version mismatch: %+v", got)
	}
	if len(got.ClaudeMDSections) != 1 || got.ClaudeMDSections[0] != "credentials-1password" {
		t.Errorf("sections roundtrip: %+v", got.ClaudeMDSections)
	}
	if len(got.Hooks) != 1 || got.Hooks[0].Event != "SessionStart" {
		t.Errorf("hooks roundtrip: %+v", got.Hooks)
	}
	if len(got.Commands) != 1 || got.Commands[0] != (CommandContribution{Command: "secret get", Binary: "cg-1password"}) {
		t.Errorf("commands roundtrip: %+v", got.Commands)
	}
}

func TestLoadLedgerMissingIsNotError(t *testing.T) {
	got, err := LoadLedger(t.TempDir(), "absent")
	if err != nil {
		t.Fatalf("expected no error for a missing ledger, got %v", err)
	}
	if got != nil {
		t.Errorf("expected nil ledger for a missing file, got %+v", got)
	}
}

// writeRawLedger writes body as the ledger file for name, bypassing Save.
func writeRawLedger(t *testing.T, root, name, body string) {
	t.Helper()
	dir := filepath.Join(root, ".cg", "ext")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// #406 L1: an invalid name is refused before anything is read, so no path is
// built from it.
func TestLoadLedgerRefusesInvalidName(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"", "..", "../x", "a/b", `a\b`, "A", "x.y", "x y", "/abs"} {
		l, err := LoadLedger(root, name)
		if err == nil || l != nil {
			t.Errorf("LoadLedger(%q) = %v, %v; want a refusal", name, l, err)
			continue
		}
		if !strings.Contains(err.Error(), "isn't a valid extension name") {
			t.Errorf("LoadLedger(%q) error = %v", name, err)
		}
	}
}

// #406 L2–L4, L6: a ledger that fails a write rule is refused whole, naming the
// file, the field and the fix.
func TestLoadLedgerRefusesInvalidContent(t *testing.T) {
	cases := []struct{ field, body, want string }{
		{"name", `{"name":"other","version":"1"}`, `records the name "other", not "p"`},
		{"section id", `{"name":"p","claudeMdSections":["a b"]}`, "the section id"},
		{"gitignore id", `{"name":"p","gitignore":["../x"]}`, "the gitignore id"},
		{"command binary", `{"name":"p","commands":[{"command":"p run","binary":"../bin"}]}`, "the command binary"},
		{"launcher binary", `{"name":"p","launcher":[{"binary":"a/b"}]}`, "the launcher binary"},
		{"note", `{"name":"p","notes":["../outside.md"]}`, "the note"},
		{"template", `{"name":"p","templates":["/abs/t.md"]}`, "the template"},
		{"hook wrapper", `{"name":"p","hooks":[{"event":"Stop","wrapper":"../x.sh"}]}`, "the hook wrapper"},
		{"git hook", `{"name":"p","gitHooks":["a/../../x"]}`, "the git hook"},
		{"file key", `{"name":"p","files":{"..\\x":"0000000000000000000000000000000000000000"}}`, "the file"},
		{"pending dest", `{"name":"p","pending":[{"dest":" notes/x.md","base":"","upstream":""}]}`, "the pending file"},
		{"index file", `{"name":"p","indexRows":[{"file":"","marker":"m"}]}`, "the index file"},
		{"skill", `{"name":"p","skills":[{"name":"Bad","targets":["claude"]}]}`, "isn't a valid skill name"},
	}
	for _, c := range cases {
		t.Run(c.field, func(t *testing.T) {
			root := t.TempDir()
			writeRawLedger(t, root, "p", c.body)
			l, err := LoadLedger(root, "p")
			if err == nil || l != nil {
				t.Fatalf("LoadLedger = %v, %v; want a refusal", l, err)
			}
			msg := err.Error()
			if !strings.Contains(msg, c.want) || !strings.Contains(msg, ".cg/ext/p.json") {
				t.Errorf("error %q lacks %q or the ledger file", msg, c.want)
			}
		})
	}
}

// #406 L8: a ledger as cg writes it, including a "./" spelling the ledger keeps
// from a manifest, loads unchanged.
func TestLoadLedgerAcceptsWrittenLedger(t *testing.T) {
	root := t.TempDir()
	l := &Ledger{
		Name:             "p",
		Version:          "1.0.0",
		ClaudeMDSections: []string{"sec-1"},
		Gitignore:        []string{"ign"},
		Notes:            []string{"./notes/x.md", "notes/sub/./y.md"},
		Templates:        []string{"templates/t.md"},
		Hooks:            []LedgerHook{{Event: "Stop", Wrapper: ".claude/hooks/w.sh"}},
		GitHooks:         []string{".githooks/pre-push.d/p"},
		Commands:         []CommandContribution{{Command: "p run", Binary: "cg-p"}},
		Launcher:         []LauncherContribution{{Binary: "launch"}},
		IndexRows:        []LedgerIndexRow{{File: "notes/INDEX.md", Marker: "ext:p"}},
		Files:            map[string]string{"./notes/x.md": "abc"},
		Pending:          []PendingFile{{Dest: "templates/t.md"}},
	}
	if err := l.Save(root); err != nil {
		t.Fatal(err)
	}
	got, err := LoadLedger(root, "p")
	if err != nil || got == nil {
		t.Fatalf("LoadLedger = %v, %v", got, err)
	}
	if !reflect.DeepEqual(got, l) {
		t.Errorf("loaded %+v, want %+v", got, l)
	}
}

func TestValidWorkspacePath(t *testing.T) {
	for p, want := range map[string]bool{
		"x": true, "a/b": true, "./x": true, "a/./b": true, `a\b`: true,
		"": false, ".": false, "..": false, "../x": false, "a/../../x": false, `..\x`: false,
		"/x": false, `\x`: false, "C:/x": false, " x": false, "x ": false,
	} {
		if got := validWorkspacePath(p); got != want {
			t.Errorf("validWorkspacePath(%q) = %v, want %v", p, got, want)
		}
	}
}

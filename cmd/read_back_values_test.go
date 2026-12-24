package cmd

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// #406: values cg reads back from .cg.json and the ledgers are checked with the
// rules applied when they are written.

const badEntryName = "../p"

// plantEntry records, in the workspace at ws, an extension entry named
// badEntryName without a commit, and writes a ledger and a manifest (with a launcher and a
// command, and the binary both name) at the paths a ledger and a legacy clone
// of that name resolve to. It returns those two paths.
func plantEntry(t *testing.T, ws string) (ledgerFile, cloneDir string) {
	t.Helper()
	name := badEntryName
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Extensions = append(cfg.Extensions, workspace.ExtensionRef{Name: name, Version: "0.1.0", Source: "direct",
		Repo: gitx.NewRepo("https://example.com/p")})
	if err := cfg.Save(ws); err != nil {
		t.Fatal(err)
	}
	ledgerFile = filepath.Join(ws, ".cg", "ext", filepath.FromSlash(name)+".json")
	cloneDir = filepath.Join(extension.ExtensionsDir(), filepath.FromSlash(name))
	contrib := map[string]any{
		"launcher": []map[string]any{{"binary": "x"}},
		"commands": []map[string]any{{"command": "zz run", "binary": "x"}},
	}
	led := map[string]any{"name": name, "version": "0.1.0", "launcher": contrib["launcher"], "commands": contrib["commands"]}
	m := map[string]any{"manifest": extension.SchemaVersion, "name": "p", "version": "0.1.0", "description": "d", "contributes": contrib}
	for path, v := range map[string]any{ledgerFile: led, filepath.Join(cloneDir, extension.ManifestFile): m} {
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(cloneDir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cloneDir, "bin", "x"), []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return ledgerFile, cloneDir
}

// E1, E2: an entry whose name isn't valid is skipped with a warning naming the
// fix, and no launcher is taken from the paths its name would point at.
func TestStartSkipsEntryWithInvalidName(t *testing.T) {
	ws, exe := launcherWorkspace(t)
	plantEntry(t, ws)
	s := newStubStart(t, true)

	errOut := captureStderr(t, func() {
		if err := startCmd.RunE(startCmd, nil); err != nil {
			t.Fatal(err)
		}
	})
	if s.path != exe || !reflect.DeepEqual(s.argv, []string{exe}) {
		t.Errorf("want the agent directly, got %+v", s)
	}
	for _, want := range []string{"cg start: extension ../p: its name in .cg.json isn't a valid extension name", "cg extension remove", "starting the agent without it"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr %q lacks %q", errOut, want)
		}
	}
}

// M1: a launcher runs only when the manifest read for its entry carries the
// entry's name.
func TestStartIgnoresManifestOfAnotherName(t *testing.T) {
	ws, exe := launcherWorkspace(t)
	installLauncher(t, ws, "tmux", "cg-tmux", "cg-tmux", nil, true)
	ref := &workspace.ExtensionRef{Name: "tmux", Repo: gitx.NewRepo("https://example.com/tmux"), Commit: "0123456789abcdef0123456789abcdef01234567"}
	mf := filepath.Join(extension.SourceRoot(ref), extension.ManifestFile)
	data, err := os.ReadFile(mf)
	if err != nil {
		t.Fatal(err)
	}
	renamed := strings.Replace(string(data), `"name":"tmux"`, `"name":"other"`, 1)
	if err := os.WriteFile(mf, []byte(renamed), 0o644); err != nil { //nolint:gosec // mf is in the test's temp store
		t.Fatal(err)
	}
	s := newStubStart(t, true)

	errOut := captureStderr(t, func() {
		if err := startCmd.RunE(startCmd, nil); err != nil {
			t.Fatal(err)
		}
	})
	if s.path != exe {
		t.Errorf("want the agent directly, got %+v", s)
	}
	if !strings.Contains(errOut, `its manifest names extension "other", not "tmux"`) {
		t.Errorf("stderr %q lacks the name mismatch", errOut)
	}
}

// E3: extension command dispatch stops on such an entry with the fix.
func TestDispatchRefusesEntryWithInvalidName(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ws := newWorkspace(t)
	plantEntry(t, ws)

	run, decided, err := dispatchIn(ws, []string{"zz", "run"})
	if run != nil || err == nil {
		t.Fatalf("dispatchIn = %+v, %v, %v; want a refusal", run, decided, err)
	}
	if !strings.Contains(err.Error(), "isn't a valid extension name") || !strings.Contains(err.Error(), "cg extension remove") {
		t.Errorf("error %q lacks the reason or the fix", err)
	}
}

// E3: cg init's restore stops on such an entry before fetching anything.
func TestInitRestoreRefusesEntryWithInvalidName(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ws := newWorkspace(t)
	_, err := reinstallMissingExtensions(&cobra.Command{}, ws, &workspace.Config{Extensions: []workspace.ExtensionRef{{Name: badEntryName, Repo: gitx.NewRepo("https://example.com/p")}}})
	if err == nil || !strings.Contains(err.Error(), "isn't a valid extension name") {
		t.Errorf("err = %v, want the refusal", err)
	}
}

// E4: cg extension list shows the entry with the reason, in text and JSON.
func TestExtListShowsEntryWithInvalidName(t *testing.T) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	ws := newWorkspace(t)
	plantEntry(t, ws)

	out, err := runExtCfg(t, cfgHome, ws, "list")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "isn't a valid extension name") || strings.Contains(out, "can't read") {
		t.Errorf("list output %q", out)
	}
	out, err = runExtCfg(t, cfgHome, ws, "list", "--json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "isn't a valid extension name") {
		t.Errorf("list --json output %q", out)
	}
}

// E5: removing such an entry removes only the entry: no ledger or clone is
// read or deleted, also with --purge.
func TestExtRemoveEntryWithInvalidName(t *testing.T) {
	for _, args := range [][]string{{"remove", badEntryName}, {"remove", "--purge", badEntryName}} {
		cfgHome := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", cfgHome)
		ws := newWorkspace(t)
		ledgerFile, cloneDir := plantEntry(t, ws)

		out, err := runExtCfg(t, cfgHome, ws, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if !strings.Contains(out, "Removed ../p from .cg.json; its name isn't a valid extension name, so cg read and deleted nothing else") {
			t.Errorf("%v: output %q", args, out)
		}
		cfg, _ := workspace.Detect(ws)
		if len(cfg.Extensions) != 0 {
			t.Errorf("%v: entry should be gone, got %+v", args, cfg.Extensions)
		}
		mustExist(t, ledgerFile)
		mustExist(t, cloneDir)
	}
}

// L4, L7: remove refuses a ledger that records a path outside the workspace and
// deletes nothing; the entry stays.
func TestExtRemoveRefusesLedgerPathOutsideWorkspace(t *testing.T) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	ws := newWorkspace(t)
	victim := filepath.Join(filepath.Dir(ws), "victim-406.txt")
	if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(victim) })
	cfg, _ := workspace.Detect(ws)
	cfg.UpsertExtension(&workspace.ExtensionRef{Name: "p", Version: "0.1.0", Source: "direct", Repo: gitx.NewRepo("https://example.com/p")})
	if err := cfg.Save(ws); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(ws, ".cg", "ext")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"name":"p","version":"0.1.0","hooks":[{"event":"Stop","wrapper":"../victim-406.txt"}],"gitHooks":["../victim-406.txt"]}`
	if err := os.WriteFile(filepath.Join(dir, "p.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := runExtCfg(t, cfgHome, ws, "remove", "p")
	if err == nil || !strings.Contains(err.Error(), "isn't the path an install writes") {
		t.Errorf("remove: err = %v, want the ledger refused", err)
	}
	mustExist(t, victim)

	// A2: a path inside the workspace that isn't the install form is refused
	// too, and the file stays.
	body = `{"name":"p","version":"0.1.0","hooks":[{"event":"Stop","wrapper":".cg.json"}],"gitHooks":["CLAUDE.md"]}`
	if err := os.WriteFile(filepath.Join(dir, "p.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = runExtCfg(t, cfgHome, ws, "remove", "p")
	if err == nil || !strings.Contains(err.Error(), "isn't the path an install writes") {
		t.Errorf("remove (inside): err = %v, want the ledger refused", err)
	}
	mustExist(t, filepath.Join(ws, ".cg.json"))
	cfg, _ = workspace.Detect(ws)
	if len(cfg.Extensions) != 1 {
		t.Errorf("entry should stay, got %+v", cfg.Extensions)
	}
}

// E6: resolve refuses such an entry with the fix; pending skips it.
func TestResolveRefusesEntryWithInvalidName(t *testing.T) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	ws := newWorkspace(t)
	plantEntry(t, ws)

	_, err := runExtCfg(t, cfgHome, ws, "resolve", "--keep", badEntryName, "notes/x.md")
	if err == nil || !strings.Contains(err.Error(), "isn't a valid extension name") {
		t.Errorf("resolve: err = %v, want the refusal", err)
	}
	if _, err := runExtCfg(t, cfgHome, ws, "pending"); err != nil {
		t.Errorf("pending: %v", err)
	}
}

// T1: an option-like extension name or destination gets no command in the
// unclean-merge error; plain ones do.
func TestMergeOverlapErrorOptionLikeValues(t *testing.T) {
	for _, c := range []struct{ name, file string }{{"-x", "notes/x.md"}, {"demo", "-x.md"}, {"--help", "-"}} {
		msg := mergeOverlapError("f", c.name, c.file).Error()
		if strings.Contains(msg, "`cg extension diff") || !strings.Contains(msg, "no command is given") {
			t.Errorf("%q %q: %s", c.name, c.file, msg)
		}
	}
	msg := mergeOverlapError("notes/x.md", "demo", "notes/x.md").Error()
	if !strings.Contains(msg, "`cg extension diff demo notes/x.md`") {
		t.Errorf("plain values: %s", msg)
	}
}

// E3: update stops on such an entry before fetching anything, named or not.
func TestExtUpdateRefusesEntryWithInvalidName(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	for _, args := range [][]string{{"update", badEntryName}, {"update"}} {
		cfgHome := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", cfgHome)
		ws := newWorkspace(t)
		plantEntry(t, ws)

		_, err := runExtCfg(t, cfgHome, ws, args...)
		if err == nil || !strings.Contains(err.Error(), "isn't a valid extension name") || !strings.Contains(err.Error(), "cg extension remove") {
			t.Errorf("%v: err = %v, want the refusal with the fix", args, err)
		}
		if _, serr := os.Stat(filepath.Join(cfgHome, "consigliere", "extensions", "mirrors")); serr == nil {
			t.Errorf("%v: a mirror was fetched", args)
		}
	}
}

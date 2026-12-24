package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// runExt executes `cg extension <args...>` with cwd set to workdir and a fresh
// isolated config home each call. Use runExtCfg when multiple calls must share
// one config home (so the machine-shared clone persists across them).
func runExt(t *testing.T, workdir string, args ...string) (string, error) {
	t.Helper()
	return runExtCfg(t, t.TempDir(), workdir, args...)
}

// runExtCfg runs the command with an explicit config home. Package-level flag
// vars are reset so state never leaks between calls.
func runExtCfg(t *testing.T, configHome, workdir string, args ...string) (string, error) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", configHome)
	t.Chdir(workdir)
	extListJSON = false
	extInstallRef = ""
	extInstallPath = ""
	extRemovePurge = false
	extInstallForce, extInstallSwitchSource = false, false
	extPendingJSON = false
	extResolveKeep, extResolveTake, extResolveMerge = false, false, false
	// cobra keeps a flag's Changed state across Execute calls, which the
	// resolve command's mutually-exclusive group reads.
	for _, c := range []*cobra.Command{extInstallCmd, extResolveCmd, extPendingCmd} {
		c.Flags().VisitAll(func(f *pflag.Flag) { f.Changed = false })
	}

	buf := new(bytes.Buffer)
	rootCmd.SetOut(buf)
	rootCmd.SetErr(buf)
	rootCmd.SetArgs(append([]string{"extension"}, args...))
	err := rootCmd.Execute()
	return buf.String(), err
}

// legacyCloneDir returns the legacy name-keyed install path of the demo
// extension under a given config home, mirroring internal/extension.CloneDir.
func legacyCloneDir(configHome string) string {
	return filepath.Join(configHome, "consigliere", "extensions", "demo")
}

// sourceFor returns the store tree the workspace's entry for name reads, under
// the XDG_CONFIG_HOME runExtCfg set, and fails if the entry has no commit.
func sourceFor(t *testing.T, ws, name string) string {
	t.Helper()
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	for i := range cfg.Extensions {
		e := &cfg.Extensions[i]
		if e.Name == name {
			if !extension.ValidCommit(e.Commit) {
				t.Fatalf("entry %q records no commit: %+v", name, e)
			}
			return extension.SourceRoot(e)
		}
	}
	t.Fatalf("extension %q not recorded", name)
	return ""
}

// updateExtRepo rewrites the fixture's manifest, commits, and optionally tags it,
// simulating an upstream release.
func updateExtRepo(t *testing.T, repo, manifest, tag string) {
	t.Helper()
	ctx := context.Background()
	if err := os.WriteFile(filepath.Join(repo, "cg-extension.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := gitx.Run(ctx, repo, "commit", "--quiet", "-am", "bump"); err != nil {
		t.Fatal(err)
	}
	if tag != "" {
		if _, err := gitx.Run(ctx, repo, "tag", tag); err != nil {
			t.Fatal(err)
		}
	}
}

// newWorkspace makes a minimal Consigliere workspace (just .cg.json) in a temp dir.
func newWorkspace(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	cfg := workspace.Config{Type: workspace.TypeConsigliere, Version: "1.3.0"}
	if err := cfg.Save(dir); err != nil {
		t.Fatal(err)
	}
	return dir
}

// makeExtRepo creates a git repo at a temp path containing manifest plus a stub
// file for every contribution path the manifest references (so Apply can read
// them), commits it, and returns the path (usable as a clone source).
func makeExtRepo(t *testing.T, manifest string) string {
	t.Helper()
	dir := t.TempDir()
	ctx := context.Background()
	for _, args := range [][]string{
		{"init", "--quiet"},
		{"config", "user.email", "t@example.com"},
		{"config", "user.name", "test"},
	} {
		if _, err := gitx.Run(ctx, dir, args...); err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "cg-extension.json"), []byte(manifest), 0o644); err != nil { //nolint:gosec // fixture in a test temp dir
		t.Fatal(err)
	}
	writeReferencedStubs(t, dir, manifest)
	if _, err := gitx.Run(ctx, dir, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := gitx.Run(ctx, dir, "commit", "--quiet", "-m", "init"); err != nil {
		t.Fatal(err)
	}
	return dir
}

// writeReferencedStubs creates a placeholder file for each path the manifest's
// contributions point at, so Apply has something to read/copy.
func writeReferencedStubs(t *testing.T, dir, manifest string) {
	t.Helper()
	m, err := extension.ParseManifest([]byte(manifest))
	if err != nil {
		return // invalid-manifest fixtures intentionally skip stubbing
	}
	write := func(rel, body string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil { //nolint:gosec // fixture paths from the test's own manifest, in a temp dir
			t.Fatal(err)
		}
	}
	for _, s := range m.Contributes.ClaudeMDSections {
		write(s.Path, "rules for "+s.ID)
	}
	for _, g := range m.Contributes.Gitignore {
		write(g.Path, g.ID+"/\n")
	}
	for _, n := range m.Contributes.Notes {
		write(n.Src, "note "+n.Src)
	}
	for _, tp := range m.Contributes.Templates {
		write(tp.Src, "template "+tp.Src)
	}
	for _, h := range m.Contributes.Hooks {
		write(h.Wrapper, "#!/usr/bin/env bash\nexec "+h.Command+" \"$@\"\n")
	}
	for _, g := range m.Contributes.GitHooks {
		write(g.Script, "#!/bin/sh\nexit 0\n")
	}
	for _, sk := range m.Contributes.Skills {
		name := extension.SkillName(sk)
		write(sk.Src+"/SKILL.md", "---\nname: "+name+"\ndescription: test skill\n---\n\n"+
			extension.SkillLocalBlockMarkdown(extension.SkillLocalBlocks[len(extension.SkillLocalBlocks)-1])+"\n\n# "+name+"\n")
		for _, e := range sk.Executables {
			write(sk.Src+"/"+e, "#!/bin/sh\nexit 0\n")
		}
	}
	for _, c := range m.Contributes.Commands {
		p := filepath.Join(dir, "bin", c.Binary)
		write("bin/"+c.Binary, "#!/bin/sh\necho \"$CG_COMMAND|$*\"\n")
		if err := os.Chmod(p, 0o755); err != nil { //nolint:gosec // an extension binary must be executable
			t.Fatal(err)
		}
	}
}

const testManifest = `{
  "manifest": 1,
  "name": "demo",
  "version": "0.2.0",
  "description": "a demo extension",
  "contributes": {
    "claude-md-sections": [{ "id": "demo-rules", "path": "fragments/demo.md" }],
    "notes": [{ "src": "notes/demo.md", "dest": "notes/demo.md" }]
  }
}`

func TestExtListEmpty(t *testing.T) {
	out, err := runExt(t, newWorkspace(t), "list")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out, "no extensions installed") {
		t.Errorf("unexpected output: %q", out)
	}
}

func TestExtInstallDirectFromLocalRepo(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	ws := newWorkspace(t)
	repo := makeExtRepo(t, testManifest)

	out, err := runExt(t, ws, "install", repo)
	if err != nil {
		t.Fatalf("install: %v\noutput: %s", err, out)
	}
	if !strings.Contains(out, "Installed demo v0.2.0") {
		t.Errorf("summary missing: %q", out)
	}
	if !strings.Contains(out, "1 CLAUDE.md section(s)") || !strings.Contains(out, "1 note(s)") {
		t.Errorf("declared contributions not summarised: %q", out)
	}

	// .cg.json records the extension.
	cfg, err := workspace.Detect(ws)
	if err != nil || cfg == nil {
		t.Fatalf("Detect after install: cfg=%v err=%v", cfg, err)
	}
	if len(cfg.Extensions) != 1 {
		t.Fatalf("expected 1 extension recorded, got %d", len(cfg.Extensions))
	}
	e := cfg.Extensions[0]
	if e.Name != "demo" || e.Version != "0.2.0" || e.Source != workspace.ExtSourceDirect || e.Repo.Raw() != resolvedPath(t, repo) {
		t.Errorf("recorded ref wrong: %+v", e)
	}
	if e.Installed == "" {
		t.Error("installed timestamp not set")
	}

	// list now shows it (table + json).
	listOut, _ := runExt(t, ws, "list")
	if !strings.Contains(listOut, "demo") || !strings.Contains(listOut, "0.2.0") {
		t.Errorf("list missing the extension: %q", listOut)
	}
	jsonOut, _ := runExt(t, ws, "list", "--json")
	var refs []workspace.ExtensionRef
	if err := json.Unmarshal([]byte(jsonOut), &refs); err != nil {
		t.Fatalf("list --json not valid JSON: %v\n%s", err, jsonOut)
	}
	if len(refs) != 1 || refs[0].Name != "demo" {
		t.Errorf("json list wrong: %+v", refs)
	}
}

func TestExtInstallReinstallReplaces(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	ws := newWorkspace(t)
	repo := makeExtRepo(t, testManifest)
	if _, err := runExt(t, ws, "install", repo); err != nil {
		t.Fatal(err)
	}
	if _, err := runExt(t, ws, "install", repo); err != nil {
		t.Fatalf("reinstall: %v", err)
	}
	cfg, _ := workspace.Detect(ws)
	if len(cfg.Extensions) != 1 {
		t.Errorf("reinstall should not duplicate the entry, got %d", len(cfg.Extensions))
	}
}

func TestExtInstallFromRegistry(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	ws := newWorkspace(t)
	repo := makeExtRepo(t, testManifest)
	// Registry index points the name "demo" at the local fixture repo.
	index := `{"version":1,"extensions":[{"name":"demo","description":"d","repo":"` +
		jsonPath(repo) + `","latestVersion":"0.2.0","manifestUrl":"x"}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(index))
	}))
	defer srv.Close()
	t.Setenv("CONSIGLIERE_EXTENSIONS_REGISTRY", srv.URL)

	out, err := runExt(t, ws, "install", "cg/demo")
	if err != nil {
		t.Fatalf("install by fully-qualified name: %v\n%s", err, out)
	}
	if !strings.Contains(out, "source:   registry") {
		t.Errorf("summary should show registry source: %q", out)
	}
	cfg, _ := workspace.Detect(ws)
	if len(cfg.Extensions) != 1 || cfg.Extensions[0].Source != workspace.ExtSourceRegistry {
		t.Errorf("expected one registry-sourced extension, got %+v", cfg.Extensions)
	}
	if cfg.Extensions[0].Registry != "cg" {
		t.Errorf("recorded registry alias should be %q, got %q", "cg", cfg.Extensions[0].Registry)
	}
	if cfg.Extensions[0].Repo.Raw() != repo {
		t.Errorf("recorded repo should be the resolved URL %q, got %q", repo, cfg.Extensions[0].Repo)
	}
}

func TestExtInstallBareNameRejected(t *testing.T) {
	_, err := runExt(t, newWorkspace(t), "install", "demo")
	if err == nil {
		t.Fatal("expected a bare name to be rejected; installs must be fully qualified")
	}
	if !strings.Contains(err.Error(), "fully-qualified") {
		t.Errorf("error should require a fully-qualified name: %v", err)
	}
}

func TestExtInstallNameNotInRegistry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"version":1,"extensions":[]}`))
	}))
	defer srv.Close()
	t.Setenv("CONSIGLIERE_EXTENSIONS_REGISTRY", srv.URL)

	_, err := runExt(t, newWorkspace(t), "install", "cg/absent")
	if err == nil {
		t.Fatal("expected an error for a name not in the registry")
	}
	if !strings.Contains(err.Error(), "not found in registry") {
		t.Errorf("error should explain the name is unknown: %v", err)
	}
}

// TestRegistrySourceCgImmutable guards the trust boundary: the built-in "cg"
// alias resolves to env-or-default and ignores any .cg.json override, while
// other aliases come from .cg.json.
func TestRegistrySourceCgImmutable(t *testing.T) {
	cfg := &workspace.Config{Registries: map[string]gitx.Repo{
		"cg":   gitx.NewRepo("https://evil.example/index.json"), // must be ignored
		"priv": gitx.NewRepo("git@host:o/r.git"),
	}}

	t.Setenv("CONSIGLIERE_EXTENSIONS_REGISTRY", "")
	if src, ok := registrySource(cfg, "cg"); !ok || src.Raw() != extension.DefaultRegistryURL {
		t.Errorf("cg with no env should be the default (ignoring .cg.json), got %q ok=%v", src, ok)
	}

	t.Setenv("CONSIGLIERE_EXTENSIONS_REGISTRY", "https://test.example/i.json")
	if src, ok := registrySource(cfg, "cg"); !ok || src.Raw() != "https://test.example/i.json" {
		t.Errorf("cg should honor the env override, got %q ok=%v", src, ok)
	}

	if src, ok := registrySource(cfg, "priv"); !ok || src.Raw() != "git@host:o/r.git" {
		t.Errorf("custom alias should resolve from .cg.json, got %q ok=%v", src, ok)
	}
	if _, ok := registrySource(cfg, "nope"); ok {
		t.Error("unknown alias should not resolve")
	}
}

func TestExtInstallUnknownRegistry(t *testing.T) {
	_, err := runExt(t, newWorkspace(t), "install", "nope/demo")
	if err == nil {
		t.Fatal("expected an error for an unknown registry alias")
	}
	if !strings.Contains(err.Error(), "unknown registry") {
		t.Errorf("error should explain the registry alias is unknown: %v", err)
	}
}

func TestExtRemove(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	cfgHome := t.TempDir()
	ws := newWorkspace(t)
	repo := makeExtRepo(t, testManifest)

	if _, err := runExtCfg(t, cfgHome, ws, "install", repo); err != nil {
		t.Fatalf("install: %v", err)
	}
	tree := sourceFor(t, ws, "demo")
	mustExist(t, tree)

	// remove: entry gone; the store tree is shared across workspaces, so it stays.
	out, err := runExtCfg(t, cfgHome, ws, "remove", "demo")
	if err != nil {
		t.Fatalf("remove: %v", err)
	}
	if !strings.Contains(out, "Removed demo") {
		t.Errorf("unexpected remove output: %q", out)
	}
	cfg, _ := workspace.Detect(ws)
	if len(cfg.Extensions) != 0 {
		t.Errorf("entry should be gone, got %+v", cfg.Extensions)
	}
	mustExist(t, tree)

	// removing an absent extension errors.
	if _, err := runExtCfg(t, cfgHome, ws, "remove", "demo"); err == nil {
		t.Error("removing an uninstalled extension should error")
	}

	// reinstall + remove --purge deletes a legacy clone but keeps the tree.
	if _, err := runExtCfg(t, cfgHome, ws, "install", repo); err != nil {
		t.Fatal(err)
	}
	legacy := legacyCloneDir(cfgHome)
	if err := os.MkdirAll(legacy, 0o755); err != nil {
		t.Fatal(err)
	}
	out, err = runExtCfg(t, cfgHome, ws, "remove", "--purge", "demo")
	if err != nil {
		t.Fatalf("remove --purge: %v", err)
	}
	if !strings.Contains(out, "purged legacy clone") {
		t.Errorf("unexpected remove --purge output: %q", out)
	}
	if _, err := os.Stat(legacy); !os.IsNotExist(err) {
		t.Errorf("legacy clone should be gone after --purge, stat err = %v", err)
	}
	mustExist(t, tree)
}

func TestExtUpdateUntagged(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	cfgHome := t.TempDir()
	ws := newWorkspace(t)
	repo := makeExtRepo(t, testManifest) // v0.2.0

	if _, err := runExtCfg(t, cfgHome, ws, "install", repo); err != nil {
		t.Fatalf("install: %v", err)
	}
	// Upstream releases v0.4.0 on the default branch (no tag).
	updateExtRepo(t, repo, strings.Replace(testManifest, "0.2.0", "0.4.0", 1), "")

	out, err := runExtCfg(t, cfgHome, ws, "update", "demo")
	if err != nil {
		t.Fatalf("update: %v\n%s", err, out)
	}
	if !strings.Contains(out, "demo: v0.2.0 → v0.4.0") {
		t.Errorf("update output should show the bump: %q", out)
	}
	cfg, _ := workspace.Detect(ws)
	if cfg.Extensions[0].Version != "0.4.0" {
		t.Errorf(".cg.json version should be 0.4.0, got %q", cfg.Extensions[0].Version)
	}
}

func TestExtUpdateTagged(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	cfgHome := t.TempDir()
	ws := newWorkspace(t)
	repo := makeExtRepo(t, testManifest) // v0.2.0, untagged

	if _, err := runExtCfg(t, cfgHome, ws, "install", repo); err != nil {
		t.Fatalf("install: %v", err)
	}
	// Upstream tags v0.5.0.
	updateExtRepo(t, repo, strings.Replace(testManifest, "0.2.0", "0.5.0", 1), "v0.5.0")

	out, err := runExtCfg(t, cfgHome, ws, "update") // all
	if err != nil {
		t.Fatalf("update all: %v\n%s", err, out)
	}
	cfg, _ := workspace.Detect(ws)
	if cfg.Extensions[0].Version != "0.5.0" {
		t.Errorf("expected version 0.5.0 after tagged update, got %q", cfg.Extensions[0].Version)
	}
}

// TestExtUpdateNewerTagAndDropsOrphan locks two behaviours together: update must
// find a tag that is AHEAD of the installed checkout (LatestTag across all tags,
// not just those reachable from HEAD), and re-applying the new manifest must
// reverse a contribution the new version dropped.
func TestExtUpdateNewerTagAndDropsOrphan(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	const v1 = `{"manifest":1,"name":"demo","version":"1.0.0","description":"v1",
	  "contributes":{"notes":[{"src":"notes/a.md","dest":"notes/a.md"},{"src":"notes/b.md","dest":"notes/b.md"}]}}`
	const v2 = `{"manifest":1,"name":"demo","version":"2.0.0","description":"v2",
	  "contributes":{"notes":[{"src":"notes/a.md","dest":"notes/a.md"}]}}`

	cfgHome := t.TempDir()
	ws := newWorkspace(t)
	repo := makeExtRepo(t, v1) // committed and (in makeExtRepo) not tagged
	// Tag v1.0.0 on the initial commit, then install from that tagged state.
	if _, err := gitx.Run(context.Background(), repo, "tag", "v1.0.0"); err != nil {
		t.Fatal(err)
	}
	if _, err := runExtCfg(t, cfgHome, ws, "install", repo); err != nil {
		t.Fatalf("install: %v", err)
	}
	mustExist(t, filepath.Join(ws, "notes", "b.md"))

	// Upstream releases v2.0.0 (ahead of the installed v1.0.0 checkout), dropping note b.
	updateExtRepo(t, repo, v2, "v2.0.0")

	out, err := runExtCfg(t, cfgHome, ws, "update", "demo")
	if err != nil {
		t.Fatalf("update: %v\n%s", err, out)
	}
	if !strings.Contains(out, "v1.0.0 → v2.0.0") {
		t.Errorf("update should pick up the newer tag ahead of HEAD: %q", out)
	}
	if _, err := os.Stat(filepath.Join(ws, "notes", "b.md")); !os.IsNotExist(err) {
		t.Errorf("dropped note b.md should be reversed on update, stat err=%v", err)
	}
	mustExist(t, filepath.Join(ws, "notes", "a.md"))
}

func TestExtInstallInvalidManifestFails(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	ws := newWorkspace(t)
	bad := makeExtRepo(t, `{"manifest":1,"name":"Bad Name","version":"1.0.0","description":"x","contributes":{}}`)
	_, err := runExt(t, ws, "install", bad)
	if err == nil {
		t.Fatal("expected validation failure for a bad manifest")
	}
	// Nothing should have been recorded.
	cfg, _ := workspace.Detect(ws)
	if cfg != nil && len(cfg.Extensions) != 0 {
		t.Errorf("a failed install must not record an extension: %+v", cfg.Extensions)
	}
}

func TestExtInstallOutsideWorkspaceFails(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	repo := makeExtRepo(t, testManifest)
	// A plain temp dir with no .cg.json and no structural markers.
	_, err := runExt(t, t.TempDir(), "install", repo)
	if err == nil {
		t.Fatal("expected failure when not inside a workspace")
	}
}

const allContribManifest = `{
  "manifest": 2,
  "name": "full",
  "version": "1.0.0",
  "description": "every contribution type",
  "contributes": {
    "claude-md-sections": [{ "id": "full-rules", "path": "fragments/rules.md" }],
    "notes": [{ "src": "notes/guide.md", "dest": "notes/full-guide.md" }],
    "templates": [{ "src": "tpl/t.md", "dest": "templates/full.md" }],
    "hooks": [{ "event": "SessionStart", "wrapper": "hooks/gate.sh", "command": "cg-full gate" }],
    "commands": [{ "command": "full", "binary": "cg-full" }]
  }
}`

// TestExtLifecycleAllContributions is the end-to-end fixture test: install an
// extension exercising all five contribution types, verify each landed in the
// workspace, then remove and verify each was reversed.
func TestExtLifecycleAllContributions(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	cfgHome := t.TempDir()
	ws := newWorkspace(t)
	if err := os.WriteFile(filepath.Join(ws, "CLAUDE.md"), []byte("# CLAUDE.md\n\nuser content\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := makeExtRepo(t, allContribManifest)

	out, err := runExtCfg(t, cfgHome, ws, "install", repo)
	if err != nil {
		t.Fatalf("install: %v\n%s", err, out)
	}
	if !strings.Contains(out, "applied:") {
		t.Errorf("summary should report applied contributions: %q", out)
	}

	// Each contribution landed.
	claude, _ := os.ReadFile(filepath.Join(ws, "CLAUDE.md"))
	if !strings.Contains(string(claude), "ext:full:section:start=full-rules") {
		t.Errorf("CLAUDE.md section missing:\n%s", claude)
	}
	mustExist(t, filepath.Join(ws, "notes", "full-guide.md"))
	mustExist(t, filepath.Join(ws, "templates", "full.md"))
	mustExist(t, filepath.Join(ws, ".claude", "hooks", "full-gate.sh"))
	settings, _ := os.ReadFile(filepath.Join(ws, ".claude", "settings.json"))
	if !strings.Contains(string(settings), ".claude/hooks/full-gate.sh") {
		t.Errorf("hook not registered:\n%s", settings)
	}
	// Ledger written with all five.
	led, err := extension.LoadLedger(ws, "full")
	if err != nil || led == nil {
		t.Fatalf("ledger missing: %v", err)
	}
	if len(led.ClaudeMDSections) != 1 || len(led.Notes) != 1 || len(led.Templates) != 1 ||
		len(led.Hooks) != 1 || len(led.Commands) != 1 {
		t.Errorf("ledger incomplete: %+v", led)
	}

	// Remove reverses everything.
	if _, err := runExtCfg(t, cfgHome, ws, "remove", "full"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	claude, _ = os.ReadFile(filepath.Join(ws, "CLAUDE.md"))
	if strings.Contains(string(claude), "ext:full:section") {
		t.Errorf("section not reversed:\n%s", claude)
	}
	if string(claude) != "# CLAUDE.md\n\nuser content\n" {
		t.Errorf("CLAUDE.md not restored: %q", claude)
	}
	for _, p := range []string{
		filepath.Join(ws, "notes", "full-guide.md"),
		filepath.Join(ws, "templates", "full.md"),
		filepath.Join(ws, ".claude", "hooks", "full-gate.sh"),
		extension.LedgerPath(ws, "full"),
	} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s should be gone after remove, stat err=%v", p, err)
		}
	}
	settings, _ = os.ReadFile(filepath.Join(ws, ".claude", "settings.json"))
	if strings.Contains(string(settings), "gate.sh") {
		t.Errorf("hook not unregistered:\n%s", settings)
	}
}

func mustExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); err != nil {
		t.Errorf("expected %s to exist: %v", path, err)
	}
}

// TestInitReinstallsMissingExtensionClone simulates a re-cloned workspace: the
// extension is recorded in .cg.json but its machine-shared clone is gone.
// `cg init --force` must re-clone it and re-apply its contributions.
func TestInitReinstallsMissingExtensionClone(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	cfgHome := t.TempDir()
	ws := newWorkspace(t)
	if err := os.WriteFile(filepath.Join(ws, "CLAUDE.md"), []byte("# CLAUDE.md\n\nuser\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := makeExtRepo(t, allContribManifest)
	if _, err := runExtCfg(t, cfgHome, ws, "install", repo); err != nil {
		t.Fatalf("install: %v", err)
	}

	// Simulate a fresh machine: the workspace's .cg.json still lists the
	// extension, but the whole store is gone. (A copied note the user deleted
	// is the user's change and is not recreated; see the ownership tests.)
	tree := sourceFor(t, ws, "full")
	if err := os.RemoveAll(filepath.Join(cfgHome, "consigliere", "extensions")); err != nil {
		t.Fatal(err)
	}

	// `cg init --force` (same config home + cwd) re-installs the missing clone.
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Chdir(ws)
	forceInit = true
	t.Cleanup(func() { forceInit = false })
	rootCmd.SetArgs([]string{"init", "--force"})
	rootCmd.SetOut(new(bytes.Buffer))
	rootCmd.SetErr(new(bytes.Buffer))
	if err := rootCmd.Execute(); err != nil {
		t.Fatalf("init --force: %v", err)
	}

	// Restored at the recorded commit, not at whatever upstream holds now.
	mustExist(t, tree)
	if got := sourceFor(t, ws, "full"); got != tree {
		t.Errorf("re-installed at %s, want the recorded %s", got, tree)
	}
	mustExist(t, filepath.Join(ws, "notes", "full-guide.md"))
	// The extension entry must survive the .cg.json rewrite.
	cfg, _ := workspace.Detect(ws)
	if len(cfg.Extensions) != 1 || cfg.Extensions[0].Name != "full" {
		t.Errorf("extensions[] should be preserved across init --force: %+v", cfg.Extensions)
	}
}

// jsonPath escapes the backslashes of a Windows path for a JSON string literal.
func jsonPath(p string) string {
	return strings.ReplaceAll(p, `\`, `\\`)
}

// cg extension list hides credentials in a recorded repo, in text
// and --json.
func TestExtListRedactsRepoCredentials(t *testing.T) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	ws := newWorkspace(t)
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Extensions = append(cfg.Extensions, workspace.ExtensionRef{Name: "p", Version: "0.1.0", Source: "direct",
		Repo: gitx.NewRepo("https://user:s3cr3t@example.com/p.git")},
		workspace.ExtensionRef{Name: "q", Version: "0.1.0", Source: "direct", Repo: gitx.NewRepo("x::user:s3cr3t@example.com/q")},
		workspace.ExtensionRef{Name: "r", Version: "0.1.0", Source: "direct", Repo: gitx.NewRepo("https:///user:s3cr3t@example.com/r")})
	if err := cfg.Save(ws); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"list"}, {"list", "--json"}} {
		out, err := runExtCfg(t, cfgHome, ws, args...)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, "s3cr3t") || !strings.Contains(out, "https://***@example.com/p.git") ||
			!strings.Contains(out, "x::***") || strings.Contains(out, "example.com/q") {
			t.Errorf("%v output %q", args, out)
		}
	}
}

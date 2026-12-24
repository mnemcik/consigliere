package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// Extension "a" with b-x.sh and "a-b" with x.sh install to the same paths.
const (
	sharedWrapper = ".claude/hooks/a-b-x.sh"
	sharedScript  = ".cg/git-hooks/post-commit.d/a-b-x.sh"
)

// hooksManifest is a manifest for extension name with each file as a hook
// wrapper, for event, and as a post-commit script.
func hooksManifest(name, version, event string, files ...string) string {
	hooks, scripts := make([]string, 0, len(files)), make([]string, 0, len(files))
	for _, f := range files {
		hooks = append(hooks, fmt.Sprintf(`{ "event": %q, "wrapper": "hooks/%s", "command": "cg-%s run" }`, event, f, name))
		scripts = append(scripts, fmt.Sprintf(`{ "hook": "post-commit", "script": "git-hooks/%s" }`, f))
	}
	return fmt.Sprintf(`{ "manifest": 1, "name": %q, "version": %q, "description": "ships hooks",
  "contributes": { "hooks": [%s], "git-hooks": [%s] } }`, name, version, strings.Join(hooks, ", "), strings.Join(scripts, ", "))
}

// hooksRepo is makeExtRepo for hooksManifest, with git-hook scripts that name
// the extension, so the two extensions' files differ.
func hooksRepo(t *testing.T, name, event string, files ...string) string {
	t.Helper()
	repo := makeExtRepo(t, hooksManifest(name, "1.0.0", event, files...))
	for _, f := range files {
		commitFile(t, repo, "git-hooks/"+f, "#!/bin/sh\n# "+name+"\n")
	}
	return repo
}

// updateHooksRepo releases version 1.1.0 of name with files.
func updateHooksRepo(t *testing.T, repo, name, event string, files ...string) {
	t.Helper()
	for _, f := range files {
		commitFile(t, repo, "hooks/"+f, "#!/usr/bin/env bash\n# 1.1.0\nexec cg-"+name+" run \"$@\"\n")
		commitFile(t, repo, "git-hooks/"+f, "#!/bin/sh\n# "+name+"\n# 1.1.0\n")
	}
	updateExtRepo(t, repo, hooksManifest(name, "1.1.0", event, files...), "")
}

func mustRunExt(t *testing.T, cfgHome, ws string, args ...string) string {
	t.Helper()
	out, err := runExtCfg(t, cfgHome, ws, args...)
	if err != nil {
		t.Fatalf("cg extension %v: %v\n%s", args, err, out)
	}
	return out
}

func readWS(t *testing.T, ws, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(ws, filepath.FromSlash(rel))) //nolint:gosec // a test's own temp workspace
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// assertOwnedByAB checks that the shared wrapper and script are a-b's, and that
// the wrapper is registered once, for a-b's event.
func assertOwnedByAB(t *testing.T, ws string) {
	t.Helper()
	const owner, event = "a-b", "SessionStart"
	if got := readWS(t, ws, sharedWrapper); !strings.Contains(got, "exec cg-"+owner+" run") {
		t.Errorf("%s isn't %s's:\n%s", sharedWrapper, owner, got)
	}
	if got := readWS(t, ws, sharedScript); !strings.Contains(got, "# "+owner+"\n") {
		t.Errorf("%s isn't %s's:\n%s", sharedScript, owner, got)
	}
	settings := readWS(t, ws, ".claude/settings.json")
	if strings.Count(settings, sharedWrapper) != 1 || !strings.Contains(settings, `"`+event+`"`) {
		t.Errorf("want one registration of %s, for %s:\n%s", sharedWrapper, event, settings)
	}
}

// collidingWorkspace is a git workspace in which a and a-b share their hook
// paths, as an older cg left it: installed in the given order, the second over
// the first. a also ships own.sh, which only it has.
func collidingWorkspace(t *testing.T, cfgHome string, order ...string) (ws string, repos map[string]string) {
	t.Helper()
	ws = hooksWorkspace(t)
	repos = map[string]string{
		"a":   hooksRepo(t, "a", "Stop", "b-x.sh", "own.sh"),
		"a-b": hooksRepo(t, "a-b", "SessionStart", "x.sh"),
	}
	mustRunExt(t, cfgHome, ws, "install", repos[order[0]])
	// Hide the first from the second install, which would refuse.
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	first := *findRef(cfg.Extensions, order[0])
	cfg.RemoveExtension(order[0])
	if err := cfg.Save(ws); err != nil {
		t.Fatal(err)
	}
	mustRunExt(t, cfgHome, ws, "install", repos[order[1]])
	cfg, err = workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Extensions = append([]workspace.ExtensionRef{first}, cfg.Extensions...)
	if err := cfg.Save(ws); err != nil {
		t.Fatal(err)
	}
	return ws, repos
}

func hooksWorkspace(t *testing.T) string {
	t.Helper()
	ws := newWorkspace(t)
	if _, err := gitx.Run(context.Background(), ws, "init", "--quiet"); err != nil {
		t.Fatal(err)
	}
	return ws
}

func breakLedger(t *testing.T, ws, name string) {
	t.Helper()
	if err := os.WriteFile(extension.LedgerPath(ws, name), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// #415 C1, C2, C3: the second extension with a hook path is refused, whichever
// it is and also with --force, with every conflict listed and nothing changed.
func TestInstallRefusesASharedHookPath(t *testing.T) {
	requireGit(t)
	want := "extension hooks conflict, so no extension was applied:\n" +
		"  " + sharedScript + ` is installed by both "a" and "a-b"; remove one of them, or have its author rename the file` + "\n" +
		"  " + sharedWrapper + ` is installed by both "a" and "a-b"; remove one of them, or have its author rename the file`
	for _, order := range [][]string{{"a", "a-b"}, {"a-b", "a"}} {
		for _, force := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s then %s, force %v", order[0], order[1], force), func(t *testing.T) {
				cfgHome, ws := t.TempDir(), newWorkspace(t)
				repos := map[string]string{"a": hooksRepo(t, "a", "Stop", "b-x.sh"), "a-b": hooksRepo(t, "a-b", "SessionStart", "x.sh")}
				mustRunExt(t, cfgHome, ws, "install", repos[order[0]])
				before := snapshotDir(t, ws)
				args := []string{"install", repos[order[1]]}
				if force {
					args = append(args, "--force")
				}
				out, err := runExtCfg(t, cfgHome, ws, args...)
				if err == nil || err.Error() != want {
					t.Errorf("error = %v\nwant %s\n%s", err, want, out)
				}
				assertUnchanged(t, ws, before)
			})
		}
	}
}

// #415 C3: two extensions shipping the same content at one path still conflict.
func TestInstallRefusesASharedHookPathWithIdenticalContent(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), newWorkspace(t)
	const body = "#!/bin/sh\nexit 0\n"
	a, ab := hooksRepo(t, "a", "Stop", "b-x.sh"), hooksRepo(t, "a-b", "Stop", "x.sh")
	for _, d := range []string{"hooks/", "git-hooks/"} {
		commitFile(t, a, d+"b-x.sh", body)
		commitFile(t, ab, d+"x.sh", body)
	}
	mustRunExt(t, cfgHome, ws, "install", a)
	before := snapshotDir(t, ws)
	out, err := runExtCfg(t, cfgHome, ws, "install", ab)
	wantConflict(t, err, out, sharedWrapper, sharedScript)
	assertUnchanged(t, ws, before)
}

// #415 C2: a ledger that can't be read counts as having the path; the error
// names it instead of advising to remove an extension.
func TestInstallRefusesAHookPathOfAnUnreadableLedger(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), newWorkspace(t)
	mustRunExt(t, cfgHome, ws, "install", hooksRepo(t, "a", "Stop", "own.sh"))
	breakLedger(t, ws, "a")
	before := snapshotDir(t, ws)
	out, err := runExtCfg(t, cfgHome, ws, "install", hooksRepo(t, "a-b", "SessionStart", "x.sh"))
	wantConflict(t, err, out, sharedWrapper, `"a" and "a-b"`, ".cg/ext/a.json can't be read")
	if strings.Contains(err.Error(), "remove one of them") {
		t.Errorf("error gives the advice for a readable ledger: %v", err)
	}
	assertUnchanged(t, ws, before)
	// An extension that can't have a's paths installs.
	mustRunExt(t, cfgHome, ws, "install", hooksRepo(t, "c", "Stop", "x.sh"))
}

// #415 C1, C2: an update that brings in another extension's path is refused
// before any target is applied, with a hint only when the other one isn't
// updated.
func TestUpdateRefusesASharedHookPath(t *testing.T) {
	requireGit(t)
	const hint = `; if a newer version of "a" drops the file, update it first`
	for _, args := range [][]string{{"update", "a-b"}, {"update"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			cfgHome, ws := t.TempDir(), newWorkspace(t)
			a := hooksRepo(t, "a", "Stop", "b-x.sh")
			ab := hooksRepo(t, "a-b", "SessionStart", "y.sh")
			mustRunExt(t, cfgHome, ws, "install", a)
			mustRunExt(t, cfgHome, ws, "install", ab)
			commitFile(t, a, "hooks/b-x.sh", "#!/bin/sh\n# changed\n") // a partial apply would show
			updateHooksRepo(t, ab, "a-b", "SessionStart", "x.sh")
			before := snapshotDir(t, ws)
			out, err := runExtCfg(t, cfgHome, ws, args...)
			wantConflict(t, err, out, sharedWrapper, sharedScript, `"a" and "a-b"`)
			if got, want := strings.Contains(err.Error(), hint), len(args) == 2; got != want {
				t.Errorf("hint shown = %v, want %v: %v", got, want, err)
			}
			assertUnchanged(t, ws, before)
		})
	}
}

// #415 C1: cg init refuses to restore an extension whose hook path another one
// has, whether that one is restored too or present.
func TestInitRefusesASharedHookPath(t *testing.T) {
	requireGit(t)
	for _, missing := range [][]string{{"a", "a-b"}, {"a"}, {"a-b"}} {
		t.Run("missing "+strings.Join(missing, " and "), func(t *testing.T) {
			cfgHome := t.TempDir()
			ws, _ := collidingWorkspace(t, cfgHome, "a", "a-b")
			for _, n := range missing {
				removeTree(t, ws, n)
			}
			out, err := runInitForce(t, cfgHome, ws)
			wantConflict(t, err, out, sharedWrapper, sharedScript, `"a" and "a-b"`)
			assertOwnedByAB(t, ws)
			cfg, _ := workspace.Detect(ws)
			for _, n := range missing {
				if _, serr := os.Stat(extension.SourceRoot(findRef(cfg.Extensions, n))); !os.IsNotExist(serr) {
					t.Errorf("%s's tree left behind by the refused init (%v)", n, serr)
				}
			}
		})
	}
}

// #415 C4: what isn't a conflict goes through.
func TestSharedHookPathNotRefused(t *testing.T) {
	requireGit(t)
	t.Run("prefixed names, own paths", func(t *testing.T) {
		cfgHome, ws := t.TempDir(), newWorkspace(t)
		a, ab := hooksRepo(t, "a", "Stop", "x.sh"), hooksRepo(t, "a-b", "SessionStart", "x.sh")
		for _, args := range [][]string{{"install", a}, {"install", ab}, {"install", a}, {"update", "a-b"}, {"update"}} {
			if out := mustRunExt(t, cfgHome, ws, args...); strings.Contains(out, "kept ") {
				t.Errorf("%v kept a file:\n%s", args, out)
			}
		}
		assertOwnedByAB(t, ws)
	})
	t.Run("two installed ones conflict", func(t *testing.T) {
		cfgHome := t.TempDir()
		ws, _ := collidingWorkspace(t, cfgHome, "a", "a-b")
		mustRunExt(t, cfgHome, ws, "install", hooksRepo(t, "c", "Stop", "x.sh"))
		mustRunExt(t, cfgHome, ws, "update", "c")
	})
}

// #415 C5: a file name moving between two extensions in one update ends up as
// the gaining extension's, whichever .cg.json lists first.
func TestUpdateMovesAHookPathBetweenExtensions(t *testing.T) {
	requireGit(t)
	for _, order := range [][]string{{"a", "a-b"}, {"a-b", "a"}} {
		t.Run(strings.Join(order, " then "), func(t *testing.T) {
			cfgHome, ws := t.TempDir(), newWorkspace(t)
			repos := map[string]string{"a": hooksRepo(t, "a", "Stop", "b-x.sh"), "a-b": hooksRepo(t, "a-b", "SessionStart", "y.sh")}
			for _, n := range order {
				mustRunExt(t, cfgHome, ws, "install", repos[n])
			}
			updateHooksRepo(t, repos["a"], "a", "Stop", "own.sh")
			updateHooksRepo(t, repos["a-b"], "a-b", "SessionStart", "x.sh")
			if out := mustRunExt(t, cfgHome, ws, "update"); strings.Contains(out, "kept ") {
				t.Errorf("update reports a kept file:\n%s", out)
			}
			assertOwnedByAB(t, ws)
		})
	}
}

// #415 K1, K2, K3: removing one of two extensions that share a path keeps the
// file and registration, says how to restore the other's version, and that
// update leaves the workspace as a fresh install of the other would.
func TestRemoveKeepsASharedHookPath(t *testing.T) {
	requireGit(t)
	for _, order := range [][]string{{"a", "a-b"}, {"a-b", "a"}} {
		t.Run(strings.Join(order, " then "), func(t *testing.T) {
			cfgHome := t.TempDir()
			ws, repos := collidingWorkspace(t, cfgHome, order...)
			shared := map[string]string{sharedWrapper: readWS(t, ws, sharedWrapper), sharedScript: readWS(t, ws, sharedScript)}
			out := mustRunExt(t, cfgHome, ws, "remove", "a")
			for p, body := range shared {
				if got := readWS(t, ws, p); got != body {
					t.Errorf("%s changed:\n%s", p, got)
				}
				if !strings.Contains(out, "kept "+p+`: extension "a-b" has it too`) {
					t.Errorf("output doesn't report %s:\n%s", p, out)
				}
			}
			if !strings.Contains(out, "run `cg extension update a-b`") {
				t.Errorf("output doesn't say how to restore a-b's version:\n%s", out)
			}
			settings := readWS(t, ws, ".claude/settings.json")
			if strings.Count(settings, sharedWrapper) != 1 {
				t.Errorf("shared registration not kept:\n%s", settings)
			}
			if _, err := os.Stat(filepath.Join(ws, ".claude", "hooks", "a-own.sh")); !os.IsNotExist(err) || strings.Contains(settings, "a-own.sh") {
				t.Errorf("a's own hook is still there (%v):\n%s", err, settings)
			}

			mustRunExt(t, cfgHome, ws, "update", "a-b")
			fresh := hooksWorkspace(t)
			mustRunExt(t, cfgHome, fresh, "install", repos["a-b"])
			for _, p := range []string{sharedWrapper, sharedScript, ".claude/settings.json", ".cg/ext/a-b.json", ".git/cg-hooks.allow"} {
				got, want := readWS(t, ws, p), readWS(t, fresh, p)
				if strings.HasSuffix(p, ".allow") { // its first line names the workspace
					_, got, _ = strings.Cut(got, "\n")
					_, want, _ = strings.Cut(want, "\n")
				}
				if got != want {
					t.Errorf("%s differs from a fresh install:\n%s\n---\n%s", p, got, want)
				}
			}
			if _, err := os.Stat(filepath.Join(ws, ".cg", "git-hooks", "post-commit.d", "a-own.sh")); !os.IsNotExist(err) {
				t.Errorf("a's own script is still there (%v)", err)
			}
		})
	}
}

// #415 K1, K2: a version that drops a shared file keeps it for the other
// extension too.
func TestUpdateKeepsADroppedSharedHookPath(t *testing.T) {
	requireGit(t)
	cfgHome := t.TempDir()
	ws, repos := collidingWorkspace(t, cfgHome, "a", "a-b")
	updateHooksRepo(t, repos["a"], "a", "Stop", "own.sh")
	out := mustRunExt(t, cfgHome, ws, "update", "a")
	if !strings.Contains(out, "kept "+sharedWrapper) || !strings.Contains(out, "run `cg extension update a-b`") {
		t.Errorf("output = %s", out)
	}
	assertOwnedByAB(t, ws)
}

// #415 K2: when the other extension's ledger can't be read, its possible paths
// are kept, and the message asks to restore the ledger first.
func TestRemoveKeepsHookPathsOfAnUnreadableLedger(t *testing.T) {
	requireGit(t)
	cfgHome := t.TempDir()
	ws, _ := collidingWorkspace(t, cfgHome, "a", "a-b")
	breakLedger(t, ws, "a-b")
	out := mustRunExt(t, cfgHome, ws, "remove", "a")
	if !strings.Contains(out, `extension "a-b" may have it too`) ||
		!strings.Contains(out, "restore .cg/ext/a-b.json, which can't be read (for example from git), then run `cg extension update a-b`") {
		t.Errorf("output = %s", out)
	}
	assertOwnedByAB(t, ws)
}

// #415 K2: when the extension with the unreadable ledger never had the path,
// the message says how to get rid of the file, which nothing records any more.
func TestRemoveSaysHowToDeleteAHookNobodyRecords(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), newWorkspace(t)
	mustRunExt(t, cfgHome, ws, "install", hooksRepo(t, "a", "Stop", "own.sh"))
	mustRunExt(t, cfgHome, ws, "install", hooksRepo(t, "a-b", "SessionStart", "x.sh"))
	breakLedger(t, ws, "a")
	out := mustRunExt(t, cfgHome, ws, "remove", "a-b")
	const wrapperFix = `if "a" doesn't ship the file, delete it and its entries in .claude/settings.json, or it stays active`
	if !strings.Contains(out, "kept "+sharedWrapper) || strings.Count(out, wrapperFix) != 1 {
		t.Errorf("wrapper: output = %s", out)
	}
	if !strings.Contains(out, "kept "+sharedScript) || !strings.Contains(out, `if "a" doesn't ship the file, delete it`+"\n") {
		t.Errorf("git-hook script: output = %s", out)
	}
}

// #415 C1: .cg.json lists one name twice, from two repos. An update applies
// both, so a conflict of either refuses it.
func TestUpdateChecksBothEntriesOfOneName(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), newWorkspace(t)
	mustRunExt(t, cfgHome, ws, "install", hooksRepo(t, "a-b", "SessionStart", "x.sh"))
	mustRunExt(t, cfgHome, ws, "install", hooksRepo(t, "a", "Stop", "own.sh"))
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	other := newWorkspace(t)
	mustRunExt(t, cfgHome, other, "install", hooksRepo(t, "a", "Stop", "b-x.sh"))
	otherCfg, err := workspace.Detect(other)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Extensions = append([]workspace.ExtensionRef{otherCfg.Extensions[0]}, cfg.Extensions...)
	if err := cfg.Save(ws); err != nil {
		t.Fatal(err)
	}
	before := snapshotDir(t, ws)
	out, err := runExtCfg(t, cfgHome, ws, "update")
	wantConflict(t, err, out, sharedWrapper, `"a" and "a-b"`)
	assertUnchanged(t, ws, before)
}

// pinToHead records the head of each named extension's repo in .cg.json, as a
// pulled .cg.json would: a commit this machine hasn't fetched.
func pinToHead(t *testing.T, ws string, repos map[string]string, names ...string) {
	t.Helper()
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		commit, err := gitx.Run(context.Background(), repos[n], "rev-parse", "HEAD")
		if err != nil {
			t.Fatal(err)
		}
		findRef(cfg.Extensions, n).Commit = strings.TrimSpace(commit)
	}
	if err := cfg.Save(ws); err != nil {
		t.Fatal(err)
	}
}

// #415 K1, K2: cg init restoring a version that no longer ships a path its
// ledger records keeps the path for the other extension, and says so.
func TestInitKeepsADroppedSharedHookPath(t *testing.T) {
	requireGit(t)
	cfgHome := t.TempDir()
	ws, repos := collidingWorkspace(t, cfgHome, "a", "a-b")
	updateHooksRepo(t, repos["a"], "a", "Stop", "own.sh")
	pinToHead(t, ws, repos, "a")
	out, err := runInitForce(t, cfgHome, ws)
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if !strings.Contains(out, "kept "+sharedWrapper) {
		t.Errorf("init doesn't report the kept file:\n%s", out)
	}
	assertOwnedByAB(t, ws)
}

// releaseConflictingNote releases a-b 1.1.0 with a note where ws has its own, so
// that applying it fails after the run's checks passed.
func releaseConflictingNote(t *testing.T, ws, repo string) {
	t.Helper()
	manifest := strings.Replace(hooksManifest("a-b", "1.1.0", "SessionStart", "x.sh"), `"contributes": {`,
		`"contributes": { "notes": [{ "src": "notes/n.md", "dest": "notes/n.md" }],`, 1)
	commitFile(t, repo, "notes/n.md", "a-b's note\n")
	updateExtRepo(t, repo, manifest, "")
	if err := os.MkdirAll(filepath.Join(ws, "notes"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "notes", "n.md"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// failConfigSave makes ws's .cg.json read-only, so saving it fails.
func failConfigSave(t *testing.T, ws string) {
	t.Helper()
	cfgFile := filepath.Join(ws, workspace.ConfigFile)
	if err := os.Chmod(cfgFile, 0o444); err != nil { //nolint:gosec // read-only on purpose
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(cfgFile, 0o644) }) //nolint:gosec // a test's own file
}

func assertKeptReported(t *testing.T, out string, err error) {
	t.Helper()
	if err == nil {
		t.Fatalf("the run succeeded:\n%s", out)
	}
	if strings.Count(out, "kept "+sharedWrapper) != 1 || !strings.Contains(out, "run `cg extension update a-b`") {
		t.Errorf("want the kept file reported once:\n%s", out)
	}
}

// assertNothingKept checks a run that couldn't save .cg.json: it is undone, so
// there is no kept file to report (#440 C6).
func assertNothingKept(t *testing.T, ws string, before map[string]string, out string, err error) {
	t.Helper()
	wantRefused(t, ws, before, err, out, workspace.ConfigFile)
	if strings.Contains(out, "kept ") {
		t.Errorf("reports a kept file:\n%s", out)
	}
}

// #415 K2: a run that keeps a file for an extension it was to apply next, and
// then fails before that, reports the file after all, wherever it fails.
func TestStoppedRunReportsAKeptHook(t *testing.T) {
	requireGit(t)
	t.Run("update, applying fails", func(t *testing.T) {
		cfgHome := t.TempDir()
		ws, repos := collidingWorkspace(t, cfgHome, "a", "a-b")
		updateHooksRepo(t, repos["a"], "a", "Stop", "own.sh")
		releaseConflictingNote(t, ws, repos["a-b"])
		out, err := runExtCfg(t, cfgHome, ws, "update")
		assertKeptReported(t, out, err)
	})
	t.Run("update, saving .cg.json fails", func(t *testing.T) {
		cfgHome := t.TempDir()
		ws, repos := collidingWorkspace(t, cfgHome, "a", "a-b")
		updateHooksRepo(t, repos["a"], "a", "Stop", "own.sh")
		failConfigSave(t, ws)
		before := snapshotDir(t, ws)
		out, err := runExtCfg(t, cfgHome, ws, "update")
		assertNothingKept(t, ws, before, out, err)
	})
	t.Run("install, saving .cg.json fails", func(t *testing.T) {
		cfgHome := t.TempDir()
		ws, repos := collidingWorkspace(t, cfgHome, "a", "a-b")
		updateHooksRepo(t, repos["a"], "a", "Stop", "own.sh")
		failConfigSave(t, ws)
		before := snapshotDir(t, ws)
		out, err := runExtCfg(t, cfgHome, ws, "install", repos["a"])
		assertNothingKept(t, ws, before, out, err)
	})
	t.Run("init", func(t *testing.T) {
		cfgHome := t.TempDir()
		ws, repos := collidingWorkspace(t, cfgHome, "a", "a-b")
		updateHooksRepo(t, repos["a"], "a", "Stop", "own.sh")
		releaseConflictingNote(t, ws, repos["a-b"])
		pinToHead(t, ws, repos, "a", "a-b")
		out, err := runInitForce(t, cfgHome, ws)
		assertKeptReported(t, out, err)
	})
}

// #415 K2: a failed run reports only what still waits: not a file whose other
// extension was applied, before or after the file was kept.
func TestKeptFilesReportFinish(t *testing.T) {
	kept := []extension.KeptFile{{Path: sharedWrapper, Other: "a-b"}}
	run := []*extension.Manifest{{Name: "a"}, {Name: "a-b"}}
	failed := errors.New("stopped")
	for _, tc := range []struct {
		name  string
		apply []string
		err   error
		want  int
	}{
		{"other not applied", []string{"a"}, failed, 1},
		{"other applied before", []string{"a-b", "a"}, failed, 0},
		{"other applied after", []string{"a", "a-b"}, failed, 0},
		{"run succeeded", []string{"a"}, nil, 0},
	} {
		var b strings.Builder
		r := newKeptFilesReport(&b, t.TempDir(), run)
		for _, n := range tc.apply {
			if n == "a" {
				r.add(n, kept)
			} else {
				r.add(n, nil)
			}
		}
		r.finish(tc.err)
		if got := strings.Count(b.String(), "kept "); got != tc.want {
			t.Errorf("%s: %d lines, want %d:\n%s", tc.name, got, tc.want, b.String())
		}
	}
}

// A name starting with "-" would be read as an option, so no command is given.
func TestKeptFilesReportGivesNoCommandForADashName(t *testing.T) {
	var b strings.Builder
	newKeptFilesReport(&b, t.TempDir(), nil).add("a", []extension.KeptFile{{Path: ".claude/hooks/-b-x.sh", Other: "-b"}})
	if got := b.String(); strings.Contains(got, "`") || !strings.Contains(got, "no command is given") {
		t.Errorf("report = %s", got)
	}
}

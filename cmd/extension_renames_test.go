package cmd

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// ignoresCase reports whether the file system at dir takes names that differ only
// by case as one.
func ignoresCase(t *testing.T, dir string) bool {
	t.Helper()
	p := filepath.Join(dir, "case-probe")
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := os.Stat(filepath.Join(dir, "CASE-PROBE"))
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	return err == nil
}

// namesIn are the names in the workspace folder rel, as they are on disk.
func namesIn(t *testing.T, ws, rel string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(ws, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Name()
	}
	return out
}

func commitWS(t *testing.T, ws string) {
	t.Helper()
	for _, args := range [][]string{{"config", "user.email", "t@example.com"}, {"config", "user.name", "test"}, {"add", "-A"}, {"commit", "--quiet", "-m", "ws"}} {
		if _, err := gitx.Run(context.Background(), ws, args...); err != nil {
			t.Fatal(err)
		}
	}
}

// caseManifest is extension demo with a hook, a git hook and a note, each named
// base in the folder dir of the source.
func caseManifest(version, dir, base string, extra ...string) string {
	hook := fmt.Sprintf(`{ "event": "Stop", "wrapper": "%s/hooks/%s.sh", "command": "cg-demo run" }`, dir, base)
	return fmt.Sprintf(`{ "manifest": 1, "name": "demo", "version": %q, "description": "d", "contributes": {
  "hooks": [%s], "git-hooks": [{ "hook": "post-commit", "script": "%s/git/%s.sh" }],
  "notes": [{ "src": "%s/n.md", "dest": "notes/%s.md" }] } }`, version, strings.Join(append([]string{hook}, extra...), ", "), dir, base, dir, base)
}

const (
	caseWrapper = ".claude/hooks/demo-guard.sh"
	caseScript  = ".cg/git-hooks/post-commit.d/demo-guard.sh"
	caseNote    = "notes/guard.md"
)

// #414 A3, A4: an update that renames files only by case leaves each hook
// installed, registered once and approved, under its new name, and says how to
// rename the ones git tracks.
func TestUpdateRenamesByCase(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), hooksWorkspace(t)
	repo := makeExtRepo(t, caseManifest("1.0.0", "v1", "Guard"))
	mustRunExt(t, cfgHome, ws, "install", repo)
	oneFile := ignoresCase(t, ws)
	commitWS(t, ws)
	releaseExtRepo(t, repo, caseManifest("1.1.0", "v2", "guard"))
	out := mustRunExt(t, cfgHome, ws, "update")
	for _, f := range []string{caseWrapper, caseScript, caseNote} {
		if got := namesIn(t, ws, path.Dir(f)); !slices.Equal(got, []string{path.Base(f)}) {
			t.Errorf("in %s: %v", path.Dir(f), got)
		}
		old := path.Join(path.Dir(f), strings.Replace(path.Base(f), "guard", "Guard", 1))
		if hint := fmt.Sprintf("`git mv --force -- %q %q`", old, f); strings.Contains(out, hint) != oneFile {
			t.Errorf("hint %s: want %v in\n%s", hint, oneFile, out)
		}
	}
	settings := readWS(t, ws, ".claude/settings.json")
	if strings.Count(settings, caseWrapper) != 1 || strings.Contains(settings, "Guard") {
		t.Errorf("registrations:\n%s", settings)
	}
	if strings.Contains(out, "will not run") {
		t.Errorf("the git hook isn't approved:\n%s", out)
	}
	// Nothing left to rename, so nothing is said.
	if out := mustRunExt(t, cfgHome, ws, "update"); strings.Contains(out, "git mv") {
		t.Errorf("second update:\n%s", out)
	}
}

// #414 A4: after a clone in which git kept the old names, cg init gives the files
// the recorded ones.
func TestInitFixesNamesOnDisk(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), hooksWorkspace(t)
	if !ignoresCase(t, ws) {
		t.Skip("case-sensitive file system: the two names are different files")
	}
	repo := makeExtRepo(t, caseManifest("1.0.0", "v1", "guard"))
	mustRunExt(t, cfgHome, ws, "install", repo)
	for _, f := range []string{caseWrapper, caseScript, caseNote} {
		p := filepath.Join(ws, filepath.FromSlash(f))
		if err := os.Rename(p, filepath.Join(filepath.Dir(p), strings.Replace(filepath.Base(p), "guard", "Guard", 1))); err != nil {
			t.Fatal(err)
		}
	}
	commitWS(t, ws)
	removeTree(t, ws, "demo")
	out, err := runInitForce(t, cfgHome, ws)
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	for _, f := range []string{caseWrapper, caseScript, caseNote} {
		if got := namesIn(t, ws, path.Dir(f)); !slices.Contains(got, path.Base(f)) {
			t.Errorf("in %s: %v", path.Dir(f), got)
		}
	}
	if strings.Count(out, "git mv --force") != 3 {
		t.Errorf("want 3 hints:\n%s", out)
	}
}

// #414 A4: an update that fails after the rename leaves the workspace as it was.
func TestFailedUpdateKeepsTheOldNames(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), hooksWorkspace(t)
	repo := makeExtRepo(t, caseManifest("1.0.0", "v1", "Guard"))
	mustRunExt(t, cfgHome, ws, "install", repo)
	before := snapshotDir(t, ws)
	releaseExtRepo(t, repo, caseManifest("1.1.0", "v2", "guard", `{ "event": "Stop", "wrapper": "v2/hooks/gone.sh", "command": "cg-demo run" }`))
	for _, args := range [][]string{{"rm", "--quiet", "v2/hooks/gone.sh"}, {"commit", "--quiet", "-m", "gone"}} {
		if _, err := gitx.Run(context.Background(), repo, args...); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := runExtCfg(t, cfgHome, ws, "update"); err == nil {
		t.Fatalf("no error for the missing wrapper:\n%s", out)
	}
	assertUnchanged(t, ws, before)
}

// #414 A2: a hook path that differs by case from one of another extension is
// refused on every system, also with --force.
func TestInstallRefusesASharedHookPathInAnotherCase(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), hooksWorkspace(t)
	mustRunExt(t, cfgHome, ws, "install", hooksRepo(t, "a-b", "SessionStart", "x.sh"))
	before := snapshotDir(t, ws)
	repo := hooksRepo(t, "a", "Stop", "b-X.sh")
	for _, args := range [][]string{{"install", repo}, {"install", repo, "--force"}} {
		out, err := runExtCfg(t, cfgHome, ws, args...)
		if err == nil || !strings.Contains(err.Error(), `.claude/hooks/a-b-X.sh is installed by both "a" and "a-b"`) {
			t.Errorf("%v: %v\n%s", args, err, out)
		}
		assertUnchanged(t, ws, before)
	}
}

// #414 A2 with #415 C5: a hook that moves to another extension under a name in
// another case ends up under the new one, approved, in either order.
func TestUpdateMovesAHookPathInAnotherCase(t *testing.T) {
	requireGit(t)
	for _, order := range [][]string{{"a", "a-b"}, {"a-b", "a"}} {
		t.Run(order[0]+" first", func(t *testing.T) {
			cfgHome, ws := t.TempDir(), hooksWorkspace(t)
			repos := map[string]string{
				"a":   hooksRepo(t, "a", "Stop", "own.sh"),
				"a-b": hooksRepo(t, "a-b", "SessionStart", "X.sh"),
			}
			for _, name := range order {
				mustRunExt(t, cfgHome, ws, "install", repos[name])
			}
			updateHooksRepo(t, repos["a"], "a", "Stop", "b-x.sh")
			updateHooksRepo(t, repos["a-b"], "a-b", "SessionStart", "y.sh")
			out := mustRunExt(t, cfgHome, ws, "update")
			for _, f := range []string{sharedWrapper, sharedScript} {
				if got := namesIn(t, ws, path.Dir(f)); !slices.Equal(got, []string{"a-b-x.sh", "a-b-y.sh"}) {
					t.Errorf("in %s: %v", path.Dir(f), got)
				}
			}
			if strings.Contains(out, "will not run") {
				t.Errorf("not approved:\n%s", out)
			}
			if settings := readWS(t, ws, ".claude/settings.json"); strings.Count(settings, sharedWrapper) != 1 || strings.Contains(settings, "a-b-X.sh") {
				t.Errorf("registrations:\n%s", settings)
			}
		})
	}
}

// #414 B5: two extensions from an older cg whose hook paths differ only by case
// keep working, and one can be removed without the other's files.
func TestInstalledSharedHookPathInAnotherCase(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), hooksWorkspace(t)
	mustRunExt(t, cfgHome, ws, "install", hooksRepo(t, "a-b", "SessionStart", "x.sh"))
	repo := hooksRepo(t, "a", "Stop", "own.sh")
	mustRunExt(t, cfgHome, ws, "install", repo)
	// What an older cg would have installed: a's files under the other case.
	const wrapper, script = ".claude/hooks/a-b-X.sh", ".cg/git-hooks/post-commit.d/a-b-X.sh"
	oneFile := ignoresCase(t, ws)
	l := ledgerOf(t, ws, "a")
	l.Hooks, l.GitHooks = []extension.LedgerHook{{Event: "Stop", Wrapper: wrapper}}, []string{script}
	if err := l.Save(ws); err != nil {
		t.Fatal(err)
	}
	for old, now := range map[string]string{".claude/hooks/a-own.sh": wrapper, ".cg/git-hooks/post-commit.d/a-own.sh": script} {
		from := filepath.Join(ws, filepath.FromSlash(old))
		var err error
		if oneFile {
			err = os.Remove(from)
		} else {
			err = os.Rename(from, filepath.Join(ws, filepath.FromSlash(now)))
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	p := filepath.Join(ws, ".claude", "settings.json")
	settings := strings.ReplaceAll(readWS(t, ws, ".claude/settings.json"), "a-own.sh", "a-b-X.sh")
	if err := os.WriteFile(p, []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	if trusted, err := extension.TrustedGitHookScripts(context.Background(), ws, cfg.Extensions); err != nil || trusted[sharedScript] == "" {
		t.Errorf("a-b's git hook isn't approved: %v", trusted)
	}
	mustRunExt(t, cfgHome, ws, "remove", "a")
	for _, f := range []string{sharedWrapper, sharedScript} {
		if got := namesIn(t, ws, path.Dir(f)); !slices.Equal(got, []string{path.Base(f)}) {
			t.Errorf("in %s: %v", path.Dir(f), got)
		}
	}
	if settings := readWS(t, ws, ".claude/settings.json"); strings.Count(settings, sharedWrapper) != 1 || strings.Contains(settings, "a-b-X.sh") {
		t.Errorf("registrations:\n%s", settings)
	}
}

// #414 B5: an extension from an older cg that has one file twice keeps working and
// can be removed, but isn't updated, or restored on a new machine.
func TestInstalledExtensionWithOneFileTwice(t *testing.T) {
	requireGit(t)
	cfgHome, ws := t.TempDir(), hooksWorkspace(t)
	repo := makeExtRepo(t, caseManifest("1.0.0", "v1", "guard"))
	mustRunExt(t, cfgHome, ws, "install", repo)
	// What an older cg would have recorded for a source with both names.
	releaseExtRepo(t, repo, caseManifest("1.0.0", "v1", "guard", `{ "event": "Stop", "wrapper": "v3/GUARD.sh", "command": "cg-demo run" }`))
	head, err := gitx.Run(context.Background(), repo, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := workspace.Detect(ws)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Extensions[0].Commit = head
	if err := cfg.Save(ws); err != nil {
		t.Fatal(err)
	}
	l := ledgerOf(t, ws, "demo")
	l.Hooks = append(l.Hooks, extension.LedgerHook{Event: "Stop", Wrapper: ".claude/hooks/demo-GUARD.sh"})
	if err := l.Save(ws); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"init", "update"} { // init first: update fetches the source init would find missing
		var out string
		if name == "init" {
			out, err = runInitForce(t, cfgHome, ws)
		} else {
			out, err = runExtCfg(t, cfgHome, ws, name)
		}
		if err == nil || !strings.Contains(err.Error(), `extension "demo"`) || !strings.Contains(err.Error(), "cg extension remove") ||
			!strings.Contains(err.Error(), "demo-guard.sh and .claude/hooks/demo-GUARD.sh") {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
	}
	if _, err := extension.FetchTree(context.Background(), cfg.Extensions[0].Repo, head); err != nil {
		t.Fatal(err)
	}
	if trusted, err := extension.TrustedGitHookScripts(context.Background(), ws, cfg.Extensions); err != nil || trusted[caseScript] == "" {
		t.Errorf("the git hook isn't approved: %v", trusted)
	}
	mustRunExt(t, cfgHome, ws, "remove", "demo")
	if _, err := os.Stat(filepath.Join(ws, filepath.FromSlash(caseWrapper))); !os.IsNotExist(err) {
		t.Errorf("the hook stays after the removal: %v", err)
	}
}

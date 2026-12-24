package cmd

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/githooks"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/workspace"
)

func noteAt(version, dest string) string {
	return `{ "manifest": 1, "name": "demo", "version": "` + version + `", "description": "d",
  "contributes": { "notes": [{ "src": "notes/demo.md", "dest": "` + dest + `" }] } }`
}

// #414 B1, B2, B5: install, update and cg init on a new machine refuse a name,
// naming the extension and the fix, and change nothing.
func TestCommandsRefuseNames(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	for _, dest := range []string{"notes/con.md", `notes/a\u0001.md`} {
		wantRefused := func(what string, err error, out string) {
			t.Helper()
			if err == nil {
				t.Fatalf("%s of %s isn't refused\n%s", what, dest, out)
			}
			if n := strings.Count(err.Error(), `extension "demo"`); n != 1 {
				t.Errorf("%s of %s names the extension %d times: %v", what, dest, n, err)
			}
			for _, part := range []string{`extension "demo"`, "cg extension remove", "rename the file"} {
				if !strings.Contains(err.Error()+out, part) {
					t.Errorf("%s of %s: %v\n%s\nwant %q in it", what, dest, err, out, part)
				}
			}
		}
		cfgHome, ws := t.TempDir(), newWorkspace(t)
		before := snapshotDir(t, ws)
		out, err := runExtCfg(t, cfgHome, ws, "install", makeExtRepo(t, noteAt("1.0.0", dest)), "--force")
		wantRefused("install", err, out)
		assertUnchanged(t, ws, before)

		repo := makeExtRepo(t, noteAt("1.0.0", noteRel))
		mustRunExt(t, cfgHome, ws, "install", repo)
		updateExtRepo(t, repo, noteAt("1.1.0", dest), "")
		before = snapshotDir(t, ws)
		out, err = runExtCfg(t, cfgHome, ws, "update", "demo")
		wantRefused("update", err, out)
		assertUnchanged(t, ws, before)

		// An older cg installed that version; this machine has no source yet.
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
		out, err = runInitForce(t, t.TempDir(), ws)
		wantRefused("init", err, out)
	}
}

// #414 B5: an extension from an older cg with such a name can be removed.
func TestRemoveWithARefusedName(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows can't have files with these names")
	}
	for _, dest := range []string{"notes/con.md", "notes/a\x01.md"} {
		cfgHome := t.TempDir()
		ws, _ := installed(t, cfgHome)
		l := ledgerFor(t, ws)
		l.Notes, l.Files = []string{dest}, map[string]string{dest: extension.BlobID([]byte(installedTxt))}
		if err := l.Save(ws); err != nil {
			t.Fatal(err)
		}
		at := filepath.Join(ws, filepath.FromSlash(dest))
		if err := os.Rename(filepath.Join(ws, filepath.FromSlash(noteRel)), at); err != nil {
			t.Fatal(err)
		}
		mustRunExt(t, cfgHome, ws, "remove", "demo")
		if _, err := os.Lstat(at); !os.IsNotExist(err) {
			t.Errorf("%q is still there: %v", dest, err)
		}
	}
}

// #414 B4: the report has no advice to install or update the extension.
func TestGitHookNamesWithControlCharacters(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows can't have files with these names")
	}
	ws := hooksWorkspace(t)
	dir := filepath.Join(ws, filepath.FromSlash(githooks.DirRel), "post-commit.d")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	name := "demo-a\nb"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(ensureGitHooks(context.Background(), ws), "\n")
	if !strings.Contains(got, "not approved") || !strings.Contains(got, "demo-a?b") || strings.Contains(got, "install or update") {
		t.Errorf("report: %s", got)
	}
}

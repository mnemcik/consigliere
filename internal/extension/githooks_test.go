package extension

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// A script is trusted under its workspace install path with the blob id of
// the clone's copy; an extension without a clone, or with a clone of another
// name, contributes nothing.
func TestTrustedGitHookScripts(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	ctx := context.Background()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	repo := t.TempDir()
	if _, err := gitx.Run(ctx, "", "init", "--quiet", repo); err != nil {
		t.Fatal(err)
	}
	m := &Manifest{
		Manifest: 1, Name: "demo", Version: "1.0.0", Description: "d",
		Contributes: Contributions{GitHooks: []GitHookContribution{{Hook: "post-commit", Script: "hooks/b.sh"}}},
	}
	clone := filepath.Join(CloneDir("demo"), "sub")
	if err := os.MkdirAll(filepath.Join(clone, "hooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(clone, "hooks", "b.sh"), []byte("#!/bin/sh\n"), 0o755); err != nil { //nolint:gosec // test script
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(clone, ManifestFile), []byte(`{"manifest":1,"name":"demo","version":"1.0.0","description":"d","contributes":{"git-hooks":[{"hook":"post-commit","script":"hooks/b.sh"}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	refs := []workspace.ExtensionRef{{Name: "demo", Path: "sub"}, {Name: "missing"}}
	got, err := TrustedGitHookScripts(ctx, repo, refs)
	if err != nil {
		t.Fatal(err)
	}
	want, err := gitx.Run(ctx, repo, "hash-object", "--no-filters", "--", filepath.Join(clone, "hooks", "b.sh"))
	if err != nil {
		t.Fatal(err)
	}
	rel := gitHookDestRel("demo", m.Contributes.GitHooks[0])
	if len(got) != 1 || got[rel] != want {
		t.Errorf("trusted = %v, want {%s: %s}", got, rel, want)
	}
}

// #415 T1: the git-hook paths of an extension whose source isn't on this
// machine come from its ledger, and any path of its form counts when that can't
// be read; an extension's own ledger doesn't cost it its older path.
func TestTrustedGitHookScriptsMissingSource(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	ctx := context.Background()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	const dir = ".cg/git-hooks/pre-commit.d/"
	// a-b's older path for " y.sh" is a's install path for "b- y.sh". The space
	// leads: Git for Windows refuses a file name that ends in one.
	clone := CloneDir("a-b")
	if err := os.MkdirAll(clone, 0o755); err != nil {
		t.Fatal(err)
	}
	const script = " y.sh"
	if err := os.WriteFile(filepath.Join(clone, script), []byte("#!/bin/sh\n"), 0o755); err != nil { //nolint:gosec // test script
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(clone, ManifestFile), []byte(`{"manifest":1,"name":"a-b","version":"1.0.0","description":"d","contributes":{"git-hooks":[{"hook":"pre-commit","script":" y.sh"}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, ledger string
		want         bool
	}{
		{"no ledger", "", true},
		{"other path recorded", `{"name":"a","gitHooks":[".cg/git-hooks/pre-commit.d/a-own.sh"]}`, true},
		{"path recorded", `{"name":"a","gitHooks":[".cg/git-hooks/pre-commit.d/a-b- y.sh"]}`, false},
		{"unreadable ledger", "{", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			if _, err := gitx.Run(ctx, "", "init", "--quiet", root); err != nil {
				t.Fatal(err)
			}
			// a-b's own ledger still records the older path.
			ledgers := map[string]string{"a-b": `{"name":"a-b","gitHooks":[".cg/git-hooks/pre-commit.d/a-b- y.sh"]}`}
			if tc.ledger != "" {
				ledgers["a"] = tc.ledger
			}
			if err := os.MkdirAll(filepath.Dir(LedgerPath(root, "a")), 0o755); err != nil {
				t.Fatal(err)
			}
			for name, l := range ledgers {
				if err := os.WriteFile(LedgerPath(root, name), []byte(l), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got, err := TrustedGitHookScripts(ctx, root, []workspace.ExtensionRef{{Name: "a"}, {Name: "a-b"}})
			if err != nil {
				t.Fatal(err)
			}
			if got[dir+"a-b-y.sh"] == "" {
				t.Errorf("a-b's current path isn't trusted: %v", got)
			}
			if _, ok := got[dir+"a-b- y.sh"]; ok != tc.want {
				t.Errorf("older path trusted = %v, want %v: %v", ok, tc.want, got)
			}
		})
	}
}

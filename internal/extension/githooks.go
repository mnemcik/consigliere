package extension

import (
	"context"
	"io"
	"os"
	"path/filepath"

	"github.com/mnemcik/consigliere/internal/githooks"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// TrustedGitHookScripts returns the scripts githooks.Ensure may approve: for
// every git-hooks contribution of every extension installed in the workspace
// (refs, from .cg.json), its workspace-relative install path mapped to the blob
// id of that script in the extension's source on this machine: the store's
// tree at the commit the workspace recorded (SourceRoot). An extension whose
// source is missing or unreadable contributes nothing, so its scripts stay
// unapproved until `cg init` or `cg extension install` restores it.
// Every ledger still says which paths are its extension's own, so none of those
// is approved as another extension's older path. root is the workspace root.
//
// It fails when git fails on a script that can be read: that says nothing about
// whether the script is approved.
func TrustedGitHookScripts(ctx context.Context, root string, refs []workspace.ExtensionRef) (map[string]string, error) {
	var srcs []gitHookSource
	for i := range refs {
		ref := &refs[i]
		path, err := CleanSubdir(ref.Path)
		src := SourceRoot(ref)
		if err != nil || src == "" {
			continue
		}
		manifestDir := filepath.Join(src, path)
		m, err := LoadManifest(manifestDir)
		if err != nil || m.Validate() != nil || m.Name != ref.InstalledAs() {
			continue
		}
		oids := make([]string, len(m.Contributes.GitHooks))
		for i, g := range m.Contributes.GitHooks {
			file := filepath.Join(manifestDir, filepath.FromSlash(g.Script))
			oid, err := githooks.BlobID(ctx, root, file)
			if err != nil && readable(file) {
				return nil, err
			}
			if err == nil {
				oids[i] = oid
			}
		}
		srcs = append(srcs, gitHookSource{name: m.Name, scripts: m.Contributes.GitHooks, oids: oids})
	}
	return gitHookTrustKeys(root, srcs, RecordedPaths(root, refs)), nil
}

// readable reports whether path leads to a regular file that can be read.
func readable(path string) bool {
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(path) //nolint:gosec // a script in the extension's source
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	_, err = io.Copy(io.Discard, f)
	return err == nil
}

// gitHookSource is one installed extension's git-hook scripts, with the pinned
// blob id of each (oids[i], empty when unknown).
type gitHookSource struct {
	name    string
	scripts []GitHookContribution
	oids    []string
}

// gitHookTrustKeys maps each git-hook script's install path to its pinned blob
// id. An older cg named the file after the raw base (#406 A5 H3); that path
// stays approved, for the same content, until an update installs it under the
// cleaned name, unless it is another script's install path now, in any
// extension, which always wins (#415), or an earlier script's older path. A
// path that may be one file with one another extension's ledger records (recorded)
// isn't approved either, since its source may be missing here or not the one installed, unless it is
// the same path and its source here shows that it is that extension's own older one. When two
// extensions have one install path, the later one counts; install refuses that
// (CheckHooks), so only a workspace from an older cg has it.
func gitHookTrustKeys(root string, srcs []gitHookSource, recorded map[string]InstallPaths) map[string]string {
	keys := map[string]string{}
	current := map[string]bool{} // every script's install path, known blob or not
	type owned struct{ name, path string }
	older := map[owned]bool{} // every script's older path
	for _, s := range srcs {
		for i, g := range s.scripts {
			dest := gitHookDestRel(s.name, g)
			current[dest] = true
			if s.oids[i] != "" {
				keys[dest] = s.oids[i]
			}
			if legacy, ok := legacyGitHookDestRel(s.name, g); ok {
				older[owned{s.name, legacy}] = true
			}
		}
	}
	at := newPlaces(root)
	recordedByOther := func(name, p string) bool { // than name, whose older path p is
		for other, h := range recorded {
			if other == name {
				continue
			}
			if h.Unreadable && !older[owned{other, p}] && h.mayHaveForm(p) {
				return true
			}
			for _, q := range h.paths {
				if (q != p || !older[owned{other, q}]) && at.mayHave([]string{q}, p) {
					return true
				}
			}
		}
		return false
	}
	for _, s := range srcs {
		for i, g := range s.scripts {
			legacy, ok := legacyGitHookDestRel(s.name, g)
			if !ok || s.oids[i] == "" || current[legacy] || recordedByOther(s.name, legacy) {
				continue
			}
			if _, taken := keys[legacy]; !taken {
				keys[legacy] = s.oids[i]
			}
		}
	}
	return keys
}

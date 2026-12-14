package extension

import (
	"context"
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
// dir is any directory in the workspace's repository, used for the object
// format.
func TrustedGitHookScripts(ctx context.Context, dir string, refs []workspace.ExtensionRef) map[string]string {
	trusted := map[string]string{}
	for i := range refs {
		ref := &refs[i]
		path, err := CleanSubdir(ref.Path)
		src := SourceRoot(ref)
		if err != nil || src == "" {
			continue
		}
		manifestDir := filepath.Join(src, path)
		m, err := LoadManifest(manifestDir)
		if err != nil || m.Validate() != nil || m.Name != ref.Name {
			continue
		}
		oids := make([]string, len(m.Contributes.GitHooks))
		for i, g := range m.Contributes.GitHooks {
			if oid, err := githooks.BlobID(ctx, dir, filepath.Join(manifestDir, filepath.FromSlash(g.Script))); err == nil {
				oids[i] = oid
			}
		}
		for k, oid := range gitHookTrustKeys(m.Name, m.Contributes.GitHooks, oids) {
			trusted[k] = oid
		}
	}
	return trusted
}

// gitHookTrustKeys maps each git-hook script's install path to its pinned blob
// id (oids[i], empty when unknown). An older cg named the file after the raw
// base (#406 A5 H3); that path stays approved, for the same content, until an
// update installs it under the cleaned name, unless it is another script's
// install path now, which always wins.
func gitHookTrustKeys(name string, gs []GitHookContribution, oids []string) map[string]string {
	keys := map[string]string{}
	current := map[string]bool{} // every script's install path, known blob or not
	for i, g := range gs {
		dest := gitHookDestRel(name, g)
		current[dest] = true
		if oids[i] != "" {
			keys[dest] = oids[i]
		}
	}
	for i, g := range gs {
		if legacy, ok := legacyGitHookDestRel(name, g); ok && oids[i] != "" && !current[legacy] {
			if _, taken := keys[legacy]; !taken {
				keys[legacy] = oids[i]
			}
		}
	}
	return keys
}

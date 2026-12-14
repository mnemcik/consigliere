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
		for _, g := range m.Contributes.GitHooks {
			oid, err := githooks.BlobID(ctx, dir, filepath.Join(manifestDir, filepath.FromSlash(g.Script)))
			if err != nil || oid == "" {
				continue
			}
			trusted[gitHookDestRel(m.Name, g)] = oid
			// An older cg named the file after the raw base (#406 A5 H3); that
			// file stays approved, for the same content, until an update
			// installs it under the cleaned name.
			if legacy, ok := legacyGitHookDestRel(m.Name, g); ok {
				trusted[legacy] = oid
			}
		}
	}
	return trusted
}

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
// Its ledger still says which paths are its own, so none of those is approved
// as another extension's older path. root is the workspace root.
func TrustedGitHookScripts(ctx context.Context, root string, refs []workspace.ExtensionRef) map[string]string {
	var srcs []gitHookSource
	noSource := RecordedHooks(root, refs) // less the ones whose source is read below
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
			if oid, err := githooks.BlobID(ctx, root, filepath.Join(manifestDir, filepath.FromSlash(g.Script))); err == nil {
				oids[i] = oid
			}
		}
		srcs = append(srcs, gitHookSource{name: m.Name, scripts: m.Contributes.GitHooks, oids: oids})
		delete(noSource, m.Name)
	}
	return gitHookTrustKeys(srcs, noSource)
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
// extension, which always wins (#415), or an earlier script's older path. For
// an extension without a source, its recorded paths (noSource) count. When
// two extensions have one install path, the later one counts; install refuses
// that (CheckHooks), so only a workspace from an older cg has it.
func gitHookTrustKeys(srcs []gitHookSource, noSource map[string]HookPaths) map[string]string {
	keys := map[string]string{}
	current := map[string]bool{} // every script's install path, known blob or not
	for _, s := range srcs {
		for i, g := range s.scripts {
			dest := gitHookDestRel(s.name, g)
			current[dest] = true
			if s.oids[i] != "" {
				keys[dest] = s.oids[i]
			}
		}
	}
	recorded := func(p string) bool {
		for _, h := range noSource {
			if h.has(p) {
				return true
			}
		}
		return false
	}
	for _, s := range srcs {
		for i, g := range s.scripts {
			legacy, ok := legacyGitHookDestRel(s.name, g)
			if !ok || s.oids[i] == "" || current[legacy] || recorded(legacy) {
				continue
			}
			if _, taken := keys[legacy]; !taken {
				keys[legacy] = s.oids[i]
			}
		}
	}
	return keys
}

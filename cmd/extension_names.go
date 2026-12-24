package cmd

import (
	"fmt"
	"sort"
	"strings"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// namedManifest is an extension a run is about to apply, and where it is from.
type namedManifest struct {
	m    *extension.Manifest
	dir  string // the manifest's directory, for messages about an entry
	repo gitx.Repo
	// entry is the .cg.json entry an update or cg init reads the manifest
	// for, nil for an install.
	entry *workspace.ExtensionRef
	// restored says cg init reads it at the commit the entry records, which
	// needs no source but the store.
	restored bool
}

// mayUseReserved reports whether in may have a reserved name.
func (in *namedManifest) mayUseReserved() bool {
	if in.restored {
		return extension.MayKeepReserved(in.repo)
	}
	return extension.MayUseReserved(in.repo)
}

// reservedRule says who may use a name starting with cg-.
const reservedRule = "names starting with " + extension.ReservedPrefix + " are for cg's own extensions"

// settleNames decides, for every extension of a run at once, whether it may be
// installed under the name in its manifest. The commands that apply extensions
// (install, update, cg init) call it as soon as the manifests are loaded: every
// later step looks extensions up by that name.
//
// It refuses a manifest that has another name than the entry it is read for, a
// reserved name from a source that may not use it (#440 A1), and an install
// over an extension of the same name from another source (B1), which
// switchSource allows. --force skips none of them.
func settleNames(installed []workspace.ExtensionRef, incoming []namedManifest, switchSource bool) error {
	var lines []string
	for i := range incoming {
		in := &incoming[i]
		if in.entry != nil && in.m.Name != in.entry.Name {
			return cgerr.New(cgerr.ExitUsage, "%s in %s names %q, but .cg.json records %q",
				extension.ManifestFile, session.Neutralise(in.dir), in.m.Name, in.entry.Name)
		}
		old, isInstalled := findRefByName(installed, in.m.Name)
		source := session.Neutralise(in.repo.String())
		if extension.Reserved(in.m.Name) && !in.mayUseReserved() {
			line := fmt.Sprintf("extension %q from %s: %s, which come from %s (https or ssh) or from a folder on this machine",
				in.m.Name, source, reservedRule, extension.CgRepository())
			// Only when the installed one breaks the rule itself: removing a
			// good one doesn't help.
			if isInstalled && !extension.MayKeepReserved(old.Repo) {
				line += fmt.Sprintf("; `cg extension remove %s` removes the installed one", in.m.Name)
			}
			lines = append(lines, line)
			continue
		}
		if in.entry == nil && isInstalled && !switchSource && !extension.SameSource(old.Repo, in.repo) {
			lines = append(lines, fmt.Sprintf("extension %q is already installed from %s, and this one is from %s; to replace it, run the install again with --switch-source",
				in.m.Name, session.Neutralise(old.Repo.String()), source))
		}
	}
	if len(lines) == 0 {
		return nil
	}
	sort.Strings(lines)
	return cgerr.New(cgerr.ExitUsage, "%s\nno extension was applied", strings.Join(lines, "\n"))
}

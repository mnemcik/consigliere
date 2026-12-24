package cmd

import (
	"fmt"
	"io"
	"path/filepath"
	"slices"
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
	path string // the folder in repo that holds the manifest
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

// settleNames decides, for every extension of a run at once, under which name it
// is installed. The commands that apply extensions (install, update, cg init)
// call it as soon as the manifests are loaded, and use the entries it returns
// from then on: installed, .cg.json's own, as they will be after the run. An
// extension of cg's that gets its cg- name has it there already, and Was says
// what it is called until then (#440 C). So no later step sees a rename.
//
// It refuses a manifest that has another name than the entry it is read for, a
// reserved name from a source that may not use it (A1), an install over an
// extension of the same name from another source (B1), which switchSource
// allows, and a rename it can't carry out (C5). --force skips none of them.
//
// It also deletes the old ledger of a rename that was cut off at its end (C7),
// and writes to warn when something else is in its place.
func settleNames(warn io.Writer, root string, installed []workspace.ExtensionRef, incoming []namedManifest, switchSource bool) ([]workspace.ExtensionRef, error) {
	if err := removeLeftoverLedgers(warn, root, installed); err != nil {
		return nil, err
	}
	settled := slices.Clone(installed)
	var lines []string
	for i := range incoming {
		in := &incoming[i]
		renames, line := settleName(installed, in, switchSource)
		if line != "" {
			lines = append(lines, line)
			continue
		}
		if renames < 0 {
			continue
		}
		e := &settled[renames]
		e.Name, e.Was = in.m.Name, e.Name
		old, err := extension.LoadInstalledLedger(root, e)
		if err != nil {
			return nil, unreadableLedgerError(root, e, err)
		}
		if old == nil {
			// Without it nothing says what the workspace has under the old
			// name: it would stay, next to the new one's.
			lines = append(lines, fmt.Sprintf("extension %q is now called %q, but its record .cg/ext/%s.json is missing, so cg can't tell what to rename; restore that file from git, then run this command again; if git has no copy, run `cg extension remove %s`, delete its old texts, its hooks (also in .claude/settings.json) and its skill files by hand, and install the extension again", e.Was, e.Name, e.Was, e.Was))
			continue
		}
		if err := extension.CheckRename(root, old); err != nil {
			lines = append(lines, fmt.Sprintf("extension %q is now called %q, but %v", e.Was, e.Name, err))
		}
	}
	if len(lines) == 0 {
		return settled, nil
	}
	sort.Strings(lines)
	return nil, cgerr.New(cgerr.ExitUsage, "%s\nno extension was applied", strings.Join(lines, "\n"))
}

// removeLeftoverLedgers is extension.RemoveLeftoverLedgers with its warnings
// written to warn.
func removeLeftoverLedgers(warn io.Writer, root string, installed []workspace.ExtensionRef) error {
	left, err := extension.RemoveLeftoverLedgers(root, installed)
	for _, l := range left {
		_, _ = fmt.Fprintf(warn, "warning: %s\n", l)
	}
	return err
}

// settleName is settleNames for one extension. renames is the index in installed
// of the entry that gets a new name, or -1; refusal, unless "", says why the
// extension can't be applied.
func settleName(installed []workspace.ExtensionRef, in *namedManifest, switchSource bool) (renames int, refusal string) {
	name, source := in.m.Name, session.Neutralise(in.repo.String())
	old, isInstalled := findRefByName(installed, name)
	if extension.Reserved(name) && !in.mayUseReserved() {
		line := fmt.Sprintf("extension %q from %s: %s, which come from %s (https or ssh) or from a folder on this machine",
			name, source, reservedRule, extension.CgRepository())
		switch {
		case in.entry != nil && in.entry.Name != name:
			line += fmt.Sprintf("; it is installed as %q, and `cg extension remove %s` removes it", in.entry.Name, in.entry.Name)
		case isInstalled && !extension.MayKeepReserved(old.Repo):
			// Only when the installed one breaks the rule itself: removing a
			// good one doesn't help.
			line += fmt.Sprintf("; `cg extension remove %s` removes the installed one", name)
		}
		return -1, line
	}

	// The entry this extension had before cg's own got their names.
	was := -1
	if plain, ok := strings.CutPrefix(name, extension.ReservedPrefix); ok && !extension.Reserved(plain) {
		was = slices.IndexFunc(installed, func(e workspace.ExtensionRef) bool {
			return e.Name == plain && extension.SameSource(e.Repo, in.repo) && sameFolder(e.Path, in.path)
		})
	}
	if in.entry != nil && in.entry.Name != name && (was < 0 || installed[was].Name != in.entry.Name) {
		return -1, fmt.Sprintf("%s in %s names %q, but .cg.json records %q, and cg doesn't rename that one; to switch to the new name, run `cg extension remove %s` and install the extension again",
			extension.ManifestFile, session.Neutralise(in.dir), name, in.entry.Name, in.entry.Name)
	}
	if was >= 0 && (in.entry == nil || in.entry.Name != name) {
		plain := installed[was].Name
		count := 0
		for i := range installed {
			if installed[i].Name == plain {
				count++
			}
		}
		switch {
		case isInstalled:
			return -1, fmt.Sprintf("extension %q is now called %q, and both are installed; run `cg extension remove %s`, then `cg extension update %s`", plain, name, plain, name)
		case count > 1:
			return -1, fmt.Sprintf("extension %q is now called %q, but .cg.json lists %q %d times; delete all but one of its entries there, then run this command again", plain, name, plain, count)
		}
		return was, ""
	}

	if in.entry != nil {
		return -1, ""
	}
	if now, ok := findRefByName(installed, extension.ReservedPrefix+name); ok && !extension.Reserved(name) &&
		extension.SameSource(now.Repo, in.repo) && sameFolder(now.Path, in.path) {
		return -1, fmt.Sprintf("extension %q from %s is an old version of %q, which is installed; to go back to it, run `cg extension remove %s` first", name, source, now.Name, now.Name)
	}
	if isInstalled && !switchSource && !extension.SameSource(old.Repo, in.repo) {
		return -1, fmt.Sprintf("extension %q is already installed from %s, and this one is from %s; to replace it, run the install again with --switch-source",
			name, session.Neutralise(old.Repo.String()), source)
	}
	return -1, ""
}

// sameFolder reports whether a and b, folders in a repository as .cg.json
// records them, are the same one.
func sameFolder(a, b string) bool {
	ca, erra := extension.CleanSubdir(a)
	cb, errb := extension.CleanSubdir(b)
	return erra == nil && errb == nil && filepath.ToSlash(ca) == filepath.ToSlash(cb)
}

// settledEntry is the settled entry of extension name, or, for one that isn't
// installed, an entry with only that name, which has no ledger unless an
// earlier install left one.
func settledEntry(settled []workspace.ExtensionRef, name string) *workspace.ExtensionRef {
	if e, ok := findRefByName(settled, name); ok {
		return e
	}
	return &workspace.ExtensionRef{Name: name}
}

// entryIndex is the index of extension name in exts, or -1.
func entryIndex(exts []workspace.ExtensionRef, name string) int {
	return slices.IndexFunc(exts, func(e workspace.ExtensionRef) bool { return e.Name == name })
}

// recordEntry returns the last step of applying an extension: it saves ref in
// .cg.json, in place of entry i, or as a new one when i is -1. Only that entry
// changes, so a rename the run hasn't come to yet is never recorded.
func recordEntry(root string, cfg *workspace.Config, i int, ref *workspace.ExtensionRef) func() error {
	return func() error {
		before := slices.Clone(cfg.Extensions)
		if i < 0 {
			cfg.UpsertExtension(ref)
		} else {
			cfg.ReplaceExtension(i, ref)
		}
		if err := cfg.Save(root); err != nil {
			cfg.Extensions = before
			return fmt.Errorf("updating %s: %w", workspace.ConfigFile, err)
		}
		return nil
	}
}

// renameReport tells the user about the extensions a run renamed (C8).
type renameReport struct {
	w   io.Writer
	any bool
}

// add reports ref, an entry a run has applied, when the run renamed it.
func (r *renameReport) add(ref *workspace.ExtensionRef) {
	if ref.Was == "" {
		return
	}
	r.any = true
	_, _ = fmt.Fprintf(r.w, "%s is now called %s\n", ref.Was, ref.Name)
}

// finish ends the report, also of a run that failed later.
func (r *renameReport) finish() {
	if r.any {
		_, _ = fmt.Fprintln(r.w, "Restart open agent sessions in this workspace: they still look for the hooks under the old names.")
	}
}

// notInstalledError says that extension name isn't installed, and what it is
// called now when cg renamed it (D1).
func notInstalledError(cfg *workspace.Config, name string) error {
	if now, ok := findExtension(cfg, extension.ReservedPrefix+name); ok {
		return cgerr.New(cgerr.ExitUsage, "extension %q is not installed in this workspace, but %q is; use that name", name, now.Name)
	}
	return cgerr.New(cgerr.ExitUsage, "extension %q is not installed in this workspace", name)
}

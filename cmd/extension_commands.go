package cmd

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// verifiedManifest loads extension e's own manifest from its tree at the
// recorded commit and validates it, returning the extension's directory in the
// tree. The ledger under .cg/ext/ is committed in the workspace, so whatever it
// claims (a launcher, a command) is checked against this manifest before cg
// runs anything from it or lets it claim a command. The error says why the
// manifest can't be used, ready to show after the extension's name; unless it
// wraps errBadPath, `cg init` restoring the recorded version is the fix.
func verifiedManifest(e *workspace.ExtensionRef) (dir string, m *extension.Manifest, err error) {
	if !extension.ValidName(e.Name) {
		return "", nil, errRefusedName
	}
	sub, err := extension.CleanSubdir(e.Path)
	if err != nil {
		return "", nil, fmt.Errorf("%w %q in %s", errBadPath, e.Path, workspace.ConfigFile)
	}
	root := extension.SourceRoot(e)
	dir = filepath.Join(root, sub)
	m, err = extension.LoadManifest(dir)
	if err == nil {
		err = m.Validate()
	}
	if err != nil && !dirExists(root) && !gitx.Available() {
		return "", nil, errors.New("its source isn't on this machine, or cg can't check it, because git isn't on PATH")
	}
	if err != nil {
		return "", nil, fmt.Errorf("can't read its manifest (%w)", err)
	}
	if m.Name != e.InstalledAs() {
		// The manifest read for the entry must be that entry's own.
		return "", nil, fmt.Errorf("its manifest names extension %q, not %q", m.Name, e.InstalledAs())
	}
	return dir, m, nil
}

// errBadPath marks a .cg.json entry whose path is invalid: no restore fixes
// that, only correcting the entry.
var errBadPath = errors.New("invalid path")

// errRefusedName marks a .cg.json entry whose name isn't a valid extension
// name. cg builds no path from it (no ledger, clone or tree is read); the fix
// is correcting the entry, or removing it, which then touches nothing else.
var errRefusedName = errors.New("its name in " + workspace.ConfigFile + " isn't a valid extension name ([a-z0-9-]); correct the entry or remove it with cg extension remove")

// refusedEntryError is the error for a command that stops on an entry whose
// name isn't valid.
func refusedEntryError(name string) error {
	return cgerr.New(cgerr.ExitUsage, "extension %q: %v", session.Neutralise(name), errRefusedName)
}

// verifiedCommand reports whether the ledger entry c is declared, with the same
// binary, by the manifest m read from dir, and that binary exists in dir/bin.
func verifiedCommand(dir string, m *extension.Manifest, c extension.CommandContribution) bool {
	if !slices.Contains(m.Contributes.Commands, c) {
		return false
	}
	info, err := os.Stat(filepath.Join(dir, "bin", c.Binary))
	return err == nil && !info.IsDir()
}

// installedCommands returns, for each extension in exts, its verified commands:
// the entries of its ledger in the workspace at root that its pinned manifest
// declares with the same binary, whose binary exists. An extension with no
// ledger, or whose tree can't be read, contributes none. An extension listed
// twice (a hand-edited .cg.json) contributes the union of what each entry
// verifies, each command once: for a refusal check, counting more is the safe
// side. A ledger that can't be read is an error, since it might declare any
// command, unless nothing incoming declares a command (anyIncoming false), when
// it can't conflict.
func installedCommands(root string, exts []workspace.ExtensionRef, anyIncoming bool) (map[string][]extension.CommandContribution, error) {
	out := map[string][]extension.CommandContribution{}
	for i := range exts {
		e := &exts[i]
		led, err := extension.EntryLedger(root, e)
		if err != nil {
			if !anyIncoming {
				continue
			}
			return nil, unreadableLedgerError(root, e, err)
		}
		if led == nil || len(led.Commands) == 0 {
			continue
		}
		dir, m, err := verifiedManifest(e)
		if err != nil {
			continue
		}
		for _, c := range led.Commands {
			if verifiedCommand(dir, m, c) && !slices.Contains(out[e.Name], c) {
				out[e.Name] = append(out[e.Name], c)
			}
		}
	}
	return out, nil
}

// builtinCommandNames lists every name cobra resolves as a top-level cg
// command: each command's name and aliases, hidden ones included, and the
// help and completion commands cobra adds itself.
func builtinCommandNames() []string {
	names := []string{cmdHelp, "completion", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd}
	for _, c := range rootCmd.Commands() {
		names = append(names, c.Name())
		names = append(names, c.Aliases...)
	}
	return names
}

// builtinFor returns the built-in command whose name is command's namespace,
// or "".
func builtinFor(command string) string {
	if ns := extension.CommandNamespace(command); slices.Contains(builtinCommandNames(), ns) {
		return ns
	}
	return ""
}

// checkCommands refuses, before anything is applied, incoming commands (keyed
// by extension name) that conflict with each other, with the verified commands
// of the extensions installed in the workspace at root, or with a built-in.
// A built-in-namespace command the extension already owns (its installed
// version's manifest at the recorded commit declares it) isn't refused but
// returned as a warning. ownAll makes every incoming command owned: cg init,
// which S9 says only warns. Each incoming
// extension's own ledger must be readable too: applying it reads that ledger,
// and failing there would leave a multi-extension operation half applied.
func checkCommands(root string, installed []workspace.ExtensionRef, incoming map[string][]extension.CommandContribution, ownAll bool) ([]string, error) {
	anyIncoming := false
	for _, name := range slices.Sorted(maps.Keys(incoming)) {
		e := settledEntry(installed, name)
		if _, err := extension.EntryLedger(root, e); err != nil {
			return nil, unreadableLedgerError(root, e, err)
		}
		anyIncoming = anyIncoming || len(incoming[name]) > 0
	}
	if !ownAll {
		if err := unverifiableExtension(root, installed, incoming); err != nil {
			return nil, err
		}
	}
	have, err := installedCommands(root, installed, anyIncoming)
	if err != nil {
		return nil, err
	}
	owned := incoming
	if !ownAll {
		owned = ownedCommands(installed, incoming)
	}
	conflicts, shadowed := extension.CheckCommands(have, incoming, owned, builtinCommandNames())
	var warnings []string
	for _, c := range shadowed {
		warnings = append(warnings, fmt.Sprintf("command %q of extension %q can't run: the built-in \"cg %s\" wins", c.Command, c.Extension, c.Builtin))
	}
	if len(conflicts) == 0 {
		return warnings, nil
	}
	lines := make([]string, len(conflicts))
	for i, c := range conflicts {
		lines[i] = "  " + c.String()
	}
	return nil, cgerr.New(cgerr.ExitUsage, "extension commands conflict, so no extension was applied:\n%s", strings.Join(lines, "\n"))
}

// unverifiableExtension returns an error naming the first installed extension
// outside incoming whose manifest at its recorded commit can't be read (S6):
// its commands can't be verified, whatever its ledger lists, so install and
// update refuse before applying anything. cg init, which restores missing
// trees before its own check, doesn't call it. An incoming extension is the
// run's own target and is fetched first (S10).
func unverifiableExtension(root string, installed []workspace.ExtensionRef, incoming map[string][]extension.CommandContribution) error {
	for i := range installed {
		e := &installed[i]
		if _, in := incoming[e.Name]; in {
			continue
		}
		_, _, err := verifiedManifest(e)
		if err == nil {
			continue
		}
		if errors.Is(err, errRefusedName) {
			return refusedEntryError(e.Name)
		}
		fix := "run `cg init --force` in " + session.Neutralise(root) + " to restore it"
		switch tree := extension.SourceRoot(e); {
		case errors.Is(err, errBadPath):
			fix = "correct its entry in " + session.Neutralise(filepath.Join(root, workspace.ConfigFile))
		case pathExists(tree):
			// A damaged tree is re-exported; a manifest this cg can't use
			// (a newer schema) comes back the same, so upgrade cg instead.
			// The name comes from .cg.json, which anyone can edit.
			remove := "run `cg extension remove " + session.ShellWord(e.Name) + "` there"
			if !session.CommandArg(e.Name) {
				remove = "remove the extension there with cg extension remove; its name holds characters cg doesn't print, shown as ?, or starts with -, so no command is given"
			}
			fix = fmt.Sprintf("remove %s and run `cg init --force` in %s to restore it, or, if its manifest needs a newer cg, upgrade cg (or %s)",
				session.Neutralise(tree), session.Neutralise(root), remove)
		}
		return cgerr.New(cgerr.ExitUsage, "extension %q: %v, so its commands can't be verified and no extension was applied: %s", e.Name, err, fix)
	}
	return nil
}

// pathExists reports whether p exists (following symlinks).
func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// ownedCommands returns, for each incoming extension that is installed, the
// commands it owns: those its installed version's manifest, read and validated
// at the recorded commit, declares. The ledger isn't consulted, and a missing
// binary doesn't matter; an extension whose tree can't be read owns nothing.
func ownedCommands(installed []workspace.ExtensionRef, incoming map[string][]extension.CommandContribution) map[string][]extension.CommandContribution {
	out := map[string][]extension.CommandContribution{}
	for i := range installed {
		e := &installed[i]
		if _, in := incoming[e.Name]; !in {
			continue
		}
		if _, m, err := verifiedManifest(e); err == nil {
			out[e.Name] = append(out[e.Name], m.Contributes.Commands...)
		}
	}
	return out
}

// printCommandWarnings writes checkCommands' warnings.
func printCommandWarnings(w io.Writer, warnings []string) {
	for _, m := range warnings {
		_, _ = fmt.Fprintf(w, "warning: %s\n", m)
	}
}

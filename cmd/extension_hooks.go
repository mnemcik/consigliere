package cmd

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// checkHooks refuses, before anything is applied, incoming extensions (keyed by
// name) with a hook install path that another extension of the resulting set
// has too (#415). --force doesn't skip it, and neither does identical content:
// the path would still have two owners. update adds the hint for an extension
// the update leaves alone.
func checkHooks(root string, installed []workspace.ExtensionRef, incoming map[string]*extension.Manifest, update bool) error {
	conflicts := extension.CheckHooks(extension.RecordedHooks(root, installed), incoming)
	if len(conflicts) == 0 {
		return nil
	}
	lines := make([]string, len(conflicts))
	for i, c := range conflicts {
		path := session.Neutralise(c.Path)
		if c.Unreadable {
			lines[i] = fmt.Sprintf("  %s may be installed by both %q and %q: %s can't be read, so cg can't tell which hooks %q has; restore that file (for example from git)",
				path, c.First, c.Second, ledgerRel(root, c.NotApplied), c.NotApplied)
			continue
		}
		lines[i] = fmt.Sprintf("  %s is installed by both %q and %q; remove one of them, or have its author rename the file", path, c.First, c.Second)
		if update && c.NotApplied != "" {
			lines[i] += fmt.Sprintf("; if a newer version of %q drops the file, update it first", c.NotApplied)
		}
	}
	return cgerr.New(cgerr.ExitUsage, "extension hooks conflict, so no extension was applied:\n%s", strings.Join(lines, "\n"))
}

// ledgerRel is the workspace-relative slash path of name's ledger, for
// messages.
func ledgerRel(root, name string) string {
	p := extension.LedgerPath(root, name)
	if rel, err := filepath.Rel(root, p); err == nil {
		p = rel
	}
	return session.Neutralise(filepath.ToSlash(p))
}

// printKeptHooks tells the user which hook files of extension name cg left in
// place because another extension has them too, and how to get that one's
// version back. An extension applying reports true for is applied by the same
// run, which writes its version, so there is nothing to say.
func printKeptHooks(w io.Writer, root, name string, kept []extension.KeptHook, applying func(string) bool) {
	for _, k := range kept {
		if applying(k.Other) {
			continue
		}
		fix := "run `cg extension update " + session.ShellWord(k.Other) + "`"
		if !session.CommandArg(k.Other) {
			fix = "update that extension with cg extension update (its name starts with -, so no command is given)"
		}
		if k.Unreadable {
			fix = "restore " + ledgerRel(root, k.Other) + ", which can't be read (for example from git), then " + fix
		}
		verb := "has"
		if k.Unreadable {
			verb = "may have"
		}
		_, _ = fmt.Fprintf(w, "  kept %s: extension %q %s it too, and it may hold %q's version; %s\n",
			session.Neutralise(k.Path), k.Other, verb, name, fix)
	}
}

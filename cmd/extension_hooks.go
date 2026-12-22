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

// checkHooks refuses, before anything is applied, incoming extensions with a hook install path that another extension of the resulting set
// has too (#415). --force doesn't skip it, and neither does identical content:
// the path would still have two owners. update adds the hint for an extension
// the update leaves alone.
func checkHooks(root string, installed []workspace.ExtensionRef, incoming []*extension.Manifest, update bool) error {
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

// keptHooksReport tells the user which hook files a run left in place because
// another extension has them too. For an extension the same run applies there
// is nothing to say, since that writes its version, unless the run stops first.
type keptHooksReport struct {
	w       io.Writer
	root    string
	inRun   map[string]bool // extensions the run applies
	applied map[string]bool // of them, the ones applied so far
	waiting []keptFrom
}

type keptFrom struct {
	name string // the extension that dropped the file or was removed
	extension.KeptHook
}

func newKeptHooksReport(w io.Writer, root string, applying []*extension.Manifest) *keptHooksReport {
	r := &keptHooksReport{w: w, root: root, inRun: map[string]bool{}, applied: map[string]bool{}}
	for _, m := range applying {
		r.inRun[m.Name] = true
	}
	return r
}

// add reports what applying or removing extension name kept.
func (r *keptHooksReport) add(name string, kept []extension.KeptHook) {
	r.applied[name] = true
	for _, k := range kept {
		if r.inRun[k.Other] {
			r.waiting = append(r.waiting, keptFrom{name, k})
			continue
		}
		r.print(keptFrom{name, k})
	}
}

// finish ends the report with the run's result: when the run failed, it reports
// the files still waiting for an extension that wasn't applied. Callers defer
// it, so that no way out of the run skips what add was given. An extension whose
// own apply fails is never added: its error is the report, and its old ledger,
// not replaced, makes the next run find the file again.
func (r *keptHooksReport) finish(err error) {
	if err == nil {
		return
	}
	for _, k := range r.waiting {
		if !r.applied[k.Other] {
			r.print(k)
		}
	}
}

func (r *keptHooksReport) print(k keptFrom) {
	fix := "run `cg extension update " + session.ShellWord(k.Other) + "`"
	if !session.CommandArg(k.Other) {
		fix = "update that extension with cg extension update (its name starts with -, so no command is given)"
	}
	verb := "has"
	if k.Unreadable {
		// The other extension may turn out not to have the file, and then
		// nothing records it any more.
		verb = "may have"
		remove := "delete it"
		if strings.HasPrefix(k.Path, ".claude/") { // a git-hook script has no entry, and doesn't run unapproved
			remove = "delete it and its entries in .claude/settings.json, or it stays active"
		}
		fix = fmt.Sprintf("restore %s, which can't be read (for example from git), then %s; if %q doesn't ship the file, %s",
			ledgerRel(r.root, k.Other), fix, k.Other, remove)
	}
	_, _ = fmt.Fprintf(r.w, "  kept %s: extension %q %s it too, and it may hold %q's version; %s\n",
		session.Neutralise(k.Path), k.Other, verb, k.name, fix)
}

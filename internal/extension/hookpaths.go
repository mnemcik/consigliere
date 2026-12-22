package extension

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"github.com/mnemcik/consigliere/internal/workspace"
)

// HookPaths are the hook install paths one extension has in a workspace: its
// hook wrappers and git-hook scripts. The extension name prefixes the file
// name in each, but names and file names may both contain "-", so one path can
// be the install path of two extensions (#415): .claude/hooks/a-b-x.sh is a's
// b-x.sh and a-b's x.sh. cg therefore asks who has a path before it writes or
// deletes one.
type HookPaths struct {
	name  string
	paths []string
	// Unreadable says the extension's ledger exists but can't be read. Such an
	// extension counts as having every path an install could write for it.
	Unreadable bool
}

// has reports whether p is one of the extension's hook paths.
func (h *HookPaths) has(p string) bool {
	if h.Unreadable {
		return hookInstallForm(h.name, p) || gitHookInstallForm(h.name, p)
	}
	return containsInstallPath(h.paths, p)
}

// hasExactly is has without treating two spellings of one file as the same.
func (h *HookPaths) hasExactly(p string) bool {
	if h.Unreadable {
		return h.has(p)
	}
	return containsStr(h.paths, p)
}

// addManifest adds the hook paths an install of m writes, each once: one
// wrapper may serve several entries.
func (h *HookPaths) addManifest(m *Manifest) {
	add := func(p string) {
		if !containsStr(h.paths, p) {
			h.paths = append(h.paths, p)
		}
	}
	for _, w := range m.Contributes.Hooks {
		add(hookDestRel(m.Name, w.Wrapper))
	}
	for _, g := range m.Contributes.GitHooks {
		add(gitHookDestRel(m.Name, g))
	}
}

// RecordedHooks returns, by extension name, the hook paths the installed
// extensions' ledgers in the workspace at root record. An extension with no
// ledger has none, and neither has an entry whose name isn't valid: no path is
// built from such a name.
func RecordedHooks(root string, installed []workspace.ExtensionRef) map[string]HookPaths {
	out := map[string]HookPaths{}
	for i := range installed {
		name := installed[i].Name
		if !ValidName(name) {
			continue
		}
		h := HookPaths{name: name}
		l, err := LoadLedger(root, name)
		switch {
		case err != nil, l == nil && ledgerLeadsNowhere(root, name):
			h.Unreadable = true
		case l != nil:
			for _, w := range l.Hooks {
				h.paths = append(h.paths, w.Wrapper)
			}
			h.paths = append(h.paths, l.GitHooks...)
		}
		out[name] = h
	}
	return out
}

// ledgerLeadsNowhere reports whether name's ledger, which LoadLedger didn't
// find, has an entry all the same, or lies in a folder whose entry leads to
// nothing: a dangling symlink. LoadLedger can't tell that from an extension with
// no ledger.
func ledgerLeadsNowhere(root, name string) bool {
	ledger := LedgerPath(root, name)
	ext := filepath.Dir(ledger) // .cg/ext, in .cg
	for _, p := range []string{ledger, ext, filepath.Dir(ext)} {
		if _, err := os.Lstat(p); err != nil {
			continue
		}
		_, err := os.Stat(p)
		return p == ledger || err != nil
	}
	return false
}

// HookConflict is one hook install path two extensions would both have.
type HookConflict struct {
	Path string
	// First and Second are the two extensions, in name order.
	First, Second string
	// NotApplied is the one of them the run doesn't apply, "" when it applies
	// both.
	NotApplied string
	// Unreadable says NotApplied's ledger can't be read, so cg can't tell
	// whether it has the path.
	Unreadable bool
}

// CheckHooks returns the hook paths an incoming extension would share with
// another incoming one or with an installed one (recorded, see RecordedHooks),
// each pair once, in a stable order. An incoming extension's recorded paths
// don't count: its new manifest replaces them. A hand-edited .cg.json can list
// one name twice, from two repos; the run applies both manifests, so the paths
// of both count.
func CheckHooks(recorded map[string]HookPaths, manifests []*Manifest) []HookConflict {
	final := maps.Clone(recorded)
	if final == nil {
		final = map[string]HookPaths{}
	}
	incoming := map[string]bool{}
	for _, m := range manifests {
		h := HookPaths{name: m.Name}
		if incoming[m.Name] {
			h = final[m.Name]
		}
		h.addManifest(m)
		final[m.Name], incoming[m.Name] = h, true
	}
	var out []HookConflict
	for name := range incoming {
		for _, p := range final[name].paths {
			for other, h := range final {
				both := incoming[other]
				if other == name || (both && other < name) || !h.has(p) {
					continue // itself, or reported from other's side
				}
				c := HookConflict{Path: p, First: min(name, other), Second: max(name, other)}
				if !both {
					c.NotApplied, c.Unreadable = other, h.Unreadable
				}
				out = append(out, c)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.First != b.First {
			return a.First < b.First
		}
		return a.Second < b.Second
	})
	return out
}

// KeptHook is a hook path Reverse must leave alone, because Other has it too.
type KeptHook struct {
	Path  string
	Other string
	// Unreadable says Other's ledger can't be read.
	Unreadable bool
}

// KeepOthersHooks returns l without the hook paths another extension in
// recorded has, so that reversing the result deletes and unregisters none of
// them, and the paths it left out. l itself isn't changed.
func KeepOthersHooks(l *Ledger, recorded map[string]HookPaths) (*Ledger, []KeptHook) {
	var kept []KeptHook
	// owned reports whether another extension has p, and whether under this
	// very spelling.
	owned := func(p string) (same, exact bool) {
		for _, other := range slices.Sorted(maps.Keys(recorded)) {
			h := recorded[other]
			if other == l.Name || !h.has(p) {
				continue
			}
			same, exact = true, exact || h.hasExactly(p)
			if k := (KeptHook{Path: p, Other: other, Unreadable: h.Unreadable}); !slices.Contains(kept, k) {
				kept = append(kept, k)
			}
		}
		return same, exact
	}
	out := *l
	out.Hooks, out.GitHooks, out.keepFiles = nil, nil, maps.Clone(l.keepFiles)
	for _, h := range l.Hooks {
		same, exact := owned(h.Wrapper)
		if exact {
			continue
		}
		if same {
			// The other extension's file under a spelling only l registered:
			// that registration goes, the file stays.
			if out.keepFiles == nil {
				out.keepFiles = map[string]bool{}
			}
			out.keepFiles[h.Wrapper] = true
		}
		out.Hooks = append(out.Hooks, h)
	}
	for _, g := range l.GitHooks {
		if same, _ := owned(g); !same {
			out.GitHooks = append(out.GitHooks, g)
		}
	}
	return &out, kept
}

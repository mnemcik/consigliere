package extension

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/mnemcik/consigliere/internal/githooks"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// InstallPaths are the files one extension has in a workspace. Its hook install
// paths are its hook wrappers and git-hook scripts. The extension name prefixes the file
// name in each, but names and file names may both contain "-", so one path can
// be the install path of two extensions (#415): .claude/hooks/a-b-x.sh is a's
// b-x.sh and a-b's x.sh. cg therefore asks who has a path before it writes or
// deletes one. CheckHooks compares the hook paths, CheckFiles the other
// files.
type InstallPaths struct {
	name  string
	paths []string
	// copies are its notes and templates, skills its managed skill files.
	copies, skills []string
	// Unreadable says the extension's ledger exists but can't be read. Such an
	// extension counts as having every path an install could write for it.
	Unreadable bool
}

// mayHaveHook reports whether p may be one file with a hook path of the
// extension. It is for refusing (places.mayHave).
func (h *InstallPaths) mayHaveHook(at *places, p string) bool {
	return h.mayHaveForm(p) || at.mayHave(h.paths, p)
}

// mayHaveForm reports whether the extension's ledger can't be read, and p may be
// one file with a path of the form an install writes for it.
func (h *InstallPaths) mayHaveForm(p string) bool {
	if !h.Unreadable {
		return false
	}
	key := destKey(CleanDest(p))
	if file, ok := strings.CutPrefix(key, hooksDirRel+"/"+h.name+"-"); ok {
		return !strings.Contains(file, "/")
	}
	rest, ok := strings.CutPrefix(key, githooks.DirRel+"/")
	if !ok {
		return false
	}
	dir, file, _ := strings.Cut(rest, "/")
	hook, ok := strings.CutSuffix(dir, ".d")
	return ok && ValidName(hook) && strings.HasPrefix(file, h.name+"-") && !strings.Contains(file, "/")
}

// hasFile reports whether p is one file on disk with a file of the extension. It
// is for keeping (places.has).
func (h *InstallPaths) hasFile(at *places, p string) bool {
	return h.mayHaveForm(p) || at.has(h.paths, p) || at.has(h.copies, p) || at.has(h.skills, p)
}

// addManifest adds the hook paths an install of m writes, each once: one
// wrapper may serve several entries.
func (h *InstallPaths) addManifest(m *Manifest) {
	add := func(p string) {
		if !containsStr(h.paths, p) {
			h.paths = append(h.paths, p)
		}
	}
	hooks, gitHooks := hookDests(m)
	for _, p := range slices.Concat(hooks, gitHooks) {
		add(p)
	}
}

// hookDests are the install paths of m's hook wrappers, each once, and of its
// git-hook scripts.
func hookDests(m *Manifest) (hooks, gitHooks []string) {
	for _, w := range m.Contributes.Hooks {
		if p := hookDestRel(m.Name, w.Wrapper); !containsStr(hooks, p) {
			hooks = append(hooks, p)
		}
	}
	for _, g := range m.Contributes.GitHooks {
		gitHooks = append(gitHooks, gitHookDestRel(m.Name, g))
	}
	return hooks, gitHooks
}

// RecordedPaths returns, by extension name, the files the installed
// extensions' ledgers in the workspace at root record. An extension with no
// ledger has none, and neither has an entry whose name isn't valid: no path is
// built from such a name.
func RecordedPaths(root string, installed []workspace.ExtensionRef) map[string]InstallPaths {
	out := map[string]InstallPaths{}
	for i := range installed {
		name := installed[i].Name
		if !ValidName(name) {
			continue
		}
		h := InstallPaths{name: installed[i].InstalledAs()}
		l, err := LoadInstalledLedger(root, &installed[i])
		switch {
		case err != nil:
			h.Unreadable = true
		case l != nil:
			for _, w := range l.Hooks {
				h.paths = append(h.paths, w.Wrapper)
			}
			h.paths = append(h.paths, l.GitHooks...)
			h.copies = slices.Concat(l.Notes, l.Templates)
			for _, s := range l.Skills {
				h.skills = append(h.skills, s.Files...)
			}
		}
		out[name] = h
	}
	return out
}

// LoadInstalledLedger is EntryLedger with a clear error: a ledger
// hidden by a dangling symlink, its own or a folder's, or by a file in a folder's
// place is one that can't be read, not a missing one. Every error names the ledger file and says what to do.
func LoadInstalledLedger(root string, e *workspace.ExtensionRef) (*Ledger, error) {
	name := e.InstalledAs()
	l, err := EntryLedger(root, e)
	if err == nil && l == nil && ledgerLeadsNowhere(root, name) {
		err = &fs.PathError{Op: "open", Path: LedgerPath(root, name), Err: errors.New("a link in its path leads to nothing, or a file is in a folder's place")}
	}
	if err == nil {
		return l, nil
	}
	file := ledgerSubdir + "/" + name + ".json"
	fix := "restore it from git"
	var pathErr *fs.PathError
	var syntaxErr *json.SyntaxError
	var typeErr *json.UnmarshalTypeError
	switch {
	case errors.As(err, &pathErr):
		if errors.Is(err, fs.ErrPermission) {
			fix = "make it readable"
		}
		err = pathErr.Err // without the path, which file names
	case errors.As(err, &syntaxErr), errors.As(err, &typeErr):
	default:
		return nil, err // validate's, which name the file and the fix
	}
	return nil, fmt.Errorf("%s can't be read (%w); %s, then run the command again", file, err, fix)
}

// ledgerLeadsNowhere reports whether name's ledger, which LoadLedger didn't
// find, has an entry all the same, or lies in a folder whose entry leads to
// nothing, a dangling symlink, or to a file (Git for Windows can check a link
// out as one). LoadLedger can't tell that from an extension with no ledger.
func ledgerLeadsNowhere(root, name string) bool {
	ledger := LedgerPath(root, name)
	ext := filepath.Dir(ledger) // .cg/ext, in .cg
	for _, p := range []string{ledger, ext, filepath.Dir(ext)} {
		if _, err := os.Lstat(p); err != nil {
			continue
		}
		info, err := os.Stat(p)
		return p == ledger || err != nil || !info.IsDir()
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

// CheckHooks returns the hook paths an incoming extension would, on some system,
// share with another incoming one or with an installed one (recorded, see RecordedPaths),
// each pair once, in a stable order. An incoming extension's recorded paths
// don't count: its new manifest replaces them. A hand-edited .cg.json can list
// one name twice, from two repos; the run applies both manifests, so the paths
// of both count.
func CheckHooks(root string, recorded map[string]InstallPaths, manifests []*Manifest) []HookConflict {
	final := maps.Clone(recorded)
	if final == nil {
		final = map[string]InstallPaths{}
	}
	incoming := map[string]bool{}
	for _, m := range manifests {
		h := InstallPaths{name: m.Name}
		if incoming[m.Name] {
			h = final[m.Name]
		}
		h.addManifest(m)
		final[m.Name], incoming[m.Name] = h, true
	}
	at := newPlaces(root)
	var out []HookConflict
	for name := range incoming {
		for _, p := range final[name].paths {
			for other, h := range final {
				both := incoming[other]
				if other == name || (both && other < name) || !h.mayHaveHook(at, p) {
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

// KeptFile is a file Reverse must leave alone, because Other has it too.
type KeptFile struct {
	Path  string
	Other string
	// Unreadable says Other's ledger can't be read.
	Unreadable bool
}

// othersWith returns an entry for each extension in recorded, other than name,
// that has a file at p, by where it leads. One whose ledger can't be read may
// have any file that exists.
func othersWith(at *places, recorded map[string]InstallPaths, name, p string) []KeptFile {
	var out []KeptFile
	for _, other := range slices.Sorted(maps.Keys(recorded)) {
		h := recorded[other]
		if other == name {
			continue
		}
		if h.hasFile(at, p) || (h.Unreadable && onDisk(at.root, p)) {
			out = append(out, KeptFile{Path: p, Other: other, Unreadable: h.Unreadable})
		}
	}
	return out
}

// KeepOthersFiles returns l without the hook paths, notes and templates another
// extension in recorded has, so that reversing the result deletes and
// unregisters none of them, and the paths it left out. l itself isn't changed.
func KeepOthersFiles(root string, l *Ledger, recorded map[string]InstallPaths) (*Ledger, []KeptFile) {
	var kept []KeptFile
	at := newPlaces(root)
	// owned reports whether another extension has the hook file p, and whether
	// its registration may be that extension's too.
	owned := func(p string) (same, exact bool) {
		for _, other := range slices.Sorted(maps.Keys(recorded)) {
			h := recorded[other]
			if other == l.Name || !h.hasFile(at, p) {
				continue
			}
			same, exact = true, exact || h.Unreadable || containsStr(h.paths, p)
			if k := (KeptFile{Path: p, Other: other, Unreadable: h.Unreadable}); !slices.Contains(kept, k) {
				kept = append(kept, k)
			}
		}
		return same, exact
	}
	// others leaves out of copies (notes or templates) the files another
	// extension has, a hook path included: an older cg installed a note there.
	others := func(copies []string) []string {
		return slices.DeleteFunc(slices.Clone(copies), func(p string) bool {
			with := othersWith(at, recorded, l.Name, p)
			kept = append(kept, with...)
			return len(with) > 0
		})
	}
	out := *l
	out.Notes, out.Templates = others(l.Notes), others(l.Templates)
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

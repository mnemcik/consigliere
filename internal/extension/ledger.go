package extension

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mnemcik/consigliere/internal/githooks"
	"github.com/mnemcik/consigliere/internal/jsonx"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// ledgerSubdir is the per-workspace directory holding one ledger file per
// installed extension: <workspace>/.cg/ext/<name>.json.
const ledgerSubdir = ".cg/ext"

// Ledger records exactly what an install applied to a given workspace so remove
// is precise and update can diff. It lives in the workspace (not the shared
// clone) because one clone may back several workspaces (DEC-002).
//
// M2 defines and round-trips the ledger; the contribution-point fields are
// populated when contribution application lands (M4). An install that applies no
// contributions writes no ledger, so there is never a ledger with nothing to
// reverse.
type Ledger struct {
	Name             string       `json:"name"`
	Version          string       `json:"version"`
	ClaudeMDSections []string     `json:"claudeMdSections,omitempty"`
	Notes            []string     `json:"notes,omitempty"`
	Hooks            []LedgerHook `json:"hooks,omitempty"`
	Templates        []string     `json:"templates,omitempty"`
	// Commands are the manifest's command entries (not file-backed). Dispatch
	// reads them, and runs one only when the extension's manifest in its
	// pinned tree declares it too.
	Commands []CommandContribution `json:"commands,omitempty"`
	// Launcher is the manifest's launcher entry (not file-backed, like
	// Commands); `cg start` reads it to find the binary to run.
	Launcher  []LauncherContribution `json:"launcher,omitempty"`
	IndexRows []LedgerIndexRow       `json:"indexRows,omitempty"`
	// GitHooks are the workspace-relative paths of installed git-hook scripts.
	GitHooks []string `json:"gitHooks,omitempty"`
	// Gitignore are the ids of the ext:<name>:gitignore blocks in .gitignore.
	Gitignore []string `json:"gitignore,omitempty"`
	// Skills are the skills installed, each with its targets and the
	// workspace-relative path of every managed file. A skill's files are
	// found from this list, never by path prefix; their bases are in Files.
	Skills []LedgerSkill `json:"skills,omitempty"`
	// Files maps each copied note and template destination, and each managed
	// skill file, to the blob id of
	// the version cg last wrote: the base for deciding, on update and remove,
	// whether the user changed it (see ownership.go). A ledger written before
	// cg recorded it has none.
	Files map[string]string `json:"files,omitempty"`
	// Pending lists copied files both the user and the extension changed. cg
	// left the user's version; `cg extension resolve` settles each one.
	Pending []PendingFile `json:"pending,omitempty"`

	// keepFiles lists hook wrappers whose file Reverse keeps while it still
	// unregisters them: they name, under another spelling, a file the new
	// version has (set by OrphanLedger) or another extension's file (#415, set
	// by KeepOthersFiles).
	keepFiles map[string]bool
	// linked are, in OrphanLedger's result, the dropped files that aren't
	// deleted because they are one file with one of next, the new version's; and
	// in a ledger SettleRenames settled, hook files it found to be such a link.
	linked []linkedFile
	next   []string

	// was is the name the workspace still has the extension under while a run
	// renames it (EntryLedger), and "" otherwise.
	was string
}

// HasContentIDs reports whether the ledger records the content ids of the
// files cg wrote (Files). A ledger with skills always does, even when no
// file was written (skills.targets []), which leaves Files empty and so
// absent from the file.
func (l *Ledger) HasContentIDs() bool {
	return l.Files != nil || len(l.Skills) > 0
}

// LedgerSkill records one installed skill.
type LedgerSkill struct {
	Name    string   `json:"name"`
	Targets []string `json:"targets"`
	Files   []string `json:"files,omitempty"`
}

// LedgerHook records an installed hook wrapper so remove can delete it and
// unregister it from settings.json.
type LedgerHook struct {
	Event   string `json:"event"`
	Wrapper string `json:"wrapper"`
}

// LedgerIndexRow records an INDEX.md pointer region added for an extension so
// remove can excise exactly that region.
type LedgerIndexRow struct {
	File   string `json:"file"`
	Marker string `json:"marker"`
}

// LedgerPath is the ledger file path for the named extension in a workspace.
// name must be a validated extension name (matching the manifest's nameRe —
// [a-z0-9-]+); callers obtain it from a manifest passed through
// Manifest.Validate, so it never contains path separators or "..".
func LedgerPath(root, name string) string {
	return filepath.Join(root, filepath.FromSlash(ledgerFile(name)))
}

// ledgerFile is LedgerPath relative to the workspace, slash-separated.
func ledgerFile(name string) string { return ledgerSubdir + "/" + name + ".json" }

// EntryLedger reads the ledger of an extension .cg.json lists. Every reader of
// an installed extension's ledger goes through it, so none has to know about a
// rename: during one, the ledger is read under the old name (e.Was) and comes
// back with the new one. Hook paths and index markers in it stay what they are
// on disk.
func EntryLedger(root string, e *workspace.ExtensionRef) (*Ledger, error) {
	l, err := LoadLedger(root, e.InstalledAs())
	if err != nil || l == nil || e.Was == "" {
		return l, err
	}
	l.Name, l.was = e.Name, e.Was
	return l, nil
}

// LoadLedger reads the ledger for name. A missing ledger is not an error:
// it returns (nil, nil), meaning "nothing recorded for this extension".
//
// The ledger is committed in the workspace, so it is checked against the
// rules an install meets when it writes one (see validate): an invalid name
// is refused before anything is read, and a ledger that fails a rule is
// refused whole, so no caller acts on any part of it.
func LoadLedger(root, name string) (*Ledger, error) {
	if !ValidName(name) {
		return nil, fmt.Errorf("extension name %q isn't a valid extension name (%s)", session.Neutralise(name), nameRe.String())
	}
	data, err := workspace.ReadManaged(LedgerPath(root, name))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var l Ledger
	if err := jsonx.Unmarshal(data, &l); err != nil {
		return nil, err
	}
	if err := l.validate(name); err != nil {
		return nil, err
	}
	return &l, nil
}

// validate checks a loaded ledger against the rules a ledger cg writes meets:
// its name is the name it was loaded for, its ids and binaries are valid
// names, every path it records is a workspace path, and its skill entries pass
// validLedgerSkills.
func (l *Ledger) validate(name string) error {
	file := ledgerSubdir + "/" + name + ".json"
	fix := "restore " + file + " from git, or correct or delete that entry in it, then run the command again"
	if l.Name != name {
		return fmt.Errorf("%s records the name %q, not %q; %s", file, session.Neutralise(l.Name), name, fix)
	}
	bad := func(field, v, rule string) error {
		return fmt.Errorf("%s records %s %q, which isn't %s; %s", file, field, session.Neutralise(v), rule, fix)
	}
	const nameRule = "a valid name ([a-z0-9-])"
	const pathRule = "a relative path inside the workspace"
	for _, id := range l.ClaudeMDSections {
		if !ValidName(id) {
			return bad("the section id", id, nameRule)
		}
	}
	for _, id := range l.Gitignore {
		if !ValidName(id) {
			return bad("the gitignore id", id, nameRule)
		}
	}
	for _, c := range l.Commands {
		if !ValidName(c.Binary) {
			return bad("the command binary", c.Binary, nameRule)
		}
	}
	for _, c := range l.Launcher {
		if !ValidName(c.Binary) {
			return bad("the launcher binary", c.Binary, nameRule)
		}
	}
	paths := [][2]string{}
	add := func(field string, vs ...string) {
		for _, v := range vs {
			paths = append(paths, [2]string{field, v})
		}
	}
	add("the note", l.Notes...)
	add("the template", l.Templates...)
	for _, h := range l.Hooks {
		if !hookInstallForm(name, h.Wrapper) {
			return bad("the hook wrapper", h.Wrapper, "the path an install writes ("+hooksDirRel+"/"+name+"-<file>)")
		}
	}
	for _, g := range l.GitHooks {
		if !gitHookInstallForm(name, g) {
			return bad("the git hook", g, "the path an install writes ("+githooks.DirRel+"/<hook>.d/"+name+"-<file>)")
		}
	}
	keys := make([]string, 0, len(l.Files))
	for k := range l.Files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	add("the file", keys...)
	for _, p := range l.Pending {
		add("the pending file", p.Dest)
	}
	for _, r := range l.IndexRows {
		add("the index file", r.File)
	}
	for _, p := range paths {
		if !validWorkspacePath(p[1]) {
			return bad(p[0], p[1], pathRule)
		}
	}
	return checkLedgerSkills(l, true)
}

// hookInstallForm reports whether p is a hook wrapper path as an install
// writes it for extension name (hookDestRel): .claude/hooks/<name>-<file>.
func hookInstallForm(name, p string) bool {
	file, ok := strings.CutPrefix(p, hooksDirRel+"/"+name+"-")
	return ok && installFile(name, file)
}

// gitHookInstallForm reports whether p is a git-hook script path as an install
// writes it for extension name (gitHookDestRel):
// .cg/git-hooks/<hook>.d/<name>-<file>.
func gitHookInstallForm(name, p string) bool {
	rest, ok := strings.CutPrefix(p, githooks.DirRel+"/")
	if !ok {
		return false
	}
	dir, file, ok := strings.Cut(rest, "/")
	if !ok {
		return false
	}
	hook, ok := strings.CutSuffix(dir, ".d")
	if !ok || !ValidName(hook) {
		return false
	}
	file, ok = strings.CutPrefix(file, name+"-")
	return ok && installFile(name, file)
}

// installFile reports whether f is an install file name for extension name
// (#406 A5): one path component, not made only of dots and spaces (on Windows
// such a name would be <name>- itself), and <name>-<file> is a workspace path.
// The ledger check and Manifest.Validate apply this one rule.
func installFile(name, f string) bool {
	return strings.TrimRight(f, " .") != "" && !strings.ContainsAny(f, `/\`) && validWorkspacePath(name+"-"+f)
}

// validWorkspacePath reports whether p, a path a ledger records, is inside the
// workspace both as CleanSubdir reads it (trimmed) and as recorded, the value
// cg joins to the workspace root and removes (#406 A4): the recorded value,
// with either separator and cleaned but not trimmed, has no root, drive or
// ".." leaving the workspace, and no segment that is empty, "." or ".." once
// trailing spaces and dots are removed, as Windows resolves a path. A spelling
// such as "./notes/x.md" is valid; the ledger keeps a manifest's spelling.
func validWorkspacePath(p string) bool {
	if clean, err := CleanSubdir(p); err != nil || clean == "" {
		return false
	}
	slash := strings.ReplaceAll(p, `\`, "/")
	if rooted(slash) {
		return false
	}
	cleaned := path.Clean(slash)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return false
	}
	for _, seg := range strings.Split(cleaned, "/") {
		if t := strings.TrimRight(seg, " ."); t == "" {
			return false // "", ".", "..", "...", ".. ", ". " all trim to ""
		}
	}
	return true
}

// Save writes the ledger, creating .cg/ext/ as needed.
func (l *Ledger) Save(root string) error {
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(root, ledgerFile(l.Name), append(data, '\n'), 0o644)
}

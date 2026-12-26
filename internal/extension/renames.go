package extension

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
)

// An extension's new version can have a file under a name that differs from the
// recorded one only in ways destKey ignores, such as letter case. Where the disk
// ignores them too, as macOS and Windows do for letter case, both names are one
// file, so handling the old one as dropped would delete the new one. SettleRenames settles this once, before anything is
// planned: it gives the old ledger the new names, so no later step sees a rename.

// diskRename is a file whose directory entry gets the name the extension now
// has for it. Both are paths in one folder of the workspace. entry is what from
// was when that was decided.
type diskRename struct {
	from, to string
	entry    fs.FileInfo
}

// SettleRenames replaces opts.Old, and opts.LegacyBases, with copies in which
// every hook wrapper, git-hook script, note and template that m, read from
// manifestDir, only renames has its new name. It also notes in opts the hook
// names whose registrations go, and the files to rename on disk: those that are
// recorded, by m's ledger or, for a file that moves to m, by another's
// (opts.Others). It changes nothing in the workspace.
//
// Skill files are included only when they were, or become, a note or template;
// renames within a skill are planSkills'.
func SettleRenames(root, manifestDir string, m *Manifest, opts *ApplyOptions) {
	at := newPlaces(root)
	hooks, gitHooks := hookDests(m)
	for _, dest := range slices.Concat(hooks, gitHooks, copyDests(m)) {
		for name, h := range opts.Others {
			if name != m.Name && (hasEntry(root, h.paths, dest) || hasEntry(root, h.copies, dest)) {
				opts.addDiskRename(root, dest)
				break
			}
		}
	}
	if opts.Old == nil {
		return
	}
	s := &settler{at: at, old: opts.Old.clone(), legacy: maps.Clone(opts.LegacyBases)}
	var recorded []string // destinations the old ledger has too, by their new names
	settle := func(dests, olds []string, rename func(from, to string, both bool)) {
		byKey := map[string][]string{}
		for _, o := range olds {
			k := destKey(CleanDest(o))
			byKey[k] = append(byKey[k], o)
		}
		for _, dest := range dests {
			from, known := s.oldName(dest, byKey[destKey(CleanDest(dest))])
			if !known {
				continue
			}
			recorded = append(recorded, dest)
			if from != "" {
				rename(from, dest, twoEntries(root, from, dest))
			}
		}
	}

	oldHooks := make([]string, len(s.old.Hooks))
	for i, h := range s.old.Hooks {
		oldHooks[i] = h.Wrapper
	}
	settle(hooks, oldHooks, func(from, to string, both bool) {
		if both {
			s.old.linked = append(s.old.linked, linkedFile{path: from, hook: true, with: to})
		}
		for i := range s.old.Hooks {
			if s.old.Hooks[i].Wrapper == from {
				s.old.Hooks[i].Wrapper = to
			}
		}
		opts.renamedHooks = append(opts.renamedHooks, from)
	})
	settle(gitHooks, s.old.GitHooks, func(from, to string, both bool) {
		if both {
			s.old.linked = append(s.old.linked, linkedFile{path: from, hook: true, with: to})
		}
		replaceDest(s.old.GitHooks, from, to)
	})

	copies := slices.Concat(s.old.Notes, s.old.Templates)
	settle(copyDests(m), slices.Concat(copies, slices.Sorted(maps.Keys(oldSkillFiles(s.old)))), s.renameFile)
	if len(copies) > 0 {
		// An error here is planSkills' to report.
		skillFiles, _ := SkillFiles(manifestDir, m, skillTargetsOf(opts))
		settle(skillFiles, copies, s.renameFile)
	}

	opts.Old, opts.LegacyBases = s.old, s.legacy
	for _, dest := range recorded {
		opts.addDiskRename(root, dest)
	}
}

// addDiskRename notes that the file at dest gets dest's name on disk, once, when
// it has another.
func (o *ApplyOptions) addDiskRename(root, dest string) {
	name, to := entryName(root, dest), CleanDest(dest)
	if name == "" {
		return
	}
	from := path.Join(path.Dir(to), name)
	if slices.ContainsFunc(o.diskRenames, func(r diskRename) bool { return r.from == from && r.to == to }) {
		return
	}
	info, err := os.Lstat(filepath.Join(root, filepath.FromSlash(from)))
	if err != nil {
		return
	}
	os.SameFile(info, info) // Windows reads a file's identity at its first comparison
	o.diskRenames = append(o.diskRenames, diskRename{from: from, to: to, entry: info})
}

// hasEntry reports whether dest is the directory entry of one of rels. A link to
// one of them, or another hard link, is an entry of its own, maybe the user's,
// also when the two names differ only by letter case.
func hasEntry(root string, rels []string, dest string) bool {
	entry := func(rel string) (file, dir fs.FileInfo, err error) {
		abs := filepath.Join(root, filepath.FromSlash(CleanDest(rel)))
		if file, err = os.Lstat(abs); err == nil {
			dir, err = os.Stat(filepath.Dir(abs))
		}
		return file, dir, err
	}
	file, dir, err := entry(dest)
	if err != nil {
		return false
	}
	return slices.ContainsFunc(rels, func(rel string) bool {
		if destKey(path.Base(CleanDest(rel))) != destKey(path.Base(CleanDest(dest))) {
			return false
		}
		f, d, err := entry(rel)
		return err == nil && os.SameFile(file, f) && os.SameFile(dir, d) && !separateNames(root, rel, dest)
	})
}

// twoEntries reports whether a is there as an entry that isn't b's: b has its own,
// or a is a link to b, which isn't there.
func twoEntries(root, a, b string) bool {
	if !onDisk(root, b) {
		return isLink(filepath.Join(root, filepath.FromSlash(CleanDest(a))))
	}
	return onDisk(root, a) && !hasEntry(root, []string{a}, b)
}

// separateNames reports whether the folder that a and b are both in, by whatever
// path, has an entry for each of their names, or can't be listed.
func separateNames(root, a, b string) bool {
	a, b = CleanDest(a), CleanDest(b)
	if path.Base(a) == path.Base(b) {
		return false
	}
	entries, err := os.ReadDir(filepath.Dir(filepath.Join(root, filepath.FromSlash(b))))
	if err != nil {
		return true
	}
	has := func(name string) bool {
		return slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == name })
	}
	return has(path.Base(a)) && has(path.Base(b))
}

type settler struct {
	at     *places
	old    *Ledger
	legacy map[string]string
}

// oldName returns which of olds, recorded names with dest's destKey, dest is a
// rename of, "" when one of them is dest itself. known is false when dest is
// none of them.
func (s *settler) oldName(dest string, olds []string) (from string, known bool) {
	if containsDest(olds, dest) {
		return "", true
	}
	for _, o := range olds {
		if s.at.renamed(o, dest) {
			from = o // the last one is what an older cg wrote last
		}
	}
	return from, from != ""
}

// renamed reports whether a file recorded as old is now called dest: the names
// have one destKey, and dest leads to the file that has the name old, or there is
// no such file. Otherwise, as on Linux, the two are separate files.
func (ps *places) renamed(old, dest string) bool {
	if destKey(CleanDest(old)) != destKey(CleanDest(dest)) {
		return false
	}
	info, err := os.Lstat(filepath.Join(ps.root, filepath.FromSlash(old)))
	if err != nil || info.IsDir() {
		return true
	}
	if ps.has([]string{old}, dest) {
		return true
	}
	at, err := os.Lstat(filepath.Join(ps.root, filepath.FromSlash(dest))) // a link to nothing
	return err == nil && os.SameFile(info, at)
}

// renameFile gives a copied file, or a skill file that becomes one, its new name
// in the old ledger. With both, each name has an entry on disk, one a link to the
// other that the user made: the new name gets the old one's record, and the old
// one stays recorded, so that it is handled as dropped.
func (s *settler) renameFile(from, to string, both bool) {
	if both {
		s.old.Templates = append(s.old.Templates, to)
		if id := lookupDest(s.old.Files, from); id != "" {
			s.old.Files[to] = id
		}
		if id := lookupDest(s.legacy, from); id != "" {
			s.legacy[to] = id
		}
		return
	}
	replaceDest(s.old.Notes, from, to)
	replaceDest(s.old.Templates, from, to)
	for i := range s.old.Skills {
		files := s.old.Skills[i].Files
		if n := slices.Index(files, from); n >= 0 {
			// It is no skill file under a name outside the skill's folder.
			s.old.Skills[i].Files = slices.Delete(files, n, n+1)
			s.old.Templates = append(s.old.Templates, to)
		}
	}
	for i := range s.old.Pending {
		if CleanDest(s.old.Pending[i].Dest) == CleanDest(from) {
			s.old.Pending[i].Dest = to
		}
	}
	renameKey(s.old.Files, from, to)
	renameKey(s.legacy, from, to)
}

func replaceDest(dests []string, from, to string) {
	for i, d := range dests {
		if CleanDest(d) == CleanDest(from) {
			dests[i] = to
		}
	}
}

func renameKey(m map[string]string, from, to string) {
	id := lookupDest(m, from)
	maps.DeleteFunc(m, func(k, _ string) bool { return CleanDest(k) == CleanDest(from) })
	if id != "" {
		m[to] = id
	}
}

// clone is a copy of l whose names can be changed without changing l.
func (l *Ledger) clone() *Ledger {
	out := *l
	out.Notes, out.Templates = slices.Clone(l.Notes), slices.Clone(l.Templates)
	out.Hooks, out.GitHooks = slices.Clone(l.Hooks), slices.Clone(l.GitHooks)
	out.Skills, out.Pending = slices.Clone(l.Skills), slices.Clone(l.Pending)
	for i := range out.Skills {
		out.Skills[i].Files = slices.Clone(out.Skills[i].Files)
	}
	out.Files = maps.Clone(l.Files)
	return &out
}

// entryName is the name that the file at rel has in its folder when that isn't
// rel's own but differs from it only in ways destKey ignores, and "" otherwise.
// No link is followed.
func entryName(root, rel string) string {
	abs := filepath.Join(root, filepath.FromSlash(CleanDest(rel)))
	base := path.Base(CleanDest(rel))
	if runtime.GOOS == osWindows && (strings.TrimRight(base, " .") != base || strings.Contains(base, ":")) {
		return "" // a name no file has there
	}
	info, err := os.Lstat(abs)
	if err != nil || info.IsDir() {
		return ""
	}
	entries, err := os.ReadDir(filepath.Dir(abs))
	if err != nil {
		return ""
	}
	if slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return e.Name() == base }) {
		return ""
	}
	for _, e := range entries {
		if destKey(e.Name()) != destKey(base) {
			continue
		}
		if at, err := os.Lstat(filepath.Join(filepath.Dir(abs), e.Name())); err == nil && os.SameFile(info, at) {
			return e.Name()
		}
	}
	return ""
}

// renameOnDisk gives the files in rs their new names. snap undoes it. It stops
// when another program changed one since the rename was decided: the new name
// could be a different file by now, which the rename would replace.
func renameOnDisk(root string, rs []diskRename, snap *snapshot) error {
	for _, r := range rs {
		now, err := os.Lstat(filepath.Join(root, filepath.FromSlash(r.from)))
		if err != nil || !os.SameFile(now, r.entry) || entryName(root, r.to) != path.Base(r.from) {
			return fmt.Errorf("%s changed while cg was running; run the command again", session.Neutralise(r.from))
		}
		if err := renameFile(root, r.from, r.to); err != nil {
			return fmt.Errorf("renaming %s to %s: %w", session.Neutralise(r.from), session.Neutralise(r.to), err)
		}
		snap.renames = append(snap.renames, r)
	}
	return nil
}

// undo gives the file its old name back, only while both names are still one
// file: another program's file isn't replaced.
func (r diskRename) undo(root string) error {
	if entryName(root, r.from) == path.Base(r.to) {
		return renameFile(root, r.to, r.from)
	}
	// In a folder that can't be read, the names can't be told.
	from := filepath.Join(root, filepath.FromSlash(r.from))
	if _, err := os.Lstat(from); err != nil && !missing(err) {
		return err
	}
	_, err := os.ReadDir(filepath.Dir(from))
	return err
}

// reportRenames says for which files in rs git still has the old name, and how
// to change that. A file system that kept the old name on disk changed nothing.
func reportRenames(ctx context.Context, root string, rs []diskRename, report *SkillReport) {
	if report == nil || len(rs) == 0 {
		return
	}
	rootReal, err := resolvePath(root)
	if err != nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	raw, err := gitx.RunRaw(ctx, rootReal, "ls-files", "-z")
	if err != nil {
		return // no git repository, so nothing tracks a name
	}
	tracked := map[string][]string{}
	for _, t := range strings.Split(string(raw), "\x00") {
		tracked[destKey(t)] = append(tracked[destKey(t)], t)
	}
	for _, r := range rs {
		if entryName(root, r.to) != "" {
			continue
		}
		dir, base := path.Dir(r.to), path.Base(r.to)
		if at, ok := realRel(root, rootReal, dir); ok { // git doesn't see through links
			dir = at
		}
		for _, t := range tracked[destKey(path.Join(dir, base))] {
			if entryName(rootReal, t) != base {
				continue // the new name itself, or a file of its own
			}
			to := path.Join(path.Dir(t), base)
			if session.Printable(t) && session.Printable(to) {
				report.notice("renamed %s to %s; git still tracks the old name, so run `git mv --force -- %s %s` from the workspace root before you commit",
					t, to, gitMvWord(t), gitMvWord(to))
			} else {
				report.notice("renamed %s to %s; git still tracks the old name, so rename it with git mv --force from the workspace root before you commit "+
					"(its path holds characters cg doesn't print, shown as ?, so no command is given)", session.Neutralise(t), session.Neutralise(to))
			}
		}
	}
}

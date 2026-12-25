package extension

import (
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// A file that an extension's new version drops, or that a removed extension
// recorded, stays on disk when it is one file with a file somebody still has.
// There are two ways to be one file, and staying decides for every kind of file
// what the user is told:
//
//   - The two paths name one directory entry, by letter case or through a linked
//     folder. The file is then the other's, and dropping the path leaves nothing.
//   - The dropped path is a link to the other file, or the other way round. Its
//     entry is then left behind, and nobody records it.

// staying decides about the dropped files of extension name.
type staying struct {
	at     *places
	name   string
	next   []string                // the files name has now
	others map[string]InstallPaths // the files recorded for all extensions
	report *SkillReport
}

// linkedFile is a dropped file that may be one with a file somebody still has.
type linkedFile struct {
	path string
	// hook says it is a hook file: of an extension whose ledger can't be read,
	// only a path an install would give it counts for one.
	hook bool
	// with is the file it was one with before the new version was written, for a
	// file that stays whether or not writing separated the two.
	with string
}

// keep reports whether f stays, and adds what there is to say about that to the
// report, once for each entry.
func (s *staying) keep(f linkedFile) bool {
	dest := f.path
	root, there := s.at.root, onDisk(s.at.root, dest)
	with, by := "", "" // the file dest is one file with, and the other extension that has it
	if n := slices.IndexFunc(s.next, func(f string) bool { return s.at.one(f, dest) }); n >= 0 {
		if !there || hasEntry(root, s.next, dest) {
			return true
		}
		with = s.next[n]
	} else if f.with != "" {
		if !there {
			return true
		}
		with = f.with
	}
	var theirs []KeptFile
	for _, other := range slices.Sorted(maps.Keys(s.others)) {
		h := s.others[other]
		if other == s.name {
			continue
		}
		files := slices.Concat(h.paths, h.copies, h.skills)
		n := slices.IndexFunc(files, func(f string) bool { return s.at.one(f, dest) })
		switch {
		case h.mayHaveForm(dest), h.Unreadable && there && !f.hook, n >= 0 && (!there || hasEntry(root, files, dest)):
			theirs = append(theirs, KeptFile{Path: dest, Other: other, Unreadable: h.Unreadable})
		case n >= 0 && with == "":
			with, by = files[n], other
		}
	}
	if with == "" && len(theirs) == 0 {
		return false
	}
	if s.report == nil || containsDest(s.report.stayed, dest) || hasEntry(root, s.report.stayed, dest) {
		return true
	}
	s.report.stayed = append(s.report.stayed, dest)
	if len(theirs) > 0 {
		s.report.KeptFiles = append(s.report.KeptFiles, theirs...)
		return true
	}
	who := "the extension still has"
	if by != "" {
		who = "extension \"" + by + "\" has"
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(with))); err != nil {
		s.report.notice("left %s: it is a link to %s, which %s but which wasn't there, so cg didn't delete it and no longer manages it", dest, with, who)
	} else {
		s.report.notice("left %s: it was one file with %s, which %s, so cg didn't delete it and no longer manages it", dest, with, who)
	}
	return true
}

// one reports whether a and b are one file, by where they lead.
func (ps *places) one(a, b string) bool {
	p, q := ps.of(a), ps.of(b)
	return p.within(q) && q.within(p)
}

// skillTwin returns the path of skill file dest under another target, when known
// has it and that target's folder is dest's own on disk: one link can make the
// two targets one place. It is "" when there is none.
func skillTwin(root, dest string, known func(string) bool) string {
	dir := skillDirOf(dest)
	below := dest[len(path.Dir(dir)):]
	for _, t := range skillTargets {
		twin := t.Dir + below
		if twin != dest && known(twin) && onePlace(folderOf(root, twin), folderOf(root, dest)) {
			return twin
		}
	}
	return ""
}

func folderOf(root, rel string) string {
	return filepath.Dir(filepath.Join(root, filepath.FromSlash(rel)))
}

// onePlace reports whether folders a and b are one place on disk. A missing one
// counts by where it would be created, through links too, also ones that lead to
// nothing yet: its longest existing part, compared with os.SameFile (spelling and
// case don't matter), and the parts below it, compared like other destinations.
func onePlace(a, b string) bool {
	ia, restA, okA := existingPart(a)
	ib, restB, okB := existingPart(b)
	return okA && okB && destKey(restA) == destKey(restB) && os.SameFile(ia, ib)
}

// besideName is name in the folder of rel.
func besideName(rel, name string) string {
	return rel[:strings.LastIndex(rel, "/")+1] + name
}

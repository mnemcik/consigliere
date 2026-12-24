package session

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/mnemcik/consigliere/internal/nofollow"
)

var notNameRe = regexp.MustCompile(`[^a-z0-9._-]+`)

// ProposeName returns the name cg proposes for s: lower case, each run of
// characters a name can't hold replaced with "-", cut to a name's length, and
// without leading characters that aren't a letter or digit or trailing "."
// and "-". The result may not be a name (it can be empty or a device name).
func ProposeName(s string) string {
	s = notNameRe.ReplaceAllString(strings.ToLower(s), "-")
	if len(s) > MaxNameLen {
		s = s[:MaxNameLen]
	}
	return strings.TrimRight(strings.TrimLeft(s, "._-"), ".-")
}

// aliases are the old names of a workspace's projects and areas with their new
// ones. A paused project keeps its old folder until its branch lands, while the
// landing branch, and so the session that resumes it, has the new name already.
type aliases struct {
	recorded Renames
	// proposed are the paused projects that are only in worktrees other than the
	// main checkout. They are in no record: cg renames what has landed.
	proposed map[string]string
}

// aliasesOf reads the aliases from the workspace's checkouts. Where two records
// give an old name different new ones, the main checkout's counts, then the one
// of the first checkout.
func aliasesOf(cs []Checkout) *aliases {
	a := &aliases{}
	read := map[string]bool{} // most checkouts have the same record
	add := func(c *Checkout) {
		data := readRenames(c.Dir)
		if len(data) == 0 || read[string(data)] {
			return
		}
		read[string(data)] = true
		if r, err := ParseRenames(data); err == nil {
			for _, e := range r.Entries {
				a.recorded.Add(e)
			}
		}
	}
	mainAt := slices.IndexFunc(cs, func(c Checkout) bool { return c.Main })
	if mainAt >= 0 {
		add(&cs[mainAt])
	}
	for i := range cs {
		add(&cs[i])
	}
	if mainAt >= 0 {
		a.propose(cs, mainAt)
	}
	return a
}

// propose fills a.proposed. As in cg migrate names, a name that something else
// in the same checkout has or would get isn't proposed.
func (a *aliases) propose(cs []Checkout, mainAt int) {
	folders := make([][]string, len(cs))
	for i := range cs {
		folders[i] = projectFolders(cs[i].Dir)
	}
	taken := map[string]bool{}
	for i := range cs {
		for _, name := range folders[i] {
			if ValidName(name) || i == mainAt || a.recorded.Lookup(RenameProject, name) != "" ||
				slices.Contains(folders[mainAt], name) {
				continue
			}
			p := ProposeName(name)
			if !ValidName(p) || slices.ContainsFunc(folders[i], func(o string) bool {
				return o != name && (strings.EqualFold(o, p) || !ValidName(o) && ProposeName(o) == p)
			}) {
				taken[name] = true
				continue
			}
			if HoldsPaused(cs[i], name) {
				if a.proposed == nil {
					a.proposed = map[string]string{}
				}
				a.proposed[name] = p
			}
		}
	}
	for name := range taken {
		delete(a.proposed, name)
	}
}

// project returns the name a project goes by: its new one when it has one.
func (a *aliases) project(name string) string {
	if n := a.recorded.Lookup(RenameProject, name); n != "" {
		return n
	}
	if n := a.proposed[name]; n != "" {
		return n
	}
	return name
}

// others returns the other names of the project called name.
func (a *aliases) others(name string) []string {
	is := a.project(name)
	var out []string
	add := func(n string) {
		if n != name && a.project(n) == is && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	add(is)
	for _, e := range a.recorded.Entries {
		if e.Kind == RenameProject {
			add(e.Old)
		}
	}
	for old := range a.proposed {
		add(old)
	}
	slices.Sort(out)
	return out
}

// readRenames returns a checkout's record of renames, nil when it has none that
// can be read. The file can come with a cloned workspace: no link is followed.
func readRenames(dir string) []byte {
	f, err := nofollow.OpenUnder(dir, RenamesFile)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, MaxRenamesBytes+1))
	if err != nil {
		return nil
	}
	return data // ParseRenames refuses one over the limit
}

// projectFolders returns the names in a checkout's projects folder, as they are
// on disk.
func projectFolders(dir string) []string {
	entries, err := os.ReadDir(filepath.Join(dir, "projects"))
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

// lookup finds paused projects in a workspace's checkouts, under every name
// they have.
type lookup struct {
	cs    []Checkout
	names *aliases
}

func newLookup(cs []Checkout) *lookup { return &lookup{cs: cs, names: aliasesOf(cs)} }

// find looks project's resume.md up in each checkout, under its other names
// too. A missing file is skipped. Any other error is returned when it comes from
// the caller's own checkout and the name asked for; from another worktree (a
// sibling directory the caller cannot read, an odd mount) it is skipped, so one
// bad worktree cannot break every lookup.
//
// A project that isn't PathSafe (a badge value such as "../x") builds no path:
// it has no resume, so it is never paused.
func (l *lookup) find(project string) ([]Resume, error) {
	if !PathSafe(project) {
		return nil, nil
	}
	others := l.names.others(project)
	var found []Resume
	for _, c := range l.cs {
		var here []fs.FileInfo
		for _, name := range l.spelled(c, project, others) {
			f := ResumeFile(c.Dir, name)
			fi, err := os.Stat(f)
			if err != nil {
				if errors.Is(err, fs.ErrNotExist) || !c.Own || name != project {
					continue
				}
				return found, err
			}
			// A directory is not a cursor, as in paused. Where case doesn't count,
			// two names can lead to one file.
			if fi.IsDir() || slices.ContainsFunc(here, func(o fs.FileInfo) bool { return os.SameFile(o, fi) }) {
				continue
			}
			here = append(here, fi)
			found = append(found, l.resume(c, name, f))
		}
	}
	return found, nil
}

// spelled returns the names to look up in c: first those that are the name of a
// folder there exactly, so that the folder's own spelling is reported.
func (l *lookup) spelled(c Checkout, project string, others []string) []string {
	if len(others) == 0 {
		return []string{project}
	}
	names := append([]string{project}, others...)
	var out []string
	for _, f := range projectFolders(c.Dir) {
		if slices.Contains(names, f) {
			out = append(out, f)
		}
	}
	for _, n := range names {
		if PathSafe(n) && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

func (l *lookup) resume(c Checkout, folder, file string) Resume {
	return Resume{
		Project: l.names.project(folder), Folder: folder, File: file, Checkout: c,
		Recorded: l.names.recorded.Lookup(RenameProject, folder) != "",
	}
}

func (l *lookup) isPaused(project string) (bool, error) {
	found, err := l.find(project)
	return len(found) > 0, err
}

// OldFolderNote says that a paused project's folder still has its old name, and
// what to do about it.
func OldFolderNote(r *Resume) string {
	when := "it is renamed when that branch lands"
	if !r.Recorded {
		when = "once that branch has landed, cg migrate names --apply renames it"
	}
	return "the folder there still has the old name " + Quote(r.Folder) + ": work in that folder and don't create one named " +
		Neutralise(r.Project) + "; " + when
}

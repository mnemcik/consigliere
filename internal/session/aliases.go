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
	"unicode"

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
	recorded map[renamedItem]string // the new names in the records
	projects map[string]string      // those of projects, without the ones that are ruled out
	// proposed are the paused projects that are only in worktrees other than the
	// main checkout. They are in no record: cg renames what has landed.
	proposed map[string]string
}

type renamedItem struct{ kind, old string }

// folders are the project folders of a checkout.
type folders struct {
	Checkout
	has map[string]bool
	// real is set when no link leads to them. Paused projects are found behind one
	// too, so those names are in use, but they and the record there give no names.
	real bool
	// renames are the new names of projects in this checkout's own record.
	renames map[string]string
}

// holds reports whether there is a folder called name, also when it is spelled in
// another way on disk.
func (f *folders) holds(name string) bool {
	if f.has[name] || !otherSpelling(name) {
		return f.has[name]
	}
	_, err := os.Lstat(filepath.Join(f.Dir, "projects", name))
	return err == nil
}

// aliasesOf reads the aliases from the workspace's checkouts. Where two records
// give an old name different new ones, the main checkout's counts, then the one
// of the first checkout.
func aliasesOf(cs []Checkout) *aliases {
	a := &aliases{recorded: map[renamedItem]string{}, projects: map[string]string{}, proposed: map[string]string{}}
	in := make([]folders, 0, len(cs))
	for _, c := range cs {
		f := folders{Checkout: c, has: map[string]bool{}, real: c.inRealFolders()}
		for _, name := range projectFolders(c.Dir) {
			f.has[name] = true
		}
		if c.Main {
			in = slices.Insert(in, 0, f)
		} else {
			in = append(in, f)
		}
	}
	read := map[string]map[string]string{} // most checkouts have the same record
	landed := map[renamedItem]bool{}
	for i := range in {
		if !in[i].real {
			continue
		}
		data := readRenames(in[i].Dir)
		if len(data) == 0 {
			continue
		}
		if same, ok := read[string(data)]; ok {
			in[i].renames = same
			continue
		}
		in[i].renames = map[string]string{}
		read[string(data)] = in[i].renames
		r, err := ParseRenames(data)
		if err != nil {
			continue
		}
		for _, e := range r.Entries {
			if e.Kind == RenameProject {
				in[i].renames[e.Old] = e.New
			}
			if k := (renamedItem{e.Kind, e.Old}); a.recorded[k] == "" {
				a.recorded[k] = e.New
				landed[k] = in[i].Main
			}
		}
	}
	a.useRecorded(in, landed)
	// Without a main checkout, as in a bare repository, nothing tells which
	// folders haven't landed.
	if len(in) > 0 && in[0].Main {
		a.propose(in)
	}
	return a
}

// useRecorded fills a.projects. As one project, two would hide each other and take
// each other's claims, so an old name doesn't count when it is a project of its own
// again, next to the new one, and neither do several that have folders and one new
// name. A rename that isn't in the main checkout's record doesn't count when the
// new name is in use already.
func (a *aliases) useRecorded(in []folders, landed map[renamedItem]bool) {
	olds := map[string][]string{} // by new name: the old ones that have a folder
	for k, renamed := range a.recorded {
		if k.kind != RenameProject {
			continue
		}
		again, has := false, false
		for i := range in {
			if !in[i].holds(k.old) {
				continue
			}
			has = true
			// An old branch can hold anything: the main checkout says what is a
			// project, when it is known.
			again = again || in[i].Main == in[0].Main && in[i].has[renamed] && fileExists(filepath.Join(in[i].Dir, "projects", k.old, "README.md"))
		}
		if has {
			olds[renamed] = append(olds[renamed], k.old)
		}
		if !again && (landed[k] || !inUse(in, k.old, renamed)) {
			a.projects[k.old] = renamed
		}
	}
	for _, names := range olds {
		if len(names) > 1 {
			for _, old := range names {
				delete(a.projects, old)
			}
		}
	}
}

// otherSpelling reports whether the folder called name can be found although no
// entry is spelled like it: macOS can spell a letter with an accent in two ways.
func otherSpelling(name string) bool {
	return PathSafe(name) && strings.ContainsFunc(name, func(r rune) bool { return r > unicode.MaxASCII })
}

// inUse reports whether another folder than old's has the name renamed: any in a
// checkout whose own record doesn't have the rename, or a paused project's. Where
// the record has it, the folder is taken for the renamed one. It is found as find
// does, also in another case.
func inUse(in []folders, old, renamed string) bool {
	return slices.ContainsFunc(in, func(f folders) bool {
		if f.renames[old] == renamed && !HoldsPaused(f.Checkout, renamed) {
			return false
		}
		is, err := os.Stat(filepath.Join(f.Dir, "projects", renamed))
		if err != nil {
			return false
		}
		if !PathSafe(old) { // no folder of projects can have it
			return true
		}
		was, err := os.Stat(filepath.Join(f.Dir, "projects", old))
		return err != nil || !os.SameFile(is, was)
	})
}

// propose fills a.proposed; in[0] is the main checkout. A name that is in use, or
// that another folder would get too, isn't proposed, whichever checkout has it:
// the two can be different projects, or one that was renamed by hand.
func (a *aliases) propose(in []folders) {
	users := map[string]map[string]bool{} // by proposed name: the folders that have it, in any case, or would get it
	use := func(p, name string) {
		if users[p] == nil {
			users[p] = map[string]bool{}
		}
		users[p][name] = true
	}
	for i := range in {
		for name := range in[i].has {
			p := strings.ToLower(name)
			if !ValidName(p) {
				p = ProposeName(name)
			}
			use(p, name)
		}
	}
	for k, renamed := range a.recorded {
		if k.kind == RenameProject {
			use(renamed, renamed)
		}
	}
	for p, names := range users {
		for name := range names {
			if len(names) == 1 && name != p && ValidName(p) && !in[0].holds(name) && a.recorded[renamedItem{RenameProject, name}] == "" &&
				slices.ContainsFunc(in, func(f folders) bool { return f.real && f.has[name] && HoldsPaused(f.Checkout, name) }) {
				a.proposed[name] = p
			}
		}
	}
}

// inRealFolders reports whether the projects folder of the workspace in c is reached
// from the top of its worktree through real folders. A workspace nested in its repository is a folder
// of the branch checked out there, so it can be a link to anywhere, and so can
// the path of a worktree that git misread or that is gone.
func (c Checkout) inRealFolders() bool {
	if fi, err := os.Lstat(filepath.Join(c.Dir, "projects")); err == nil && !fi.IsDir() {
		return false
	}
	if c.Top == "" {
		return true // the caller's own
	}
	rel, err := filepath.Rel(c.Top, c.Dir)
	if err != nil || c.Misread || c.Prunable || !filepath.IsLocal(rel) {
		return false
	}
	dir := c.Top
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		if dir = filepath.Join(dir, part); part != "." && !nofollow.IsDir(dir) {
			return false
		}
	}
	return true
}

// project returns the name a project goes by: its new one when it has one.
func (a *aliases) project(name string) string {
	if n := a.projects[name]; n != "" {
		return n
	}
	if n := a.proposed[name]; n != "" {
		return n
	}
	return name
}

// renamed returns the new name of an old one in the record, or "".
func (a *aliases) renamed(kind, old string) string {
	if kind == RenameProject {
		return a.projects[old]
	}
	return a.recorded[renamedItem{kind, old}]
}

// others returns the other names of the project called name.
func (a *aliases) others(name string) []string {
	is := a.project(name)
	var out []string
	add := func(n string) {
		if n != name && a.project(n) == is {
			out = append(out, n)
		}
	}
	add(is)
	for old := range a.projects {
		add(old)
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
// on disk. A folder swapped for something else after its check is not caught; that
// needs a writer racing cg, not content planted in advance.
func projectFolders(dir string) []string {
	dir = filepath.Join(dir, "projects")
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() { // opening a FIFO would block
		return nil
	}
	entries, err := os.ReadDir(dir)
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
		// The folder of another name is listed above, unless it is spelled in
		// another way.
		if !slices.Contains(out, n) && (n == project || otherSpelling(n)) {
			out = append(out, n)
		}
	}
	return out
}

func (l *lookup) resume(c Checkout, folder, file string) Resume {
	return Resume{
		Project: l.names.project(folder), Folder: folder, File: file, Checkout: c,
		Recorded: l.names.projects[folder] != "",
	}
}

func (l *lookup) isPaused(project string) (bool, error) {
	found, err := l.find(project)
	return len(found) > 0, err
}

// OldFolderNote says that a paused project's folder still has its old name, and
// what to do about it.
func OldFolderNote(r *Resume) string {
	when := "it is usually renamed when that branch lands; if it isn't, cg migrate names lists it after that"
	if !r.Recorded {
		when = "once that branch has landed, cg migrate names --apply renames it"
	}
	return "the folder there still has the old name " + Quote(r.Folder) + ": work in that folder and don't create one named " +
		Neutralise(r.Project) + "; " + when
}

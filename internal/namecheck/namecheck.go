// Package namecheck finds the project folders and area files of a workspace
// whose names break cg's name rule (session.ValidName), in every checkout of
// the workspace, with a proposed name and the places that use the old one. It
// only reads.
//
// The files can come from a shared or cloned workspace, so nothing is read
// through a link (internal/nofollow), and what couldn't be searched is
// reported rather than skipped silently.
package namecheck

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/mnemcik/consigliere/internal/nofollow"
	"github.com/mnemcik/consigliere/internal/session"
)

// Kind says what an item is.
type Kind int

// The kinds of item, in the order they are listed.
const (
	Project Kind = iota
	Area
)

func (k Kind) String() string {
	if k == Area {
		return "area"
	}
	return "project"
}

// dir is the workspace folder that holds the items of kind k.
func (k Kind) dir() string {
	if k == Area {
		return "areas"
	}
	return "projects"
}

// entry is the directory entry of an item of kind k called name.
func (k Kind) entry(name string) string {
	if k == Area {
		return name + mdExt
	}
	return name
}

const (
	mdExt      = ".md"
	configFile = ".cg.json"

	defaultProjectsIndex = "projects/TODO.md"
	defaultAreasIndex    = "areas/INDEX.md"

	// maxFileBytes is the largest file searched for references.
	maxFileBytes = 4 << 20
)

// Holder is a checkout that holds an item.
type Holder struct {
	Dir    string // the workspace root in that checkout
	Paused bool   // the project is paused there (its resume.md is in it)
}

// Reference is a line that uses an item's name.
type Reference struct {
	Dir   string   // the checkout, one of the item's Holders
	File  string   // relative to Dir, with "/"
	Line  int      // from 1
	Forms []string // how the line uses it, for example "link"
}

// Item is a project folder or area file whose name isn't a name.
type Item struct {
	Kind     Kind
	Name     string
	Problems []string // what breaks the rule (session.NameProblems)
	Proposal string   // "" when there is none
	Blocked  string   // why there is no proposal
	Notes    []string // about the proposal
	Holders  []Holder
	Refs     []Reference

	// known maps a file and the text of a line in Refs to its checkout.
	known map[[2]string]string
}

// Unread is something in a checkout that wasn't searched.
type Unread struct {
	Dir    string
	Path   string // relative to Dir, with "/"
	Reason string
}

// Result is what Find found.
type Result struct {
	Items  []*Item
	Unread []Unread
}

// IndexRow is a row of the project index.
type IndexRow struct {
	Line   int
	Folder string
	Areas  []string
}

// Options is what Find needs from its caller.
type Options struct {
	// Checkouts of the workspace, the caller's own first.
	Checkouts []session.Checkout
	// Indexes are the index paths the caller's own configuration sets.
	Indexes map[string]string
	// ParseIndex reads the rows of a project index.
	ParseIndex func(io.Reader) ([]IndexRow, error)
}

// checkout is one checkout while it is searched.
type checkout struct {
	session.Checkout
	projectsIndex string
	areasIndex    string
	entries       map[Kind][]string // every entry of projects/ and areas/
	items         map[Kind]map[string]*Item
}

// Find lists the items of every checkout, projects first, each kind by name,
// and searches the checkouts that hold one for references to it.
func Find(o *Options) *Result {
	f := &finder{opts: o, seen: map[Unread]bool{}}
	byName := map[Kind]map[string]*Item{Project: {}, Area: {}}
	checkouts := make([]*checkout, 0, len(o.Checkouts))
	for _, sc := range o.Checkouts {
		c := f.open(sc)
		checkouts = append(checkouts, c)
		for _, k := range []Kind{Project, Area} {
			for _, name := range f.names(c, k) {
				if session.ValidName(name) {
					continue
				}
				it := byName[k][name]
				if it == nil {
					it = &Item{Kind: k, Name: name, Problems: session.NameProblems(name)}
					byName[k][name] = it
					f.res.Items = append(f.res.Items, it)
				}
				it.Holders = append(it.Holders, Holder{Dir: c.Dir, Paused: k == Project && session.HoldsPaused(c.Checkout, name)})
				c.items[k][name] = it
			}
		}
	}
	sort.Slice(f.res.Items, func(i, j int) bool {
		a, b := f.res.Items[i], f.res.Items[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.Name < b.Name
	})
	for _, it := range f.res.Items {
		propose(it, checkouts)
	}
	for _, c := range checkouts {
		if len(c.items[Project])+len(c.items[Area]) > 0 {
			f.search(c)
		}
	}
	return &f.res
}

type finder struct {
	opts *Options
	res  Result
	seen map[Unread]bool
}

func (f *finder) unread(c *checkout, path, reason string) {
	u := Unread{Dir: c.Dir, Path: filepath.ToSlash(path), Reason: reason}
	if !f.seen[u] {
		f.seen[u] = true
		f.res.Unread = append(f.res.Unread, u)
	}
}

// open prepares a checkout: its index paths and the entries of its projects
// and areas folders.
func (f *finder) open(sc session.Checkout) *checkout {
	c := &checkout{
		Checkout:      sc,
		projectsIndex: defaultProjectsIndex,
		areasIndex:    defaultAreasIndex,
		entries:       map[Kind][]string{},
		items:         map[Kind]map[string]*Item{Project: {}, Area: {}},
	}
	indexes := f.opts.Indexes
	if !sc.Own {
		indexes = f.otherIndexes(c)
	}
	if p := indexes[Project.dir()]; p != "" {
		c.projectsIndex = p
	}
	if p := indexes[Area.dir()]; p != "" {
		c.areasIndex = p
	}
	for _, k := range []Kind{Project, Area} {
		c.entries[k] = f.list(c, k.dir())
	}
	return c
}

// list returns the names of the entries of a folder at the top of a checkout,
// or none when it is missing or, reported, not a real folder.
func (f *finder) list(c *checkout, dir string) []string {
	path := filepath.Join(c.Dir, dir)
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err == nil && !info.IsDir():
		f.unread(c, dir, notRegular(info))
		return nil
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		f.unread(c, dir, cantRead(err))
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// names returns the names of the project folders or area files of a checkout.
// An entry that is a link counts by its own name and what it leads to; only
// its type is looked up through the link.
func (f *finder) names(c *checkout, k Kind) []string {
	var out []string
	index := cleanRel(c.areasIndex)
	for _, e := range c.entries[k] {
		path := filepath.Join(c.Dir, k.dir(), e)
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		if k == Project {
			if info.IsDir() && (!strings.HasPrefix(e, ".") || isProject(path)) {
				out = append(out, e)
			}
			continue
		}
		name, isMD := strings.CutSuffix(e, mdExt)
		if !isMD || name == "" || strings.HasPrefix(e, "._") || !info.Mode().IsRegular() ||
			e == "INDEX.md" || k.dir()+"/"+e == index {
			continue
		}
		out = append(out, name)
	}
	return out
}

// isProject reports whether a hidden folder holds a file only a project has.
func isProject(dir string) bool {
	for _, n := range []string{"README.md", "resume.md"} {
		if _, err := os.Lstat(filepath.Join(dir, n)); err == nil {
			return true
		}
	}
	return false
}

var notNameRe = regexp.MustCompile(`[^a-z0-9._-]+`)

// Propose returns the name cg proposes for s: lower case, each run of
// characters a name can't hold replaced with "-", cut to a name's length, and
// without leading characters that aren't a letter or digit or trailing "."
// and "-". The result may not be a name (it can be empty or a device name).
func Propose(s string) string {
	s = notNameRe.ReplaceAllString(strings.ToLower(s), "-")
	if len(s) > session.MaxNameLen {
		s = s[:session.MaxNameLen]
	}
	return strings.TrimRight(strings.TrimLeft(s, "._-"), ".-")
}

// propose sets the item's proposal, or why it has none, and the notes about
// it. One checkout that holds the item and where the proposal would collide
// blocks it for all of them.
func propose(it *Item, checkouts []*checkout) {
	p := Propose(it.Name)
	if !session.ValidName(p) {
		it.Blocked = "nothing in it gives a valid name"
		if p != "" {
			it.Blocked = fmt.Sprintf("%q isn't a valid name either", p)
		}
		return
	}
	want := it.Kind.entry(p)
	for _, c := range checkouts {
		if c.items[it.Kind][it.Name] == nil {
			continue
		}
		for _, e := range c.entries[it.Kind] {
			if e != it.Kind.entry(it.Name) && strings.EqualFold(e, want) {
				it.Blocked = fmt.Sprintf("%q is taken: %s/%s exists in %s", p, it.Kind.dir(), e, c.Dir)
				return
			}
		}
		for name := range c.items[it.Kind] {
			if name != it.Name && Propose(name) == p {
				it.Blocked = fmt.Sprintf("another %s in %s would get %q too", it.Kind, c.Dir, p)
				return
			}
		}
	}
	it.Proposal = p
	for _, c := range checkouts {
		if c.items[it.Kind][it.Name] != nil {
			continue
		}
		for _, e := range c.entries[it.Kind] {
			if e == want {
				it.Notes = append(it.Notes, fmt.Sprintf("%s/%s already exists in %s, usually the same %s, already renamed there",
					it.Kind.dir(), e, c.Dir, it.Kind))
			}
		}
	}
}

// read returns the content of a file of a checkout. ok is false when it is
// missing, or, reported, when it can't be searched.
func (f *finder) read(c *checkout, rel string) (data []byte, ok bool) {
	file, err := nofollow.OpenUnder(c.Dir, rel)
	if err != nil {
		// A linked folder on the way is reported by the walk that meets it.
		if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, nofollow.ErrNotDir) {
			reason := cantRead(err)
			if info, lerr := os.Lstat(filepath.Join(c.Dir, filepath.FromSlash(rel))); lerr == nil && !info.Mode().IsRegular() {
				reason = notRegular(info)
			}
			f.unread(c, rel, reason)
		}
		return nil, false
	}
	defer func() { _ = file.Close() }()
	data, err = io.ReadAll(io.LimitReader(file, maxFileBytes+1))
	if err != nil {
		f.unread(c, rel, cantRead(err))
		return nil, false
	}
	if len(data) > maxFileBytes {
		f.unread(c, rel, "it is larger than 4 MiB")
		return nil, false
	}
	return data, true
}

func notRegular(info fs.FileInfo) string {
	if info.Mode()&fs.ModeSymlink != 0 {
		return "it is a link"
	}
	return "it isn't a regular file or folder"
}

// cantRead gives err's cause without the absolute path in it.
func cantRead(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return "it can't be read: " + err.Error()
}

// cleanRel gives a configured path the form the search uses.
func cleanRel(p string) string {
	return filepath.ToSlash(filepath.Clean(filepath.FromSlash(p)))
}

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
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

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
	areasIndexFile       = "INDEX.md"

	// maxFileBytes is the largest file searched for references.
	maxFileBytes = 4 << 20

	// maxFrontmatterBytes is the largest frontmatter given to the YAML parser,
	// whose time can grow with the square of what a planted file holds.
	maxFrontmatterBytes = 64 << 10

	// maxDepth is how many folders deep files are searched. Each file is opened
	// by its whole path, so the time grows with the depth of its folder.
	maxDepth = 64

	// maxRefs is how many references of one item are kept; the others are
	// counted.
	maxRefs = 1000

	// maxUnread is how many Unread are kept; the others are counted.
	maxUnread = 1000
)

// Holder is a checkout that holds an item.
type Holder struct {
	Dir    string // the workspace root in that checkout, or Tip.Label
	Tip    bool   // it is only on the landing branch, in no checkout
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
	ID       string   // names it in a command: see ItemHash
	OnTip    bool     // it is on the landing branch (Options.Tip)
	Problems []string // what breaks the rule (session.NameProblems)
	Proposal string   // "" when there is none
	Blocked  string   // why there is no proposal
	Notes    []string // about the proposal
	Holders  []Holder
	Refs     []Reference
	MoreRefs int // references left out of Refs

	known map[lineKey]string // the checkout of each line in Refs
}

// lineKey stands for a line's text in a file of the workspace. It holds a
// hash: a piece of the text would keep the whole file in memory.
type lineKey struct {
	file string
	text [sha256.Size]byte
}

// Unread is something in a checkout that wasn't searched.
type Unread struct {
	Dir    string
	Path   string // relative to Dir, with "/"
	Reason string
}

// Result is what Find found.
type Result struct {
	Items      []*Item
	Unread     []Unread
	MoreUnread int // left out of Unread
}

// IndexRow is a row of the project index.
type IndexRow struct {
	Line   int    // from 1
	Folder string // the project folder it names
	// How many pipes come before the Folder and the Areas cell in the line.
	FolderCol, AreasCol int
}

// Options is what Find needs from its caller.
type Options struct {
	// Checkouts of the workspace, the caller's own first.
	Checkouts []session.Checkout
	// Indexes are the index paths the caller's own configuration sets.
	Indexes map[string]string
	// ParseIndex reads the rows of a project index.
	ParseIndex func(io.Reader) ([]IndexRow, error)
	// Tip is the last commit of the landing branch, nil when it isn't known.
	Tip *Tip
	// NoReferences leaves the search for references out.
	NoReferences bool
}

// Tip is what the landing branch holds, whatever is checked out.
type Tip struct {
	Label   string            // how messages name it
	Entries map[Kind][]string // every entry of projects/ and areas/
	Items   map[Kind][]string // the names of its project folders and area files
}

// checkout is one checkout while it is searched.
type checkout struct {
	session.Checkout
	projectsIndex string
	areasIndex    string
	tip           bool              // it is Options.Tip, which isn't searched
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
				it := f.item(byName, k, name)
				it.Holders = append(it.Holders, Holder{Dir: c.Dir, Paused: k == Project && session.HoldsPaused(c.Checkout, name)})
				c.items[k][name] = it
			}
		}
	}
	if o.Tip != nil {
		checkouts = append(checkouts, f.tip(byName))
	}
	sort.Slice(f.res.Items, func(i, j int) bool {
		a, b := f.res.Items[i], f.res.Items[j]
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.Name < b.Name
	})
	setIDs(f.res.Items)
	propose(f.res.Items, checkouts)
	for _, c := range checkouts {
		if !o.NoReferences && !c.tip && len(c.items[Project])+len(c.items[Area]) > 0 {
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

// tip adds the items of the landing branch, and returns it as one more
// checkout for the proposals.
func (f *finder) tip(byName map[Kind]map[string]*Item) *checkout {
	t := f.opts.Tip
	c := &checkout{tip: true, entries: t.Entries, items: map[Kind]map[string]*Item{Project: {}, Area: {}}}
	c.Dir = t.Label
	for _, k := range []Kind{Project, Area} {
		for _, name := range t.Items[k] {
			if session.ValidName(name) {
				continue
			}
			it := f.item(byName, k, name)
			it.OnTip = true
			if len(it.Holders) == 0 {
				it.Holders = []Holder{{Dir: t.Label, Tip: true}}
			}
			c.items[k][name] = it
		}
	}
	return c
}

// item returns the item called name, a new one when it is the first of its name.
func (f *finder) item(byName map[Kind]map[string]*Item, k Kind, name string) *Item {
	it := byName[k][name]
	if it == nil {
		it = &Item{Kind: k, Name: name, Problems: session.NameProblems(name)}
		byName[k][name] = it
		f.res.Items = append(f.res.Items, it)
	}
	return it
}

// where is how a message names the checkout.
func (c *checkout) where() string {
	if c.tip {
		return c.Dir
	}
	return session.QuotePath(c.Dir)
}

// minID is how many digits of the hash an ID has at least.
const minID = 4

// ItemHash is what the ID of an item is the start of: "p-" or "a-" and the
// SHA-256 of its name in hex. An ID stands for a name in a command, because a
// name can hold anything, also what a shell would act on.
func ItemHash(k Kind, name string) string {
	return k.dir()[:1] + "-" + fmt.Sprintf("%x", sha256.Sum256([]byte(name)))
}

// ValidID reports whether id has the form of an ID.
func ValidID(id string) bool { return idRe.MatchString(id) }

var idRe = regexp.MustCompile(fmt.Sprintf(`^[pa]-[0-9a-f]{%d,64}$`, minID))

// setIDs gives each item an ID as long as it takes to be the only one.
func setIDs(items []*Item) {
	hashes := make([]string, len(items))
	byHash := make(map[string]*Item, len(items))
	for i, it := range items {
		hashes[i] = ItemHash(it.Kind, it.Name)
		byHash[hashes[i]] = it
	}
	sort.Strings(hashes)
	for i, h := range hashes {
		n := len("p-") + minID
		for _, near := range []int{i - 1, i + 1} {
			for near >= 0 && near < len(hashes) && n < len(h) && hashes[near][:n] == h[:n] {
				n++
			}
		}
		byHash[h].ID = h[:n]
	}
}

// unread notes what wasn't searched. A whole checkout is always kept: what a
// crafted workspace holds can't push it out.
func (f *finder) unread(c *checkout, path, reason string) {
	u := Unread{Dir: c.Dir, Path: filepath.ToSlash(path), Reason: reason}
	switch {
	case f.seen[u]:
		return
	case path != "" && len(f.res.Unread) >= maxUnread:
		f.res.MoreUnread++
	default:
		f.res.Unread = append(f.res.Unread, u)
	}
	f.seen[u] = true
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
	if !f.reachable(c) {
		return c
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

// reachable reports whether the workspace folder of another worktree is there
// and is reached from the worktree's top through real folders. A workspace
// nested in its repository is a folder of the branch checked out there, so it
// can be a link to anywhere; that is reported. As for list, a folder that
// another process swaps for a link after the check isn't caught.
func (f *finder) reachable(c *checkout) bool {
	if c.Top == "" {
		return true
	}
	_, err := os.Stat(c.Top)
	gone := errors.Is(err, fs.ErrNotExist)
	switch {
	case err != nil && !gone:
		f.unread(c, "", cantRead(err))
		return false
	case c.Misread:
		if !c.Prunable {
			f.unread(c, "", "git lists a worktree whose path starts like this, and then has a space at its end or a line break")
		}
		return false
	case gone:
		// Prunable explains a missing folder, no more: git also says it of one
		// that it can't look into.
		if !c.Prunable && !c.Locked {
			f.unread(c, "", "git lists this worktree, but there is no such folder")
		}
		return false
	}
	_, err = os.Lstat(filepath.Join(c.Top, ".git"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		f.unread(c, "", cantRead(err))
		return false
	}
	// A worktree can be reached through a link, but a link with no worktree
	// behind it can lead to any folder. git never calls a locked one prunable.
	none := c.Prunable || err != nil
	if info, err := os.Lstat(c.Top); none && err == nil && !info.IsDir() {
		f.unread(c, "", notRegular(info))
		return false
	}
	if c.NoWorkspace {
		f.unread(c, "", "the main worktree, as git lists it, has no workspace here: if its checkout is elsewhere "+
			"(as in a submodule), run this command there too")
		return false
	}
	rel, err := filepath.Rel(c.Top, c.Dir)
	if err != nil || rel == "." {
		return err == nil
	}
	dir := c.Top
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return false
		case err != nil:
			f.unread(c, "", cantRead(err))
			return false
		case !info.IsDir():
			f.unread(c, "", notRegular(info))
			return false
		}
	}
	return true
}

// list returns the names of the entries of a folder at the top of a checkout,
// or none when it is missing or, reported, not a real folder. As in
// nofollow.OpenUnder, a folder that another process swaps for a link between
// the check and the read isn't caught; only the names in it would be seen.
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
// An entry that is a link counts by its own name and what it leads to: its
// type, and whether a README.md or resume.md exists in it, are looked up
// through the link, and nothing is read. An entry that can't be looked up is
// reported; a link that leads nowhere is neither a folder nor a file.
func (f *finder) names(c *checkout, k Kind) []string {
	var out []string
	index := cleanRel(c.areasIndex)
	for _, e := range c.entries[k] {
		name := e
		if k == Area {
			var isArea bool
			if name, isArea = AreaName(e); !isArea || sameFile(c, k.dir()+"/"+e, index) {
				continue
			}
		}
		path := filepath.Join(c.Dir, k.dir(), e)
		info, err := os.Stat(path)
		is := false
		if err == nil {
			if k == Area {
				is = nofollow.IsRegular(info)
			} else if is = info.IsDir(); is && strings.HasPrefix(e, ".") {
				is, err = isProject(path)
			}
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			f.unread(c, k.dir()+"/"+e, cantRead(err))
		}
		if is {
			out = append(out, name)
		}
	}
	return out
}

// AreaName returns the name of the area whose file the entry of areas/ can be.
// ok is false for the default index and for files that no area has.
func AreaName(entry string) (name string, ok bool) {
	name, ok = strings.CutSuffix(entry, mdExt)
	return name, ok && name != "" && !strings.HasPrefix(entry, "._") && entry != areasIndexFile
}

// Taken returns the entry that keeps an item of kind k from getting the name,
// with upper and lower case taken as the same, or "". An entry called except,
// the item's own, doesn't.
func Taken(k Kind, name string, entries []string, except string) string {
	want := foldKey(k.entry(name))
	if k == Area && want == foldKey(areasIndexFile) {
		return areasIndexFile
	}
	for _, e := range entries {
		if e != except && foldKey(e) == want {
			return e
		}
	}
	return ""
}

// sameFile reports whether two paths of a checkout are one file: spelled the
// same, or apart from upper and lower case on a file system that ignores it.
func sameFile(c *checkout, a, b string) bool {
	if a == b || !strings.EqualFold(a, b) {
		return a == b
	}
	ia, errA := os.Lstat(filepath.Join(c.Dir, filepath.FromSlash(a)))
	ib, errB := os.Lstat(filepath.Join(c.Dir, filepath.FromSlash(b)))
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

// isProject reports whether a hidden folder holds a file only a project has.
func isProject(dir string) (bool, error) {
	for _, n := range []string{"README.md", "resume.md"} {
		_, err := os.Lstat(filepath.Join(dir, n))
		if err == nil || !errors.Is(err, fs.ErrNotExist) {
			return err == nil, err
		}
	}
	return false, nil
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

// taken is what a checkout holds of one kind, for looking proposals up.
type taken struct {
	entries map[string]bool
	folded  map[string][]string // entries by foldKey
	gets    map[string]int      // how many items Propose gives each name
}

// foldKey returns a key that two strings share exactly when they differ at
// most in upper and lower case (strings.EqualFold).
func foldKey(s string) string {
	return strings.Map(func(r rune) rune {
		least := r
		for o := unicode.SimpleFold(r); o != r; o = unicode.SimpleFold(o) {
			least = min(least, o)
		}
		return least
	}, s)
}

// propose sets the proposal of each item, or why it has none, and the notes
// about it. One checkout that holds the item and where the proposal would
// collide blocks it for all of them.
func propose(items []*Item, checkouts []*checkout) {
	proposals := make(map[*Item]string, len(items))
	for _, it := range items {
		proposals[it] = Propose(it.Name)
	}
	held := map[Kind][]taken{}
	for _, k := range []Kind{Project, Area} {
		for _, c := range checkouts {
			t := taken{entries: map[string]bool{}, folded: map[string][]string{}, gets: map[string]int{}}
			for _, e := range c.entries[k] {
				t.entries[e] = true
				t.folded[foldKey(e)] = append(t.folded[foldKey(e)], e)
			}
			for _, it := range c.items[k] {
				t.gets[proposals[it]]++
			}
			held[k] = append(held[k], t)
		}
	}
	for _, it := range items {
		proposeOne(it, proposals[it], checkouts, held[it.Kind])
	}
}

func proposeOne(it *Item, p string, checkouts []*checkout, held []taken) {
	want := it.Kind.entry(p)
	switch {
	case p == "":
		it.Blocked = "nothing in it gives a valid name"
		return
	case !session.ValidName(p):
		it.Blocked = fmt.Sprintf("%q isn't a valid name either", p)
		return
	case it.Kind == Area && strings.EqualFold(want, areasIndexFile):
		it.Blocked = fmt.Sprintf("%q is taken: %s/%s is the areas index", p, it.Kind.dir(), areasIndexFile)
		return
	}
	for i, c := range checkouts {
		if c.items[it.Kind][it.Name] == nil {
			continue
		}
		for _, e := range held[i].folded[foldKey(want)] {
			if e != it.Kind.entry(it.Name) {
				it.Blocked = fmt.Sprintf("%q is taken: %s exists in %s", p,
					session.QuotePath(it.Kind.dir()+"/"+e), c.where())
				return
			}
		}
		if held[i].gets[p] > 1 {
			it.Blocked = fmt.Sprintf("another %s in %s would get %q too", it.Kind, c.where(), p)
			return
		}
	}
	it.Proposal = p
	for i, c := range checkouts {
		if c.items[it.Kind][it.Name] == nil && held[i].entries[want] && (!c.tip || len(it.Notes) == 0) {
			it.Notes = append(it.Notes, fmt.Sprintf("%s/%s already exists in %s, usually the same %s, already renamed there",
				it.Kind.dir(), want, c.where(), it.Kind))
		}
	}
}

// read returns the content of a file of a checkout. ok is false when it is
// missing, or, reported, when it can't be searched.
func (f *finder) read(c *checkout, rel string) (data []byte, ok bool) {
	file, err := nofollow.OpenUnder(c.Dir, rel)
	if err != nil {
		if errors.Is(err, nofollow.ErrNotDir) {
			f.unreadBehind(c, rel)
		} else if !errors.Is(err, fs.ErrNotExist) {
			reason := cantRead(err)
			if info, lerr := os.Lstat(filepath.Join(c.Dir, filepath.FromSlash(rel))); lerr == nil && !nofollow.IsRegular(info) {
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

// unreadBehind reports a configured index behind a folder that is a link or a
// file, unless the walk has already reported that folder. It doesn't enter
// every folder: node_modules, for one, is left out.
func (f *finder) unreadBehind(c *checkout, rel string) {
	for _, u := range f.res.Unread {
		if u.Dir == c.Dir && strings.HasPrefix(rel, u.Path+"/") {
			return
		}
	}
	f.unread(c, rel, "a folder on its path is a link or a file")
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

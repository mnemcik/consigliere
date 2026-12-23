// Package ignored sorts the ignored files of a worktree by what deleting them
// would lose: nothing, because the main checkout has the same file or a tool makes
// it again, or possibly something, which someone has to decide.
package ignored

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mnemcik/consigliere/internal/nofollow"
	"github.com/mnemcik/consigliere/internal/session"
)

// Class says whether an ignored path can go.
type Class string

const (
	// Identical: the main checkout has the same at the same path.
	Identical Class = "identical"
	// Recreatable: a tool makes it again.
	Recreatable Class = "recreatable"
	// Undecided: everything else, also what cg can't read or compare.
	Undecided Class = "undecided"
)

// Path is one ignored path of a worktree.
type Path struct {
	Name   string // as gitx.WorktreeIgnored returns it: a directory ends in "/"
	Class  Class
	Detail string // why it has that class
}

// Line is p as `cg worktree ignored` prints it: class, path and detail, separated
// by tabs. No value in it can add a field or a line.
func (p *Path) Line() string {
	return string(p.Class) + "\t" + session.Neutralise(p.Name) + "\t" + session.Neutralise(p.Detail)
}

// NamedBy reports whether arg, a --discard value, names p: exactly, except that a
// directory's trailing slash may be missing. A path that cg can't print as it is
// has no name to pass.
func (p *Path) NamedBy(arg string) bool {
	arg = filepath.ToSlash(arg)
	return session.Printable(p.Name) && (arg == p.Name || arg+"/" == p.Name)
}

// namedEntries is how many undecided entries of a directory its detail names.
const namedEntries = 5

// cacheTag starts a CACHEDIR.TAG file (https://bford.info/cachedir/).
const cacheTag = "Signature: 8a477f597d28d172789f06886806bc55"

const missing = "not in the main checkout"

// Classify sorts names, the ignored paths of the worktree at worktree, against the
// main checkout at main ("" when there is none: then nothing is identical). It
// follows no link below either folder and changes nothing.
func Classify(worktree, main string, names []string) ([]Path, error) {
	top, err := os.Stat(worktree)
	if err != nil {
		return nil, err
	}
	c := classifier{worktree: worktree, main: main, top: top}
	if c.main != "" && !c.outside(main) {
		c.main = ""
	}
	paths := make([]Path, 0, len(names))
	for _, name := range names {
		rel := strings.TrimSuffix(name, "/")
		p := Path{Name: name}
		switch {
		case !fs.ValidPath(rel) || rel == "." || !filepath.IsLocal(filepath.FromSlash(rel)):
			p.Class, p.Detail = Undecided, "not a path cg can look at"
		case !c.inFolders(rel):
			p.Class, p.Detail = Undecided, "not in a real folder of the worktree"
		default:
			p.Class, p.Detail = c.classify(rel, c.reaches(path.Dir(rel)), false)
		}
		if !session.Printable(name) {
			p.Detail = "--discard can't name it (its name has characters cg doesn't print); " + p.Detail
		}
		paths = append(paths, p)
	}
	return paths, nil
}

type classifier struct {
	worktree, main string
	top            fs.FileInfo // the worktree's folder
}

// outside reports whether dir isn't the worktree's folder or below it. Files there
// go with the worktree, so none of them counts as a copy.
func (c *classifier) outside(dir string) bool {
	for {
		info, err := os.Stat(dir)
		if err != nil || os.SameFile(info, c.top) {
			return false
		}
		up := filepath.Dir(dir)
		if up == dir {
			return true
		}
		dir = up
	}
}

// inFolders reports whether everything above rel in the worktree is a real folder.
// git listed it as such, but it may have been replaced since.
func (c *classifier) inFolders(rel string) bool {
	for d := path.Dir(rel); d != "."; d = path.Dir(d) {
		if info, err := os.Lstat(at(c.worktree, d)); err != nil || !info.IsDir() {
			return false
		}
	}
	return true
}

// reaches reports whether the main checkout has the folder rel, reached through
// real folders only and not through the worktree.
func (c *classifier) reaches(rel string) bool {
	if c.main == "" {
		return false
	}
	if rel == "." {
		return true
	}
	if !c.reaches(path.Dir(rel)) {
		return false
	}
	return c.hasDir(rel)
}

func (c *classifier) hasDir(rel string) bool {
	info, err := os.Lstat(at(c.main, rel))
	return err == nil && info.IsDir() && !os.SameFile(info, c.top)
}

func at(root, rel string) string { return filepath.Join(root, filepath.FromSlash(rel)) }

// classify sorts the entry rel. inMain says that the main checkout has the folder
// it is in. brief stops at the first undecided entry of a directory.
func (c *classifier) classify(rel string, inMain, brief bool) (class Class, detail string) {
	info, err := os.Lstat(at(c.worktree, rel))
	switch {
	case err != nil:
		return Undecided, "can't read it: " + reason(err)
	case info.IsDir():
		return c.directory(rel, inMain, brief)
	}
	same, why := c.compare(rel, info, inMain)
	switch {
	case same:
		return Identical, "the main checkout has the same"
	case path.Base(rel) == ".DS_Store" && nofollow.IsRegular(info):
		return Recreatable, "Finder's view settings"
	}
	return Undecided, why
}

// compare reports whether the main checkout has the same link or regular file at
// rel, and if not, why.
func (c *classifier) compare(rel string, info fs.FileInfo, inMain bool) (same bool, why string) {
	link := info.Mode()&fs.ModeSymlink != 0
	if !link && !nofollow.IsRegular(info) {
		return false, "not a regular file, a folder or a link"
	}
	if !inMain {
		return false, missing
	}
	mine, theirs := at(c.worktree, rel), at(c.main, rel)
	other, err := os.Lstat(theirs)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, missing
	case err != nil:
		return false, "can't read the main checkout's: " + reason(err)
	case link != (other.Mode()&fs.ModeSymlink != 0) || !link && !nofollow.IsRegular(other):
		return false, "the main checkout has something else there"
	}
	if link {
		same, err = sameTarget(mine, theirs)
	} else if info.Size() == other.Size() {
		same, err = sameContent(mine, theirs)
	}
	switch {
	case err != nil:
		return false, "can't compare it: " + reason(err)
	case !same:
		return false, "the main checkout's is different"
	}
	return true, ""
}

func (c *classifier) directory(rel string, inMain, brief bool) (class Class, detail string) {
	dir := at(c.worktree, rel)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Undecided, "can't read it: " + reason(err)
	}
	if why := madeByTool(rel, dir, entries); why != "" {
		return Recreatable, why
	}
	inMain = inMain && c.hasDir(rel)
	var undecided []string
	identical := len(entries) > 0
	for _, e := range entries {
		class, _ := c.classify(rel+"/"+e.Name(), inMain, true)
		identical = identical && class == Identical
		if class != Undecided {
			continue
		}
		if brief {
			return Undecided, ""
		}
		name := e.Name()
		if e.IsDir() {
			name += "/"
		}
		undecided = append(undecided, name)
	}
	switch {
	case len(undecided) > namedEntries:
		return Undecided, fmt.Sprintf("undecided in it: %s and %d more", strings.Join(undecided[:namedEntries], ", "), len(undecided)-namedEntries)
	case len(undecided) > 0:
		return Undecided, "undecided in it: " + strings.Join(undecided, ", ")
	case identical:
		return Identical, "the main checkout has the same"
	case len(entries) == 0:
		return Recreatable, "an empty folder"
	}
	return Recreatable, "everything in it is recreatable or in the main checkout"
}

// madeByTool says why a tool makes the folder rel, at dir with these entries, again, or
// "". A repository can hold work of its own, whatever its folder is called or marked
// as, and so can everything in its .git.
func madeByTool(rel, dir string, entries []fs.DirEntry) string {
	isGit := func(name string) bool { return strings.EqualFold(name, ".git") }
	if slices.ContainsFunc(strings.Split(rel, "/"), isGit) ||
		slices.ContainsFunc(entries, func(e fs.DirEntry) bool { return isGit(e.Name()) }) {
		return ""
	}
	switch filepath.Base(dir) {
	case "__pycache__":
		return "Python's cache"
	case "node_modules":
		if beside, err := os.ReadDir(filepath.Dir(dir)); err == nil && hasFile(beside, "package.json") {
			return "installed from package.json"
		}
	}
	if hasFile(entries, "CACHEDIR.TAG") && tagged(filepath.Join(dir, "CACHEDIR.TAG")) {
		return "marked as a cache by its CACHEDIR.TAG"
	}
	return ""
}

// hasFile reports whether entries has a regular file of exactly that name, which a
// lookup by name doesn't tell on a disk that ignores case.
func hasFile(entries []fs.DirEntry, name string) bool {
	for _, e := range entries {
		if e.Name() == name {
			info, err := e.Info()
			return err == nil && nofollow.IsRegular(info)
		}
	}
	return false
}

func tagged(file string) bool {
	f, err := nofollow.Open(file)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, len(cacheTag))
	_, err = io.ReadFull(f, head)
	return err == nil && string(head) == cacheTag
}

func sameTarget(a, b string) (bool, error) {
	at, err := os.Readlink(a)
	if err != nil {
		return false, err
	}
	bt, err := os.Readlink(b)
	return at == bt, err
}

func sameContent(a, b string) (bool, error) {
	af, err := nofollow.Open(a)
	if err != nil {
		return false, err
	}
	defer func() { _ = af.Close() }()
	bf, err := nofollow.Open(b)
	if err != nil {
		return false, err
	}
	defer func() { _ = bf.Close() }()
	const size = 64 << 10
	abuf, bbuf := make([]byte, size), make([]byte, size)
	for {
		n, aerr := io.ReadFull(af, abuf)
		m, berr := io.ReadFull(bf, bbuf)
		if !bytes.Equal(abuf[:n], bbuf[:m]) {
			return false, nil
		}
		aend, bend := ended(aerr), ended(berr)
		switch {
		case aerr != nil && !aend:
			return false, aerr
		case berr != nil && !bend:
			return false, berr
		case aend || bend:
			return aend && bend, nil
		}
	}
}

func ended(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

// reason is err without the path, which the line names already.
func reason(err error) string {
	var perr *fs.PathError
	if errors.As(err, &perr) {
		return perr.Err.Error()
	}
	return err.Error()
}

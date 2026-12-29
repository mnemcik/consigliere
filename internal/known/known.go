// Package known remembers the workspaces in which a session was started on
// this machine (specs/gh-309-workspace-trust). A session's commands follow the
// agent into another workspace only when it is one of them, so a repository
// cloned from someone else can't give a session its state by carrying a
// .cg.json. The entries are in the user's config folder, where a repository
// can't write. Nothing here runs git.
package known

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/mnemcik/consigliere/internal/jsonx"
	"github.com/mnemcik/consigliere/internal/nofollow"
)

// maxFile is the most that is read of an entry or of a git pointer file: far
// more than a path takes.
const maxFile = 64 << 10

// evalSymlinks resolves a path on disk. A test counts what is looked up. Use resolve,
// unless the result is only compared.
var evalSymlinks = filepath.EvalSymlinks

// resolve returns p, which nofollow.Leads has looked at, with its links resolved. On
// Windows the result can have names that p didn't, so it is an error when it isn't
// written in the form that is followed.
func resolve(p string) (string, error) {
	r, err := evalSymlinks(p)
	if err == nil && !nofollow.Written(r) {
		return "", nofollow.ErrLinks
	}
	return r, err
}

// errNoConfigDir says that there is no config folder to keep entries in.
var errNoConfigDir = errors.New("no config folder: the home folder isn't known, or XDG_CONFIG_HOME isn't an absolute path")

// Place identifies a workspace in all checkouts of its repository.
type Place struct {
	// Dir is the repository's shared git folder, or the workspace's own folder
	// outside git and where the checkout can't be confirmed. Its links are
	// resolved, unless cg couldn't tell that the result is the same folder.
	Dir string `json:"dir"`
	// Path leads from the top of the checkout to the workspace, with "/"; ""
	// when it is the top, or when Dir is the workspace's own folder.
	Path string `json:"path"`
	// Kind says what Dir is. An entry with neither of the two says nothing.
	Kind string `json:"kind"`
}

// What the Dir of a Place is.
const (
	// kindRepository is a repository's shared git folder.
	kindRepository = "repository"
	// kindFolder is the workspace's own folder.
	kindFolder = "folder"
)

// PlaceOf returns the place of the workspace at root. The top of its checkout
// is the nearest folder with a .git of any kind. A .git that is a real folder is
// the shared git folder; a file is followed only when the repository's git
// folder names the checkout back; a link never is, because an unpacked archive
// can bring one that leads to another repository. Whichever it is, it counts only
// when it is a git folder.
//
// The common git folder that a file names is resolved after In has confirmed it, a
// second lookup. One swapped in between isn't caught: that needs a process that can
// write to those folders while cg looks, not content planted in advance.
func PlaceOf(root string) Place {
	dir := filepath.Clean(root)
	if r, err := evalSymlinks(dir); err == nil {
		if !nofollow.Written(r) && (nofollow.Written(dir) || !filepath.IsAbs(dir)) || !sameFolder(dir, r) {
			// Not the name that the caller is in, or not the folder: nobody has checked it.
			return Place{Dir: filepath.ToSlash(dir), Kind: kindFolder}
		}
		dir = r
	}
	own := Place{Dir: filepath.ToSlash(dir), Kind: kindFolder}
	for top := dir; ; {
		c := LookAt(top)
		if c.err == nil {
			common := ""
			if !c.linked {
				if d := c.CommonDir(); d != "" && c.In(d) && isGitDir(d) {
					common = d
					// Named by a file, so its links aren't resolved yet. CommonDir
					// has looked at where they lead.
					if !c.isDir {
						r, err := resolve(d)
						if err != nil {
							return own
						}
						common = r
					}
				}
			}
			rel, err := filepath.Rel(top, dir)
			if common == "" || err != nil {
				return own
			}
			if rel == "." {
				rel = ""
			}
			return Place{Dir: filepath.ToSlash(common), Path: filepath.ToSlash(rel), Kind: kindRepository}
		}
		if !errors.Is(c.err, fs.ErrNotExist) {
			return own // it may be a checkout: nothing confirms which
		}
		parent := filepath.Dir(top)
		if parent == top {
			return own
		}
		top = parent
	}
}

// isGitDir reports whether dir has what git looks for in a git folder. HEAD can be
// a link that leads nowhere yet, so it isn't followed.
func isGitDir(dir string) bool {
	head, err := os.Lstat(filepath.Join(dir, "HEAD"))
	if err != nil || head.IsDir() {
		return false
	}
	for _, name := range []string{"objects", "refs"} {
		p := filepath.Join(dir, name)
		if nofollow.Leads(p, dir) != nil {
			return false
		}
		if info, err := os.Stat(p); err != nil || !info.IsDir() {
			return false
		}
	}
	return true
}

// Same reports whether two places are the same workspace. Their spelling decides
// first: a recorded folder on a drive that doesn't answer is then never looked up for
// another workspace. Both folders were resolved when their place was made, but for one
// that PlaceOf left as it was given: that one can only match the same spelling.
func (p Place) Same(q Place) bool {
	a, b := filepath.FromSlash(p.Dir), filepath.FromSlash(q.Dir)
	return p.Kind == q.Kind && p.Path == q.Path && sameSpelling(a, b) && SamePath(a, b)
}

// Is reports whether a session was started in the workspace at root on this
// machine. An entry that can't be read says nothing.
func Is(root string) bool {
	dir, err := entriesDir()
	if err != nil {
		return false
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) == 0 {
		return false
	}
	place := PlaceOf(root)
	for _, f := range files {
		if filepath.Ext(f.Name()) != ".json" {
			continue
		}
		data, err := readSmall(filepath.Join(dir, f.Name()))
		if err != nil {
			continue
		}
		var p Place
		if jsonx.Unmarshal(data, &p) == nil && filepath.IsAbs(filepath.FromSlash(p.Dir)) && p.Same(place) {
			return true
		}
	}
	return false
}

// Record remembers the workspace at root, unless it is known already. The entry
// gets its name only when it is complete, so sessions that start at the same
// time neither see half of one nor undo each other's.
func Record(root string) error {
	if Is(root) {
		return nil
	}
	dir, err := entriesDir()
	if err != nil {
		return err
	}
	place := PlaceOf(root)
	// JSON can't hold such a name as it is: the entry would name another folder.
	if !utf8.ValidString(place.Dir) || !utf8.ValidString(place.Path) {
		return errors.New("its path isn't valid UTF-8")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(place, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".new-*") // readable by the user only
	if err != nil {
		return err
	}
	_, werr := tmp.Write(append(data, '\n'))
	if err := errors.Join(werr, tmp.Close()); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	sum := sha256.Sum256([]byte(place.Kind + "\x00" + place.Dir + "\x00" + place.Path))
	if err := os.Rename(tmp.Name(), filepath.Join(dir, hex.EncodeToString(sum[:12])+".json")); err != nil {
		_ = os.Remove(tmp.Name())
		if Is(root) {
			return nil // another session was first (Windows, while it is read)
		}
		return err
	}
	return nil
}

// entriesDir is the folder of the entries. It never falls back to a temporary
// folder or one below the current folder, as cg's other state does: someone
// else could have put entries there.
func entriesDir() (string, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", errNoConfigDir
		}
		base = filepath.Join(home, ".config")
	}
	if !filepath.IsAbs(base) {
		return "", errNoConfigDir
	}
	return filepath.Join(base, "consigliere", "known-workspaces"), nil
}

// readSmall reads the file at path, following a link.
func readSmall(path string) ([]byte, error) {
	f, err := openFollowNoBlock(path)
	if err != nil {
		return nil, err
	}
	return readOpen(f)
}

// readOpen reads f and closes it. A FIFO or a device is refused: reading one could
// wait forever. The open file is what is checked, so it is also what is read.
func readOpen(f *os.File) ([]byte, error) {
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.IsDir() || info.Mode()&(fs.ModeNamedPipe|fs.ModeSocket|fs.ModeDevice|fs.ModeCharDevice) != 0 || info.Size() > maxFile {
		return nil, errors.New("it isn't a small regular file")
	}
	return io.ReadAll(io.LimitReader(f, maxFile))
}

// readPointer returns the path a git pointer file holds, against base (the file's
// folder) when it is relative, or "", also when it or the file leads elsewhere.
func readPointer(path, base string) string {
	if nofollow.Leads(path, base) != nil {
		return ""
	}
	data, err := readSmall(path)
	if err != nil {
		return ""
	}
	return pointer(data, "", base)
}

// pointer is readPointer for content that starts with prefix.
func pointer(data []byte, prefix, base string) string {
	p, ok := strings.CutPrefix(strings.TrimSpace(string(data)), prefix)
	if p = strings.TrimSpace(p); !ok || p == "" {
		return ""
	}
	p = filepath.FromSlash(p)
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	p = filepath.Clean(p) // git writes "/"; what is checked is what is looked up
	if nofollow.Leads(p, base) != nil {
		return ""
	}
	return p
}

// Checkout is what the .git of a folder is, as one look found it. What is read or
// compared later must still be that entry, so one put in its place meanwhile counts
// for nothing. On Windows that holds less: Go reads the entry's file ID only when it
// first compares it, so an entry swapped before that can pass.
type Checkout struct {
	// dotGit is the entry's path.
	dotGit string
	// entry is the entry itself, not what a link leads to.
	entry fs.FileInfo
	// err is why there is nothing to go by: no .git, or one that can't be read.
	err error
	// linked says that the entry is a link, on Windows also a junction.
	linked bool
	// isDir says that it is a folder, or a link to one.
	isDir bool
	// gitDir is what a file names after "gitdir:", with its links resolved, "" when
	// it names nothing that exists. The files in it name paths relative to where it
	// really is.
	gitDir string
}

// LookAt looks at the .git of dir.
func LookAt(dir string) Checkout {
	c := Checkout{dotGit: filepath.Join(dir, ".git")}
	entry, err := os.Lstat(c.dotGit)
	if err != nil {
		c.err = err
		return c
	}
	c.entry = entry
	c.isDir = entry.IsDir()
	if !c.isDir && !nofollow.IsRegular(entry) {
		c.linked = true
		if nofollow.Leads(c.dotGit, dir) != nil {
			return c
		}
		info, err := os.Stat(c.dotGit)
		c.isDir = err == nil && info.IsDir()
	}
	if c.isDir {
		return c
	}
	var data []byte
	if c.linked {
		data, err = readSmall(c.dotGit)
	} else if f, oerr := nofollow.Open(c.dotGit); oerr != nil {
		err = oerr
	} else if info, serr := f.Stat(); serr != nil || !c.found(info) {
		_ = f.Close()
		return c
	} else {
		data, err = readOpen(f)
	}
	if err == nil {
		if d := pointer(data, "gitdir:", dir); d != "" {
			if r, err := resolve(d); err == nil {
				c.gitDir = r
			}
		}
	}
	return c
}

// Linked reports whether the .git is a link: such a one proves nothing about the
// folder, because an unpacked archive can bring it.
func (c *Checkout) Linked() bool { return c.linked }

// CommonDir returns the checkout's common git directory (its .git, or what a
// linked worktree's file and its commondir name), or "" when that can't be read.
// It is what the checkout says: In confirms it. It follows a .git that is a link.
func (c *Checkout) CommonDir() string {
	switch {
	case c.isDir:
		return c.dotGit
	case c.gitDir == "":
		return ""
	}
	return readPointer(filepath.Join(c.gitDir, "commondir"), c.gitDir)
}

// In reports whether the checkout belongs to the repository whose common git
// directory is common: its .git is that directory (the main checkout), or a file
// whose "gitdir:" names an entry of the repository's worktrees/ directory whose
// own gitdir file names the .git back (a linked worktree). It follows a .git that
// is a link. (A main checkout made with --separate-git-dir never gets here: git
// lists it under the git directory's path, not the checkout's.)
//
// The git directory that a file names is looked up twice, for where it is and for
// what its gitdir file says. As in PlaceOf, a writer racing cg isn't caught.
func (c *Checkout) In(common string) bool {
	if c.isDir {
		info, err := os.Stat(common)
		return err == nil && c.found(info) && SamePath(c.dotGit, common)
	}
	worktrees := filepath.Join(common, "worktrees")
	if c.gitDir == "" || nofollow.Leads(worktrees, common) != nil || !SamePath(filepath.Dir(c.gitDir), worktrees) {
		return false
	}
	back := readPointer(filepath.Join(c.gitDir, "gitdir"), c.gitDir)
	if back == "" {
		return false
	}
	info, err := os.Stat(back)
	return err == nil && c.found(info) && SamePath(back, c.dotGit)
}

// found reports whether info is the entry that the look found. Of a link that says
// nothing: it is followed.
func (c *Checkout) found(info fs.FileInfo) bool {
	return c.linked || os.SameFile(c.entry, info)
}

// sameFolder reports whether resolved is the folder dir. On Windows Go can resolve a
// path to another one than the system opens.
func sameFolder(dir, resolved string) bool {
	a, err := os.Stat(dir)
	if err != nil {
		return false
	}
	b, err := os.Stat(resolved)
	return err == nil && os.SameFile(a, b)
}

// SamePath reports whether a and b are the same existing file or directory,
// whatever the spelling. Both must be the same file (os.SameFile) and resolve
// (symlinks followed) to the same path compared ignoring case and Unicode
// normalisation (NFC vs NFD names on macOS). The file check catches a
// different directory that happens to share a name on a case-sensitive
// filesystem; the path check catches filesystems whose file IDs aren't unique
// (some network, FUSE and overlay mounts). A path that can't be resolved, or
// two spellings the string check can't equate (a bind mount, a Windows
// junction), match nothing: the callers then fail closed.
func SamePath(a, b string) bool {
	ra, err := evalSymlinks(a)
	if err != nil {
		return false
	}
	rb, err := evalSymlinks(b)
	if err != nil {
		return false
	}
	if !sameSpelling(ra, rb) {
		return false
	}
	// Not ra and rb: on Windows they can have names that nobody has checked.
	ia, err := os.Stat(a)
	if err != nil {
		return false
	}
	ib, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(ia, ib)
}

// sameSpelling compares two resolved paths, ignoring case and Unicode
// normalisation. It looks nothing up.
func sameSpelling(a, b string) bool {
	return strings.EqualFold(norm.NFC.String(filepath.Clean(a)), norm.NFC.String(filepath.Clean(b)))
}

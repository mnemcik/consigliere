// Package keptfiles moves a single file, link or folder between two folders
// without letting anyone new in (Move), which `cg migrate names --apply` uses.
//
// It also deletes the holding folders that `cg worktree remove --keep-ignored`
// of an earlier cg made for a worktree's ignored files, once they are older than
// the retention period (Prune). Nothing makes new ones, so that part can go
// after the next major version.
package keptfiles

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Retention is how long a holding folder is kept, judged by the time in its
// name.
const Retention = 14 * 24 * time.Hour

// timeLayout is the UTC time at the start of a holding folder's name.
const timeLayout = "20060102T150405Z"

// folderName matches the holding folders, <UTC time>-<repo folder name>--<slug>;
// Prune touches no other entry.
var folderName = regexp.MustCompile(`^(\d{8}T\d{6}Z)-.+$`)

// ErrNoHome is returned by Root when neither XDG_CONFIG_HOME nor a home
// directory is available.
var ErrNoHome = errors.New("no home directory found (HOME unset) and XDG_CONFIG_HOME is not set")

// Root returns the directory holding every holding folder:
// $XDG_CONFIG_HOME/consigliere/kept-worktree-files, else
// <home>/.config/consigliere/kept-worktree-files, the config root cg's other
// per-user state uses.
func Root() (string, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return "", ErrNoHome
		}
		base = filepath.Join(home, ".config")
	}
	abs, err := filepath.Abs(base)
	if err != nil {
		return "", err
	}
	return filepath.Join(abs, "consigliere", "kept-worktree-files"), nil
}

// rename is renameAt; tests replace it to make a move fail.
var rename = renameAt

// writable gives the owner read, write and search permission on every
// directory of the tree at rel inside root that lacks one, so the walk can
// enter it and RemoveAll can delete what a read-only (a Go module cache, for
// one) or unreadable directory holds. It changes nothing when rel
// isn't a directory.
func writable(root *os.Root, rel string) error {
	fi, err := root.Lstat(rel)
	if err != nil || !fi.IsDir() {
		return err
	}
	return fs.WalkDir(root.FS(), rel, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if perm := info.Mode().Perm(); perm&0o700 != 0o700 {
			return root.Chmod(p, perm|0o700)
		}
		return nil
	})
}

// Prune deletes the holding folders under root whose name's time is more than
// Retention before now. Entries whose name doesn't match the pattern, and
// anything that isn't a directory, are left alone. A missing root is not an
// error. It goes on past a folder it can't delete and returns the errors
// joined.
func Prune(root string, now time.Time) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	var errs []error
	for _, e := range entries {
		m := folderName.FindStringSubmatch(e.Name())
		if m == nil || !e.IsDir() { // IsDir is false for a symbolic link
			continue
		}
		at, err := time.Parse(timeLayout, m[1])
		if err != nil || now.Sub(at) <= Retention {
			continue
		}
		if err := removeTree(root, e.Name()); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// removeTree deletes the directory tree name directly under root, read-only
// directories in it included. It works through a root opened at root, so an
// entry swapped for a link to somewhere else is refused, not followed.
func removeTree(root, name string) error {
	r, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer func() { _ = r.Close() }()
	if fi, err := r.Lstat(name); err != nil || !fi.IsDir() {
		return err
	}
	if err := writable(r, name); err != nil {
		return err
	}
	return r.RemoveAll(name)
}

// Move moves the file, link or folder at rel from one root to the same path in
// the other. It only renames: it never replaces an entry there, never copies,
// and follows no link. No folder on the way lets anyone in who couldn't get into
// the one the entry was in: a new one gets the same permissions, and one that is
// there loses what the other doesn't have. Nothing is moved where that can't be
// told, because of an access list, or where the folder there is another user's.
func Move(from, to *os.Root, rel string) error { return move(from, to, rel, false) }

func move(from, to *os.Root, rel string, made bool) error {
	failed := func(err error) error { return &fs.PathError{Op: "move", Path: rel, Err: err} }
	fd, err := from.Open(".")
	if err != nil {
		return err
	}
	defer func() { _ = fd.Close() }()
	td, err := to.Open(".")
	if err != nil {
		return err
	}
	defer func() { _ = td.Close() }()
	switch may, err := ownerMayHave(fd, td); {
	case err != nil:
		return failed(err)
	case !may:
		return failed(errOwner)
	}
	switch differ, err := accessListsDiffer(fd, td); {
	case err != nil:
		return failed(err)
	case differ:
		return failed(errAccessList)
	}
	if err := sameAccess(fd, td, to, made); err != nil {
		return failed(err)
	}
	name, rest, deeper := strings.Cut(rel, "/")
	if !deeper {
		if err := rename(fd, td, name); err != nil {
			return failed(err)
		}
		return nil
	}
	src, _, err := OpenFolder(from, name)
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	dst, _, err := OpenFolder(to, name)
	made = errors.Is(err, fs.ErrNotExist)
	if made {
		if err := to.Mkdir(name, 0o700); err != nil {
			return err
		}
		if dst, _, err = OpenFolder(to, name); err != nil {
			_ = RemoveDir(to, name)
		}
	}
	if err != nil {
		return err
	}
	err = move(src, dst, rest, made)
	_ = dst.Close() // Windows removes no folder that is open
	if err != nil && made {
		_ = RemoveDir(to, name)
	}
	return err
}

var (
	errNotFolder  = errors.New("it isn't a folder, or it was replaced meanwhile")
	errOwner      = errors.New("its new folder belongs to another user")
	errAccessList = errors.New("its old or new folder has an access list, so others could get access to it")
)

// OpenFolder opens the folder called name in parent. It fails when that is a
// link, also one put there between the check and the opening.
func OpenFolder(parent *os.Root, name string) (*os.Root, fs.FileInfo, error) {
	info, err := parent.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	bad := &fs.PathError{Op: "open", Path: name, Err: errNotFolder}
	if !info.IsDir() {
		return nil, nil, bad
	}
	r, err := parent.OpenRoot(name)
	if err != nil {
		return nil, nil, err
	}
	if opened, err := r.Stat("."); err != nil || !os.SameFile(info, opened) {
		_ = r.Close()
		return nil, nil, bad
	}
	return r, info, nil
}

// sameAccess gives the folder td, opened from to, no more permissions than fd has.
func sameAccess(fd, td *os.File, to *os.Root, made bool) error {
	info, err := fd.Stat()
	if err != nil {
		return err
	}
	there, err := td.Stat()
	if err != nil {
		return err
	}
	want := access(info.Mode().Perm(), sameGroup(info, there))
	if !made {
		want &= there.Mode().Perm() | 0o700
	}
	if want == there.Mode().Perm() {
		return nil
	}
	return to.Chmod(".", want|there.Mode()&(fs.ModeSetgid|fs.ModeSticky))
}

// access is what a folder may allow when what it gets was in one with perm.
func access(perm fs.FileMode, sameGroup bool) fs.FileMode {
	if !sameGroup {
		// The group's part would be another group's, and the old group is
		// among the others here: they get only what it had.
		perm &^= 0o070 | 0o007&^(perm>>3)
	}
	return perm | 0o700
}

// RemoveDir removes the empty folder called name in dir. It leaves anything
// else that has the name, a link too.
func RemoveDir(dir *os.Root, name string) error {
	parent, err := dir.Open(path.Dir(name))
	if err != nil {
		return err
	}
	defer func() { _ = parent.Close() }()
	return removeDirAt(dir, parent, name)
}

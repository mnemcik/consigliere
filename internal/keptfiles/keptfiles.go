// Package keptfiles keeps the ignored files of a worktree that
// `cg worktree remove --keep-ignored` removes: it moves them into a per-user
// holding folder before the worktree is deleted, and deletes holding folders
// once they are older than the retention period.
package keptfiles

import (
	"errors"
	"fmt"
	"io"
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

// folderName matches the holding folders this package creates; Prune touches
// no other entry.
var folderName = regexp.MustCompile(`^(\d{8}T\d{6}Z)-.+$`)

// ErrNoHome is returned by Root when neither XDG_CONFIG_HOME nor a home
// directory is available. There is no temp-dir fallback: kept files must
// survive a reboot.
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

// FolderName is the name of the holding folder for the worktree <repo>--<slug>
// removed at now: <UTC time>-<repo folder name>--<slug>.
func FolderName(now time.Time, repoName, slug string) string {
	return now.UTC().Format(timeLayout) + "-" + repoName + "--" + slug
}

// rename is renameAt; tests replace it to force the copy fallback.
var rename = renameAt

// removeAll is (*os.Root).RemoveAll; tests replace it to make deleting an
// original fail after its copy.
var removeAll = (*os.Root).RemoveAll

// partlyDeletedError is keepOne's error when the copy of a path completed but
// deleting the original failed partway: the destination holds a complete
// copy, the source what is left of the original.
type partlyDeletedError struct{ err error }

func (e *partlyDeletedError) Error() string { return e.err.Error() }
func (e *partlyDeletedError) Unwrap() error { return e.err }

// Keep moves each path in paths (slash-separated, relative to src; a trailing
// slash, as git prints a directory, is ignored) to the same relative path
// under dst, which it creates (it must not exist yet). It renames each path
// between directory handles opened through roots at src and dst; when that
// fails (another filesystem, or a platform without such a rename), it copies
// it through the roots (directories, regular files with their mode bits,
// symbolic links as links) and deletes the original only once the copy is
// complete. Neither way follows a link out of src or dst. It stops at the
// first path it can't keep and returns the paths kept so far with an error
// naming that path; a path whose copy completed but whose original was only
// partly deleted counts as kept, and the error says so.
func Keep(src, dst string, paths []string) (kept []string, err error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return nil, fmt.Errorf("create %s: %w", filepath.Dir(dst), err)
	}
	if err := os.Mkdir(dst, 0o700); err != nil {
		return nil, fmt.Errorf("create holding folder %s: %w", dst, err)
	}
	from, err := os.OpenRoot(src)
	if err != nil {
		return nil, err
	}
	defer func() { _ = from.Close() }()
	to, err := os.OpenRoot(dst)
	if err != nil {
		return nil, err
	}
	defer func() { _ = to.Close() }()
	for _, p := range paths {
		rel := strings.TrimSuffix(p, "/")
		if !fs.ValidPath(rel) || rel == "." || !filepath.IsLocal(filepath.FromSlash(rel)) {
			return kept, fmt.Errorf("could not keep %s: not a path inside the worktree", p)
		}
		if err := keepOne(from, to, rel); err != nil {
			var partly *partlyDeletedError
			if errors.As(err, &partly) {
				return append(kept, p), fmt.Errorf("kept %s, but its original in the worktree was only partly deleted: %w", p, partly.err)
			}
			return kept, fmt.Errorf("could not keep %s: %w", p, err)
		}
		kept = append(kept, p)
	}
	return kept, nil
}

// Restore moves the paths Keep kept (kept, as Keep returned them) from dst
// back to the same relative paths under src, the reverse of Keep, for a
// removal that failed after Keep. It never replaces a path that exists under
// src again. Once every path is back, it deletes dst when only directories are
// left in it. It goes on past a path it can't move back and returns the
// errors joined, each naming its path.
func Restore(dst, src string, kept []string) error {
	from, err := os.OpenRoot(dst)
	if err != nil {
		return err
	}
	to, err := os.OpenRoot(src)
	if err != nil {
		_ = from.Close()
		return err
	}
	var errs []error
	for _, p := range kept {
		rel := strings.TrimSuffix(p, "/")
		if _, err := to.Lstat(rel); err == nil {
			errs = append(errs, fmt.Errorf("could not move %s back: it exists in the worktree again", p))
			continue
		}
		if err := keepOne(from, to, rel); err != nil {
			var partly *partlyDeletedError
			if errors.As(err, &partly) {
				errs = append(errs, fmt.Errorf("moved %s back, but its kept copy was only partly deleted: %w", p, partly.err))
				continue
			}
			errs = append(errs, fmt.Errorf("could not move %s back: %w", p, err))
		}
	}
	_ = from.Close()
	_ = to.Close()
	if len(errs) > 0 {
		return errors.Join(errs...)
	}
	if onlyDirs(dst) {
		return os.RemoveAll(dst)
	}
	return nil
}

// onlyDirs reports whether the tree at dir holds nothing but directories.
func onlyDirs(dir string) bool {
	only := true
	err := filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			only = false
			return fs.SkipAll
		}
		return nil
	})
	return err == nil && only
}

// keepOne moves rel from one root to the same path in the other, never
// replacing an entry there. It renames between the parent directories opened
// through the roots, and copies through the roots when that fails. When the
// copy completed but deleting the original failed, the error is a
// *partlyDeletedError.
func keepOne(from, to *os.Root, rel string) error {
	dir, name := path.Dir(rel), path.Base(rel)
	if dir != "." {
		if err := to.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	if moveAt(from, to, dir, name) == nil {
		return nil
	}
	if _, err := to.Lstat(rel); !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s exists at the destination", rel)
	}
	if err := copyTree(from, to, rel); err != nil {
		return err
	}
	if err := writable(from, rel); err != nil {
		return &partlyDeletedError{err}
	}
	if err := removeAll(from, rel); err != nil {
		return &partlyDeletedError{err}
	}
	return nil
}

// moveAt renames dir/name in from to dir/name in to, through the directory
// handles the roots open.
func moveAt(from, to *os.Root, dir, name string) error {
	fd, err := from.Open(dir)
	if err != nil {
		return err
	}
	defer func() { _ = fd.Close() }()
	td, err := to.Open(dir)
	if err != nil {
		return err
	}
	defer func() { _ = td.Close() }()
	return rename(fd, td, name)
}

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

// copyTree copies the file, link or directory tree at rel from one root to
// the other, without following symbolic links. Any other file type is an
// error.
func copyTree(from, to *os.Root, rel string) error {
	fi, err := from.Lstat(rel)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return copyEntry(from, to, rel, fi.Mode())
	}
	return fs.WalkDir(from.FS(), rel, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return copyEntry(from, to, p, info.Mode())
	})
}

// copyEntry copies one directory (created empty), regular file or symbolic
// link at rel.
func copyEntry(from, to *os.Root, rel string, mode fs.FileMode) error {
	switch {
	case mode.IsDir():
		return to.MkdirAll(rel, 0o700)
	case mode.IsRegular():
		return copyFile(from, to, rel, mode.Perm())
	case mode&fs.ModeSymlink != 0:
		link, err := from.Readlink(rel)
		if err != nil {
			return err
		}
		return to.Symlink(link, rel)
	default:
		return fmt.Errorf("%s: cannot copy a file of type %s", rel, mode.Type())
	}
}

// copyFile copies the regular file rel to a new file with perm.
func copyFile(from, to *os.Root, rel string, perm fs.FileMode) error {
	in, err := from.Open(rel)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := to.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	// The umask may have narrowed perm at creation.
	return to.Chmod(rel, perm)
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

// Inside reports whether p, once the symbolic links in its longest existing
// ancestor are resolved, is dir or lies under it: a holding folder there
// would be deleted with the worktree. An existing ancestor of p that is the
// same directory as dir (os.SameFile, so a different letter case on a
// case-insensitive filesystem matches too) counts, as does a path under dir
// resolved the same way.
func Inside(p, dir string) (bool, error) {
	rp, err := resolveExisting(p)
	if err != nil {
		return false, err
	}
	rd, err := resolveExisting(dir)
	if err != nil {
		return false, err
	}
	if rel, err := filepath.Rel(rd, rp); err == nil && (rel == "." || filepath.IsLocal(rel)) {
		return true, nil
	}
	dfi, err := os.Stat(rd)
	if err != nil {
		return false, nil //nolint:nilerr // no directory there: nothing for the removal to delete
	}
	for q := rp; ; q = filepath.Dir(q) {
		if fi, err := os.Stat(q); err == nil && os.SameFile(fi, dfi) {
			return true, nil
		}
		if filepath.Dir(q) == q {
			return false, nil
		}
	}
}

// resolveExisting resolves the symbolic links in the longest existing
// ancestor of the absolute form of p and joins the rest to it.
func resolveExisting(p string) (string, error) {
	p, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	var rest []string
	for {
		r, err := filepath.EvalSymlinks(p)
		if err == nil {
			return filepath.Join(append([]string{r}, rest...)...), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(p)
		if parent == p {
			return "", err
		}
		rest = append([]string{filepath.Base(p)}, rest...)
		p = parent
	}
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

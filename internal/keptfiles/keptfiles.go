// Package keptfiles deletes the holding folders that `cg worktree remove
// --keep-ignored` of an earlier cg made for a worktree's ignored files, once
// they are older than the retention period. Nothing makes new ones, so the
// package can go after the next major version.
package keptfiles

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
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

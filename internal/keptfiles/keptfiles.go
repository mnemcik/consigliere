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

// rename is os.Rename; tests replace it to force the copy fallback.
var rename = os.Rename

// Keep moves each path in paths (slash-separated, relative to src; a trailing
// slash, as git prints a directory, is ignored) to the same relative path
// under dst, which it creates (it must not exist yet). It renames each path;
// when that fails, it copies it (directories, regular files with their mode
// bits, symbolic links as links) and deletes the original only once the copy
// is complete. It stops at the first path it can't keep and returns the paths
// kept so far with an error naming that path.
func Keep(src, dst string, paths []string) (kept []string, err error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return nil, fmt.Errorf("create %s: %w", filepath.Dir(dst), err)
	}
	if err := os.Mkdir(dst, 0o700); err != nil {
		return nil, fmt.Errorf("create holding folder %s: %w", dst, err)
	}
	// The copy works through roots, so a path swapped for a link while it
	// runs can't lead it outside the worktree or the holding folder.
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
		if err := keepOne(from, to, src, dst, rel); err != nil {
			return kept, fmt.Errorf("could not keep %s: %w", p, err)
		}
		kept = append(kept, p)
	}
	return kept, nil
}

// keepOne moves rel from the src tree to the dst tree, copying when a rename
// fails.
func keepOne(from, to *os.Root, src, dst, rel string) error {
	if dir := path.Dir(rel); dir != "." {
		if err := to.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	if rename(filepath.Join(src, filepath.FromSlash(rel)), filepath.Join(dst, filepath.FromSlash(rel))) == nil {
		return nil
	}
	if err := copyTree(from, to, rel); err != nil {
		return err
	}
	return from.RemoveAll(rel)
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
		if err := os.RemoveAll(filepath.Join(root, e.Name())); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

package extension

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"syscall"

	"github.com/mnemcik/consigliere/internal/session"
)

// Everything cg writes, deletes, renames or changes the mode of for an extension
// goes through the functions here. A link that stays inside the workspace works; a
// file that a link leads outside is refused, whatever the caller checked
// before.

// AfterWrite, when set (tests only), runs after each change to a file, with its
// workspace-relative path. Its error is the change's.
var AfterWrite func(rel string) error

// changed is what a function that has changed rel returns.
func changed(rel string) error {
	if AfterWrite == nil {
		return nil
	}
	return AfterWrite(rel)
}

// placeInside returns the workspace's own folder with its links resolved, and
// where rel leads, relative to it and slash-separated. It refuses a rel that
// leads outside. own says a link at rel itself isn't followed: only the folder
// has to be inside.
func placeInside(root, rel string, own bool) (rootReal, at string, err error) {
	rootReal, err = resolvePath(root)
	if err != nil {
		return "", "", err
	}
	follow := rel
	if own {
		follow = path.Dir(rel)
	}
	p, err := resolvePath(filepath.Join(rootReal, filepath.FromSlash(follow)))
	if err != nil {
		return "", "", fmt.Errorf("can't tell where %s leads: %w", session.Neutralise(rel), err)
	}
	if own {
		p = filepath.Join(p, path.Base(rel))
	}
	at, ok := relWithin(rootReal, p)
	if !ok || at == "" {
		return "", "", fmt.Errorf("%s leads through a link to %s, outside the workspace, and cg doesn't write or delete files there for an extension; replace the link with the real file or folder and run the command again",
			session.Neutralise(rel), session.Neutralise(p))
	}
	return rootReal, at, nil
}

// checkLeadsInside refuses rel when a link leads it outside the workspace.
func checkLeadsInside(root, rel string) error {
	_, _, err := placeInside(root, rel, false)
	return err
}

// openPlace opens the folder that holds rel (see placeInside) below a handle on
// the workspace's own folder, so a folder swapped for a link leading out since
// then fails. create makes a missing folder.
func openPlace(root, rel string, own, create bool) (folder *os.Root, base string, err error) {
	rootReal, at, err := placeInside(root, rel, own)
	if err != nil {
		return nil, "", err
	}
	ws, err := os.OpenRoot(rootReal)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = ws.Close() }()
	dir := path.Dir(at)
	if create {
		if err := ws.MkdirAll(dir, 0o755); err != nil {
			return nil, "", err
		}
	}
	folder, err = ws.OpenRoot(dir)
	return folder, path.Base(at), err
}

// writeFile writes data to rel in the workspace at root as writeFileAtomic
// does: atomically, through a link, and with an existing file's mode kept. A
// link to a missing file inside the workspace gets that file.
func writeFile(root, rel string, data []byte, perm os.FileMode) error {
	return writePlace(root, rel, data, perm, false, false)
}

// writeFileMode is writeFile with mode always applied, existing file or not.
func writeFileMode(root, rel string, data []byte, mode os.FileMode) error {
	return writePlace(root, rel, data, mode, true, false)
}

// writeOwnFile is writeFileMode for a hook file: a link at rel is replaced, not
// followed.
func writeOwnFile(root, rel string, data []byte, mode os.FileMode) error {
	return writePlace(root, rel, data, mode, true, true)
}

func writePlace(root, rel string, data []byte, mode os.FileMode, force, own bool) error {
	folder, base, err := openPlace(root, rel, own, true)
	if err != nil {
		return err
	}
	defer func() { _ = folder.Close() }()
	if info, err := folder.Lstat(base); err == nil && info.Mode()&fs.ModeSymlink == 0 {
		if info.Mode().Perm()&0o200 == 0 {
			return &fs.PathError{Op: "write", Path: rel, Err: fs.ErrPermission}
		}
		if !force {
			mode = info.Mode().Perm()
		}
	}
	tmp := "." + base + ".cg-tmp-" + rand.Text()
	f, err := folder.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = folder.Rename(tmp, base)
	}
	if err != nil {
		_ = folder.Remove(tmp)
		return err
	}
	return changed(rel)
}

// removeFile removes the file at rel in the workspace at root, if there is one.
// A link at rel goes itself, its target stays; one that leads outside is
// refused. A directory stays.
func removeFile(root, rel string) error {
	if there, err := isThere(root, rel); err != nil || !there {
		return err
	}
	if err := checkLeadsInside(root, rel); err != nil {
		return err
	}
	return removeOwnFile(root, rel)
}

// removeOwnFile is removeFile for a hook file: only its folder has to be inside
// the workspace, so a link there can always go.
func removeOwnFile(root, rel string) error {
	if there, err := isThere(root, rel); err != nil || !there {
		return err
	}
	folder, base, err := openPlace(root, rel, true, false)
	if err != nil {
		return err
	}
	defer func() { _ = folder.Close() }()
	if info, err := folder.Lstat(base); err != nil || info.IsDir() {
		return err
	}
	if err := folder.Remove(base); err != nil {
		return err
	}
	return changed(rel)
}

// replaceWithLink puts a symbolic link to target at rel in the workspace at
// root, in place of a file there.
func replaceWithLink(root, rel, target string) error {
	if err := removeOwnFile(root, rel); err != nil {
		return err
	}
	folder, base, err := openPlace(root, rel, true, true)
	if err != nil {
		return err
	}
	defer func() { _ = folder.Close() }()
	return folder.Symlink(target, base)
}

// removeEmptyDir removes the directory at rel in the workspace at root when it
// is empty, and never a link there.
func removeEmptyDir(root, rel string) error {
	folder, base, err := openPlace(root, rel, true, false)
	if err != nil {
		return err
	}
	defer func() { _ = folder.Close() }()
	if info, err := folder.Lstat(base); err != nil || !info.IsDir() {
		return err
	}
	return folder.Remove(base)
}

// chmodFile sets the mode of the regular file at rel in the workspace at root.
func chmodFile(root, rel string, mode os.FileMode) error {
	folder, base, err := openPlace(root, rel, true, false)
	if err != nil {
		return err
	}
	defer func() { _ = folder.Close() }()
	info, err := folder.Lstat(base)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s isn't a regular file", session.Neutralise(rel))
	}
	if err := folder.Chmod(base, mode); err != nil {
		return err
	}
	return changed(rel)
}

// renameFile renames from to to, both in the workspace at root and in folders
// that exist.
func renameFile(root, from, to string) error {
	rootReal, src, err := placeInside(root, from, true)
	if err != nil {
		return err
	}
	_, dst, err := placeInside(root, to, true)
	if err != nil {
		return err
	}
	ws, err := os.OpenRoot(rootReal)
	if err != nil {
		return err
	}
	defer func() { _ = ws.Close() }()
	if err := ws.Rename(src, dst); err != nil {
		return err
	}
	return changed(to)
}

// isThere reports whether something is at rel in the workspace at root, a link
// to nothing included.
func isThere(root, rel string) (bool, error) {
	_, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel)))
	if missing(err) {
		return false, nil
	}
	return err == nil, err
}

// missing reports whether err says that nothing is at a path.
func missing(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// CheckLedger refuses when the ledger of extension name leads outside the
// workspace or into .git, for a command that writes it last.
func CheckLedger(root, name string) error {
	c, err := newDestChecker(root)
	if err != nil {
		return err
	}
	return c.checkKept(ledgerFile(name))
}

// WriteFile is writeFile for `cg extension resolve`.
func WriteFile(root, rel string, data []byte, perm os.FileMode) error {
	return writeFile(root, rel, data, perm)
}

// RemoveLedger deletes the ledger of extension name, if there is one.
func RemoveLedger(root, name string) error {
	return removeFile(root, ledgerFile(name))
}

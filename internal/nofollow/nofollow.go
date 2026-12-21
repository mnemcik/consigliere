// Package nofollow opens workspace files that a shared or cloned workspace
// can plant, without following a link at them or at the folders above them.
//
// A link could lead to a file outside the workspace, and a FIFO or a device
// at the path would block the reader or never end, so only a regular file is
// read, reached through real directories.
package nofollow

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// opOpen is the operation named in the errors this package returns.
const opOpen = "open"

// ErrNotRegular is returned for an entry that cg doesn't read: a link, a
// directory, a FIFO, a device, a socket, or a file swapped in between the
// check and the open.
var ErrNotRegular = errors.New("not a regular file")

// ErrOutside is returned for a path that doesn't stay inside the folder it is
// read under: an absolute path, one that climbs out with "..", or an empty
// one.
var ErrOutside = errors.New("not a path inside the workspace")

// ErrNotDir is returned for a folder on the way to a file that isn't a real
// directory: a link (even one to a directory) or anything else.
var ErrNotDir = errors.New("not a directory")

// IsDir reports whether path is a real directory, not a link to one. Lstat
// reports no directory for a link, and on Windows for a junction or another
// name-surrogate reparse point either.
func IsDir(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir()
}

// Open opens path for reading only when it is a regular file. The entry is
// checked with Lstat first; the open looks the path up again, so an entry
// swapped in between is opened, without following a link or blocking on a
// FIFO (openNoBlock), but never returned: the opened file must be regular
// and the same file the check saw (on Windows os.SameFile looks the path up
// once more, so that check is weaker there). The folders above path are not
// checked; OpenUnder checks them.
func Open(path string) (*os.File, error) {
	pre, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !isRegular(pre) {
		return nil, &os.PathError{Op: opOpen, Path: path, Err: ErrNotRegular}
	}
	f, err := openNoBlock(path)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !isRegular(info) || !os.SameFile(pre, info) {
		_ = f.Close()
		if err != nil {
			return nil, err
		}
		return nil, &os.PathError{Op: opOpen, Path: path, Err: ErrNotRegular}
	}
	return f, nil
}

// OpenUnder opens the file at rel, a path relative to the folder root, as
// Open does, and only when rel stays inside root and every folder between
// root and the file is a real directory (IsDir). root itself is trusted as
// given. A folder swapped for a link after its check is not caught; that
// needs a writer racing cg, not content planted in advance.
//
// rel can come from configuration a cloned workspace carries (the project
// index path in .cg.json), so an absolute path, a path that climbs out of
// root with "..", an empty path and, on Windows, a reserved device name are
// refused (ErrOutside; filepath.IsLocal). A rel that ends in a separator
// names a folder, so it is refused too.
func OpenUnder(root, rel string) (*os.File, error) {
	rel = filepath.FromSlash(rel)
	if !filepath.IsLocal(rel) {
		return nil, &os.PathError{Op: opOpen, Path: rel, Err: ErrOutside}
	}
	if strings.HasSuffix(rel, string(filepath.Separator)) {
		return nil, &os.PathError{Op: opOpen, Path: filepath.Join(root, rel), Err: ErrNotRegular}
	}
	rel = filepath.Clean(rel)
	parts := strings.Split(rel, string(filepath.Separator))
	dir := root
	for _, part := range parts[:len(parts)-1] {
		if part == "" || part == "." {
			continue
		}
		dir = filepath.Join(dir, part)
		if !IsDir(dir) {
			if _, err := os.Lstat(dir); err != nil {
				return nil, err
			}
			return nil, &os.PathError{Op: opOpen, Path: dir, Err: ErrNotDir}
		}
	}
	return Open(filepath.Join(root, rel))
}

// IsRegular reports whether info describes a regular file as Open accepts
// one: on Windows also a file that a sync client keeps on demand.
func IsRegular(info fs.FileInfo) bool {
	return isRegular(info)
}

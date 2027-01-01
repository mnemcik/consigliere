package autosync

import (
	"context"
	"io"
	"strings"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// Tree is a workspace as a commit has it. Its paths are relative to the
// workspace, with "/". No link is followed.
type Tree struct {
	dir     string // in the repository
	prefix  string // of the workspace in the repository: "" or "a/b/"
	entries map[string]gitx.TreeEntry
}

// ReadTree reads the tree of commit in the repository dir is in.
func ReadTree(ctx context.Context, dir, prefix, commit string) (*Tree, error) {
	list, err := gitx.ListTree(ctx, dir, commit)
	if err != nil {
		return nil, err
	}
	t := &Tree{dir: dir, prefix: prefix, entries: make(map[string]gitx.TreeEntry, len(list))}
	for i := range list {
		t.entries[list[i].Path] = list[i]
	}
	return t, nil
}

// Linked reports whether path is, or is below, a symbolic link or a submodule.
func (t *Tree) Linked(path string) bool {
	full := t.prefix + path
	for i := range len(full) + 1 {
		if i < len(full) && full[i] != '/' {
			continue
		}
		if e, ok := t.entries[full[:i]]; ok && !e.Regular() {
			return true
		}
	}
	return false
}

// Has reports whether the commit has a file at path, or a link there or above it.
func (t *Tree) Has(path string) bool {
	_, ok := t.entries[t.prefix+path]
	return ok || t.Linked(path)
}

// taken reports whether the commit has a file in place of a folder above full, or
// a folder at full. git would take the user's files out for a file put there.
func (t *Tree) taken(full string) bool {
	for i := range len(full) {
		if full[i] == '/' {
			if _, ok := t.entries[full[:i]]; ok {
				return true
			}
		}
	}
	for p := range t.entries {
		if strings.HasPrefix(p, full+"/") {
			return true
		}
	}
	return false
}

// Read returns the contents of those of the paths that are regular files. Those with
// more than workspace.MaxManagedBytes, which cg doesn't read, are in tooBig instead.
func (t *Tree) Read(ctx context.Context, paths ...string) (out map[string][]byte, tooBig []string, err error) {
	var ids, at []string
	for _, p := range paths {
		if e, ok := t.entries[t.prefix+p]; ok && e.Regular() {
			ids, at = append(ids, e.ID), append(at, p)
		}
	}
	out = make(map[string][]byte, len(ids))
	err = gitx.ReadBlobs(ctx, t.dir, ids, func(i int, size int64, r io.Reader) error {
		if size > workspace.MaxManagedBytes {
			tooBig = append(tooBig, at[i])
			return nil
		}
		data, err := io.ReadAll(r)
		out[at[i]] = data
		return err
	})
	return out, tooBig, err
}

// full returns the paths from the top of the repository.
func (t *Tree) full(paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = t.prefix + p
	}
	return out
}

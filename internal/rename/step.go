// Package rename gives projects and areas new names in a workspace's git
// repository: the folder or file, every reference cg knows, and the record of
// renames. It works on commits, not on a checkout, so nothing is left behind
// when it is interrupted, and a link in the workspace is never followed.
package rename

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/namecheck"
	"github.com/mnemcik/consigliere/internal/session"
)

// Tree is the workspace in one commit.
type Tree struct {
	Commit string
	dir    string // where git runs
	prefix string // the workspace folder in the repository, "" or ending in "/"
	files  map[string]gitx.TreeEntry
	paths  []string            // of files, sorted
	dirs   map[string]bool     // every folder
	kept   map[string][]byte   // the content of the files that uses are looked for in
	notes  map[string][]string // the Markdown files by namecheck.NoteKey
}

// ReadTree reads the workspace at root as it is in commit, a full id.
func ReadTree(ctx context.Context, root, commit string) (*Tree, error) {
	out, err := gitx.RunRaw(ctx, root, "rev-parse", "--show-prefix")
	if err != nil {
		return nil, err
	}
	t := &Tree{Commit: commit, dir: root, prefix: strings.TrimSuffix(string(out), "\n"),
		files: map[string]gitx.TreeEntry{}, dirs: map[string]bool{}, notes: map[string][]string{}}
	list, err := gitx.ListTree(ctx, root, commit)
	if err != nil {
		return nil, err
	}
	for _, e := range list {
		rel, ok := strings.CutPrefix(e.Path, t.prefix)
		if !ok {
			continue
		}
		e.Path = rel
		t.files[rel] = e
		t.paths = append(t.paths, rel)
		for i := strings.LastIndexByte(rel, '/'); i > 0 && !t.dirs[rel[:i]]; i = strings.LastIndexByte(rel[:i], '/') {
			t.dirs[rel[:i]] = true
		}
		if e.Regular() && namecheck.IsMarkdown(rel) {
			key := namecheck.NoteKey(rel)
			t.notes[key] = append(t.notes[key], rel)
		}
	}
	slices.Sort(t.paths)
	return t, nil
}

// entries lists the entries of a folder at the top of the workspace.
func (t *Tree) entries(folder string) []string {
	var out []string
	last := ""
	i, _ := slices.BinarySearch(t.paths, folder+"/")
	for ; i < len(t.paths) && strings.HasPrefix(t.paths[i], folder+"/"); i++ {
		name, _, _ := strings.Cut(t.paths[i][len(folder)+1:], "/")
		if name != last || len(out) == 0 {
			out = append(out, name)
			last = name
		}
	}
	slices.Sort(out) // "a", "a b/x" and "a/x" don't come in the order of the names
	return slices.Compact(out)
}

// read calls fn with each of the files in paths, in order.
func (t *Tree) read(ctx context.Context, paths []string, fn func(p string, size int64, r io.Reader) error) error {
	ids := make([]string, len(paths))
	for i, p := range paths {
		ids[i] = t.files[p].ID
	}
	return gitx.ReadBlobs(ctx, t.dir, ids, func(i int, size int64, r io.Reader) error { return fn(paths[i], size, r) })
}

// file returns the content of a regular file. ok is false when there is none,
// or it is larger than limit.
func (t *Tree) file(ctx context.Context, p string, limit int64) (data []byte, ok bool, err error) {
	if e, found := t.files[p]; !found || !e.Regular() {
		return nil, false, nil
	}
	err = t.read(ctx, []string{p}, func(_ string, size int64, r io.Reader) error {
		if size > limit {
			return nil
		}
		ok = true
		data, err = io.ReadAll(r)
		return err
	})
	return data, ok && err == nil, err
}

// kindOf is the namecheck kind of a rename.
func kindOf(r session.Rename) namecheck.Kind {
	if r.Kind == session.RenameArea {
		return namecheck.Area
	}
	return namecheck.Project
}

// kindName is the opposite of kindOf.
func kindName(k namecheck.Kind) string {
	if k == namecheck.Area {
		return session.RenameArea
	}
	return session.RenameProject
}

// has reports whether the item is in the tree, as anything.
func (t *Tree) has(k namecheck.Kind, name string) bool {
	p := k.Path(name)
	_, file := t.files[p]
	return file || t.dirs[p]
}

// Change is what a rename does to a tree.
type Change struct {
	places []place
	ID     string // the new tree, of the whole repository
	Refs   int    // the references rewritten
	Files  int    // the files they are in
	before *Tree
	moved  func(string) string
	texts  map[string][]byte          // the new content of rewritten files, by their old path
	uses   map[string][]namecheck.Use // what was rewritten in them
	sc     *namecheck.Scanner
}

// Changed reports whether the new tree differs from the old one.
func (c *Change) Changed() bool { return c.ID != "" }

// ErrBoth is returned by Step when an item is there under both names.
var ErrBoth = errors.New("a folder or file with the new name exists already")

// Options are what Step needs besides the tree.
type Options struct {
	Indexes    map[string]string // as namecheck.IndexPaths returns them
	ParseIndex func(io.Reader) ([]namecheck.IndexRow, error)
	// Also are entries of projects/ and areas/ that another branch has. A path
	// written out can mean one of them.
	Also map[namecheck.Kind][]string
	// Record is the new record of renames; nil leaves the one in the tree.
	Record []byte
}

// Step gives the items of renames that are in t their new names, and rewrites
// the references to all of them. It writes the new objects to the repository
// and moves no branch. Applied to its own result it changes nothing.
func Step(ctx context.Context, t *Tree, renames []session.Rename, o Options) (*Change, error) {
	names := map[namecheck.Kind]map[string]string{namecheck.Project: {}, namecheck.Area: {}}
	moves := map[string]string{}
	for _, r := range renames {
		k := kindOf(r)
		names[k][r.Old] = r.New
		if !t.has(k, r.Old) {
			continue
		}
		if t.has(k, r.New) {
			return nil, fmt.Errorf("%w: %s", ErrBoth, session.QuotePath(k.Path(r.New)))
		}
		moves[k.Path(r.Old)] = k.Path(r.New)
	}
	c := &Change{
		before: t,
		texts:  map[string][]byte{},
		uses:   map[string][]namecheck.Use{},
		moved:  mover(moves),
		sc: &namecheck.Scanner{
			Names:      names,
			Markdown:   t.notes,
			Indexes:    o.Indexes,
			ParseIndex: o.ParseIndex,
			Entries: map[namecheck.Kind][]string{
				namecheck.Project: append(t.entries("projects"), o.Also[namecheck.Project]...),
				namecheck.Area:    append(t.entries("areas"), o.Also[namecheck.Area]...),
			},
		},
	}
	if err := c.rewrite(ctx); err != nil {
		return nil, err
	}
	if err := c.write(ctx, o.Record); err != nil {
		return nil, err
	}
	return c, nil
}

// mover returns what gives a path its new place, when moves has the item it is
// or is in by its old path.
func mover(moves map[string]string) func(string) string {
	return func(p string) string {
		if item := itemPath(p); item != "" {
			if to, ok := moves[item]; ok {
				return to + p[len(item):]
			}
		}
		return p
	}
}

// itemPath is the part of p that names an item, the first two names of the
// path, or "" when it has only one.
func itemPath(p string) string {
	i := strings.IndexByte(p, '/')
	if i < 0 {
		return ""
	}
	if j := strings.IndexByte(p[i+1:], '/'); j >= 0 {
		return p[:i+1+j]
	}
	return p
}

// rewrite works out the new content of each file with a use.
func (c *Change) rewrite(ctx context.Context) error {
	t := c.before
	if t.kept == nil {
		if err := t.keep(ctx, c.sc); err != nil {
			return err
		}
	}
	for _, p := range t.paths {
		data, ok := t.kept[p]
		if !ok || !c.sc.Reads(p) {
			continue
		}
		if out, uses := c.sc.Rewrite(p, data); len(uses) > 0 {
			c.texts[p], c.uses[p] = out, uses
			c.Refs += len(uses)
			c.Files++
		}
	}
	return nil
}

// keep reads the files that uses are looked for in.
func (t *Tree) keep(ctx context.Context, sc *namecheck.Scanner) error {
	var paths []string
	for _, p := range t.paths {
		if e := t.files[p]; e.Regular() && sc.Reads(p) {
			paths = append(paths, p)
		}
	}
	t.kept = make(map[string][]byte, len(paths))
	return t.read(ctx, paths, func(p string, size int64, r io.Reader) error {
		if size > namecheck.MaxFileBytes {
			return nil
		}
		data, err := io.ReadAll(r)
		t.kept[p] = data
		return err
	})
}

// write stores the new files and the tree that has them.
func (c *Change) write(ctx context.Context, record []byte) error {
	t := c.before
	var remove []string
	var add []gitx.TreeEntry
	var contents [][]byte
	var stored []int // which of add each content is for
	for _, p := range t.paths {
		text, rewritten := c.texts[p]
		to := c.moved(p)
		if to == p && !rewritten {
			continue
		}
		e := t.files[p]
		e.Path = t.prefix + to
		if to != p {
			remove = append(remove, t.prefix+p)
		}
		if rewritten {
			contents = append(contents, text)
			stored = append(stored, len(add))
		}
		add = append(add, e)
		if _, there := t.files[to]; !there {
			c.places = append(c.places, place{from: t.prefix + p, to: t.prefix + to})
		}
	}
	if record != nil {
		old, ok, err := t.file(ctx, session.RenamesFile, session.MaxRenamesBytes)
		if err != nil {
			return err
		}
		if !ok || !bytes.Equal(old, record) {
			contents = append(contents, record)
			stored = append(stored, len(add))
			add = append(add, gitx.TreeEntry{Mode: "100644", Path: t.prefix + session.RenamesFile})
			if !ok {
				c.places = append(c.places, place{to: t.prefix + session.RenamesFile})
			}
		}
	}
	if len(add) == 0 {
		return nil
	}
	tmp, err := os.MkdirTemp("", "cg-rename-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	ids, err := gitx.WriteBlobs(ctx, t.dir, tmp, contents)
	if err != nil {
		return err
	}
	for i, id := range ids {
		add[stored[i]].ID = id
	}
	if c.ID, err = gitx.EditTree(ctx, t.dir, filepath.Join(tmp, "index"), t.Commit, remove, add); err != nil {
		return err
	}
	return c.complete(ctx, remove, add)
}

// complete checks that the new tree is the old one with the change and nothing
// else: git can leave out a path it refuses without an error.
func (c *Change) complete(ctx context.Context, removed []string, added []gitx.TreeEntry) error {
	want, err := entries(ctx, c.before.dir, c.before.Commit)
	if err != nil {
		return err
	}
	for _, p := range removed {
		delete(want, p)
	}
	for _, e := range added {
		want[e.Path] = e
	}
	has, err := entries(ctx, c.before.dir, c.ID)
	if err != nil {
		return err
	}
	for p, e := range want {
		if has[p] != e {
			return fmt.Errorf("git didn't take a file into the commit, so nothing was changed. %s\n  %s", DataNotice, session.QuotePath(p))
		}
	}
	if len(has) != len(want) {
		return errors.New("git kept files in the commit that were renamed, so nothing was changed")
	}
	return nil
}

func entries(ctx context.Context, dir, rev string) (map[string]gitx.TreeEntry, error) {
	list, err := gitx.ListTree(ctx, dir, rev)
	if err != nil {
		return nil, err
	}
	out := make(map[string]gitx.TreeEntry, len(list))
	for _, e := range list {
		out[e.Path] = e
	}
	return out, nil
}

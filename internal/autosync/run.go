package autosync

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/rename"
	"github.com/mnemcik/consigliere/internal/workspace"
	"github.com/mnemcik/consigliere/internal/worktree"
)

// The files of a workspace that an update can change besides notes and files
// under .claude/.
const (
	ClaudeMD   = "CLAUDE.md"
	Manifest   = ".cg/manifest.json"
	Config     = ".cg.json"
	Attributes = ".gitattributes"
	// Settings is only read.
	Settings = ".claude/settings.json"
)

// Options are for Run.
type Options struct {
	Top     string // the main checkout
	Prefix  string // of the workspace in it: "" or "a/b/"
	Lander  *worktree.CommitLander
	Version string // plain, with a leading v
	// Managed are the notes and the files under .claude/ that cg ships.
	Managed []string
	// Ahead reports whether the landing branch here has commits that origin's,
	// which is at tip, doesn't have.
	Ahead func(ctx context.Context, tip string) bool
	// Off reports whether the workspace in dir, which is as for Sync, doesn't want
	// this update. Nothing is said then.
	Off func(dir string) bool
	// Sync does in dir what cg sync --apply does. dir has the regular files of the
	// workspace at the landing branch's last commit, t. It returns nil when there
	// is nothing to do there, and an Error when that needs the user.
	Sync func(dir string, t *Tree) (*Synced, error)
}

// Synced is what Sync did.
type Synced struct {
	Sections []string
	Edited   int
	Unwired  int
	// Modes are git's modes of the files it wrote, where cg sets one.
	Modes map[string]string
}

// maxRuns is how often an update is made again because the landing branch moved.
const maxRuns = 5

// Run updates the workspace on its landing branch. It returns nil when there is
// nothing to do. The caller holds the workspace's lock, and has checked that the
// main checkout is where git says (rename.CheckMainCheckout).
func Run(ctx context.Context, o *Options) (*Done, error) {
	for range maxRuns {
		d, err := once(ctx, o)
		if !errors.Is(err, worktree.ErrMoved) {
			return d, err
		}
	}
	return nil, Error{Busy}
}

func once(ctx context.Context, o *Options) (*Done, error) {
	tip, err := o.Lander.Tip(ctx)
	if err != nil {
		return nil, err
	}
	t, err := ReadTree(ctx, o.Top, o.Prefix, tip)
	if err != nil {
		return nil, err
	}
	tmp, err := os.MkdirTemp("", "cg-update-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	files := append([]string{ClaudeMD, Manifest, Config, Attributes, Settings}, o.Managed...)
	before, tooBig, err := t.Read(ctx, files...)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(tmp, "workspace")
	if err := writeFiles(dir, before); err != nil {
		return nil, err
	}
	if err := writeTooBig(dir, tooBig); err != nil {
		return nil, err
	}
	// Sync leaves them, so they are neither read nor in the commit.
	files = slices.DeleteFunc(files, func(f string) bool { return slices.Contains(tooBig, f) })
	if o.Off(dir) {
		return nil, nil
	}
	if o.Ahead(ctx, tip) {
		return nil, Error{Ahead}
	}
	// What the update is compared with has to be readable.
	if t.Linked(Manifest) || t.Linked(Config) {
		return nil, Error{Linked}
	}
	index := gitx.TreeIndex{Dir: o.Top, File: filepath.Join(tmp, "index")}
	if err := index.Read(ctx, tip); err != nil {
		return nil, err
	}
	encoded, err := index.WithAttribute(ctx, t.full(files), "filter", "working-tree-encoding")
	if err != nil {
		return nil, err
	}
	if len(encoded) > 0 {
		return nil, Error{Encoded}
	}
	synced, err := o.Sync(dir, t)
	if err != nil || synced == nil {
		return nil, err
	}
	paths, contents, err := changed(dir, files, before)
	if err != nil || len(paths) == 0 {
		return nil, err
	}
	if slices.ContainsFunc(paths, t.Linked) { // Sync would have written beside a link
		return nil, Error{Linked}
	}
	full := t.full(paths)
	if slices.ContainsFunc(full, t.taken) {
		return nil, Error{Other} // cg sync --apply fails there too
	}
	if err := inTheWay(ctx, o, full); err != nil {
		return nil, err
	}
	ids, err := gitx.WriteBlobs(ctx, o.Top, tmp, contents)
	if err != nil {
		return nil, err
	}
	add := make([]gitx.TreeEntry, len(paths))
	for i, p := range paths {
		add[i] = gitx.TreeEntry{Mode: "100644", ID: ids[i], Path: full[i]}
		if e, ok := t.entries[full[i]]; ok {
			add[i].Mode = e.Mode
		}
		if m := synced.Modes[p]; m != "" {
			add[i].Mode = m
		}
	}
	tree, err := index.Edit(ctx, nil, add)
	if err != nil {
		return nil, err
	}
	commit, err := gitx.CommitTree(ctx, o.Top, tree, tip, message(o.Version))
	if err != nil {
		return nil, errors.Join(Error{Commit}, err)
	}
	res, err := o.Lander.Land(ctx, commit, tip, "", "")
	switch {
	case errors.Is(err, worktree.ErrMoved):
		return nil, err
	case worktree.MayHaveLanded(ctx, err):
		return nil, Error{Unsure}
	case err != nil:
		return nil, err
	}
	return &Done{Version: o.Version, Commit: commit, Sections: synced.Sections, Edited: synced.Edited, Unwired: synced.Unwired,
		Unverified: res.Unverified}, nil
}

func writeFiles(dir string, files map[string][]byte) error {
	if err := os.Mkdir(dir, 0o700); err != nil {
		return err
	}
	for p, data := range files {
		at := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(at, data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// writeTooBig puts a file that cg refuses to read at each of the paths, so that it
// counts as one in the workspace does: as the user's.
func writeTooBig(dir string, paths []string) error {
	for _, p := range paths {
		at := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(at, nil, 0o600); err != nil {
			return err
		}
		if err := os.Truncate(at, workspace.MaxManagedBytes+1); err != nil {
			return err
		}
	}
	return nil
}

// changed returns those of the files that aren't in dir as they were before.
func changed(dir string, files []string, before map[string][]byte) (paths []string, contents [][]byte, err error) {
	for _, p := range files {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
		if errors.Is(err, fs.ErrNotExist) {
			continue // Sync deletes nothing
		}
		if err != nil {
			return nil, nil, err
		}
		if was, ok := before[p]; !ok || !bytes.Equal(was, data) {
			paths, contents = append(paths, p), append(contents, data)
		}
	}
	return paths, contents, nil
}

// inTheWay fails when a checkout that git brings up to date with the landing
// branch has a change of the user's in one of the files at paths, or a file that
// git doesn't track there. git would refuse to update that checkout, or replace
// the file without a word.
func inTheWay(ctx context.Context, o *Options, paths []string) error {
	dirs, err := rename.ReachedCheckouts(ctx, o.Top, o.Lander.LandingBranch)
	if err != nil {
		return err
	}
	status := []string{"--no-optional-locks", "status", "--porcelain", "-z", "--untracked-files=no", "--"}
	for _, p := range paths {
		status = append(status, gitx.LiteralPathspec(p, false))
	}
	for _, dir := range dirs {
		out, err := gitx.RunRaw(ctx, dir, status...)
		if err != nil {
			return err
		}
		if len(out) > 0 {
			return Error{Changes}
		}
		hidden, err := gitx.HiddenEdits(ctx, dir)
		if err != nil {
			return err
		}
		if slices.ContainsFunc(hidden, func(h string) bool {
			return slices.ContainsFunc(paths, func(p string) bool { return strings.EqualFold(p, h) })
		}) {
			return Error{Changes}
		}
		others, err := rename.Untracked(ctx, dir, paths)
		if err != nil {
			return err
		}
		if len(others) > 0 {
			return Error{Untracked}
		}
	}
	return nil
}

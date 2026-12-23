package worktree

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/ignored"
)

// listIgnored is gitx.WorktreeIgnored; a test makes it fail.
var listIgnored = gitx.WorktreeIgnored

// IgnoredReport is what `cg worktree ignored` tells about one worktree.
type IgnoredReport struct {
	Worktree string
	Paths    []ignored.Path
	// Locked and Submodule ("" for none) are the other reasons for which a removal
	// with CheckIgnored refuses.
	Locked    bool
	Submodule string
}

// Ignored lists and sorts the ignored files of the worktree for slug. It changes
// nothing and needs no network.
func Ignored(ctx context.Context, slug string, opt Options) (IgnoredReport, error) {
	r, err := ignoredReport(ctx, slug, &opt)
	if err != nil {
		return r, neutralError{err}
	}
	return r, nil
}

func ignoredReport(ctx context.Context, slug string, opt *Options) (IgnoredReport, error) {
	if !ValidSlug(slug) {
		return IgnoredReport{}, cgerr.New(cgerr.ExitUsage, "invalid slug %q — must match [a-z0-9][a-z0-9._-]*", slug)
	}
	r := IgnoredReport{Worktree: opt.worktreePath(slug)}
	main, own, err := opt.checkouts(ctx, r.Worktree)
	if err != nil {
		return r, err
	}
	if own == nil {
		return r, cgerr.New(cgerr.ExitUsage, "no worktree at %s", r.Worktree)
	}
	r.Locked = own.Locked
	r.Paths, r.Submodule, err = sortIgnored(ctx, r.Worktree, main)
	return r, err
}

// checkouts returns the folder of the main checkout ("" when the repository is bare
// or git doesn't name the folder) and git's entry for the worktree at path, nil
// when there is none.
func (o *Options) checkouts(ctx context.Context, path string) (main string, own *gitx.Worktree, err error) {
	list, err := gitx.WorktreeList(ctx, o.Root)
	if err != nil {
		return "", nil, err
	}
	for i := range list {
		w := &list[i]
		if i == 0 && !w.Bare && !w.Misread && !w.Prunable {
			main = w.Path
		}
		if i > 0 && !w.Misread && containsPath([]string{w.Path}, path) {
			own = w
		}
	}
	return main, own, nil
}

func sortIgnored(ctx context.Context, path, main string) (paths []ignored.Path, submodule string, err error) {
	files, err := listIgnored(ctx, path)
	if err != nil {
		return nil, "", err
	}
	paths, err = ignored.Classify(path, main, files.Paths)
	return paths, files.Submodule, err
}

// ignoredLines is paths as `cg worktree ignored` prints them.
func ignoredLines(paths []ignored.Path) textLines {
	lines := make([]string, len(paths))
	for i := range paths {
		lines[i] = paths[i].Line()
	}
	return textLines(strings.Join(lines, "\n"))
}

// goneFile is an ignored path that goes with the worktree.
type goneFile struct {
	name string
	note string // why it may go, or "" when nobody asked
}

func logGone(gone []goneFile, logf func(string, ...any)) {
	if len(gone) == 0 {
		return
	}
	logf("deleted ignored files:\n")
	for _, g := range gone {
		if g.note == "" {
			logf("  %s\n", g.name)
		} else {
			logf("  %s: %s\n", g.name, g.note)
		}
	}
}

// logPartlyGone says what a removal that git didn't finish has deleted, as far as
// the disk shows it. git usually unregisters a worktree that it can't delete
// completely, but not when it was stopped or can't delete its own records.
func logPartlyGone(ctx context.Context, root, path string, gone []goneFile, logf func(string, ...any)) {
	missing := func(p string) bool {
		_, err := os.Lstat(p)
		return errors.Is(err, fs.ErrNotExist)
	}
	var deleted []goneFile
	var folders []string
	for _, g := range gone {
		switch {
		case missing(filepath.Join(path, filepath.FromSlash(g.name))):
			deleted = append(deleted, g)
		case strings.HasSuffix(g.name, "/"):
			folders = append(folders, g.name)
		}
	}
	now, err := gitx.WorktreePaths(ctx, root)
	unregistered := err == nil && !containsPath(now, path)
	switch {
	case missing(path):
		logf("git deleted %s and failed after that\n", path)
	case unregistered || len(deleted) > 0:
		logf("git failed partway: files of the worktree may be deleted, and what is left stays in %s\n", path)
	default:
		return
	}
	logGone(deleted, logf)
	if len(folders) > 0 {
		logf("these ignored folders may be incomplete:\n")
	}
	for _, f := range folders {
		logf("  %s\n", f)
	}
}

// checkIgnored refuses the removal of the worktree at path (ExitDirty) unless every
// ignored file in it is decided. It returns the ones that then go.
func (o *RemoveOptions) checkIgnored(ctx context.Context, path string, logf func(string, ...any)) ([]goneFile, error) {
	main, own, err := o.checkouts(ctx, path)
	if err != nil {
		return nil, cgerr.Wrap(cgerr.ExitDirty, err)
	}
	if own == nil {
		return nil, cgerr.New(cgerr.ExitDirty, "can't tell whether worktree %s is locked", path)
	}
	if own.Locked {
		return nil, cgerr.New(cgerr.ExitDirty, "worktree %s is locked; git worktree unlock releases it", path)
	}
	var paths []ignored.Path
	if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) { // a folder that is gone holds nothing
		var submodule string
		if paths, submodule, err = sortIgnored(ctx, path, main); err != nil {
			logf("can't list the ignored files of worktree %s, so nothing shows what would be lost\n", path)
			return nil, cgerr.Wrap(cgerr.ExitDirty, err)
		}
		if submodule != "" {
			return nil, cgerr.New(cgerr.ExitDirty, "worktree %s has a submodule, whose ignored files git doesn't list: %s", path, submodule)
		}
	}

	named := make([]bool, len(paths))
	for _, arg := range o.Discard {
		found := false
		for i := range paths {
			if paths[i].NamedBy(arg) {
				named[i], found = true, true
			}
		}
		if !found {
			return nil, cgerr.New(cgerr.ExitDirty, "--discard %s is not one of the worktree's ignored paths, as cg worktree ignored lists them", arg)
		}
	}
	var open []ignored.Path
	gone := make([]goneFile, 0, len(paths))
	for i := range paths {
		p := &paths[i]
		switch {
		case p.Class != ignored.Undecided:
			gone = append(gone, goneFile{p.Name, p.Detail})
		case named[i]:
			gone = append(gone, goneFile{p.Name, "named with --discard"})
		default:
			open = append(open, *p)
		}
	}
	if len(open) > 0 {
		logf("%s\n", ignoredLines(open))
		logf("keep a copy of what matters, then name each path with --discard <path>\n")
		return nil, cgerr.New(cgerr.ExitDirty, "undecided ignored files in worktree %s", path)
	}
	return gone, nil
}

// plainIgnored lists the ignored files a removal without CheckIgnored deletes. It
// only informs, so a failure is a warning.
func plainIgnored(ctx context.Context, path string, logf func(string, ...any)) []goneFile {
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	files, err := listIgnored(ctx, path)
	if err != nil {
		logf("warning: can't list the ignored files that go with worktree %s: %v\n", path, err)
		return nil
	}
	if files.Submodule != "" {
		logf("note: ignored files in submodules aren't listed (%s)\n", files.Submodule)
	}
	gone := make([]goneFile, len(files.Paths))
	for i, p := range files.Paths {
		gone[i].name = p
	}
	return gone
}

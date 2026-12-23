package rename

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/keptfiles"
	"github.com/mnemcik/consigliere/internal/namecheck"
	"github.com/mnemcik/consigliere/internal/session"
)

// Stays is a file or folder that Tidy left under the old name.
type Stays struct {
	Path string // from the workspace, with "/"
	Why  string
}

// Tidy finishes renames in a checkout at root that has them: git leaves the
// files it doesn't track in a renamed folder, and can leave the old spelling
// when only upper and lower case differ. It moves those files to the same place
// in the new folder and corrects the spelling. It replaces nothing and follows
// no link. It returns how many files it moved, what it couldn't, and the moved
// files that git ignored before and doesn't any more.
func Tidy(ctx context.Context, root string, renames []session.Rename) (moved int, stays []Stays, unignored []string) {
	ws, err := os.OpenRoot(root)
	if err != nil {
		return 0, []Stays{{Path: ".", Why: cause(err)}}, nil
	}
	defer func() { _ = ws.Close() }()
	for _, r := range renames {
		k := kindOf(r)
		from, to := k.Path(r.Old), k.Path(r.New)
		ignored := untracked(ctx, root, from, "--ignored")
		n, s := tidyOne(ctx, ws, root, k, from, to)
		moved += n
		stays = append(stays, s...)
		if n == 0 || len(ignored) == 0 {
			continue
		}
		was := map[string]bool{}
		for _, p := range ignored {
			was[strings.TrimPrefix(p, from)] = true
		}
		for _, p := range untracked(ctx, root, to) {
			if was[strings.TrimPrefix(p, to)] {
				unignored = append(unignored, p)
			}
		}
	}
	return moved, stays, unignored
}

func tidyOne(ctx context.Context, ws *os.Root, root string, k namecheck.Kind, from, to string) (int, []Stays) {
	if strings.ContainsRune(path.Base(from), filepath.Separator) {
		return 0, nil // on Windows no entry has this name, and it would be read as a path
	}
	failed := func(err error) []Stays { return []Stays{{Path: from, Why: cause(err)}} }
	// Everything goes through this handle and those of the two folders, so
	// what was checked is what is used, also when an entry is replaced.
	folder, _, err := openFolder(ws, path.Dir(from))
	if err != nil {
		return 0, nil // none, or a link: what is in it isn't the workspace's
	}
	defer func() { _ = folder.Close() }()
	old, renamed := path.Base(from), path.Base(to)
	a, err := folder.Lstat(old)
	if err != nil {
		return 0, nil
	}
	b, err := folder.Lstat(renamed)
	if err != nil {
		return 0, nil // not checked out here
	}
	if os.SameFile(a, b) {
		if !strings.EqualFold(old, renamed) { // a hard link, or a name stored in another form
			return 0, nil
		}
		names, err := listDir(folder)
		if err != nil {
			return 0, failed(err)
		}
		if slices.Contains(names, old) && !slices.Contains(names, renamed) {
			if err := folder.Rename(old, renamed); err != nil {
				return 0, failed(err)
			}
		}
		return 0, nil
	}
	if k != namecheck.Project || !a.IsDir() || !b.IsDir() {
		return 0, nil
	}
	src, a, err := openFolder(folder, old)
	if err != nil {
		return 0, failed(err)
	}
	dst, _, err := openFolder(folder, renamed)
	if err != nil {
		_ = src.Close()
		return 0, failed(err)
	}
	tracked, err := gitx.RunCleanRaw(ctx, root, "ls-files", "-z", "--", ":(top,literal)"+topPrefix(ctx, root)+from+"/")
	var moved int
	var stays []Stays
	switch {
	case err != nil: // git's error has the command, and that has the old name
		stays = []Stays{{Path: from, Why: "git can't tell whether it tracks files in it"}}
	case len(tracked) > 0:
		stays = []Stays{{Path: from, Why: "it has files that git tracks, so it is in use again"}}
	default:
		moved, stays = moveFiles(src, dst, from)
	}
	_ = src.Close() // Windows removes no folder that is open
	_ = dst.Close()
	if now, err := folder.Lstat(old); err == nil && os.SameFile(a, now) && len(tracked) == 0 {
		_ = keptfiles.RemoveDir(folder, old) // fails when something is left in it
	}
	return moved, stays
}

var errNotFolder = errors.New("it isn't a folder, or it was replaced meanwhile")

// openFolder opens the folder called name in parent. It fails when that is a
// link, also one put there between the check and the opening.
func openFolder(parent *os.Root, name string) (*os.Root, fs.FileInfo, error) {
	info, err := parent.Lstat(name)
	if err != nil {
		return nil, nil, err
	}
	if !info.IsDir() {
		return nil, nil, errNotFolder
	}
	r, err := parent.OpenRoot(name)
	if err != nil {
		return nil, nil, err
	}
	if opened, err := r.Stat("."); err != nil || !os.SameFile(info, opened) {
		_ = r.Close()
		return nil, nil, errNotFolder
	}
	return r, info, nil
}

// untracked lists the files under the folder at p that git doesn't track: the
// ones it doesn't ignore, or with "--ignored" only the others.
func untracked(ctx context.Context, root, p string, more ...string) []string {
	args := append([]string{"ls-files", "-z", "--others", "--exclude-standard"}, more...)
	out, err := gitx.RunCleanRaw(ctx, root, append(args, "--", ":(top,literal)"+topPrefix(ctx, root)+p+"/")...)
	if err != nil || len(out) == 0 {
		return nil
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
}

// topPrefix is the path of dir from the top of its checkout, "" or ending in "/".
func topPrefix(ctx context.Context, dir string) string {
	out, err := gitx.RunCleanRaw(ctx, dir, "rev-parse", "--show-prefix")
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(string(out), "\n")
}

func listDir(dir *os.Root) ([]string, error) {
	f, err := dir.Open(".")
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return f.Readdirnames(-1)
}

// moveFiles moves what is in the folder src to the folder dst, and removes the
// folders in src that are empty then. from is src's path, for messages.
func moveFiles(src, dst *os.Root, from string) (moved int, stays []Stays) {
	stay := func(p, why string) { stays = append(stays, Stays{Path: path.Join(from, p), Why: why}) }
	var folders []string
	err := fs.WalkDir(src.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			stay(p, cause(err))
			if d != nil && d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if _, err := src.Lstat(path.Join(p, ".git")); err == nil {
				stay(p, "it is a git checkout of its own")
				return fs.SkipDir
			}
			folders = append(folders, p)
			return nil
		}
		if why := occupied(dst, p); why != "" {
			stay(p, why)
			return nil
		}
		if err := keptfiles.Move(src, dst, p); err != nil {
			stay(p, cause(err))
			return nil
		}
		moved++
		return nil
	})
	if err != nil {
		stay(".", cause(err))
	}
	// The deepest first. One that still has something in it stays.
	for _, p := range slices.Backward(folders) {
		if p != "." {
			_ = keptfiles.RemoveDir(src, p)
		}
	}
	return moved, stays
}

// occupied says why p can't go into dst, "" when it can.
func occupied(dst *os.Root, p string) string {
	for i := range len(p) {
		if p[i] != '/' {
			continue
		}
		info, err := dst.Lstat(p[:i])
		if errors.Is(err, fs.ErrNotExist) {
			return ""
		}
		if err != nil {
			return cause(err)
		}
		if !info.IsDir() {
			return "the new folder has a file or link in place of a folder on its path"
		}
	}
	switch _, err := dst.Lstat(p); {
	case err == nil:
		return "the new folder has a file of this name"
	case !errors.Is(err, fs.ErrNotExist):
		return cause(err)
	}
	return ""
}

// cause gives err's cause without the paths in it: only an error of the system
// or of this package is known to have none.
func cause(err error) string {
	if bare(err) == nil {
		return "it can't be moved: the new folder has it by now, or it isn't a file, folder or link"
	}
	return "it can't be moved: " + bare(err).Error()
}

// bare is what the system said, or errNotFolder, without the paths around it. It
// is nil when err is neither.
func bare(err error) error {
	var pe *fs.PathError
	var le *os.LinkError
	switch {
	case errors.As(err, &pe):
		return pe.Err
	case errors.As(err, &le):
		return le.Err
	case errors.Is(err, errNotFolder):
		return errNotFolder
	}
	return nil
}

// mainCheckout is the workspace in the repository's main worktree, or "" when
// there is none that has commit. behind is set when it only lacks the commit.
func mainCheckout(ctx context.Context, root, commit string) (dir string, behind bool) {
	list, err := gitx.WorktreeList(ctx, root)
	if err != nil || len(list) == 0 || list[0].Bare || list[0].Misread {
		return "", false
	}
	top, err := mainWorktree(ctx, root, list[0].Path)
	if err != nil {
		return "", true
	}
	if !gitx.IsAncestor(ctx, top, commit, "HEAD") {
		return "", true
	}
	return filepath.Join(top, filepath.FromSlash(topPrefix(ctx, root))), false
}

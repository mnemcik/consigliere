package rename

import (
	"context"
	"errors"
	"fmt"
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
// no link. It returns how many files it moved and what it couldn't.
func Tidy(ctx context.Context, root string, renames []session.Rename) (moved int, stays []Stays) {
	ws, err := os.OpenRoot(root)
	if err != nil {
		return 0, []Stays{{Path: ".", Why: cause(err)}}
	}
	defer func() { _ = ws.Close() }()
	for _, r := range renames {
		k := kindOf(r)
		n, s := tidyOne(ctx, ws, root, k, k.Path(r.Old), k.Path(r.New))
		moved += n
		stays = append(stays, s...)
	}
	return moved, stays
}

func tidyOne(ctx context.Context, ws *os.Root, root string, k namecheck.Kind, from, to string) (int, []Stays) {
	folder := path.Dir(from)
	if info, err := ws.Lstat(folder); err != nil || !info.IsDir() {
		return 0, nil // a link: what is in it isn't the workspace's
	}
	a, err := ws.Lstat(from)
	if err != nil {
		return 0, nil
	}
	b, err := ws.Lstat(to)
	if err != nil {
		return 0, nil // not checked out here
	}
	failed := func(p string, err error) []Stays { return []Stays{{Path: p, Why: cause(err)}} }
	if os.SameFile(a, b) {
		if !strings.EqualFold(from, to) { // a hard link, or a name stored in another form
			return 0, nil
		}
		names, err := listDir(ws, folder)
		if err != nil {
			return 0, failed(from, err)
		}
		if slices.Contains(names, path.Base(from)) && !slices.Contains(names, path.Base(to)) {
			if err := ws.Rename(from, to); err != nil {
				return 0, failed(from, err)
			}
		}
		return 0, nil
	}
	if k != namecheck.Project || !a.IsDir() || !b.IsDir() {
		return 0, nil
	}
	tracked, err := gitx.RunCleanRaw(ctx, root, "ls-files", "-z", "--", ":(top,literal)"+topPrefix(ctx, root)+from+"/")
	if err != nil {
		return 0, failed(from, err)
	}
	if len(tracked) > 0 {
		return 0, []Stays{{Path: from, Why: "it has files that git tracks, so it is in use again"}}
	}
	return moveFiles(ws, from, to)
}

// topPrefix is the path of dir from the top of its checkout, "" or ending in "/".
func topPrefix(ctx context.Context, dir string) string {
	out, err := gitx.RunCleanRaw(ctx, dir, "rev-parse", "--show-prefix")
	if err != nil {
		return ""
	}
	return strings.TrimSuffix(string(out), "\n")
}

func listDir(ws *os.Root, dir string) ([]string, error) {
	f, err := ws.Open(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return f.Readdirnames(-1)
}

// moveFiles moves what is in the folder from to the folder to, and removes the
// folders that are empty then.
func moveFiles(ws *os.Root, from, to string) (moved int, stays []Stays) {
	src, err := ws.OpenRoot(from)
	if err != nil {
		return 0, []Stays{{Path: from, Why: cause(err)}}
	}
	dst, err := ws.OpenRoot(to)
	if err != nil {
		_ = src.Close()
		return 0, []Stays{{Path: from, Why: cause(err)}}
	}
	stay := func(p, why string) { stays = append(stays, Stays{Path: path.Join(from, p), Why: why}) }
	var folders []string
	err = fs.WalkDir(src.FS(), ".", func(p string, d fs.DirEntry, err error) error {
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
			_ = src.Remove(p)
		}
	}
	_ = src.Close()
	_ = dst.Close()
	_ = ws.Remove(from)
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

// cause gives err's cause without the paths in it.
func cause(err error) string {
	var pe *fs.PathError
	var le *os.LinkError
	switch {
	case errors.As(err, &pe):
		err = pe.Err
	case errors.As(err, &le):
		err = le.Err
	}
	return fmt.Sprintf("it can't be moved: %v", err)
}

// mainCheckout is the workspace in the repository's main worktree, or "" when
// there is none that has commit.
func mainCheckout(ctx context.Context, root, commit string) string {
	list, err := gitx.WorktreeList(ctx, root)
	if err != nil || len(list) == 0 || list[0].Bare || list[0].Misread || !gitx.IsAncestor(ctx, list[0].Path, commit, "HEAD") {
		return ""
	}
	return filepath.Join(list[0].Path, filepath.FromSlash(topPrefix(ctx, root)))
}

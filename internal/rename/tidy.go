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

// noTime is why something stays when ctx ended before all of it was looked at.
const noTime = "the time ran out before cg was done with it"

// CountStays returns how many of stays are known, and whether there can be more
// because the time ran out.
func CountStays(stays []Stays) (n int, unfinished bool) {
	for _, s := range stays {
		if s.Why == noTime {
			unfinished = true
		} else {
			n++
		}
	}
	return n, unfinished
}

// Tidy finishes renames in a checkout at root that has them: git leaves the
// files it doesn't track in a renamed folder, and can leave the old spelling
// when only upper and lower case differ. It moves those files to the same place
// in the new folder and corrects the spelling. It replaces nothing and follows
// no link. It returns how many files it moved, what it couldn't, and the moved
// files that git ignored before and doesn't any more. When ctx ends, it stops
// before the next file.
func Tidy(ctx context.Context, root string, renames []session.Rename) (moved int, stays []Stays, unignored []string) {
	t := tidy(ctx, root, renames, false)
	return len(t.Moved), t.Stays, t.Unignored
}

// Tidied is what TidyBranch did.
type Tidied struct {
	Moved     []Moved
	Stays     []Stays
	Unignored []string
}

// Moved is a file that was moved to the new folder. Both paths are from the
// workspace, with "/".
type Moved struct{ From, To string }

// TidyBranch does what Tidy does for the branch checked out at root, for each
// rename in its record whose new name is an item there and whose old one isn't.
// An old folder with a README.md is a new project and stays.
func TidyBranch(ctx context.Context, root string) (Tidied, error) {
	head, err := gitx.RevParse(ctx, root, "HEAD")
	if err != nil {
		return Tidied{}, err
	}
	t, err := ReadTree(ctx, root, head)
	if err != nil {
		return Tidied{}, err
	}
	record, _ := t.Record(ctx) // one that can't be read has no entries
	var renames []session.Rename
	for _, r := range record.Entries {
		if k := kindOf(r); t.has(k, r.New) && !t.has(k, r.Old) {
			renames = append(renames, r)
		}
	}
	if len(renames) == 0 {
		return Tidied{}, nil
	}
	return tidy(ctx, root, renames, true), nil
}

func tidy(ctx context.Context, root string, renames []session.Rename, keepProjects bool) (t Tidied) {
	ws, err := os.OpenRoot(root)
	if err != nil {
		return Tidied{Stays: []Stays{{Path: ".", Why: cause(err)}}}
	}
	defer func() { _ = ws.Close() }()
	prefix, err := topPrefix(ctx, root)
	if err != nil && ctx.Err() == nil {
		return Tidied{Stays: []Stays{noPrefix}}
	}
	for _, r := range renames {
		k := kindOf(r)
		from, to := k.Path(r.Old), k.Path(r.New)
		a, aerr := ws.Lstat(from)
		b, berr := ws.Lstat(to)
		if aerr != nil || berr != nil {
			continue
		}
		var ignored []string
		if k == namecheck.Project && !os.SameFile(a, b) { // else at most the spelling changes
			ignored, err = untracked(ctx, root, prefix+from+"/", "--ignored")
			if ctx.Err() != nil {
				t.Stays = append(t.Stays, Stays{Path: from, Why: noTime})
				continue
			}
			if err != nil {
				t.Stays = append(t.Stays, Stays{Path: from, Why: "git can't tell which files in it are ignored"})
				continue
			}
		}
		files, s := tidyOne(ctx, ws, root, prefix, k, from, to, keepProjects)
		for _, p := range files {
			t.Moved = append(t.Moved, Moved{From: from + "/" + p, To: to + "/" + p})
		}
		t.Stays = append(t.Stays, s...)
		if len(files) == 0 || len(ignored) == 0 {
			continue
		}
		was := map[string]bool{}
		for _, p := range ignored {
			was[strings.TrimPrefix(p, from)] = true
		}
		shown, err := untracked(ctx, root, prefix+to+"/")
		if err != nil && ctx.Err() != nil {
			t.Stays = append(t.Stays, Stays{Path: from, Why: noTime})
			continue
		}
		if err != nil { // not known, so each that was ignored is named
			for _, p := range files {
				shown = append(shown, to+"/"+p)
			}
		}
		for _, p := range shown {
			if was[strings.TrimPrefix(p, to)] {
				t.Unignored = append(t.Unignored, p)
			}
		}
	}
	return t
}

func tidyOne(ctx context.Context, ws *os.Root, root, prefix string, k namecheck.Kind, from, to string, keepProjects bool) (moved []string, stays []Stays) {
	if strings.ContainsRune(path.Base(from), filepath.Separator) {
		return nil, nil // on Windows no entry has this name, and it would be read as a path
	}
	failed := func(err error) []Stays { return []Stays{{Path: from, Why: cause(err)}} }
	// Everything goes through this handle and those opened from it, so what was
	// checked is what is used, also when an entry is replaced.
	folder, _, err := keptfiles.OpenFolder(ws, path.Dir(from))
	if err != nil {
		return nil, nil // none, or a link: what is in it isn't the workspace's
	}
	defer func() { _ = folder.Close() }()
	old, renamed := path.Base(from), path.Base(to)
	a, err := folder.Lstat(old)
	if err != nil {
		return nil, nil
	}
	b, err := folder.Lstat(renamed)
	if err != nil {
		return nil, nil // not checked out here
	}
	if os.SameFile(a, b) {
		if err := respell(folder, old, renamed); err != nil {
			return nil, failed(err)
		}
		return nil, nil
	}
	if k != namecheck.Project || !a.IsDir() || !b.IsDir() {
		return nil, nil
	}
	src, a, err := keptfiles.OpenFolder(folder, old)
	if err != nil {
		return nil, failed(err)
	}
	dst, _, err := keptfiles.OpenFolder(folder, renamed)
	if err != nil {
		_ = src.Close()
		return nil, failed(err)
	}
	tracked, err := gitx.RunRaw(ctx, root, "ls-files", "-z", "--", ":(top,literal)"+prefix+from+"/")
	_, readme := src.Lstat("README.md")
	switch {
	case err != nil && ctx.Err() != nil:
		stays = []Stays{{Path: from, Why: noTime}}
	case err != nil: // git's error has the command, and that has the old name
		stays = []Stays{{Path: from, Why: "git can't tell whether it tracks files in it"}}
	case len(tracked) > 0:
		stays = []Stays{{Path: from, Why: "it has files that git tracks, so it is in use again"}}
	case keepProjects && readme == nil:
		stays = []Stays{{Path: from, Why: "it has a README.md that git doesn't track, so it is a new project; give it a name of its own"}}
	default:
		moved, stays = moveFiles(ctx, src, dst, from)
	}
	_ = src.Close() // Windows removes no folder that is open
	_ = dst.Close()
	if now, err := folder.Lstat(old); err == nil && os.SameFile(a, now) && len(tracked) == 0 && len(stays) == 0 {
		_ = keptfiles.RemoveDir(folder, old) // fails when something is left in it
	}
	return moved, stays
}

// respell gives the entry old of folder the name renamed when only upper and
// lower case differ and both lead to it.
func respell(folder *os.Root, old, renamed string) error {
	a, aerr := folder.Lstat(old)
	b, berr := folder.Lstat(renamed)
	if aerr != nil || berr != nil || !os.SameFile(a, b) || !strings.EqualFold(old, renamed) { // a hard link, or a name stored in another form
		return nil
	}
	names, err := listDir(folder)
	if err != nil || !slices.Contains(names, old) || slices.Contains(names, renamed) {
		return err
	}
	return folder.Rename(old, renamed)
}

// untracked lists the files at p that git doesn't track: the ones it doesn't
// ignore, or with "--ignored" only the others. p is from the top of the checkout,
// a file or, with "/" at its end, a folder.
func untracked(ctx context.Context, root, p string, more ...string) ([]string, error) {
	args := append([]string{"ls-files", "-z", "--others", "--exclude-standard"}, more...)
	out, err := gitx.RunRaw(ctx, root, append(args, "--", ":(top,literal)"+p)...)
	if err != nil || len(out) == 0 {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00"), nil
}

// topPrefix is the path of dir from the top of its checkout, "" or ending in "/".
func topPrefix(ctx context.Context, dir string) (string, error) {
	out, err := gitx.RunRaw(ctx, dir, "rev-parse", "--show-prefix")
	return strings.TrimSuffix(string(out), "\n"), err
}

// noPrefix is reported when topPrefix fails: nothing is moved then.
var noPrefix = Stays{Path: path.Dir(namecheck.Project.Path("x")), Why: "git can't tell where the workspace is in its repository, so files it doesn't track weren't moved"}

func listDir(dir *os.Root) ([]string, error) {
	f, err := dir.Open(".")
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return f.Readdirnames(-1)
}

// moveFiles moves what is in the folder src to the folder dst, and removes the
// folders in src that are empty then. from is the path of src. It stops when ctx
// ends: a caller that is ended itself says nothing of what it did.
func moveFiles(ctx context.Context, src, dst *os.Root, from string) (moved []string, stays []Stays) {
	stay := func(p, why string) { stays = append(stays, Stays{Path: path.Join(from, p), Why: why}) }
	var folders []string
	err := fs.WalkDir(src.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			stay(".", noTime)
			return fs.SkipAll
		}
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
		moved = append(moved, p)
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

// bare is what the system or keptfiles said, without the paths around it. It
// is nil when err has neither.
func bare(err error) error {
	var pe *fs.PathError
	var le *os.LinkError
	switch {
	case errors.As(err, &pe):
		return pe.Err
	case errors.As(err, &le):
		return le.Err
	}
	return nil
}

// mainCheckout is the workspace in the repository's main worktree, or "" when
// there is none that has commit. behind is set when it only lacks the commit.
func mainCheckout(ctx context.Context, root, commit string) (dir string, behind bool, err error) {
	list, err := gitx.WorktreeList(ctx, root)
	if err != nil {
		return "", false, err
	}
	if len(list) == 0 || list[0].Bare {
		return "", false, nil
	}
	if list[0].Misread {
		return "", false, errors.New("git's path of the main checkout can't be read")
	}
	for _, question := range [][]string{
		{"rev-parse", "--verify", "--quiet", "HEAD"}, // no commit yet
		{"merge-base", "--is-ancestor", commit, "HEAD"},
	} {
		if yes, err := gitx.AskHistory(ctx, list[0].Path, question...); err != nil || !yes {
			return "", err == nil, err
		}
	}
	prefix, err := topPrefix(ctx, root)
	if err != nil {
		return "", false, err
	}
	return filepath.Join(list[0].Path, filepath.FromSlash(prefix)), false, nil
}

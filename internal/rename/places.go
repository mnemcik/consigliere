package rename

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
)

// place is a path the change gives a file for the first time, and the file's
// path before, "" when it is new. Both are from the top of the repository.
type place struct{ from, to string }

// maxInTheWay is how many files in the way an error lists.
const maxInTheWay = 20

// inTheWay fails when the main checkout, or one of the landing branch, has a
// file that git doesn't track where the change puts one. It is checked before
// landing because git replaces an ignored file without a word whenever such a
// checkout is brought up to date, also much later and by another command.
func (c *Change) inTheWay(ctx context.Context, root, landingBranch string) error {
	list, err := gitx.WorktreeList(ctx, root)
	if err != nil {
		return err
	}
	for i := range list {
		w := &list[i]
		if w.Bare || w.Prunable || i > 0 && w.Branch != landingBranch {
			continue
		}
		if i == 0 && !w.Misread {
			if w.Path, err = mainWorktree(ctx, root, w.Path); err != nil {
				return err
			}
		}
		if w.Misread {
			return errors.New("the path of the main checkout, or of one of the landing branch, has a line break or ends in a space, " +
				"so cg can't look for files in the way there, and nothing was changed")
		}
		var found []string
		for _, p := range c.places {
			e, err := occupant(w.Path, p)
			if err != nil {
				return fmt.Errorf("cg can't look for files in the way in %s (%w), so nothing was changed", session.QuotePath(w.Path), bare(err))
			}
			if e != "" {
				found = append(found, e)
			}
		}
		if len(found) == 0 {
			continue
		}
		out, err := gitx.RunCleanRaw(ctx, w.Path, "ls-files", "-z")
		if err != nil {
			return fmt.Errorf("git can't list the files it tracks in %s, so nothing was changed", session.QuotePath(w.Path))
		}
		tracked := map[string]bool{}
		for _, p := range strings.Split(string(out), "\x00") {
			tracked[p] = true
		}
		var b strings.Builder
		n := 0
		seen := map[string]bool{}
		for _, p := range found {
			if tracked[p] || seen[p] {
				continue
			}
			seen[p] = true
			n++
			if n <= maxInTheWay {
				b.WriteString("\n  " + session.QuotePath(p))
			}
		}
		if n == 0 {
			continue
		}
		if n > maxInTheWay {
			fmt.Fprintf(&b, "\n  and %d more", n-maxInTheWay)
		}
		return cgerr.New(cgerr.ExitLandingBlocked, "files that git doesn't track are where the rename puts its own, so nothing was changed. "+
			"Move them away, or choose another name with --name, and run the command again. "+DataNotice+"\n  in %s:%s", session.QuotePath(w.Path), b.String())
	}
	return nil
}

// occupant returns what is on disk at p.to in the checkout at dir, or in place
// of a folder on its way, and "" when nothing is or it is p's own file under
// another spelling. No link is followed.
func occupant(dir string, p place) (string, error) {
	at, info, err := lookUp(dir, p.to)
	if err != nil || info == nil {
		return "", err
	}
	if at == p.to && info.IsDir() {
		// git puts a file in place of an empty folder.
		if in, err := os.ReadDir(filepath.Join(dir, filepath.FromSlash(at))); err != nil || len(in) == 0 {
			return "", err
		}
	}
	if p.from != "" && at == p.to {
		if own, old, err := lookUp(dir, p.from); err == nil && old != nil && own == p.from && os.SameFile(old, info) {
			return "", nil
		}
	}
	return at, nil
}

// lookUp finds the entry at rel, or the one on its way that isn't a folder.
// info is nil when there is neither.
func lookUp(dir, rel string) (at string, info os.FileInfo, err error) {
	for i := range len(rel) + 1 {
		if i < len(rel) && rel[i] != '/' {
			continue
		}
		info, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel[:i])))
		if errors.Is(err, fs.ErrNotExist) || err != nil && runtime.GOOS == "windows" && !errors.Is(err, fs.ErrPermission) {
			return "", nil, nil // on Windows, also a name that no file can have
		}
		if err != nil {
			return "", nil, err
		}
		if i == len(rel) || !info.IsDir() {
			return rel[:i], info, nil
		}
	}
	return "", nil, nil
}

// mainWorktree is the top of the main checkout. listed is what git's list of
// worktrees calls it: that is the git folder when git keeps it elsewhere, as for
// a submodule, and then only the main checkout itself knows where it is.
func mainWorktree(ctx context.Context, root, listed string) (string, error) {
	if gitx.ShowToplevel(ctx, listed) != "" {
		return listed, nil
	}
	if _, err := os.Lstat(listed); errors.Is(err, fs.ErrNotExist) {
		return listed, nil // gone, with everything that could be in the way
	}
	own, err := gitx.Run(ctx, root, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	a, errA := os.Stat(gitx.OSPath(own))
	b, errB := os.Stat(listed)
	if errA == nil && errB == nil && os.SameFile(a, b) {
		if top := gitx.ShowToplevel(ctx, root); top != "" {
			return top, nil
		}
	}
	return "", errors.New("git doesn't say where this repository's main checkout is, because its git folder is elsewhere, " +
		"and files in the way there could be lost. Nothing was changed: run the command in the main checkout")
}

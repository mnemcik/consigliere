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
	"syscall"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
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
		if w.Bare || i > 0 && w.Branch != landingBranch {
			continue
		}
		if w.Prunable {
			// Deleted, or no worktree any more: no update reaches it. git also
			// says this of one that it only can't reach now.
			if _, err := os.Lstat(filepath.Join(w.Path, ".git")); errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
				continue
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

// CheckMainCheckout fails when git's list of worktrees doesn't give the path of
// the main checkout with the workspace in it. For a submodule or a separate git
// folder it gives the git folder, or the folder that one is in, and then no file
// of the user's there would be seen. A bare repository has no main checkout.
func CheckMainCheckout(ctx context.Context, root string) error {
	list, err := gitx.WorktreeList(ctx, root)
	if err != nil || len(list) == 0 {
		return errors.New("git can't list the worktrees of this repository, so nothing was changed")
	}
	main := &list[0]
	if main.Bare {
		return nil
	}
	refuse := fmt.Errorf("git doesn't give the path of this repository's main checkout with the workspace in it, so files in the way of "+
		"a rename there could be lost, and nothing was changed. That is so for a submodule, and for a repository whose git folder is "+
		"elsewhere (git init --separate-git-dir). The steps to rename by hand: %s", session.RenameDocs)
	// With core.worktree, git names another folder from inside the one it lists.
	if main.Misread || !sameEntry(gitx.ShowToplevel(ctx, main.Path), main.Path) {
		return refuse
	}
	config := topPrefix(ctx, root) + workspace.ConfigFile
	if _, err := os.Lstat(filepath.Join(main.Path, filepath.FromSlash(config))); err != nil {
		// The main checkout can be on a branch without the workspace. Then its
		// index doesn't have the file either; where it has, the checkout is
		// somewhere else.
		tracked, errIndex := gitx.Run(ctx, main.Path, "--literal-pathspecs", "ls-files", "--", config)
		if !errors.Is(err, fs.ErrNotExist) || errIndex != nil || tracked != "" {
			return refuse
		}
	}
	// The folder a separate git folder is in can have a workspace of its own.
	// Only the main checkout itself can tell.
	dirs, err := gitx.Run(ctx, root, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir")
	if err != nil {
		return refuse
	}
	if own, common, _ := strings.Cut(dirs, "\n"); sameEntry(own, strings.TrimSpace(common)) && !sameEntry(gitx.ShowToplevel(ctx, root), main.Path) {
		return refuse
	}
	return nil
}

func sameEntry(a, b string) bool {
	x, errX := os.Stat(gitx.OSPath(strings.TrimSpace(a)))
	y, errY := os.Stat(gitx.OSPath(b))
	return errX == nil && errY == nil && os.SameFile(x, y)
}

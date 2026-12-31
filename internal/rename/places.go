package rename

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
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
	dirs, err := ReachedCheckouts(ctx, root, landingBranch)
	if err != nil {
		return err
	}
	for _, dir := range dirs {
		found, err := untrackedAt(ctx, dir, c.places)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			continue
		}
		var b strings.Builder
		for _, p := range found[:min(len(found), maxInTheWay)] {
			b.WriteString("\n  " + session.QuotePath(p))
		}
		if n := len(found) - maxInTheWay; n > 0 {
			fmt.Fprintf(&b, "\n  and %d more", n)
		}
		return cgerr.New(cgerr.ExitLandingBlocked, "files that git doesn't track are where the rename puts its own, so nothing was changed. "+
			"Move them away, or choose another name with --name, and run the command again. "+DataNotice+"\n  in %s:%s", session.QuotePath(dir), b.String())
	}
	return nil
}

// ReachedCheckouts returns the checkouts that git brings up to date with the
// landing branch: the main one, whatever it has checked out now, and those that
// have the landing branch.
func ReachedCheckouts(ctx context.Context, root, landingBranch string) ([]string, error) {
	list, err := gitx.WorktreeList(ctx, root)
	if err != nil {
		return nil, err
	}
	branch, err := gitx.LocalBranch(ctx, root, landingBranch)
	if err != nil {
		return nil, fmt.Errorf("%w, so nothing was changed", err)
	}
	var dirs []string
	for i := range list {
		w := &list[i]
		if w.Bare {
			continue
		}
		if i > 0 {
			same, err := gitx.SameBranch(ctx, root, w.Branch, branch)
			if err != nil {
				return nil, errors.New("cg can't tell which worktrees have the landing branch, so nothing was changed")
			}
			if !same {
				continue
			}
		}
		if w.Prunable {
			// Deleted, or no worktree any more: no update reaches it. git also
			// says this of one that it only can't reach now.
			if _, err := os.Lstat(filepath.Join(w.Path, ".git")); errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
				continue
			}
		}
		if w.Misread {
			return nil, errors.New("the path of the main checkout, or of one of the landing branch, has a line break or ends in a space, " +
				"so cg can't look for files in the way there, and nothing was changed")
		}
		dirs = append(dirs, w.Path)
	}
	return dirs, nil
}

// Untracked returns what the checkout at dir has on disk, untracked, where a
// commit has the files at paths, from the top of the repository.
func Untracked(ctx context.Context, dir string, paths []string) ([]string, error) {
	places := make([]place, len(paths))
	for i, p := range paths {
		places[i].to = p
	}
	return untrackedAt(ctx, dir, places)
}

func untrackedAt(ctx context.Context, dir string, places []place) ([]string, error) {
	var found []string
	for _, p := range places {
		e, err := occupant(dir, p)
		if err != nil {
			return nil, fmt.Errorf("cg can't look for files in the way in %s (%w), so nothing was changed", session.QuotePath(dir), bare(err))
		}
		if e != "" && !slices.Contains(found, e) {
			found = append(found, e)
		}
	}
	if len(found) == 0 {
		return nil, nil
	}
	out, err := gitx.RunRaw(ctx, dir, "ls-files", "-z")
	if err != nil {
		return nil, fmt.Errorf("git can't list the files it tracks in %s, so nothing was changed", session.QuotePath(dir))
	}
	tracked := map[string]bool{}
	for _, p := range strings.Split(string(out), "\x00") {
		tracked[p] = true
	}
	return slices.DeleteFunc(found, func(p string) bool { return tracked[p] }), nil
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

// CheckMainCheckout fails unless it can confirm that the folder git lists for the
// main checkout is where the user's files are. It accepts one layout, and doesn't
// look for the others: in a submodule, with a separate git folder and with
// core.worktree, git lists another folder, and a file in the way wouldn't be
// seen. A bare repository has no main checkout.
//
// git's variables that say where the repository is must not be set: they would
// answer for another folder (gitx.ClearRepoLocation).
func CheckMainCheckout(ctx context.Context, root string) error {
	list, err := gitx.WorktreeList(ctx, root)
	if err != nil || len(list) == 0 {
		return errors.New("git can't list the worktrees of this repository, so nothing was changed")
	}
	// Elsewhere a rename reads some of git's output by line, so a path with a line
	// break is refused. git before 2.36 has no -z; Misread is all there is then.
	if out, err := gitx.Run(ctx, root, "worktree", "list", "--porcelain", "-z"); err == nil {
		for _, field := range strings.Split(out, "\x00") {
			if strings.HasPrefix(field, "worktree ") && strings.Contains(field, "\n") {
				return errors.New("the path of one of this repository's worktrees has a line break, so cg can't tell them apart, and nothing was changed")
			}
		}
	}
	if list[0].Bare && bareRepository(ctx, root) {
		return nil
	}
	if list[0].Bare || list[0].Misread || !confirmedMain(ctx, root, list[0].Path) {
		return fmt.Errorf("cg can't confirm where this repository's main checkout is, so files in the way of a rename there could be "+
			"lost, and nothing was changed. That is so for a submodule, for a repository whose git folder is elsewhere (git init "+
			"--separate-git-dir) or a link, when core.worktree is set, and when .cg.json was deleted there. The steps to rename by hand: %s", session.RenameDocs)
	}
	return nil
}

// ownSetting reads a setting from git's files of the scopes given. git also shows
// those from the environment (git -c, scope command), but it doesn't take from
// there where a repository is.
func ownSetting(ctx context.Context, gitDir, key string, scopes []string, more ...string) (value string, set bool, err error) {
	args := append([]string{"--git-dir", gitDir, "config", "-z", "--show-scope"}, more...)
	out, err := gitx.Run(ctx, gitDir, append(args, "--get-all", key)...)
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 { // not set
			return "", false, nil
		}
		return "", false, err
	}
	fields := strings.Split(out, "\x00")
	for n := 0; n+1 < len(fields); n += 2 {
		if slices.Contains(scopes, fields[n]) {
			value, set = fields[n+1], true
		}
	}
	return value, set, nil
}

// bareRepository reports whether the repository's own settings say it is bare.
func bareRepository(ctx context.Context, root string) bool {
	common, err := gitx.Run(ctx, root, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return false
	}
	bare, _, err := ownSetting(ctx, gitx.OSPath(common), "core.bare", []string{"local", "worktree"}, "--type=bool")
	return err == nil && bare == "true"
}

func confirmedMain(ctx context.Context, root, main string) bool {
	dirs, err := gitx.Run(ctx, root, "rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir")
	own, common, ok := strings.Cut(dirs, "\n")
	if err != nil || !ok {
		return false
	}
	// The repository's git folder is in it.
	git := filepath.Join(main, ".git")
	if info, err := os.Lstat(git); err != nil || !info.IsDir() || !sameEntry(common, git) {
		return false
	}
	// Its files aren't somewhere else.
	if _, set, err := ownSetting(ctx, git, "core.worktree", []string{"system", "global", "local", "worktree"}); err != nil || set {
		return false
	}
	// The workspace is there, if git has it checked out there. It hasn't on a
	// branch without it, or in a sparse checkout.
	prefix, err := topPrefix(ctx, root)
	if err != nil {
		return false
	}
	config := prefix + workspace.ConfigFile
	if gone, err := gitx.Run(ctx, main, "--literal-pathspecs", "ls-files", "--deleted", "--", config); err != nil || gone != "" {
		return false
	}
	// Run in the main checkout, this is it.
	return !sameEntry(own, common) || sameEntry(gitx.ShowToplevel(ctx, root), main)
}

func sameEntry(a, b string) bool {
	x, errX := os.Stat(gitx.OSPath(strings.TrimSpace(a)))
	y, errY := os.Stat(gitx.OSPath(b))
	return errX == nil && errY == nil && os.SameFile(x, y)
}

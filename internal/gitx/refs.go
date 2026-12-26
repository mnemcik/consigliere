package gitx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
)

// BranchRef is the full ref name of a branch, here or on a remote. By a short
// name, git can find a tag instead.
func BranchRef(branch string) string { return headsPrefix + branch }

// OriginRef is the full ref name of this clone's copy of origin's branch.
func OriginRef(branch string) string { return originPrefix + branch }

const (
	headsPrefix  = "refs/heads/"
	originPrefix = "refs/remotes/origin/"
)

// WholeName is the option for a git command that sets a branch up from a ref given
// by its full name. Without it, git refuses the name when there is also a tag of
// that whole name; with it, git takes the ref, as its other commands do.
const WholeName = "core.warnAmbiguousRefs=false"

// RefTip returns the commit the ref of exactly this whole name is at, also
// through a symbolic ref, "" when there is no such ref, or an error when git
// can't tell or can't read it. RefCommit is the same for a ref that must not be
// symbolic.
func RefTip(ctx context.Context, dir, ref string) (string, error) {
	if err := checkRefName(ref); err != nil {
		return "", err
	}
	out, err := Run(ctx, dir, "show-ref", "--verify", "--hash", ref)
	if err == nil {
		return out, nil
	}
	if refAbsent(ctx, dir, ref) {
		return "", nil
	}
	return "", err
}

// RefTarget returns the ref that ref leads to: the last one when it is a symbolic
// ref (an alias), else ref itself, also when there is no such ref or git can't
// read it. An alias that git can't follow to its end is an error.
func RefTarget(ctx context.Context, dir, ref string) (string, error) {
	to, err := symbolicRef(ctx, dir, ref)
	yes, err := answer(ctx, err)
	switch {
	case err == nil && yes:
		return to, nil
	case err == nil:
		return ref, nil
	}
	// git fails the same way for an alias it can't follow and for a ref it can't
	// read. Only an alias has a next step.
	alias, stepErr := hasNextStep(ctx, dir, ref)
	if stepErr == nil && !alias {
		return ref, nil
	}
	return "", fmt.Errorf("can't tell which ref %s leads to: %w", ref, errors.Join(err, stepErr))
}

// LocalBranch returns the branch that the local branch name leads to: another one
// when it is an alias (a symbolic ref, as after a rename), else name itself, also
// when there is no such branch. git calls a checkout by that branch, never by the
// alias. An alias of anything but a branch is an error.
func LocalBranch(ctx context.Context, dir, name string) (string, error) {
	ref := BranchRef(name)
	to, err := RefTarget(ctx, dir, ref)
	if err != nil || to == ref {
		return name, err
	}
	branch, ok := strings.CutPrefix(to, headsPrefix)
	if !ok || !PlainBranchName(ctx, dir, branch) {
		return "", fmt.Errorf("%s is an alias of %q, which is %w", ref, to, errNoBranch)
	}
	return branch, nil
}

// SameBranch reports whether two names mean the same local branch: they are equal,
// or both open the same file on a disk that ignores case or how accented letters
// are encoded. git calls a checkout by the name it was checked out by, so that can
// be another one than the ref is listed by. An error means that it can't tell.
func SameBranch(ctx context.Context, dir, a, b string) (bool, error) {
	if a == b {
		return true, nil
	}
	if !sameName(a, b) {
		return false, nil
	}
	return sameRefFile(ctx, dir, BranchRef(a), BranchRef(b))
}

var errNoBranch = errors.New("not a branch")

// BranchUse is where a local branch is in use.
type BranchUse struct {
	// At are the worktrees that have it checked out. Usually there is one at most:
	// git refuses a second one, but not when it is asked for by an alias of the
	// branch, or with --force.
	At []Worktree
	// Rebasing are the worktrees that are in the middle of a rebase of it. One is in
	// At too when the branch was checked out again there meanwhile.
	Rebasing []RebaseOf
}

// RebaseOf is a rebase of a branch in progress, and the worktree it is in.
type RebaseOf struct {
	Worktree
	// ByAlias is set when it was started by an alias of the branch. When it
	// finishes, git makes the alias a branch of its own.
	ByAlias bool
}

// UseOf looks for branch, which is no alias, in every worktree of dir's
// repository, also in those whose folder is missing: git keeps what they are at in
// its own folder.
func UseOf(ctx context.Context, dir, branch string) (BranchUse, error) {
	var use BranchUse
	trees, err := WorktreeList(ctx, dir)
	if err != nil {
		return use, err
	}
	for _, w := range trees {
		same, err := SameBranch(ctx, dir, w.Branch, branch)
		if err != nil {
			return use, err
		}
		if same {
			use.At = append(use.At, w)
		}
	}
	common, err := commonDir(ctx, dir)
	if err != nil {
		return use, err
	}
	folders, err := worktreeFolders(common)
	if err != nil {
		return use, err
	}
	for _, f := range folders {
		name, err := rebaseName(f)
		if err != nil {
			return use, err
		}
		yes, byAlias, err := leadsTo(ctx, dir, name, branch)
		if err != nil {
			return use, err
		}
		if !yes {
			continue
		}
		// A folder that names no worktree is left over: git drops it when it prunes.
		w := Worktree{Path: f, Prunable: true}
		if f == common && len(trees) > 0 {
			w = trees[0]
		} else if path, err := worktreeOf(f); err != nil {
			return use, err
		} else if path != "" {
			w = Worktree{Path: path}
			if i := slices.IndexFunc(trees, func(t Worktree) bool { return t.Path == path }); i >= 0 {
				w = trees[i]
			}
		}
		use.Rebasing = append(use.Rebasing, RebaseOf{Worktree: w, ByAlias: byAlias})
	}
	return use, nil
}

// worktreeFolders are the folders where git keeps the state of each worktree: the
// common one for the main checkout, and one below it for each linked worktree.
func worktreeFolders(common string) ([]string, error) {
	linked, err := os.ReadDir(filepath.Join(common, "worktrees"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	folders := []string{common}
	for _, e := range linked {
		folders = append(folders, filepath.Join(common, "worktrees", e.Name()))
	}
	return folders, nil
}

// worktreeOf returns the path of the worktree whose state git keeps in folder, or
// "" when git recorded none.
func worktreeOf(folder string) (string, error) {
	link, err := os.ReadFile(filepath.Join(folder, "gitdir")) // #nosec G304 -- git's own file
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	path := OSPath(strings.TrimRight(string(link), "\r\n"))
	if path == "" {
		return "", nil
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(folder, path)
	}
	return filepath.Dir(path), nil
}

// rebaseName returns the whole ref name of the branch that a rebase in progress
// was started by, from the folder where git keeps the worktree's state, or "".
func rebaseName(folder string) (string, error) {
	for _, state := range []string{"rebase-merge", "rebase-apply"} {
		name, err := os.ReadFile(filepath.Join(folder, state, "head-name")) // #nosec G304 -- git's own file
		if err == nil {
			return trimLine(string(name)), nil
		}
		if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			return "", err
		}
	}
	return "", nil
}

// leadsTo reports whether the whole ref name is branch, or an alias of it.
func leadsTo(ctx context.Context, dir, ref, branch string) (yes, byAlias bool, err error) {
	name, ok := strings.CutPrefix(ref, headsPrefix)
	if !ok {
		return false, false, nil
	}
	if same, err := SameBranch(ctx, dir, name, branch); same || err != nil {
		return same, false, err
	}
	to, err := LocalBranch(ctx, dir, name)
	if errors.Is(err, errNoBranch) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	same, err := SameBranch(ctx, dir, to, branch)
	return same, same, err
}

// PlainBranchName reports whether name is a branch name git accepts as is
// (`git check-ref-format --branch` prints it unchanged, so no `@{-1}`
// shorthand) and doesn't start with '-'.
func PlainBranchName(ctx context.Context, dir, name string) bool {
	if name == "" || strings.HasPrefix(name, "-") {
		return false
	}
	// Raw: Run trims, and a name can begin or end with a Unicode space.
	out, err := RunRaw(ctx, dir, "check-ref-format", "--branch", name)
	return err == nil && string(out) == name+"\n"
}

// hasNextStep reports whether ref is an alias, also one that git can't follow.
func hasNextStep(ctx context.Context, dir, ref string) (bool, error) {
	_, err := Run(ctx, dir, "symbolic-ref", "--quiet", "--no-recurse", ref)
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return false, ctx.Err()
	case err == nil:
		return true, nil
	case !errors.As(err, &exit):
		return false, err
	}
	switch exit.ExitCode() {
	case 1, 128: // another ref, or one git can't read
		return false, nil
	case 129: // a git without the option, which keeps refs only in files
		return aliasFile(ctx, dir, ref)
	}
	return false, err
}

// aliasFile is hasNextStep by the file git keeps ref in.
func aliasFile(ctx context.Context, dir, ref string) (bool, error) {
	out, err := RunRaw(ctx, dir, "rev-parse", "--git-path", ref)
	if err != nil {
		return false, err
	}
	path := trimLine(string(out))
	if !filepath.IsAbs(path) {
		path = filepath.Join(dir, path)
	}
	switch info, err := os.Lstat(path); {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, err
	case info.Mode()&fs.ModeSymlink != 0: // how git kept an alias once
		return true, nil
	}
	content, err := os.ReadFile(path) // #nosec G304 -- git's own file for the ref
	return strings.HasPrefix(string(content), "ref:"), err
}

// symbolicRef returns the whole name of the ref that the symbolic ref name leads
// to, exactly as git prints it: a branch's name can end in a Unicode space.
func symbolicRef(ctx context.Context, dir, name string) (string, error) {
	out, err := RunRaw(ctx, dir, "symbolic-ref", "--quiet", name)
	return trimLine(string(out)), err
}

// trimLine removes what can't be part of a ref name from the ends of a line with
// one, and nothing else.
func trimLine(s string) string { return strings.Trim(s, " \t\r\n") }

// History runs a git command that reads commits by the history the commits
// themselves record: git also has local ways to show other parents or other
// commits (replacements, grafts), and none of them counts here.
func History(ctx context.Context, dir string, args ...string) (string, error) {
	return HistoryEnv(ctx, dir, nil, args...)
}

// HistoryEnv is History with env added to git's environment.
func HistoryEnv(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	args = append(slices.Clone(recorded), args...)
	return runEnv(ctx, dir, nil, append(slices.Clone(historyEnv), env...), readsRemote(args), args)
}

// HistoryInput is History with stdin as git's standard input, returning stdout
// unmodified.
func HistoryInput(ctx context.Context, dir string, stdin io.Reader, args ...string) ([]byte, error) {
	return runInput(ctx, dir, historyEnv, stdin, append(slices.Clone(recorded), args...))
}

// The setting keeps a hint about the file out of git's errors.
var recorded = []string{"--no-replace-objects", "-c", "advice.graftFileDeprecated=false"}

// git reads /dev/null on Windows too.
var historyEnv = []string{"GIT_GRAFT_FILE=/dev/null"}

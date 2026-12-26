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
		return "", fmt.Errorf("%s is an alias of %q, which is not a branch", ref, to)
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

// BranchUse is where a local branch is in use.
type BranchUse struct {
	// At are the worktrees that have it checked out. Usually there is one at most:
	// git refuses a second one, but not when it is asked for by an alias of the
	// branch, or with --force.
	At []Worktree
	// Rebasing is a worktree with a detached HEAD that is in the middle of a rebase
	// of the branch, or "".
	Rebasing string
	// ByAlias is set when that rebase was started by an alias of the branch. When
	// it finishes, git makes the alias a branch of its own.
	ByAlias bool
}

// UseOf looks for branch, which is no alias, in every worktree of dir's repository.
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
		if w.Detached && use.Rebasing == "" {
			rebasing, byAlias, err := Rebasing(ctx, w.Path, branch)
			if err != nil {
				return use, err
			}
			if rebasing {
				use.Rebasing, use.ByAlias = w.Path, byAlias
			}
		}
	}
	return use, nil
}

// Rebasing reports whether a rebase of branch is in progress in the worktree at
// dir, and whether it was started by an alias of the branch: git records the name
// it was started by.
func Rebasing(ctx context.Context, dir, branch string) (yes, byAlias bool, err error) {
	name, ok := strings.CutPrefix(RebasingBranch(ctx, dir), headsPrefix)
	if !ok {
		return false, false, nil
	}
	if same, err := SameBranch(ctx, dir, name, branch); same || err != nil {
		return same, false, err
	}
	to, err := LocalBranch(ctx, dir, name)
	if err != nil {
		return false, false, ctx.Err() // it leads to no branch, so not to this one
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

package gitx

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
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
	if yes, err := answer(ctx, err); err == nil {
		if !yes {
			return ref, nil
		}
		return to, nil
	}
	// git fails the same way for an alias it can't follow and for a ref it can't
	// read. Only an alias has a next step.
	_, stepErr := Run(ctx, dir, "symbolic-ref", "--quiet", "--no-recurse", ref)
	var no *exec.ExitError
	if ctx.Err() == nil && errors.As(stepErr, &no) && no.ExitCode() == 128 {
		return ref, nil
	}
	return "", fmt.Errorf("can't tell which ref %s leads to: %w", ref, err)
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
	args = append(slices.Clone(recorded), args...)
	return runEnv(ctx, dir, nil, historyEnv, readsRemote(args), args)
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

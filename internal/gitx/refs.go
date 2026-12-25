package gitx

import (
	"context"
	"io"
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
// ref (an alias), else ref itself.
func RefTarget(ctx context.Context, dir, ref string) string {
	to, err := symbolicRef(ctx, dir, ref)
	if err != nil {
		return ref // no alias, or no such ref: reading it tells
	}
	return to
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
	args = append([]string{recorded}, args...)
	return runEnv(ctx, dir, nil, historyEnv, readsRemote(args), args)
}

// HistoryInput is History with stdin as git's standard input, returning stdout
// unmodified.
func HistoryInput(ctx context.Context, dir string, stdin io.Reader, args ...string) ([]byte, error) {
	return runInput(ctx, dir, historyEnv, stdin, append([]string{recorded}, args...))
}

const recorded = "--no-replace-objects"

// git reads /dev/null on Windows too.
var historyEnv = []string{"GIT_GRAFT_FILE=/dev/null"}

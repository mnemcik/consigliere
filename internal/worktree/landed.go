package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/mnemcik/consigliere/internal/gitx"
)

// fullObjectID is a commit's whole ID, SHA-1 or SHA-256.
var fullObjectID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// ValidObjectID reports whether s is a full object ID, as git prints it.
func ValidObjectID(s string) bool { return fullObjectID.MatchString(s) }

// verdict says whether a branch's work is on the landing branch.
type verdict struct {
	landed bool
	// tip is the commit that was judged. The removal deletes the branch only
	// while it still ends there.
	tip string
	// landing is the landing branch's commit it was judged against.
	landing string
	// by says what proved it, for the log. Empty for a branch whose tip is an
	// ancestor of the landing branch.
	by string
	// why says what cg could not tell, for a refusal.
	why string
}

// judgeLanded says whether the branch at branchRef has landed on landingRef:
// its tip is an ancestor, or it is mergedHead (the last commit of a pull
// request the caller verified as merged), or the landing branch has everything
// the branch has (sameFiles), as after a squash or rebase merge. Whatever git
// can't answer counts as not landed.
//
// Both are whole ref names. They are looked up here, once and exactly; from
// then on only commit IDs count, which no other ref can stand in for.
func judgeLanded(ctx context.Context, dir, branchRef, landingRef, mergedHead string) verdict {
	v := verdict{tip: gitx.RefCommit(ctx, dir, branchRef), landing: gitx.RefCommit(ctx, dir, landingRef)}
	if v.tip == "" {
		v.why = "could not read the branch's last commit"
		return v
	}
	if v.landing != "" && gitx.IsAncestor(ctx, dir, v.tip, v.landing) {
		v.landed = true
		return v
	}
	if mergedHead == v.tip {
		v.landed, v.by = true, "its last commit "+v.tip+" is the one named with --merged-head"
		return v
	}
	err := fmt.Errorf("the landing branch (%s) isn't in this repository", landingRef)
	if v.landing != "" {
		err = sameFiles(ctx, dir, v.tip, v.landing)
	}
	if err == nil {
		v.landed, v.by = true, "every file it changed is the same on the landing branch, at commit "+v.landing
		return v
	}
	v.why = err.Error()
	if mergedHead != "" {
		v.why = fmt.Sprintf("its last commit is %s, not the one named with --merged-head; %s", v.tip, v.why)
	}
	return v
}

var (
	errNothingNew = errors.New("its files are as they were where it left the landing branch, so nothing shows that it landed")
	errNoHistory  = errors.New("the history the branch shares with the landing branch isn't here (a shallow clone?)")
)

// sameFiles returns nil when the landing branch, which ends at the commit
// landing, has everything the branch ending at tip has, or an error that says
// what is missing.
//
// It asks about the landing branch as it is now, never whether some earlier
// commit had the branch's files: the landing branch may have undone the change
// since, and comparing contents can't always show that. So nothing that
// happened in between matters.
//
// The branch's paths are
//
//   - every path in which tip differs from fork, the newest commit of the
//     landing branch that the branch contains;
//   - every path one of the branch's own commits changed (ownChanges), also
//     when tip doesn't differ from fork there: the commit put the file back,
//     or its change has landed before. The landing branch may have another
//     version now.
//
// In any other path, the branch only ever had versions from the landing
// branch's history, so there is nothing of its own to miss. That includes
// commits of the branch that a true merge landed: they stay in that history,
// also when the landing branch undid them since.
func sameFiles(ctx context.Context, dir, tip, landing string) error {
	fork, err := forkPoint(ctx, dir, tip, landing)
	if err != nil {
		return err
	}
	paths, err := changedPaths(ctx, dir, "", fork, tip)
	if err != nil {
		return err
	}
	if len(paths) == 0 {
		return errNothingNew
	}
	own, err := ownChanges(ctx, dir, tip, fork)
	if err != nil {
		return err
	}
	touched, err := changedPaths(ctx, dir, own, "--stdin")
	if err != nil {
		return err
	}
	ours := map[string]bool{}
	for _, p := range append(paths, touched...) {
		ours[p] = true
	}
	differ, err := changedPaths(ctx, dir, "", tip, landing)
	if err != nil {
		return err
	}
	differ = slices.DeleteFunc(differ, func(p string) bool { return !ours[p] })
	switch len(differ) {
	case 0:
		return nil
	case 1:
		return fmt.Errorf("the landing branch doesn't have %q as the branch has it", differ[0])
	default:
		return fmt.Errorf("the landing branch doesn't have %q and %d more of its files as the branch has them", differ[0], len(differ)-1)
	}
}

// forkPoint returns the newest commit on landing's first-parent line that tip
// contains.
func forkPoint(ctx context.Context, dir, tip, landing string) (string, error) {
	out, err := gitx.Run(ctx, dir, "rev-list", "--first-parent", "--parents", "--end-of-options", landing, "^"+tip, "--")
	if err != nil {
		return "", err
	}
	fork := landing
	for l := range strings.Lines(out) {
		ids := strings.Fields(l)
		// No parent: a root commit, or where a shallow clone's history ends.
		if len(ids) < 2 || ids[0] != fork {
			return "", errNoHistory
		}
		fork = ids[1]
	}
	return fork, nil
}

// ownChanges returns what to compare to see what the branch's own commits
// changed, those tip contains and fork doesn't: a commit and a parent per line,
// as changedPaths takes them.
//
// A merge of the landing branch counts with all that differs from what it
// merged: that is the branch's side, and whatever the merge itself changed. What
// it brought in isn't the branch's own. A merge of other branches counts with
// what differs from any parent.
func ownChanges(ctx context.Context, dir, tip, fork string) (string, error) {
	out, err := gitx.Run(ctx, dir, "rev-list", "--parents", "--end-of-options", tip, "^"+fork, "--")
	if err != nil {
		return "", err
	}
	parents := map[string][]string{}
	for l := range strings.Lines(out) {
		ids := strings.Fields(l)
		if len(ids) < 2 { // as in forkPoint
			return "", errNoHistory
		}
		parents[ids[0]] = ids[1:]
	}
	var pairs strings.Builder
	for commit, all := range parents {
		// A parent that isn't the branch's own is the landing branch's.
		against := slices.DeleteFunc(slices.Clone(all), func(p string) bool { return parents[p] != nil })
		if len(against) == 0 {
			against = all
		}
		for _, p := range against {
			pairs.WriteString(commit + " " + p + "\n")
		}
	}
	return pairs.String(), nil
}

// changedPaths returns the paths `git diff-tree <what>` lists: two commits, or
// --stdin with a commit and a parent per line. A rename is two
// paths. The raw format tells a path from a commit ID and from a line git
// passes through because it can't read it.
func changedPaths(ctx context.Context, dir, stdin string, what ...string) ([]string, error) {
	out, err := gitx.RunInput(ctx, dir, strings.NewReader(stdin), append([]string{"diff-tree", "-r", "-z", "--raw",
		"--no-renames", "--no-abbrev", "--ignore-submodules=none"}, what...)...)
	if err != nil {
		return nil, err
	}
	return parsePaths(out)
}

// parsePaths parses the output of `git diff-tree -z --raw`: commit IDs (with
// --stdin), and for each path ":<old mode> <new mode> <old id> <new id>
// <status>" and the path, each ended by NUL.
func parsePaths(out []byte) ([]string, error) {
	if len(out) == 0 {
		return nil, nil
	}
	var paths []string
	fields := bytes.Split(bytes.TrimSuffix(out, []byte{0}), []byte{0})
	for i := 0; i < len(fields); i++ {
		f := string(fields[i])
		if ValidObjectID(f) {
			continue
		}
		meta, isEntry := strings.CutPrefix(f, ":")
		if !isEntry || len(strings.Fields(meta)) != 5 || i+1 == len(fields) {
			return nil, fmt.Errorf("unexpected output of git diff-tree: %q", f)
		}
		i++
		paths = append(paths, string(fields[i]))
	}
	return paths, nil
}

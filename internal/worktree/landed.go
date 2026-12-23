package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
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
	// by says what proved it, for the log. Empty for a branch whose tip is an
	// ancestor of the landing branch.
	by string
	// why says what cg could not tell, for a refusal.
	why string
}

// judgeLanded says whether the branch at branchRef has landed on landingRef:
// its tip is an ancestor, or it is mergedHead (the last commit of a pull
// request the caller verified as merged), or a commit on the landing branch
// proves a squash or rebase merge (provedBy). Whatever git can't answer counts
// as not landed.
func judgeLanded(ctx context.Context, dir, branchRef, landingRef, mergedHead string) verdict {
	tip, err := gitx.RevParse(ctx, dir, branchRef+"^{commit}")
	if err != nil {
		return verdict{why: fmt.Sprintf("could not read the branch's last commit: %v", err)}
	}
	if gitx.IsAncestor(ctx, dir, tip, landingRef) {
		return verdict{landed: true, tip: tip}
	}
	if mergedHead == tip {
		return verdict{landed: true, tip: tip, by: "its last commit " + tip + " is the one named with --merged-head"}
	}
	commit, err := findLanding(ctx, dir, tip, landingRef)
	if err == nil {
		return verdict{landed: true, tip: tip, by: "its changes are on the landing branch as of commit " + commit}
	}
	why := err.Error()
	if mergedHead != "" {
		why = fmt.Sprintf("its last commit is %s, not the one named with --merged-head; %s", tip, why)
	}
	return verdict{tip: tip, why: why}
}

// branchTip is the commit branchRef ends at, or "" when there is no such
// branch.
func branchTip(ctx context.Context, dir, branchRef string) string {
	tip, err := gitx.RevParse(ctx, dir, branchRef+"^{commit}")
	if err != nil {
		return ""
	}
	return tip
}

var (
	errBranchMerges = errors.New("the branch has merge commits, so cg can't tell by itself whether it was squash-merged")
	errNoProof      = errors.New("no commit on the landing branch shows that all of the branch's changes landed")
	errNoHistory    = errors.New("the history the branch shares with the landing branch isn't here (a shallow clone?)")
)

// findLanding returns the commit on landingRef's first-parent line that proves
// that the branch ending at tip was squash- or rebase-merged, or an error that
// says why there is no such proof.
func findLanding(ctx context.Context, dir, tip, landingRef string) (string, error) {
	line, fork, err := lineSince(ctx, dir, landingRef, tip, true)
	if err != nil {
		return "", err
	}
	own, base, err := lineSince(ctx, dir, tip, fork, false)
	if err != nil {
		return "", err
	}
	// Without merges the branch is one line of commits that starts at fork.
	// Anything else means history is missing or isn't what it seems.
	if base != fork {
		return "", errNoHistory
	}
	branch, err := readChanges(ctx, dir, own)
	if err != nil {
		return "", err
	}
	landing, err := readChanges(ctx, dir, line)
	if err != nil {
		return "", err
	}
	if commit := provedBy(branch, landing); commit != "" {
		return commit, nil
	}
	return "", errNoProof
}

// step is a commit and the parent its changes are read against.
type step struct{ commit, parent string }

// lineSince returns the commits tip contains and stop doesn't, oldest first,
// and the commit that line starts from. It follows first parents only, or,
// without firstParent, refuses a merge.
func lineSince(ctx context.Context, dir, tip, stop string, firstParent bool) (line []step, from string, err error) {
	args := []string{"rev-list", "--parents"}
	if firstParent {
		args = append(args, "--first-parent")
	}
	out, err := gitx.Run(ctx, dir, append(args, "--end-of-options", tip, "^"+stop, "--")...)
	if err != nil {
		return nil, "", err
	}
	for l := range strings.Lines(out) {
		ids := strings.Fields(l)
		if len(ids) > 2 && !firstParent {
			return nil, "", errBranchMerges
		}
		// No parent: a root commit, or where a shallow clone's history ends.
		// Not the parent of the one before: not one line.
		if len(ids) < 2 || (from != "" && ids[0] != from) {
			return nil, "", errNoHistory
		}
		line = append(line, step{ids[0], ids[1]})
		from = ids[1]
	}
	if len(line) == 0 {
		return nil, "", errNoProof
	}
	slices.Reverse(line)
	return line, from, nil
}

// version is what a path is in a commit: its file mode and object ID, as git's
// raw diff prints them. An absent path has zeros for both.
type version string

// change is one path a commit changed. A rename is two: a deletion and an
// addition.
type change struct {
	path     string
	old, new version
}

// commitChanges is a commit with what it changed against its parent.
type commitChanges struct {
	commit  string
	changes []change
}

// readChanges reads what each step changed. The commits go in on stdin and
// their paths are compared in Go, so no command line grows with the branch.
func readChanges(ctx context.Context, dir string, steps []step) ([]commitChanges, error) {
	var in strings.Builder
	for _, s := range steps {
		// A commit followed by a parent: git diffs against that one, so a
		// merge on the landing branch counts with all it brought in.
		in.WriteString(s.commit + " " + s.parent + "\n")
	}
	out, err := gitx.RunInput(ctx, dir, strings.NewReader(in.String()), "diff-tree", "--stdin", "-r", "-z", "--raw",
		"--no-renames", "--no-abbrev", "--ignore-submodules=none")
	if err != nil {
		return nil, err
	}
	read, err := parseChanges(out)
	if err != nil {
		return nil, err
	}
	// git leaves out a commit that changed nothing. Every other one must be
	// there, in the order asked for.
	all := make([]commitChanges, 0, len(steps))
	for _, s := range steps {
		c := commitChanges{commit: s.commit}
		if len(read) > 0 && read[0].commit == s.commit {
			c, read = read[0], read[1:]
		}
		all = append(all, c)
	}
	if len(read) > 0 {
		return nil, fmt.Errorf("git diff-tree listed commit %s out of order", read[0].commit)
	}
	return all, nil
}

// parseChanges parses the output of `git diff-tree --stdin -z --raw`: a commit
// ID, then for each path ":<old mode> <new mode> <old id> <new id> <status>"
// and the path, each ended by NUL.
func parseChanges(out []byte) ([]commitChanges, error) {
	if len(out) == 0 {
		return nil, nil
	}
	var all []commitChanges
	fields := bytes.Split(bytes.TrimSuffix(out, []byte{0}), []byte{0})
	for i := 0; i < len(fields); i++ {
		f := string(fields[i])
		if ValidObjectID(f) {
			all = append(all, commitChanges{commit: f})
			continue
		}
		meta, isEntry := strings.CutPrefix(f, ":")
		m := strings.Fields(meta)
		if !isEntry || len(m) != 5 || i+1 == len(fields) || len(all) == 0 {
			return nil, fmt.Errorf("unexpected output of git diff-tree: %q", f)
		}
		i++
		c := &all[len(all)-1]
		c.changes = append(c.changes, change{
			path: string(fields[i]),
			old:  version(m[0] + " " + m[2]),
			new:  version(m[1] + " " + m[3]),
		})
	}
	return all, nil
}

// provedBy returns the landing commit that shows that the branch's work has
// landed, or "". Both lists are oldest first and start after the same commit,
// the newest one of the landing branch that the branch contains. The branch
// has no merges.
//
// The proof is a landing commit in which every path the branch changed has the
// version of the branch's tip. Content can come about twice, so that alone
// doesn't show that the branch's change landed. After the proof, the landing
// branch must not have
//
//   - moved away from a path the branch put back, one that a commit of the
//     branch changed away from the tip's version: it may have had that version
//     from before an earlier landing of the branch;
//   - given a path the version it had at the start again: it undid the change,
//     its own or the branch's, and the branch may be waiting to make it again.
//
// So for each path, the landing branch has the branch's version now, or had it
// and moved on to something else than where the branch started.
//
// A branch that changes nothing in the end proves nothing: the landing branch
// had its versions from the start.
func provedBy(branch, landing []commitChanges) string {
	base := map[string]version{} // the branch's paths at the start
	tip := map[string]version{}
	for _, c := range branch {
		for _, ch := range c.changes {
			if _, seen := base[ch.path]; !seen {
				base[ch.path] = ch.old
			}
			tip[ch.path] = ch.new
		}
	}
	putBack := map[string]bool{}
	for _, c := range branch {
		for _, ch := range c.changes {
			if ch.old == tip[ch.path] {
				putBack[ch.path] = true
			}
		}
	}
	now := maps.Clone(base) // the branch's paths on the landing branch
	differ := 0
	for p, v := range tip {
		if now[p] != v {
			differ++
		}
	}
	if differ == 0 {
		return ""
	}

	proof := ""
	for _, c := range landing {
		for _, ch := range c.changes {
			want, ours := tip[ch.path]
			if !ours {
				continue
			}
			if now[ch.path] != want {
				differ--
			}
			if ch.new != want {
				differ++
				if putBack[ch.path] || ch.new == base[ch.path] {
					proof = ""
				}
			}
			now[ch.path] = ch.new
		}
		if differ == 0 && proof == "" {
			proof = c.commit
		}
	}
	return proof
}

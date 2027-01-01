package autosync

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mnemcik/consigliere/internal/notice"
)

// The texts have nothing from the workspace's files in them: Claude reads them,
// and a workspace can come from someone else.

const syncCommand = "`/cg-sync` in Claude Code"

var reasonTexts = map[Reason]string{
	Ahead:       "the landing branch here has commits that origin doesn't have. Push them, and the next session start updates",
	Unconfirmed: "cg can't confirm where the main checkout is, as in a submodule or with a separate git folder. Update with " + syncCommand,
	Changes: "a file the update changes has changes that aren't committed, in the main checkout or in another one of the landing branch. " +
		"Commit them or undo them (`cg sync` lists what an update changes, and git update-index can hide a change from git status)",
	Untracked: "a file that git doesn't track is where the update puts one, in the main checkout or in another one of the landing branch. " +
		"Move it away or commit it (`cg sync` lists what an update adds, and git can ignore the file)",
	Linked:  "a file the update changes is a symbolic link or in a submodule, or in a folder that is one. Update with " + syncCommand,
	Encoded: "git stores a file the update reads in another form, by filter or working-tree-encoding in the git attributes. Update with " + syncCommand,
	Commit:  "git couldn't make the commit. Signing it failed, or git doesn't know your name and email (user.name, user.email)",
	Blocked: "the landing branch's checkout can't be updated now. A merge or a rebase that isn't finished can be the reason",
	Busy:    "the landing branch couldn't be updated, or another cg command took too long",
	Remote:  "origin can't be reached, or refused git's credentials",
	Timeout: "the run didn't end within 10 minutes. A window that asks for a password or a signature can be the reason",
	Unsure:  "", // it has a text of its own
	Other:   "something went wrong. `cg sync` says more when the workspace's files are the reason, and " + syncCommand + " updates by hand",
}

func (f *Failure) text() string {
	if f.Reason == Unsure {
		return "cg: an update of this workspace's instructions ended before it was known whether it landed. It may have landed: " +
			"look for a commit \"" + titleStart + "…\" on the landing branch."
	}
	return "cg: this workspace's instructions weren't updated: " + reasonTexts[f.Reason] + ". Each session start tries again."
}

const titleStart = "chore: update cg's instructions to "

// message is the update's commit message. version is plain, with a leading v.
func message(version string) string {
	return titleStart + version + "\n\nCg-Auto-Sync: " + version + "\n"
}

// Done is an update that has landed.
type Done struct {
	Version    string   // with a leading v
	Commit     string   // its full hash
	Sections   []string // of CLAUDE.md that changed, by the IDs cg ships
	Edited     int      // parts left alone because the user edited them
	Unwired    int      // hooks that settings.json doesn't call
	Unverified bool     // pushed, but origin couldn't be read again
}

// Record returns the notice about the update. unshown is the one it replaces, or
// nil: its sections and commits are named too, as far as shipped and landed say
// that they are cg's sections and commits that the landing branch has.
func (d *Done) Record(unshown *notice.Record, shipped func(section string) bool, landed func(commit string) bool) *notice.Record {
	r := &notice.Record{Commit: d.Commit, Sections: slices.Clone(d.Sections), Commits: []string{d.Commit}}
	if unshown != nil {
		for _, id := range unshown.Sections {
			if shipped(id) && !slices.Contains(r.Sections, id) {
				r.Sections = append(r.Sections, id)
			}
		}
		for _, c := range unshown.Commits {
			if len(r.Commits) < maxCommits && !slices.Contains(r.Commits, c) && landed(c) {
				r.Commits = append(r.Commits, c)
			}
		}
	}
	r.User = "cg updated this workspace's instructions to " + d.Version + "."
	var left []string
	if d.Edited > 0 {
		left = append(left, count(d.Edited, "part you edited stays as it is", "parts you edited stay as they are"))
	}
	if d.Unwired > 0 {
		left = append(left, count(d.Unwired, "hook isn't in settings.json", "hooks aren't in settings.json"))
	}
	if len(left) > 0 {
		r.User += " " + strings.Join(left, ", and ") + "; cg sync lists them."
	}
	r.Claude = r.User + "\nThe commit: " + r.Commits[0] + "."
	if len(r.Commits) > 1 {
		r.Claude += " Before it, not shown yet: " + strings.Join(r.Commits[1:], ", ") + "."
	}
	if len(r.Sections) > 0 {
		r.Claude += "\nSections of CLAUDE.md that changed: " + strings.Join(r.Sections, ", ") + ". Read CLAUDE.md in the main checkout again " +
			"before you rely on a rule in it. Then compare these sections once with the user's own rules there, and raise a contradiction with the user."
	}
	r.Claude += "\nOnly if the user asks to take the update back: run `git revert " + strings.Join(r.Commits, " ") + "` on the landing branch first, " +
		"then set `\"sync\": {\"auto\": false}` in .cg.json, or the next session start applies it again."
	return r
}

// maxCommits is how many commits a notice names.
const maxCommits = 20

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

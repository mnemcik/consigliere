// Package worktree implements the per-session git-worktree mechanics promoted
// from an earlier workspace's bash helpers (create-session-worktree.sh and
// friends). Each session works on an ephemeral branch "<prefix><slug>" in a
// sibling worktree directory "<root>--<slug>", landing onto the landing branch.
package worktree

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/pause"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// slugRe mirrors the bash validation: a slug starts with an alphanumeric and
// then allows lowercase alphanumerics, dot, underscore, and dash.
var slugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// ValidSlug reports whether slug is an acceptable session slug.
func ValidSlug(slug string) bool { return slugRe.MatchString(slug) }

// Options configures the worktree operations.
type Options struct {
	// Root is the main workspace root (the parent of the shared git dir).
	Root string
	// Prefix is the path prefix for the worktree directory; the worktree lives
	// at "<Prefix>--<slug>". Empty means use Root.
	Prefix string
	// BranchPrefix prepends the slug to form the branch name (e.g. "session/").
	BranchPrefix string
	// LandingBranch is the branch sessions land onto (e.g. "main"). landingRef
	// is the "is it landed?" reference.
	LandingBranch string
	// Local is set when the effective landing strategy (see EffectiveStrategy)
	// is StrategyLocal: no fetch, and the local landing branch is the
	// reference.
	Local bool
	// Force proceeds even when the branch/worktree has unlanded commits.
	Force bool
}

// Path is the worktree directory for slug: "<prefix>--<slug>", absolute.
func (o Options) Path(slug string) string { return o.worktreePath(slug) }

func (o Options) worktreePath(slug string) string {
	prefix := o.Prefix
	switch {
	case prefix == "":
		prefix = o.Root
	case !filepath.IsAbs(prefix):
		// A relative configured prefix is resolved against the workspace root, so
		// the worktree path stays absolute and matches the paths git reports.
		prefix = filepath.Join(o.Root, prefix)
	}
	return prefix + "--" + slug
}

func (o Options) branch(slug string) string { return o.BranchPrefix + slug }

// landingRef is the full name of the ref that has the landing branch here: the
// branch itself under the local strategy, else this clone's copy of origin's.
func (o Options) landingRef() string { return landingRef(o.LandingBranch, o.Local) }

func landingRef(branch string, local bool) string {
	if local {
		return gitx.BranchRef(branch)
	}
	return gitx.OriginRef(branch)
}

// landingLabel is how a message names landingRef.
func (o Options) landingLabel() string {
	if o.Local {
		return o.landingRef()
	}
	return originLabel(o.LandingBranch)
}

// originLabel is how a message names this clone's copy of origin's branch.
func originLabel(branch string) string { return "origin/" + branch }

// noLanding is the error of a command that needs the landing branch where landingRef
// doesn't exist. Another fetch wouldn't help: git keeps a copy only of the branches
// the clone is set up for (git clone --single-branch).
func noLanding(root, branch string, local bool) error {
	if local {
		return cgerr.New(cgerr.ExitUsage, "landing branch %s does not exist", branch)
	}
	fix := "add it with git remote set-branches --add origin and the branch's name"
	if session.CommandArg(branch) {
		fix = gitFix(root, "remote set-branches --add origin "+session.ShellWord(branch), "add it")
	}
	return cgerr.New(cgerr.ExitUsage, "this clone has no copy of the landing branch %s from origin — %s, then re-run", branch, fix)
}

// fetchLanding refreshes origin/<landing> before a landed-check. Under the
// local strategy there is nothing to fetch. Without an origin it fails with a
// usage error that names the fix, instead of git's "does not appear to be a
// git repository".
func (o Options) fetchLanding(ctx context.Context) error {
	if o.Local {
		return nil
	}
	if err := requireOrigin(ctx, o.Root, "a remote strategy"); err != nil {
		return err
	}
	return remoteFailure(gitx.Fetch(ctx, o.Root, "origin", gitx.BranchRef(o.LandingBranch)))
}

// landingCommit returns the last commit of the landing branch, for a check that
// deletes work on the strength of it, or "" when a local one doesn't exist.
//
// With a remote, the commit is the one origin names for exactly that branch, not
// what a ref of this clone says: by a name, git can find a tag here or on the
// remote, or a remote-tracking branch the fetch didn't update.
//
// localRef is what localLandingRef returned, so that the branch compared with
// the one to remove is also the one judged against.
func (o Options) landingCommit(ctx context.Context, localRef string) (string, error) {
	if o.Local {
		return gitx.RefCommit(ctx, o.Root, localRef)
	}
	if err := requireOrigin(ctx, o.Root, "a remote strategy"); err != nil {
		return "", err
	}
	commit, err := gitx.RemoteBranchCommit(ctx, o.Root, "origin", o.LandingBranch)
	if err != nil {
		return "", remoteFailure(err)
	}
	return commit, remoteFailure(gitx.FetchBranch(ctx, o.Root, "origin", o.LandingBranch))
}

// localLandingRef returns the ref the local landing branch is: another one than
// its name says when it is an alias (a symbolic ref, as after a rename). An alias
// of anything but a branch is an error.
func (o Options) localLandingRef(ctx context.Context) (string, error) {
	ref := gitx.BranchRef(o.LandingBranch)
	to, err := gitx.RefTarget(ctx, o.Root, ref)
	if err != nil || to == ref {
		return to, err
	}
	if name, ok := strings.CutPrefix(to, "refs/heads/"); !ok || !plainBranchName(ctx, o.Root, name) {
		return "", fmt.Errorf("%s is an alias of %q, which is not a branch", ref, to)
	}
	return to, nil
}

// remoteFailure gives a remote failure gitx classified (unreachable, or the
// credentials refused) the ExitRemote code, so it does not exit 1 as if it were
// a usage error. Any other error, and nil, is returned unchanged.
func remoteFailure(err error) error {
	if gitx.IsRemote(err) {
		return cgerr.Wrap(cgerr.ExitRemote, err)
	}
	return err
}

// EffectiveStrategy resolves the landing strategy for the repository at root.
// An explicit value (the --strategy flag, else worktree.landingStrategy in
// .cg.json) always wins. When none is set, a repository without an origin
// remote lands locally, and one with an origin uses the default.
func EffectiveStrategy(ctx context.Context, root, configured string) string {
	if configured != "" {
		return configured
	}
	if !gitx.HasRemote(ctx, root, "origin") {
		return workspace.StrategyLocal
	}
	return workspace.DefaultLandingStrategy
}

// requireOrigin fails with a usage error when a remote strategy is set
// explicitly on a repository that has no origin remote. what names the
// strategy in the message.
func requireOrigin(ctx context.Context, dir, what string) error {
	if gitx.HasRemote(ctx, dir, "origin") {
		return nil
	}
	return cgerr.New(cgerr.ExitUsage,
		"landing strategy %s needs an origin remote, and this repository has none — "+
			"set worktree.landingStrategy to %q in %s (or remove the setting) to land locally",
		what, workspace.StrategyLocal, workspace.ConfigFile)
}

// Create creates or reuses a session worktree for slug, returning its path.
// Status and warnings are written to logw; the caller prints the returned path
// to stdout. It mirrors the four scenarios of create-session-worktree.sh:
//
//  1. Worktree already exists, clean → reuse, exit 0.
//  2. Worktree exists with unlanded commits → ExitDirty unless Force, or unless
//     it is paused (a /wrap pause left a resume.md in it): its WIP commits are
//     meant to stay unlanded, so it is reused.
//  3. Orphan branch without a worktree → attach (ExitDirty if ahead and !Force,
//     unless the branch is paused, i.e. it carries a resume.md).
//  4. Fresh → create branch + worktree off the landing ref.
func Create(ctx context.Context, slug string, opt Options, logw io.Writer) (string, error) {
	return CreateOn(ctx, slug, "", opt, logw)
}

// CreateOn is Create with branch, when not empty, as the session branch
// instead of BranchPrefix+slug: `cg worktree create --branch` outside a
// workspace (the caller checks the name with ValidBranchName).
//
// An error it returns reads neutralised, on one line: git's errors quote the
// worktree path and the branch, which a cloned workspace's .cg.json can set
// (the prefix of both), and git may print the path in another spelling (a
// sibling worktree's, a resolved symlink). No line break in it survives, so
// none of these values can start a line; the error's own line breaks show as
// " | ".
func CreateOn(ctx context.Context, slug, branch string, opt Options, logw io.Writer) (string, error) {
	path, err := createOn(ctx, slug, branch, opt, logw)
	if err != nil {
		return "", neutralError{err}
	}
	return path, nil
}

// neutralError is err with each line of its text neutralised and the lines
// joined with " | "; errors.As and errors.Is still reach err (an exit code,
// for one).
type neutralError struct{ err error }

func (e neutralError) Error() string {
	return strings.Join(strings.Split(neutraliseLines(e.err.Error()), "\n"), " | ")
}

func (e neutralError) Unwrap() error { return e.err }

func createOn(ctx context.Context, slug, branch string, opt Options, logw io.Writer) (string, error) {
	if !ValidSlug(slug) {
		return "", cgerr.New(cgerr.ExitUsage, "invalid slug %q — must match [a-z0-9][a-z0-9._-]*", slug)
	}

	// logf writes a diagnostic line to logw, ignoring write errors (diagnostics
	// must never fail the operation).
	logf := func(format string, a ...any) { _, _ = fmt.Fprintf(logw, format, a...) }

	worktreePath := opt.worktreePath(slug)
	// The path comes from the worktree prefix in .cg.json, which a cloned
	// workspace can set. A path neutralising would change is refused before
	// any git call, so the path cg worktree create prints on stdout is always
	// one that can be used as it is; messages print it through shown all the
	// same.
	shown := session.Neutralise(worktreePath)
	if !session.Printable(worktreePath) {
		return "", cgerr.New(cgerr.ExitUsage,
			"the worktree path %s holds characters cg doesn't print (shown as ?); "+
				"set worktree.prefix in .cg.json to a path without them", shown)
	}
	named := branch != ""
	if !named {
		branch = opt.branch(slug)
	}
	// The branch carries worktree.branchPrefix from .cg.json, and the landing
	// branch comes from there too: messages print both neutralised.
	shownBranch, shownLanding := session.Neutralise(branch), session.Neutralise(opt.landingLabel())

	if err := opt.fetchLanding(ctx); err != nil {
		return "", err
	}
	landing, err := gitx.RefTip(ctx, opt.Root, opt.landingRef())
	if err != nil {
		return "", err
	}

	// Scenario 1 / 2: worktree exists at the expected path.
	paths, err := gitx.WorktreePaths(ctx, opt.Root)
	if err != nil {
		return "", err
	}
	if containsPath(paths, worktreePath) {
		// A --branch naming another branch than the existing worktree's must
		// not be dropped silently: the user would believe they are on it.
		if named {
			cur, cerr := gitx.HeadBranch(ctx, worktreePath)
			switch _, serr := os.Stat(worktreePath); {
			case serr != nil:
				return "", fmt.Errorf("worktree %s is registered but can't be read (run `git worktree prune` if it was deleted): %w", shown, serr)
			case gitx.IsDetached(ctx, worktreePath):
				cur = "a detached HEAD"
			case cerr != nil:
				return "", cerr
			default:
				cur = "branch " + cur
			}
			if cur != "branch "+branch {
				return "", cgerr.New(cgerr.ExitUsage,
					"a worktree already exists at %s on %s, not %s — remove it first, or create it without --branch", shown, session.Neutralise(cur), shownBranch)
			}
		}
		if landing == "" {
			return "", noLanding(opt.Root, opt.LandingBranch, opt.Local)
		}
		// A failed rev-walk must not be misread as "clean" — that would bypass
		// the unlanded-commit guard. Surface the error instead.
		unlanded, err := gitx.LogOneline(ctx, worktreePath, landing+"..HEAD")
		if err != nil {
			return "", err
		}
		if unlanded != "" && !opt.Force {
			if cursors := pause.InWorktree(ctx, worktreePath, landing); len(cursors) > 0 {
				logf("resuming paused worktree at %s; its WIP commits stay unlanded until the work is finished:\n%s\n", shown, neutraliseLines(unlanded))
				logf("pickup context: %s\n", session.Neutralise(strings.Join(cursors, ", ")))
				return worktreePath, nil
			}
			// The path is printable (refused above otherwise) and shell-quoted
			// in the command.
			logf("worktree exists at %s with unlanded commits:\n%s\n", shown, neutraliseLines(unlanded))
			logf("land them (cd %s && cg worktree land) or re-run with --force to reuse as-is\n", session.ShellWord(worktreePath))
			return "", cgerr.New(cgerr.ExitDirty, "unlanded commits in existing worktree %s", shown)
		}
		logf("reusing existing worktree at %s\n", shown)
		return worktreePath, nil
	}

	// Scenario 3: orphan branch without a worktree.
	branchRef := gitx.BranchRef(branch)
	if gitx.RefExists(ctx, opt.Root, branchRef) {
		if landing == "" || !gitx.IsAncestor(ctx, opt.Root, branchRef, landing) {
			switch cursors := pause.OnRev(ctx, opt.Root, branchRef, landing); {
			case opt.Force:
				logf("attaching worktree to branch %s, which is ahead of %s (--force)\n", shownBranch, shownLanding)
			case len(cursors) > 0:
				logf("attaching worktree to paused branch %s; its WIP commits stay unlanded until the work is finished\n", shownBranch)
				// The cursor paths come from tree entries on the branch, which
				// can name any directory.
				logf("pickup context: %s\n", session.Neutralise(strings.Join(cursors, ", ")))
			case landing == "":
				return "", noLanding(opt.Root, opt.LandingBranch, opt.Local)
			default:
				unlanded, err := gitx.LogOneline(ctx, opt.Root, landing+".."+branchRef)
				if err != nil {
					return "", err
				}
				logf("orphan branch %s has unlanded commits:\n%s\n", shownBranch, neutraliseLines(unlanded))
				// git accepts branch names with shell metacharacters: the name
				// is shell-quoted, and one that neutralising changed gets no
				// command.
				if session.Printable(branch) {
					logf("delete the branch (git branch -D %s) or re-run with --force to attach anyway\n", session.ShellWord(branch))
				} else {
					logf("delete the branch with git branch -D (its name holds characters cg doesn't print, shown as ?,\n" +
						"so no command is given) or re-run with --force to attach anyway\n")
				}
				return "", cgerr.New(cgerr.ExitDirty, "unlanded commits on orphan branch %s", shownBranch)
			}
		} else {
			logf("attaching worktree to existing branch %s (at/behind %s)\n", shownBranch, shownLanding)
		}
		if err := gitx.WorktreeAdd(ctx, opt.Root, worktreePath, branch); err != nil {
			return "", err
		}
		return worktreePath, nil
	}

	// Scenario 4: fresh.
	if landing == "" {
		return "", noLanding(opt.Root, opt.LandingBranch, opt.Local)
	}
	logf("creating fresh worktree + branch %s at %s\n", shownBranch, shown)
	// By its name, not the commit: git then sets the new branch to track it.
	if err := gitx.WorktreeAddNew(ctx, opt.Root, worktreePath, branch, opt.landingRef()); err != nil {
		return "", err
	}
	return worktreePath, nil
}

// neutraliseLines neutralises each line of s (git output, whose commit
// subjects and errors can hold any character), keeping its line breaks and
// tabs.
func neutraliseLines(s string) string { return session.NeutraliseLines(s) }

func containsPath(paths []string, target string) bool {
	target = resolve(target)
	for _, p := range paths {
		if resolve(p) == target {
			return true
		}
	}
	return false
}

// resolve canonicalizes a path's existing symlinks, falling back to a cleaned
// path when it doesn't exist (e.g. the not-yet-created target worktree).
func resolve(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

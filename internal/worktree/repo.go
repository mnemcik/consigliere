package worktree

import (
	"context"
	"path/filepath"
	"strings"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// Repo is what `cg worktree` and the push-policy gate know about the
// repository containing a directory: where it is, whether it is outside a
// Consigliere workspace, and how it lands by default. Both resolve the
// strategy through ResolveRepo, so the gate and `cg worktree land` can't
// disagree about it.
type Repo struct {
	// Root is the repository's main worktree root (its common root).
	Root string
	// Outside is set when the repository has no Consigliere workspace of its
	// own: no .cg.json at Root, and none found walking up from the start
	// directory within its working tree (a workspace nested below the git
	// toplevel counts as inside).
	Outside bool
	// Config is the workspace config read from Root, nil when there is none.
	Config *workspace.Config
	// Configured is worktree.landingStrategy exactly as Config sets it, or "".
	Configured string
	// Strategy is the effective default strategy (before any --strategy flag):
	// Configured when set; else, outside a workspace, pr with an origin remote
	// and local without one; else, inside one, EffectiveStrategy's default.
	Strategy string
}

// ResolveRepo resolves the repository containing start. It fails when start
// is in no git repository or the config at its root can't be read; an unknown
// configured strategy is returned as is, for the caller to refuse.
func ResolveRepo(ctx context.Context, start string) (Repo, error) {
	root, err := gitx.CommonRoot(ctx, start)
	if err != nil {
		return Repo{}, err
	}
	cfg, err := workspace.Detect(root)
	if err != nil {
		return Repo{}, err
	}
	r := Repo{Root: root, Config: cfg, Configured: cfg.ConfiguredLandingStrategy()}
	r.Outside = cfg == nil && !nestedWorkspace(ctx, start)
	switch {
	case r.Configured != "":
		r.Strategy = r.Configured
	case r.Outside && gitx.HasRemote(ctx, root, "origin"):
		r.Strategy = workspace.StrategyPR
	default:
		r.Strategy = EffectiveStrategy(ctx, root, "")
	}
	return r, nil
}

// nestedWorkspace reports whether a workspace is found walking up from start
// without leaving start's working tree.
func nestedWorkspace(ctx context.Context, start string) bool {
	top := gitx.ShowToplevel(ctx, start)
	if top == "" {
		return false
	}
	ws, _, err := workspace.FindRoot(resolve(start))
	if err != nil || ws == "" {
		return false
	}
	return within(resolve(top), resolve(ws))
}

// within reports whether p is dir or below it.
func within(dir, p string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// OutsideLandingBranch is the landing branch of a repository outside a
// workspace: origin's default branch (refs/remotes/origin/HEAD) when the
// repository has an origin, else the branch checked out in its main worktree.
// An unset origin/HEAD and a detached main worktree are usage errors naming
// the fix; cg writes nothing to the repository.
func OutsideLandingBranch(ctx context.Context, root string) (string, error) {
	if gitx.HasRemote(ctx, root, "origin") {
		b, err := gitx.RemoteHead(ctx, root)
		if err != nil {
			return "", cgerr.New(cgerr.ExitUsage,
				"%s has an origin remote but no refs/remotes/origin/HEAD, so its default branch is unknown — "+
					"%s, then re-run", session.Neutralise(root), gitFix(root, "remote set-head origin --auto", "set origin's HEAD"))
		}
		return checkLandingBranch(ctx, root, b, "refs/remotes/origin/HEAD",
			gitFix(root, "remote set-head origin <branch>", "set origin's HEAD")+" with the default branch")
	}
	b, err := gitx.HeadBranch(ctx, root)
	if err != nil || b == "" {
		return "", cgerr.New(cgerr.ExitUsage,
			"%s has no origin remote and its main worktree is not on a branch (detached HEAD), so there is no landing branch — "+
				"check out the branch sessions should land onto there, then re-run", session.Neutralise(root))
	}
	return checkLandingBranch(ctx, root, b, "the main worktree's HEAD",
		gitFix(root, "switch <branch>", "switch its main worktree")+" with the branch sessions should land onto")
}

// gitFix is the advice to run `git -C <root> <args>`: the command, with root
// shell-quoted, when root prints as it is, else what to do (what) and why no
// command is given.
func gitFix(root, args, what string) string {
	if !session.Printable(root) {
		return what + " (git " + args + " in the repository; its path holds characters cg doesn't print, shown as ?, so no command is given)"
	}
	return "run `git -C " + session.ShellWord(root) + " " + args + "`"
}

// checkLandingBranch refuses a landing branch read from the repository (from,
// for the message; fix, the command that repairs it) that isn't a plain
// branch name: the remote sets refs/remotes/origin/HEAD, and the name reaches
// git's and gh's argv.
func checkLandingBranch(ctx context.Context, root, b, from, fix string) (string, error) {
	if !plainBranchName(ctx, root, b) {
		return "", cgerr.New(cgerr.ExitUsage,
			"%s in %s names the branch %q, which is not a branch name cg accepts (a leading '-', or one `git check-ref-format --branch` changes) — "+
				"%s, then re-run", from, session.Neutralise(root), b, fix)
	}
	return b, nil
}

// CheckConfiguredLandingBranch refuses a worktree.landingBranch read from the
// .cg.json at root that isn't a plain branch name: that file can come with a
// clone of someone else's repository, and the name reaches git's and gh's argv.
func CheckConfiguredLandingBranch(ctx context.Context, root, b string) error {
	if plainBranchName(ctx, root, b) {
		return nil
	}
	return cgerr.New(cgerr.ExitUsage,
		"worktree.landingBranch in %s names the branch %q, which is not a branch name cg accepts (a leading '-', or one `git check-ref-format --branch` changes) — "+
			"set it to the branch sessions land onto, then re-run", session.Neutralise(filepath.Join(root, workspace.ConfigFile)), b)
}

// plainBranchName reports whether name is a branch name git accepts as is
// (`git check-ref-format --branch` prints it unchanged, so no `@{-1}`
// shorthand) and doesn't start with '-'.
func plainBranchName(ctx context.Context, dir, name string) bool {
	if name == "" || strings.HasPrefix(name, "-") {
		return false
	}
	// Raw: Run trims, and a name can begin or end with a Unicode space.
	out, err := gitx.RunRaw(ctx, dir, "check-ref-format", "--branch", name)
	return err == nil && string(out) == name+"\n"
}

// LinkedSlug returns the slug of dir's worktree when its top level is a linked
// worktree at "<root>--<slug>" (the session worktree naming) of the repository
// whose main worktree is root, and "" otherwise.
func LinkedSlug(ctx context.Context, root, dir string) string {
	top := gitx.ShowToplevel(ctx, dir)
	if top == "" {
		return ""
	}
	return slugOfPath(root, top)
}

// slugOfPath returns the slug when path is "<root>--<slug>" with a valid slug.
func slugOfPath(root, path string) string {
	rr, rp := resolve(root), resolve(path)
	if rr == rp {
		return ""
	}
	slug, ok := strings.CutPrefix(rp, rr+"--")
	if !ok || !ValidSlug(slug) {
		return ""
	}
	return slug
}

// ValidBranchName checks name as a branch for `cg worktree create --branch`:
// a name git accepts (`git check-ref-format --branch`, which must print it
// unchanged, so no `@{-1}` shorthand) other than the landing branch.
func ValidBranchName(ctx context.Context, dir, name, landingBranch string) error {
	if name == "" || strings.HasPrefix(name, "-") {
		return cgerr.New(cgerr.ExitUsage, "invalid branch name %q", name)
	}
	if !plainBranchName(ctx, dir, name) {
		return cgerr.New(cgerr.ExitUsage, "invalid branch name %q (git check-ref-format --branch refuses it)", name)
	}
	if name == landingBranch {
		return cgerr.New(cgerr.ExitUsage,
			"--branch %s is the landing branch; a session worktree needs a branch of its own", session.Neutralise(name))
	}
	return nil
}

// CheckedOutBranch returns the branch checked out in the worktree registered
// at path, or "" when no worktree is registered there or it is detached (the
// caller then derives the branch from the slug). The landing branch is a
// usage error: removing it would delete the branch sessions land onto.
func CheckedOutBranch(ctx context.Context, root, path, landingBranch string) (string, error) {
	trees, err := gitx.WorktreeList(ctx, root)
	if err != nil {
		return "", err
	}
	for _, wt := range trees {
		if resolve(wt.Path) != resolve(path) || wt.Detached {
			continue
		}
		if wt.Branch == landingBranch {
			return "", cgerr.New(cgerr.ExitUsage,
				"the worktree at %s is on the landing branch %s — refusing to remove it and delete that branch", session.Neutralise(path), session.Neutralise(landingBranch))
		}
		return wt.Branch, nil
	}
	return "", nil
}

package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/keptfiles"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
	"github.com/mnemcik/consigliere/internal/worktree"
)

var (
	worktreeCreateForce  bool
	worktreeCreateBranch string
	worktreeLandStrategy string
	worktreeRemoveForce  bool
	worktreeRemoveKeep   bool
	worktreeRemoveMerged string
	worktreeRemoveCheck  bool
	worktreeDiscard      []string
	worktreeRepo         string
	worktreeListSession  bool
)

func init() {
	worktreeCreateCmd.Flags().BoolVar(&worktreeCreateForce, "force", false,
		"reuse or attach even when the branch has unlanded commits")
	worktreeCreateCmd.Flags().StringVar(&worktreeCreateBranch, "branch", "",
		"outside a workspace only: the branch for the worktree instead of session/<slug> (not the landing branch)")
	worktreeLandCmd.Flags().StringVar(&worktreeLandStrategy, "strategy", "",
		"landing strategy: direct-to-main, pr or local (default: from .cg.json, else local when there is no origin remote, else direct-to-main in a workspace and pr outside one); cannot switch into or out of local")
	worktreeRemoveCmd.Flags().BoolVar(&worktreeRemoveForce, "force", false,
		"remove despite unlanded commits or a dirty working tree (discards both)")
	worktreeRemoveCmd.Flags().StringVar(&worktreeRemoveMerged, "merged-head", "",
		"full ID of the last commit of the branch's merged pull request; a branch at that commit counts as landed")
	worktreeRemoveCmd.Flags().BoolVar(&worktreeRemoveKeep, "keep-ignored", false,
		"move the worktree's ignored files into a holding folder before removing it, instead of deleting them")
	worktreeRemoveCmd.Flags().BoolVar(&worktreeRemoveCheck, "check-ignored", false,
		"refuse when an ignored file might matter: not recreatable, not the same in the main checkout and not named with --discard")
	worktreeRemoveCmd.Flags().StringArrayVar(&worktreeDiscard, "discard", nil,
		"with --check-ignored: an ignored path, as cg worktree ignored lists it, that may be deleted (repeatable)")
	for _, c := range []*cobra.Command{worktreeCreateCmd, worktreeRemoveCmd, worktreeListCmd, worktreeIgnoredCmd} {
		c.Flags().StringVar(&worktreeRepo, "repo", "",
			"act on the repository containing this path instead of the current directory's")
	}
	worktreeListCmd.Flags().BoolVar(&worktreeListSession, "session", false,
		"list the current session's recorded worktrees of external repositories instead")
	worktreeCmd.AddCommand(worktreeCreateCmd)
	worktreeCmd.AddCommand(worktreeLandCmd)
	worktreeCmd.AddCommand(worktreeRemoveCmd)
	worktreeCmd.AddCommand(worktreeListCmd)
	worktreeCmd.AddCommand(worktreeIgnoredCmd)
	rootCmd.AddCommand(worktreeCmd)
}

// worktreeTarget is what a `cg worktree` command acts on: the caller's cwd,
// the main worktree root of the repository, its effective worktree settings,
// and whether it is outside a workspace.
type worktreeTarget struct {
	cwd     string
	root    string
	w       workspace.WorktreeConfig
	outside bool
}

// worktreeRootConfig resolves the target of a `cg worktree` command: the
// repository containing repo when it is given (--repo), else the cwd's. Inside
// a workspace the settings come from the workspace's .cg.json, and
// LandingStrategy is resolved with worktree.EffectiveStrategy, so it is
// "local" when unset and the repository has no origin remote; that fallback is
// noted on logw when the repository does have some other remote, which will
// never be pushed to. Outside a workspace (worktree.ResolveRepo) the landing
// branch is origin's default branch, or the main worktree's branch without an
// origin, and the strategy is pr with an origin and local without one.
func worktreeRootConfig(ctx context.Context, logw io.Writer, repo string) (worktreeTarget, error) {
	cwd, r, err := worktreeRepoAt(ctx, repo)
	if err != nil {
		return worktreeTarget{}, err
	}
	configured := r.Configured
	if configured != "" && !workspace.ValidLandingStrategy(configured) {
		return worktreeTarget{}, cgerr.New(cgerr.ExitUsage,
			"unknown worktree.landingStrategy %q in %s (want %q, %q or %q)", configured, workspace.ConfigFile,
			workspace.StrategyDirectToMain, workspace.StrategyPR, workspace.StrategyLocal)
	}
	t := worktreeTarget{cwd: cwd, root: r.Root, w: r.Config.WorktreeSettings(), outside: r.Outside}
	t.w.LandingStrategy = r.Strategy
	if r.Outside {
		if t.w.LandingBranch, err = worktree.OutsideLandingBranch(ctx, r.Root); err != nil {
			return worktreeTarget{}, err
		}
		return t, nil
	}
	if err := worktree.CheckConfiguredLandingBranch(ctx, r.Root, t.w.LandingBranch); err != nil {
		return worktreeTarget{}, err
	}
	if configured == "" && t.w.LandingStrategy == workspace.StrategyLocal {
		if remotes, rerr := gitx.Run(ctx, r.Root, "remote"); rerr == nil && remotes != "" {
			_, _ = fmt.Fprintf(logw, "note: no origin remote, so sessions land locally; other remotes (%s) are not pushed to — set worktree.landingStrategy in %s to choose explicitly\n",
				session.Neutralise(strings.ReplaceAll(remotes, "\n", ", ")), workspace.ConfigFile)
		}
	}
	return t, nil
}

// worktreeRepoAt resolves the repository containing repo when it is given (--repo),
// else the one containing the current directory, which it returns too.
func worktreeRepoAt(ctx context.Context, repo string) (cwd string, r worktree.Repo, err error) {
	if cwd, err = os.Getwd(); err != nil {
		return "", r, err
	}
	start := cwd
	if repo != "" {
		if start, err = filepath.Abs(repo); err != nil {
			return "", r, cgerr.New(cgerr.ExitUsage, "--repo %s: %v", session.Neutralise(repo), err)
		}
	}
	if r, err = worktree.ResolveRepo(ctx, start); err != nil {
		if _, gerr := gitx.CommonRoot(ctx, start); gerr != nil {
			if repo != "" {
				return "", r, cgerr.New(cgerr.ExitUsage, "--repo %s is not inside a git repository: %v", session.Neutralise(repo), gerr)
			}
			return "", r, fmt.Errorf("not inside a git repository: %w", gerr)
		}
		return "", r, fmt.Errorf("error reading %s: %w", workspace.ConfigFile, err)
	}
	return cwd, r, nil
}

var worktreeCmd = &cobra.Command{
	Use:   "worktree",
	Short: "Manage per-session git worktrees",
	Long: `Manage the ephemeral per-session worktrees that keep parallel Claude Code
sessions from sharing a git index.

Each session works on a branch "<branchPrefix><slug>" (default prefix
"session/") in a sibling worktree directory "<workspace-root>--<slug>", and
lands its commits onto the landing branch (default "main").

In a repository outside a workspace (no .cg.json at its root, none found
walking up from the current directory or --repo within it) the landing branch
is origin's default branch (refs/remotes/origin/HEAD; unset is an error naming
git remote set-head origin --auto), or the main worktree's branch when there is
no origin, and land opens a pull request by default (pr; local without an
origin). --repo <path> lets create, remove, list and ignored act on such a
repository from any directory.`,
}

var worktreeCreateCmd = &cobra.Command{
	Use:   "create <slug>",
	Short: "Create or reuse a session worktree on an ephemeral branch",
	Long: `Create (or idempotently reuse) the worktree for <slug>.

Prints the worktree path to stdout on success so callers can:

    path=$(cg worktree create my-slug) && cd "$path"

Exits 2 when the target branch or worktree has unlanded commits; re-run with
--force to proceed as-is. A paused worktree or branch is reused without
--force: it carries a projects/*/resume.md left by /wrap pause that is not on
the landing branch, and its WIP commits are the pause, so they stay unlanded.
Exits 7 when origin cannot be reached or refuses the credentials: create fetches the landing branch first (not under the local
strategy, which has nothing to fetch).

In an external repository (not the session's workspace repository), the
worktree is recorded in the session's state file (repoWorktrees; see cg
worktree list --session), and a warning names any other live session of the
same workspace that records a worktree of that repository. Without a session
ID (CG_SESSION_ID, else CLAUDE_CODE_SESSION_ID) or a session workspace
(CG_WORKSPACE, else the current directory's; --repo lets create run from the
workspace), a note says the worktree isn't recorded.`,
	Args: cobra.ExactArgs(1),
	RunE: runWorktreeCreate,
}

func runWorktreeCreate(cmd *cobra.Command, args []string) error {
	// Past argument validation, errors are operational (git/workspace failures),
	// not usage mistakes — report them without dumping the command's help. Arg
	// validation runs before RunE, so `cobra.ExactArgs` errors still print usage.
	cmd.SilenceUsage = true
	pruneKeptFiles(cmd.ErrOrStderr())

	ctx := cmd.Context()
	t, err := worktreeRootConfig(ctx, cmd.ErrOrStderr(), worktreeRepo)
	if err != nil {
		return err
	}
	if worktreeCreateBranch != "" {
		if !t.outside {
			return cgerr.New(cgerr.ExitUsage,
				"--branch is only for repositories outside a workspace; a workspace's session branches are %s<slug> (worktree.branchPrefix in %s)",
				session.Neutralise(t.w.BranchPrefix), workspace.ConfigFile)
		}
		if err := worktree.ValidBranchName(ctx, t.root, worktreeCreateBranch, t.w.LandingBranch); err != nil {
			return err
		}
	}

	path, err := worktree.CreateOn(ctx, args[0], worktreeCreateBranch, worktree.Options{
		Root:          t.root,
		Prefix:        t.w.Root,
		BranchPrefix:  t.w.BranchPrefix,
		LandingBranch: t.w.LandingBranch,
		Local:         t.w.LandingStrategy == workspace.StrategyLocal,
		Force:         worktreeCreateForce,
	}, cmd.ErrOrStderr())
	if err != nil {
		return err
	}
	recordSessionWorktree(ctx, cmd.ErrOrStderr(), path)
	recordRepoWorktree(ctx, cmd.ErrOrStderr(), &t, path)

	_, _ = fmt.Fprintln(cmd.OutOrStdout(), path)
	return nil
}

// recordSessionWorktree records path as the worktree of the session named by
// CG_SESSION_ID or CLAUDE_CODE_SESSION_ID, in its state file under the session
// repo's badge root, so the session's extension commands write there from
// other directories (S35). It records only one of the session repo's linked
// worktrees: one created in another repo (an external repo the session works
// in) leaves the record unchanged. Without a valid session ID, or without a
// session repo root, nothing is recorded. A failure is a warning: the worktree
// itself is ready.
func recordSessionWorktree(ctx context.Context, errw io.Writer, path string) {
	id := resolveSessionID("")
	if !session.ValidSessionID(id) {
		return
	}
	badge, ok := sessionRepoBadge(ctx, path)
	if !ok {
		return
	}
	if err := session.SetWorktree(badge, id, recordPath(path)); err != nil {
		_, _ = fmt.Fprintf(errw, "warning: could not record the worktree for session %s: %v\n", id, err)
	}
}

// recordRepoWorktree records path, a worktree of the target repository t, in
// the "repoWorktrees" array of the session's state file under the session
// repo's badge root, when t is an external repo: another repository than the
// session repo's (a workspace other than the session's counts), or any
// repository when there is no session repo root. Before recording it
// warns, one line per session, about other live sessions of the same
// workspace that record a worktree of the same repository. Without a session
// ID or a session repo root it notes that the worktree isn't recorded. A
// failure is a warning: the worktree itself is ready.
func recordRepoWorktree(ctx context.Context, errw io.Writer, t *worktreeTarget, path string) {
	cwd, err := os.Getwd()
	if err != nil {
		_, _ = fmt.Fprintf(errw, "warning: the worktree is not recorded for the session: %v\n", err)
		return
	}
	badge, srr, cfg := sessionRoots(ctx, cwd)
	// The session repo, by either test recordSessionWorktree's side uses or
	// implies: a path one of them can't resolve is never taken for external.
	if srr != "" && (samePath(badge, t.root) || sessionRepoWorktree(ctx, srr, path)) {
		return // the session repo: recordSessionWorktree's
	}
	id := resolveSessionID("")
	repo := canonicalPath(t.root)
	if srr != "" {
		s := cfg.SessionSettings()
		holders, herr := session.RepoWorktreeHolders(badge, repo, session.ActiveOptions{
			Now:              time.Now(),
			ActiveWindow:     time.Duration(s.ActiveWindowMin) * time.Minute,
			DirtyWindow:      time.Duration(s.DirtyWindowMin) * time.Minute,
			ExcludeSessionID: id,
		})
		if herr != nil {
			_, _ = fmt.Fprintf(errw, "warning: could not read other sessions' worktrees: %v\n", herr)
		}
		for _, h := range holders {
			project := ""
			if h.Project != "" {
				project = " (project " + session.Neutralise(h.Project) + ")"
			}
			_, _ = fmt.Fprintf(errw, "warning: live session %s%s also has a worktree of %s: %s\n",
				h.SessionID, project, session.Neutralise(repo), session.Neutralise(strings.Join(h.Paths, ", ")))
		}
	}
	switch {
	case id == "":
		_, _ = fmt.Fprintln(errw, "note: the worktree is not recorded for the session: no session ID (CG_SESSION_ID or CLAUDE_CODE_SESSION_ID)")
		return
	case !session.ValidSessionID(id):
		_, _ = fmt.Fprintf(errw, "note: the worktree is not recorded for the session: invalid session ID %q\n", id)
		return
	case srr == "":
		_, _ = fmt.Fprintln(errw, "note: the worktree is not recorded for the session: no session workspace (CG_WORKSPACE, or run from the workspace with --repo)")
		return
	}
	branch, _ := gitx.SymbolicRefShort(ctx, path) // "" when detached
	if err := session.AddRepoWorktree(badge, id, session.RepoWorktree{Repo: repo, Path: recordPath(path), Branch: branch}); err != nil {
		_, _ = fmt.Fprintf(errw, "warning: could not record the worktree for session %s: %v\n", id, err)
	}
}

// landStrategy picks the strategy for `cg worktree land`: the --strategy flag
// when given, else the workspace's resolved strategy. The flag may not switch
// into or out of local: create, remove and list resolve the strategy from the
// workspace alone, so a land with a different mode would leave them judging
// landed work against the wrong reference (a local land on a workspace with an
// origin moves main without pushing it, and reads as unlanded afterwards).
func landStrategy(flag, resolved string) (string, error) {
	if flag == "" {
		return resolved, nil
	}
	if (flag == workspace.StrategyLocal) != (resolved == workspace.StrategyLocal) {
		return "", cgerr.New(cgerr.ExitUsage,
			"--strategy %s does not match this workspace, which lands with %q; set worktree.landingStrategy in %s to change how it lands",
			session.Neutralise(flag), resolved, workspace.ConfigFile)
	}
	return flag, nil
}

var worktreeLandCmd = &cobra.Command{
	Use:   "land [<sha>]",
	Short: "Land the session worktree's commits onto the landing branch",
	Long: `Land the current session worktree's HEAD onto the landing branch (default
"main"), run from inside the worktree.

direct-to-main (default in a workspace): pushes HEAD → origin/<landingBranch>; on a non-ff
rejection it rebases onto the landing branch and retries. A rebase conflict
leaves the rebase in progress and exits 3. Prints the landed SHA on success.
If the remote becomes unreachable after the push succeeded, the land still
exits 0 but warns "push succeeded; could not verify" on stderr with the command
that confirms it, and prints a second stdout line, "unverified", after the SHA.

pr (default outside a workspace): pushes the session branch and opens a pull
request via 'gh'; prints the PR URL. Outside a workspace a worktree at
<repo>--<slug> may be on any branch but the landing branch (create --branch).

local (no remote): rebases onto the local landing branch if needed and
fast-forwards it to HEAD, together with the worktree that has it checked out
(usually the main one). If that checkout cannot fast-forward — a file in the
way, or a rebase in progress — the land fails with exit 6. This is the default
when .cg.json sets no strategy and the repository has no origin remote.

Refuses (exit 2) while HEAD carries a /wrap pause cursor (a
projects/*/resume.md that is not on the landing branch): landing it would mark
the project paused from every checkout. The session that resumed the project
deletes it and commits the deletion (git rm -f) before landing.

When projects or areas were renamed on the landing branch (cg migrate names
--apply) and this branch is from before that, its commits get the new names as
part of the rebase, before the first push. That is refused (exit 2) while
tracked files have uncommitted changes or a file git doesn't track is where a
renamed one goes. git rebase --abort goes back from a conflict.

Normally run with NO arguments. The optional argument is a commit SHA — NOT a
slug (unlike 'worktree create <slug>' / 'remove <slug>'). When given, it asserts
that commit is reachable from HEAD before landing. As a convenience, passing
this worktree's own slug (or 'session/<slug>') is tolerated and lands HEAD.

Exit codes: 1 usage, 2 pause cursor on HEAD or files in the way of new names, 3 rebase conflict, 4 push (or local move) failed after
retries, 5 assertion failed, 6 landing checkout blocked (local), 7 remote
unreachable or credentials refused.`,
	Args: cobra.MaximumNArgs(1),
	RunE: runWorktreeLand,
}

func runWorktreeLand(cmd *cobra.Command, args []string) error {
	// Past arg validation, failures are operational — don't dump usage.
	cmd.SilenceUsage = true

	// They would change which files git finds for the paths cg asks about.
	if err := gitx.ClearPathspecs(); err != nil {
		return err
	}
	ctx := cmd.Context()
	// The land runs from inside the session worktree (cwd); config lives in the
	// main workspace root (the shared common dir's parent).
	t, err := worktreeRootConfig(ctx, cmd.ErrOrStderr(), "")
	if err != nil {
		return err
	}

	strategy, err := landStrategy(worktreeLandStrategy, t.w.LandingStrategy)
	if err != nil {
		return err
	}
	var targetSHA string
	if len(args) == 1 {
		targetSHA = args[0]
	}

	res, err := worktree.Land(ctx, &worktree.LandOptions{
		WorktreeDir:   t.cwd,
		BranchPrefix:  t.w.BranchPrefix,
		LandingBranch: t.w.LandingBranch,
		Strategy:      strategy,
		TargetSHA:     targetSHA,
		AnyBranch:     t.outside,
		Names:         landNames(ctx, t.cwd),
	}, cmd.ErrOrStderr())
	if err != nil {
		return err
	}

	writeLandResult(cmd.OutOrStdout(), res)
	return nil
}

// landNames is what a land needs to bring a branch's commits to the new names of
// projects and areas, or nil when cwd isn't in a workspace.
func landNames(ctx context.Context, cwd string) *worktree.NamesOptions {
	top := gitx.ShowToplevel(ctx, cwd)
	if top == "" {
		return nil
	}
	root := top
	cfg, err := workspace.Detect(top)
	if err == nil && cfg == nil {
		// A workspace in a folder of its repository. git has resolved the links in
		// its path.
		if cwd, err = filepath.EvalSymlinks(cwd); err != nil {
			return nil
		}
		if root, _, err = workspace.FindRoot(cwd); err != nil || root == "" {
			return nil
		}
		if rel, rerr := filepath.Rel(top, root); rerr != nil || !filepath.IsLocal(rel) {
			return nil
		}
		cfg, err = workspace.Detect(root)
	}
	if err != nil || cfg == nil {
		return nil
	}
	return &worktree.NamesOptions{Root: root, Indexes: cfg.Indexes, ParseIndex: parseNameRows}
}

// writeLandResult prints what a land produced on stdout: the PR URL for the
// pr strategy, else the landed SHA. A push that succeeded but could not be
// verified adds a second line, "unverified", so a script can tell it from a
// verified land without reading the warning on stderr; the SHA stays the
// first line.
func writeLandResult(w io.Writer, res worktree.LandResult) {
	out := res.SHA
	if res.Strategy == workspace.StrategyPR {
		// gh's output: neutralised like every other value cg prints.
		out = session.Neutralise(res.PRURL)
	}
	_, _ = fmt.Fprintln(w, out)
	if res.Unverified {
		_, _ = fmt.Fprintln(w, "unverified")
	}
}

var worktreeRemoveCmd = &cobra.Command{
	Use:   "remove <slug>",
	Short: "Remove a session worktree and delete its branch",
	Long: `Remove the worktree for <slug> and delete its local branch.

Refuses (exit 2) in two independent cases, both of which --force overrides:

  * unlanded commits — the branch has commits not on the landing branch;
    --force discards them.
  * a dirty working tree — the worktree contains modified, staged or
    untracked files; --force deletes them.

Both list what they found before exiting. It also refuses when git can't read
the branch, and when the branch changes during the removal. It never removes the
landing branch, and nothing at all when it can't read a local one; --force
doesn't override that.

A branch has landed when its last commit is on the landing branch, or when
every file it changed is on the landing branch now exactly as the branch has
it, as right after a squash or rebase merge. cg can't tell when the landing
branch has changed one of those files since, when the merge combined a file
with someone else's change to it, or in a shallow clone. For those, check that
the branch's pull request is merged into the landing branch, and pass its last
commit: with --merged-head <commit>, a branch at exactly that commit counts as
landed. That doesn't skip the check for a dirty working tree.

The dirty check is cg's own, not a relay of git's: git worktree remove
honours status.showUntrackedFiles, so with that set to "no" it deletes an
untracked-only worktree silently. cg always looks for untracked files.

A successful unforced removal is therefore positive evidence that the
worktree was both landed and clean. "Landed" alone is not sufficient
grounds to remove a worktree, and this command does not treat it as such.

Ignored files (git's ignore rules) don't make a worktree dirty, and the
removal deletes them. It prints their paths right before.

With --check-ignored it refuses (exit 2) instead of deleting an ignored file
that might matter. After the checks above, and right before deleting, it
refuses in this order, also with --force:

  * the worktree is locked
  * it has a submodule with files, whose ignored files git doesn't list
  * a --discard isn't one of the paths cg worktree ignored lists
  * an ignored path is undecided (see cg worktree ignored --help) and no
    --discard names it; it lists all of these

--discard <path> says that one listed path may go, a folder with everything in
it. Repeat it for each path.

With --keep-ignored it moves the ignored files first, after every check for
unlanded and uncommitted work has passed, into a new holding folder, keeping their paths
relative to the worktree root (an ignored directory moves as a whole), and
prints the folder and the paths it kept:

  <config root>/kept-worktree-files/<UTC time>-<repo folder name>--<slug>/

where the config root is $XDG_CONFIG_HOME/consigliere, else
~/.config/consigliere. With nothing ignored it creates no folder. When a
path can't be renamed (another filesystem or volume), it is copied
and the original deleted after the copy completed. When a path can't be
kept, no home directory is found, or the folder would be inside the
worktree, the removal stops (exit 2) before the worktree is deleted, naming
the path; what was already kept stays in the folder. Ignored files inside
submodules aren't kept. When git then refuses to delete the worktree (a
locked one), or the branch changed meanwhile, the kept paths move back.

Every cg worktree create and remove run deletes the holding folders whose
name's time is more than 14 days old. A failure there is a warning.

Will not run from inside the worktree being removed.

Exits 7 when origin cannot be reached or refuses the credentials: remove
fetches the landing branch to judge what is landed, with or without --force
(not under the local strategy, which has nothing to fetch).`,
	Args: cobra.ExactArgs(1),
	RunE: runWorktreeRemove,
}

func runWorktreeRemove(cmd *cobra.Command, args []string) error {
	cmd.SilenceUsage = true
	if cmd.Flags().Changed("merged-head") && !worktree.ValidObjectID(worktreeRemoveMerged) {
		return cgerr.New(cgerr.ExitUsage, "--merged-head needs a full commit ID (40 or 64 lowercase hex digits), not %q",
			session.Neutralise(worktreeRemoveMerged))
	}
	switch {
	case worktreeRemoveCheck && worktreeRemoveKeep:
		return cgerr.New(cgerr.ExitUsage, "--check-ignored and --keep-ignored are mutually exclusive")
	case len(worktreeDiscard) > 0 && !worktreeRemoveCheck:
		return cgerr.New(cgerr.ExitUsage, "--discard needs --check-ignored")
	}
	if worktreeRemoveCheck { // the same repository as for cg worktree ignored
		if err := gitx.ClearRepoLocation(cmd.Context()); err != nil {
			return err
		}
	}
	pruneKeptFiles(cmd.ErrOrStderr())

	ctx := cmd.Context()
	t, err := worktreeRootConfig(ctx, cmd.ErrOrStderr(), worktreeRepo)
	if err != nil {
		return err
	}
	root := t.root

	opts := worktree.RemoveOptions{
		Options: worktree.Options{
			Root:          root,
			Prefix:        t.w.Root,
			BranchPrefix:  t.w.BranchPrefix,
			LandingBranch: t.w.LandingBranch,
			Local:         t.w.LandingStrategy == workspace.StrategyLocal,
			Force:         worktreeRemoveForce,
		},
		MergedHead:   worktreeRemoveMerged,
		CheckIgnored: worktreeRemoveCheck,
		Discard:      worktreeDiscard,
	}
	if worktreeRemoveKeep {
		opts.Before = func(path string) (func() error, error) {
			return keepIgnored(ctx, cmd.OutOrStdout(), cmd.ErrOrStderr(), path, filepath.Base(root), args[0])
		}
	}
	if t.outside && worktree.ValidSlug(args[0]) {
		// The branch is the one checked out at <repo>--<slug>, whatever its
		// name (--branch, Q4); with no worktree there, session/<slug>.
		if opts.Branch, err = worktree.CheckedOutBranch(ctx, root, opts.Path(args[0]), opts.LandingBranch); err != nil {
			return err
		}
	}
	path := recordPath(opts.Path(args[0]))
	err = worktree.RemoveWith(ctx, args[0], &opts, cmd.ErrOrStderr())
	if !worktree.WorktreeGone(err) {
		return err
	}
	// Every session's record of this worktree goes with it (S37), so a
	// worktree created at the same path later isn't taken for theirs.
	// Records live under the badge root of the repo the worktree belongs to
	// (root, from worktreeRootConfig: other sessions of that workspace) and of
	// the session repo running this; a worktree of another repo matches none
	// of the latter's records.
	for _, badge := range uniqueRoots(root, sessionBadgeRoot(ctx)) {
		if err := session.ClearWorktreeAll(badge, path); err != nil {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not clear worktree records of %s: %v\n", session.Neutralise(path), err)
		}
		if err := session.ClearRepoWorktreeAll(badge, path); err != nil {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: could not clear external worktree records of %s: %v\n", session.Neutralise(path), err)
		}
	}
	return err
}

// keptFilesRoot is keptfiles.Root; tests point it at a temporary directory so
// they never touch the developer's own config root.
var keptFilesRoot = keptfiles.Root

// pruneKeptFiles deletes the holding folders of --keep-ignored past their
// retention. It is best effort: with no config root it does nothing, and a
// failure is a warning.
func pruneKeptFiles(errw io.Writer) {
	root, err := keptFilesRoot()
	if err != nil {
		return
	}
	if err := keptfiles.Prune(root, time.Now()); err != nil {
		_, _ = fmt.Fprintf(errw, "warning: could not delete expired kept worktree files: %s\n", session.Neutralise(err.Error()))
	}
}

// keptNow is the time a holding folder is named for; tests fix it.
var keptNow = time.Now

// keepIgnored moves the ignored paths of the worktree at path into a new
// holding folder named for repoName and slug, and prints the folder and the
// paths it kept on w. With nothing ignored it does nothing. Any path it
// can't keep, or no config root, refuses the removal (ExitDirty) after
// printing what it already kept. The undo it returns moves the kept paths
// back, for a removal git then refuses; it reports on errw.
func keepIgnored(ctx context.Context, w, errw io.Writer, path, repoName, slug string) (undo func() error, err error) {
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil // a registered worktree whose directory is gone holds nothing
	}
	paths, err := gitx.IgnoredPaths(ctx, path)
	if err != nil {
		return nil, cgerr.New(cgerr.ExitDirty, "could not list the ignored files of worktree %s, so they can't be kept: %v", path, err)
	}
	if len(paths) == 0 {
		return nil, nil
	}
	root, err := keptFilesRoot()
	if err != nil {
		return nil, cgerr.New(cgerr.ExitDirty, "could not keep the ignored files of worktree %s: %v", path, err)
	}
	if inside, err := keptfiles.Inside(root, path); err != nil || inside {
		if err == nil {
			err = fmt.Errorf("the holding folder root %s is inside the worktree, which the removal deletes", root)
		}
		return nil, cgerr.New(cgerr.ExitDirty, "could not keep the ignored files of worktree %s: %v", path, err)
	}
	at := keptNow()
	dst := filepath.Join(root, keptfiles.FolderName(at, repoName, slug))
	_, existed := os.Lstat(dst)
	kept, keepErr := keptfiles.Keep(path, dst, paths)
	if len(kept) > 0 || keepErr == nil {
		_, _ = fmt.Fprintf(w, "kept ignored files in %s:\n", session.Neutralise(dst))
		for _, p := range kept {
			_, _ = fmt.Fprintf(w, "  %s\n", session.Neutralise(p))
		}
	}
	if keepErr != nil {
		if _, err := os.Stat(dst); len(kept) == 0 && err == nil && existed != nil {
			_, _ = fmt.Fprintf(w, "kept nothing; holding folder %s\n", session.Neutralise(dst))
		}
		return nil, cgerr.New(cgerr.ExitDirty, "%v; the worktree was not removed", keepErr)
	}
	return func() error {
		if err := keptfiles.Restore(dst, path, kept); err != nil {
			return fmt.Errorf("the kept ignored files not moved back stay in %s, which a cg worktree create or remove after %s deletes: %w",
				dst, at.Add(keptfiles.Retention).UTC().Format(time.RFC3339), err)
		}
		_, _ = fmt.Fprintf(errw, "moved the kept ignored files back into %s\n", session.Neutralise(path))
		return nil
	}, nil
}

// uniqueRoots returns the non-empty roots, each directory once.
func uniqueRoots(roots ...string) []string {
	var out []string
	for _, r := range roots {
		if r == "" || slices.ContainsFunc(out, func(o string) bool { return samePath(o, r) }) {
			continue
		}
		out = append(out, r)
	}
	return out
}

// sessionBadgeRoot is the badge root of the session repo root (the main
// checkout of its repository), or "" when there is no session repo root.
func sessionBadgeRoot(ctx context.Context) string {
	cwd, err := os.Getwd()
	if err != nil {
		return ""
	}
	badge, _, _ := sessionRoots(ctx, cwd)
	return badge
}

// sessionRepoBadge returns the session repo's badge root when path is one of
// the session repo's linked worktrees (S35).
func sessionRepoBadge(ctx context.Context, path string) (string, bool) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", false
	}
	badge, srr, _ := sessionRoots(ctx, cwd)
	if srr == "" || badge == "" || !sessionRepoWorktree(ctx, srr, path) {
		return "", false
	}
	return badge, true
}

// recordPath is the spelling of a worktree path cg records: its parent
// directory with symlinks resolved, then its own name. The parent exists
// even after the worktree itself is gone, so create and remove agree.
func recordPath(p string) string {
	return filepath.Join(canonicalPath(filepath.Dir(p)), filepath.Base(p))
}

var worktreeListCmd = &cobra.Command{
	Use:   "list",
	Short: "List worktrees, annotating session worktrees",
	Long: `List every worktree of the repository. Session worktrees (branch with the
configured prefix, or outside a workspace a linked worktree at <repo>--<slug>)
are annotated with their slug and how many commits they are ahead of the local
landing ref (no network access; "?" when unknown).

--session lists instead the worktrees of external repositories that cg
worktree create recorded for the current session (columns REPO, BRANCH, PATH;
a detached worktree's branch is "-"), from any directory: the session ID comes
from CG_SESSION_ID, else CLAUDE_CODE_SESSION_ID, and its state file from the
session's workspace (CG_WORKSPACE, else the current directory's). It prints
nothing when there are none or no session is known. --session can't be
combined with --repo.`,
	Args: cobra.NoArgs,
	RunE: runWorktreeList,
}

func runWorktreeList(cmd *cobra.Command, args []string) error {
	cmd.SilenceUsage = true

	ctx := cmd.Context()
	if worktreeListSession {
		if worktreeRepo != "" {
			return cgerr.New(cgerr.ExitUsage, "--session and --repo are mutually exclusive")
		}
		return listSessionRepoWorktrees(ctx, cmd.OutOrStdout())
	}
	t, err := worktreeRootConfig(ctx, cmd.ErrOrStderr(), worktreeRepo)
	if err != nil {
		return err
	}

	list := worktree.List
	if t.outside {
		list = worktree.ListOutside
	}
	entries, err := list(ctx, worktree.Options{
		Root:          t.root,
		Prefix:        t.w.Root,
		BranchPrefix:  t.w.BranchPrefix,
		LandingBranch: t.w.LandingBranch,
		Local:         t.w.LandingStrategy == workspace.StrategyLocal,
	})
	if err != nil {
		return err
	}

	tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "SLUG\tAHEAD\tBRANCH\tPATH")
	for _, e := range entries {
		slug := e.Slug
		if slug == "" {
			slug = "-"
		}
		branch := e.Branch
		if e.Detached {
			branch = "(detached)"
		}
		ahead := "-"
		if e.IsSession() {
			if e.Ahead < 0 {
				ahead = "?"
			} else {
				ahead = fmt.Sprintf("%d", e.Ahead)
			}
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", session.Neutralise(slug), ahead, session.Neutralise(branch), session.Neutralise(e.Path))
	}
	return tw.Flush()
}

var worktreeIgnoredCmd = &cobra.Command{
	Use:   "ignored <slug>",
	Short: "List a worktree's ignored files and whether they can go",
	Long: `List the ignored files of the worktree for <slug>, one path per line with
tabs between the class, the path and a detail. It changes nothing and works
from any directory, also inside that worktree. With no ignored file it prints
nothing. A folder that holds only ignored files is one path. A .git entry below
the worktree's root is listed too, because git never reports one; an untracked
folder that is a repository of its own is listed as a whole. When cg
can't read a folder that isn't in the list, the command fails.

The classes:

  identical    the same path in the main checkout has the same content (a link:
               the same target)
  recreatable  a node_modules folder beside a package.json, a __pycache__
               folder, a folder with a valid CACHEDIR.TAG file, a .DS_Store
               file
  undecided    everything else, also what cg can't read or compare

The name or tag of a folder that has a .git entry, or is inside a .git folder,
doesn't count. A folder that isn't recreatable by its name or tag is undecided
as soon as something in it is; its detail names up to five of those entries.
Names such as build, dist or tmp decide nothing.

cg worktree remove --check-ignored refuses to delete an undecided path unless
--discard names it. It also refuses a locked worktree and one with a submodule;
notes on stderr say when that is so.

Exits 1 when there is no worktree for <slug>.`,
	Args: cobra.ExactArgs(1),
	RunE: runWorktreeIgnored,
}

func runWorktreeIgnored(cmd *cobra.Command, args []string) error {
	cmd.SilenceUsage = true
	// A GIT_DIR of the caller's would name another repository than --repo or the
	// current directory does.
	if err := gitx.ClearRepoLocation(cmd.Context()); err != nil {
		return err
	}
	_, r, err := worktreeRepoAt(cmd.Context(), worktreeRepo)
	if err != nil {
		return err
	}
	report, err := worktree.Ignored(cmd.Context(), args[0], worktree.Options{Root: r.Root, Prefix: r.Config.WorktreeSettings().Root})
	if err != nil {
		return err
	}
	// A list that can't be written completely must not look complete.
	for i := range report.Paths {
		if _, err := fmt.Fprintln(cmd.OutOrStdout(), report.Paths[i].Line()); err != nil {
			return err
		}
	}
	if report.Locked {
		if _, err := fmt.Fprintln(cmd.ErrOrStderr(), "note: the worktree is locked, so cg worktree remove --check-ignored refuses it"); err != nil {
			return err
		}
	}
	if report.Submodule != "" {
		if _, err := fmt.Fprintf(cmd.ErrOrStderr(), "note: git doesn't list ignored files in submodules, so cg worktree remove --check-ignored refuses the worktree: %s\n",
			session.Neutralise(report.Submodule)); err != nil {
			return err
		}
	}
	return nil
}

// listSessionRepoWorktrees prints the current session's recorded worktrees of
// external repositories (cg worktree list --session): nothing when no session
// ID or session repo root is known, or the session records none.
func listSessionRepoWorktrees(ctx context.Context, w io.Writer) error {
	id := resolveSessionID("")
	if !session.ValidSessionID(id) {
		return nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	badge, _, _ := sessionRoots(ctx, cwd)
	if badge == "" {
		return nil
	}
	c, err := session.ReadContext(badge, id)
	if err != nil {
		return err
	}
	if c == nil || len(c.RepoWorktrees) == 0 {
		return nil
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "REPO\tBRANCH\tPATH")
	for _, e := range c.RepoWorktrees {
		branch := e.Branch
		if branch == "" {
			branch = "-"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", session.Neutralise(e.Repo), session.Neutralise(branch), session.Neutralise(e.Path))
	}
	return tw.Flush()
}

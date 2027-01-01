package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/namecheck"
	"github.com/mnemcik/consigliere/internal/rename"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
	"github.com/mnemcik/consigliere/internal/worktree"
)

// worktreeListTimeout bounds the git calls that list the workspace's
// worktrees. The command runs on demand, so it can wait longer than a hook.
const worktreeListTimeout = 5 * time.Second

// migrateNamesCommand is how messages name the command that renames.
const migrateNamesCommand = "cg migrate names --apply"

// misplacedNamesApply refuses --apply in front of names. cobra gives a flag to
// the subcommand wherever it stands, but in front it reads as the --apply of
// cg migrate, which converts other files.
func misplacedNamesApply(args []string) error {
	if c, _, err := rootCmd.Find(args); err != nil || c != migrateNamesCmd {
		return nil //nolint:nilerr // cobra reports it
	}
	for _, a := range args {
		if a == migrateNamesCmd.Name() {
			return nil
		}
		if a == "--apply" || strings.HasPrefix(a, "--apply=") {
			return fmt.Errorf("--apply goes after names: %s", migrateNamesCommand)
		}
	}
	return nil
}

// migrateNamesBranch is, after the branch prefix, the branch of the pull
// request that --apply opens where the workspace lands through pull requests.
const migrateNamesBranch = "cg-rename-names"

var (
	migrateNamesApply bool
	migrateNamesNames []string
)

func init() {
	migrateNamesCmd.Flags().BoolVar(&migrateNamesApply, "apply", false, "rename what has a proposed name, and land it")
	migrateNamesCmd.Flags().StringArrayVar(&migrateNamesNames, "name", nil,
		"with --apply: the new name of one item, as <ID>=<new name> (repeatable)")
	migrateCmd.AddCommand(migrateNamesCmd)
}

var migrateNamesCmd = &cobra.Command{
	Use:   "names",
	Short: "List or rename project folders and area files whose names cg's next major version refuses",
	Long: `List every project folder (projects/<name>/) and area file (areas/<name>.md)
whose name isn't a valid name, in every worktree of the workspace. For each it
prints what breaks the rule, a proposed name, the worktrees that hold it and
the lines that use the name: rows of the project and areas indexes, areas:
fields, Markdown links, links in HTML tags, and project keys in the share
block of .cg.json.

The rule: ` + session.NameRule + `.

This version of cg still accepts other names. The next major version refuses
to claim them (cg session set-context), so rename them first. Without --apply
the command changes nothing.

With --apply it renames every item on the landing branch that has a proposed
name, rewrites what refers to it, records the renames in ` + session.RenamesFile + ` and
lands all of it as one commit, the way the workspace lands: on the local
landing branch, pushed, or as a pull request. It works on git's objects, so no
worktree is needed, and git's commit hooks don't run. When a step before landing
fails, nothing has changed. An item without a proposed name stays, unless you
give it one with --name and the ID the list shows for it:

    cg migrate names --apply --name p-3f2a=my-project

Besides the uses the list shows, --apply rewrites the Areas column of the ideas
backlog, wiki links, and paths written out in Markdown (projects/<name>). The
name in ordinary text stays, and the output says where. More in
` + session.RenameDocs + `

The list exits 0 whether or not it finds any. --apply exits 0 also when an item
is left, 1 when it can't be done, and with the codes of cg worktree land when
landing fails: 4 push (or local move) failed or another run took too long, 5
the push couldn't be confirmed, 6 landing checkout blocked (local) or files in
the way of the rename, 7 remote unreachable or credentials refused.`,
	Args: cobra.NoArgs,
	RunE: runMigrateNames,
}

func runMigrateNames(cmd *cobra.Command, _ []string) error {
	cmd.SilenceUsage = true
	// As in a git alias or hook: git's variables would answer for another folder
	// than the one the command runs in.
	if err := errors.Join(gitx.ClearRepoLocation(cmd.Context()), gitx.ClearPathspecs()); err != nil {
		return err
	}
	root, err := workspaceRoot(cmd)
	if err != nil {
		return err
	}
	if migrateNamesApply {
		return applyNames(cmd, root)
	}
	cfg, err := workspaceConfig(root)
	if err != nil {
		return err
	}
	if len(migrateNamesNames) > 0 {
		return errors.New("--name works only together with --apply")
	}
	checkouts, listErr := session.CheckoutsWithin(cmd.Context(), root, worktreeListTimeout)
	partial := listErr != nil && underGit(root)
	if partial {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: the workspace's other worktrees couldn't be listed (%s), so only %s was checked\n",
			session.Quote(listErr.Error()), session.QuotePath(root))
	}
	res := namecheck.Find(&namecheck.Options{Checkouts: checkouts, Indexes: cfg.Indexes, ParseIndex: parseNameRows,
		Tip: landingTip(cmd.Context(), root, cfg)})
	printNames(cmd.OutOrStdout(), res, partial)
	return nil
}

// workspaceConfig reads the config of the workspace at root, which has to have one.
func workspaceConfig(root string) (*workspace.Config, error) {
	cfg, err := workspace.Detect(root)
	if err == nil && cfg == nil {
		err = fmt.Errorf("%s is not a Consigliere workspace (no .cg.json)", session.QuotePath(root))
	}
	return cfg, err
}

// landingTip reads what the landing branch holds, as git has it here. It is
// nil when that can't be read: then the list covers the checkouts alone.
func landingTip(ctx context.Context, root string, cfg *workspace.Config) *namecheck.Tip {
	if !underGit(root) {
		return nil
	}
	l, err := namesLander(ctx, io.Discard, root, cfg)
	if err != nil {
		return nil
	}
	commit, err := l.LocalTip(ctx)
	if err != nil || commit == "" {
		return nil
	}
	t, err := rename.ReadTree(ctx, root, commit)
	if err != nil {
		return nil
	}
	items, err := t.Items(ctx)
	if err != nil {
		return nil
	}
	return items.Tip(l.Label())
}

// nameLander lands the commit of a rename, as rename.Lander.
type nameLander struct {
	worktree.CommitLander
	// unsure is set when landing ended without knowing whether the commit landed.
	unsure bool
}

func namesLander(ctx context.Context, logw io.Writer, root string, cfg *workspace.Config) (*nameLander, error) {
	l, err := commitLander(ctx, logw, root, cfg)
	if err != nil {
		return nil, err
	}
	l.Branch, l.Command = l.Branch+migrateNamesBranch, migrateNamesCommand
	return &nameLander{CommitLander: *l}, nil
}

// commitLander lands as the workspace at root does, whose config is cfg. Its
// Branch is only the prefix that the workspace's branches have.
func commitLander(ctx context.Context, logw io.Writer, root string, cfg *workspace.Config) (*worktree.CommitLander, error) {
	top, topCfg, err := topSettings(ctx, root)
	if err != nil {
		return nil, err
	}
	var w workspace.WorktreeConfig
	if topCfg == nil {
		w = cfg.WorktreeSettings()
		configured := cfg.ConfiguredLandingStrategy()
		if configured != "" && !workspace.ValidLandingStrategy(configured) {
			return nil, cgerr.New(cgerr.ExitUsage, "unknown worktree.landingStrategy %s in %s", session.Quote(configured), workspace.ConfigFile)
		}
		w.LandingStrategy = worktree.EffectiveStrategy(ctx, root, configured)
		if err := worktree.CheckConfiguredLandingBranch(ctx, root, w.LandingBranch); err != nil {
			return nil, err
		}
	} else if w, err = landingSettings(ctx, logw, top, topCfg); err != nil {
		return nil, err
	}
	return &worktree.CommitLander{
		Dir: root, Strategy: w.LandingStrategy, LandingBranch: w.LandingBranch, Branch: w.BranchPrefix, Log: logw,
	}, nil
}

// topSettings returns the top of the main checkout and the config there, by
// which a workspace lands, as a session's branch does. The config is nil when
// the workspace lands by its own settings: a workspace in a folder of its
// repository isn't there, nor is one whose main checkout is on a branch without
// it. Without a main checkout, or when it can't be confirmed, that top is another
// folder. When the .cg.json there can't be read, nobody knows how to land, and
// that is an error. The caller uses the config returned here: read again, the
// file can be another one.
func topSettings(ctx context.Context, root string) (string, *workspace.Config, error) {
	prefix, err := gitx.Run(ctx, root, "rev-parse", "--show-prefix")
	if err != nil {
		return "", nil, err
	}
	list, err := gitx.WorktreeList(ctx, root)
	if err != nil {
		return "", nil, err
	}
	if prefix != "" || len(list) == 0 || list[0].Bare || rename.CheckMainCheckout(ctx, root) != nil {
		return "", nil, nil
	}
	top := list[0].Path
	cfg, err := workspace.Inspect(top)
	if workspace.Unreadable(err) {
		return "", nil, fmt.Errorf("reading %s: %w", session.QuotePath(filepath.Join(top, workspace.ConfigFile)), err)
	}
	return top, cfg, nil // nil when it has none, or another type's
}

func (l *nameLander) Land(ctx context.Context, commit, parent, title, body string) (rename.Landed, error) {
	res, err := l.CommitLander.Land(ctx, commit, parent, title, body)
	l.unsure = worktree.MayHaveLanded(ctx, err)
	if errors.Is(err, worktree.ErrMoved) {
		err = rename.ErrMoved
	}
	return rename.Landed{SHA: res.SHA, PRURL: res.PRURL, Unverified: res.Unverified}, err
}

func applyNames(cmd *cobra.Command, root string) error {
	ctx := cmd.Context()
	names := make([]rename.Named, 0, len(migrateNamesNames))
	for _, v := range migrateNamesNames {
		id, name, ok := strings.Cut(v, "=")
		if !ok {
			return fmt.Errorf("--name %s: want <ID>=<new name>", session.Quote(v))
		}
		names = append(names, rename.Named{ID: id, New: name})
	}
	o, release, err := beginNames(ctx, cmd.ErrOrStderr(), root)
	if err != nil {
		return err
	}
	defer release()
	o.Names = names
	rep, err := rename.Apply(ctx, o)
	if err != nil {
		return ownCode(err)
	}
	printRenamed(cmd.OutOrStdout(), rep)
	return nil
}

// beginNames takes the lock for a run that renames the workspace at root, then
// reads what the run goes by and checks that it can rename here. The wait for the
// lock can be long, so nothing that was read before it is used (#508).
func beginNames(ctx context.Context, logw io.Writer, root string) (o *rename.ApplyOptions, release func(), err error) {
	if !underGit(root) { // without git there is no lock
		return nil, nil, fmt.Errorf("this workspace isn't in git, so there would be no way back, and nothing was changed. "+
			"The steps to rename by hand: %s", session.RenameDocs)
	}
	at := realPath(root)
	release, err = worktree.AcquireRenameLock(ctx, at, logw)
	if realPath(root) != at { // a link that changed, also when there is no lock: root is another folder now
		if err == nil {
			release()
		}
		return nil, nil, namesMovedError{movedError(root)}
	}
	if err != nil {
		return nil, nil, ownCode(err)
	}
	if o, err = lockedNames(ctx, logw, root); err != nil {
		release()
		return nil, nil, err
	}
	return o, release, nil
}

// namesMovedError is beginNames' error when root leads to another folder after the wait.
type namesMovedError struct{ error }

// lockedNames is the part of beginNames that needs the lock.
func lockedNames(ctx context.Context, logw io.Writer, root string) (*rename.ApplyOptions, error) {
	cfg, err := workspaceConfig(root)
	if err != nil {
		return nil, err
	}
	if !gitx.CommitishExists(ctx, root, "HEAD") {
		return nil, fmt.Errorf("this workspace has no commit yet, so there would be no way back, and nothing was changed. "+
			"Commit it first, or rename by hand: %s", session.RenameDocs)
	}
	checkouts, err := session.CheckoutsWithin(ctx, root, worktreeListTimeout)
	if err != nil {
		return nil, fmt.Errorf("the workspace's worktrees couldn't be listed (%s), so nothing was changed", session.Quote(err.Error()))
	}
	if err := rename.CheckMainCheckout(ctx, root); err != nil {
		return nil, ownCode(err)
	}
	l, err := namesLander(ctx, logw, root, cfg)
	if err != nil {
		return nil, ownCode(err)
	}
	return namesOptions(root, cfg, checkouts, l), nil
}

func namesOptions(root string, cfg *workspace.Config, checkouts []session.Checkout, l *nameLander) *rename.ApplyOptions {
	return &rename.ApplyOptions{Root: root, Checkouts: checkouts, Indexes: cfg.Indexes,
		ParseIndex: parseNameRows, Lander: l, LandingBranch: l.LandingBranch}
}

// ownCode gives an error without a code of cg's the code 1. One of a failed git
// command would otherwise make cg exit with git's code.
func ownCode(err error) error {
	var coded *cgerr.CodedError
	if errors.As(err, &coded) {
		return err
	}
	return cgerr.Wrap(cgerr.ExitUsage, err)
}

// neutralLines returns a function that prints one line to w. Folder and file
// names can hold any character: every line is neutralised as a whole.
func neutralLines(w io.Writer) func(string, ...any) {
	return func(format string, a ...any) {
		_, _ = fmt.Fprintln(w, session.Neutralise(fmt.Sprintf(format, a...)))
	}
}

func printRenamed(w io.Writer, rep *rename.Report) {
	line := neutralLines(w)
	switch {
	case !rep.Changed():
		line("Nothing to rename on the landing branch.")
	case len(rep.Renamed) == 0:
		line("Rewrote references to projects and areas that were renamed earlier.")
	case rep.Landed.PRURL != "":
		line("Opened a pull request that renames %s to the new name rule.", rename.Count(rep.Renamed))
	default:
		line("Renamed %s to the new name rule.", rename.Count(rep.Renamed))
	}
	if len(rep.Renamed)+len(rep.Skipped)+len(rep.Elsewhere)+len(rep.Left)+len(rep.Stays)+len(rep.Unignored)+len(rep.Indexes) > 0 {
		line(rename.DataNotice)
	}
	for _, r := range rep.Renamed {
		line("  %s %s is now %s", r.Kind, session.Quote(r.Old), r.New)
	}
	if rep.Changed() {
		line("References rewritten: %d, in %d files. The record of renames: %s", rep.Refs, rep.Files, session.RenamesFile)
	}
	if rep.Moved > 0 {
		line("Files git doesn't track, moved to the new folders in the main checkout: %d", rep.Moved)
	}
	printLeft(line, rep)
	switch {
	case rep.Landed.PRURL != "":
		line("")
		line("Pull request: %s", rep.Landed.PRURL)
		line("Nothing is renamed until it is merged. To drop the rename, close it and delete its branch.")
	case rep.Landed.SHA != "":
		line("")
		line("Commit: %s", rep.Landed.SHA)
		if rep.Landed.Unverified {
			line("The push succeeded, but the remote couldn't be read again to confirm it.")
		}
		line("To take it back: git revert %s", rep.Landed.SHA)
		line("The next run renames again: old names stop working in the next major version.")
	}
}

// maxUnignored is how many files that git no longer ignores are listed.
const maxUnignored = 50

// printLeft says what a run left as it was.
func printLeft(line func(string, ...any), rep *rename.Report) {
	for _, r := range rep.Again {
		line("  note: an earlier %s called %s was renamed to %s, and branches from before that still mean that one. "+
			"If this one was only what such a branch left, move its files to %s.", r.Kind, session.Quote(r.Old), r.New, r.New)
	}
	if rep.Ignored > 0 {
		line("Entries of %s that don't count, because they aren't an old name with a valid new one: %d", session.RenamesFile, rep.Ignored)
	}
	if rep.Pending {
		line("")
		line("The main checkout doesn't have the rename yet. Once it does, look for files git doesn't track in the old folders, and move them by hand. " +
			"Before that, correct rules in .gitignore that spell an old name, or git no longer ignores the files.")
	}
	if len(rep.Indexes) > 0 {
		line("")
		line("Correct these in .cg.json, or cg doesn't find the index:")
		for _, x := range rep.Indexes {
			line("  %s is now %s", session.Quote("indexes."+x.Key), session.QuotePath(x.Path))
		}
	}
	if n := len(rep.Unignored); n > 0 {
		line("")
		line("git ignored these files in the old folder and doesn't in the new one. Correct .gitignore before the next commit:")
		for _, p := range rep.Unignored[:min(n, maxUnignored)] {
			line("  %s", session.QuotePath(p))
		}
		if n > maxUnignored {
			line("  and %d more", n-maxUnignored)
		}
	}
	if len(rep.Stays) > 0 {
		line("")
		line("Left in the main checkout, to move or delete by hand:")
		for _, s := range rep.Stays {
			line("  %s: %s", session.QuotePath(s.Path), s.Why)
		}
	}
	if len(rep.Skipped) > 0 {
		line("")
		line("Not renamed:")
		for _, s := range rep.Skipped {
			line("  %s %s %s: %s", s.Item.Kind, s.Item.ID, session.Quote(s.Item.Name), s.Why)
			if s.NoName {
				line("    give it a name: %s --name %s=<new name>", migrateNamesCommand, s.Item.ID)
			}
			if s.Recorded != "" {
				line("    a %s of this name was renamed to %s before, so this can also be what an older branch left: "+
					"then its files belong in %s", s.Item.Kind, s.Recorded, s.Recorded)
			}
		}
	}
	if len(rep.Elsewhere) > 0 {
		line("")
		line("Not on the landing branch. Each is renamed by a run after its branch has landed:")
		for _, s := range rep.Elsewhere {
			line("  %s %s in %s", s.Item.Kind, session.Quote(s.Item.Name), session.QuotePath(s.Item.Holders[0].Dir))
			if s.Recorded != "" {
				line("    a %s of this name was renamed to %s before: if git tracks nothing in this one, move what is in it there",
					s.Item.Kind, s.Recorded)
			}
		}
	}
	if len(rep.Left) > 0 {
		line("")
		line("The old name is still in these places. Change them by hand where they mean the renamed item:")
		for _, l := range rep.Left {
			where := session.QuotePath(l.File)
			if l.Line > 0 {
				where += fmt.Sprintf(":%d", l.Line)
			}
			if l.Link {
				where += " (a link that led there)"
			}
			line("  %s: %s %s", where, l.Rename.Kind, session.Quote(l.Rename.Old))
		}
		for r, n := range rep.MoreLeft {
			line("  and %d more for %s %s, not listed", n, r.Kind, session.Quote(r.Old))
		}
	}
}

// parseNameRows reads the project index as cg match does.
func parseNameRows(r io.Reader) ([]namecheck.IndexRow, error) {
	rows, err := readIndexRows(r)
	out := make([]namecheck.IndexRow, 0, len(rows))
	for i := range rows {
		out = append(out, namecheck.IndexRow{Line: rows[i].Line, Folder: rows[i].Folder,
			FolderCol: rows[i].FolderCol, AreasCol: rows[i].AreasCol})
	}
	return out, err
}

// underGit reports whether dir or a folder above it has a .git entry.
func underGit(dir string) bool {
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		up := filepath.Dir(dir)
		if up == dir {
			return false
		}
		dir = up
	}
}

func printNames(w io.Writer, res *namecheck.Result, partial bool) {
	line := neutralLines(w)
	switch {
	case len(res.Items) == 0 && !partial && len(res.Unread) == 0:
		line("Every project folder and area file has a valid name.")
		return
	case len(res.Items) == 0:
		line("No project folder or area file with an invalid name was found in what was checked.")
	default:
		line("Names to change: %d", len(res.Items))
		line("The rule: %s.", session.NameRule)
	}
	line(rename.DataNotice)
	for _, it := range res.Items {
		printItem(line, it)
	}
	if len(res.Unread) > 0 {
		line("")
		line("Not searched:")
		for _, u := range res.Unread {
			p := filepath.FromSlash(u.Path)
			if !filepath.IsAbs(p) && !strings.HasPrefix(u.Path, "/") { // a configured index path can be absolute
				p = filepath.Join(u.Dir, p)
			}
			line("  %s: %s", session.QuotePath(p), u.Reason)
		}
		if res.MoreUnread > 0 {
			line("  and %d more, not listed", res.MoreUnread)
		}
	}
	if len(res.Items) > 0 {
		line("")
		line("Not listed: names in plain text or in other tables (such as the ideas backlog), wiki links ([[name]]), " +
			"and data kept by extensions.")
		line("Nothing was changed. To rename what has a proposed name: %s", migrateNamesCommand)
		line("It commits the rename and lands it the way the workspace lands, so it can push or open a pull request.")
		line("What that does, and how to rename by hand: %s", session.RenameDocs)
	}
}

func printItem(line func(string, ...any), it *namecheck.Item) {
	line("")
	if it.Proposal != "" {
		line("%s %s: rename to %s", it.Kind, session.Quote(it.Name), it.Proposal)
	} else {
		line("%s %s: no proposed name, %s", it.Kind, session.Quote(it.Name), it.Blocked)
	}
	line("  id: %s", it.ID)
	line("  why: %s", strings.Join(it.Problems, "; "))
	if !session.Printable(it.Name) {
		line("  note: each ? in the name above can stand for a character that can't be shown, so don't copy the name from here")
	}
	for _, n := range it.Notes {
		line("  note: %s", n)
	}
	for _, h := range it.Holders {
		switch {
		case h.Tip:
			line("  in: %s, and in no worktree", h.Dir)
		case h.Paused:
			line("  in: %s (paused there: it has to be renamed in this checkout as well, before it resumes; "+
				"see \"Paused projects\" in the page below)", session.QuotePath(h.Dir))
		default:
			line("  in: %s", session.QuotePath(h.Dir))
		}
	}
	if it.Holders[0].Tip {
		line("  used by: not searched, because it is in no worktree")
		return
	}
	if len(it.Refs) == 0 {
		line("  used by: nothing found")
		return
	}
	line("  used by:")
	for _, r := range it.Refs {
		where := ""
		if r.Dir != it.Holders[0].Dir {
			where = " in " + session.QuotePath(r.Dir)
		}
		line("    %s:%d (%s)%s", session.QuotePath(r.File), r.Line, strings.Join(r.Forms, "; "), where)
	}
	if it.MoreRefs > 0 {
		line("    and %d more, not listed", it.MoreRefs)
	}
}

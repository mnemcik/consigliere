package worktree

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/namecheck"
	"github.com/mnemcik/consigliere/internal/rename"
	"github.com/mnemcik/consigliere/internal/session"
)

// NamesOptions are what a land needs to give a branch the names that projects and
// areas got on the landing branch.
type NamesOptions struct {
	Root       string            // the workspace in the worktree
	Indexes    map[string]string // as .cg.json has them
	ParseIndex func(io.Reader) ([]namecheck.IndexRow, error)
}

// maxNamed is how many renames, commits or files a line or list names.
const maxNamed = 20

// redoer rebases a branch made before a project or area was renamed, with its
// commits copied so that they have the new names (rename.Redo). Without opt it
// does nothing.
type redoer struct {
	opt         *NamesOptions
	dir, branch string
	logf        func(string, ...any)
	// refuse says why this branch can't be redone, or "".
	refuse func(*rename.Redone) string
	redone bool
	kept   bool   // the branch has old names, and stays as it is
	warned bool   // rename.DataNotice is printed
	tried  string // the commits of the last try, which gave nothing to do
}

// say prints a line with names or text from the workspace.
func (r *redoer) say(format string, args ...any) {
	if !r.warned {
		r.warned = true
		r.logf("%s\n", rename.DataNotice)
	}
	r.logf(format, args...)
}

// rebase puts the branch on the landing branch at ref, called label in messages,
// if its commits have old names. done is false when the caller has to go on as
// if there were no renames; nothing has changed then.
func (r *redoer) rebase(ctx context.Context, ref, label string) (done bool, err error) {
	if r.opt == nil {
		return false, nil
	}
	tip, err := gitx.RevParse(ctx, r.dir, ref)
	if err != nil {
		return false, r.said(ctx, err)
	}
	head, err := gitx.RevParse(ctx, r.dir, "HEAD")
	if err != nil {
		return false, r.said(ctx, err)
	}
	if r.tried == tip+head || gitx.IsAncestor(ctx, r.dir, tip, head) {
		return false, nil
	}
	r.tried = tip + head
	redo, err := r.copies(ctx, tip, head)
	why := ""
	switch {
	case ctx.Err() != nil:
		return false, ctx.Err()
	case err != nil:
		var not *rename.NotRedoneError
		if why = gitSaid(err); errors.As(err, &not) {
			why = not.Why
		}
	case redo == nil:
		return false, nil
	case r.refuse != nil:
		why = r.refuse(redo)
	}
	if why != "" {
		r.kept = true
		r.say("note: %s has old names of renamed projects or areas, and cg doesn't change them in its commits: %s\n", r.branch, why)
		return false, nil
	}
	if err := r.checkFiles(ctx, redo); err != nil {
		return false, err
	}
	r.announce(redo, label)
	if err := r.start(ctx, redo, tip, label); err != nil {
		return false, err
	}
	r.redone = true
	return true, nil
}

func (r *redoer) copies(ctx context.Context, tip, head string) (*rename.Redone, error) {
	return rename.Redo(ctx, r.opt.Root, tip, head, &rename.RedoOptions{Indexes: r.opt.Indexes, ParseIndex: r.opt.ParseIndex})
}

// checkFiles fails when the rebase would lose a file or couldn't start.
func (r *redoer) checkFiles(ctx context.Context, redo *rename.Redone) error {
	top := gitx.ShowToplevel(ctx, r.dir)
	if top == "" {
		return errors.New("git can't tell where this worktree is, so nothing was changed")
	}
	var changed []string
	for _, more := range [][]string{nil, {"--cached"}} {
		args := append([]string{"diff", "--name-only", "-z", "--ignore-submodules"}, more...)
		out, err := gitx.RunRaw(ctx, top, args...)
		if err != nil {
			return errors.New("git can't tell whether this worktree has uncommitted changes, so nothing was changed")
		}
		for _, p := range strings.Split(string(out), "\x00") {
			if p != "" && !slices.Contains(changed, p) {
				changed = append(changed, p)
			}
		}
	}
	if len(changed) > 0 {
		return cgerr.New(cgerr.ExitDirty, "projects or areas were renamed on the landing branch, and this worktree has uncommitted changes, "+
			"so its commits can't get the new names and nothing was changed — commit or stash them, then re-run. "+rename.DataNotice+" %s", named(changed))
	}
	found, err := redo.InTheWay(ctx, top)
	if err != nil {
		return fmt.Errorf("cg can't look for files in the way in this worktree, so nothing was changed: %w", err)
	}
	if len(found) > 0 {
		return cgerr.New(cgerr.ExitDirty, "projects or areas were renamed on the landing branch, and files that git doesn't track are where "+
			"it puts its own, so nothing was changed — move them away, then re-run. "+rename.DataNotice+" %s", named(found))
	}
	return nil
}

// gitSaid is an error that can have git's words, and in them names from the
// workspace, as one quoted value.
func gitSaid(err error) string { return session.Quote(gitError(err)) }

func named(paths []string) string {
	shown := make([]string, 0, maxNamed)
	for _, p := range paths[:min(len(paths), maxNamed)] {
		shown = append(shown, session.QuotePath(p))
	}
	out := strings.Join(shown, ", ")
	if n := len(paths) - len(shown); n > 0 {
		out += fmt.Sprintf(" and %d more", n)
	}
	return out
}

// announce says what the rebase does.
func (r *redoer) announce(redo *rename.Redone, label string) {
	r.say("rebasing %s onto %s with the new names of projects and areas (%d commits)\n", r.branch, label, len(redo.Picks))
	for i, one := range redo.Renames {
		if i == maxNamed {
			r.say("  and %d more\n", len(redo.Renames)-i)
			break
		}
		r.say("  %s %s is now %s\n", one.Kind, session.Quote(one.Old), one.New)
	}
	for i, one := range redo.LeftOut {
		if i == maxNamed {
			r.say("  %d more commits left out\n", len(redo.LeftOut)-i)
			break
		}
		r.say("  left out commit %s %s: %s\n", short(one.Commit), session.Quote(one.Subject), one.Why)
	}
}

// start runs the rebase that applies the copies in place of the branch's
// commits. The branch moves only when git has applied them all.
func (r *redoer) start(ctx context.Context, redo *rename.Redone, tip, label string) error {
	var list strings.Builder
	for _, one := range redo.Picks {
		list.WriteString("pick " + one.ID + " " + session.Neutralise(one.Subject) + "\n")
	}
	if list.Len() == 0 {
		list.WriteString("noop\n")
	}
	file, err := r.writeList(ctx, list.String())
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(file) }()
	// git gives its own list to the editor, which puts this one in its place. It
	// runs in a shell, on Windows too, with the path of git's list added.
	editor := "GIT_SEQUENCE_EDITOR=cp '" + strings.ReplaceAll(filepath.ToSlash(file), "'", `'\''`) + "'"
	_, err = gitx.HistoryEnv(ctx, r.dir, []string{editor, englishGit[0]}, "-c", "rebase.autoStash=false", "-c", "rebase.autoSquash=false",
		"-c", "rebase.updateRefs=false", "-c", "rebase.rebaseMerges=false",
		"rebase", "--interactive", "--empty=drop", "--onto", tip, "HEAD")
	if err == nil {
		return nil
	}
	if gitx.RebasingBranch(ctx, r.dir) == "" {
		return fmt.Errorf("the rebase onto %s couldn't start, and nothing was changed. %s git says: %s", label, rename.DataNotice, gitSaid(err))
	}
	if files, ferr := gitx.ConflictedFiles(ctx, r.dir); ferr == nil && len(files) == 0 {
		return cgerr.New(cgerr.ExitConflict, "the rebase stopped without a conflict — clear up what git says, continue with "+
			"'git rebase --continue' and re-run, or go back to the branch as it was with 'git rebase --abort'. "+
			rename.DataNotice+" git says: %s", gitSaid(err))
	}
	return cgerr.New(cgerr.ExitConflict, "rebase conflict — resolve with 'git rebase --continue' then re-run, "+
		"or go back to the branch as it was with 'git rebase --abort'. Until it has finished, put no new files into the "+
		"renamed folders: git overwrites those it ignores. "+rename.DataNotice+" Conflicts: %s", conflictedFiles(ctx, r.dir))
}

// writeList writes the list for the rebase to a new file in the worktree's git
// folder.
func (r *redoer) writeList(ctx context.Context, list string) (string, error) {
	dir, err := gitx.Run(ctx, r.dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(gitx.OSPath(dir), "cg-redo-")
	if err != nil {
		return "", err
	}
	_, err = f.WriteString(list)
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// beforePR redoes the branch for a pull request where that is possible. replace
// is the commit of the branch on origin that the push has to replace, "" when it
// is an ordinary push.
func (r *redoer) beforePR(ctx context.Context, landingBranch string) (replace string, err error) {
	if r.opt == nil {
		return "", nil
	}
	if err := gitx.Fetch(ctx, r.dir, "origin", gitx.BranchRef(landingBranch)); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		r.say("note: %s couldn't be fetched, so cg can't tell whether projects or areas were renamed there: %s\n", landingBranch, gitSaid(err))
		return "", nil
	}
	ref := gitx.OriginRef(landingBranch)
	tip, err := gitx.RefTip(ctx, r.dir, ref)
	if err != nil || tip == "" {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		// As after git clone --single-branch of another branch.
		r.logf("note: this clone doesn't keep origin's %s, so cg can't tell whether projects or areas were renamed there\n", landingBranch)
		return "", nil
	}
	r.refuse = func(redo *rename.Redone) string {
		if redo.Merges {
			return "it has a merge of its own, and what was resolved in it would be lost"
		}
		if why := r.openPR(ctx); why != "" {
			return why
		}
		at, err := gitx.RemoteBranchCommit(ctx, r.dir, "origin", r.branch)
		switch {
		case errors.Is(err, gitx.ErrNoRemoteBranch):
			return ""
		case err != nil:
			return "origin doesn't say where its copy of the branch is"
		case !r.replaceable(ctx, tip, at):
			return "the copy of the branch on origin has commits that would be lost, or that cg can't tell are this branch's"
		}
		replace = at
		return ""
	}
	done, err := r.rebase(ctx, ref, originLabel(landingBranch))
	if err != nil {
		return "", err
	}
	if done {
		return replace, nil
	}
	if r.kept {
		return "", nil
	}
	// The user can have finished the rebase of an earlier try. The landing branch
	// can have moved since, so what counts is where this branch leaves it now.
	at, err := gitx.RemoteBranchCommit(ctx, r.dir, "origin", r.branch)
	if err != nil || gitx.IsAncestor(ctx, r.dir, at, "HEAD") {
		return "", nil //nolint:nilerr // an ordinary push, which says what is wrong
	}
	from, err := gitx.History(ctx, r.dir, "merge-base", tip, "HEAD")
	if err != nil || !r.replaceable(ctx, from, at) || r.openPR(ctx) != "" {
		return "", nil //nolint:nilerr // as above
	}
	return at, nil
}

// replaceable reports whether the branch on origin, at the commit at, can be
// replaced by this one: cg would redo it too on the landing commit tip, and all of
// it was in this branch.
func (r *redoer) replaceable(ctx context.Context, tip, at string) bool {
	if !gitx.CommitishExists(ctx, r.dir, at) {
		return false
	}
	log, err := gitx.Run(ctx, r.dir, "log", "--walk-reflogs", "--format=%H", "refs/heads/"+r.branch, "--")
	if err != nil || log == "" {
		return false
	}
	in := at + "\n^" + strings.Join(strings.Fields(log), "\n^") + "\n"
	left, err := gitx.HistoryInput(ctx, r.dir, strings.NewReader(in), "rev-list", "--ignore-missing", "--max-count=1", "--stdin")
	if err != nil || len(left) > 0 || gitx.IsAncestor(ctx, r.dir, tip, at) {
		return false
	}
	redo, err := r.copies(ctx, tip, at)
	return err == nil && redo != nil && !redo.Merges
}

// said is the error of a git command, with what git said as data.
func (r *redoer) said(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return fmt.Errorf("%s git says: %s", rename.DataNotice, gitSaid(err))
}

// tidy moves files that git doesn't track out of the old folders.
func (r *redoer) tidy(ctx context.Context) {
	if r.opt == nil {
		return
	}
	t, err := rename.TidyBranch(ctx, r.opt.Root)
	if err != nil {
		r.say("note: cg couldn't look for files left in the folders of renamed projects: %s\n", gitSaid(err))
		return
	}
	for _, m := range t.Moved {
		r.say("moved %s, which git doesn't track, to %s\n", session.QuotePath(m.From), session.QuotePath(m.To))
	}
	for _, p := range t.Unignored {
		r.say("note: git ignored %s before the move and doesn't any more\n", session.QuotePath(p))
	}
	for _, s := range t.Stays {
		r.say("note: %s stays under the old name: %s\n", session.QuotePath(s.Path), s.Why)
	}
}

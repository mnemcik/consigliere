package cmd

import (
	"context"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/mnemcik/consigliere/internal/autosync"
	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/jsonx"
	"github.com/mnemcik/consigliere/internal/manifest"
	"github.com/mnemcik/consigliere/internal/nofollow"
	"github.com/mnemcik/consigliere/internal/notice"
	"github.com/mnemcik/consigliere/internal/rename"
	syncpkg "github.com/mnemcik/consigliere/internal/sync"
	"github.com/mnemcik/consigliere/internal/workspace"
	"github.com/mnemcik/consigliere/internal/worktree"
)

// envNoAutoSync switches the automatic update of the framework content off on one
// machine. sync.auto in .cg.json does it for everyone who shares the workspace.
const envNoAutoSync = "CONSIGLIERE_NO_AUTO_SYNC"

// contentRunLimit ends a run that hangs, such as on a window that asks for a
// signature. A variable for a test.
var contentRunLimit = 10 * time.Minute

// startContentRun starts the run as a process of its own. A variable for tests.
var startContentRun = func(root string) (<-chan struct{}, error) { return startRun(sessionContentCmd, root) }

var sessionContentCmd = &cobra.Command{
	Use:         "update-content <workspace>",
	Short:       "Update the workspace's framework content; started by cg session pull-latest",
	Args:        cobra.ExactArgs(1),
	RunE:        runSessionContent,
	Hidden:      true, // started by the SessionStart hook, not interactively
	Annotations: hookMark(),
}

// contentState is what there is to do about a workspace's framework content.
type contentState int

const (
	contentNothing    contentState = iota // also when it isn't known
	contentCurrent                        // the workspace has this cg's content, or its landing branch has
	contentOlder                          // this cg is older than the content
	contentNoManifest                     // the manifest can't be read
	contentOffer                          // only the user can update it: contentLook.why
	contentFails                          // an update would fail: contentLook.reason
	contentUpdate                         // a run can update it
)

// contentLook is what looking at a workspace found.
type contentLook struct {
	state    contentState
	why      string          // for contentOffer
	reason   autosync.Reason // for contentFails
	recorded string          // the workspace's version, for contentOlder
	sections bool            // a section of CLAUDE.md is pending

	// Set for contentUpdate.
	top, prefix string // the main checkout, and the workspace's folder in it
	lander      *worktree.CommitLander
	report      syncpkg.Report // of the main checkout
}

// lookAtContent finds out what there is to do for the workspace at root, by the
// files in the main checkout and by the landing branch as git has it here. It
// changes nothing.
func lookAtContent(ctx context.Context, root string) *contentLook {
	l := lookAt(ctx, root)
	if ctx.Err() != nil { // then an answer of git's can be missing
		return &contentLook{}
	}
	return l
}

func lookAt(ctx context.Context, root string) *contentLook {
	nothing := &contentLook{}
	if os.Getenv(envNoAutoSync) == "1" {
		return nothing
	}
	inGit := gitx.Available() && underGit(root)
	l := &contentLook{}
	dir, confirmed := root, false
	if inGit {
		list, err := gitx.WorktreeList(ctx, root)
		if err != nil || len(list) == 0 {
			return nothing
		}
		if confirmed = rename.CheckMainCheckout(ctx, root) == nil; confirmed {
			if list[0].Bare {
				return nothing
			}
			prefix, err := gitx.RunRaw(ctx, root, "rev-parse", "--show-prefix")
			if err != nil {
				return nothing
			}
			l.top, l.prefix = list[0].Path, strings.TrimSuffix(string(prefix), "\n")
			dir = filepath.Join(l.top, filepath.FromSlash(l.prefix))
		}
	}
	cfg, err := workspace.Detect(dir)
	if err != nil || cfg == nil || !cfg.AutoSync() {
		return nothing
	}
	mf, mfErr := loadManifest(dir)
	elsewhere := errors.Is(mfErr, nofollow.ErrElsewhere) || errors.Is(mfErr, nofollow.ErrLinks)
	order, recorded := versionOrder(mf, cfg)
	switch {
	case (order == syncpkg.OrderOlder || mfErr != nil) && inGit && offAtTip(ctx, root, cfg):
		return nothing
	case order == syncpkg.OrderOlder:
		return &contentLook{state: contentOlder, recorded: recorded}
	case order == syncpkg.OrderSame:
		return &contentLook{state: contentCurrent}
	case order == syncpkg.OrderUnknown || mf == nil && mfErr == nil:
		return nothing
	case mfErr != nil && !elsewhere:
		return &contentLook{state: contentNoManifest}
	}
	var plan *syncPlan // nil when the files can't be compared, for l.reason
	if elsewhere || leadsElsewhere(dir) {
		l.reason = autosync.Linked
	} else if plan, err = planSync(dir, mf); err != nil {
		plan, l.reason = nil, autosync.Other
	} else {
		if len(plan.pending()) == 0 {
			return &contentLook{state: contentCurrent}
		}
		l.report = plan.report
		l.sections = len(plan.changedSections(dir)) > 0
	}
	if !inGit {
		return offerContent("the workspace isn't in a git repository, so there would be no way back")
	}
	if l.lander, err = commitLander(ctx, io.Discard, root, cfg); err != nil {
		return failsContent(autosync.Other)
	}
	tip, err := l.lander.LocalTip(ctx)
	if err != nil {
		return failsContent(autosync.Other)
	}
	return l.compareTip(ctx, root, dir, recorded, tip, plan, confirmed)
}

// compareTip is the part of lookAt that needs tip, the landing branch's last
// commit, or "". plan is nil when the main checkout's files can't be compared.
func (l *contentLook) compareTip(ctx context.Context, root, dir, recorded, tip string, plan *syncPlan, confirmed bool) *contentLook {
	var t *autosync.Tree
	if tip != "" {
		var err error
		if t, err = treeAt(ctx, root, tip); err != nil {
			return failsContent(autosync.Other)
		}
		at := configAt(ctx, t)
		if !at.AutoSync() {
			return &contentLook{}
		}
		// The main checkout can be behind, or on another branch.
		if files, _, err := t.Read(ctx, autosync.Manifest); err == nil && files[autosync.Manifest] != nil {
			if at, err := manifest.Parse(files[autosync.Manifest]); err == nil && at != nil {
				if o, _ := syncpkg.CompareVersions(Version, at.FrameworkVersion, ""); o == syncpkg.OrderSame || o == syncpkg.OrderOlder {
					return &contentLook{state: contentCurrent}
				}
			}
		}
		// The workspace may land in another way by now.
		if strategy, same := landsAs(ctx, l.lander, at); !same && strategy == workspace.StrategyPR {
			return offerContent(byPullRequest)
		} else if !same {
			return &contentLook{}
		}
	}
	switch {
	case !syncpkg.SameMajor(Version, recorded):
		return offerContent("it is another major version")
	case l.lander.Strategy == workspace.StrategyPR:
		return offerContent(byPullRequest)
	case t == nil:
		return offerContent("the landing branch has no commit here")
	case plan == nil:
		return failsContent(l.reason)
	case plan.outside(dir, t):
		return offerContent("some of the files that cg manages are on disk but not on the landing branch, for example because git ignores them")
	case unpushed(ctx, l.lander, tip):
		return failsContent(autosync.Ahead)
	case !confirmed:
		return failsContent(autosync.Unconfirmed)
	}
	l.state = contentUpdate
	return l
}

// treeAt reads the workspace at root as the commit tip has it.
func treeAt(ctx context.Context, root, tip string) (*autosync.Tree, error) {
	prefix, err := gitx.RunRaw(ctx, root, "rev-parse", "--show-prefix")
	if err != nil {
		return nil, err
	}
	return autosync.ReadTree(ctx, root, strings.TrimSuffix(string(prefix), "\n"), tip)
}

const byPullRequest = "the workspace lands through pull requests"

// configAt returns the .cg.json in t, or nil when it can't be read.
func configAt(ctx context.Context, t *autosync.Tree) *workspace.Config {
	files, _, err := t.Read(ctx, autosync.Config)
	if err != nil || files[autosync.Config] == nil {
		return nil
	}
	var cfg workspace.Config
	if jsonx.Unmarshal(files[autosync.Config], &cfg) != nil {
		return nil
	}
	return &cfg
}

// landsAs returns the strategy that at, the workspace's config at the landing tip,
// lands by, and whether that and its landing branch are l's. l comes from the main
// checkout, which can be behind. A nil config, which can't be read, counts as the same:
// the run fails on it.
func landsAs(ctx context.Context, l *worktree.CommitLander, at *workspace.Config) (strategy string, same bool) {
	if at == nil {
		return l.Strategy, true
	}
	strategy = worktree.EffectiveStrategy(ctx, l.Dir, at.ConfiguredLandingStrategy())
	return strategy, strategy == l.Strategy && at.WorktreeSettings().LandingBranch == l.LandingBranch
}

// offAtTip reports whether the .cg.json in the landing branch's last commit here
// switches the update off.
func offAtTip(ctx context.Context, root string, cfg *workspace.Config) bool {
	lander, err := commitLander(ctx, io.Discard, root, cfg)
	if err != nil {
		return false
	}
	tip, err := lander.LocalTip(ctx)
	if err != nil || tip == "" {
		return false
	}
	t, err := treeAt(ctx, root, tip)
	return err == nil && !configAt(ctx, t).AutoSync()
}

func offerContent(why string) *contentLook { return &contentLook{state: contentOffer, why: why} }

func failsContent(r autosync.Reason) *contentLook {
	return &contentLook{state: contentFails, reason: r}
}

// leadsElsewhere reports whether a file that planSync reads in dir is on another
// machine, where a lookup can hold up a session start.
func leadsElsewhere(dir string) bool {
	_, notes, err := embeddedFramework()
	if err != nil {
		return false
	}
	files, err := embeddedClaudeFileContents()
	if err != nil {
		return false
	}
	for _, f := range slices.Concat([]string{autosync.ClaudeMD}, slices.Collect(maps.Keys(notes)), slices.Collect(maps.Keys(files))) {
		if nofollow.Leads(filepath.Join(dir, filepath.FromSlash(f)), dir) != nil {
			return true
		}
	}
	return false
}

// loadManifest is manifest.Load for a file that can be a link to anywhere.
func loadManifest(dir string) (*manifest.Manifest, error) {
	if err := nofollow.Leads(manifest.Path(dir), dir); err != nil {
		return nil, err
	}
	return readManifest(dir)
}

// pending returns the items that cg sync --apply writes.
func (p *syncPlan) pending() []syncpkg.Item {
	return slices.DeleteFunc(slices.Clone(p.report.Items), func(it syncpkg.Item) bool {
		return it.Status != syncpkg.StatusUpdatable && it.Status != syncpkg.StatusNew
	})
}

// changedSections returns the pending sections whose text in the CLAUDE.md in dir
// isn't the new one yet. One that cg never recorded can have it already.
func (p *syncPlan) changedSections(dir string) (out []string) {
	onDisk, err := sectionHashesFromFile(filepath.Join(dir, autosync.ClaudeMD))
	if err != nil {
		return nil
	}
	for _, it := range p.pending() {
		if it.Kind == syncpkg.KindSection && onDisk[it.ID] != manifest.HashContent(p.sections[it.ID]) {
			out = append(out, it.ID)
		}
	}
	return out
}

// outside reports whether a file that cg manages is in the workspace at dir, and t,
// the landing branch's last commit, doesn't have it.
func (p *syncPlan) outside(dir string, t *autosync.Tree) bool {
	files := []string{autosync.Manifest, autosync.Config, autosync.ClaudeMD}
	for _, it := range p.report.Items {
		if it.Kind != syncpkg.KindSection && it.Status != syncpkg.StatusRemoved && it.Status != syncpkg.StatusMissing {
			files = append(files, it.ID)
		}
	}
	return slices.ContainsFunc(files, func(f string) bool {
		_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(f)))
		return err == nil && !t.Has(f)
	})
}

// contentAtStart is the part of the session-start hook that brings the workspace's
// framework content to this cg's version. It returns lines for the user and texts
// for Claude, with nothing from the workspace's files in them. That an update has
// landed is said by its notice (updatesAtStart).
func contentAtStart(ctx context.Context, root string, started time.Time) (user, claude []string) {
	ctx, cancel := context.WithDeadline(ctx, started.Add(namesLimits.hook))
	defer cancel()
	if gitx.ClearRepoLocation(ctx) != nil || gitx.ClearPathspecs() != nil {
		return nil, nil
	}
	root = realPath(root)
	l := lookAtContent(ctx, root)
	switch l.state {
	case contentNothing:
		return nil, nil
	case contentOlder:
		user = []string{"cg: this cg (" + shownVersion(Version) + ") is older than the one that last updated this workspace (" +
			shownVersion(l.recorded) + "). To update it, run `cg update`."}
		return user, user
	case contentNoManifest:
		user = []string{"cg: this workspace's " + autosync.Manifest + " can't be read, so its instructions can't be updated. `cg sync` says why."}
		return user, user
	case contentUpdate:
		if ended, err := startContentRun(root); err == nil && !waitForRun(ctx, ended) && l.sections {
			claude = append(claude, "cg: this workspace's instructions are being updated in the background. "+
				"Before you rely on a rule in CLAUDE.md, read CLAUDE.md in the main checkout again.")
		}
	case contentOffer:
		claude = append(claude, "cg: this workspace's instructions can be updated to "+plainV(Version)+", but cg doesn't do it by itself: "+l.why+
			". Offer the user to update them with `/cg-sync`. Before that, look for an open pull request that changes "+autosync.Manifest+
			": if there is one, don't offer it.")
	case contentCurrent, contentFails:
	}
	failed := l.sayFailures(ctx, root)
	return append(user, failed...), append(claude, failed...)
}

// sayFailures returns what hasn't been said yet. Of two session starts, only one
// gets it.
func (l *contentLook) sayFailures(ctx context.Context, root string) (out []string) {
	if l.state != contentFails && (!underGit(root) || !autosync.Remembered(ctx, root)) {
		return nil
	}
	if err := autosync.Change(ctx, root, func(s *autosync.State) {
		if l.state == contentFails {
			s.Failed(autosync.Failure{Reason: l.reason, Version: Version})
		}
		if l.state == contentCurrent {
			s.Done()
		}
		out = s.Say()
		if l.state == contentCurrent {
			s.Said = nil
		}
	}); err != nil {
		return nil // it is said at the next start
	}
	return out
}

// plainV is a plain version with a leading v.
func plainV(v string) string { return "v" + strings.TrimPrefix(v, "v") }

// runSessionContent updates the workspace's framework content and leaves what
// became of it for a session start: a notice, or why it failed.
func runSessionContent(cmd *cobra.Command, args []string) error {
	cmd.SilenceUsage = true
	root := args[0]
	if !filepath.IsAbs(root) {
		return errors.New("the workspace's path has to be absolute")
	}
	ctx, cancel := context.WithTimeout(commandContext(cmd), contentRunLimit)
	defer cancel()
	// A call that doesn't end with ctx ends with the process.
	defer time.AfterFunc(contentRunLimit+time.Minute, func() { os.Exit(1) }).Stop()
	if err := errors.Join(gitx.ClearRepoLocation(ctx), gitx.ClearPathspecs()); err != nil {
		return err
	}
	at := realPath(root)
	if !gitx.Available() || !underGit(at) {
		return nil
	}
	release, err := worktree.AcquireRenameLock(ctx, at, cmd.ErrOrStderr())
	if err != nil {
		return err // whoever has the lock can be updating
	}
	defer release()
	if realPath(root) != at {
		return movedError(root)
	}
	done, err := updateContent(ctx, at)
	if done == nil && err == nil {
		return nil
	}
	after := context.WithoutCancel(ctx) // the result has to be kept, also after the limit
	if done != nil {
		err = notice.Replace(after, at, func(unshown *notice.Record) *notice.Record {
			return done.Record(unshown, shippedSection, func(c string) bool {
				return gitx.IsAncestor(after, at, c, done.Commit)
			})
		})
	}
	return errors.Join(err, autosync.Change(after, at, func(s *autosync.State) {
		switch {
		case done == nil:
			s.Failed(autosync.Failure{Reason: autosync.ReasonOf(ctx, err), Version: Version})
		case done.Unverified:
			s.Done()
			s.Failed(autosync.Failure{Reason: autosync.Unsure, Version: Version})
		default:
			s.Done()
		}
	}))
}

func shippedSection(id string) bool {
	claudeMD, _, err := embeddedFramework()
	return err == nil && manifest.ParseSections(claudeMD)[id] != ""
}

// updateContent updates the workspace at root, unless there is nothing to do any
// more. The caller holds the workspace's lock.
func updateContent(ctx context.Context, root string) (*autosync.Done, error) {
	l := lookAt(ctx, root)
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case l.state == contentFails:
		return nil, autosync.Error{Reason: l.reason}
	case l.state != contentUpdate:
		return nil, nil
	}
	notes, err := embeddedNoteContents()
	if err != nil {
		return nil, err
	}
	files, err := embeddedClaudeFileContents()
	if err != nil {
		return nil, err
	}
	l.lander.Dir, l.lander.Command = l.top, "cg session update-content"
	return autosync.Run(ctx, &autosync.Options{
		Top: l.top, Prefix: l.prefix, Lander: l.lander, Version: plainV(Version),
		Managed: slices.Concat(slices.Sorted(maps.Keys(notes)), slices.Sorted(maps.Keys(files))),
		Ahead:   func(ctx context.Context, tip string) bool { return unpushed(ctx, l.lander, tip) },
		Off:     func(dir string) bool { return offIn(ctx, l.lander, dir) },
		Sync:    l.syncTip,
	})
}

// offIn reports whether the workspace in dir, a copy of the landing branch's last
// commit, has the update switched off, lands in another way than lander, or isn't older
// than this cg within its major version (autosync.Options.Off). What can't be read there
// is syncTip's to report.
func offIn(ctx context.Context, lander *worktree.CommitLander, dir string) bool {
	cfg, err := workspace.Detect(dir)
	if err != nil || cfg == nil {
		return false
	}
	if _, same := landsAs(ctx, lander, cfg); !same || !cfg.AutoSync() {
		return true
	}
	mf, err := readManifest(dir)
	if err != nil || mf == nil {
		return false
	}
	order, recorded := versionOrder(mf, cfg)
	return order != syncpkg.OrderNewer || !syncpkg.SameMajor(Version, recorded)
}

// syncTip does what cg sync --apply does in dir, which has the regular files of the
// landing branch's last commit, t (autosync.Options.Sync). settings.json and
// .gitignore stay as they are.
func (l *contentLook) syncTip(dir string, t *autosync.Tree) (*autosync.Synced, error) {
	cfg, err := workspace.Detect(dir)
	if err != nil {
		return nil, err
	}
	mf, err := readManifest(dir)
	if err != nil {
		return nil, err
	}
	if cfg == nil || mf == nil { // Off has looked at the rest
		return nil, nil
	}
	plan, err := planSync(dir, mf)
	if err != nil {
		return nil, err
	}
	// A part that is reached through a link isn't in dir. What cg sync says of it in
	// the main checkout counts.
	linked := func(it syncpkg.Item) bool {
		if it.Kind == syncpkg.KindSection {
			return t.Linked(autosync.ClaudeMD)
		}
		return t.Linked(it.ID)
	}
	plan.report.Items = append(
		slices.DeleteFunc(plan.report.Items, linked),
		slices.DeleteFunc(slices.Clone(l.report.Items), func(it syncpkg.Item) bool { return !linked(it) })...)
	pending := plan.pending()
	switch {
	case len(pending) == 0:
		return nil, nil
	case t.Linked(autosync.ClaudeMD), t.Linked(autosync.Attributes), slices.ContainsFunc(pending, linked):
		return nil, autosync.Error{Reason: autosync.Linked}
	}
	sections := plan.changedSections(dir)
	applied, err := plan.apply(dir, mf)
	if err != nil {
		return nil, err
	}
	// As in cg sync: a .cg.json without a version keeps none.
	if err := workspace.SetVersion(dir, Version); err != nil && cfg.Version != "" {
		return nil, err
	}
	if _, err := extension.EnsureGitattributes(dir, true); err != nil {
		return nil, err
	}
	out := &autosync.Synced{Sections: sections, Modes: map[string]string{}}
	for _, id := range applied.Files {
		out.Modes[id] = "100644"
		if frameworkFileMode(id)&0o100 != 0 {
			out.Modes[id] = "100755"
		}
	}
	for _, it := range plan.report.Items {
		if it.Status == syncpkg.StatusDrifted {
			out.Edited++
		}
	}
	if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(autosync.Settings))); err == nil {
		out.Unwired = len(unwiredHookWrappers(dir, plan.report))
	}
	return out, nil
}

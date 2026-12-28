package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/githooks"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
	"github.com/mnemcik/consigliere/internal/worktree"
)

var extInstallRef string
var extInstallPath string
var extListJSON bool
var extRemovePurge bool
var extInstallForce bool
var extInstallSwitchSource bool

func init() {
	rootCmd.AddCommand(extensionCmd)
	extensionCmd.AddCommand(extInstallCmd, extListCmd, extRemoveCmd, extUpdateCmd)
	extInstallCmd.Flags().StringVar(&extInstallRef, "ref", "",
		"tag, branch or commit to install (default: the repo's default branch)")
	extInstallCmd.Flags().StringVar(&extInstallPath, "path", "",
		"subdir within the repo holding cg-extension.json (for monorepos; direct repo-url installs only)")
	extInstallCmd.Flags().BoolVar(&extInstallForce, "force", false,
		"overwrite existing files the extension ships that aren't recorded as its own")
	extInstallCmd.Flags().BoolVar(&extInstallSwitchSource, "switch-source", false,
		"replace the installed extension of the same name with the one from this source")
	extListCmd.Flags().BoolVar(&extListJSON, "json", false, "output as JSON")
	extRemoveCmd.Flags().BoolVar(&extRemovePurge, "purge", false,
		"also delete a legacy name-keyed clone under ~/.config/consigliere/extensions/ (store trees are shared and kept)")
}

var extensionCmd = &cobra.Command{
	Use:     "extension",
	Aliases: []string{"ext"},
	Short:   "Manage cg extensions",
	Long: "Install, list, update, and remove cg extensions — pluggable workspace- " +
		"or domain-specific behaviour. See docs/extensions.md for the design and " +
		"EXTENSIONS.md for authoring.",
}

var extInstallCmd = &cobra.Command{
	Use:   "install <registry>/<name> | <repo-url>",
	Short: "Install an extension by fully-qualified name or a git repo URL",
	Long: "Install an extension and record it in .cg.json.\n\n" +
		"A fully-qualified name <registry>/<extension> (e.g. cg/1password) is resolved " +
		"against that one named registry from .cg.json (the built-in `cg` alias is the " +
		"public catalogue). A git URL or local path is cloned directly. Bare names are " +
		"rejected — the source must be unambiguous. The cg-extension.json manifest is " +
		"validated before the extension is recorded.\n\n" +
		"An extension that is already installed from another source is refused, unless " +
		"--switch-source is given. Names starting with cg- are for cg's own extensions.",
	Args: cobra.ExactArgs(1),
	RunE: runExtInstall,
}

var extListCmd = &cobra.Command{
	Use:   "list",
	Short: "List extensions installed in this workspace",
	Args:  cobra.NoArgs,
	RunE:  runExtList,
}

var extRemoveCmd = &cobra.Command{
	Use:     "remove <name>",
	Aliases: []string{"rm"},
	Short:   "Remove an installed extension from this workspace",
	Args:    cobra.ExactArgs(1),
	RunE:    runExtRemove,
}

var extUpdateCmd = &cobra.Command{
	Use:   "update [<name>]",
	Short: "Update one or all installed extensions to their latest version",
	Args:  cobra.MaximumNArgs(1),
	RunE:  runExtUpdate,
}

func runExtInstall(cmd *cobra.Command, args []string) (retErr error) {
	cmd.SilenceUsage = true
	arg := args[0]
	if !gitx.Available() {
		return cgerr.New(cgerr.ExitUsage, "git is required to install extensions")
	}

	root, cfg, release, err := requireLockedWorkspace(cmd)
	if err != nil {
		return err
	}
	defer release()

	// A git URL or local path installs directly. Otherwise the arg must be a
	// fully-qualified "<registry>/<extension>" name, resolved against that one
	// named registry — there is no bare-name or first-match resolution. The
	// subdir holding the manifest comes from --path for direct installs and from
	// the catalogue entry for registry installs.
	repo, source, path, regAlias, qualified := gitx.NewRepo(arg), workspace.ExtSourceDirect, extInstallPath, "", ""
	if !looksLikeRepoSource(arg) {
		if extInstallPath != "" {
			return cgerr.New(cgerr.ExitUsage,
				"--path applies only to direct repo-url installs; a registry entry carries its own subdir")
		}
		alias, name, ok := extension.ParseQualifiedName(arg)
		if !ok {
			return cgerr.New(cgerr.ExitUsage,
				"install needs a fully-qualified name <registry>/<extension> (e.g. %s/%s) or a repo URL; got %q. Configured registries: %s",
				extension.BuiltinRegistryAlias, session.Neutralise(repo.String()), repo.String(), session.Neutralise(registryAliasList(cfg)))
		}
		entry, rerr := resolveQualified(cmd.Context(), cfg, alias, name)
		if rerr != nil {
			return rerr
		}
		repo, source, path, regAlias = entry.Repo, workspace.ExtSourceRegistry, entry.Path, alias
		qualified = arg
	}
	path, err = extension.CleanSubdir(path)
	if err != nil {
		return cgerr.New(cgerr.ExitUsage, "%v", err)
	}
	// A local repo is recorded, and keyed in the store, by its absolute path,
	// so ../ext from two directories never names one mirror.
	if source == workspace.ExtSourceDirect {
		repo = absLocalRepo(repo)
	}

	var trees newTrees
	defer func() { retErr = trees.drop(retErr, nil) }()
	m, dest, commit, err := installFrom(cmd.Context(), repo, extInstallRef, path, &trees)
	if err != nil {
		return err
	}
	installed, err := settleNames(cmd.ErrOrStderr(), root, cfg.Extensions, []namedManifest{{m: m, repo: repo, path: path}}, extInstallSwitchSource)
	if err != nil {
		return err
	}
	if err := checkRequirements([]*extension.Manifest{m}); err != nil {
		return err
	}
	warnings, err := checkCommands(root, installed, map[string][]extension.CommandContribution{m.Name: m.Contributes.Commands}, false)
	if err != nil {
		return err
	}
	prev, prevCertain, was := "", false, ""
	at := entryIndex(installed, m.Name)
	if at >= 0 {
		old := &installed[at]
		prev, prevCertain, was = previousSource(old), extension.ValidCommit(old.Commit), old.Was
	}
	targets := cfg.SkillTargets()
	skillWarnings, err := checkSkills(&skillCheck{root: root, installed: installed,
		incoming: map[string]*extension.Manifest{m.Name: m},
		repos:    map[string]gitx.Repo{m.Name: repo}, targets: targets})
	if err != nil {
		return err
	}
	run := skillRun{ctx: cmd.Context(), repo: repo, targets: targets}
	items := []preflightItem{{m: m, manifestDir: filepath.Join(dest, path), prev: prev, prevCertain: prevCertain, force: extInstallForce, run: run}}
	if err := checkDestinations(root, installed, items, targets, false); err != nil {
		return err
	}
	if err := preflightSkills(root, installed, items); err != nil {
		return err
	}
	printCommandWarnings(cmd.ErrOrStderr(), append(warnings, skillWarnings...))
	ref := workspace.ExtensionRef{
		Name:      m.Name,
		Version:   m.Version,
		Source:    source,
		Registry:  regAlias,
		Repo:      repo,
		Path:      filepath.ToSlash(path), // .cg.json is shared across OSes
		Commit:    commit,
		Installed: time.Now().UTC().Format(time.RFC3339),
		Was:       was,
	}
	res, err := reapply(root, filepath.Join(dest, path), m, installed, prev, prevCertain, extInstallForce, run, recordEntry(root, cfg, at, &ref))
	if err != nil {
		return err
	}
	trees.markApplied(&ref)
	newKeptFilesReport(cmd.OutOrStdout(), root, nil).add(m.Name, res.KeptFiles)
	renamed := renameReport{w: cmd.OutOrStdout()}
	defer renamed.finish()
	renamed.add(&ref)

	printInstallSummary(cmd, m, dest, source, qualified, repo, path)
	printFileOutcomes(cmd.OutOrStdout(), m.Name, &res)
	printSkillReport(cmd.OutOrStdout(), cmd.ErrOrStderr(), &res.Skills)
	printGitHookWarnings(cmd.ErrOrStderr(), ensureGitHooks(cmd.Context(), root))
	return nil
}

// reapplyResult is what reapply left for the user: copied files it kept
// because the user changed them, and what it says about skills.
type reapplyResult struct {
	Pending []extension.PendingFile // both sides changed; awaiting `resolve`
	Kept    []string                // dropped by the new version but edited, so not deleted
	// KeptUnknown says cg had no record of what it wrote for the kept files,
	// so it can't tell whether they were edited.
	KeptUnknown bool
	// KeptFiles are files the new version dropped that another installed
	// extension has too, so they were left alone.
	KeptFiles []extension.KeptFile
	Skills    extension.SkillReport
}

// applyOptionsFor builds the options reapply applies m, read from manifestDir,
// with. e is its settled entry (settledEntry), and others are the files the
// workspace's extensions record. report may be nil.
func applyOptionsFor(root, manifestDir string, m *extension.Manifest, e *workspace.ExtensionRef, others map[string]extension.InstallPaths, prevSource string, prevCertain, force bool, run skillRun, report *extension.SkillReport) (extension.ApplyOptions, error) {
	old, err := extension.EntryLedger(root, e)
	if err != nil {
		return extension.ApplyOptions{}, fmt.Errorf("reading ledger for %q: %w", e.InstalledAs(), err)
	}
	if old == nil && e.Was != "" { // settleNames saw it
		return extension.ApplyOptions{}, cgerr.New(cgerr.ExitUsage, "the ledger of %q is gone since this run started; restore .cg/ext/%s.json from git", e.Was, e.Was)
	}
	opts := extension.ApplyOptions{
		Old: old, Others: others, Force: force, NotesIndex: notesIndexRel(root),
		SkillTargets: run.targets, SkillMode: run.mode, Context: run.ctx,
		ExtensionName: m.Name, Repo: run.repo, SkillReport: report,
	}
	if old != nil && !old.HasContentIDs() {
		opts.LegacyBases = extension.LegacyBases(prevSource)
		opts.LegacyCertain = prevCertain
	}
	extension.SettleRenames(root, manifestDir, m, &opts)
	return opts, nil
}

// reapply applies m's contributions into the workspace, reverses those that a
// prior install of the same extension shipped and the new manifest drops, writes
// the ledger, and calls record, which writes .cg.json (recordEntry). Install,
// update and cg init all go this way.
//
// It is done only once record is: when any step fails, every file is put back,
// so the prior install stays as it was (#440 C6). The order matters for a run
// that is cut off instead: until .cg.json has the new entry, the old ledger is
// there for it, so the same command run again finishes the work (C7). The old
// ledger of a renamed extension goes last.
//
// Copied files the user changed are kept (see extension.ApplyWith). prevSource
// is the manifest dir of the version being replaced, used as the base for a
// ledger that predates recorded file blobs, and prevCertain says it is exactly
// the commit that was installed;
// force overwrites unrecorded files in the way. installed are the settled
// entries: a dropped file another of them has is kept.
func reapply(root, manifestDir string, m *extension.Manifest, installed []workspace.ExtensionRef, prevSource string, prevCertain, force bool, run skillRun, record func() error) (reapplyResult, error) {
	var res reapplyResult
	entry := settledEntry(installed, m.Name)
	opts, err := applyOptionsFor(root, manifestDir, m, entry, extension.RecordedPaths(root, installed), prevSource, prevCertain, force, run, &res.Skills)
	if err != nil {
		return res, err
	}
	old := opts.Old
	// A broken block in the old index would fail its reversal after the new
	// files are written; refuse while nothing has changed.
	if err := extension.CheckIndexRows(root, old); err != nil {
		return res, cgerr.New(cgerr.ExitUsage, "notes index for %q: %v", m.Name, err)
	}
	var undo extension.Undo
	opts.Undo = &undo
	ledger, err := extension.ApplyWith(root, manifestDir, m, opts)
	if err != nil {
		return res, cgerr.New(cgerr.ExitUsage, "applying contributions for %q: %v", m.Name, err)
	}
	if old != nil && !old.HasContentIDs() {
		// The base for reversing dropped files too. Set only after applying:
		// ApplyWith must see that the old ledger had no recorded files.
		old.Files = opts.LegacyBases
		res.KeptUnknown = old.Files == nil
	}
	if orphan := extension.OrphanLedger(root, old, ledger); orphan != nil {
		orphan = extension.KeepOthersFiles(root, orphan, opts.Others, &res.Skills)
		kept, rerr := extension.Reverse(root, orphan)
		if rerr != nil {
			return res, undo.Restore(fmt.Errorf("removing dropped contributions for %q: %w", m.Name, rerr))
		}
		res.Kept = kept
	}
	res.KeptFiles = res.Skills.KeptFiles
	if err := ledger.Save(root); err != nil {
		return res, undo.Restore(fmt.Errorf("writing ledger for %q: %w", m.Name, err))
	}
	if err := record(); err != nil {
		return res, undo.Restore(err)
	}
	if entry.Was != "" {
		// The rename counts as done. A ledger that can't be deleted now is
		// deleted by the next run (RemoveLeftoverLedgers).
		_ = extension.RemoveLedger(root, entry.Was)
	}
	res.Pending = ledger.Pending
	return res, nil
}

// notesIndexRel is the workspace's notes index, as .cg.json names it, or the
// default one. A path that leaves the workspace gives "", so no rows are
// written.
func notesIndexRel(root string) string {
	rel := extension.DefaultNotesIndex
	if cfg, err := workspace.Detect(root); err == nil && cfg != nil {
		if p, ok := cfg.Indexes[dirNotes]; ok {
			rel = p
		}
	}
	clean, err := extension.CleanSubdir(rel)
	if err != nil {
		return ""
	}
	return filepath.ToSlash(clean) // the ledger records slash paths
}

// previousSource is the manifest dir of the version a workspace entry records,
// or "" when its path or name is invalid.
func previousSource(ref *workspace.ExtensionRef) string {
	path, err := extension.CleanSubdir(ref.Path)
	src := extension.SourceRoot(ref)
	if err != nil || src == "" {
		return ""
	}
	return filepath.Join(src, path)
}

// printFileOutcomes tells the user which copied files reapply left alone.
func printFileOutcomes(w io.Writer, name string, res *reapplyResult) {
	for _, p := range res.Pending {
		why := "the extension changed it too"
		if p.Base == "" || p.UncertainBase {
			why = "it differs from the extension's version, and cg can't tell exactly what it installed"
		}
		// The name and path come from the extension's manifest or the ledger.
		if !session.CommandArg(name) || !session.CommandArg(p.Dest) {
			_, _ = fmt.Fprintf(w, "  kept your %s: %s; see cg extension diff, then cg extension resolve --merge|--keep|--take "+
				"(the extension name or path holds characters cg doesn't print, shown as ?, or starts with -, so no command is given)\n", session.Neutralise(p.Dest), why)
			continue
		}
		ext, dest := session.ShellWord(name), session.ShellWord(p.Dest)
		_, _ = fmt.Fprintf(w, "  kept your %s: %s; see `cg extension diff %s %s`, then `cg extension resolve %s %s --merge|--keep|--take`\n",
			p.Dest, why, ext, dest, ext, dest)
	}
	why := "you changed it"
	if res.KeptUnknown {
		why = "cg can't tell whether you changed it"
	}
	for _, k := range res.Kept {
		_, _ = fmt.Fprintf(w, "  kept %s: the extension no longer ships it, but %s; delete it yourself if it's not needed\n", session.Neutralise(k), why)
	}
}

// gitHooksWait is how long a check of the git hooks waits for another one. Such a
// check takes a fraction of a second.
const gitHooksWait = 5 * time.Second

// gitHooksWaitAtStart is gitHooksWait for a session start whose hook began at
// started: it ends early enough for the hook to finish.
func gitHooksWaitAtStart(started time.Time) time.Duration {
	return min(gitHooksWait, time.Until(started.Add(namesLimits.hook)))
}

// ensureGitHooks is ensureGitHooksWithin with the usual wait.
func ensureGitHooks(ctx context.Context, dir string) []string {
	return ensureGitHooksWithin(ctx, dir, gitHooksWait)
}

// ensureGitHooksWithin reconciles the git-hook dispatchers of the repository
// containing dir with the scripts extensions contributed, approving only those
// that match an installed extension's machine-local clone (see package
// githooks), and returns what the user should be told. Callers run it after
// .cg.json records the extensions, since that is what approval reads. It waits up
// to wait for another cg command that does the same.
func ensureGitHooksWithin(ctx context.Context, dir string, wait time.Duration) []string {
	res, err := githooks.Ensure(ctx, dir, wait, func(ctx context.Context, root string) (map[string]string, error) {
		// A file that can't be read is an error, not a workspace without
		// extensions: that would take the installed hooks away.
		cfg, err := workspace.Inspect(root)
		if workspace.Unreadable(err) {
			return nil, fmt.Errorf("reading %s: %w", workspace.ConfigFile, err)
		}
		if err != nil {
			return nil, nil
		}
		return extension.TrustedGitHookScripts(ctx, root, cfg.Extensions)
	})
	root := res.Root
	var msgs []string
	switch {
	case err == nil:
	case errors.Is(err, githooks.ErrHooksPath):
		msgs = append(msgs, fmt.Sprintf("core.hooksPath is set, so cg did not install a dispatcher for the git-hook scripts in %s; unset core.hooksPath, or run those scripts from your own hooks", githooks.DirRel))
	default:
		msgs = append(msgs, "git hooks: "+session.Neutralise(err.Error()))
	}
	for _, skipped := range res.Skipped {
		msgs = append(msgs, "git hooks: "+session.Neutralise(skipped.Error()))
	}
	if res.Unprotected != nil {
		msgs = append(msgs, "git hooks: changed without protection against another cg command at the same time: "+session.Neutralise(res.Unprotected.Error()))
	}
	if len(res.Unapproved) > 0 {
		if inLinkedWorktree(ctx, dir, root) {
			// install and update copy the new scripts into this worktree, but
			// the dispatcher runs the main worktree's copies, which still differ.
			msgs = append(msgs, fmt.Sprintf("git-hook scripts in the main worktree (%s) that will not run, because they do not match an extension installed on this machine: %s; you ran this in a linked worktree, so the scripts it installed or updated are approved once its changes land in the main worktree and a cg command runs there (every session start does)", session.Neutralise(root), session.Neutralise(strings.Join(res.Unapproved, ", "))))
		} else {
			msgs = append(msgs, fmt.Sprintf("git-hook scripts that will not run, because they do not match an extension installed on this machine: %s; cg extension install or update for the extension that ships them approves them", session.Neutralise(strings.Join(res.Unapproved, ", "))))
		}
	}
	if len(res.BadNames) > 0 {
		msgs = append(msgs, fmt.Sprintf("git-hook scripts that are not approved and will not run, because their name has a control character: %s; the extension's author has to rename them", session.Neutralise(strings.Join(res.BadNames, ", "))))
	}
	return msgs
}

// inLinkedWorktree reports whether dir lies in a worktree other than the main
// one at root.
func inLinkedWorktree(ctx context.Context, dir, root string) bool {
	top := gitx.ShowToplevel(ctx, dir)
	return top != "" && canonicalPath(top) != canonicalPath(root)
}

// canonicalPath resolves symlinks (macOS /var vs /private/var) so two spellings
// of one directory compare equal; it falls back to the cleaned path.
func canonicalPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// commandContext returns cmd's context, or context.Background() when cmd is
// nil or was not run through Execute (tests call some RunE functions directly).
func commandContext(cmd *cobra.Command) context.Context {
	if cmd != nil {
		if ctx := cmd.Context(); ctx != nil {
			return ctx
		}
	}
	return context.Background()
}

// commandOut returns cmd's output writer, or stdout() when cmd is nil.
func commandOut(cmd *cobra.Command) io.Writer {
	if cmd != nil {
		return cmd.OutOrStdout()
	}
	return stdout()
}

// commandErr returns cmd's error writer, or stderr() when cmd is nil.
func commandErr(cmd *cobra.Command) io.Writer {
	if cmd != nil {
		return cmd.ErrOrStderr()
	}
	return stderr()
}

// printGitHookWarnings writes ensureGitHooks messages as warnings.
func printGitHookWarnings(w io.Writer, msgs []string) {
	for _, m := range msgs {
		_, _ = fmt.Fprintf(w, "warning: %s\n", m)
	}
}

// removeSource deletes a fetched source tree. A variable, so tests can make it
// fail.
var removeSource = os.RemoveAll

// reinstallMissingExtensions restores, for every extension recorded in
// .cg.json, the source this machine is missing (the re-cloned-workspace case)
// and re-applies its contributions. An entry with a recorded commit is
// restored at exactly that commit, so every machine applies the same content.
// An entry without one predates the store: when its legacy clone is missing it
// is installed from the default branch and its commit is recorded. Present
// sources are left as they are. Every source is fetched, and the commands,
// skills and hook paths of the whole set checked, before the first is applied, so a conflict applies
// none. Each one is saved in cfg, the workspace's configuration, as soon as it
// is applied. It returns short descriptions for the init summary, also of those
// restored before an error.
func reinstallMissingExtensions(cmd *cobra.Command, root string, cfg *workspace.Config) (_ []string, retErr error) {
	out := slices.Clone(cfg.Extensions)
	// An entry whose name isn't valid has no source cg will read: stop
	// before anything is fetched or applied.
	for i := range out {
		if !extension.ValidName(out[i].Name) {
			return nil, refusedEntryError(out[i].Name)
		}
	}
	// The trees this run fetches for pinned entries were missing, which is
	// how cg init tells "not restored yet". If it stops with an error, every
	// one of them that some entry didn't get applied from is removed again,
	// so the next cg init restores that entry instead of taking its source
	// for present. (A tree two entries share stays only when both applied.)
	var fetched []string
	fetchedSet := map[string]bool{} // fetched, as a set
	// Sources missing when the run starts. A tree this run creates for an
	// earlier entry (two extensions of one repo at one commit share it,
	// also when the earlier one is legacy) still counts as missing; a tree
	// that was already there is never removed.
	missing := map[string]bool{}
	for i := range out {
		if t := extension.SourceRoot(&out[i]); t != "" {
			if _, err := os.Stat(t); err != nil {
				missing[t] = true
			}
		}
	}
	users := map[string]int{}   // entries to restore from each fetched tree
	applied := map[string]int{} // of them, the ones already applied
	defer func() {
		if retErr == nil {
			return
		}
		for _, t := range fetched {
			if applied[t] == users[t] {
				continue
			}
			if rerr := removeSource(t); rerr != nil {
				// Left in place, the tree would look restored to the next
				// cg init.
				retErr = fmt.Errorf("%w; also couldn't remove %s (%w): remove it before the next cg init --force", retErr, session.Neutralise(t), rerr)
			}
		}
	}()
	type restore struct {
		at          int // index of its entry
		m           *extension.Manifest
		manifestDir string
		prev        string // base for a ledger that predates content ids
		commit      string
		tree        string // the store tree the entry is restored from
	}
	var todo []restore
	// S36b: the skill checks that need no fetched tree run before the first
	// fetch, so after fixing what they report a plain cg init runs again.
	targets, terr := skillTargetsFor(root)
	if terr != nil {
		return nil, cgerr.New(cgerr.ExitUsage, "%v", terr)
	}
	for i := range out {
		e := &out[i]
		if !missing[extension.SourceRoot(e)] {
			continue
		}
		led, lerr := extension.EntryLedger(root, e)
		if lerr != nil {
			return nil, unreadableLedgerError(root, e, lerr)
		}
		if err := extension.CheckSkillPaths(root, targets, led); err != nil {
			return nil, cgerr.New(cgerr.ExitUsage, "extension %q: %v", e.Name, err)
		}
	}
	incoming := map[string][]extension.CommandContribution{}
	for i := range out {
		e := &out[i]
		if !missing[extension.SourceRoot(e)] {
			continue // source present; nothing to restore
		}
		if !gitx.Available() {
			return nil, cgerr.New(cgerr.ExitUsage, "git is required to re-install extension %q", e.Name)
		}
		path, perr := extension.CleanSubdir(e.Path)
		if perr != nil {
			return nil, cgerr.New(cgerr.ExitUsage, "extension %q: %v", e.Name, perr)
		}
		var (
			m      *extension.Manifest
			tree   string
			commit = e.Commit
			err    error
		)
		if extension.ValidCommit(commit) {
			tree, err = extension.FetchTree(cmd.Context(), e.Repo, commit)
			if err != nil {
				return nil, cgerr.New(cgerr.ExitUsage, "restoring %q at %s: %v", e.Name, commit[:12], err)
			}
			if t := extension.SourceRoot(e); !fetchedSet[t] {
				fetchedSet[t] = true
				fetched = append(fetched, t)
			}
			m, err = loadValidManifest(filepath.Join(tree, path))
		} else {
			m, tree, commit, err = installFrom(cmd.Context(), e.Repo, "", path, nil)
		}
		if err != nil {
			return nil, err
		}
		// A pinned commit is exactly what was installed, so its tree is the
		// base for a ledger that predates content ids. A legacy entry's base
		// is gone with its clone, so there is none.
		prev := ""
		if extension.ValidCommit(e.Commit) {
			prev = filepath.Join(tree, path)
		}
		todo = append(todo, restore{at: i, m: m, manifestDir: filepath.Join(tree, path), prev: prev, commit: commit, tree: tree})
		users[tree]++
		incoming[m.Name] = m.Contributes.Commands
	}
	// Before anything is applied; on an error, here and below, the deferred
	// clean-up removes the fetched trees.
	named := make([]namedManifest, len(todo))
	for i, r := range todo {
		e := &out[r.at]
		named[i] = namedManifest{m: r.m, dir: r.manifestDir, repo: e.Repo, path: e.Path, entry: e, restored: extension.ValidCommit(e.Commit)}
	}
	settled, err := settleNames(commandErr(cmd), root, out, named, false)
	if err != nil {
		return nil, err
	}
	// #212 S9: an extension this cg is too old for restores none.
	ms := make([]*extension.Manifest, len(todo))
	for i := range todo {
		ms[i] = todo[i].m
	}
	if err := checkRequirements(ms); err != nil {
		return nil, err
	}
	// S9: every command cg init restores counts as owned, so a built-in
	// namespace only warns.
	warnings, err := checkCommands(root, settled, incoming, true)
	if err != nil {
		return nil, err
	}
	// S23: skill names over the whole set, then each extension's own skill
	// checks, before the first is applied. Reserved names only warn (S20c).
	manifests, repos := map[string]*extension.Manifest{}, map[string]gitx.Repo{}
	var items []preflightItem
	for _, r := range todo {
		repo := settled[r.at].Repo
		manifests[r.m.Name], repos[r.m.Name] = r.m, repo
		items = append(items, preflightItem{m: r.m, manifestDir: r.manifestDir, prev: r.prev, prevCertain: r.prev != "",
			run: skillRun{ctx: commandContext(cmd), repo: repo, mode: extension.SkillsRestore, targets: targets}})
	}
	skillWarnings, err := checkSkills(&skillCheck{root: root, installed: settled, incoming: manifests, repos: repos, targets: targets, restore: true})
	if err != nil {
		return nil, err
	}
	// With the recorded files of those it restores too: two of them may share
	// one, from an older cg.
	if err := checkDestinations(root, settled, items, targets, false); err != nil {
		return nil, err
	}
	if err := preflightSkills(root, settled, items); err != nil {
		return nil, err
	}
	printCommandWarnings(commandErr(cmd), append(warnings, skillWarnings...))
	keptFiles := newKeptFilesReport(commandOut(cmd), root, ms)
	defer func() { keptFiles.finish(retErr) }()
	renamed := renameReport{w: commandOut(cmd)}
	defer renamed.finish()
	var done []string
	for i, r := range todo {
		ref := settled[r.at]
		ref.Commit, ref.Version = r.commit, r.m.Version
		res, err := reapply(root, r.manifestDir, r.m, settled, r.prev, r.prev != "", false, items[i].run, recordEntry(root, cfg, r.at, &ref))
		if err != nil {
			return done, err
		}
		keptFiles.add(r.m.Name, res.KeptFiles)
		printSkillReport(commandOut(cmd), commandErr(cmd), &res.Skills)
		applied[r.tree]++
		renamed.add(&ref)
		settled[r.at] = cfg.Extensions[r.at]
		done = append(done, fmt.Sprintf("extension %q v%s (re-installed at %s)", r.m.Name, session.Neutralise(r.m.Version), r.commit[:12]))
	}
	return done, nil
}

// newTrees are the store trees an install or update created. cg init takes an
// extension whose tree is in the store for restored, so when the run fails,
// drop removes the ones it doesn't need. Trees that were there, or that another
// cg run created, are never among them.
//
// Another cg run can find such a tree and still be reading it when this run
// removes it. That run then fails, or records a commit whose source is missing
// until `cg init --force`. cg init has the same gap.
type newTrees struct {
	dirs    []string
	applied map[string][]string // the extensions of the run applied from each
}

// export is extension.EnsureTree that notes a tree it created. A nil t notes
// nothing.
func (t *newTrees) export(ctx context.Context, repo gitx.Repo, mirror, commit string) (string, error) {
	dir, created, err := extension.ExportTree(ctx, repo, mirror, commit)
	if created && t != nil {
		t.dirs = append(t.dirs, dir)
	}
	return dir, err
}

// markApplied notes that ref, as .cg.json records it now, was applied.
func (t *newTrees) markApplied(ref *workspace.ExtensionRef) {
	if t.applied == nil {
		t.applied = map[string][]string{}
	}
	dir := extension.SourceRoot(ref)
	t.applied[dir] = append(t.applied[dir], ref.Name)
}

// drop removes the trees of a run that ends with err, and returns err with
// whatever couldn't be removed. Without an error it does nothing. A tree an
// extension was applied from stays, so that extension keeps working, unless one
// of the entries the run didn't get to (rest) records it too: that one would
// look restored. The error then says which extensions have no source until
// cg init --force restores them.
func (t *newTrees) drop(err error, rest []workspace.ExtensionRef) error {
	if err == nil {
		return nil
	}
	for _, dir := range t.dirs {
		applied := t.applied[dir]
		if len(applied) > 0 && !slices.ContainsFunc(rest, func(e workspace.ExtensionRef) bool { return extension.SourceRoot(&e) == dir }) {
			continue
		}
		if rerr := removeSource(dir); rerr != nil {
			err = fmt.Errorf("%w; also couldn't remove %s (%w): remove it before the next cg init --force", err, session.Neutralise(dir), rerr)
			continue
		}
		for _, name := range applied {
			err = fmt.Errorf("%w\nextension %q was applied, but its source was removed again, because an extension that wasn't applied records the same one; whatever it runs from there (commands, launcher, git hooks) won't run until you fix the error above and run `cg init --force`", err, name)
		}
	}
	return err
}

// installFrom fetches repo into the machine-shared store, resolves ref (empty
// means the default branch) to a commit, exports that commit's tree, and reads
// and validates the manifest at <tree>/<path> (path empty = repo root). It
// returns the manifest, the tree root and the commit. It does not touch the
// workspace: callers apply the contributions and record the .cg.json entry.
// trees, unless nil, gets the tree when this call created it.
func installFrom(ctx context.Context, repo gitx.Repo, ref, path string, trees *newTrees) (m *extension.Manifest, tree, commit string, err error) {
	mirror, err := extension.EnsureMirror(ctx, repo, true)
	if err != nil {
		return nil, "", "", cgerr.New(cgerr.ExitUsage, "fetching %s: %v", session.Neutralise(repo.String()), err)
	}
	commit, err = extension.ResolveCommit(ctx, mirror, ref)
	if err != nil {
		return nil, "", "", cgerr.New(cgerr.ExitUsage, "resolving %s: %v", session.Neutralise(repo.String()), repo.RedactErr(err))
	}
	tree, err = trees.export(ctx, repo, mirror, commit)
	if err != nil {
		return nil, "", "", fmt.Errorf("exporting %s at %s: %w", session.Neutralise(repo.String()), commit[:12], repo.RedactErr(err))
	}
	m, err = loadValidManifest(filepath.Join(tree, path))
	if err != nil {
		return nil, "", "", err
	}
	return m, tree, commit, nil
}

// loadValidManifest reads and validates the manifest in dir. Its name is checked
// for the whole run at once, by settleNames.
func loadValidManifest(dir string) (*extension.Manifest, error) {
	m, err := extension.LoadManifest(dir)
	if err != nil {
		return nil, cgerr.New(cgerr.ExitUsage, "reading %s: %v", extension.ManifestFile, err)
	}
	if err := m.Validate(); err != nil {
		return nil, cgerr.New(cgerr.ExitUsage, "invalid %s: %v", extension.ManifestFile, err)
	}
	return m, nil
}

// checkRequirements refuses the run when this cg is older than any of ms
// requires (requires.cg), naming each such extension on its own line, so one
// update of cg fixes the whole run. Callers check before applying anything.
// --force doesn't skip it: the extension is known not to work on this cg.
func checkRequirements(ms []*extension.Manifest) error {
	var lines []string
	for _, m := range ms {
		if need, have, unmet := extension.UnmetRequirement(m, Version); unmet {
			lines = append(lines, extension.RequirementMessage(m.Name, need, have))
		}
	}
	if len(lines) == 0 {
		return nil
	}
	return cgerr.New(cgerr.ExitUsage, "%s", strings.Join(lines, "\n"))
}

// resolveQualified resolves alias to its registry source, fetches that one
// catalogue, and finds the named extension in it. The alias names exactly one
// source, so resolution is unambiguous — no search across registries.
func resolveQualified(ctx context.Context, cfg *workspace.Config, alias, name string) (*extension.RegistryEntry, error) {
	src, ok := registrySource(cfg, alias)
	if !ok {
		return nil, cgerr.New(cgerr.ExitUsage,
			"unknown registry %q. Configured registries: %s", alias, session.Neutralise(registryAliasList(cfg)))
	}
	idx, err := extension.FetchIndexFrom(ctx, src)
	if err != nil {
		return nil, cgerr.New(cgerr.ExitUsage, "%v", err)
	}
	entry, ok := idx.Find(name)
	if !ok {
		// cg's own extensions keep their plain names in cg's catalogue.
		if plain, cut := strings.CutPrefix(name, extension.ReservedPrefix); cut && alias == extension.BuiltinRegistryAlias {
			if _, listed := idx.Find(plain); listed {
				return nil, cgerr.New(cgerr.ExitUsage, "extension %q not found in registry %q; use %s/%s", name, alias, alias, plain)
			}
		}
		return nil, cgerr.New(cgerr.ExitUsage,
			"extension %q not found in registry %q; pass a repo URL to install directly", name, alias)
	}
	return entry, nil
}

// registrySource resolves a registry alias to its source string. The "cg"
// builtin alias is immutable: it resolves to the env override if set (a test /
// fork hook), else the public default — and is deliberately NOT overridable via
// .cg.json. That keeps cg/<name> a trustworthy reference to the public
// catalogue: a committed or tampered workspace config can't silently repoint it
// to another registry (which would reintroduce the name-shadowing risk that
// fully-qualified names exist to prevent). Any other alias is resolved from
// .cg.json registries.
func registrySource(cfg *workspace.Config, alias string) (gitx.Repo, bool) {
	if alias == extension.BuiltinRegistryAlias {
		return extension.RegistryURL(), true
	}
	if cfg != nil {
		if src, ok := cfg.Registries[alias]; ok && strings.TrimSpace(src.Raw()) != "" {
			return src, true
		}
	}
	return gitx.Repo{}, false
}

// registryAliasList returns the configured registry aliases (plus the builtin
// "cg") as a sorted, comma-joined string for error messages.
func registryAliasList(cfg *workspace.Config) string {
	seen := map[string]bool{extension.BuiltinRegistryAlias: true}
	aliases := []string{extension.BuiltinRegistryAlias}
	if cfg != nil {
		for a := range cfg.Registries {
			if !seen[a] {
				seen[a] = true
				aliases = append(aliases, a)
			}
		}
	}
	sort.Strings(aliases)
	return strings.Join(aliases, ", ")
}

func runExtList(cmd *cobra.Command, _ []string) error {
	cmd.SilenceUsage = true
	root, err := workspaceRoot(cmd)
	if err != nil {
		return err
	}
	cfg, err := workspace.Detect(root)
	if err != nil {
		return err
	}
	var exts []workspace.ExtensionRef
	if cfg != nil {
		exts = cfg.Extensions
	}
	out := cmd.OutOrStdout()
	listed := make([]listedExtension, len(exts))
	for i := range exts {
		listed[i] = listedExtension{ExtensionRef: exts[i], Commands: []listedCommand{}, Skills: []listedSkill{}}
		// #212 S13c: read for every extension, with or without a ledger.
		dir, m, verr := verifiedManifest(&exts[i])
		if verr == nil {
			if need, have, unmet := extension.UnmetRequirement(m, Version); unmet {
				listed[i].RequirementUnmet = extension.RequirementMessage(m.Name, need, have)
				listed[i].requirementReason = extension.RequirementReason(need, have)
			}
		}
		if !extension.ValidName(exts[i].Name) {
			listed[i].LedgerError = errRefusedName.Error()
			continue
		}
		led, lerr := extension.EntryLedger(root, &exts[i])
		if lerr != nil {
			listed[i].LedgerError = lerr.Error()
			continue
		}
		if led == nil {
			continue
		}
		listed[i].Skills = listSkills(led)
		for _, c := range led.Commands {
			lc := listedCommand{Command: c.Command, Binary: c.Binary, ShadowedByBuiltin: builtinFor(c.Command)}
			switch {
			case verr != nil:
				lc.Unverified = verr.Error()
			case !verifiedCommand(dir, m, c):
				lc.Unverified = "its manifest doesn't declare it with that binary, or the binary is missing"
			}
			listed[i].Commands = append(listed[i].Commands, lc)
		}
	}

	if extListJSON {
		enc := json.NewEncoder(session.RawWriter(out))
		enc.SetIndent("", "  ")
		return enc.Encode(listed)
	}

	if len(listed) == 0 {
		_, _ = fmt.Fprintln(out, "no extensions installed")
		return nil
	}
	_, _ = fmt.Fprintf(out, "%-20s %-10s %-12s %s\n", "NAME", "VERSION", "SOURCE", "REPO")
	for i := range listed {
		l := &listed[i]
		// For registry installs show the alias the extension came from (its
		// fully-qualified prefix); direct installs show "direct".
		src := l.Source
		if l.Registry != "" {
			src = "registry:" + l.Registry
		}
		// Every field comes from .cg.json, which anyone can edit.
		_, _ = fmt.Fprintf(out, "%-20s %-10s %-12s %s\n", session.Neutralise(l.Name), session.Neutralise(l.Version),
			session.Neutralise(src), session.Neutralise(l.Repo.String()))
		if len(l.Commands) > 0 {
			cs := make([]string, len(l.Commands))
			for i, c := range l.Commands {
				cs[i] = c.Command
				if c.ShadowedByBuiltin != "" {
					cs[i] += fmt.Sprintf(" (can't run: the built-in \"cg %s\" wins)", c.ShadowedByBuiltin)
				}
				if c.Unverified != "" {
					cs[i] += fmt.Sprintf(" (not verified: %s; it won't run)", c.Unverified)
				}
			}
			_, _ = fmt.Fprintf(out, "  commands: %s\n", session.Neutralise(strings.Join(cs, ", ")))
		}
		if len(l.Skills) > 0 {
			_, _ = fmt.Fprintf(out, "  skills: %s\n", session.Neutralise(formatSkills(l.Skills)))
		}
		switch {
		case l.LedgerError != "" && !extension.ValidName(l.Name):
			_, _ = fmt.Fprintf(out, "  %s\n", l.LedgerError)
		case l.LedgerError != "":
			_, _ = fmt.Fprintf(out, "  commands: (can't read %s: %s)\n", session.Neutralise(extension.LedgerPath(root, l.Name)), session.Neutralise(l.LedgerError))
		}
		if l.requirementReason != "" {
			_, _ = fmt.Fprintf(out, "  %s\n", l.requirementReason)
		}
	}
	return nil
}

// listedExtension is one row of `cg extension list`: the .cg.json entry and
// the commands its ledger records.
type listedExtension struct {
	workspace.ExtensionRef
	Commands []listedCommand `json:"commands"`
	Skills   []listedSkill   `json:"skills,omitempty"`
	// LedgerError says the extension's ledger can't be read, so its
	// commands are unknown (and dispatch stops on it).
	LedgerError string `json:"ledgerError,omitempty"`
	// RequirementUnmet says this cg is older than the extension's pinned
	// manifest requires (requires.cg), so its commands and launcher don't
	// run: the requirement message. Its commands still count as verified.
	RequirementUnmet string `json:"requirementUnmet,omitempty"`
	// requirementReason is the text line's form of RequirementUnmet.
	requirementReason string
}

// listedCommand is a command an installed extension declares. ShadowedByBuiltin
// names the built-in cg command its namespace resolves to, so the extension's
// command can't run: the built-in wins.
type listedCommand struct {
	Command           string `json:"command"`
	Binary            string `json:"binary"`
	ShadowedByBuiltin string `json:"shadowedByBuiltin,omitempty"`
	// Unverified says why dispatch refuses the entry (S17), "" when it runs.
	Unverified string `json:"unverified,omitempty"`
}

// looksLikeRepoSource reports whether s is a git URL or local path rather than a
// bare registry name. Bare names route to registry resolution.
func looksLikeRepoSource(s string) bool {
	switch {
	case strings.Contains(s, "://"),
		strings.HasPrefix(s, "git@"),
		strings.HasPrefix(s, "github.com/"),
		strings.HasPrefix(s, "/"),
		strings.HasPrefix(s, "./"),
		strings.HasPrefix(s, "../"):
		return true
	}
	// An existing local directory is a valid clone source too.
	if info, err := os.Stat(s); err == nil && info.IsDir() {
		return true
	}
	return false
}

// absLocalRepo returns repo as an absolute, symlink-resolved path when it is
// an existing local directory, and unchanged otherwise (a URL).
func absLocalRepo(repo gitx.Repo) gitx.Repo {
	r := repo.Raw()
	if strings.Contains(r, "://") || strings.HasPrefix(r, "git@") {
		return repo
	}
	if info, err := os.Stat(r); err != nil || !info.IsDir() { //nolint:gosec // the user named this local repo to install from
		return repo
	}
	abs, err := filepath.Abs(r)
	if err != nil {
		return repo
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		return gitx.NewRepo(resolved)
	}
	return gitx.NewRepo(abs)
}

// requireWorkspace resolves the workspace root and its config, erroring when the
// command is not run inside an initialised workspace.
func requireWorkspace(cmd *cobra.Command) (string, *workspace.Config, error) {
	root, err := workspaceRoot(cmd)
	if err != nil {
		return "", nil, err
	}
	cfg, err := workspace.Detect(root)
	if err != nil {
		return "", nil, err
	}
	if cfg == nil {
		return "", nil, cgerr.New(cgerr.ExitUsage, "%s not found in %s; run `cg init` first", workspace.ConfigFile, session.Neutralise(root))
	}
	return root, cfg, nil
}

// requireLockedWorkspace is requireWorkspace for a command that changes the
// workspace: it reads the config once lockWorkspace has the lock.
func requireLockedWorkspace(cmd *cobra.Command) (root string, cfg *workspace.Config, release func(), err error) {
	if root, _, err = requireWorkspace(cmd); err != nil {
		return "", nil, nil, err
	}
	if release, err = lockWorkspace(cmd, root); err != nil {
		return "", nil, nil, err
	}
	locked := root
	if root, cfg, err = requireWorkspace(cmd); err == nil && root != locked {
		err = movedError(locked)
	}
	if err != nil {
		release()
		return "", nil, nil, err
	}
	return root, cfg, release, nil
}

// movedError is for a workspace that isn't at root any more once the lock is there.
func movedError(root string) error {
	return fmt.Errorf("the workspace at %s was moved while this waited, so nothing was changed; run it again", session.Neutralise(root))
}

// realPath returns where p leads, or p when that can't be told.
func realPath(p string) string {
	if at, err := extension.ResolvePath(p); err == nil {
		return at
	}
	return p
}

// lockWorkspace keeps a rename, and every other command that calls it, from
// changing the workspace at root until release is called. A command calls it
// before it reads a file that it writes back later. Without git there is no
// lock, and no rename either.
func lockWorkspace(cmd *cobra.Command, root string) (release func(), err error) {
	if cmd != nil {
		cmd.SilenceUsage = true // a lock that stays busy is no wrong call
	}
	at := realPath(root) // underGit looks at the folders above it
	if !gitx.Available() || !underGit(at) {
		return func() {}, nil
	}
	release, err = worktree.LockWorkspace(commandContext(cmd), at, commandErr(cmd))
	if err != nil {
		return nil, err
	}
	// The command goes on with root, which can be a link that changed meanwhile.
	if realPath(root) != at {
		release()
		return nil, movedError(root)
	}
	return release, nil
}

func printInstallSummary(cmd *cobra.Command, m *extension.Manifest, dest, source, qualified string, repo gitx.Repo, path string) {
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintf(out, "Installed %s v%s — %s\n", m.Name, session.Neutralise(m.Version), session.Neutralise(m.Description))
	if qualified != "" { // the name the user typed; the installed one can differ
		_, _ = fmt.Fprintf(out, "  source:   %s %s (%s)\n", source, qualified, session.Neutralise(repo.String()))
	} else {
		_, _ = fmt.Fprintf(out, "  source:   %s (%s)\n", source, session.Neutralise(repo.String()))
	}
	if path != "" {
		_, _ = fmt.Fprintf(out, "  subdir:   %s\n", session.Neutralise(filepath.ToSlash(path)))
	}
	_, _ = fmt.Fprintf(out, "  location: %s\n", session.Neutralise(dest))

	c := m.Contributes
	declared := []string{}
	add := func(n int, label string) {
		if n > 0 {
			declared = append(declared, fmt.Sprintf("%d %s", n, label))
		}
	}
	add(len(c.ClaudeMDSections), "CLAUDE.md section(s)")
	add(len(c.Gitignore), ".gitignore block(s)")
	add(len(c.Notes), "note(s)")
	add(len(c.Hooks), "hook(s)")
	add(len(c.GitHooks), "git hook script(s)")
	add(len(c.Commands), "command(s)")
	add(len(c.Launcher), "launcher")
	add(len(c.Templates), "template(s)")
	add(len(c.Skills), "skill(s)")
	if len(declared) == 0 {
		_, _ = fmt.Fprintln(out, "  no contributions")
		return
	}
	_, _ = fmt.Fprintf(out, "  applied: %s\n", strings.Join(declared, ", "))
}

func runExtRemove(cmd *cobra.Command, args []string) error {
	cmd.SilenceUsage = true
	name := args[0]

	root, cfg, release, err := requireLockedWorkspace(cmd)
	if err != nil {
		return err
	}
	defer release()
	ref, ok := findExtension(cfg, name)
	if !ok {
		return notInstalledError(cfg, name)
	}
	if err := removeLeftoverLedgers(cmd.ErrOrStderr(), root, cfg.Extensions); err != nil {
		return err
	}
	if !extension.ValidName(name) {
		// No path is built from such a name: only the entry goes.
		cfg.RemoveExtension(name)
		if err := cfg.Save(root); err != nil {
			return fmt.Errorf("updating %s: %w", workspace.ConfigFile, err)
		}
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Removed %s from %s; its name isn't a valid extension name, so cg read and deleted nothing else\n",
			session.Neutralise(name), workspace.ConfigFile)
		return nil
	}

	// Reverse what the install applied to this workspace, recorded in the ledger,
	// then drop the ledger file.
	ledger, err := extension.EntryLedger(root, ref)
	if err != nil {
		return fmt.Errorf("reading ledger for %q: %w", name, err)
	}
	if ledger != nil {
		if !ledger.HasContentIDs() {
			ledger.Files = extension.LegacyBases(previousSource(ref))
		}
		if err := extension.CheckRecorded(root, ledger); err != nil {
			return cgerr.New(cgerr.ExitUsage, "removing %q: %v; nothing was removed", name, err)
		}
		// Skill files first: an uncommitted edit stops the remove before
		// anything is deleted (S35).
		var skills extension.SkillReport
		others := extension.RecordedPaths(root, cfg.Extensions)
		if err := extension.RemoveSkills(root, ledger, &extension.ApplyOptions{Context: cmd.Context(), ExtensionName: name, Others: others}, &skills); err != nil {
			return cgerr.New(cgerr.ExitUsage, "removing skills of %q: %v", name, err)
		}
		ledger = extension.KeepOthersFiles(root, ledger, others, &skills)
		printSkillReport(cmd.OutOrStdout(), cmd.ErrOrStderr(), &skills)
		kept, rerr := extension.Reverse(root, ledger)
		if rerr != nil {
			return fmt.Errorf("reversing contributions for %q: %w", name, rerr)
		}
		for _, k := range kept {
			_, _ = fmt.Fprintf(cmd.OutOrStdout(), "  kept %s: you changed it since install; delete it yourself if it's not needed\n", session.Neutralise(k))
		}
		newKeptFilesReport(cmd.OutOrStdout(), root, nil).add(name, skills.KeptFiles)
		if rmErr := extension.RemoveLedger(root, name); rmErr != nil {
			return fmt.Errorf("removing ledger for %q: %w", name, rmErr)
		}
	}

	repo := ref.Repo // ref points into cfg
	cfg.RemoveExtension(name)
	if err := cfg.Save(root); err != nil {
		return fmt.Errorf("updating %s: %w", workspace.ConfigFile, err)
	}
	printGitHookWarnings(cmd.ErrOrStderr(), ensureGitHooks(cmd.Context(), root))

	out := cmd.OutOrStdout()
	_, _ = fmt.Fprintf(out, "Removed %s from this workspace\n", session.Neutralise(name))
	// The store's trees are shared by every workspace on the machine and keyed
	// by commit, so they stay; --purge deletes only a legacy name-keyed clone.
	for _, clone := range legacyClones(cmd.Context(), cfg, name, repo) {
		if _, err := os.Stat(clone); err != nil {
			continue
		}
		if extRemovePurge {
			if err := os.RemoveAll(clone); err != nil {
				return fmt.Errorf("purging clone %s: %w", session.Neutralise(clone), err)
			}
			_, _ = fmt.Fprintf(out, "  purged legacy clone: %s\n", session.Neutralise(clone))
		} else {
			_, _ = fmt.Fprintf(out, "  legacy clone left in place: %s (use --purge to delete)\n", session.Neutralise(clone))
		}
	}
	return nil
}

// legacyClones returns where the clones of the removed extension name, installed
// from repo, may be: under its name, and for one of cg's own also under the name
// it had before the rename, when the clone there is of the same source and cfg
// has no extension of that name.
func legacyClones(ctx context.Context, cfg *workspace.Config, name string, repo gitx.Repo) []string {
	clones := []string{extension.CloneDir(name)}
	plain, ok := strings.CutPrefix(name, extension.ReservedPrefix)
	if !ok || !extension.ValidName(plain) || !extension.MayKeepReserved(repo) {
		return clones
	}
	if _, used := findExtension(cfg, plain); used {
		return clones
	}
	old := extension.CloneDir(plain)
	// The clone's own file: git would otherwise also look in the user's settings,
	// or in a repository further up.
	config := filepath.Join(old, ".git", "config")
	if from, err := gitx.RunClean(ctx, "", "config", "--file", config, "--get", "remote.origin.url"); err == nil && extension.SameSource(gitx.NewRepo(from), repo) {
		clones = append(clones, old)
	}
	return clones
}

func runExtUpdate(cmd *cobra.Command, args []string) (retErr error) {
	cmd.SilenceUsage = true
	if !gitx.Available() {
		return cgerr.New(cgerr.ExitUsage, "git is required to update extensions")
	}
	root, cfg, release, err := requireLockedWorkspace(cmd)
	if err != nil {
		return err
	}
	defer release()

	first, targets := 0, slices.Clone(cfg.Extensions) // targets[i] is entry first+i
	if len(args) == 1 {
		if first = entryIndex(targets, args[0]); first < 0 {
			return notInstalledError(cfg, args[0])
		}
		targets = targets[first : first+1]
	}
	if len(targets) == 0 {
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), "no extensions installed")
		return nil
	}
	// An entry whose name isn't valid has no source cg will read: stop before
	// anything is fetched.
	for i := range targets {
		if !extension.ValidName(targets[i].Name) {
			return refusedEntryError(targets[i].Name)
		}
	}

	// Resolve every target and check the commands, skills and hook paths of the
	// whole new set before
	// applying any, so a conflict leaves every installed version in place.
	var trees newTrees
	recorded := false // whether the run got to record an extension
	defer func() {
		// Also when a later extension fails: the git hooks of one that was
		// recorded wouldn't run otherwise. After the sources are settled.
		if recorded {
			printGitHookWarnings(cmd.ErrOrStderr(), ensureGitHooks(cmd.Context(), root))
		}
	}()
	rest := slices.Clone(targets) // not applied yet, as recorded before the run
	defer func() { retErr = trees.drop(retErr, rest) }()
	updates := make([]pendingUpdate, len(targets))
	incoming := map[string][]extension.CommandContribution{}
	for i := range targets {
		u, err := resolveUpdate(cmd.Context(), &targets[i], &trees)
		if err != nil {
			return err
		}
		updates[i] = u
		incoming[u.m.Name] = u.m.Contributes.Commands
	}
	named := make([]namedManifest, len(updates))
	for i := range updates {
		u := &updates[i]
		named[i] = namedManifest{m: u.m, dir: u.manifestDir, repo: u.ref.Repo, path: u.ref.Path, entry: &targets[i]}
	}
	installed, err := settleNames(cmd.ErrOrStderr(), root, cfg.Extensions, named, false)
	if err != nil {
		return err
	}
	for i := range updates {
		updates[i].ref = installed[first+i]
	}
	ms := make([]*extension.Manifest, len(updates))
	for i := range updates {
		ms[i] = updates[i].m
	}
	if err := checkRequirements(ms); err != nil {
		return err
	}
	warnings, err := checkCommands(root, installed, incoming, false)
	if err != nil {
		return err
	}
	manifests, repos := map[string]*extension.Manifest{}, map[string]gitx.Repo{}
	skillTargets := cfg.SkillTargets()
	var items []preflightItem
	for i := range updates {
		u := &updates[i]
		manifests[u.ref.Name], repos[u.ref.Name] = u.m, u.ref.Repo
		u.run = skillRun{ctx: cmd.Context(), repo: u.ref.Repo, targets: skillTargets}
		items = append(items, preflightItem{m: u.m, manifestDir: u.manifestDir, prev: previousSource(&u.ref),
			prevCertain: extension.ValidCommit(u.ref.Commit), run: u.run})
	}
	skillWarnings, err := checkSkills(&skillCheck{root: root, installed: installed, incoming: manifests, repos: repos,
		targets: skillTargets, update: true})
	if err != nil {
		return err
	}
	if err := checkDestinations(root, installed, items, skillTargets, true); err != nil {
		return err
	}
	if err := preflightSkills(root, installed, items); err != nil {
		return err
	}
	printCommandWarnings(cmd.ErrOrStderr(), append(warnings, skillWarnings...))

	out := cmd.OutOrStdout()
	keptFiles := newKeptFilesReport(out, root, ms)
	defer func() { keptFiles.finish(retErr) }()
	renamed := renameReport{w: out}
	defer renamed.finish()
	for i := range updates {
		u := &updates[i]
		old := u.ref.Version
		ref := u.ref
		ref.Version = u.m.Version
		ref.Commit = u.commit
		// Recorded one by one, so a later one's failure can't leave an
		// already-applied update out of .cg.json.
		if err := applyUpdate(cmd, root, u, installed, keptFiles, recordEntry(root, cfg, first+i, &ref)); err != nil {
			return err
		}
		installed[first+i] = cfg.Extensions[first+i]
		recorded = true
		trees.markApplied(&ref)
		rest = rest[1:]
		renamed.add(&ref)
		if old == ref.Version {
			_, _ = fmt.Fprintf(out, "%s: already at v%s\n", session.Neutralise(ref.Name), session.Neutralise(ref.Version))
		} else {
			_, _ = fmt.Fprintf(out, "%s: v%s → v%s\n", session.Neutralise(ref.Name), session.Neutralise(old), session.Neutralise(ref.Version))
		}
	}
	return nil
}

// pendingUpdate is an extension's next version, fetched and validated but not
// yet applied.
type pendingUpdate struct {
	ref         workspace.ExtensionRef // the settled entry, with the old version
	m           *extension.Manifest
	manifestDir string
	commit      string
	run         skillRun // set when the run's skill checks are made
}

// resolveUpdate fetches the extension's repo into the store, picks the commit
// to move to, and re-validates the manifest at <tree>/<path>. It doesn't touch
// the workspace; applyUpdate does.
//
// Commit selection depends on layout. A root extension (path == "") is its own
// repo, so its git tags are its releases: take the latest tag, or the default
// branch when untagged. A subdir extension (path != "") shares one repo with
// siblings, so whole-repo tags don't map to a single extension's version:
// take the default branch and let the manifest's version field be the source
// of truth. trees gets the tree when this call created it.
func resolveUpdate(ctx context.Context, ref *workspace.ExtensionRef, trees *newTrees) (pendingUpdate, error) {
	path, err := extension.CleanSubdir(ref.Path)
	if err != nil {
		return pendingUpdate{}, cgerr.New(cgerr.ExitUsage, "extension %q: %v", ref.Name, err)
	}
	mirror, err := extension.EnsureMirror(ctx, ref.Repo, true)
	if err != nil {
		return pendingUpdate{}, cgerr.New(cgerr.ExitUsage, "fetching %q: %v", ref.Name, err)
	}
	target := ""
	if tag := gitx.LatestTag(ctx, mirror); path == "" && tag != "" {
		target = tag
	}
	commit, err := extension.ResolveCommit(ctx, mirror, target)
	if err != nil {
		return pendingUpdate{}, cgerr.New(cgerr.ExitUsage, "resolving %q: %v", ref.Name, err)
	}
	tree, err := trees.export(ctx, ref.Repo, mirror, commit)
	if err != nil {
		return pendingUpdate{}, fmt.Errorf("exporting %q at %s: %w", ref.Name, commit[:12], err)
	}
	manifestDir := filepath.Join(tree, path)
	m, err := loadValidManifest(manifestDir)
	if err != nil {
		return pendingUpdate{}, err
	}
	return pendingUpdate{ref: *ref, m: m, manifestDir: manifestDir, commit: commit}, nil
}

// applyUpdate re-applies the new version's contributions (new manifest first,
// then reverse what it dropped) and records it with record. installed are the
// settled entries, and keptFiles the run's report of the hook files it kept.
func applyUpdate(cmd *cobra.Command, root string, u *pendingUpdate, installed []workspace.ExtensionRef, keptFiles *keptFilesReport, record func() error) error {
	res, err := reapply(root, u.manifestDir, u.m, installed, previousSource(&u.ref), extension.ValidCommit(u.ref.Commit), false, u.run, record)
	if err != nil {
		return err
	}
	printFileOutcomes(cmd.OutOrStdout(), u.ref.Name, &res)
	keptFiles.add(u.ref.Name, res.KeptFiles)
	printSkillReport(cmd.OutOrStdout(), cmd.ErrOrStderr(), &res.Skills)
	return nil
}

// findExtension returns the workspace's recorded entry for name.
func findExtension(cfg *workspace.Config, name string) (*workspace.ExtensionRef, bool) {
	for i := range cfg.Extensions {
		if cfg.Extensions[i].Name == name {
			return &cfg.Extensions[i], true
		}
	}
	return nil, false
}

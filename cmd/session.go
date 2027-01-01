package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/mnemcik/consigliere/internal/autoupdate"
	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/jsonx"
	"github.com/mnemcik/consigliere/internal/known"
	"github.com/mnemcik/consigliere/internal/notice"
	"github.com/mnemcik/consigliere/internal/rename"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
	"github.com/mnemcik/consigliere/internal/worktree"
)

func init() {
	sessionCmd.AddCommand(sessionContentCmd)
	sessionCmd.AddCommand(sessionEndCmd)
	sessionCmd.AddCommand(sessionMarkDirtyCmd)
	sessionCmd.AddCommand(sessionPauseCmd)
	sessionCmd.AddCommand(sessionPullLatestCmd)
	sessionCmd.AddCommand(sessionReleaseCmd)
	sessionCmd.AddCommand(sessionRenameCmd)
	sessionCmd.AddCommand(sessionRepoGateCmd)
	sessionCmd.AddCommand(sessionSetContextCmd)
	sessionCmd.AddCommand(sessionStartGateCmd)
	sessionCmd.AddCommand(sessionStatuslineCmd)
	rootCmd.AddCommand(sessionCmd)
}

var sessionCmd = &cobra.Command{
	Use:   "session",
	Short: "Claude Code hook bodies and session badge state",
	Long: `Bodies for the Claude Code hooks that the framework ships as thin bash
wrappers. Each reads the hook's stdin JSON and writes the hook's expected
stdout; they are designed to never fail the session, so operational problems
are reported in-band rather than via a non-zero exit.`,
}

// sessionEndInput is the SessionEnd hook payload the claim release consumes.
type sessionEndInput struct {
	SessionID string `json:"session_id"`
	CWD       string `json:"cwd"`
}

var sessionEndCmd = &cobra.Command{
	Use:   "end",
	Short: "SessionEnd hook: release a clean, unpaused session claim",
	Long: `Hook body for Claude Code's SessionEnd event (exit, /clear, /resume, logout).
Releases the session's claim unless the session has unwrapped work (dirty) or
paused its project, so cg active stops listing a session that ended without a
wrap. It prints nothing on success, because Claude Code shows a SessionEnd
hook's output to the user.`,
	Args:        cobra.NoArgs,
	RunE:        runSessionEnd,
	Hidden:      true, // invoked by the hook wrapper, not interactively
	Annotations: hookMark(),
}

func runSessionEnd(cmd *cobra.Command, _ []string) error {
	clearSessionGitEnv(cmd)
	cmd.SilenceUsage = true

	var in sessionEndInput
	if err := decodeStdin(cmd.InOrStdin(), &in); err != nil || !session.ValidSessionID(in.SessionID) {
		return nil // malformed / no session — never fail the hook
	}
	cwd := in.CWD
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	// The claim may be in either file (made in another workspace, or in the
	// session's own before moving there): end it in both. A root without the
	// session's file is skipped before EndSession's git calls and lock wait,
	// which share the hook's short time budget.
	for _, r := range sessionStateRoots(cmd.Context(), cwd, hookProjectDir()) {
		if !stateFileExists(cmd.ErrOrStderr(), "end", r.badge, in.SessionID) {
			continue
		}
		if _, err := session.EndSession(r.badge, r.ws, in.SessionID); err != nil {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "cg session end: %v\n", err)
		}
	}
	return nil
}

// repoGateInput is the PreToolUse hook payload the repo-gate consumes.
type repoGateInput struct {
	SessionID string `json:"session_id"`
	CWD       string `json:"cwd"`
	ToolName  string `json:"tool_name"`
	ToolInput struct {
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
		Command      string `json:"command"`
	} `json:"tool_input"`
}

var sessionRepoGateCmd = &cobra.Command{
	Use:   "repo-gate",
	Short: "PreToolUse hook: deny the first write to an external repo's primary clone once per session",
	Long: `Hook body for Claude Code's PreToolUse event on Write, Edit and NotebookEdit
(the Bash half runs inside cg push-policy gate). The first such call per
session whose target is in the primary clone (main worktree) of a repository
other than the session's workspace repo is denied, with a reason that points at
cg worktree create --repo <repo> <slug>; a retry is let through. Anything it
can't decide (malformed input, no session ID, no workspace, a git or file
error) leaves the call alone.`,
	Args:        cobra.NoArgs,
	RunE:        runSessionRepoGate,
	Hidden:      true, // invoked by the hook wrapper, not interactively
	Annotations: hookMark(),
}

func runSessionRepoGate(cmd *cobra.Command, _ []string) error {
	cmd.SilenceUsage = true

	var in repoGateInput
	if err := decodeStdin(cmd.InOrStdin(), &in); err != nil {
		return nil // malformed — never fail the hook
	}
	ctx := cmd.Context()
	ws := hookWorkspace(hookProjectDir())
	if ws.dir == "" {
		return nil
	}
	if deny, ok := session.RepoGate(ctx, hookBadgeRoot(ctx, ws.dir), &session.RepoGateInput{
		SessionID:    in.SessionID,
		CWD:          in.CWD,
		ToolName:     in.ToolName,
		FilePath:     in.ToolInput.FilePath,
		NotebookPath: in.ToolInput.NotebookPath,
		Command:      in.ToolInput.Command,
	}); ok {
		_, _ = fmt.Fprintln(session.RawWriter(cmd.OutOrStdout()), deny) // JSON
	}
	return nil
}

// markDirtyInput is the PostToolUse hook payload the dirty-marker consumes.
type markDirtyInput struct {
	SessionID string `json:"session_id"`
	CWD       string `json:"cwd"`
	ToolInput struct {
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
	} `json:"tool_input"`
}

var sessionMarkDirtyCmd = &cobra.Command{
	Use:         "mark-dirty",
	Short:       "PostToolUse hook: flag the session as having unwrapped work",
	Args:        cobra.NoArgs,
	RunE:        runSessionMarkDirty,
	Hidden:      true, // invoked by the hook wrapper, not interactively
	Annotations: hookMark(),
}

func runSessionMarkDirty(cmd *cobra.Command, _ []string) error {
	clearSessionGitEnv(cmd)
	cmd.SilenceUsage = true

	var in markDirtyInput
	if err := decodeStdin(cmd.InOrStdin(), &in); err != nil || in.SessionID == "" {
		return nil // malformed / no session — never fail the hook
	}

	cwd := in.CWD
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	roots := sessionStateRoots(cmd.Context(), cwd, hookProjectDir())

	// Ignore writes to the badge file itself — framework bookkeeping isn't work.
	filePath := in.ToolInput.FilePath
	if filePath == "" {
		filePath = in.ToolInput.NotebookPath
	}
	for _, r := range roots {
		if session.IsContextPath(r.badge, filePath) {
			return nil
		}
	}

	// Mark the session's file wherever it has one: the work may belong to
	// either claim, or to the worktree record in the session repo root's
	// file, and a file left clean is released at end. An older claim marked
	// too only lingers in cg active until pruned. A root without the file is
	// skipped, so no lock file is left there.
	for _, r := range roots {
		if !stateFileExists(cmd.ErrOrStderr(), "mark-dirty", r.badge, in.SessionID) {
			continue
		}
		if err := session.MarkDirty(r.badge, in.SessionID); err != nil {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "cg session mark-dirty: %v\n", err)
		}
	}
	return nil
}

var sessionPullLatestCmd = &cobra.Command{
	Use:         "pull-latest",
	Short:       "SessionStart hook: fast-forward the main worktree's landing branch",
	Args:        cobra.NoArgs,
	RunE:        runSessionPullLatest,
	Hidden:      true,
	Annotations: hookMark(),
}

func runSessionPullLatest(cmd *cobra.Command, _ []string) error {
	started := time.Now()
	clearSessionGitEnv(cmd)
	cmd.SilenceUsage = true

	// Read in full, so the hook driver never gets a SIGPIPE. First, because the
	// rest can take long or end early.
	var in struct {
		SessionID string `json:"session_id"`
	}
	_ = decodeStdin(cmd.InOrStdin(), &in)
	passProjectOn(in.SessionID, hookProjectDir())

	// The session's workspace, never the current directory's repository: a
	// repository cloned from someone else can carry a .cg.json naming its own
	// landing branch and strategy. With no explicit root there is nothing to
	// pull.
	ws := hookWorkspace(hookProjectDir())
	cwd := ws.dir
	if cwd == "" {
		return nil
	}
	// Claude Code reads one JSON object from a hook, so every part of the
	// report is collected and emitted once, at the end.
	var notices, claudeContext []string
	if n := ws.notice(); n != "" {
		// The path and the error are text from the workspace.
		notices, claudeContext = append(notices, n), append(claudeContext, rename.DataNotice+"\n"+n)
	}
	var pulled session.PullResult
	unreadable := ws.unreadable != nil // or the main worktree's .cg.json, below
	brought := false                   // the pull brought one that can't be read
	defer func() {
		// A fresh clone has the contributed git-hook scripts (versioned) but
		// not the dispatcher in .git/hooks (unversioned); this runs at every
		// session start, so reconcile here and say so only when something is
		// wrong. It runs after the pull, so it approves the scripts the pull
		// brought in, and so does the pending-files check below.
		if msgs := ensureGitHooksWithin(cmd.Context(), cwd, gitHooksWaitAtStart(started)); len(msgs) > 0 {
			notices = append(notices, "cg: "+strings.Join(msgs, "; "))
		}
		if user, claude := pendingFilesNotice(cmd.Context(), cwd); user != "" {
			notices = append(notices, user)
			claudeContext = append(claudeContext, claude)
		}
		// A rename lands by the same settings as the pull goes by.
		if !unreadable {
			// Late, because it can wait for a run.
			user, claude := namesAtStart(cmd.Context(), cwd, started, &pulled, !brought)
			notices, claudeContext = append(notices, user...), append(claudeContext, claude...)
			if !brought {
				user, claude = contentAtStart(cmd.Context(), cwd, started)
				notices, claudeContext = append(notices, user...), append(claudeContext, claude...)
			}
		}
		// Last, because what these return counts as shown, and the hook can be
		// ended while it waits. They are said first.
		user, claude := updatesAtStart(cmd.Context(), cwd, started)
		notices, claudeContext = append(user, notices...), append(claude, claudeContext...)
		emitHookOutput(cmd.OutOrStdout(), strings.Join(notices, "\n"), strings.Join(claudeContext, "\n\n"))
	}()
	root, err := gitx.CommonRoot(cmd.Context(), cwd)
	if err != nil {
		return nil // in no git repository, or git can't say: nothing to pull
	}
	// The landing branch and strategy are those of the main worktree's .cg.json.
	// When it can't be read, or the session workspace's can't, nobody knows which
	// branch to pull, or that none is wanted.
	cfg, cfgErr := workspace.Inspect(root)
	switch {
	case ws.unreadable != nil: // the notice above names the file
		notices = append(notices, "Auto-pull skipped until that is fixed.")
		return nil
	case workspace.Unreadable(cfgErr):
		unreadable = true
		notices = append(notices, "Auto-pull skipped: "+cantReadConfig(root, cfgErr)+".")
		return nil
	}
	landingBranch := cfg.WorktreeSettings().LandingBranch
	// A landing branch that isn't a plain branch name is never passed to
	// git: say so and skip the pull.
	if verr := worktree.CheckConfiguredLandingBranch(cmd.Context(), root, landingBranch); verr != nil {
		notices = append(notices, "Auto-pull skipped: "+verr.Error())
		return nil
	}
	// Local landing moves the main worktree's branch itself, so there is
	// nothing to pull, and no origin to fetch from.
	if worktree.EffectiveStrategy(cmd.Context(), root, cfg.ConfiguredLandingStrategy()) == workspace.StrategyLocal {
		return nil
	}

	// Without waiting: the hook has little time. Any other failure to lock is no
	// reason not to pull.
	release, err := worktree.TryLockWorkspace(cmd.Context(), cwd)
	if errors.Is(err, worktree.ErrBusy) {
		notices = append(notices, "Auto-pull skipped: "+err.Error()+". The next session start tries again.")
		return nil
	}
	if err == nil {
		defer release()
	}
	pulled = session.PullLatest(cmd.Context(), cwd, landingBranch)
	if pulled.SystemMessage != "" {
		notices = append(notices, pulled.SystemMessage)
	}
	// The pull can have brought a .cg.json that can't be read. No rename starts
	// then, as when the file was there before: also not for a workspace in a
	// folder of its repository, which would land by its own file. The files that a
	// pulled rename left behind are still moved: no later start does it.
	if ws = hookWorkspace(hookProjectDir()); ws.unreadable != nil {
		brought = true
		n := ws.notice()
		notices, claudeContext = append(notices, n), append(claudeContext, rename.DataNotice+"\n"+n)
	} else if _, err := workspace.Inspect(root); workspace.Unreadable(err) {
		brought = true
		notices = append(notices, cantReadConfig(root, err)+". Until that is fixed, session start pulls nothing and renames nothing.")
	}
	return nil
}

// takeNotice is a variable for a test.
var takeNotice = notice.Take

// updatesAtStart returns what is new since the last session start: an update of cg,
// and a change that cg made to the workspace in the background. Each is returned
// once.
func updatesAtStart(ctx context.Context, dir string, started time.Time) (user, claude []string) {
	// After a slow pull or a long wait for a rename, the record is for the next start.
	ctx, cancel := context.WithDeadline(ctx, started.Add(namesLimits.hook+namesLimits.late))
	defer cancel()
	r := takeNotice(ctx, dir) // first, because it runs git
	u, c := autoupdate.SessionNotice(Version)
	user, claude = texts(u), texts(c)
	if r != nil {
		user, claude = append(user, texts(r.User)...), append(claude, texts(r.Claude)...)
	}
	return user, claude
}

// pendingFilesNotice reports extension files that both the user and the
// extension changed (see `cg extension pending`). It returns a one-line notice
// for the user, and context for Claude: Claude raises the files with the user
// and recommends how to settle each. Both are empty when nothing is pending.
func pendingFilesNotice(ctx context.Context, dir string) (user, claude string) {
	root, err := gitx.CommonRoot(ctx, dir)
	if err != nil {
		return "", ""
	}
	cfg, err := workspace.Detect(root)
	if err != nil || cfg == nil {
		return "", ""
	}
	rows := pendingRows(extension.PendingAll(root, cfg.Extensions))
	if len(rows) == 0 {
		return "", ""
	}
	const maxListed = 30
	var list []string
	for i, r := range rows {
		if i == maxListed {
			list = append(list, fmt.Sprintf("and %d more (`cg extension pending` lists all)", len(rows)-maxListed))
			break
		}
		list = append(list, session.Neutralise(r.Extension+" "+r.File))
	}
	files := strings.Join(list, ", ")
	user = fmt.Sprintf("cg: %d extension file(s) differ from the extension's version and need your decision: %s", len(rows), files)
	// The procedure comes first, so a long file list can never push it out of
	// what Claude reads.
	claude = `cg: some contributed extension files were changed both by the user and by the extension, so cg kept the user's version and is waiting for a decision. Raise this with the user now, one file at a time. Nothing changes until they decide.
1. Run ` + "`cg extension diff <extension> <file>`" + `. It shows the extension's change and the user's change, both against what cg installed, and whether a three-way merge is clean. It also says when the installed version is uncertain or unknown, or the user deleted the file.
2. Recommend one option, with a one-line reason:
   - merge (` + "`cg extension resolve <extension> <file> --merge`" + `) when the two changes don't overlap and the merge is clean; check the merged result makes sense (valid JSON or YAML where the file is one). It is refused unless the merge is clean.
   - keep (` + "`--keep`" + `) when the user's change deliberately overrides what the extension changed.
   - take (` + "`--take`" + `) when the user's change was incidental or is now obsolete.
3. Run the option the user chooses. Each makes the extension's version the new baseline, so the file is raised again only when the extension changes it again.

Files: ` + files
	return user, claude
}

// emitHookOutput writes the hook's single JSON object: systemMessage for the
// user and, when set, additionalContext for Claude. It writes nothing when
// both are empty.
func emitHookOutput(w io.Writer, systemMessage, additionalContext string) {
	if systemMessage == "" && additionalContext == "" {
		return
	}
	// Both texts carry git output, error text and names from files: each line
	// is neutralised, keeping the line breaks and tabs.
	systemMessage, additionalContext = session.NeutraliseLines(systemMessage), session.NeutraliseLines(additionalContext)
	type specific struct {
		HookEventName     string `json:"hookEventName"`
		AdditionalContext string `json:"additionalContext"`
	}
	out := struct {
		SystemMessage      string    `json:"systemMessage,omitempty"`
		HookSpecificOutput *specific `json:"hookSpecificOutput,omitempty"`
	}{SystemMessage: systemMessage}
	if additionalContext != "" {
		out.HookSpecificOutput = &specific{HookEventName: "SessionStart", AdditionalContext: additionalContext}
	}
	data, err := json.Marshal(out)
	if err != nil {
		return
	}
	_, _ = fmt.Fprintln(session.RawWriter(w), string(data))
}

var (
	setContextSessionID string
	setContextArea      string
	setContextProject   string
	setContextWorktree  string
)

var sessionSetContextCmd = &cobra.Command{
	Use:   "set-context",
	Short: "Record the session's area and project (status-line badge) or its worktree",
	Long: `Writes the area and project a session is working on to its badge state
file (.claude/session-context/<session-id>.json under the main worktree root
of the session's workspace: CG_WORKSPACE, else the current one; another workspace
the agent is in counts once a session was started in it on this machine),
creating it when absent. The status line renders the badge from this file and
cg active lists sessions from it. Run it once the session-start gate's area and
project are confirmed, and again whenever the session switches either one.
Existing fields such as the dirty flag are preserved; a hold (cg hold) ends with
a new area and project. It refuses to run
outside a Consigliere workspace. The session ID must match [A-Za-z0-9_-]+.
The file format is described in docs/cg-subcommands.md, "Session badge file".

When the project is paused (projects/<project>/resume.md exists in any worktree
of the workspace), this session is resuming it, so the pausing session's claim
is released, and the path of each resume.md is printed, with the worktree that
holds the paused work. If cg can't check every worktree, for example because git
doesn't answer within 5 seconds, a warning on stderr says so: the project can
then be paused without a notice, so run the command again before starting work.

A project or area that isn't a valid name is recorded with a warning on stderr;
the next major version of cg refuses it. cg migrate names lists such names, and
cg migrate names --apply renames them, in a commit that it lands (by a push or
a pull request where the workspace lands that way).

--worktree records the session's worktree, so the workspace's extension
commands write there when the session runs them from other directories. cg
worktree create records it already; use this when the workspace's own scripts
create worktrees. The path must be one of the workspace repository's linked
worktrees (in git worktree list, and not the main checkout, so writers are
never sent there). It may be given alone, or with --area and --project.

` + sessionIDHelp,
	Example: `  cg session set-context --session-id 1b2c... --area platform --project api-gateway
  cg session set-context --worktree "$(pwd)"`,
	Args: cobra.NoArgs,
	RunE: runSessionSetContext,
}

func init() {
	f := sessionSetContextCmd.Flags()
	f.StringVar(&setContextSessionID, "session-id", "", "session ID (shown in the session-start gate; see below for defaults)")
	f.StringVar(&setContextArea, "area", "", "area slug the session works in")
	f.StringVar(&setContextProject, "project", "", "project slug the session works on")
	f.StringVar(&setContextWorktree, "worktree", "", "path of the session's worktree (one of the repository's linked worktrees, not the main checkout)")
	sessionSetContextCmd.MarkFlagsRequiredTogether("area", "project")
	sessionReleaseCmd.Flags().StringVar(&releaseSessionID, "session-id", "", "session ID (see below for defaults)")
	sessionPauseCmd.Flags().StringVar(&pauseSessionID, "session-id", "", "session ID (see below for defaults)")
}

var pauseSessionID string

var sessionPauseCmd = &cobra.Command{
	Use:   "pause",
	Short: "Mark the session as the one that paused its project (pause-mode wrap)",
	Long: `Sets the pause marker on the session's badge, so cg active, the resume
hand-over and the SessionEnd hook can tell the session that paused a project
from another session that worked on it. Run it when a session pauses, which
the pause-mode wrap does after writing resume.md. The session keeps its claim.
A session without a badge file is left alone. A hold (cg hold) ends. Claiming a
project with cg session set-context clears the marker.

` + sessionIDHelp,
	Example: `  cg session pause --session-id 1b2c...`,
	Args:    cobra.NoArgs,
	RunE:    runSessionPause,
}

func runSessionPause(cmd *cobra.Command, _ []string) error {
	clearSessionGitEnv(cmd)
	cmd.SilenceUsage = true
	id := resolveSessionID(pauseSessionID)
	if !session.ValidSessionID(id) {
		return fmt.Errorf("invalid or missing session ID %q (pass --session-id or set CG_SESSION_ID)", id)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	view := viewSession(cwd, commandProject())
	view.note(cmd.ErrOrStderr())
	root, wsRoot, _ := rootsOf(cmd.Context(), view.commands)
	if wsRoot == "" || root == "" {
		return fmt.Errorf("not inside a Consigliere workspace: %s", session.Neutralise(cwd))
	}
	marked, err := session.MarkPaused(root, id, time.Now())
	if err != nil {
		return err
	}
	if marked {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Session paused: %s\n", id)
	} else {
		_, _ = fmt.Fprintf(cmd.OutOrStdout(), "No badge for session %s; nothing to mark\n", id)
	}
	return nil
}

// sessionIDHelp documents resolveSessionID for every command that takes one.
const sessionIDHelp = `The session ID comes from --session-id, else $CG_SESSION_ID, else
$CLAUDE_CODE_SESSION_ID (set by Claude Code). Other agents set CG_SESSION_ID
or pass the flag.`

// resolveSessionID picks the session ID from the flag, then the agent-neutral
// CG_SESSION_ID, then Claude Code's CLAUDE_CODE_SESSION_ID. It returns "" when
// none is set.
func resolveSessionID(flag string) string {
	for _, v := range []string{flag, os.Getenv("CG_SESSION_ID"), os.Getenv("CLAUDE_CODE_SESSION_ID")} {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

var releaseSessionID string

var sessionReleaseCmd = &cobra.Command{
	Use:   "release",
	Short: "End the session's claim on its project (end-mode wrap)",
	Long: `Deletes the session's badge state file, so the status-line badge clears and
cg active stops listing the session. Run it when a session is finished, which
the end-mode wrap does. Do not run it on a pause: a paused session keeps its
claim until another session resumes the project. Releasing a session that has
no badge file succeeds.

` + sessionIDHelp,
	Example: `  cg session release --session-id 1b2c...`,
	Args:    cobra.NoArgs,
	RunE:    runSessionRelease,
}

func runSessionRelease(cmd *cobra.Command, _ []string) error {
	clearSessionGitEnv(cmd)
	cmd.SilenceUsage = true
	id := resolveSessionID(releaseSessionID)
	if !session.ValidSessionID(id) {
		return fmt.Errorf("invalid or missing session ID %q (pass --session-id or set CG_SESSION_ID)", id)
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	view := viewSession(cwd, commandProject())
	view.note(cmd.ErrOrStderr())
	root, wsRoot, _ := rootsOf(cmd.Context(), view.commands)
	if wsRoot == "" || root == "" {
		return fmt.Errorf("not inside a Consigliere workspace: %s", session.Neutralise(cwd))
	}
	if err := session.Release(root, id); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "Session released: %s\n", id)
	return nil
}

func runSessionSetContext(cmd *cobra.Command, _ []string) error {
	clearSessionGitEnv(cmd)
	// Flag values are validated below; a bad value is not a usage error.
	cmd.SilenceUsage = true
	id := resolveSessionID(setContextSessionID)
	if !session.ValidSessionID(id) {
		return fmt.Errorf("invalid or missing session ID %q (pass --session-id or set CG_SESSION_ID)", id)
	}
	// Flag checks only test presence, so --area "" would slip through.
	setContextArea = strings.TrimSpace(setContextArea)
	setContextProject = strings.TrimSpace(setContextProject)
	claim := cmd.Flags().Changed("area") || cmd.Flags().Changed("project")
	worktreeSet := cmd.Flags().Changed("worktree")
	switch {
	case !claim && !worktreeSet:
		return fmt.Errorf("give --area and --project, or --worktree")
	case claim && (setContextArea == "" || setContextProject == ""):
		return fmt.Errorf("--area and --project must be non-empty")
	case worktreeSet && strings.TrimSpace(setContextWorktree) == "":
		// filepath.Abs("") is the current directory: an unset shell variable
		// must not record wherever the command happens to run.
		return fmt.Errorf("--worktree must be non-empty")
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	// Refuse outside a workspace: inside any other git repo the badge root
	// would still resolve, leaving a stray .claude/ the status line never reads.
	// The claim goes to the session commands root's state file (S38c); the
	// worktree record stays with the session repo root's, wherever this runs
	// (S36).
	view := viewSession(cwd, commandProject())
	view.note(cmd.ErrOrStderr())
	root, wsRoot, cfg := rootsOf(cmd.Context(), view.commands)
	if wsRoot == "" || root == "" {
		return fmt.Errorf("not inside a Consigliere workspace: %s", session.Neutralise(cwd))
	}
	out := cmd.OutOrStdout()
	// Validate the worktree before writing anything, and record it after the
	// claim, so a refused path or a failed claim changes nothing about it.
	var wtPath, wtBadge string
	if worktreeSet {
		badge, repoRoot, _ := rootsOf(cmd.Context(), view.repo)
		if repoRoot == "" || badge == "" {
			return fmt.Errorf("not inside a Consigliere workspace: %s", session.Neutralise(cwd))
		}
		p, werr := listedWorktree(cmd.Context(), repoRoot, setContextWorktree)
		if werr != nil {
			return werr
		}
		wtPath, wtBadge = p, badge
	}
	recordWorktree := func() error {
		if !worktreeSet {
			return nil
		}
		if err := session.SetWorktree(wtBadge, id, wtPath); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "Session worktree set: %s (%s)\n",
			session.Neutralise(wtPath), session.Neutralise(session.ContextFile(wtBadge, id)))
		return nil
	}
	if !claim {
		return recordWorktree()
	}

	if err := session.WriteContext(root, id, session.Claim{Area: setContextArea, Project: setContextProject}); err != nil {
		return err
	}
	// One lookup for all of this, so that its parts agree and git is waited for
	// once.
	lookup := session.LookUp(cmd.Context(), wsRoot, worktreeListTimeout)
	for _, w := range session.ClaimWarnings(session.Claim{Area: setContextArea, Project: setContextProject}, lookup) {
		_, _ = fmt.Fprintln(cmd.ErrOrStderr(), w)
	}
	// Right after the claim, before the hand-over steps that may fail.
	if err := recordWorktree(); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "Session badge set: [%s/%s] (%s)\n",
		session.Neutralise(setContextArea), session.Neutralise(setContextProject), session.Neutralise(session.ContextFile(root, id)))
	paused, err := lookup.Find(setContextProject)
	if paused.Incomplete != "" {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: cg couldn't check every worktree for paused work on %s (%s). It can be paused in one of them: "+
			"run this command again before you start work, and look there yourself if the warning stays\n",
			session.Neutralise(setContextProject), paused.Incomplete)
	}
	if err != nil {
		return err
	}
	retired, err := session.HandOver(root, lookup, paused, id, setContextProject)
	if err != nil {
		return err
	}
	for _, sid := range retired {
		_, _ = fmt.Fprintf(out, "Resuming paused project: released session %s\n", sid)
	}
	printResumeNotice(out, setContextProject, paused.Resumes, cfg.WorktreeSettings().BranchPrefix)
	return nil
}

// listedWorktree resolves p (relative to the current directory) and, when it is
// one of the linked worktrees of the session repo whose root is repoRoot (S36:
// listed by its `git worktree list`, not the main checkout), returns git's
// listed spelling of it in recordPath form; otherwise an error.
func listedWorktree(ctx context.Context, repoRoot, p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	listed, ok := sessionRepoWorktreePath(ctx, repoRoot, abs)
	if !ok {
		return "", fmt.Errorf("%s is not one of the session repository's linked worktrees (see `git worktree list` in %s; the main checkout doesn't count)", session.Neutralise(abs), session.Neutralise(repoRoot))
	}
	return recordPath(listed), nil // the form create and remove record
}

// printResumeNotice tells the agent claiming a paused project where its pickup
// context is and how to pick it up. The pause-mode wrap leaves resume.md in the
// session worktree, on a branch that is not landed, so an agent started in the
// main checkout would not find it at projects/<slug>/resume.md there. The
// worktree's session slug can differ from the project slug, so the command to
// re-enter it is derived from its branch.
//
// The re-enter command is printed only for a branch-derived slug that
// cg worktree create accepts. Every other value in the notice (project name,
// paths) is neutralised before it is formatted, as the gate's paused notice is, so a
// control character in one, a newline included, can't break a line.
func printResumeNotice(out io.Writer, project string, resumes []session.Resume, branchPrefix string) {
	if len(resumes) == 0 {
		return
	}
	n := session.Neutralise
	_, _ = fmt.Fprintf(out, "Project %s is paused (/wrap pause). To resume it:\n", n(project))
	entered := false
	for _, r := range resumes {
		if !r.Checkout.Own {
			if !entered {
				// The slug comes from a branch name, which a cloned repository
				// can set to anything; it's printed as a command only when it is
				// a slug cg worktree create accepts, which needs no quoting.
				if slug, ok := strings.CutPrefix(r.Checkout.Branch, branchPrefix); ok && branchPrefix != "" {
					if worktree.ValidSlug(slug) {
						_, _ = fmt.Fprintf(out, "  - re-enter its worktree: cg worktree create %s\n", slug)
					} else {
						_, _ = fmt.Fprintln(out, "  - its branch name gives no valid session slug, so no re-enter command is given")
					}
				}
				// cg worktree create prints the path but does not change directory.
				_, _ = fmt.Fprintf(out, "  - move into %s and do all further work there (Claude Code: EnterWorktree with that path),\n"+
					"    not in this checkout\n", shellQuote(n(r.Checkout.Dir)))
				entered = true
			} else {
				_, _ = fmt.Fprintf(out, "  - another pause cursor for it is in %s\n", shellQuote(n(r.Checkout.Dir)))
			}
		}
		_, _ = fmt.Fprintf(out, "  - read its pickup context: %s\n", shellQuote(n(r.File)))
		if r.Folder != r.Project {
			_, _ = fmt.Fprintf(out, "  - %s\n", session.OldFolderNote(&r))
		}
	}
	_, _ = fmt.Fprintln(out, "  - once the user confirms work has resumed, delete each pickup file listed above in the\n"+
		"    checkout that holds it and commit only that deletion; cg worktree land refuses to land it:")
	for _, r := range resumes {
		// -f: the pause-mode wrap edits resume.md after its WIP commit (the SHA),
		// and plain git rm refuses a file with local modifications. The commit
		// pathspec leaves anything else staged in that checkout (in the main
		// checkout, possibly another session's files) out of the commit.
		// A path that neutralising changed can't be printed as a command: the
		// "?" in it could name another real file spelled with "?". Say so
		// instead. Pathspecs are literal: with a wildcard in an old name, the
		// command would delete other cursors when it is run a second time.
		if n(r.Checkout.Dir) != r.Checkout.Dir || n(r.File) != r.File {
			_, _ = fmt.Fprintf(out, "      %s: its path holds characters cg doesn't print (shown as ?), so no command is given;\n"+
				"      delete that file and commit the deletion by hand\n", shellQuote(n(r.File)))
			continue
		}
		dir, file := shellQuote(r.Checkout.Dir), shellQuote(r.File)
		msg := shellQuote("Resume " + n(project) + ": drop pause cursor")
		_, _ = fmt.Fprintf(out, "      git --literal-pathspecs -C %s rm -f -- %s && git --literal-pathspecs -C %s commit -m %s -- %s\n",
			dir, file, dir, msg, file)
	}
}

// shellQuote single-quotes a path for a POSIX shell, so nothing in it is
// expanded or split: spaces, $, backticks and double quotes stay literal. A
// single quote in the path closes the quoting, is escaped, and reopens it.
// Agents run these commands in a POSIX shell (Claude Code uses Git Bash on
// Windows), where backslashes inside single quotes are literal too, so a
// Windows path is unchanged.
func shellQuote(p string) string { return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'" }

// startGateInput is the UserPromptSubmit hook payload the gate consumes.
type startGateInput struct {
	Prompt    string `json:"prompt"`
	SessionID string `json:"session_id"`
	CWD       string `json:"cwd"`
}

var sessionStartGateCmd = &cobra.Command{
	Use:         "start-gate",
	Short:       "UserPromptSubmit hook: emit the session-start gate reminder",
	Args:        cobra.NoArgs,
	RunE:        runSessionStartGate,
	Hidden:      true,
	Annotations: hookMark(),
}

func runSessionStartGate(cmd *cobra.Command, _ []string) error {
	clearSessionGitEnv(cmd)
	cmd.SilenceUsage = true

	var in startGateInput
	if err := decodeStdin(cmd.InOrStdin(), &in); err != nil {
		return nil
	}
	cwd := in.CWD
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	// The one place where Claude Code's sessions make a workspace known (R2):
	// its hooks run only once the user trusts the folder. Before anything else,
	// so the first message goes by it, and one the gate lets through counts.
	recordProject(hookProjectDir())
	// Prompts the gate lets through need no roots (and no git); stale badge
	// pruning waits for the next prompt that shows the gate.
	holdWord, holdNote, isHold := session.HoldPrompt(in.Prompt)
	if !isHold && session.SkipsPrompt(in.Prompt) {
		return nil
	}

	// Badge files live at the main worktree root of the session repo root
	// (CG_WORKSPACE, else cwd's workspace), as for every other badge command,
	// so a session working in an external repo is told its own file. Without
	// a session repo root, fall back to cwd's repository.
	ctx := cmd.Context()
	view := viewSession(cwd, hookProjectDir())
	root, wsRoot, _ := rootsOf(ctx, view.commands)
	if isHold {
		answerHoldPrompt(ctx, cmd.OutOrStdout(), &view, root, in.SessionID, holdWord, holdNote)
		return nil
	}
	endOwnHold(ctx, &view, root, in.SessionID)
	inWorkspace := root != ""
	if root == "" {
		var err error
		if root, err = gitx.CommonRoot(ctx, cwd); err != nil {
			root, _, _ = workspace.FindRoot(cwd)
		}
	}
	// The settings (template, prune days) come only from the explicit root,
	// never from a .cg.json found from cwd.
	ws := hookWorkspace(hookProjectDir())
	dir, cfg := hookConfig(ctx, &ws, root, wsRoot)
	s := cfg.SessionSettings()
	// A relative template belongs to the directory whose .cg.json named it.
	tpl := s.GateTemplate
	if tpl != "" && !filepath.IsAbs(tpl) {
		tpl = filepath.Join(dir, tpl)
	}

	text, emit := session.Gate(ctx, root, &session.GateInput{
		Prompt:        in.Prompt,
		SessionID:     in.SessionID,
		CWD:           cwd,
		WorkspaceRoot: wsRoot,
		EndHold:       inWorkspace,
		Notice:        gateNotice(&view),
	}, tpl, s.PruneDays)
	if emit {
		_, _ = fmt.Fprintln(cmd.OutOrStdout(), text)
	}
	return nil
}

// recordProject makes the workspace around a session's project directory known,
// whatever CG_WORKSPACE says. One whose .cg.json can't be read isn't recorded.
// A failure costs only that the workspace isn't known, which the gate says where
// it matters.
func recordProject(project string) {
	if !filepath.IsAbs(project) {
		return
	}
	if root, _, _, unreadable := workspace.Locate(project); root != "" && unreadable == nil {
		_ = known.Record(root)
	}
}

// gateNotice is what the gate says about a workspace the session doesn't follow
// the agent into, "" for none.
func gateNotice(v *sessionView) string {
	n := v.passedNotice()
	if n == "" {
		return ""
	}
	return "⚠️ " + n + " That is for the user to decide: don't start one yourself."
}

// statuslineInput is the statusLine hook payload the renderer consumes.
type statuslineInput struct {
	CWD       string `json:"cwd"`
	SessionID string `json:"session_id"`
	Workspace struct {
		// ProjectDir is the directory Claude Code started in; it stays put
		// when the session's directory changes.
		ProjectDir string `json:"project_dir"`
	} `json:"workspace"`
}

var sessionStatuslineCmd = &cobra.Command{
	Use:         "statusline",
	Short:       "statusLine hook: render the area/project badge",
	Args:        cobra.NoArgs,
	RunE:        runSessionStatusline,
	Hidden:      true,
	Annotations: hookMark(),
}

func runSessionStatusline(cmd *cobra.Command, _ []string) error {
	clearSessionGitEnv(cmd)
	cmd.SilenceUsage = true

	raw, _ := io.ReadAll(cmd.InOrStdin())
	var in statuslineInput
	_ = jsonx.Unmarshal(raw, &in)
	cwd := in.CWD
	if cwd == "" {
		cwd, _ = os.Getwd()
	}

	// The badge is the session commands root's claim, else the session repo
	// root's (one made before moving to another workspace), which is
	// resolved only when needed: this renders often.
	ctx := cmd.Context()
	view := viewSession(cwd, in.Workspace.ProjectDir)
	root, wsRoot, _ := rootsOf(ctx, view.commands)
	stateBadge := root
	if !holdsClaim(root, in.SessionID) {
		if rr := view.repo; rr != "" && rr != wsRoot {
			if r, _, _ := rootsOf(ctx, rr); r != "" && r != root && holdsClaim(r, in.SessionID) {
				root, stateBadge, wsRoot = r, r, rr
			}
		}
	}
	// The settings (the upstream command, the badge format) come only from
	// the explicit root: CG_WORKSPACE, else the project directory Claude
	// Code reports. The status line's environment has no documented
	// $CLAUDE_PROJECT_DIR.
	ws := hookWorkspace(in.Workspace.ProjectDir)
	_, cfg := hookConfig(ctx, &ws, stateBadge, wsRoot)
	s := cfg.SessionSettings()

	out := session.Statusline(ctx, root, session.StatuslineInput{
		CWD:       cwd,
		SessionID: in.SessionID,
		Raw:       raw,
	}, s.StatuslineUpstream, s.BadgeFormat)
	// The status line prints its own colours (and the upstream command's):
	// past the output filter; Statusline neutralises the badge values.
	_, _ = fmt.Fprintln(session.RawWriter(cmd.OutOrStdout()), out)
	return nil
}

// sessionRoots resolves where a session's badge file lives and which workspace
// the session serves. wsRoot is the session repo root: the session's workspace
// (CG_WORKSPACE, when it isn't ignored), else the walk-up workspace root of cwd
// ("" when there is neither), so a session working in an external repo still
// reads and writes its own badge. badgeRoot is the main worktree root of
// wsRoot's repository (where start-gate puts badge files), so a session in a
// linked worktree still finds its badge; it falls back to wsRoot outside a git
// repo. cfg is the workspace config, read from wsRoot and else from
// badgeRoot, so a workspace nested below the git top level keeps its settings.
func sessionRoots(ctx context.Context, cwd string) (badgeRoot, wsRoot string, cfg *workspace.Config) {
	return rootsOf(ctx, sessionRepoRoot(cwd, commandProject()))
}

// stateRoot is a badge root and the workspace root it belongs to.
type stateRoot struct{ badge, ws string }

// sessionStateRoots returns the roots of the session commands root and the
// session repo root, each once and in that order, for the commands S38c
// doesn't switch that must reach the session's file under either root (end,
// mark-dirty). Each root is resolved once.
func sessionStateRoots(ctx context.Context, cwd, project string) []stateRoot {
	var out []stateRoot
	view := viewSession(cwd, project)
	for _, ws := range []string{view.commands, view.repo} {
		if ws == "" || slices.ContainsFunc(out, func(r stateRoot) bool { return r.ws == ws }) {
			continue
		}
		badge, wsRoot, _ := rootsOf(ctx, ws)
		if badge == "" || slices.ContainsFunc(out, func(r stateRoot) bool { return r.badge == badge }) {
			continue
		}
		out = append(out, stateRoot{badge, wsRoot})
	}
	return out
}

// stateFileExists reports whether the session's state file under the badge
// root exists. A link, a directory, a FIFO, a device or a socket at its path
// counts as no file (session.IsBadgeFileMode), as it does for the badge
// readers. Absence is silent; any
// other error (permission denied, I/O) is reported on errw as
// `cg session <hook>: …`, and the root counts as without the file, so the
// hook goes on with the other root.
func stateFileExists(errw io.Writer, hook, root, id string) bool {
	fi, err := os.Lstat(session.ContextFile(root, id))
	if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) { // ENOTDIR: a file where a directory on the path should be
		_, _ = fmt.Fprintf(errw, "cg session %s: %v\n", hook, err)
	}
	return err == nil && session.IsBadgeFileMode(fi.Mode())
}

// clearSessionGitEnv removes git's repository variables from the process
// environment for a session command. Its git calls run in the session's
// roots (the session commands root, the session repo root, their worktrees),
// which an inherited GIT_DIR naming another repository would redirect. A
// failure to clear is reported and the command goes on.
func clearSessionGitEnv(cmd *cobra.Command) {
	if err := gitx.ClearRepoEnv(cmd.Context()); err != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "cg session: can't clear git's repository variables: %v\n", err)
	}
}

// holdsClaim reports whether the state file for id under the badge root
// root can be read and holds a claim (an area or a project, as the status
// line shows).
func holdsClaim(root, id string) bool {
	if root == "" {
		return false
	}
	c, err := session.ReadContext(root, id)
	return err == nil && c != nil && (c.Area != "" || c.Project != "")
}

// rootsOf is sessionRoots' result for the root wsRoot ("" for none).
func rootsOf(ctx context.Context, wsRoot string) (badgeRoot, _ string, cfg *workspace.Config) {
	if wsRoot == "" {
		return "", "", nil
	}
	cfg, _ = workspace.Detect(wsRoot)
	badgeRoot, err := gitx.CommonRootClean(ctx, wsRoot)
	if err != nil {
		badgeRoot = wsRoot
	}
	if cfg == nil && badgeRoot != "" {
		cfg, _ = workspace.Detect(badgeRoot)
	}
	return badgeRoot, wsRoot, cfg
}

// hookConfig is the workspace config a hook reads its settings and policy
// from, and the directory whose .cg.json it is: those of the explicit root ws
// (hookWorkspace), read as rootsOf reads them (ws's own .cg.json, else its
// main worktree root's); "" and nil when ws has no root or no settings, or when
// its own .cg.json can't be read. stateBadge and
// stateWS are rootsOf's badge root and workspace root for the hook's badges:
// when stateWS is ws, its main worktree root is stateBadge, so git isn't run
// again. ws's own .cg.json comes first, so the main worktree root is only
// resolved when ws has none.
func hookConfig(ctx context.Context, ws *hookRoot, stateBadge, stateWS string) (string, *workspace.Config) {
	if ws.dir == "" || ws.unreadable != nil {
		return "", nil
	}
	if ws.cfg != nil {
		return ws.dir, ws.cfg
	}
	badge := stateBadge
	if stateWS != ws.dir {
		badge, _, _ = rootsOf(ctx, ws.dir)
	}
	if badge == "" || badge == ws.dir {
		return "", nil
	}
	if c, err := workspace.Detect(badge); err == nil && c != nil {
		return badge, c
	}
	return "", nil
}

// decodeStdin reads all of r and unmarshals the JSON into v.
func decodeStdin(r io.Reader, v any) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	return jsonx.Unmarshal(data, v)
}

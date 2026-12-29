package session

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mnemcik/consigliere/internal/gitx"
)

// skipAllPattern matches prompts that suppress the gate entirely: slash
// commands and quick/throwaway requests that aren't tracked project work. It is
// framework-neutral; a workspace can add its own classification in its hook
// wrapper or gate template.
var skipAllPattern = regexp.MustCompile(`(?i)^(/|idea:|just a quick|no project|skip the project)`)

// defaultGate is the built-in, framework-neutral gate body used when no
// session.gateTemplate is configured. Workspaces with their own wording point
// session.gateTemplate at a file they own. Tokens below are substituted, and
// the set-context block is added (see withSetContext).
const defaultGate = `⚠️ SESSION-START — before making changes, confirm:
1. The area(s) this work belongs to.
2. The project tracking it (or create one).
3. You are in the right working tree for your workflow.

{{worktree_warning}}`

// setContextBlock tells the agent how to record the session's area and project,
// which is what creates the badge file. cg adds it to every gate rather than
// leaving it to the template: the template is user-owned and never updated, so
// a workspace whose copy predates the instruction would otherwise never write a
// badge (#195).
const setContextBlock = `Session ID: {{session_id}}
Badge state file for this session: {{badge_file}}
Once the area and project are confirmed, record them for the status line:
` + setContextCommandLine

// setContextCommandLine is the set-context block's command line. For a session
// ID that ValidSessionID refuses, the gate replaces it with
// invalidSessionCommandLine and the badge file with invalidSessionBadge.
const setContextCommandLine = "  cg session set-context --session-id {{session_id}} --area <area-slug> --project <project-slug>"

const invalidSessionCommandLine = "  (none: the session ID isn't one cg accepts, so no set-context command is given)"

const invalidSessionBadge = "none (the session ID isn't one cg accepts)"

// invalidSessionToken stands for an invalid session ID in the gate's
// template: one shell word that ValidSessionID refuses, so no command in the
// template, the workspace's own included, can carry the ID, and one that
// names it fails rather than writing a badge.
const invalidSessionToken = "INVALID.SESSION.ID"

// invalidSessionNote is the line cg adds after the template for an invalid
// session ID, followed by the ID neutralised, quoted and cut to
// invalidSessionShown characters.
const invalidSessionNote = "The hook's session ID isn't one cg accepts: "

const invalidSessionShown = 64

// setContextPlaceholder places the set-context block in a gate template.
const setContextPlaceholder = "{{set_context}}"

// worktreeWarningPlaceholder places the main-worktree warning in a gate
// template. A template without it gets no warning, in the short form neither.
const worktreeWarningPlaceholder = "{{worktree_warning}}"

// setContextCommand marks a template that already carries its own set-context
// instruction, such as a copy of the 2026-09-25 default template. It includes
// the flag, so a template that only mentions the command in prose still gets
// the block (and with it the session ID the command needs).
const setContextCommand = "set-context --session-id"

// defaultWorktreeWarning is appended (as the {{worktree_warning}} token) when
// the session runs in the main worktree, where the git index is shared with
// other sessions rooted there.
const defaultWorktreeWarning = `⚠️ You are in the MAIN worktree — its git index is shared with every other
session rooted here. Create a session worktree (cg worktree create <slug>)
before writing files if your workflow uses them.`

// externalWorktreeWarning is the {{worktree_warning}} variant (S1) for a
// session whose cwd is the main worktree of a repository other than its
// workspace's: it names that repository and the command that makes a session
// worktree there from anywhere.
//
// The path is neutralised before it is formatted, so a control character in a
// directory name, a newline included, can't break or add a line. A path that
// shownInGate changed gets no command: the "?" in it would name another
// directory, or none.
func externalWorktreeWarning(repo string) string {
	create := "Create a session worktree for it (cg worktree create --repo " + ShellWord(repo) + " <slug>)\n"
	if !commandInGate(repo) {
		create = "Create a session worktree for it with cg worktree create --repo and this\n" +
			"repository's path (it holds characters cg doesn't print, shown as ?,\n" +
			"so no command is given) "
	}
	return "⚠️ You are in the MAIN worktree of " + shownInGate(repo) + ", a repository outside this\n" +
		"session's workspace — its git index is shared with every other session working\n" +
		"there. " + create +
		"and work in the printed path before writing files there."
}

// GateInput is the UserPromptSubmit hook payload fields the gate consumes.
type GateInput struct {
	Prompt    string
	SessionID string
	CWD       string
	// WorkspaceRoot is the session's workspace (CG_WORKSPACE, else cwd's),
	// where paused projects are looked up (in every worktree, see LookUp).
	// Empty skips the lookup.
	WorkspaceRoot string
	// EndHold ends the session's hold. Not set when root is only the current
	// folder's repository, which cg accepts as no workspace.
	EndHold bool
	// Notice is the caller's word about the workspace the agent is in, added to
	// the long and the short form; "" for none.
	Notice string
}

// SkipsPrompt reports whether the gate lets prompt through silently (slash
// commands, quick questions), so a caller can skip resolving anything first.
func SkipsPrompt(prompt string) bool {
	return skipAllPattern.MatchString(strings.TrimSpace(prompt))
}

// Gate renders the session-start gate text for a prompt, or returns emit=false
// when the prompt should be let through silently (slash commands, quick
// questions). A session that has recorded its area and project gets the short
// form (shortGate). It also best-effort prunes stale per-session badge files. Ports
// session-start-gate.sh; the wording is config-driven (DEC-001): a workspace
// supplies its own via gateTemplatePath, else a framework-neutral default is
// used. root is the main worktree root (where the badge files live).
func Gate(ctx context.Context, root string, in *GateInput, gateTemplatePath string, pruneDays int) (text string, emit bool) {
	pruneStaleContexts(root, pruneDays)

	if SkipsPrompt(in.Prompt) {
		return "", false
	}

	// Somebody works in the session again. After the pruning, which goes by the
	// badge's age. A failure leaves the hold, and the prompt goes on.
	if in.EndHold && ValidSessionID(in.SessionID) {
		_, _ = ClearHold(root, in.SessionID)
	}

	body := defaultGate
	if gateTemplatePath != "" {
		path := gateTemplatePath
		if !filepath.IsAbs(path) {
			path = filepath.Join(root, path)
		}
		if data, err := os.ReadFile(path); err == nil { //nolint:gosec // path derived from workspace config
			body = string(data)
		}
	}

	// The main-worktree warning is about the repo the agent works in, which
	// may not be the session's (root): resolved here, after the skip check,
	// so a skipped prompt runs no git.
	checkout := root
	if cr, err := gitx.CommonRoot(ctx, in.CWD); err == nil {
		checkout = cr
	}
	inMain := inMainWorktree(ctx, in.CWD, checkout)
	external := inMain && canonical(checkout) != canonical(root)

	// A session that has recorded its area and project did what the text
	// asks: it gets the short form. The badge file decides, not a record of
	// what was said, so this also holds after a compaction.
	if c := recordedClaim(root, in.SessionID); c != nil {
		short := shortGate(c, in.SessionID)
		if inMain && strings.Contains(body, worktreeWarningPlaceholder) {
			repo := ""
			if external {
				repo = checkout
			}
			short += "\n" + shortWorktreeWarning(repo)
		}
		if in.Notice != "" {
			short += "\n" + noTags(in.Notice)
		}
		return wrapGate(short), true
	}

	warning := ""
	if inMain {
		warning = defaultWorktreeWarning
		if external {
			warning = externalWorktreeWarning(checkout)
		}
	}

	body = withSetContext(body)

	// The session ID comes from the hook payload. One that set-context would
	// refuse (ValidSessionID) never goes into the template: every
	// {{session_id}} becomes an inert word, the default command line is
	// replaced, there is no badge file, and cg adds its own line after the
	// template that shows the ID neutralised.
	badgeFile := shownInGate(ContextFile(root, in.SessionID))
	sessionID := in.SessionID
	valid := ValidSessionID(in.SessionID)
	if !valid {
		badgeFile = invalidSessionBadge
		sessionID = invalidSessionToken
		body = strings.ReplaceAll(body, setContextCommandLine, invalidSessionCommandLine)
	}
	repl := strings.NewReplacer(
		"{{session_id}}", sessionID,
		"{{badge_file}}", badgeFile,
		worktreeWarningPlaceholder, warning,
	)
	body = strings.TrimRight(repl.Replace(body), "\n")
	if !valid {
		body += "\n\n" + invalidSessionNote + noTags(shownInvalidID(in.SessionID))
	}
	// Appended to any template, so a workspace's own gate wording (a file cg
	// never rewrites) still tells the agent about paused projects.
	paused := LookUp(ctx, in.WorkspaceRoot, resumeLookupTimeout).Paused()
	if notice := pausedNotice(paused.Resumes); notice != "" {
		body += "\n\n" + notice
	}
	if paused.Incomplete != "" {
		body += "\n\n⚠️ cg couldn't check every worktree for paused projects (" + noTags(paused.Incomplete) + "),\n" +
			"so one can be missing here. Before you treat a project as not paused, run\n" +
			"cg session set-context for it, which looks again and gives git more time."
	}

	if in.Notice != "" {
		body += "\n\n" + noTags(in.Notice)
	}

	return wrapGate(body), true
}

// noTags replaces "<" and ">" in s with "?". The gate prints its text between
// tags, so a value it inserts holds neither: then it can't look like the end of
// the text.
func noTags(s string) string { return strings.NewReplacer("<", "?", ">", "?").Replace(s) }

// shownInGate is a value as the gate shows it: neutralised and without tags.
func shownInGate(s string) string { return noTags(Neutralise(s)) }

// commandInGate reports whether the gate shows s unchanged, so that a command it
// prints can hold it.
func commandInGate(s string) bool { return shownInGate(s) == s }

// wrapGate puts the gate's text between the tags the hook prints it in.
func wrapGate(body string) string {
	return "<user-prompt-submit-hook>\n" + body + "\n</user-prompt-submit-hook>"
}

// recordedClaim returns the session's badge when it holds an area and a
// project and the session didn't pause its project; otherwise, a badge file
// that can't be read included, nil, and the gate shows its whole text.
func recordedClaim(root, sessionID string) *Context {
	c, err := ReadContext(root, sessionID)
	if err != nil || c == nil || c.Paused || strings.TrimSpace(c.Area) == "" || strings.TrimSpace(c.Project) == "" {
		return nil
	}
	return c
}

// shortGate is the gate's text for a session that has recorded its area and
// project. sessionID is one ReadContext accepted.
func shortGate(c *Context, sessionID string) string {
	return "Session: area " + noTags(Quote(c.Area)) + ", project " + noTags(Quote(c.Project)) +
		". For other work, or to resume a paused project (cg active lists them), run:\n" +
		strings.ReplaceAll(setContextCommandLine, "{{session_id}}", sessionID)
}

// shortWorktreeWarning is the short form's main-worktree warning. repo is the
// main worktree of a repository other than the workspace's, or "". A path
// that shownInGate changed gets no command, as in externalWorktreeWarning.
func shortWorktreeWarning(repo string) string {
	if repo == "" {
		return "⚠️ You are in the MAIN worktree. Before writing files, move to a session worktree if your workflow uses them " +
			"(cg worktree create <slug>)."
	}
	create := "cg worktree create --repo " + ShellWord(repo) + " <slug>"
	if !commandInGate(repo) {
		create = "cg worktree create --repo with this repository's path; it holds characters cg doesn't print, so no command is given"
	}
	return "⚠️ You are in the MAIN worktree of " + noTags(QuotePath(repo)) + ". Before writing files, move to a session worktree (" + create + ")."
}

// withSetContext puts the set-context block in body: at the first
// {{set_context}} when the template has it, otherwise on its own lines before
// {{worktree_warning}}, otherwise at the end. A template that already runs the
// command (setContextCommand, and no placeholder) is left as it is, and lines of the block the template already has are not
// repeated (the original default template had the session ID and badge file
// lines but not the command).
func withSetContext(body string) string {
	placed := strings.Contains(body, setContextPlaceholder)
	if !placed && strings.Contains(body, setContextCommand) {
		return body
	}
	have := map[string]bool{}
	for _, l := range strings.Split(body, "\n") {
		have[strings.TrimSpace(l)] = true
	}
	var add []string
	for _, l := range strings.Split(setContextBlock, "\n") {
		if !have[strings.TrimSpace(l)] {
			add = append(add, l)
		}
	}
	block := strings.Join(add, "\n")
	switch {
	case placed:
		// The block goes in once, at the first placeholder; any others are dropped.
		i := strings.Index(body, setContextPlaceholder)
		rest := strings.ReplaceAll(body[i+len(setContextPlaceholder):], setContextPlaceholder, "")
		return body[:i] + block + rest
	case strings.Contains(body, worktreeWarningPlaceholder):
		// Start the block on its own line when the placeholder follows text.
		i := strings.Index(body, worktreeWarningPlaceholder)
		if i > 0 && body[i-1] != '\n' {
			block = "\n" + block
		}
		return body[:i] + block + "\n" + body[i:]
	case strings.TrimSpace(body) == "":
		return block
	default:
		return strings.TrimRight(body, "\n") + "\n\n" + block
	}
}

// pausedNotice lists paused projects for the gate. A /wrap pause leaves its
// resume.md in the session worktree on an unlanded branch, so an agent started
// in the main checkout does not see it in projects/; this is what points it
// there before it decides the project has no pickup context.
func pausedNotice(paused []Resume) string {
	if len(paused) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("⏸️ Paused projects (/wrap pause). If this prompt resumes one, run cg session set-context\n" +
		"for it, which prints how to pick it up, and read its resume.md before working:")
	for _, r := range paused {
		// The directory name can hold any character: neutralise the line,
		// name and path.
		b.WriteString("\n  - " + shownInGate(r.Project+": "+r.File))
		switch {
		case r.Project != r.Folder:
			b.WriteString("\n    (" + noTags(OldFolderNote(&r)) + ")")
		case !ValidName(r.Project):
			b.WriteString("\n    (not a valid name: the next major version of cg refuses it; cg migrate names --apply renames it once it is on the landing branch, and lands that commit, by a push or pull request where the workspace does; by hand: " + RenameDocs + ")")
		}
	}
	return b.String()
}

// inMainWorktree reports whether cwd's working tree is the main worktree (its
// toplevel equals the shared common root), where the index is shared.
func inMainWorktree(ctx context.Context, cwd, root string) bool {
	top := gitx.ShowToplevel(ctx, cwd)
	if top == "" {
		return false
	}
	rt, err := filepath.EvalSymlinks(top)
	if err != nil {
		rt = top
	}
	rr, err := filepath.EvalSymlinks(root)
	if err != nil {
		rr = root
	}
	return rt == rr
}

// pruneStaleContexts removes badge files older than pruneDays, and lock files
// and repo-gate state files (*.repogate) whose badge is gone and that nobody
// has used for pruneDays (best-effort). A badge path holding a link or a
// special file counts as gone (badgeFilePresent), as it does for the readers.
// Nothing is pruned when the session-context folder or its parent isn't a
// real directory (checkContextDir), so pruning never removes entries through
// a link. A lock file is deleted only while pruning holds its lock, so no
// writer holds it at that moment, and a writer that opened it earlier notices
// the deletion after locking and retries on the new file (see lockOpened). A
// lock file in use is skipped. On Windows, deleting a file that is open may
// fail; the file is then left for a later prune.
func pruneStaleContexts(root string, pruneDays int) {
	if pruneDays <= 0 {
		return
	}
	if checkContextDir(ContextDir(root)) != nil {
		return
	}
	cutoff := time.Now().Add(-time.Duration(pruneDays) * 24 * time.Hour)
	// The entry's own time: a link isn't followed, so a link named like a
	// badge ages and is removed like any other leftover.
	old := func(p string) bool {
		fi, err := os.Lstat(p)
		return err == nil && fi.ModTime().Before(cutoff)
	}
	badges, err := filepath.Glob(filepath.Join(ContextDir(root), "*.json"))
	if err != nil {
		return
	}
	for _, b := range badges {
		if old(b) {
			_ = os.Remove(b)
		}
	}
	// A repo-gate file goes by the lock files' rule (G6), before the lock
	// files themselves: old, and its session's badge gone.
	if told, err := filepath.Glob(filepath.Join(ContextDir(root), "*"+repoGateSuffix)); err == nil {
		for _, t := range told {
			if old(t) && !badgeFilePresent(strings.TrimSuffix(t, repoGateSuffix)+".json") {
				_ = os.Remove(t)
			}
		}
	}
	locks, err := filepath.Glob(filepath.Join(ContextDir(root), "*.lock"))
	if err != nil {
		return
	}
	for _, l := range locks {
		badge := strings.TrimSuffix(l, ".lock") + ".json"
		if !old(l) || badgeFilePresent(badge) {
			continue
		}
		// A lock entry that isn't a regular file (a link, say) is never
		// locked: cg never creates such an entry, so it is removed as it is
		// (os.Remove removes the entry, not a link's target), without the
		// lock. A writer refuses such an entry too (tryLockFile), so none
		// holds a lock through it. On Windows, a file Go reports as irregular
		// (a cloud-managed one) takes this path too; an open lock file can't
		// be deleted there, so a held lock is still never removed.
		if fi, err := os.Lstat(l); err != nil || !fi.Mode().IsRegular() {
			if err == nil {
				_ = os.Remove(l)
			}
			continue
		}
		// The open neither follows a link nor creates a file, and the entry
		// is checked again on the open file, so an entry swapped in after the
		// check above is never locked or opened through.
		// A hard-linked lock file is refused here and left in place: removing
		// its name by path after the refusal could remove a lock a writer
		// has created there since. No writer locks it either.
		f, _, err := tryLockFile(l, false)
		if err != nil || f == nil {
			continue // in use, refused, or cannot lock: leave it
		}
		removeLocked(f, l, !badgeFilePresent(badge)) // a writer may have claimed the session meanwhile
	}
}

// fileExists reports whether p exists.
func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// shownInvalidID is an invalid session ID as the gate shows it: neutralised,
// quoted so it reads as data, and cut to invalidSessionShown characters.
func shownInvalidID(id string) string {
	if id == "" {
		return "(empty)"
	}
	r := []rune(Neutralise(id))
	if len(r) > invalidSessionShown {
		return strconv.Quote(string(r[:invalidSessionShown])) + "…"
	}
	return strconv.Quote(string(r))
}

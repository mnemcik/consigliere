package cmd

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/mnemcik/consigliere/internal/session"
)

var (
	activeSlugs     bool
	activeJSON      bool
	activeSessionID string
	activeAll       bool
)

func init() {
	activeCmd.Flags().BoolVar(&activeSlugs, "slugs", false, "print only distinct active project slugs")
	activeCmd.Flags().BoolVar(&activeJSON, "json", false, "print a JSON array of active sessions")
	activeCmd.Flags().StringVar(&activeSessionID, "session-id", "", "the caller's session ID, excluded from the listing (see below for defaults; no effect with --all)")
	activeCmd.Flags().BoolVar(&activeAll, "all", false, "list every badge: without a project, the caller's own, and outside its window (state \"stale\")")
	rootCmd.AddCommand(activeCmd)
}

var activeCmd = &cobra.Command{
	Use:   "active",
	Short: "List projects with a live session, and paused projects (--all: every badge)",
	Long: `List sessions that still claim a project, plus paused projects; with --all,
every session badge.

A session claims a project with cg session set-context and releases it with
cg session release (the end-mode wrap does this), so a wrapped session is no
longer listed. The caller's own session is excluded, except with --all.

A project with projects/<slug>/resume.md is paused. The pausing session's
badge (the one cg session pause marked) is listed with state "paused",
whatever its age, and paused projects are not in --slugs, since nobody is
working on them. Resuming one (set-context on that project) releases the
pausing session's claim; the resuming session's badge carries no marker, so it
is live even before resume.md is deleted.

If cg can't check every worktree for paused projects, for example because git
doesn't answer within 5 seconds, a warning on stderr says that some can be
missing. A badge that cg session pause marked then counts as paused.

A claim that was never released (crash, closed terminal, no wrap) counts as
live while its badge file was written recently: within dirtyWindow (default
48h) when dirty, within activeWindow (default 4h) when clean. Windows come from
.cg.json (session.activeWindowMin / dirtyWindowMin).

--all lists every badge instead: badges without a project, the caller's own
session, and badges outside their window, which get the state "stale". Paused
projects are listed as without --all; a stale badge doesn't hide its project's
paused entry. A badge that can't be read isn't listed; a warning on stderr
names its session. --all can't be combined with --slugs.

Default output is one tab-separated line per entry: project, area, dirty,
mtime, session, state (an empty project or area is an empty field). Use
--slugs for distinct live project slugs or --json for records. Text and
--slugs output replace control characters, invisible formatting characters
and bytes that aren't valid UTF-8 in a project or area with "?"; --json
prints the stored values. Each JSON
record has the keys project, area, dirty, mtime, session_id and state, then
mtime_rfc3339 (the same time in RFC 3339 with the local offset, Z in UTC) and
worktree (the session's recorded worktree, or ""), and repo_worktrees (the
session's recorded worktrees of external repositories, each with repo, path
and branch) when it records any.

A session on hold (cg hold) is live whatever its age. Its line has a seventh
field, such as "person: Alex, contract review (since 2026-12-29 14:00)", and its
JSON record the key hold, with for, note and since (RFC 3339 in UTC).

` + sessionIDHelp,
	Args: cobra.NoArgs,
	RunE: runActive,
}

func runActive(cmd *cobra.Command, _ []string) error {
	clearSessionGitEnv(cmd)
	cmd.SilenceUsage = true
	if activeSlugs && activeJSON {
		return fmt.Errorf("--slugs and --json are mutually exclusive")
	}
	if activeAll && activeSlugs {
		return fmt.Errorf("--all and --slugs are mutually exclusive")
	}

	ctx := cmd.Context()
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	view := viewSession(cwd, commandProject())
	view.note(cmd.ErrOrStderr())
	root, wsRoot, cfg := rootsOf(ctx, view.commands)
	s := cfg.SessionSettings()

	opts := session.ActiveOptions{
		WorkspaceRoot: wsRoot,
		LookupLimit:   worktreeListTimeout,
		Now:           time.Now(),
		ActiveWindow:  time.Duration(s.ActiveWindowMin) * time.Minute,
		DirtyWindow:   time.Duration(s.DirtyWindowMin) * time.Minute,
		All:           activeAll,
	}
	if activeAll {
		opts.Unreadable = func(id string, err error) {
			_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: can't read the record of session %s, so it isn't listed: %s\n", id, session.Neutralise(err.Error()))
		}
	} else {
		opts.ExcludeSessionID = resolveSessionID(activeSessionID)
	}
	sessions, incomplete, err := session.ActiveProjects(root, opts)
	if err != nil {
		return err
	}
	if incomplete != "" {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: cg couldn't check every worktree for paused projects (%s), so some can be missing\n", incomplete)
	}

	out := cmd.OutOrStdout()
	switch {
	case activeJSON:
		type rec struct {
			Project   string `json:"project"`
			Area      string `json:"area"`
			Dirty     bool   `json:"dirty"`
			MTime     string `json:"mtime"`
			SessionID string `json:"session_id"`
			State     string `json:"state"`
			MTimeRFC  string `json:"mtime_rfc3339"`
			Worktree  string `json:"worktree"`
			// RepoWorktrees is left out when the state file records none.
			RepoWorktrees []repoWorktreeRec `json:"repo_worktrees,omitempty"`
			// Hold is left out when the session isn't on hold.
			Hold *session.Hold `json:"hold,omitempty"`
		}
		recs := make([]rec, 0, len(sessions))
		for i := range sessions {
			s := &sessions[i]
			recs = append(recs, rec{
				s.Project, s.Area, s.Dirty, s.MTime.Format("2006-01-02 15:04"), s.SessionID, s.State,
				s.MTime.Format(time.RFC3339), s.Worktree, repoWorktreeRecs(s.RepoWorktrees), s.Hold,
			})
		}
		data, merr := json.MarshalIndent(recs, "", "  ")
		if merr != nil {
			return merr
		}
		_, _ = fmt.Fprintln(session.RawWriter(out), string(data))
	case activeSlugs:
		seen := map[string]bool{}
		for i := range sessions {
			s := &sessions[i]
			if s.State == session.StateLive && !seen[s.Project] {
				seen[s.Project] = true
				_, _ = fmt.Fprintln(out, session.Neutralise(s.Project))
			}
		}
	default:
		for i := range sessions {
			s := &sessions[i]
			held := ""
			if s.Hold != nil {
				held = "\t" + s.Hold.String()
			}
			_, _ = fmt.Fprintf(out, "%s\t%s\t%t\t%s\t%s\t%s%s\n",
				session.Neutralise(s.Project), session.Neutralise(s.Area), s.Dirty, s.MTime.Format("2006-01-02 15:04"), s.SessionID, s.State, held)
		}
	}
	return nil
}

// repoWorktreeRec is one entry of a cg active --json record's repo_worktrees.
type repoWorktreeRec struct {
	Repo   string `json:"repo"`
	Path   string `json:"path"`
	Branch string `json:"branch"`
}

// repoWorktreeRecs converts recorded external worktrees for JSON output.
func repoWorktreeRecs(ws []session.RepoWorktree) []repoWorktreeRec {
	out := make([]repoWorktreeRec, 0, len(ws)) // empty is left out too
	for _, w := range ws {
		out = append(out, repoWorktreeRec(w))
	}
	return out
}

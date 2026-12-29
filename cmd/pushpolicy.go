package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/jsonx"
	"github.com/mnemcik/consigliere/internal/nofollow"
	"github.com/mnemcik/consigliere/internal/pushpolicy"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

func init() {
	pushPolicyCmd.AddCommand(pushPolicyLookupCmd)
	pushPolicyCmd.AddCommand(pushPolicyGateCmd)
	rootCmd.AddCommand(pushPolicyCmd)
}

var pushPolicyCmd = &cobra.Command{
	Use:   "push-policy",
	Short: "Resolve and enforce external-repo push policies",
	Long: `Look up and enforce the push policy declared for an external repository in
the workspace's area "External Repos" tables (direct vs PR-only).`,
}

var pushPolicyLookupCmd = &cobra.Command{
	Use:   "lookup <owner/repo>",
	Short: "Print the declared push policy for a repo (direct|pr|unknown)",
	Args:  cobra.ExactArgs(1),
	RunE:  runPushPolicyLookup,
}

func runPushPolicyLookup(cmd *cobra.Command, args []string) error {
	cmd.SilenceUsage = true
	root, err := workspaceRoot(cmd)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(cmd.OutOrStdout(), pushpolicy.Lookup(filepath.Join(root, "areas"), args[0]))
	return nil
}

// pushGateInput is the PreToolUse hook payload the gate consumes.
type pushGateInput struct {
	SessionID string `json:"session_id"`
	ToolName  string `json:"tool_name"`
	CWD       string `json:"cwd"`
	ToolInput struct {
		Command string `json:"command"`
		CWD     string `json:"cwd"`
	} `json:"tool_input"`
}

var pushPolicyGateCmd = &cobra.Command{
	Use:         "gate",
	Short:       "PreToolUse hook: the repo-gate for Bash, then allow/deny a git push or cg worktree land by the repo's declared policy",
	Args:        cobra.NoArgs,
	RunE:        runPushPolicyGate,
	Hidden:      true,
	Annotations: hookMark(),
}

func runPushPolicyGate(cmd *cobra.Command, _ []string) error {
	cmd.SilenceUsage = true

	var in pushGateInput
	if err := decodeStdin(cmd.InOrStdin(), &in); err != nil {
		return nil // never fail the hook
	}

	// The policy tables live in the session's workspace (L5, Q15), not the
	// push target's repo.
	ctx := cmd.Context()
	ws := hookWorkspace(hookProjectDir())
	if ws.dir == "" {
		return nil
	}

	// The Bash half of the repo-gate runs first: its deny is the only output,
	// so a push allow can't carry a write to a primary clone through (G1). It
	// fails open, and the push and land decisions then run as before (G7).
	if in.ToolName == "Bash" {
		if deny, ok := session.RepoGate(ctx, hookBadgeRoot(ctx, ws.dir), &session.RepoGateInput{
			SessionID: in.SessionID,
			CWD:       in.CWD,
			ToolName:  in.ToolName,
			Command:   in.ToolInput.Command,
		}); ok {
			_, _ = fmt.Fprintln(session.RawWriter(cmd.OutOrStdout()), deny) // JSON
			return nil
		}
	}

	// With settings that can't be read, or that may lie in a nearer folder, only
	// the refusals stand.
	out, _ := pushpolicy.Gate(ctx, filepath.Join(ws.dir, "areas"), &pushpolicy.GateInput{
		ToolName:     in.ToolName,
		Command:      in.ToolInput.Command,
		ToolInputCWD: in.ToolInput.CWD,
		SessionCWD:   in.CWD,

		GitHubSSHHosts: ws.cfg.GitHubSSHHosts(),
		NoAllow:        ws.unreadable != nil || ws.passed,
	})
	if in.ToolName == "Bash" && pushpolicy.MayConcern(in.ToolInput.Command) {
		out = withSystemMessage(out, ws.notice())
	}
	if out != "" {
		_, _ = fmt.Fprintln(session.RawWriter(cmd.OutOrStdout()), out) // JSON
	}
	return nil
}

// hookRoot is the workspace a hook reads its settings and policy from.
type hookRoot struct {
	// dir is its root, "" when there is none.
	dir string
	// cfg is its .cg.json, nil when that can't be read, or when only the
	// structural markers show the workspace.
	cfg *workspace.Config
	// unreadable says why the .cg.json that is there can't be read, or, for a
	// folder without one, which marker cg doesn't follow (a
	// workspace.MarkerError). The hook then goes on with the defaults, and the
	// push check only refuses.
	unreadable error
	// passed says that a folder nearer to the project directory couldn't be
	// looked at. It may be the workspace: the push check then only refuses too.
	passed bool
}

// notice is what a hook says about a .cg.json that can't be read, or a marker
// that cg doesn't follow, "" when there is nothing to say.
func (r *hookRoot) notice() string {
	if r.unreadable == nil {
		return ""
	}
	files := "the area files"
	n, rules := cantReadConfig(r.dir, r.unreadable), workspace.Held(r.unreadable) // else the whole folder can't be looked at
	var marker *workspace.MarkerError
	if errors.As(r.unreadable, &marker) {
		n = fmt.Sprintf("cg doesn't read %s (%s), so it can't tell whether that folder is a workspace",
			session.Neutralise(filepath.Join(r.dir, marker.File)), session.Neutralise(marker.Err.Error()))
		rules = nofollow.IsDir(filepath.Join(r.dir, "areas")) // the push check reads no linked one
		if filepath.Dir(marker.File) == "areas" {
			files = "the other area files"
		}
	}
	n += ". Until that is fixed, cg's hooks use the defaults for its settings. "
	if !rules {
		return n + "The push rules in the area files there can't be read either."
	}
	return n + "The push rules in " + files + " still refuse, but cg lets no push through on its own."
}

// cantReadConfig says that dir's .cg.json can't be read, and why.
func cantReadConfig(dir string, err error) string {
	return fmt.Sprintf("cg can't read %s (%s)", session.Neutralise(filepath.Join(dir, workspace.ConfigFile)), session.Neutralise(err.Error()))
}

// hookWorkspace is the explicit workspace a hook reads its settings and policy
// from: the one CG_WORKSPACE names, else the workspace of projectDir (the
// session's project directory, absolute: $CLAUDE_PROJECT_DIR for a hook,
// workspace.project_dir for the status line). In both, a .cg.json that is
// there but can't be read still makes its folder the workspace: a mistake in
// it must not turn off the refusals in the area files (#568). Nor must a marker
// that cg doesn't follow, around projectDir (LocateForHook). It never looks
// at the current directory: a hook runs wherever the session has cd'd to, and
// a repository cloned from someone else can plant a .cg.json there. With no
// explicit root a hook acts as it does outside a workspace.
func hookWorkspace(projectDir string) hookRoot {
	_, dir, cfg, _, err := inspectSession()
	named := hookRoot{dir: dir, cfg: cfg, unreadable: err}
	if cfg != nil || workspace.Held(err) {
		return named
	}
	// A relative project directory would be read against the current
	// directory: ignored, as a relative CG_WORKSPACE is.
	if filepath.IsAbs(projectDir) {
		if dir, cfg, passed, err := workspace.LocateForHook(projectDir); dir != "" {
			return hookRoot{dir: dir, cfg: cfg, unreadable: err, passed: passed}
		}
	}
	// None, or a folder in CG_WORKSPACE that can't be looked at. Nothing shows
	// a .cg.json there, so it comes last, but the refusals that need no area
	// file still stand.
	return named
}

// withSystemMessage returns the hook output out ("" for none) with message as
// what Claude Code shows the user. The decision in out stays as it is.
func withSystemMessage(out, message string) string {
	if message == "" {
		return out
	}
	fields := map[string]any{}
	if out != "" && jsonx.Unmarshal([]byte(out), &fields) != nil {
		return out
	}
	fields["systemMessage"] = message
	b, err := json.Marshal(fields)
	if err != nil {
		return out
	}
	return string(b)
}

// hookProjectDir is the session's project directory a hook is given:
// $CLAUDE_PROJECT_DIR, which Claude Code sets for hook commands and which
// stays at the directory the session started in.
func hookProjectDir() string { return os.Getenv("CLAUDE_PROJECT_DIR") }

// hookBadgeRoot is the badge root of the workspace root ws: its repository's
// main worktree root, else ws itself outside a git repository.
func hookBadgeRoot(ctx context.Context, ws string) string {
	if r, err := gitx.CommonRootClean(ctx, ws); err == nil {
		return r
	}
	return ws
}

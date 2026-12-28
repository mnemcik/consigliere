package cmd

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/mnemcik/consigliere/internal/gitx"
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
	Use:    "gate",
	Short:  "PreToolUse hook: the repo-gate for Bash, then allow/deny a git push or cg worktree land by the repo's declared policy",
	Args:   cobra.NoArgs,
	RunE:   runPushPolicyGate,
	Hidden: true,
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
	root := hookWorkspace(hookProjectDir())
	if root == "" {
		return nil
	}

	// The Bash half of the repo-gate runs first: its deny is the only output,
	// so a push allow can't carry a write to a primary clone through (G1). It
	// fails open, and the push and land decisions then run as before (G7).
	if in.ToolName == "Bash" {
		if deny, ok := session.RepoGate(ctx, hookBadgeRoot(ctx, root), &session.RepoGateInput{
			SessionID: in.SessionID,
			CWD:       in.CWD,
			ToolName:  in.ToolName,
			Command:   in.ToolInput.Command,
		}); ok {
			_, _ = fmt.Fprintln(session.RawWriter(cmd.OutOrStdout()), deny) // JSON
			return nil
		}
	}

	// Settings that can't be read name no hosts; the refusals still stand.
	cfg, _ := workspace.Detect(root)
	decision, emit := pushpolicy.Gate(ctx, filepath.Join(root, "areas"), &pushpolicy.GateInput{
		ToolName:     in.ToolName,
		Command:      in.ToolInput.Command,
		ToolInputCWD: in.ToolInput.CWD,
		SessionCWD:   in.CWD,

		GitHubSSHHosts: cfg.GitHubSSHHosts(),
	})
	if emit {
		_, _ = fmt.Fprintln(session.RawWriter(cmd.OutOrStdout()), decision) // JSON
	}
	return nil
}

// hookWorkspace is the explicit workspace root a hook reads its settings and
// policy from: CG_WORKSPACE as the session repo root reads it, else the
// workspace of projectDir (the session's project directory, absolute:
// $CLAUDE_PROJECT_DIR for a hook, workspace.project_dir for the status line),
// else a CG_WORKSPACE whose .cg.json can't be read, as named; "" when there is
// none of these. It never looks at the current directory: a hook
// runs wherever the session has cd'd to, and a repository cloned from someone
// else can plant a .cg.json there. With no explicit root a hook acts as it
// does outside a workspace.
func hookWorkspace(projectDir string) string {
	// A CG_WORKSPACE that reads as a workspace wins. One whose .cg.json is
	// broken gives way to the project directory's workspace, and is used as
	// named when there is none.
	value, root, _, broken := readSession()
	if root != "" && broken == nil {
		return root
	}
	// A relative project directory would be read against the current
	// directory: ignored, as a relative CG_WORKSPACE is.
	if projectDir != "" && filepath.IsAbs(projectDir) {
		if r, _, err := workspace.FindRoot(projectDir); err == nil && r != "" {
			return r
		}
	}
	if broken != nil {
		return filepath.Clean(value)
	}
	return ""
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

package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// localGitTimeout bounds the git calls that find and check .cg.local.json, so
// a hung git can't hold up the session's start.
const localGitTimeout = 10 * time.Second

// envClaudeConfigDir is the variable that chooses Claude Code's config folder,
// and with it the account a session runs on.
const envClaudeConfigDir = "CLAUDE_CONFIG_DIR"

// localConfigRoot returns the folder whose .cg.local.json applies to the
// workspace at root: the same place in the repository's main checkout, so
// every worktree of a workspace shares one file. A root outside git, in a
// repository without a main checkout (bare, or a submodule's), or when git
// can't answer, is its own.
func localConfigRoot(ctx context.Context, root string) string {
	if !gitx.Available() {
		return root
	}
	// Raw output: a path can begin or end with a space, so only the line
	// endings are cut.
	out, err := gitx.RunCleanRaw(ctx, root, "rev-parse", "--path-format=absolute", "--show-toplevel", "--git-common-dir")
	if err != nil {
		return root
	}
	lines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n"), "\n")
	if len(lines) != 2 {
		// git older than 2.31 doesn't know --path-format: the workspace's own
		// folder is the best answer left.
		return root
	}
	top, common := gitx.OSPath(lines[0]), gitx.OSPath(lines[1])
	if filepath.Base(common) != ".git" {
		// A submodule's common dir is .git/modules/<name> of its parent: its
		// parent folder is no checkout.
		return root
	}
	if bare, berr := gitx.RunClean(ctx, common, "config", "--bool", "core.bare"); berr == nil && bare == "true" {
		// A bare repository kept in a folder named .git: no main checkout.
		return root
	}
	// The workspace can sit below the repository's top level: keep its place.
	rel, err := filepath.Rel(evalOr(top), evalOr(root))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return root
	}
	return filepath.Join(filepath.Dir(common), rel)
}

// evalOr resolves symlinks in p, or returns p when that fails, so paths git
// prints (resolved) and paths cg built compare equal.
func evalOr(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// localClaudeConfigDir returns the Claude config folder the workspace at root
// chooses in its .cg.local.json, "" when it chooses none. Warnings go to warn:
// a configured folder that doesn't exist (the session then starts without it),
// and a file git tracks or doesn't ignore. A file that can't be read or isn't
// valid is an error naming it.
func localClaudeConfigDir(ctx context.Context, root string, warn io.Writer) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, localGitTimeout)
	defer cancel()
	dir := localConfigRoot(ctx, root)
	cfg, err := workspace.LoadLocal(dir)
	if err != nil {
		return "", cgerr.New(cgerr.ExitUsage, "cg start: %v", err)
	}
	if cfg == nil {
		return "", nil
	}
	path := filepath.Join(dir, workspace.LocalConfigFile)
	seat := cfg.ClaudeConfigDir()
	if tracked := warnUnignored(ctx, dir, path, seat != "", warn); tracked || seat == "" {
		return "", nil
	}
	if info, serr := os.Stat(seat); serr != nil || !info.IsDir() {
		_, _ = fmt.Fprintf(warn, "cg start: %s: session.claudeConfigDir %s is not a folder; starting the agent without it\n", path, seat)
		return "", nil
	}
	return seat, nil
}

// warnUnignored warns when git tracks the workspace's .cg.local.json or
// doesn't ignore it: it holds one machine's settings, and committing it would
// hand them to every clone. It reports whether git tracks it: a tracked copy
// can only have come with the repository, so its setting is not used (the
// warning says so when it has one, as hasSetting tells).
func warnUnignored(ctx context.Context, dir, path string, hasSetting bool, warn io.Writer) (tracked bool) {
	if !gitx.Available() {
		return false
	}
	if _, err := gitx.RunClean(ctx, dir, "rev-parse", "--git-dir"); err != nil {
		return false // not in a repository: nothing to commit it to
	}
	if _, err := gitx.RunClean(ctx, dir, "ls-files", "--error-unmatch", "--", workspace.LocalConfigFile); err == nil {
		without := ""
		if hasSetting {
			without = "; starting the agent without its setting"
		}
		_, _ = fmt.Fprintf(warn, "cg start: %s is tracked by git, but holds one machine's settings%s: `git rm --cached %s` and add it to .gitignore\n", path, without, workspace.LocalConfigFile)
		return true
	}
	if _, err := gitx.RunClean(ctx, dir, "check-ignore", "-q", "--", workspace.LocalConfigFile); err != nil {
		_, _ = fmt.Fprintf(warn, "cg start: %s is not ignored by git; add it to .gitignore so it isn't committed\n", path)
	}
	return false
}

package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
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
// a file git tracks (or may track: git couldn't say), whose setting is not used
// and whose content isn't even read; a file git doesn't ignore; a configured
// folder that doesn't exist (the session then starts without it). An untracked
// file that can't be read or isn't valid is an error naming it.
func localClaudeConfigDir(ctx context.Context, root string, warn io.Writer) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, localGitTimeout)
	defer cancel()
	dir := localConfigRoot(ctx, root)
	path := filepath.Join(dir, workspace.LocalConfigFile)
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	// A tracked copy can only have come with the repository: it is set aside
	// before its content counts for anything, so it can't stop the session
	// either.
	switch localConfigGitState(ctx, dir) {
	case gitTracked:
		_, _ = fmt.Fprintf(warn, "cg start: %s is tracked by git, but holds one machine's settings; starting the agent without it: `git rm --cached %s` and add it to .gitignore\n", path, workspace.LocalConfigFile)
		return "", nil
	case gitUnknown:
		_, _ = fmt.Fprintf(warn, "cg start: %s: git couldn't tell whether it tracks the file; starting the agent without it\n", path)
		return "", nil
	case gitUnignored:
		_, _ = fmt.Fprintf(warn, "cg start: %s is not ignored by git; add it to .gitignore so it isn't committed\n", path)
	case gitIgnored:
	}
	cfg, err := workspace.LoadLocal(dir)
	if err != nil {
		return "", cgerr.New(cgerr.ExitUsage, "cg start: %v", err)
	}
	seat := cfg.ClaudeConfigDir()
	if seat == "" {
		return "", nil
	}
	if info, serr := os.Stat(seat); serr != nil || !info.IsDir() {
		_, _ = fmt.Fprintf(warn, "cg start: %s: session.claudeConfigDir %s is not a folder; starting the agent without it\n", path, seat)
		return "", nil
	}
	return seat, nil
}

// localConfigState is what git says about the workspace's .cg.local.json.
type localConfigState int

const (
	gitIgnored   localConfigState = iota // untracked and ignored, or no repository
	gitUnignored                         // untracked and not ignored
	gitTracked                           // tracked: it came with the repository
	gitUnknown                           // a repository git couldn't answer for
)

// localConfigGitState asks git about the .cg.local.json in dir. It fails
// closed: inside a repository (a .git entry in dir or above it), any answer
// but git's own "no such file in the index" (exit 1 from ls-files
// --error-unmatch) is gitUnknown, whether git is missing, refuses the
// repository, fails or runs out of time, since a tracked copy must never be
// used.
func localConfigGitState(ctx context.Context, dir string) localConfigState {
	if !inGitRepo(dir) {
		return gitIgnored // nothing to commit it to
	}
	if !gitx.Available() {
		return gitUnknown
	}
	_, err := gitx.RunClean(ctx, dir, "ls-files", "--error-unmatch", "--", workspace.LocalConfigFile)
	if err == nil {
		return gitTracked
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 1 || ctx.Err() != nil {
		return gitUnknown
	}
	if _, err := gitx.RunClean(ctx, dir, "check-ignore", "-q", "--", workspace.LocalConfigFile); err != nil {
		return gitUnignored
	}
	return gitIgnored
}

// inGitRepo reports whether dir or a folder above it has a .git entry (a
// folder, or a worktree's .git file).
func inGitRepo(dir string) bool {
	for d := dir; ; {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return true
		}
		parent := filepath.Dir(d)
		if parent == d {
			return false
		}
		d = parent
	}
}

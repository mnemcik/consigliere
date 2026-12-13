package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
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
// a file that is a link (not followed); a file git tracks (or may track: git couldn't say), whose setting is not used
// and whose content isn't even read; a file git doesn't ignore; a configured
// folder that doesn't exist (the session then starts without it). An untracked
// file that can't be read or isn't valid is an error naming it.
func localClaudeConfigDir(ctx context.Context, root string, warn io.Writer) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, localGitTimeout)
	defer cancel()
	dir := localConfigRoot(ctx, root)
	path := filepath.Join(dir, workspace.LocalConfigFile)
	pre, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err == nil && pre.Mode()&os.ModeSymlink != 0 {
		// A link can lead to a file the repository holds, under a name git's
		// checks below don't see: not followed.
		_, _ = fmt.Fprintf(warn, "cg start: %s is a link, which cg doesn't follow; starting the agent without it\n", session.Neutralise(path))
		return "", nil
	}
	// A tracked copy can only have come with the repository: it is set aside
	// before its content counts for anything, so it can't stop the session
	// either.
	state, marker := localConfigGitState(ctx, dir)
	switch state {
	case gitTracked:
		_, _ = fmt.Fprintf(warn, "cg start: %s is tracked by git, but holds one machine's settings; starting the agent without it: `git rm --cached %s` and add it to .gitignore\n", session.Neutralise(path), workspace.LocalConfigFile)
		return "", nil
	case gitUnknown:
		found := ""
		if marker != "" {
			found = " (repository " + session.Neutralise(marker) + ")"
		}
		_, _ = fmt.Fprintf(warn, "cg start: %s: git couldn't tell whether it tracks the file%s; starting the agent without it\n", session.Neutralise(path), found)
		return "", nil
	case gitUnignored:
		_, _ = fmt.Fprintf(warn, "cg start: %s is not ignored by git; add it to .gitignore so it isn't committed\n", session.Neutralise(path))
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
		_, _ = fmt.Fprintf(warn, "cg start: %s: session.claudeConfigDir %s is not a folder; starting the agent without it\n", session.Neutralise(path), session.Neutralise(seat))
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
// closed: when git answers for a repository, any answer but its own "no such
// file in the index" (exit 1 from ls-files --error-unmatch) is gitUnknown; when
// git can't answer at all (it is missing, refuses or can't read the
// repository, or runs out of time) and a repository sits at dir or above it,
// that is gitUnknown too, with the repository's .git as the second result. A
// tracked copy must never be used.
func localConfigGitState(ctx context.Context, dir string) (state localConfigState, marker string) {
	if gitx.Available() {
		if _, err := gitx.RunClean(ctx, dir, "rev-parse", "--git-dir"); err == nil {
			// Where case folds, a file git tracks under another spelling is
			// this file: match the name as git finds it.
			fold, _ := gitx.RunClean(ctx, dir, "config", "--bool", "core.ignorecase")
			spec := gitx.LiteralPathspec(workspace.LocalConfigFile, fold == "true")
			// --no-literal-pathspecs (here and below) on top of RunClean
			// dropping git's pathspec variables: the pathspec magic must never
			// be read as part of the name.
			_, err := gitx.RunClean(ctx, dir, "--no-literal-pathspecs", "ls-files", "--error-unmatch", "--", spec)
			if err == nil {
				return gitTracked, ""
			}
			var ee *exec.ExitError
			if !errors.As(err, &ee) || ee.ExitCode() != 1 || ctx.Err() != nil {
				return gitUnknown, ""
			}
			// A file system can map more spellings to one file than git's
			// case folding does (Unicode case, ignored code points): a tracked
			// entry that is the same file counts too.
			switch tracked, ok := tracksSameFile(ctx, dir); {
			case !ok:
				return gitUnknown, ""
			case tracked:
				return gitTracked, ""
			}
			if _, err := gitx.RunClean(ctx, dir, "--no-literal-pathspecs", "check-ignore", "-q", "--", workspace.LocalConfigFile); err != nil {
				return gitUnignored, ""
			}
			return gitIgnored, ""
		}
	}
	if marker := findRepoMarker(dir); marker != "" {
		return gitUnknown, marker
	}
	return gitIgnored, "" // nothing to commit it to
}

// tracksSameFile reports whether a file git tracks directly in dir is, on
// this file system, the same file as dir's .cg.local.json; ok is false when
// git or the file system couldn't answer.
func tracksSameFile(ctx context.Context, dir string) (tracked, ok bool) {
	local, err := os.Lstat(filepath.Join(dir, workspace.LocalConfigFile))
	if errors.Is(err, fs.ErrNotExist) {
		return false, true // gone since: nothing to use either
	}
	if err != nil {
		return false, false
	}
	// ":(glob)*" matches no "/": only the entries directly in dir.
	out, err := gitx.RunCleanRaw(ctx, dir, "--no-literal-pathspecs", "ls-files", "-z", "--", ":(glob)*")
	if err != nil {
		return false, false
	}
	for _, name := range strings.Split(string(out), "\x00") {
		if name == "" {
			continue
		}
		// Lstat: a tracked link to the file is not the file.
		if info, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(name))); err == nil && os.SameFile(info, local) {
			return true, true
		}
	}
	return false, true
}

// findRepoMarker looks for a repository git would find from dir without
// asking git: a .git folder holding HEAD, or a .git file naming its git
// directory ("gitdir: …", as in a linked worktree), in dir or a folder above
// it, stopping at the folders GIT_CEILING_DIRECTORIES lists, as git does. It
// walks the path as given and with links resolved (git starts from the
// resolved one), and returns the .git path it found, or "".
func findRepoMarker(dir string) string {
	var ceilings []string
	for _, c := range filepath.SplitList(os.Getenv("GIT_CEILING_DIRECTORIES")) {
		if c != "" && filepath.IsAbs(c) {
			ceilings = append(ceilings, filepath.Clean(c), evalOr(filepath.Clean(c)))
		}
	}
	isCeiling := func(d string) bool {
		for _, c := range ceilings {
			if d == c {
				return true
			}
		}
		return false
	}
	for _, start := range []string{filepath.Clean(dir), evalOr(dir)} {
		for d := start; ; {
			if m := filepath.Join(d, ".git"); looksLikeRepo(m) {
				return m
			}
			parent := filepath.Dir(d)
			if parent == d || isCeiling(parent) {
				break
			}
			d = parent
		}
	}
	return ""
}

// looksLikeRepo reports whether the .git entry at path is a repository's: a
// folder with a HEAD file, or a regular file that starts with "gitdir:". Only
// an entry that isn't there says no: one cg can't read (no permission) may be
// a repository, so it counts as one.
func looksLikeRepo(path string) bool {
	info, err := os.Stat(path) //nolint:gosec // only stats a .git entry in or above the workspace
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	if info.IsDir() {
		_, err := os.Stat(filepath.Join(path, "HEAD")) //nolint:gosec // as above, read only
		return err == nil || !errors.Is(err, fs.ErrNotExist)
	}
	if !info.Mode().IsRegular() {
		// Git skips anything else too; opening a FIFO would block.
		return false
	}
	f, err := os.Open(path) //nolint:gosec // a .git file in or above the workspace, read only
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	defer func() { _ = f.Close() }()
	head := make([]byte, len("gitdir:"))
	n, _ := io.ReadFull(f, head)
	return string(head[:n]) == "gitdir:"
}

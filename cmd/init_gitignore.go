package cmd

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/manifest"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// localConfigIgnoreComment explains the .gitignore entry `cg init` adds for
// the machine-local settings file.
const localConfigIgnoreComment = "# cg machine-local settings (one person, one machine): never committed."

// ensureGitignoreEntry adds pattern, under comment, to dir's .gitignore when no
// line of it is pattern or /pattern already (as git reads the line), creating
// the file if there is none. A CRLF file gets CRLF lines. It reports whether it
// changed the file (with apply false: whether it would).
//
// A .gitignore that is a link is left alone (errGitignoreLink): a cloned
// workspace could point it at any file, its own .git/config included, and git
// doesn't read a .gitignore that is a link in the working tree either. So is
// one that isn't a regular file (errGitignoreNotFile).
func ensureGitignoreEntry(dir, pattern, comment string, apply bool) (bool, error) {
	path := filepath.Join(dir, ".gitignore")
	if info, err := os.Lstat(path); err == nil {
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			return false, errGitignoreLink
		case !info.Mode().IsRegular():
			// A folder, or a FIFO, whose open would block.
			return false, errGitignoreNotFile
		}
	}
	raw, err := os.ReadFile(path) //nolint:gosec // fixed name under the workspace root
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	content := string(raw)
	for _, line := range strings.Split(content, "\n") {
		// Git ignores trailing spaces (unless escaped), but not leading ones
		// or tabs: " x.json" is another pattern.
		line = strings.TrimRight(strings.TrimSuffix(line, "\r"), " ")
		if line == pattern || line == "/"+pattern {
			return false, nil
		}
	}
	if !apply {
		return true, nil
	}
	crlf := manifest.AllCRLF(content)
	add := comment + "\n" + pattern + "\n"
	switch {
	case content == "":
	case strings.HasSuffix(content, "\n\n"), strings.HasSuffix(content, "\r\n\r\n"):
	case strings.HasSuffix(content, "\n"):
		add = "\n" + add
	default:
		add = "\n\n" + add
	}
	if crlf {
		add = manifest.CRLF(add)
	}
	return true, extension.WriteFileAtomic(path, []byte(content+add), 0o644)
}

// errGitignoreLink means the workspace's .gitignore is a link, which cg
// doesn't write through.
var errGitignoreLink = errors.New(".gitignore is a link; not changed")

// errGitignoreNotFile means the workspace's .gitignore is something other than
// a regular file (a folder, a FIFO), which cg doesn't read or write.
var errGitignoreNotFile = errors.New(".gitignore is not a regular file; not changed")

// gitignoreLeftAlone reports whether err from ensureGitignoreEntry means the
// .gitignore was left as it is for a reason the user settles by hand (a link,
// not a regular file, or a file or folder cg may not write), so the caller
// warns and carries on.
func gitignoreLeftAlone(err error) bool {
	return errors.Is(err, errGitignoreLink) || errors.Is(err, errGitignoreNotFile) || errors.Is(err, fs.ErrPermission)
}

// syncLocalConfigIgnore is `cg sync`'s part of keeping .cg.local.json out of
// git: a workspace made before `cg init` added the entry gets it here (listed
// by the dry run, which names the command that applies, and added by --apply).
func syncLocalConfigIgnore(dir string, apply bool, command string) error {
	changed, err := ensureGitignoreEntry(dir, workspace.LocalConfigFile, localConfigIgnoreComment, apply)
	if gitignoreLeftAlone(err) {
		_, _ = fmt.Fprintf(stderr(), "warning: %v: add %s to it by hand\n", err, workspace.LocalConfigFile)
		return nil
	}
	if err != nil {
		return fmt.Errorf("updating .gitignore: %w", err)
	}
	if !changed {
		return nil
	}
	if apply {
		_, _ = fmt.Fprintf(stdout(), "\n.gitignore:\n  - Added %s (machine-local settings, never committed)\n", workspace.LocalConfigFile)
	} else {
		_, _ = fmt.Fprintf(stdout(), "\n.gitignore (run `%s` to fix):\n  - Would add %s (machine-local settings, never committed)\n", command, workspace.LocalConfigFile)
	}
	return nil
}

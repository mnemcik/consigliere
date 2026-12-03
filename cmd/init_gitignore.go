package cmd

import (
	"errors"
	"fmt"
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
// A .gitignore that is a link to a file outside dir is left alone
// (errGitignoreOutside): a cloned workspace could point it anywhere.
func ensureGitignoreEntry(dir, pattern, comment string, apply bool) (bool, error) {
	path := filepath.Join(dir, ".gitignore")
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		realRoot, rerr := filepath.EvalSymlinks(dir)
		if rerr != nil {
			return false, rerr
		}
		target, terr := filepath.EvalSymlinks(path)
		if terr != nil {
			// A dangling link: writing would create its target, wherever it is.
			return false, errGitignoreOutside
		}
		if rel, rerr := filepath.Rel(realRoot, target); rerr != nil || rel == ".." ||
			strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return false, errGitignoreOutside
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

// errGitignoreOutside means the workspace's .gitignore is a link to a file
// outside it (or a dangling one), which cg doesn't write.
var errGitignoreOutside = errors.New(".gitignore is a link to a file outside the workspace, or to no file; not changed")

// syncLocalConfigIgnore is `cg sync`'s part of keeping .cg.local.json out of
// git: a workspace made before `cg init` added the entry gets it here (listed
// by the dry run, added by --apply).
func syncLocalConfigIgnore(dir string, apply bool) error {
	changed, err := ensureGitignoreEntry(dir, workspace.LocalConfigFile, localConfigIgnoreComment, apply)
	if errors.Is(err, errGitignoreOutside) {
		fmt.Fprintf(os.Stderr, "warning: %v: add %s to it by hand\n", err, workspace.LocalConfigFile)
		return nil
	}
	if err != nil {
		return fmt.Errorf("updating .gitignore: %w", err)
	}
	if !changed {
		return nil
	}
	if apply {
		fmt.Printf("\n.gitignore:\n  - Added %s (machine-local settings, never committed)\n", workspace.LocalConfigFile)
	} else {
		fmt.Printf("\n.gitignore (run `cg sync --apply` to fix):\n  - Would add %s (machine-local settings, never committed)\n", workspace.LocalConfigFile)
	}
	return nil
}

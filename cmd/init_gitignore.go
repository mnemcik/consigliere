package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/manifest"
)

// localConfigIgnoreComment explains the .gitignore entry `cg init` adds for
// the machine-local settings file.
const localConfigIgnoreComment = "# cg machine-local settings (one person, one machine): never committed."

// ensureGitignoreEntry adds pattern, under comment, to dir's .gitignore when no
// line of it is pattern or /pattern already (as git reads the line), creating
// the file if there is none. A CRLF file gets CRLF lines. It reports whether it
// changed the file.
func ensureGitignoreEntry(dir, pattern, comment string) (bool, error) {
	path := filepath.Join(dir, ".gitignore")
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

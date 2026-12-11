package session

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/mnemcik/consigliere/internal/gitbash"
	"github.com/mnemcik/consigliere/internal/meta"
	"github.com/mnemcik/consigliere/internal/nofollow"
)

// StatuslineInput is the statusLine hook payload the renderer consumes.
type StatuslineInput struct {
	CWD       string
	SessionID string
	Raw       []byte // the original stdin JSON, forwarded to the upstream statusline
}

// Statusline renders the status line: the upstream output (if an upstream is
// configured) followed by a colored "[area/project]" badge for the active
// session, with a trailing red ● when the session is dirty. It returns the base
// output unchanged when there is no workspace or no badge context. Ports
// statusline.sh (the workspace-specific caveman badge is intentionally dropped —
// a workspace can re-add it via its own wrapper). badgeFormat uses {area} and
// {project} tokens (default "[{area}/{project}]").
func Statusline(ctx context.Context, root string, in StatuslineInput, upstream, badgeFormat string) string {
	base := runUpstream(ctx, upstream, in.Raw)

	if root == "" {
		return base
	}
	c, err := ReadContext(root, in.SessionID)
	if err != nil || c == nil || (c.Area == "" && c.Project == "") {
		return base
	}

	badge := renderBadge(root, c, badgeFormat)
	if base == "" {
		return badge
	}
	return base + "\n" + badge
}

// upstreamTimeout bounds how long the configured upstream may run before the
// status line falls back to the badge alone. Generous enough for a git-driven
// status line, short enough that a hung command never blocks the CLI. A var (not
// a const) so tests can shorten it.
var upstreamTimeout = 2 * time.Second

// runUpstream executes the configured upstream as a shell command, forwarding
// the hook's stdin JSON, and returns its stdout. upstream is a command string
// (run via "bash -c"), so it can reproduce whatever the user's prior statusLine
// was — "bash ~/.claude/statusline.sh", "node line.js", or a bare executable
// path (which still runs, e.g. "bash -c /abs/path.sh"). Any error — including the
// timeout below — yields "" so a broken or slow upstream never breaks the status
// line.
func runUpstream(ctx context.Context, upstream string, input []byte) string {
	if upstream == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, upstreamTimeout)
	defer cancel()
	// #nosec G204 -- upstream is trusted workspace config (.cg.json), the same
	// trust level as the .claude/settings.json statusLine command and hook
	// wrappers Claude Code already executes. The shell ("bash -c") is required so
	// the value can be a full command (e.g. "bash ~/.claude/statusline.sh"), not
	// only a bare path. A malicious workspace could run code here exactly as it
	// could via settings.json, so the real trust boundary is opening an untrusted
	// workspace, not this call.
	cmd := exec.CommandContext(ctx, upstreamShell(), "-c", bashCommand(upstream))
	cmd.Stdin = strings.NewReader(string(input))
	// Killing bash on timeout doesn't kill its children on Windows, and a child
	// that holds stdout open would keep Output waiting for it: stop waiting soon
	// after the kill.
	cmd.WaitDelay = 100 * time.Millisecond
	out, err := cmd.Output()
	// ErrWaitDelay means the upstream exited on time and only a child of it was
	// still holding stdout: its output is complete, so keep it.
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return ""
	}
	return strings.TrimRight(string(out), "\n")
}

// upstreamShell returns the bash to run the upstream with. On Windows that is
// Git Bash, the bash Claude Code runs the status line itself with, rather than
// the first bash on PATH, which can be WSL's. Without Git Bash it falls back to
// PATH, so another bash a user has set up still works.
func upstreamShell() string {
	if isWindows {
		if p, ok := gitbash.Find(""); ok {
			return p
		}
	}
	return "bash"
}

// bashCommand returns upstream as a command for bash -c. On Windows a bare
// script path such as C:\Users\me\up.sh would lose its backslashes to bash's
// quoting, so a value that names an existing file is passed as a quoted path
// with forward slashes, which Git Bash accepts.
func bashCommand(upstream string) string {
	if !isWindows || !fileExists(upstream) {
		return upstream
	}
	return "'" + strings.ReplaceAll(filepath.ToSlash(upstream), "'", `'\''`) + "'"
}

func renderBadge(root string, c *Context, badgeFormat string) string {
	if badgeFormat == "" {
		badgeFormat = "[{area}/{project}]"
	}
	label := strings.NewReplacer("{area}", Neutralise(c.Area), "{project}", Neutralise(c.Project)).Replace(badgeFormat)
	// Collapse an empty side of "area/project" when only one is set.
	label = strings.ReplaceAll(label, "[/", "[")
	label = strings.ReplaceAll(label, "/]", "]")

	code := resolveColor(root, c)
	badge := fmt.Sprintf("\033[1;%dm%s\033[0m", code, label)
	if c.Dirty {
		badge += " \033[1;31m●\033[0m"
	}
	return badge
}

// colorCodes maps the named colors used in project/area Meta blocks to ANSI SGR
// foreground codes.
var colorCodes = map[string]int{
	"red": 31, "green": 32, "yellow": 33, "blue": 34,
	"magenta": 35, "purple": 35, "cyan": 36, "white": 97,
	"bright-red": 91, "bred": 91, "bright-green": 92, "bgreen": 92,
	"bright-yellow": 93, "byellow": 93, "bright-blue": 94, "bblue": 94,
	"bright-magenta": 95, "bmagenta": 95, "bright-purple": 95,
	"bright-cyan": 96, "bcyan": 96,
}

// resolveColor picks the badge color: project README **Color:**, then area
// **Color:**, then a deterministic hash of the slug. A file is read only for a
// PathSafe value. The project README is read only when it is a regular file
// reached through real directories (readProjectColor).
func resolveColor(root string, c *Context) int {
	if PathSafe(c.Project) {
		if code, ok := colorCodes[readProjectColor(root, c.Project)]; ok {
			return code
		}
	}
	if PathSafe(c.Area) {
		if code, ok := colorCodes[readColor(filepath.Join(root, "areas", c.Area+".md"))]; ok {
			return code
		}
	}
	slug := c.Project
	if slug == "" {
		slug = c.Area
	}
	return colorFromSlug(slug)
}

// readColor returns the badge colour declared by a project README or area
// file, or "" when unset. Metadata parsing lives in internal/meta, which
// accepts both YAML frontmatter and a `## Meta` block.
func readColor(file string) string {
	f, err := meta.Read(file)
	if err != nil {
		return ""
	}
	return f.Color
}

// readProjectColor returns the badge colour declared by the README of the
// project slug in the workspace at root, or "" when unset. The projects
// folder, the project's folder and its README can come from a shared or
// cloned workspace, so none of them is followed when it is a link, and the
// README is read only when it is a regular file (nofollow.OpenUnder).
func readProjectColor(root, slug string) string {
	file, err := nofollow.OpenUnder(root, filepath.Join("projects", slug, "README.md"))
	if err != nil {
		return ""
	}
	defer func() { _ = file.Close() }()
	f, err := meta.Parse(file)
	if err != nil {
		return ""
	}
	return f.Color
}

// brightPalette is the deterministic fallback color set (ANSI bright + normal).
var brightPalette = []int{91, 92, 93, 94, 95, 96, 31, 32, 33, 34, 35, 36}

func colorFromSlug(slug string) int {
	h := fnv.New32a()
	_, _ = h.Write([]byte(slug))
	//nolint:gosec // len(brightPalette) is a fixed small constant; no overflow
	return brightPalette[h.Sum32()%uint32(len(brightPalette))]
}

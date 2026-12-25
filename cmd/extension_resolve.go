package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// Copied files that both the user and the extension changed are left as the
// user's and recorded as pending (see internal/extension/ownership.go). These
// commands list them, show both changes, and settle each one.

var extPendingJSON bool

var (
	extResolveKeep  bool
	extResolveTake  bool
	extResolveMerge bool
)

var extPendingCmd = &cobra.Command{
	Use:   "pending",
	Short: "List extension files with an upstream change you haven't taken",
	Args:  cobra.NoArgs,
	RunE:  runExtPending,
}

var extDiffCmd = &cobra.Command{
	Use:   "diff <name> <file>",
	Short: "Show the extension's change and your change to a pending file",
	Args:  cobra.ExactArgs(2),
	RunE:  runExtDiff,
}

var extResolveCmd = &cobra.Command{
	Use:   "resolve <name> <file> --merge|--keep|--take",
	Short: "Settle a pending extension file",
	Long: `Settle a file that both you and the extension changed since cg last wrote it.

  --merge  three-way merge the extension's change into your file; refused unless the merge is clean
  --keep   keep your file as it is
  --take   replace your file with the extension's version

Each makes the extension's current version the new baseline, so the file is not
raised again until the extension changes it again.`,
	Args: cobra.ExactArgs(2),
	RunE: runExtResolve,
}

func init() {
	extensionCmd.AddCommand(extPendingCmd, extDiffCmd, extResolveCmd)
	extPendingCmd.Flags().BoolVar(&extPendingJSON, "json", false, "output as JSON")
	extResolveCmd.Flags().BoolVar(&extResolveMerge, "merge", false, "merge the extension's change into your file (clean merges only)")
	extResolveCmd.Flags().BoolVar(&extResolveKeep, "keep", false, "keep your file")
	extResolveCmd.Flags().BoolVar(&extResolveTake, "take", false, "take the extension's version")
	extResolveCmd.MarkFlagsMutuallyExclusive("merge", "keep", "take")
	extResolveCmd.MarkFlagsOneRequired("merge", "keep", "take")
}

// pendingEntry is one row of `cg extension pending --json`.
type pendingEntry struct {
	Extension string `json:"extension"`
	File      string `json:"file"`
}

func runExtPending(cmd *cobra.Command, _ []string) error {
	cmd.SilenceUsage = true
	root, cfg, err := requireWorkspace(cmd)
	if err != nil {
		return err
	}
	rows := pendingRows(extension.PendingAll(root, cfg.Extensions))
	out := cmd.OutOrStdout()
	if extPendingJSON {
		if rows == nil {
			rows = []pendingEntry{}
		}
		data, err := json.MarshalIndent(rows, "", "  ")
		if err != nil {
			return err
		}
		_, _ = fmt.Fprintln(session.RawWriter(out), string(data))
		return nil
	}
	if len(rows) == 0 {
		_, _ = fmt.Fprintln(out, "no pending extension files")
		return nil
	}
	for _, r := range rows {
		_, _ = fmt.Fprintf(out, "%s\t%s\n", session.Neutralise(r.Extension), session.Neutralise(r.File))
	}
	return nil
}

func pendingRows(all map[string][]extension.PendingFile) []pendingEntry {
	names := make([]string, 0, len(all))
	for n := range all {
		names = append(names, n)
	}
	sort.Strings(names)
	var rows []pendingEntry
	for _, n := range names {
		for _, p := range all[n] {
			rows = append(rows, pendingEntry{Extension: n, File: p.Dest})
		}
	}
	return rows
}

// pendingTarget loads what diff and resolve need for one pending file.
type pendingTarget struct {
	root    string
	ref     *workspace.ExtensionRef
	ledger  *extension.Ledger
	index   int // into ledger.Pending
	file    extension.PendingFile
	path    string // absolute path of the workspace file
	base    []byte
	theirs  []byte
	current []byte
	exists  bool // the workspace file exists
	crlf    bool // the workspace file uses only CRLF line endings
	blobErr error
}

func toLF(b []byte) []byte { return bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")) }

// usesCRLF reports whether every line ending in b is CRLF. A file with mixed
// endings is written back with LF.
func usesCRLF(b []byte) bool {
	crlf := bytes.Count(b, []byte("\r\n"))
	return crlf > 0 && crlf == bytes.Count(b, []byte("\n"))
}

// styled returns data in the workspace file's line-ending style.
func (t *pendingTarget) styled(data []byte) []byte {
	if !t.crlf {
		return data
	}
	return bytes.ReplaceAll(toLF(data), []byte("\n"), []byte("\r\n"))
}

func loadPending(cmd *cobra.Command, root string, cfg *workspace.Config, name, file string) (*pendingTarget, error) {
	ref, ok := findExtension(cfg, name)
	if !ok {
		return nil, notInstalledError(cfg, name)
	}
	if !extension.ValidName(name) {
		return nil, refusedEntryError(name)
	}
	ledger, err := extension.EntryLedger(root, ref)
	if err != nil {
		return nil, fmt.Errorf("reading ledger for %q: %w", name, err)
	}
	dest, err := workspaceRel(root, file)
	if err != nil {
		return nil, err
	}
	t := &pendingTarget{root: root, ref: ref, ledger: ledger, index: -1}
	if ledger != nil {
		for i, p := range ledger.Pending {
			if p.Dest == dest {
				t.index, t.file = i, p
			}
		}
	}
	if t.index < 0 {
		return nil, cgerr.New(cgerr.ExitUsage, "%s is not pending for %q; `cg extension pending` lists what is", session.Neutralise(dest), name)
	}
	t.path = filepath.Join(root, filepath.FromSlash(dest))
	// The versions are needed by diff, --merge and --take, not by --keep, so
	// a failure to read them is kept for the commands that need them.
	if t.file.Base != "" {
		t.base, t.blobErr = extension.BlobContent(cmd.Context(), ref, t.file.Base)
	}
	if t.blobErr == nil {
		t.theirs, t.blobErr = extension.BlobContent(cmd.Context(), ref, t.file.Upstream)
	}
	t.base, t.theirs = toLF(t.base), toLF(t.theirs)
	t.current, err = os.ReadFile(t.path) //nolint:gosec // a recorded workspace file
	switch {
	case err == nil:
		t.exists = true
		// Compare and merge with LF line endings, as the repo stores them;
		// a result is written back in the file's own style.
		t.crlf = usesCRLF(t.current)
		t.current = toLF(t.current)
	case !os.IsNotExist(err):
		return nil, err
	}
	return t, nil
}

// workspaceRel turns a file argument (relative to the current directory, or
// absolute) into the slash-separated, workspace-relative path the ledger uses.
func workspaceRel(root, file string) (string, error) {
	abs := file
	if !filepath.IsAbs(abs) {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		abs = filepath.Join(cwd, file)
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	// Resolve symlinks on both sides (macOS temp dirs sit behind /var).
	if r, err := filepath.EvalSymlinks(rootAbs); err == nil {
		rootAbs = r
	}
	if d, err := filepath.EvalSymlinks(filepath.Dir(abs)); err == nil {
		abs = filepath.Join(d, filepath.Base(abs))
	}
	rel, err := filepath.Rel(rootAbs, abs)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", cgerr.New(cgerr.ExitUsage, "%s is outside the workspace", session.Neutralise(file))
	}
	return filepath.ToSlash(rel), nil
}

func runExtDiff(cmd *cobra.Command, args []string) error {
	cmd.SilenceUsage = true
	root, cfg, err := requireWorkspace(cmd)
	if err != nil {
		return err
	}
	t, err := loadPending(cmd, root, cfg, args[0], args[1])
	if err != nil {
		return err
	}
	if t.blobErr != nil {
		return t.blobErr
	}
	out := cmd.OutOrStdout()
	dest := session.Neutralise(t.file.Dest)
	if t.file.Base == "" {
		_, _ = fmt.Fprintf(out, "cg has no record of the version it installed for %s (it was installed before cg recorded one), so it can't separate the two changes. This is your file against the extension's version:\n\n", dest)
		if err := writeDiff(cmd.Context(), out, t.current, t.theirs, "yours", "extension"); err != nil {
			return err
		}
		_, _ = fmt.Fprintln(out, "\nWithout a base there is no three-way merge: choose --keep or --take.")
		return nil
	}
	if t.file.UncertainBase {
		_, _ = fmt.Fprintln(out, "Note: this was installed before cg recorded what it wrote, so \"installed\" below is the version cg found on this machine and may not be exactly what was installed.")
		_, _ = fmt.Fprintln(out)
	}
	if !t.exists {
		_, _ = fmt.Fprintf(out, "You deleted %s. --take restores the extension's version; --keep leaves it deleted.\n\n", dest)
	}
	_, _ = fmt.Fprintf(out, "## The extension's change to %s (what cg installed → its new version)\n\n", dest)
	if err := writeDiff(cmd.Context(), out, t.base, t.theirs, "installed", "extension"); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "\n## Your change to %s (what cg installed → your file)\n\n", dest)
	if err := writeDiff(cmd.Context(), out, t.base, t.current, "installed", "yours"); err != nil {
		return err
	}
	if !t.exists {
		return nil
	}
	if _, clean, err := mergeFile(cmd.Context(), t.current, t.base, t.theirs); err == nil {
		if clean {
			_, _ = fmt.Fprintln(out, "\nA three-way merge is clean: `--merge` would apply.")
		} else {
			_, _ = fmt.Fprintln(out, "\nThe changes overlap: a three-way merge is not clean, so `--merge` would be refused.")
		}
	}
	return nil
}

func runExtResolve(cmd *cobra.Command, args []string) error {
	cmd.SilenceUsage = true
	root, cfg, release, err := requireLockedWorkspace(cmd)
	if err != nil {
		return err
	}
	defer release()
	t, err := loadPending(cmd, root, cfg, args[0], args[1])
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	dest := session.Neutralise(t.file.Dest)
	if t.blobErr != nil && !extResolveKeep {
		return t.blobErr
	}
	if err := extension.CheckLedger(t.root, args[0]); err != nil {
		return cgerr.New(cgerr.ExitUsage, "%v", err)
	}
	if !extResolveKeep {
		if err := extension.CheckCopyDestination(t.root, t.file.Dest); err != nil {
			return cgerr.New(cgerr.ExitUsage, "%v; --keep leaves the file as it is", err)
		}
	}
	switch {
	case extResolveTake:
		if err := extension.WriteFile(t.root, t.file.Dest, t.styled(t.theirs), 0o644); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "%s: took the extension's version\n", dest)
	case extResolveMerge:
		switch {
		case t.file.Base == "":
			return cgerr.New(cgerr.ExitUsage, "%s: cg doesn't know the version it installed, so there is nothing to merge against; choose --keep or --take", dest)
		case !t.exists:
			return cgerr.New(cgerr.ExitUsage, "%s: you deleted the file, so there is nothing to merge into; --take restores it, --keep leaves it deleted", dest)
		}
		merged, clean, err := mergeFile(cmd.Context(), t.current, t.base, t.theirs)
		if err != nil {
			return err
		}
		if !clean {
			return mergeOverlapError(dest, args[0], t.file.Dest)
		}
		if err := extension.WriteFile(t.root, t.file.Dest, t.styled(merged), 0o644); err != nil {
			return err
		}
		_, _ = fmt.Fprintf(out, "%s: merged the extension's change into your file\n", dest)
	default: // --keep
		if t.exists {
			_, _ = fmt.Fprintf(out, "%s: kept your file\n", dest)
		} else {
			_, _ = fmt.Fprintf(out, "%s: left deleted\n", dest)
		}
	}
	// The extension's current version is the new baseline: the file is raised
	// again only when the extension changes it again.
	if t.ledger.Files == nil {
		t.ledger.Files = map[string]string{}
	}
	t.ledger.Files[t.file.Dest] = t.file.Upstream
	t.ledger.Pending = append(t.ledger.Pending[:t.index], t.ledger.Pending[t.index+1:]...)
	if err := t.ledger.Save(t.root); err != nil {
		return fmt.Errorf("writing ledger for %q: %w", args[0], err)
	}
	return nil
}

// mergeFile three-way merges theirs into ours over base with git merge-file and
// reports whether the result is clean.
func mergeFile(ctx context.Context, ours, base, theirs []byte) (merged []byte, clean bool, err error) {
	dir, err := os.MkdirTemp("", "cg-merge-")
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	paths := []string{filepath.Join(dir, "yours"), filepath.Join(dir, "installed"), filepath.Join(dir, "extension")}
	for i, data := range [][]byte{ours, base, theirs} {
		if err := os.WriteFile(paths[i], data, 0o600); err != nil { //nolint:gosec // fixed names in our own temp dir
			return nil, false, err
		}
	}
	// #nosec G204 -- fixed "git" binary; the arguments are temp file paths.
	c := exec.CommandContext(ctx, "git", "merge-file", "-p", "-L", "yours", "-L", "installed", "-L", "extension", paths[0], paths[1], paths[2])
	merged, err = c.Output()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return merged, true, nil
	case errors.As(err, &exit) && exit.ExitCode() > 0 && exit.ExitCode() < 128:
		return merged, false, nil // the exit code counts the conflicts
	default:
		return nil, false, fmt.Errorf("git merge-file: %w", err)
	}
}

// writeDiff prints a unified diff from a to b with git diff --no-index.
func writeDiff(ctx context.Context, w io.Writer, a, b []byte, aName, bName string) error {
	dir, err := os.MkdirTemp("", "cg-diff-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	pa, pb := filepath.Join(dir, aName), filepath.Join(dir, bName)
	if err := os.WriteFile(pa, a, 0o600); err != nil { //nolint:gosec // fixed names in our own temp dir
		return err
	}
	if err := os.WriteFile(pb, b, 0o600); err != nil { //nolint:gosec // fixed names in our own temp dir
		return err
	}
	// #nosec G204 -- fixed "git" binary; the arguments are temp file paths.
	c := exec.CommandContext(ctx, "git", "diff", "--no-index", "--no-color", "--src-prefix=", "--dst-prefix=", aName, bName)
	c.Dir = dir
	out, err := c.Output()
	var exit *exec.ExitError
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		return fmt.Errorf("git diff: %w", err)
	}
	if len(out) == 0 {
		_, _ = fmt.Fprintln(w, "(no change)")
		return nil
	}
	// The diff shows file contents: each line is neutralised, keeping its
	// line break and its tabs (indentation in Makefiles and Go code), which
	// can't start a line or hide text.
	_, err = io.WriteString(w, session.NeutraliseLines(string(out)))
	return err
}

// mergeOverlapError is resolve --merge's error for a merge that isn't clean.
// dest is the file as printed; name and file are the extension name and the
// pending destination, which go into the suggested command only when both
// print unchanged and neither starts with "-".
func mergeOverlapError(dest, name, file string) error {
	if !session.CommandArg(name) || !session.CommandArg(file) {
		return cgerr.New(cgerr.ExitUsage,
			"%s: your change and the extension's overlap, so the merge isn't clean; edit the file by hand (see cg extension diff; "+
				"the extension name or path holds characters cg doesn't print, shown as ?, or starts with -, so no command is given), then run --keep", dest)
	}
	return cgerr.New(cgerr.ExitUsage,
		"%s: your change and the extension's overlap, so the merge isn't clean; edit the file by hand (see `cg extension diff %s %s`), then run --keep",
		dest, session.ShellWord(name), session.ShellWord(file))
}

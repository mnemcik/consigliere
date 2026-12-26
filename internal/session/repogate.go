package session

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/shellx"
)

// The repo-gate (G1–G8) is the write-time prompt: the first watched call per
// external repository per session, in that repository's primary clone (its
// main worktree), is denied with a reason that points at a session worktree;
// a retry is let through. It runs as the PreToolUse hook `cg session
// repo-gate` for Write, Edit and NotebookEdit, and inside `cg push-policy gate`
// for Bash. It fails open: any problem means no output.

// RepoGateInput is what the repo-gate reads from a PreToolUse hook payload.
type RepoGateInput struct {
	SessionID    string
	CWD          string // the hook's top-level cwd
	ToolName     string
	FilePath     string // tool_input.file_path (Write, Edit)
	NotebookPath string // tool_input.notebook_path (NotebookEdit)
	Command      string // tool_input.command (Bash)
}

// repoGateSuffix names the per-session "told" state file. It ends in neither
// .json nor .lock, so badge readers and the lock pruning never pick it up.
const repoGateSuffix = ".repogate"

// RepoGateFile is the session's repo-gate state file under the badge root.
func RepoGateFile(root, sessionID string) string {
	return filepath.Join(ContextDir(root), sessionID+repoGateSuffix)
}

// RepoGate decides a watched call for the session whose workspace repo has
// the main worktree root badgeRoot (where its badges and locks live). It
// returns the deny JSON and true when the call's target is inside the primary
// clone of an external repository the session has not been told about,
// recording that repository as told first (G2); otherwise "" and false (G3,
// G7).
func RepoGate(ctx context.Context, badgeRoot string, in *RepoGateInput) (string, bool) {
	if badgeRoot == "" || !ValidSessionID(in.SessionID) {
		return "", false
	}
	var repos []string
	probed := map[string]bool{}
	for _, t := range repoGateTargets(in) {
		if probed[t] {
			continue
		}
		probed[t] = true
		repo := externalPrimaryClone(ctx, badgeRoot, t)
		if repo == "" || containsTold(repos, repo) {
			continue
		}
		repos = append(repos, repo)
	}
	if len(repos) == 0 {
		return "", false
	}
	if err := ensureContextDir(badgeRoot); err != nil {
		return "", false
	}
	var deny string
	err := withBadgeLock(badgeRoot, in.SessionID, func() error {
		path := RepoGateFile(badgeRoot, in.SessionID)
		told, err := readTold(path)
		if err != nil {
			return err
		}
		for _, r := range repos {
			if containsTold(told, r) {
				continue
			}
			if err := appendTold(path, r); err != nil {
				return err
			}
			deny = r
			return nil
		}
		return nil
	})
	if err != nil || deny == "" {
		return "", false
	}
	return repoGateDeny(deny), true
}

// repoGateDeny is the PreToolUse deny for repo, in the push gate's shape. The
// path is neutralised, and a path that neutralising changed gets no command,
// as in externalWorktreeWarning.
func repoGateDeny(repo string) string {
	create := "run `cg worktree create --repo " + ShellWord(repo) + " <slug>` and work in the path it prints. "
	if !Printable(repo) {
		create = "run cg worktree create --repo with this repository's path and work in the path it prints " +
			"(its path holds characters cg doesn't print, shown as ?, so no command is given). "
	}
	reason := Neutralise(repo) + " is the primary clone (main worktree) of a repository outside this session's workspace, " +
		"and another session may share this checkout's git index. To work in a worktree of your own, " + create +
		"If working in the primary clone is intended, retry the same call: this session is not asked again for this repository."
	b, _ := json.Marshal(map[string]any{
		"hookSpecificOutput": map[string]any{
			"hookEventName":            "PreToolUse",
			"permissionDecision":       "deny",
			"permissionDecisionReason": reason,
		},
	})
	return string(b)
}

// readTold returns the repositories recorded in the state file at path (one
// per line, / separators). A missing file, and an entry that isn't a file cg
// reads (a link, a FIFO, a directory: openBadge and badgeIsFile, as for a
// badge), record nothing; such an entry is never read or waited on.
func readTold(path string) ([]string, error) {
	f, err := openBadge(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) || isNotFileOpenErr(err) {
			return nil, nil
		}
		return nil, err
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if ok, err := badgeIsFile(f, fi); err != nil || !ok {
		return nil, err
	}
	var out []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		// Only the line ending is removed: a repository path may begin or
		// end with a space, and must still match the path it was told for.
		if l := strings.TrimSuffix(sc.Text(), "\r"); l != "" {
			out = append(out, l)
		}
	}
	return out, sc.Err()
}

// appendTold records repo in the state file at path. The file is opened
// without following a link and must be a file cg reads on the open file
// (openStateAppend, badgeIsFile) with no other hard link (hasOtherLinks), as
// a lock file must; any other entry is refused with an error
// and nothing is written, so the gate doesn't deny a call it can't record.
func appendTold(path, repo string) error {
	f, err := openStateAppend(path)
	if err != nil {
		if isNotFileOpenErr(err) {
			return notBadgeFile(path)
		}
		return err
	}
	fi, err := f.Stat()
	if err == nil {
		var ok bool
		if ok, err = badgeIsFile(f, fi); err == nil && (!ok || hasOtherLinks(f, fi)) {
			err = notBadgeFile(path)
		}
	}
	if err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.WriteString(filepath.ToSlash(repo) + "\n"); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// containsTold reports whether list records repo, compared as sameRecord
// compares worktree records: after ToSlash, and case-insensitively where the
// file system usually is when both spellings name the same directory.
func containsTold(list []string, repo string) bool {
	for _, l := range list {
		a, b := filepath.ToSlash(l), filepath.ToSlash(repo)
		if a == b || (isWindows || runtime.GOOS == "darwin") && strings.EqualFold(a, b) && sameEntry(filepath.FromSlash(l), repo) {
			return true
		}
	}
	return false
}

// externalPrimaryClone returns the main worktree root of the repository
// containing dir when dir's working tree is that main worktree and the
// repository is not the workspace repo (main worktree root badgeRoot); else
// "": a linked worktree, the workspace repo, no repository, a bare one, or a
// git error (G3, G7). A workspace other than the session's counts as external
// (G8). Paths are compared after EvalSymlinks.
func externalPrimaryClone(ctx context.Context, badgeRoot, dir string) string {
	out, err := gitx.RunCleanRaw(ctx, dir, "rev-parse", "--show-toplevel", "--git-dir", "--git-common-dir")
	if err != nil {
		return ""
	}
	lines := strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n"), "\n")
	if len(lines) != 3 || lines[0] == "" || lines[1] == "" || lines[2] == "" {
		return ""
	}
	abs := func(p string) string {
		p = gitx.OSPath(p)
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, p) // relative to where git ran
		}
		return canonical(p)
	}
	// The main worktree is the one whose git dir is the common dir (a
	// linked one has its own under worktrees/); its top level is the
	// repo's identity, also with a separate git dir (`git init
	// --separate-git-dir`), where the common dir's parent is elsewhere.
	top, common := canonical(gitx.OSPath(lines[0])), abs(lines[2])
	if abs(lines[1]) != common {
		return ""
	}
	// A submodule's git dir is its common dir too, under the superproject's
	// .git/modules: not a primary clone of its own.
	if filepath.Dir(common) != top {
		if sp, err := gitx.RunClean(ctx, dir, "rev-parse", "--show-superproject-working-tree"); err != nil || sp != "" {
			return ""
		}
	}
	// The workspace repo: its top level, or its common dir (badgeRoot is
	// that dir's parent). Where badgeRoot holds a .git of its own, only that
	// one is the workspace's: another repo's git dir planted beside it
	// (`<ws>/x.git`) is not.
	b := canonical(badgeRoot)
	if top == b || common == canonical(filepath.Join(badgeRoot, ".git")) {
		return ""
	}
	if _, err := os.Lstat(filepath.Join(badgeRoot, ".git")); err != nil && filepath.Dir(common) == b {
		return "" // a workspace with a separate git dir
	}
	return top
}

// repoGateTargets returns the directories the call writes in (G4): for Write,
// Edit and NotebookEdit the nearest existing directory of the file; for Bash
// the directory of each watched git invocation.
func repoGateTargets(in *RepoGateInput) []string {
	switch in.ToolName {
	case "Write", "Edit", "NotebookEdit":
		p := in.FilePath
		if p == "" {
			p = in.NotebookPath
		}
		if p == "" {
			return nil
		}
		if !isAbsPath(p) {
			if in.CWD == "" {
				return nil
			}
			p = filepath.Join(in.CWD, p)
		}
		// A file that is a symlink is checked both where it is (a tool may
		// replace the link) and where it points, also when the target
		// doesn't exist yet (the write creates it).
		dirs := []string{existingDir(filepath.Dir(p))}
		if fi, lerr := os.Lstat(p); lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
			if t, ok := linkTarget(p); ok {
				dirs = append(dirs, existingDir(filepath.Dir(t)))
			}
		}
		return dirs
	case "Bash":
		if in.CWD == "" {
			return nil
		}
		return GitWriteDirs(in.Command, in.CWD)
	}
	return nil
}

// linkTarget returns where the symlink p leads: EvalSymlinks when the chain
// ends at an existing file, else the last link of a dangling chain read hop
// by hop (at most 40, as the kernel's limit), which the write would create.
func linkTarget(p string) (string, bool) {
	if t, err := filepath.EvalSymlinks(p); err == nil {
		return t, true
	}
	for range 40 {
		t, err := os.Readlink(p)
		if err != nil {
			return "", false
		}
		if !filepath.IsAbs(t) {
			t = filepath.Join(filepath.Dir(p), t)
		}
		fi, err := os.Lstat(t)
		if err != nil {
			return t, true // missing: the write creates it
		}
		if fi.Mode()&os.ModeSymlink == 0 {
			return t, true
		}
		p = t
	}
	return "", false
}

// existingDir returns dir, or its nearest existing ancestor.
func existingDir(dir string) string {
	for {
		if fi, err := os.Stat(dir); err == nil && fi.IsDir() {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return dir
		}
		dir = parent
	}
}

// watchedGit are the git subcommands that change the index, the branch or the
// working tree (Q6). push is the push gate's; branch changes no checkout.
var watchedGit = map[string]bool{
	"add": true, "rm": true, "mv": true, "restore": true, "reset": true, "commit": true,
	"switch": true, "checkout": true, "stash": true, "rebase": true, "merge": true,
	"cherry-pick": true, "revert": true, "pull": true, "am": true, "apply": true, "clean": true,
}

// gitValueOpts are git's global options that take the next argument as their
// value. -C is handled on its own.
var gitValueOpts = map[string]bool{"-c": true, "--namespace": true, "--super-prefix": true, "--config-env": true}

// cmdSplit splits a shell command into simple commands.
var cmdSplit = regexp.MustCompile(`\s*(\|\||&&|;|\||&|\n)\s*`)

// GitWriteDirs returns the directory each watched git invocation in command
// runs in (G4): its -C <dir> (each relative one against the one before), else
// the last `cd <dir>` before it, else cwd. A relative cd resolves against the
// directory in effect before it; a bare cd and ~/ go to the home directory;
// Windows drive paths are absolute; a cd inside `( … )` ends with the
// subshell; a backslash-newline continues the line. A command with quotes,
// $(…), backticks, heredocs or comments is read loosely and fails closed
// (gitWriteDirsLoose). Best effort: forms it can't
// parse (quoting it can't follow, --git-dir, --work-tree, variables) are not
// watched.
func GitWriteDirs(command, cwd string) []string {
	command = shellx.JoinContinuations(command)
	if looseShell(command) {
		return gitWriteDirsLoose(command, cwd)
	}
	var out []string
	cur := cwd
	var saved []string // the directory before each open subshell
	for _, seg := range cmdSplit.Split(command, -1) {
		trimmed := strings.TrimSpace(seg)
		for _, c := range trimmed {
			if c == '(' {
				saved = append(saved, cur)
			} else if c != ' ' && c != '\t' && c != '{' {
				break
			}
		}
		toks, masks := shellx.WordsMask(seg)
		for k := range toks {
			// The ) and } a subshell or group leaves (`(cd x && git
			// commit)`), not an escaped one of a name (`cd x\}`).
			toks[k] = shellx.TrimRightUnquoted(toks[k], masks[k], ")}")
		}
		for len(toks) > 0 {
			toks[0] = strings.TrimLeft(toks[0], "({")
			if toks[0] != "" && !isAssignment(toks[0]) {
				break
			}
			toks = toks[1:]
		}
		switch {
		case len(toks) == 0 || cur == "":
		case toks[0] == "cd":
			cur = cdTarget(cur, toks[1:])
		case toks[0] == "git" || toks[0] == "git.exe":
			if d, ok := gitWriteDir(toks[1:], cur); ok {
				out = append(out, d)
			}
		}
		// Without quotes or $(…), every ) after the leading ( closes a
		// subshell.
		pops := strings.Count(trimmed, ")") - strings.Count(strings.TrimLeft(trimmed, "( \t{"), "(")
		for ; pops > 0 && len(saved) > 0; pops-- {
			cur, saved = saved[len(saved)-1], saved[:len(saved)-1]
		}
		if cur == "" && len(saved) == 0 {
			return out // a directory it can't follow: stop watching later segments
		}
	}
	return out
}

// looseShell reports whether command has quoting, substitutions, heredocs or
// comments, whose effect on separators, cd and parentheses the parser can't
// follow.
func looseShell(command string) bool {
	return strings.ContainsAny(command, "'\"`#") || strings.Contains(command, "$(") || strings.Contains(command, "<<")
}

// maxLooseDirs caps the directories gitWriteDirsLoose tries.
const maxLooseDirs = 32

// gitWriteDirsLoose reads a command looseShell flags, failing closed: every
// watched git write anywhere in it (inside quotes too: `bash -c '…'`) is
// reported in every directory a cd anywhere in it could reach, and in cwd,
// whatever their order. It may prompt for a repo the command doesn't write
// to; it never hides one it does.
func gitWriteDirsLoose(command, cwd string) []string {
	unquote := func(r rune) rune {
		if strings.ContainsRune("'\"`(){}", r) {
			return ' '
		}
		return r
	}
	// Each segment is read twice: as dequoted words (`-C "my repo"`), and
	// as every word inside it, quotes, $(…) and brackets broken up
	// (`bash -c 'cd x && git commit'`, `$(git -C x commit)`).
	split := cmdSplit.Split(command, -1)
	words := make([][]string, 0, len(split))
	soup := make([][]string, 0, len(split))
	for _, seg := range split {
		ws := shellx.Words(seg)
		f := make([]string, 0, len(ws))
		mixed := strings.Fields(strings.Map(unquote, seg))
		for _, w := range ws {
			f = append(f, strings.Trim(strings.TrimPrefix(w, "$("), "(){}`"))
			if strings.ContainsAny(w, " \t") { // `bash -c "cd 'my repo' && …"`
				for _, iw := range shellx.Words(w) {
					mixed = append(mixed, strings.Trim(strings.TrimPrefix(iw, "$("), "(){}`"))
				}
			}
		}
		words = append(words, f)
		soup = append(soup, mixed)
	}
	// The directory the cds lead to in order always counts, and so does an
	// absolute cd target, past the cap; every other directory a cd could
	// reach from one already seen fills it.
	dirs := []string{cwd}
	add := func(d string, force bool) {
		if d != "" && !slices.Contains(dirs, d) && (force || len(dirs) < maxLooseDirs) {
			dirs = append(dirs, d)
		}
	}
	seq := cwd
	for n := range words {
		// Each distinct cd of the segment once; the dequoted words' cds
		// also move the in-order directory.
		seen := map[string]bool{}
		for pass, f := range [][]string{words[n], soup[n]} {
			for _, args := range cdArgs(f) {
				key := "" // the cd's own target: its first argument that is no flag
				for _, a := range args {
					if !strings.HasPrefix(a, "-") || a == "-" {
						key = a
						break
					}
				}
				if seen[key] {
					continue
				}
				seen[key] = true
				bases := append([]string(nil), dirs...)
				if pass == 0 && seq != "" {
					seq = cdTarget(seq, args)
					add(seq, true)
				}
				for _, b := range bases {
					d := cdTarget(b, args)
					add(d, d != "" && d == cdTarget("", args))
				}
			}
		}
	}
	var out []string
	for _, f := range append(words, soup...) {
		for k, w := range f {
			if w != "git" && w != "git.exe" {
				continue
			}
			args := append([]string(nil), f[k+1:]...)
			trimParens(args)
			for _, b := range dirs {
				if d, ok := gitWriteDir(args, b); ok && !slices.Contains(out, d) {
					out = append(out, d)
				}
			}
		}
	}
	return out
}

// cdArgs returns the arguments of each cd in f, up to a separator word.
func cdArgs(f []string) [][]string {
	var out [][]string
	for k, w := range f {
		if w != "cd" {
			continue
		}
		args := f[k+1:]
		for i, a := range args {
			if a == "&&" || a == "||" || a == "|" || a == "&" || strings.ContainsRune(a, ';') || strings.HasPrefix(a, "#") {
				args = args[:i]
				break
			}
		}
		out = append(out, args)
	}
	return out
}

// trimParens strips the ) and } a subshell or group leaves on its last words
// (`(cd x && git commit)`).
func trimParens(toks []string) {
	for i := range toks {
		toks[i] = strings.TrimRight(toks[i], ")}")
	}
}

// cdTarget is the directory `cd args…` run in cur moves to, or "" when the
// parser can't follow it.
func cdTarget(cur string, args []string) string {
	for _, a := range args {
		if a == "-" {
			return "" // the previous directory: not followed
		}
		if strings.HasPrefix(a, "-") {
			continue
		}
		if d, ok := resolveDir(cur, a); ok {
			return d
		}
		return ""
	}
	if d, ok := resolveDir(cur, "~"); ok { // a bare cd goes home
		return d
	}
	return ""
}

// gitWriteDir parses git's global options and the subcommand in args, and
// returns the directory the invocation runs in when the subcommand is
// watched.
func gitWriteDir(args []string, dir string) (string, bool) {
	i := 0
	for i < len(args) {
		a := args[i]
		switch {
		case a == "-C":
			if i+1 >= len(args) {
				return "", false
			}
			if args[i+1] == "" { // `git -C ""` runs where it is
				i += 2
				continue
			}
			d, ok := resolveDir(dir, args[i+1])
			if !ok {
				return "", false
			}
			dir = d
			i += 2
			continue
		case a == "--git-dir" || a == "--work-tree" || strings.HasPrefix(a, "--git-dir=") || strings.HasPrefix(a, "--work-tree="):
			return "", false // another repository than the directory's: not followed
		case gitValueOpts[a]:
			i += 2
			continue
		case strings.HasPrefix(a, "-"):
			i++
			continue
		}
		break
	}
	if i >= len(args) || !watchedGit[args[i]] || readOnlyForm(args[i], args[i+1:]) {
		return "", false
	}
	return dir, true
}

// applyReadOnlyOpts are `git apply` options that write nothing of their own
// (with applying turned off, as readOnlyForm requires).
var applyReadOnlyOpts = map[string]bool{
	"--index": true, "--cached": true, "-z": true, "-v": true, "--verbose": true,
	"-q": true, "--quiet": true, "-R": true, "--reverse": true, "--recount": true,
	"--unidiff-zero": true, "--allow-empty": true, "--inaccurate-eof": true,
	"--ignore-space-change": true, "--ignore-whitespace": true, "--no-add": true,
}

// readOnlyForm reports the read-only forms of watched subcommands (Q6).
func readOnlyForm(sub string, rest []string) bool {
	switch sub {
	case "stash":
		return len(rest) > 0 && (rest[0] == "list" || rest[0] == "show")
	case "apply":
		// Read-only only when --check, --stat, --numstat or --summary turns
		// applying off and every option before `--` is one known not to
		// write (fail closed: an abbreviation, a `--no-` form, or
		// --build-fake-ancestor counts as a write).
		off := false
		for _, a := range rest {
			if a == "--" {
				break
			}
			if !strings.HasPrefix(a, "-") || a == "-" {
				continue // a patch file, or stdin
			}
			switch {
			case a == "--check" || a == "--stat" || a == "--numstat" || a == "--summary":
				off = true
			case applyReadOnlyOpts[a], strings.HasPrefix(a, "-p"), strings.HasPrefix(a, "-C"),
				strings.HasPrefix(a, "--exclude="), strings.HasPrefix(a, "--include="),
				strings.HasPrefix(a, "--directory="), strings.HasPrefix(a, "--whitespace="):
			default:
				return false
			}
		}
		return off
	}
	return false
}

// resolveDir resolves p against base: ~ and ~/ expand to the home directory,
// absolute paths (Windows drive paths included) stand alone. A path with
// shell syntax cg doesn't expand ($, `, *) is not followed.
func resolveDir(base, p string) (string, bool) {
	if p == "" || strings.ContainsAny(p, "$`*?") {
		return "", false
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", false
		}
		return filepath.Join(home, p[1:]), true
	}
	if strings.HasPrefix(p, "~") {
		return "", false // ~user
	}
	if isAbsPath(p) {
		return filepath.Clean(filepath.FromSlash(p)), true
	}
	if base == "" {
		return "", false
	}
	return filepath.Join(base, filepath.FromSlash(p)), true
}

// driveRe matches a Windows drive path (C:\…, C:/…).
var driveRe = regexp.MustCompile(`^[A-Za-z]:[\\/]`)

// isAbsPath reports whether p is absolute on this OS or a Windows drive path.
func isAbsPath(p string) bool { return filepath.IsAbs(p) || driveRe.MatchString(p) }

// assignRe matches a leading environment assignment (NAME=value).
var assignRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

func isAssignment(tok string) bool { return assignRe.MatchString(tok) }

// safeWord matches a word the shell reads as it is.
var safeWord = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// ShellWord quotes p for a POSIX shell when it holds anything but plain path
// characters, so a command shown to the agent can be run as printed.
func ShellWord(p string) string {
	if safeWord.MatchString(p) && p[0] != '=' { // zsh reads =name as a program's path
		return p
	}
	return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
}

// Package githooks installs the git hooks that extensions contribute.
//
// Contributed scripts live in the workspace, versioned, under
// .cg/git-hooks/<hook>.d/. What runs them is a small dispatcher at
// .git/hooks/<hook>, which git does not version — so a fresh clone has the
// scripts but no dispatcher. Ensure reconciles the two: it installs a
// dispatcher for every hook that has an approved script and removes it from
// every hook that has none. It is idempotent and cheap when there is nothing to
// do, so callers run it whenever the workspace may have changed (extension
// install, update and remove, cg init, cg sync, session start).
//
// Trust: git never versions hooks, so that a pull or checkout cannot make code
// run. Versioned scripts would undo that, so a script runs only when approved:
// its content must match the same script in the machine-local clone of an
// extension installed in this workspace — code the user chose to install on
// this machine. Ensure writes the approved scripts (path and blob id) to
// cg-hooks.allow in the git dir, which is not versioned; the dispatcher runs
// only scripts listed there with matching content and warns about any other.
//
// A hook file that was there before cg is kept as <hook>.pre-cg; the
// dispatcher runs it first, and Ensure puts it back when the dispatcher goes. A
// kept link that only leads back to the hook is deleted instead.
package githooks

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/manifest"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/worktree"
)

// DirRel is the workspace-relative directory holding contributed scripts, one
// subdirectory per hook: .cg/git-hooks/<hook>.d/.
const DirRel = ".cg/git-hooks"

// AllowFile is the name of the approved-scripts list in the git common dir.
const AllowFile = "cg-hooks.allow"

// marker identifies a dispatcher cg installed.
const marker = "# cg-git-hook-dispatcher"

// header is how every dispatcher starts, in each version of cg. A hook of the
// user's may mention the marker anywhere else.
const header = "#!/bin/sh\n" + marker + "\n"

// preSuffix names a pre-existing hook moved aside by Ensure.
const preSuffix = ".pre-cg"

// Hooks are the client-side git hooks an extension may contribute to.
var Hooks = []string{
	"pre-commit", "prepare-commit-msg", "commit-msg", "post-commit",
	"post-checkout", "post-merge", "post-rewrite", "pre-push", "pre-rebase",
}

// Valid reports whether hook is one of Hooks.
func Valid(hook string) bool {
	for _, h := range Hooks {
		if h == hook {
			return true
		}
	}
	return false
}

// ErrHooksPath reports that core.hooksPath is set. cg then installs nothing,
// rather than write into a directory that may be versioned or shared.
var ErrHooksPath = errors.New("core.hooksPath is set")

// dispatcher runs the user's own hook (<hook>.pre-cg, also when links to other
// hooks lead to it, #511), then every approved script in the workspace's
// .cg/git-hooks/<hook>.d/, each with the hook's arguments and its stdin (read once, since several scripts need it, and piped to each). It writes
// no file and uses no here-document, for which some shells write one, so it needs
// no writable folder (#500). The workspace root and
// the approved scripts come from cg-hooks.allow. A script that is not listed,
// or whose content changed, is skipped with a warning, and so is one with a
// control character in its name: a line break in it would match the list's line
// of another script. A script without the
// execute bit (committed from Windows, or with core.fileMode=false) runs
// through sh. The dispatcher exits non-zero if any script failed, which only
// matters for pre-* hooks.
const dispatcher = header + `# Installed by cg: runs the approved scripts extensions contribute in
# .cg/git-hooks/<hook>.d/. cg rewrites or removes this file; a hook that was
# here before cg is kept as <hook>.pre-cg and runs first.
hook=$(basename "$0")
# The hook's input, kept in memory: a temporary folder may not be writable. The
# x keeps the line ends at its end, which $(...) would drop.
# Bash takes options such as allexport and pipefail from an exported SHELLOPTS.
set +a
unset input
input=$(cat; echo x)
input=${input%x}
# feed runs a command with that input. A command that doesn't read it is fine, so
# a closed pipe neither shows a message nor counts as a failure.
feed() {
	if [ -n "$input" ]; then
		{ trap '' PIPE; printf '%s' "$input" 2>/dev/null || :; } | "$@"
	else
		"$@" </dev/null
	fi
}
# kept prints where the user's own hook is: <hook>.pre-cg, or when there is none and
# this hook is a link to one that cg took over, that one's .pre-cg. The kept hook
# may be such a link too. Nothing is printed when the links only lead back here.
kept() (
	own=$0
	dispatchers=0
	if [ -e "$0.pre-cg" ] || [ -L "$0.pre-cg" ]; then
		own=$0.pre-cg
		dispatchers=1
	fi
	n=0
	while [ "$n" -lt 40 ]; do
		n=$((n + 1))
		file=$own
		while [ -L "$file" ] && [ "$n" -lt 40 ]; do
			n=$((n + 1))
			to=$(readlink "$file") || break
			case "$to" in
			/*) file=$to ;;
			*) file=$(dirname "$file")/$to ;;
			esac
		done
		if [ "$dispatchers" -gt 0 ]; then
			first=''
			second=''
			if [ -f "$file" ] && [ -r "$file" ]; then
				{ IFS= read -r first && IFS= read -r second; } <"$file" || :
			fi
			if [ "$first" != "#!/bin/sh" ] || [ "$second" != "` + marker + `" ]; then
				printf '%s\n' "$own"
				return
			fi
		fi
		dispatchers=$((dispatchers + 1))
		own=$file.pre-cg
	done
)
status=0
cg_own=$(kept)
if [ -x "$cg_own" ] && [ "$cg_own" = "$0.pre-cg" ]; then
	feed "$cg_own" "$@" || status=$?
elif [ -x "$cg_own" ]; then
	# Reached through a link, the user's hook sees the name of another hook. If it
	# goes by its name to start this one, it would do so without end. Only what it
	# starts gets the count, not the scripts below.
	case "${CG_LINKED_HOOKS-}" in
	[1-9]) cg_runs=$CG_LINKED_HOOKS ;;
	10)
		printf '%s\n' "cg: not running your $hook hook: it is a link to another hook and has started itself 10 times; use a copy of the script instead of the link" >&2
		exit 1
		;;
	*) cg_runs=0 ;;
	esac
	(
		CG_LINKED_HOOKS=$((cg_runs + 1))
		export CG_LINKED_HOOKS
		feed "$cg_own" "$@"
	) || status=$?
fi
common=$(git rev-parse --path-format=absolute --git-common-dir) || exit $status
allow="$common/` + AllowFile + `"
[ -f "$allow" ] || exit $status
root=$(sed -n 's/^root //p' "$allow")
if [ ! -d "$root" ]; then
	# The main worktree moved since cg last wrote the allow file.
	root=$(git worktree list --porcelain | sed -n '1s/^worktree //p')
fi
if [ ! -d "$root/.cg/git-hooks/$hook.d" ] && grep -q " .cg/git-hooks/$hook.d/" "$allow"; then
	echo "cg: approved $hook scripts not found under $root; run a cg command there (e.g. cg sync --apply) to refresh" >&2
	case "$hook" in pre-*) exit 1 ;; esac
fi
c1=$(printf '\302[\200-\237]') # U+0080 to U+009F in UTF-8
for script in "$root/.cg/git-hooks/$hook.d"/*; do
	[ -f "$script" ] || continue
	name=${script##*/}
	shown=$(printf '%s' "$name" | LC_ALL=C tr '\001-\037\177' '[?*]' | LC_ALL=C sed "s/$c1/?/g")
	if [ "$shown" != "$name" ]; then
		printf '%s\n' "cg: not running .cg/git-hooks/$hook.d/$shown: a script with a control character in its name is never approved" >&2
		continue
	fi
	rel=".cg/git-hooks/$hook.d/$name"
	oid=$(git hash-object --no-filters -- "$script") || continue
	if ! grep -qxF "$oid $rel" "$allow"; then
		printf '%s\n' "cg: not running $rel: it is not an approved extension script (cg extension install or update approves it)" >&2
		continue
	fi
	if [ -x "$script" ]; then
		feed "$script" "$@" || status=$?
	else
		feed sh "$script" "$@" || status=$?
	fi
done
exit $status
`

// Result reports what Ensure found.
type Result struct {
	// Unapproved lists the workspace-relative scripts that will not run because
	// they do not match an installed extension's clone.
	Unapproved []string
	// BadNames lists the scripts that will not run because their name has a
	// control character. The approved-scripts list has one script per line, so
	// cg never writes such a name to it.
	BadNames []string
	// Skipped says which hooks were left as they are because a file couldn't be
	// read.
	Skipped []error
	// Unprotected is why no lock could be taken, when Ensure changed something
	// without one.
	Unprotected error
	// Root is the main worktree, empty outside a git repository.
	Root string
}

// BlobID returns git's object id for the content of file, as the dispatcher
// computes it (git hash-object --no-filters), using the object format of the
// repository at dir.
func BlobID(ctx context.Context, dir, file string) (string, error) {
	return gitx.Run(ctx, dir, "hash-object", "--no-filters", "--", file)
}

// ErrNoRepository reports that git finds no repository at a folder.
var ErrNoRepository = errors.New("not a git repository")

var errRootName = errors.New("the path of the main worktree has a control character, so no git-hook script is approved and no hook is installed")

// ErrBusy reports that another process works on the git hooks.
var ErrBusy = errors.New("another cg command is working on the git hooks, so they were left as they are; the next session start checks them again")

// MainWorktree returns the main worktree of the repository containing dir —
// the first entry git lists, or for a separate git dir (git init
// --separate-git-dir), where git lists the git dir itself, dir's own toplevel.
// It fails with ErrNoRepository when git lists none, or when dir is in a bare
// repository's own folder or a git dir, which have no work tree. A relative GIT_DIR
// isn't supported: later calls run in the main worktree, where it leads nowhere.
func MainWorktree(ctx context.Context, dir string) (string, error) {
	trees, err := gitx.WorktreeList(ctx, dir)
	if err != nil {
		return "", fmt.Errorf("%w: %w", ErrNoRepository, err)
	}
	if len(trees) == 0 || trees[0].Path == "" {
		return "", fmt.Errorf("%w: git worktree list returned no main worktree", ErrNoRepository)
	}
	// With a separate git dir, git lists the git dir itself as the main
	// worktree; the real one is then only known from inside it.
	common, err := commonDir(ctx, dir)
	if err != nil {
		return "", err
	}
	main := trees[0].Path
	// Git before 2.36 lists the path by line, and one with line breaks can even
	// look like whole entries. So it is made the way git makes it for its list.
	if trees[0].Misread || session.HasControl(common) {
		main = common
		if filepath.Base(common) == ".git" {
			main = filepath.Dir(common)
		}
	}
	if filepath.Clean(common) == filepath.Clean(main) {
		top, err := revParsePath(ctx, dir, "--show-toplevel")
		if err != nil {
			// Because there is no work tree, or because git failed?
			if inside, ierr := gitx.Run(ctx, dir, "rev-parse", "--is-inside-work-tree"); ierr == nil && inside == "false" {
				return "", fmt.Errorf("%w with a work tree: %s", ErrNoRepository, dir)
			}
			return "", err
		}
		return gitx.OSPath(top), nil
	}
	return main, nil
}

func commonDir(ctx context.Context, dir string) (string, error) {
	return revParsePath(ctx, dir, "--path-format=absolute", "--git-common-dir")
}

// revParsePath asks git for a path. Only git's line ending is removed: a folder's
// name can end in a space.
func revParsePath(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := gitx.RunRaw(ctx, dir, append([]string{"rev-parse"}, args...)...)
	return strings.TrimSuffix(string(out), "\n"), err
}

// hooksPathSet reports whether core.hooksPath is set for the repository at root.
// Only git's exit code 1 says that it isn't.
func hooksPathSet(ctx context.Context, root string) (bool, error) {
	_, err := gitx.Run(ctx, root, "config", "--get", "core.hooksPath")
	var no *exec.ExitError
	if ctx.Err() == nil && errors.As(err, &no) && no.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, err // an empty value is one too
}

// Trust returns what an installed extension contributes to the workspace at root:
// each workspace-relative script path mapped to the blob id of that script in the
// extension's source on this machine. An error says that it couldn't find out.
type Trust func(ctx context.Context, root string) (map[string]string, error)

// Ensure reconciles the dispatchers of the repository containing dir with the
// scripts under its main worktree's .cg/git-hooks. Only scripts whose content
// matches trusted are approved. When core.hooksPath is set it installs and
// approves nothing, and returns ErrHooksPath if there are approved scripts to
// run. It still takes approvals that ended off the list, because core.hooksPath
// may name the hooks folder a dispatcher is in.
//
// It always works on the main worktree, which is where the dispatcher reads
// scripts from: a script added in a session worktree takes effect once landed.
//
// One run at a time does this (#185): Ensure waits for another one until wait has
// passed since the call, then fails with ErrBusy, and calls trusted once it has its turn. Where no lock
// can be taken it goes on without one (Result.Unprotected).
//
// A git command or a read that fails is never taken for an answer: Ensure then
// returns the error and installs and removes no hook. Outside a git repository it
// does nothing.
func Ensure(ctx context.Context, dir string, wait time.Duration, trusted Trust) (Result, error) {
	var res Result
	deadline := time.Now().Add(wait)
	root, err := MainWorktree(ctx, dir)
	if errors.Is(err, ErrNoRepository) {
		return res, nil // nothing to run hooks for
	}
	if err != nil {
		return res, err
	}
	res.Root = root
	common, err := commonDir(ctx, root)
	if err != nil {
		return res, err
	}
	release, lockErr := worktree.AcquireHooksLock(ctx, common, time.Until(deadline))
	switch {
	case lockErr == nil:
		defer release()
	case ctx.Err() != nil:
		return res, ctx.Err()
	case errors.Is(lockErr, worktree.ErrBusy):
		return res, ErrBusy
	}
	changed, err := res.reconcile(ctx, common, trusted, lockErr == nil)
	if changed {
		res.Unprotected = lockErr
	}
	return res, err
}

// reconcile is Ensure for the workspace at r.Root once it has its turn. locked says
// whether other runs are kept out.
func (r *Result) reconcile(ctx context.Context, common string, trusted Trust, locked bool) (changed bool, err error) {
	var approved map[string]string
	var wanted map[string]bool
	odd := session.HasControl(r.Root) // the approved-scripts list has one entry per line
	if odd {
		defer func() { err = errors.Join(errRootName, err) }()
	} else {
		ids, err := trusted(ctx, r.Root)
		if err != nil {
			return false, err
		}
		if approved, wanted, err = r.approve(ids); err != nil {
			return false, err
		}
	}
	// Approvals that ended go first, so that no failure below keeps one.
	allow := filepath.Join(common, AllowFile)
	if changed, err = pruneAllow(allow, approved); err != nil {
		return changed, err
	}
	set, err := hooksPathSet(ctx, r.Root)
	if err != nil {
		return changed, err
	}
	if set {
		if len(wanted) > 0 {
			return changed, ErrHooksPath
		}
		return changed, nil
	}
	hooksDir, err := gitx.Run(ctx, r.Root, "rev-parse", "--path-format=absolute", "--git-path", "hooks")
	if err != nil {
		return changed, err
	}
	if !odd {
		did, err := writeAllow(allow, r.Root, approved)
		changed = changed || did
		if err != nil {
			return changed, err
		}
	}
	for _, h := range Hooks {
		path := filepath.Join(hooksDir, h)
		step, doing := uninstall, "removing"
		if wanted[h] {
			step, doing = install, "installing"
		}
		did, err := step(path, locked)
		changed = changed || did
		var unread *unreadableError
		if errors.As(err, &unread) {
			r.Skipped = append(r.Skipped, fmt.Errorf("%s hook: %w", h, err))
			continue
		}
		if err != nil {
			return changed, fmt.Errorf("%s %s hook: %w", doing, h, err)
		}
	}
	return changed, nil
}

// approve returns the scripts in the workspace whose content is the one ids has
// for them, and the hooks they are for. It records the others in r.
func (r *Result) approve(ids map[string]string) (approved map[string]string, wanted map[string]bool, err error) {
	approved, wanted = map[string]string{}, map[string]bool{}
	for _, h := range Hooks {
		rels, err := scripts(r.Root, h)
		if err != nil {
			return nil, nil, err
		}
		for _, rel := range rels {
			if session.HasControl(rel) {
				r.BadNames = append(r.BadNames, rel)
				continue
			}
			same := false
			if ids[rel] != "" {
				same, err = gitx.HasContent(filepath.Join(r.Root, filepath.FromSlash(rel)), ids[rel])
				if errors.Is(err, fs.ErrNotExist) {
					continue // gone since scripts listed it
				}
				if err != nil {
					return nil, nil, err
				}
			}
			if same {
				approved[rel] = ids[rel]
				wanted[h] = true
			} else {
				r.Unapproved = append(r.Unapproved, rel)
			}
		}
	}
	return approved, wanted, nil
}

// scripts returns the workspace-relative paths of the regular files in
// root/.cg/git-hooks/<hook>.d/.
func scripts(root, hook string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(DirRel), hook+".d"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rels []string
	for _, e := range entries {
		if e.Type().IsRegular() {
			rels = append(rels, DirRel+"/"+hook+".d/"+e.Name())
		}
	}
	return rels, nil
}

// writeAllow writes the approved-scripts list: the workspace root, then one
// "<blob id> <path>" line per approved script. A list that already has that
// content is left alone, since Ensure runs at every session start.
func writeAllow(path, root string, approved map[string]string) (changed bool, err error) {
	lines := make([]string, 0, 1+len(approved))
	lines = append(lines, "root "+root)
	for rel, oid := range approved {
		lines = append(lines, oid+" "+rel)
	}
	sort.Strings(lines[1:])
	data := []byte(strings.Join(lines, "\n") + "\n")
	if cur, err := os.ReadFile(path); err == nil && bytes.Equal(cur, data) { //nolint:gosec // path is in the repository's git dir
		return false, nil
	}
	err = writeAtomic(path, data, 0o644)
	return err == nil, err
}

// pruneAllow takes the scripts that approved doesn't hold, with the same
// content, off the approved-scripts list at path. It adds none, and makes no
// list where there is none.
func pruneAllow(path string, approved map[string]string) (changed bool, err error) {
	cur, err := os.ReadFile(path) //nolint:gosec // path is in the repository's git dir
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	var kept []string
	for i, line := range strings.Split(strings.TrimSuffix(string(cur), "\n"), "\n") {
		oid, rel, _ := strings.Cut(line, " ")
		if (i == 0 && oid == "root") || (oid != "" && approved[rel] == oid) {
			kept = append(kept, line)
		}
	}
	data := []byte(strings.Join(kept, "\n") + "\n")
	if bytes.Equal(cur, data) {
		return false, nil
	}
	err = writeAtomic(path, data, 0o644)
	return err == nil, err
}

// renameFile and removeFile are the steps that move a hook; tests let one fail.
var (
	renameFile = os.Rename
	removeFile = os.Remove
)

// writeAtomic writes data to path through a uniquely named temp file in the
// same directory, so readers never see a partial file and concurrent runs do
// not write into each other's temp file.
func writeAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := stage(path, data, mode)
	if err != nil {
		return err
	}
	if err := renameFile(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// stage writes data to a temp file beside path, ready to be renamed to it.
func stage(path string, data []byte, mode os.FileMode) (tmp string, err error) {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".cg-tmp-*")
	if err != nil {
		return "", err
	}
	tmp = f.Name()
	_, werr := f.Write(data)
	if err = errors.Join(werr, f.Close()); err == nil {
		err = os.Chmod(tmp, mode)
	}
	if err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return tmp, nil
}

// hookKind is what is at the path of a hook.
type hookKind int

const (
	noHook hookKind = iota
	ownHook
	foreignHook // any other, and every symbolic link: cg makes none
)

// unreadableError reports a hook that is there and can't be read.
type unreadableError struct{ err error }

func (e *unreadableError) Error() string { return "left as it is: " + e.err.Error() }
func (e *unreadableError) Unwrap() error { return e.err }

// readHook returns what is at path, with its content. An error is an
// unreadableError.
func readHook(path string) (kind hookKind, content string, err error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return noHook, "", nil
	}
	if err != nil {
		return noHook, "", &unreadableError{err}
	}
	link := info.Mode()&fs.ModeSymlink != 0
	if link {
		info, err = os.Stat(path)
		if errors.Is(err, fs.ErrNotExist) {
			return foreignHook, "", nil
		}
		if err != nil {
			return noHook, "", &unreadableError{err}
		}
	}
	if !info.Mode().IsRegular() { // reading a FIFO would wait
		return noHook, "", &unreadableError{fmt.Errorf("%s is not a regular file", path)}
	}
	b, err := os.ReadFile(path) //nolint:gosec // path is under the repository's hooks dir
	if err != nil {
		return noHook, "", &unreadableError{err}
	}
	// An editor on Windows may have added a byte order mark and its line ends.
	plain := manifest.LF(strings.TrimPrefix(string(b), "\ufeff"))
	if !link && strings.HasPrefix(plain, header) {
		return ownHook, string(b), nil
	}
	return foreignHook, string(b), nil
}

// present reports whether there is something at path, without following a symlink:
// a dangling symlink hook still counts as a hook to keep. An error says that it
// couldn't find out.
func present(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func isSymlink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&fs.ModeSymlink != 0
}

// leadsTo reports whether the symbolic link at link leads to path, directly or
// through other links. What is at path can be a link itself, or nothing. The system
// looks each step up, so linked folders count as they do for git; letter case does
// only when there is something at path.
func leadsTo(link, path string) bool {
	end, endErr := os.Lstat(path)
	if endErr != nil && !errors.Is(endErr, fs.ErrNotExist) {
		return false
	}
	for i := 0; i < 40; i++ { // links can go round in a circle
		to, err := os.Readlink(link)
		if err != nil || to == "" {
			return false
		}
		if !filepath.IsAbs(to) && !os.IsPathSeparator(to[0]) {
			// Not filepath.Join: it drops "x/..", also when x is a link.
			dir, _ := filepath.Split(link)
			to = dir + to
		}
		link = to
		if endErr != nil {
			if samePlace(link, path) {
				return true
			}
		} else if at, err := os.Lstat(link); err == nil && os.SameFile(at, end) {
			return true
		}
	}
	return false
}

// samePlace reports whether a and b are the same name in the same folder. Nothing
// has to be there.
func samePlace(a, b string) bool {
	aDir, aName := filepath.Split(a)
	bDir, bName := filepath.Split(b)
	if aName != bName {
		return false
	}
	x, xErr := os.Stat(aDir + ".")
	y, yErr := os.Stat(bDir + ".")
	return xErr == nil && yErr == nil && os.SameFile(x, y)
}

// cutOff reports whether a and b are one regular file under two names, and neither
// a symbolic link: a move of the user's hook that didn't finish. Without the lock,
// it can be one that another run is in the middle of.
func cutOff(a, b string) bool {
	x, err := os.Lstat(a)
	if err != nil || !x.Mode().IsRegular() {
		return false
	}
	y, err := os.Lstat(b)
	return err == nil && y.Mode().IsRegular() && os.SameFile(x, y)
}

// makeReplaceable lets a rename replace the regular file at path, if there is one:
// on Windows it can't while the file is read-only.
func makeReplaceable(path string) error {
	if runtime.GOOS != "windows" {
		return nil
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	return os.Chmod(path, 0o755) //nolint:gosec // hooks must be executable
}

// install writes the dispatcher at path, moving a foreign hook aside first.
// The move of a regular file never overwrites: os.Link fails when <hook>.pre-cg
// exists. The dispatcher then replaces the hook in one step, so there is always one
// to run. Each step looks the paths up again, so only the lock keeps the user's
// hook safe from another run in between.
func install(path string, locked bool) (changed bool, err error) {
	kind, content, err := readHook(path)
	if err != nil {
		return false, err
	}
	if kind == ownHook && content == dispatcher {
		return false, os.Chmod(path, 0o755) //nolint:gosec // hooks must be executable
	}
	pre := path + preSuffix
	if _, _, err := readHook(pre); err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	// Written before the user's hook moves, so that a full disk stops cg here.
	tmp, err := stage(path, []byte(dispatcher), 0o755)
	if err != nil {
		return false, err
	}
	defer func() { _ = os.Remove(tmp) }() // gone already when all went well
	renamed := false
	if kind == foreignHook && (!locked || !cutOff(path, pre)) {
		both := fmt.Errorf("both %s and %s exist; move one of them away", session.Neutralise(path), session.Neutralise(pre))
		if isSymlink(path) {
			// A hard link to a symlink is not portable; rename, refusing
			// to overwrite.
			// Looked up again: another program may have put a file there.
			there, lerr := present(pre)
			if lerr != nil {
				return false, lerr
			}
			if there {
				return false, both
			}
			err = renameFile(path, pre)
			renamed = err == nil
		} else if err = os.Link(path, pre); err != nil {
			if there, _ := present(pre); there {
				return false, both
			}
		}
		if err != nil {
			return false, err
		}
		changed = true
	}
	if err = makeReplaceable(path); err == nil {
		err = renameFile(tmp, path)
	}
	if err == nil {
		return true, nil
	}
	if renamed { // there is no hook at path: put the user's back
		if there, lerr := present(path); lerr == nil && !there {
			if back := renameFile(pre, path); back != nil {
				return true, errors.Join(err, back)
			}
			return false, err
		}
	}
	return changed, err
}

// uninstall removes a dispatcher at path and restores a hook moved aside, in one
// step where there is one. A hook cg did not write is left alone.
func uninstall(path string, locked bool) (changed bool, err error) {
	pre := path + preSuffix
	// Looked up before path: when another run without the lock puts the user's hook
	// back in between, that isn't taken for a dispatcher with nothing to restore.
	kept, lookup := present(pre)
	kind, _, err := readHook(path)
	if lookup == nil && !kept {
		if err != nil || kind != ownHook {
			return false, nil
		}
		if kept, lookup = present(pre); lookup == nil && !kept {
			err = removeFile(path)
			return err == nil, err
		}
		if lookup == nil {
			return false, nil // moved aside just now
		}
	}
	if lookup != nil {
		if err != nil || kind == foreignHook {
			return false, nil // left alone whatever is at pre
		}
		return false, &unreadableError{lookup}
	}
	if err != nil {
		return false, err
	}
	was, _, err := readHook(pre)
	if err != nil {
		return false, err
	}
	if was == noHook {
		return false, nil // another run without the lock did it
	}
	switch kind {
	case foreignHook:
		if !locked || !cutOff(path, pre) {
			return false, nil
		}
		err = removeFile(pre)
		return err == nil, err
	case ownHook:
		// No hook of the user's to restore. Put back, a link that leads here would be
		// one to itself.
		if was == ownHook || leadsTo(pre, path) {
			if err := removeFile(pre); err != nil {
				return false, err
			}
			return true, removeFile(path)
		}
		if err = makeReplaceable(path); err == nil {
			err = renameFile(pre, path)
		}
		return err == nil, err
	case noHook: // below
	}
	if was == ownHook {
		err = removeFile(pre)
		return err == nil, err
	}
	if isSymlink(pre) {
		if leadsTo(pre, path) { // it keeps no hook
			err = removeFile(pre)
			return err == nil, err
		}
		if err := renameFile(pre, path); err != nil {
			return false, err
		}
		// Only now does it show when the link gives path in other letter case.
		if leadsTo(path, path) {
			if err := removeFile(path); err != nil {
				// Back, so that the next run tries again.
				back := renameFile(path, pre)
				return back != nil, errors.Join(err, back)
			}
		}
		return true, nil
	}
	// Link, not rename: never overwrite a hook another run just wrote.
	if err = os.Link(pre, path); err != nil {
		if there, _ := present(path); there {
			return false, nil
		}
		return false, err
	}
	return true, removeFile(pre)
}

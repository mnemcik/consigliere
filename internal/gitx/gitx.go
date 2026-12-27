// Package gitx is a thin, cross-platform wrapper around the git CLI. It runs
// git via exec.CommandContext (so callers control timeouts/cancellation) and
// replaces the shell helpers' reliance on `git -C`, awk/grep parsing, and
// platform-specific tooling. It shells out to the system git binary rather than
// linking a git library — git is already a hard dependency of every cg workflow.
package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/text/unicode/norm"
)

// gitClone is the clone subcommand, which reads git config differently from
// the others (userProtocolConfig).
const gitClone = "clone"

// waitDelay bounds how long a git command's I/O is waited on once git is gone,
// whether its context ended and it was killed or it exited normally: Go starts
// the WaitDelay timer on either. A process git started, such as ssh stuck
// connecting or a hook's backgrounded job, can keep git's stdout and stderr
// open after git itself is gone; without the bound, Wait would wait for it. A
// variable so tests can shorten it.
var waitDelay = 5 * time.Second

// command builds the exec.Cmd for `git <args...>` in dir. exec.CommandContext
// kills git when ctx ends, and WaitDelay stops Wait from blocking on the pipes
// a lingering child of git still holds, after a kill or a normal exit alike;
// run decides what the result means. A clone, fetch, pull or ls-remote gets
// cg's transport allow-list (protocolArgs) here, so no caller has to add it; if
// that can't be worked out, the command fails to start with the reason.
func command(ctx context.Context, dir string, args ...string) *exec.Cmd {
	return newCommand(ctx, dir, nil, readsRemote(args), args)
}

// newCommand is command with the whole environment to run in (nil for the
// process's own), and with the caller saying whether the transport allow-list
// applies.
func newCommand(ctx context.Context, dir string, env []string, limited bool, args []string) *exec.Cmd {
	var limitErr error
	if limited {
		limit, err := protocolArgs(ctx, dir, env, args)
		args, limitErr = append(limit, args...), err
	}
	// #nosec G204 -- "git" is a fixed binary; args originate internally (never
	// from a shell string), and this is the single controlled choke point for
	// every git invocation in cg.
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = env
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.WaitDelay = waitDelay
	if limitErr != nil {
		cmd.Err = limitErr
	}
	return cmd
}

// run runs cmd and waits for it. exec.ErrWaitDelay means git exited 0 and only
// a process it started, such as a hook's backgrounded job, still held its
// stdout or stderr when WaitDelay ran out: git succeeded, and what it wrote
// before exiting has had all of WaitDelay to be read, so that counts as
// success. A git killed because its context ended reports an ExitError; one
// that exited 0 just before a cancellation can still yield ErrWaitDelay, and
// counting that as success is right too, since git did succeed.
func run(cmd *exec.Cmd) error {
	if err := cmd.Run(); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return err
	}
	return nil
}

// Run executes `git <args...>` in dir (or the current directory if dir is "")
// and returns trimmed stdout. On failure the error wraps git's stderr, and a
// failure of a remote command (fetch, pull, push, clone, ls-remote) to reach or
// to authenticate to the remote also wraps ErrRemoteUnreachable or
// ErrRemoteAuth, so callers can test it with errors.Is.
func Run(ctx context.Context, dir string, args ...string) (string, error) {
	return RunEnv(ctx, dir, nil, args...)
}

// RunEnv is Run with extra environment variables (KEY=value) layered on the
// process environment, e.g. GIT_TERMINAL_PROMPT=0 so a read against a remote
// without credentials fails instead of waiting on an interactive prompt.
func RunEnv(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	return runEnv(ctx, dir, nil, env, readsRemote(args), args)
}

// RunBare is RunEnv for the bare repository at dir and no other: neither a
// repository the environment names nor, when dir is damaged, one it lies in.
// The settings in the environment stay, since a remote may need them.
func RunBare(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	base, err := bareEnv(ctx, dir)
	if err != nil {
		return "", err
	}
	return runEnv(ctx, dir, base, env, readsRemote(args), args)
}

// RunBareRaw is RunBare returning stdout unmodified.
func RunBareRaw(ctx context.Context, dir string, args ...string) ([]byte, error) {
	env, err := bareEnv(ctx, dir)
	if err != nil {
		return nil, err
	}
	return runRaw(newCommand(ctx, dir, env, readsRemote(args), args), args)
}

// InitBare makes the folder dir a bare repository, whatever repository the
// environment names.
func InitBare(ctx context.Context, dir string) error {
	env, err := locatedEnv(ctx)
	if err != nil {
		return err
	}
	_, err = runEnv(ctx, dir, env, nil, false, []string{"init", "-q", "--bare"})
	return err
}

// bareEnv returns the environment that names the bare repository at dir, once
// git has found it there by itself. git checks who owns a repository
// (safe.directory) only when it finds it, not when it is told where it is. The
// two are separate commands, which relies on only the user being able to write
// to the store.
func bareEnv(ctx context.Context, dir string) ([]string, error) {
	env, err := locatedEnv(ctx)
	if err != nil {
		return nil, err
	}
	// The setting lets git find a bare repository, also when the user's own says
	// to use only a named one.
	found, err := runEnv(ctx, dir, env, nil, false, []string{"-c", "safe.bareRepository=all", revParse, "--git-dir"})
	if err != nil {
		return nil, err
	}
	if found != "." { // a repository further up, or one in a .git folder in dir
		return nil, fmt.Errorf("git can't use %s as a repository", dir)
	}
	// GIT_DIR is relative to dir, where git runs. GIT_NAMESPACE isn't among the
	// variables git lists, and would choose other refs of a local remote.
	return append(slices.Clone(env), "GIT_DIR=.", "GIT_NAMESPACE="), nil
}

// RunLimited is RunEnv for a command that isn't a remote read by name but can
// fetch: in a partial clone, any command that needs an object the clone left
// out, such as a checkout. It gets the transport allow-list a fetch gets.
func RunLimited(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	return runEnv(ctx, dir, nil, env, true, args)
}

// runEnv runs git with env layered on the environment base (nil for the
// process's own).
func runEnv(ctx context.Context, dir string, base, env []string, limited bool, args []string) (string, error) {
	remote := limited || touchesRemote(args)
	if remote {
		// Git translates its own messages under LANG, and classifyRemote
		// matches some of them; LC_ALL=C keeps them in English. The caller's
		// env comes after it, so an explicit LC_ALL still wins.
		env = append([]string{"LC_ALL=C"}, env...)
	}
	full := base
	if len(env) > 0 {
		if full == nil {
			full = os.Environ()
		}
		full = append(slices.Clone(full), env...)
	}
	cmd := newCommand(ctx, dir, full, limited, args)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := run(cmd); err != nil {
		if remote {
			return "", remoteError(args, err, errb.String())
		}
		return "", runError(args, err, errb.String())
	}
	return strings.TrimSpace(out.String()), nil
}

// RunClean is Run with git's repository variables removed from the
// environment: every variable `git rev-parse --local-env-vars` lists (GIT_DIR,
// GIT_WORK_TREE, GIT_COMMON_DIR, GIT_INDEX_FILE, GIT_CONFIG_PARAMETERS, …). It
// is for questions about the repository at dir itself, which a caller's
// environment must not redirect. RunEnv can only add variables, not remove
// them.
func RunClean(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := RunCleanRaw(ctx, dir, args...)
	return strings.TrimSpace(string(out)), err
}

// RunCleanRaw is RunClean returning stdout unmodified, for output whose exact
// bytes matter (paths with leading or trailing spaces).
func RunCleanRaw(ctx context.Context, dir string, args ...string) ([]byte, error) {
	env, err := cleanEnv(ctx)
	if err != nil {
		return nil, err
	}
	cmd := newCommand(ctx, dir, env, readsRemote(args), args)
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := run(cmd); err != nil {
		return nil, runError(args, err, errb.String())
	}
	return out.Bytes(), nil
}

// repoEnvSeed are repository variables removed even before git lists the rest,
// so they can't affect the listing itself.
var repoEnvSeed = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT"}

// pathspecEnv are the variables that change how git reads every pathspec;
// cg builds its pathspecs itself, so they are removed too.
var pathspecEnv = []string{"GIT_LITERAL_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS"}

// cleanEnv returns the process environment without git's repository
// variables and the pathspec ones (pathspecEnv). The repository list comes
// from git itself, so a newer git's additions are covered; failing to get it
// is an error rather than a partial clean.
func cleanEnv(ctx context.Context) ([]string, error) {
	env := os.Environ()
	if !hasGitVar(env) {
		return env, nil // nothing to remove: skip asking git
	}
	seeded := withoutVars(env, repoEnvSeed)
	vars, err := localEnvVars(ctx, seeded)
	if err != nil {
		return nil, err
	}
	// A copy: vars is git's cached list, which must stay as it is.
	return withoutVars(seeded, append(append([]string(nil), vars...), pathspecEnv...)), nil
}

// hasGitVar reports whether env sets any GIT_* variable (all of git's
// repository variables are named so). On Windows names are case-insensitive,
// as withoutVars treats them, so Git_Dir counts too.
func hasGitVar(env []string) bool {
	for _, kv := range env {
		if strings.HasPrefix(kv, "GIT_") || (runtime.GOOS == "windows" && len(kv) >= 4 && strings.EqualFold(kv[:4], "GIT_")) {
			return true
		}
	}
	return false
}

// ClearRepoEnv removes git's repository variables (GIT_DIR, GIT_WORK_TREE,
// …, as git lists them for cleanEnv; not the pathspec ones) from this
// process's environment, so every git
// call after it, in any directory, sees that directory's own repository. It
// does nothing, and starts no git, when no GIT_* variable is set.
func ClearRepoEnv(ctx context.Context) error {
	if !hasGitVar(os.Environ()) {
		return nil
	}
	vars, err := localEnvVars(ctx, withoutVars(os.Environ(), repoEnvSeed))
	if err != nil {
		return err
	}
	for _, v := range append(append([]string(nil), repoEnvSeed...), vars...) {
		if err := os.Unsetenv(v); err != nil {
			return err
		}
	}
	return nil
}

// configEnv are the repository variables that carry settings, as `git -c` passes them
// on, and choose no repository.
var configEnv = []string{"GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT"}

// locationVars returns the names of git's repository variables except configEnv.
func locationVars(ctx context.Context) ([]string, error) {
	vars, err := localEnvVars(ctx, withoutVars(os.Environ(), repoEnvSeed))
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(append(slices.Clone(repoEnvSeed), vars...), func(v string) bool {
		return slices.Contains(configEnv, v)
	}), nil
}

// ClearRepoLocation is ClearRepoEnv that keeps the settings in the environment: they
// can hold what git needs to reach a remote, or an ignore rule.
func ClearRepoLocation(ctx context.Context) error {
	if !hasGitVar(os.Environ()) {
		return nil
	}
	vars, err := locationVars(ctx)
	if err != nil {
		return err
	}
	for _, v := range vars {
		if err := os.Unsetenv(v); err != nil {
			return err
		}
	}
	return nil
}

// ClearPathspecs removes the variables that change how git reads paths.
func ClearPathspecs() error {
	for _, v := range pathspecEnv {
		if err := os.Unsetenv(v); err != nil {
			return err
		}
	}
	return nil
}

// runLocated is RunRaw for the repository at dir, whichever one the environment
// names, with the settings of the environment.
func runLocated(ctx context.Context, dir string, args ...string) ([]byte, error) {
	env, err := locatedEnv(ctx)
	if err != nil {
		return nil, err
	}
	return runRaw(newCommand(ctx, dir, env, readsRemote(args), args), args)
}

// locatedEnv is the environment without the variables that name a repository.
func locatedEnv(ctx context.Context) ([]string, error) {
	env := os.Environ()
	if !hasGitVar(env) {
		return env, nil
	}
	vars, err := locationVars(ctx)
	if err != nil {
		return nil, err
	}
	return withoutVars(env, vars), nil
}

// localEnvVarsCache holds git's list once it has been read successfully: it
// depends only on the git binary, so one read per process is enough. A failed
// read is not cached.
var localEnvVarsCache struct {
	sync.Mutex
	vars []string
}

// localEnvVars returns `git rev-parse --local-env-vars`, run with env.
func localEnvVars(ctx context.Context, env []string) ([]string, error) {
	localEnvVarsCache.Lock()
	defer localEnvVarsCache.Unlock()
	if localEnvVarsCache.vars != nil {
		return localEnvVarsCache.vars, nil
	}
	cmd := command(ctx, "", "rev-parse", "--local-env-vars")
	cmd.Env = env
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := run(cmd); err != nil {
		return nil, runError([]string{revParse, "--local-env-vars"}, err, errb.String())
	}
	vars := strings.Fields(out.String())
	if len(vars) == 0 {
		return nil, errors.New("git rev-parse --local-env-vars listed no variables")
	}
	localEnvVarsCache.vars = vars
	return vars, nil
}

// withoutVars returns env without the named variables, ignoring case on
// Windows, where variable names are case-insensitive.
func withoutVars(env, names []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		drop := false
		for _, n := range names {
			if k == n || (runtime.GOOS == "windows" && strings.EqualFold(k, n)) {
				drop = true
				break
			}
		}
		if !drop {
			out = append(out, kv)
		}
	}
	return out
}

// RunRaw runs git in dir and returns its stdout unmodified, for binary or
// byte-exact output such as `git cat-file blob`. On failure the error wraps
// git's stderr.
func RunRaw(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return runRaw(command(ctx, dir, args...), args)
}

// RunInput is RunRaw with stdin as git's standard input, for a command that
// reads a list which could outgrow a command line. It gets the transport
// allow-list as in RunLimited.
func RunInput(ctx context.Context, dir string, stdin io.Reader, args ...string) ([]byte, error) {
	return runInput(ctx, dir, nil, stdin, args)
}

// runInput is RunInput with env layered on the process's environment.
func runInput(ctx context.Context, dir string, env []string, stdin io.Reader, args []string) ([]byte, error) {
	var full []string
	if len(env) > 0 {
		full = append(os.Environ(), env...)
	}
	cmd := newCommand(ctx, dir, full, true, args)
	cmd.Stdin = stdin
	return runRaw(cmd, args)
}

func runRaw(cmd *exec.Cmd, args []string) ([]byte, error) {
	var out, errb bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errb
	if err := run(cmd); err != nil {
		return nil, runError(args, err, errb.String())
	}
	return out.Bytes(), nil
}

// ok reports whether `git <args...>` exits zero in dir. It distinguishes a
// clean non-zero exit (the predicate is false) from git being unavailable.
func ok(ctx context.Context, dir string, args ...string) bool {
	cmd := command(ctx, dir, args...)
	return run(cmd) == nil
}

// Available reports whether a git binary is on PATH.
func Available() bool {
	_, err := exec.LookPath("git")
	return err == nil
}

// Fetch runs `git fetch --quiet --end-of-options <remote> [refs...]` in dir.
func Fetch(ctx context.Context, dir, remote string, refs ...string) error {
	// --end-of-options: a ref (a landing branch the remote named) is never
	// read as an option.
	args := append([]string{"fetch", "--quiet", "--end-of-options", remote}, refs...)
	_, err := Run(ctx, dir, args...)
	return err
}

// RefExists reports whether the ref of exactly this whole name (e.g.
// "refs/heads/session/x") exists in dir's repository.
func RefExists(ctx context.Context, dir, ref string) bool {
	return ok(ctx, dir, "show-ref", "--verify", "--quiet", ref)
}

// FetchBranch fetches the commits of remote's branch and changes no ref,
// whatever the clone's fetch configuration says: a configured destination could
// be any branch, also through a symbolic ref, and a tag that can't be created
// here would fail the fetch.
func FetchBranch(ctx context.Context, dir, remote, branch string) error {
	_, err := Run(ctx, dir, "fetch", "--quiet", "--no-tags", "--no-prune", "--no-recurse-submodules", "--refmap=",
		"--end-of-options", remote, "refs/heads/"+branch)
	return err
}

// RefCommit returns the commit the ref of exactly this whole name ("refs/heads/x")
// points to, "" when there is no such ref, or an error when git can't tell or
// can't read it. RevParse and most git commands look a name up instead, and can
// find a tag that is called the same, also when they are given a whole name and
// no such ref exists. A symbolic ref is an error too: it is another ref's name.
func RefCommit(ctx context.Context, dir, ref string) (string, error) {
	if err := checkRefName(ref); err != nil {
		return "", err
	}
	if to, err := symbolicRef(ctx, dir, ref); err == nil {
		return "", fmt.Errorf("%s is a symbolic ref to %s", ref, to)
	}
	return RefTip(ctx, dir, ref)
}

// checkRefName refuses what can't be a ref name. refAbsent puts the name into a
// list of commands, where a line break would start another one.
func checkRefName(ref string) error {
	if strings.ContainsFunc(ref, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
		return fmt.Errorf("%q is not a ref name", ref)
	}
	return nil
}

// SameRef reports whether two whole ref names mean the same ref in dir's
// repository: they are the same name, or both open the same file.
func SameRef(ctx context.Context, dir, a, b string) (bool, error) {
	if SameName(a, b) {
		return true, nil
	}
	same, err := sameRefFile(ctx, dir, a, b)
	if errors.Is(err, errRefFile) {
		return false, nil // a file it can't open by one name isn't the other's
	}
	return same, err
}

// sameRefFile reports whether two whole ref names open the same file. A name
// without a file, as for a packed ref, opens none.
func sameRefFile(ctx context.Context, dir, a, b string) (bool, error) {
	common, err := commonDir(ctx, dir)
	if err != nil {
		return false, err
	}
	fa, err := os.Stat(filepath.Join(common, filepath.FromSlash(a)))
	if err != nil {
		return false, unlessAbsent(err)
	}
	fb, err := os.Stat(filepath.Join(common, filepath.FromSlash(b)))
	if err != nil {
		return false, unlessAbsent(err)
	}
	return os.SameFile(fa, fb), nil
}

var errRefFile = errors.New("can't look at a file git keeps a ref in")

// unlessAbsent is an errRefFile, or nil when err says that there is no such file.
func unlessAbsent(err error) error {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil
	}
	return fmt.Errorf("%w: %w", errRefFile, err)
}

// SameName reports whether two names differ at most in case and in how accented
// letters are encoded. A disk can ignore both, and git on macOS turns one encoding
// into the other in its arguments.
func SameName(a, b string) bool {
	return strings.EqualFold(norm.NFC.String(a), norm.NFC.String(b))
}

// commonDir returns the git directory that every worktree of dir's repository
// shares.
func commonDir(ctx context.Context, dir string) (string, error) {
	common, err := Run(ctx, dir, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", err
	}
	common = OSPath(common)
	if !filepath.IsAbs(common) {
		common = filepath.Join(dir, common)
	}
	return common, nil
}

// OwnCommonDir is commonDir for the repository dir is in, whatever repository the
// environment names. The settings in the environment stay: git can need them to
// accept the repository (safe.directory). Git makes the path absolute itself, since
// dir can lead through a link.
func OwnCommonDir(ctx context.Context, dir string) (string, error) {
	env, err := locatedEnv(ctx)
	if err != nil {
		return "", err
	}
	args := []string{revParse, "--path-format=absolute", "--git-common-dir"}
	out, err := runRaw(newCommand(ctx, dir, env, false, args), args)
	if err != nil {
		return "", err
	}
	// Only git's line ending: a folder's name can end in a space.
	return OSPath(strings.TrimSuffix(string(out), "\n")), nil
}

const revParse = "rev-parse"

// refAbsent reports whether git is sure that no ref of exactly this name exists;
// a broken one does. (show-ref --exists would say so too, but needs git 2.43 and
// fails when a loose ref/x is asked about next to a ref.)
func refAbsent(ctx context.Context, dir, ref string) bool {
	// A ref and one below it can't both exist.
	for i := strings.LastIndexByte(ref, '/'); i > 0; i = strings.LastIndexByte(ref[:i], '/') {
		if ok(ctx, dir, "show-ref", "--verify", "--quiet", ref[:i]) {
			return true
		}
	}
	if below, err := Run(ctx, dir, "for-each-ref", "--count=1", "--format=%(refname)", ref+"/"); err == nil && below != "" {
		return true
	}
	// A verify without a value succeeds only when the ref doesn't exist.
	_, err := RunInput(ctx, dir, strings.NewReader("verify "+ref+"\n"), "update-ref", "--stdin")
	return err == nil
}

var objectID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// ErrNoRemoteBranch is RemoteBranchCommit's error for a branch that isn't there.
var ErrNoRemoteBranch = errors.New("no such branch")

// RemoteBranchCommit asks remote for the commit its branch is at. It is
// ErrNoRemoteBranch when remote has no branch of exactly that name.
func RemoteBranchCommit(ctx context.Context, dir, remote, branch string) (string, error) {
	commit, _, err := remoteBranch(ctx, dir, remote, branch)
	return commit, err
}

// RemoteOwnBranchCommit is RemoteBranchCommit for a branch that is to be
// deleted. It is also an error when the branch is a symbolic ref: the remote
// would delete the branch it points to. git tells only with protocol version 2,
// which is asked for here; an older server doesn't show the link.
func RemoteOwnBranchCommit(ctx context.Context, dir, remote, branch string) (string, error) {
	commit, target, err := remoteBranch(ctx, dir, remote, branch, "-c", "protocol.version=2")
	if err == nil && target != "" {
		return "", fmt.Errorf("%s on %s is a link to %s", branch, remote, target)
	}
	return commit, err
}

// remoteBranch asks remote for the commit its branch is at and, when it is a
// symbolic ref, for the ref it points to. config goes to git as it is.
func remoteBranch(ctx context.Context, dir, remote, branch string, config ...string) (commit, target string, err error) {
	ref := "refs/heads/" + branch
	out, err := Run(ctx, dir, append(config, "ls-remote", "--symref", "--end-of-options", remote, ref)...)
	if err != nil {
		return "", "", err
	}
	// ls-remote also lists refs that only end in ref, such as a tag.
	for _, line := range strings.Split(out, "\n") {
		id, name, _ := strings.Cut(strings.TrimSuffix(line, "\r"), "\t")
		if name != ref {
			continue
		}
		if to, ok := strings.CutPrefix(id, "ref: "); ok {
			target = to
		} else if objectID.MatchString(id) {
			commit = id
		}
	}
	if commit != "" {
		return commit, target, nil
	}
	return "", target, fmt.Errorf("%s has no branch %s: %w", remote, branch, ErrNoRemoteBranch)
}

// DeleteRemoteBranch deletes branch on remote only while it is at commit.
func DeleteRemoteBranch(ctx context.Context, dir, remote, branch, commit string) error {
	_, err := Run(ctx, dir, DeleteRemoteBranchArgs(remote, branch, commit)...)
	return err
}

// DeleteRemoteBranchArgs is the git command line DeleteRemoteBranch runs. It
// pushes nothing else, whatever the user's push settings are.
func DeleteRemoteBranchArgs(remote, branch, commit string) []string {
	ref := "refs/heads/" + branch
	return []string{"push", "--quiet", "--no-follow-tags", "--recurse-submodules=no",
		"--force-with-lease=" + ref + ":" + commit, remote, ":" + ref}
}

// Clone clones url into dest (which must not already exist). When ref is
// non-empty it is checked out after the clone — a branch or a tag. A local
// filesystem path is a valid url, which the extension installer relies on for
// fixture-based tests.
func Clone(ctx context.Context, url, dest, ref string) error {
	if _, err := Run(ctx, "", gitClone, "--quiet", "--", url, dest); err != nil {
		return err
	}
	if ref != "" {
		return Checkout(ctx, dest, ref)
	}
	return nil
}

// Checkout checks out ref (a branch or tag) in dir.
func Checkout(ctx context.Context, dir, ref string) error {
	_, err := Run(ctx, dir, "checkout", "--quiet", ref)
	return err
}

// LatestTag returns the highest-versioned tag in dir, or "" if there are no tags
// (a clean state, not an error). It sorts by version (so v2.0.0 > v1.10.0 >
// v1.9.0) across all tags in the repo — not just those reachable from HEAD — so
// `cg extension update` finds a newer tag even when the current checkout is
// behind it. dir is a bare repository (RunBare).
func LatestTag(ctx context.Context, dir string) string {
	out, err := RunBare(ctx, dir, nil, "tag", "--sort=-v:refname")
	if err != nil || out == "" {
		return ""
	}
	return strings.SplitN(out, "\n", 2)[0]
}

// IsAncestor reports whether commit a is an ancestor of commit b in dir, by the
// history the commits record (History).
func IsAncestor(ctx context.Context, dir, a, b string) bool {
	_, err := History(ctx, dir, "merge-base", "--is-ancestor", a, b)
	return err == nil
}

// LogOneline returns `git log --oneline <revRange>` output (may be empty), by the
// history the commits record (History).
func LogOneline(ctx context.Context, dir, revRange string) (string, error) {
	return History(ctx, dir, "log", "--oneline", revRange)
}

// WorktreePaths returns the absolute paths of every worktree registered for the
// repository containing dir, parsed from `git worktree list --porcelain`.
func WorktreePaths(ctx context.Context, dir string) ([]string, error) {
	list, err := WorktreeList(ctx, dir)
	if err != nil {
		return nil, err
	}
	paths := make([]string, 0, len(list))
	for i := range list {
		paths = append(paths, list[i].Path)
	}
	return paths, nil
}

// Worktree is one entry from `git worktree list --porcelain`.
type Worktree struct {
	Path     string
	Branch   string // short branch name; empty when detached
	Head     string // commit object id
	Detached bool
	Bare     bool // the repository's own folder, with nothing checked out
	Prunable bool // git finds no worktree there: usually deleted, but it can also be out of reach
	Locked   bool // it can be on a drive that isn't mounted
	// Misread is set when Path isn't all of the worktree's path, and so can be
	// another folder's: git before 2.36 can only list the paths by line, and
	// this one has a line break or ends in a space.
	Misread bool
}

// WorktreeList returns every worktree registered for the repository containing
// dir, with its checked-out branch (or detached HEAD), parsed from
// `git worktree list --porcelain`.
func WorktreeList(ctx context.Context, dir string) ([]Worktree, error) {
	// Raw: Run trims, and a branch's name can end in a Unicode space.
	out, err := RunRaw(ctx, dir, "worktree", "list", "--porcelain", "-z")
	if err == nil {
		return worktreeFields(string(out)), nil
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != usageExit {
		return nil, err
	}
	// git before 2.36 has no -z.
	if out, err = RunRaw(ctx, dir, "worktree", "list", "--porcelain"); err != nil {
		return nil, err
	}
	return worktreeLines(string(out)), nil
}

// usageExit is git's exit code for an option it doesn't know.
const usageExit = 129

// worktreeFields reads git's list with -z: each field ends in a NUL and an empty
// one ends an entry, so a path is all of it, whatever is in it.
func worktreeFields(out string) []Worktree {
	var list []Worktree
	inside := false
	for _, field := range strings.Split(out, "\x00") {
		if path, found := strings.CutPrefix(field, "worktree "); found && !inside {
			list = append(list, Worktree{Path: OSPath(path)})
			inside = true
			continue
		}
		if field == "" {
			inside = false
		}
		if inside {
			list[len(list)-1].set(field)
		}
	}
	return list
}

// set reads what git prints about a worktree after its path.
func (w *Worktree) set(line string) {
	switch {
	case line == "bare":
		w.Bare = true
	case strings.HasPrefix(line, "HEAD "):
		w.Head = strings.TrimSpace(strings.TrimPrefix(line, "HEAD "))
	case strings.HasPrefix(line, "branch "):
		w.Branch = strings.TrimPrefix(trimLine(strings.TrimPrefix(line, "branch ")), headsPrefix)
	case line == "detached":
		w.Detached = true
	case line == "prunable", strings.HasPrefix(line, "prunable "):
		w.Prunable = true
	case line == "locked", strings.HasPrefix(line, "locked "):
		w.Locked = true
	}
}

// worktreeLines reads git's list without -z, where a path with a line break can't
// be told from what follows it.
func worktreeLines(out string) []Worktree {
	var (
		list []Worktree
		cur  *Worktree
		// What git prints after a path: HEAD or bare comes first, once, and
		// an empty line ends the entry.
		started, ended bool
	)
	flush := func() {
		if cur != nil {
			cur.Misread = cur.Misread || !started
			list = append(list, *cur)
			cur = nil
		}
	}
	for _, line := range strings.Split(strings.TrimRight(out, "\r\n"), "\n") {
		if path, found := strings.CutPrefix(line, "worktree "); found {
			flush()
			cur = &Worktree{Path: OSPath(strings.TrimSpace(path)), Misread: strings.TrimSpace(path) != path}
			started, ended = false, false
			continue
		}
		if cur != nil {
			first := line == "bare" || strings.HasPrefix(line, "HEAD ")
			if first == started || ended && line != "" {
				cur.Misread = true
			}
			started, ended = started || first, ended || line == ""
			if first { // what came before it was still the path
				cur.Bare, cur.Prunable, cur.Locked = false, false, false
			}
		}
		if cur != nil { // else before the first entry
			cur.set(line)
		}
	}
	flush()
	return list
}

// WorktreeRemove removes the worktree at path (with --force when force is set).
func WorktreeRemove(ctx context.Context, dir, path string, force bool) error {
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, path)
	_, err := Run(ctx, dir, args...)
	return err
}

// BranchDelete force-deletes the local branch (git branch -D).
func BranchDelete(ctx context.Context, dir, branch string) error {
	_, err := Run(ctx, dir, "branch", "-D", branch)
	return err
}

// BranchDeleteAt deletes the local branch only while its last commit is tip, so
// a commit another process adds meanwhile isn't lost. git branch -D has no such
// condition. Like it, BranchDeleteAt refuses a branch a worktree uses. Unlike
// it, it leaves the branch's configuration: BranchForgetConfig removes that.
func BranchDeleteAt(ctx context.Context, dir, branch, tip string) error {
	ref := "refs/heads/" + branch
	if err := branchUnused(ctx, dir, ref); err != nil {
		return err
	}
	_, err := Run(ctx, dir, "update-ref", "--no-deref", "-d", ref, tip)
	return err
}

// BranchForgetConfig removes the branch's section from the repository's
// configuration, if it has one, as git branch -D does.
func BranchForgetConfig(ctx context.Context, dir, branch string) error {
	section := "branch." + branch
	keys, err := Run(ctx, dir, "config", "--local", "--list", "--name-only", "-z")
	if err != nil {
		return err
	}
	for _, key := range strings.Split(keys, "\x00") {
		// The name after the last dot is the variable; the branch can have dots.
		if i := strings.LastIndexByte(key, '.'); i >= 0 && key[:i] == section {
			_, err := Run(ctx, dir, "config", "--local", "--remove-section", section)
			return err
		}
	}
	return nil
}

// branchUnused returns an error when a worktree has the branch checked out, or
// is in the middle of a rebase or bisect that started from it.
func branchUnused(ctx context.Context, dir, ref string) error {
	list, err := WorktreeList(ctx, dir)
	if err != nil {
		return err
	}
	short := strings.TrimPrefix(ref, "refs/heads/")
	for _, w := range list {
		if SameName(w.Branch, short) {
			return fmt.Errorf("cannot delete branch %s: worktree %s has it checked out", short, w.Path)
		}
	}
	common, err := commonDir(ctx, dir)
	if err != nil {
		return err
	}
	gitDirs, err := worktreeFolders(common)
	if err != nil {
		return err
	}
	for _, d := range gitDirs {
		for _, f := range []string{"rebase-merge/head-name", "rebase-merge/update-refs", "rebase-apply/head-name", "BISECT_START"} {
			b, err := os.ReadFile(filepath.Join(d, filepath.FromSlash(f)))
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			for l := range strings.Lines(string(b)) {
				if l = trimLine(l); SameName(l, ref) || SameName(l, short) {
					return fmt.Errorf("cannot delete branch %s: a rebase or bisect of it is in progress (%s)", short, d)
				}
			}
		}
	}
	return nil
}

// ShowToplevel returns the top-level directory of the working tree containing
// dir, or "" when dir is not inside a git repository.
func ShowToplevel(ctx context.Context, dir string) string {
	out, err := RunRaw(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return ""
	}
	return OSPath(strings.TrimSuffix(string(out), "\n"))
}

// IsBare reports whether the repository at dir, a git folder, is bare. In its list
// of worktrees git before 2.49 doesn't always say so. The setting lets git answer
// also when the user's own says to use only a named bare repository, and a GIT_DIR
// in the environment, as in a git hook, doesn't count.
func IsBare(ctx context.Context, dir string) (bool, error) {
	env, err := locatedEnv(ctx) // the settings stay, as in OwnCommonDir
	if err != nil {
		return false, err
	}
	args := []string{"-c", "safe.bareRepository=all", revParse, "--is-bare-repository"}
	out, err := runRaw(newCommand(ctx, dir, env, false, args), args)
	if err != nil {
		return false, err
	}
	return strconv.ParseBool(strings.TrimSpace(string(out)))
}

// FoundByDotGit reports whether git finds the repository at dir through a `.git`
// folder or file, there or in a folder above. It is false for one that git
// finds without, such as a bare one, and when that can't be told. What git
// found is compared with the nearest `.git`, because git before 2.38 doesn't
// know the setting, which refuses the others.
func FoundByDotGit(ctx context.Context, dir string) bool {
	out, err := RunRaw(ctx, dir, "-c", "safe.bareRepository=explicit", revParse, "--absolute-git-dir")
	if err != nil {
		return false
	}
	found := OSPath(strings.TrimSuffix(string(out), "\n"))
	at, err := filepath.Abs(dir)
	if err == nil {
		at, err = filepath.EvalSymlinks(at)
	}
	if err != nil {
		return false
	}
	inside := false // dir is in the folder git found
	for {
		if same, err := sameFile(at, found); err != nil {
			return false
		} else if same {
			inside = true
		}
		dotGit := filepath.Join(at, ".git")
		if fi, err := os.Lstat(dotGit); err == nil {
			if inside && !fi.IsDir() {
				return false // a bare one, which this file only names too
			}
			named, err := RunRaw(ctx, at, revParse, "--resolve-git-dir", dotGit)
			if err != nil {
				return false
			}
			same, err := sameFile(found, OSPath(strings.TrimSuffix(string(named), "\n")))
			return err == nil && same
		} else if !errors.Is(err, fs.ErrNotExist) {
			return false
		}
		up := filepath.Dir(at)
		if up == at {
			return false
		}
		at = up
	}
}

// OSPath converts a path git printed to the OS's form. Git for Windows prints
// paths with forward slashes (C:/Users/...), which never compare equal to the
// backslash paths filepath builds. Empty stays empty.
func OSPath(p string) string {
	if p == "" {
		return ""
	}
	return filepath.Clean(filepath.FromSlash(p))
}

// WorktreeAdd attaches a new worktree at path checked out to an existing branch.
func WorktreeAdd(ctx context.Context, dir, path, branch string) error {
	_, err := Run(ctx, dir, "worktree", "add", path, branch)
	return err
}

// WorktreeAddNew creates a new branch off startPoint, a commit or a full ref name,
// and a worktree at path.
func WorktreeAddNew(ctx context.Context, dir, path, branch, startPoint string) error {
	_, err := Run(ctx, dir, "-c", WholeName, "worktree", "add", "-b", branch, path, startPoint)
	return err
}

// IsDetached reports whether HEAD is detached (not on a branch) in dir.
func IsDetached(ctx context.Context, dir string) bool {
	return !ok(ctx, dir, "symbolic-ref", "-q", "HEAD")
}

// RemoteURL returns the configured URL of the named remote in dir.
func RemoteURL(ctx context.Context, dir, remote string) (string, error) {
	return Run(ctx, dir, "remote", "get-url", remote)
}

// PushURLs are the URLs a push to remote goes to.
func PushURLs(ctx context.Context, dir, remote string) ([]string, error) {
	out, err := Run(ctx, dir, "remote", "get-url", "--push", "--all", remote)
	if err != nil {
		return nil, err
	}
	return strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n"), nil
}

// PushesWhereItFetches reports whether a push to remote goes to the URL git
// fetches from, and nowhere else.
func PushesWhereItFetches(ctx context.Context, dir, remote string) (bool, error) {
	fetch, err := RemoteURL(ctx, dir, remote)
	if err != nil {
		return false, err
	}
	push, err := Run(ctx, dir, "remote", "get-url", "--push", "--all", remote)
	return err == nil && push == fetch, err
}

// HasRemote reports whether dir's repository has a remote with the given name.
func HasRemote(ctx context.Context, dir, remote string) bool {
	return ok(ctx, dir, "remote", "get-url", remote)
}

// RebasingBranch returns the branch a rebase in progress in the worktree at dir
// is rewriting (e.g. "refs/heads/main"), or "" when no rebase is in progress. A
// worktree mid-rebase lists as detached, so this is how to tell that its
// branch is still in use.
func RebasingBranch(ctx context.Context, dir string) string {
	for _, state := range []string{"rebase-merge", "rebase-apply"} {
		p, err := Run(ctx, dir, "rev-parse", "--path-format=absolute", "--git-path", state+"/head-name")
		if err != nil || p == "" {
			continue
		}
		if b, rerr := os.ReadFile(p); rerr == nil { //nolint:gosec // path comes from git itself
			return trimLine(string(b))
		}
	}
	return ""
}

// DefaultBranch is RemoteHead, falling back to "main" when it can't be resolved.
func DefaultBranch(ctx context.Context, dir string) string {
	branch, err := RemoteHead(ctx, dir)
	if err != nil {
		return "main"
	}
	return branch
}

// RemoteHead returns the default branch of origin as refs/remotes/origin/HEAD
// names it, without DefaultBranch's fallback: an unset origin/HEAD (common
// after `git init` and `git remote add`) is an error, so a caller never lands
// onto a branch the remote may not have.
func RemoteHead(ctx context.Context, dir string) (string, error) {
	// The full ref, not --short: a short name may come back qualified
	// (`heads/main`) when a tag or another ref shares the name.
	out, err := symbolicRef(ctx, dir, OriginRef("HEAD"))
	if err != nil {
		return "", err
	}
	branch, ok := strings.CutPrefix(out, originPrefix)
	if !ok || branch == "" {
		return "", fmt.Errorf("refs/remotes/origin/HEAD names %q, not a branch of origin", out)
	}
	return branch, nil
}

// HeadBranch returns the branch HEAD is on in dir, read from the full ref
// (`refs/heads/<branch>`), so a name a tag shares isn't qualified; an error
// when HEAD is detached or not on a local branch.
func HeadBranch(ctx context.Context, dir string) (string, error) {
	out, err := symbolicRef(ctx, dir, "HEAD")
	if err != nil {
		return "", err
	}
	branch, ok := strings.CutPrefix(out, "refs/heads/")
	if !ok || branch == "" {
		return "", fmt.Errorf("HEAD names %q, not a local branch", out)
	}
	return branch, nil
}

// CheckoutNewBranch creates branch at HEAD and checks it out.
func CheckoutNewBranch(ctx context.Context, dir, branch string) error {
	_, err := Run(ctx, dir, "-c", WholeName, "checkout", "-b", branch)
	return err
}

// IsClean reports whether dir's working tree has no unstaged or staged changes.
func IsClean(ctx context.Context, dir string) bool {
	return ok(ctx, dir, "diff", "--quiet") && ok(ctx, dir, "diff", "--cached", "--quiet")
}

// StatusPorcelain returns `git status --porcelain` for dir: one line per
// modified, staged, deleted or untracked path, empty when the working tree is
// clean. Unlike IsClean it reports untracked files. Ignored files are excluded.
//
// --untracked-files=all is explicit and load-bearing, not a default worth
// relying on: status.showUntrackedFiles=no suppresses untracked paths, and
// `git worktree remove` honours that setting too — so under that config an
// untracked-only worktree is deleted silently, exit 0, with no warning from
// git. Overriding it here makes this the reliable check rather than a nicer
// wrapper around one. "all" (not "normal") so individual files inside an
// untracked directory are named, instead of just the directory.
func StatusPorcelain(ctx context.Context, dir string) (string, error) {
	return Run(ctx, dir, "status", "--porcelain", "--untracked-files=all")
}

// MergeFFOnly fast-forward-merges ref into the current branch of dir, failing
// (rather than creating a merge commit) when a fast-forward isn't possible.
func MergeFFOnly(ctx context.Context, dir, ref string) error {
	_, err := Run(ctx, dir, "merge", "--ff-only", "--quiet", ref)
	return err
}

// CommitishExists reports whether rev resolves to a commit object in dir.
func CommitishExists(ctx context.Context, dir, rev string) bool {
	return ok(ctx, dir, "cat-file", "-e", rev+"^{commit}")
}

// Ask runs a git command that answers "no" with the exit code 1. Once ctx has
// ended, no exit code is an answer: on Windows, a command that was ended has the
// code 1 too.
func Ask(ctx context.Context, dir string, args ...string) (yes bool, err error) {
	_, err = Run(ctx, dir, args...)
	return answer(ctx, err)
}

// AskHistory is Ask by the history the commits themselves record.
func AskHistory(ctx context.Context, dir string, args ...string) (yes bool, err error) {
	_, err = History(ctx, dir, args...)
	return answer(ctx, err)
}

// answer is what Ask makes of the error of a git command.
func answer(ctx context.Context, err error) (yes bool, _ error) {
	var no *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return false, ctx.Err()
	case errors.As(err, &no) && no.ExitCode() == 1:
		return false, nil
	}
	return err == nil, err
}

// PushOptions is what a push of a commit can have besides its target.
type PushOptions struct {
	Env    []string // added to git's environment
	Config []string // options for git itself, before "push"
	Lease  *string  // the commit the branch has to be at, "" for no such branch
}

// Push pushes commit, given by its ID, to the branch of remote.
func Push(ctx context.Context, dir, remote, commit, branch string) error {
	return PushWith(ctx, dir, remote, commit, branch, PushOptions{})
}

// PushWith is Push with options. With a lease it also loses commits there. It is
// the one way cg pushes a commit: with ^{commit} and the settings of History, the
// ID names that commit and nothing else.
func PushWith(ctx context.Context, dir, remote, commit, branch string, o PushOptions) error {
	ref := BranchRef(branch)
	args := append(slices.Clone(o.Config), "push")
	if o.Lease != nil {
		args = append(args, "--force-with-lease="+ref+":"+*o.Lease)
	}
	_, err := HistoryEnv(ctx, dir, o.Env, append(args, remote, commit+"^{commit}:"+ref, "--quiet")...)
	return err
}

// Rebase runs `git rebase <onto>` in dir. Which commits onto has already goes by
// the history the commits themselves record.
func Rebase(ctx context.Context, dir, onto string) error {
	_, err := History(ctx, dir, "rebase", onto)
	return err
}

// ConflictedFiles returns the paths with unresolved merge conflicts in dir.
func ConflictedFiles(ctx context.Context, dir string) ([]string, error) {
	out, err := RunRaw(ctx, dir, "diff", "--name-only", "-z", "--diff-filter=U")
	if err != nil || len(out) == 0 {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00"), nil
}

// RevParse returns the resolved object id of rev in dir.
func RevParse(ctx context.Context, dir, rev string) (string, error) {
	return Run(ctx, dir, "rev-parse", rev)
}

// CommonRoot returns the main worktree's root directory for the repository
// containing dir — i.e. the parent of the shared git common directory. This is
// the directory the shell helpers referred to as WORKSPACE_ROOT, resolved from
// any worktree rather than hardcoded.
func CommonRoot(ctx context.Context, dir string) (string, error) {
	return commonRoot(ctx, dir, Run)
}

// CommonRootClean is CommonRoot with git's repository variables (GIT_DIR,
// GIT_WORK_TREE, …) removed from git's environment, for a dir that may be
// another repository than the one those variables name.
func CommonRootClean(ctx context.Context, dir string) (string, error) {
	return commonRoot(ctx, dir, RunClean)
}

func commonRoot(ctx context.Context, dir string, run func(context.Context, string, ...string) (string, error)) (string, error) {
	out, err := run(ctx, dir, "rev-parse", "--git-common-dir")
	if err != nil {
		return "", err
	}
	if out == "" {
		return "", errors.New("git rev-parse --git-common-dir returned empty output")
	}
	gitDir := out
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(dir, gitDir)
	}
	root := filepath.Dir(filepath.Clean(gitDir))
	// Canonicalize symlinks so the root matches the paths git records for its
	// worktrees (git stores resolved paths; on macOS /var -> /private/var).
	// Without this, worktree-path comparisons miss. EvalSymlinks needs the path
	// to exist — the repo root always does — so fall back to root on error.
	if resolved, rerr := filepath.EvalSymlinks(root); rerr == nil {
		root = resolved
	}
	return root, nil
}

package extension

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// The extension store is machine-shared and keyed by source and commit, so one
// workspace's install or update can never change what another workspace reads:
//
//	extensions/mirrors/<key>.git      one bare mirror per repo URL, for git operations
//	extensions/trees/<key>@<commit>/  one exported tree per commit, never modified
//
// <key> is derived from the repo URL (see repoKey) and long enough to belong to
// that URL alone. An older cg used a shorter one (oldRepoKey); such an entry is
// used only after mirrorOf has checked which repo it belongs to, in MirrorDir,
// TreeDir and BlobContent.
//
// A workspace records the commit it installed in .cg.json (ExtensionRef.Commit)
// and reads the extension from <tree>/<path>. Entries without a commit predate
// the store and are read from the legacy name-keyed clone (CloneDir) until their
// next install or update.

// commitRe matches a full SHA-1 or SHA-256 object name.
var commitRe = regexp.MustCompile(`^[0-9a-f]{40}([0-9a-f]{24})?$`)

// ValidCommit reports whether c is a full commit object name. Commits read from
// .cg.json are checked before they become part of a path.
func ValidCommit(c string) bool {
	return commitRe.MatchString(c)
}

// The lengths of a key's parts. A long readable part is cut, so that store paths
// stay within Windows' path limit.
const (
	keyHexLen    = 40
	keyNameLen   = 40
	oldKeyHexLen = 12
)

// repoKey names a repo in the store: its last path segment, made filename-safe,
// plus 40 hex characters of the URL's SHA-256. The readable part is for people;
// the hash makes the key belong to one URL and keeps it free of path traversal.
func repoKey(repo string) string {
	name, hash := keyParts(repo)
	if len(name) > keyNameLen { // ASCII only
		name = strings.TrimRight(name[:keyNameLen], "-")
	}
	return name + "-" + hash[:keyHexLen]
}

// oldRepoKey is the key an older cg gave repo. Its hash is too short to say
// which repo an entry belongs to, so an entry with this key is used only after
// a check (see MirrorDir and TreeDir), and none is made any more.
func oldRepoKey(repo string) string {
	name, hash := keyParts(repo)
	return name + "-" + hash[:oldKeyHexLen]
}

// keyParts returns the readable part of repo's key and its URL's SHA-256. cg
// prints store paths, so when the last segment could carry a URL's userinfo (an
// '@') or a remote helper's address (a '::', when the address has no '/'), the
// readable part is taken from the value with its credentials hidden
// (gitx.RedactRepo) instead. Every other value keeps the readable part it always
// had, so an older cg's mirrors and trees are still found.
func keyParts(repo string) (name, hash string) {
	sum := sha256.Sum256([]byte(repo))
	base := lastSegment(repo)
	if strings.Contains(base, "@") || strings.Contains(base, "::") {
		base = lastSegment(gitx.RedactRepo(repo))
	}
	var b strings.Builder
	for _, r := range strings.ToLower(base) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteRune('-')
		}
	}
	name = strings.Trim(b.String(), "-")
	if name == "" {
		name = "repo"
	}
	return name, hex.EncodeToString(sum[:])
}

// lastSegment is a repo value's last path segment, without a ".git" suffix.
func lastSegment(repo string) string {
	return strings.TrimSuffix(path.Base(strings.TrimRight(filepath.ToSlash(repo), "/")), ".git")
}

// MirrorDir is the bare mirror of repo: the one an older cg made, when that is
// there, belongs to repo and has no newer one beside it, else the one under
// repo's key, whether it exists yet or not.
func MirrorDir(repo gitx.Repo) string {
	dir := mirrorPath(repoKey(repo.Raw()))
	if dirExists(dir) {
		return dir
	}
	if old := mirrorPath(oldRepoKey(repo.Raw())); mirrorOf(old, repo) {
		return old
	}
	return dir
}

// TreeDir is the exported tree of repo at commit: the one an older cg made, when
// that is there, belongs to repo and has no newer one beside it, else the one
// under repo's key, whether it exists yet or not. commit must satisfy
// ValidCommit.
func TreeDir(repo gitx.Repo, commit string) string {
	dir := treePath(repoKey(repo.Raw()), commit)
	if dirExists(dir) {
		return dir
	}
	if old := treePath(oldRepoKey(repo.Raw()), commit); dirExists(old) && oldTreeOf(repo, commit) {
		return old
	}
	return dir
}

func mirrorPath(key string) string {
	return filepath.Join(ExtensionsDir(), "mirrors", key+".git")
}

func treePath(key, commit string) string {
	return filepath.Join(ExtensionsDir(), "trees", key+"@"+commit)
}

// mirrorOf reports whether dir is a mirror made for exactly repo, and one git can
// use: the one URL it records is repo's.
func mirrorOf(dir string, repo gitx.Repo) bool {
	if !dirExists(dir) {
		return false
	}
	// The mirror's own settings, not the user's. RunBareRaw fails when
	// git can't use dir: a damaged mirror, or another user's.
	out, err := gitx.RunBareRaw(context.Background(), dir, "config", "--local", "--null", "--get-all", "remote.origin.url")
	return err == nil && string(out) == repo.Raw()+"\x00"
}

// checkedOldTrees holds oldTreeOf's answers.
var checkedOldTrees sync.Map

// oldTreeOf reports whether the tree an older cg exported for repo's old key at
// commit belongs to repo. A tree doesn't record its repo, but it was exported
// from the mirror with the same key: that one must be repo's and hold commit.
//
// The answer stays the same for the whole run, also when an older cg fetches the
// commit meanwhile: cg init compares the paths it gets before and after fetching.
func oldTreeOf(repo gitx.Repo, commit string) bool {
	mirror := mirrorPath(oldRepoKey(repo.Raw()))
	key := [3]string{mirror, repo.Raw(), commit}
	if known, ok := checkedOldTrees.Load(key); ok {
		return known == true
	}
	belongs := mirrorOf(mirror, repo)
	if belongs {
		_, err := gitx.RunBare(context.Background(), mirror, nil, "cat-file", "-e", commit+"^{commit}")
		belongs = err == nil
	}
	known, _ := checkedOldTrees.LoadOrStore(key, belongs)
	return known == true
}

// SourceRoot is the root of the extension source a workspace entry reads: the
// tree at its recorded commit, or the legacy clone for an entry that predates
// the store. The manifest is at <SourceRoot>/<ref.Path>.
//
// It is "" for an entry whose name isn't a valid name (ValidName): no path is
// built from it, and callers treat "" as no source.
func SourceRoot(ref *workspace.ExtensionRef) string {
	if !ValidName(ref.Name) {
		return ""
	}
	if ValidCommit(ref.Commit) {
		return TreeDir(ref.Repo, ref.Commit)
	}
	return CloneDir(ref.InstalledAs())
}

// EnsureMirror makes sure repo's mirror exists, creating it, and is up to date
// when fetch is true. It returns the mirror's path. A mirror an older cg made is
// only read, never fetched into: it may be damaged in a way neither git's check
// nor a fetch shows. So with fetch, repo gets a new one beside it.
//
// The mirror holds only branches and tags. A full mirror clone would also copy
// refs such as GitHub's refs/pull/*, which carry commits from unmerged forks:
// a commit recorded in a pulled .cg.json could then select fork code under a
// trusted repo URL.
//
// git's errors quote the repo's URL, so every error is returned with its
// credentials hidden (gitx.Repo.RedactErr).
func EnsureMirror(ctx context.Context, repo gitx.Repo, fetch bool) (string, error) {
	dir, err := ensureMirror(ctx, repo, fetch)
	return dir, repo.RedactErr(err)
}

func ensureMirror(ctx context.Context, repo gitx.Repo, fetch bool) (string, error) {
	own := mirrorPath(repoKey(repo.Raw()))
	if dirExists(own) {
		if fetch {
			if err := fetchMirror(ctx, own); err != nil {
				return "", err
			}
		}
		return own, nil
	}
	if old := MirrorDir(repo); !fetch && dirExists(old) {
		return old, nil
	}
	return newMirror(ctx, repo, own)
}

// newMirror makes repo's mirror at dir and fetches into it. Nothing is left at
// dir when that fails.
func newMirror(ctx context.Context, repo gitx.Repo, dir string) (string, error) {
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil { //nolint:gosec // user config dir
		return "", err
	}
	staging, err := os.MkdirTemp(parent, ".staging-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(staging) }() // no-op once renamed
	if err := gitx.InitBare(ctx, staging); err != nil {
		return "", err
	}
	const config = "config"
	for _, args := range [][]string{
		{config, "remote.origin.url", repo.Raw()},
		{config, "remote.origin.fetch", "+refs/heads/*:refs/heads/*"},
		{config, "--add", "remote.origin.fetch", "+refs/tags/*:refs/tags/*"},
	} {
		if _, err := gitx.RunBare(ctx, staging, nil, args...); err != nil {
			return "", err
		}
	}
	if err := fetchMirror(ctx, staging); err != nil {
		return "", err
	}
	if err := os.Rename(staging, dir); err != nil {
		// A concurrent install created it first; use theirs.
		if dirExists(dir) {
			return dir, nil
		}
		return "", err
	}
	return dir, nil
}

// fetchMirror fetches the mirror's branches and tags, pruning deleted ones, and
// points its HEAD at the remote's default branch, so "" keeps resolving to the
// default branch after an upstream rename.
func fetchMirror(ctx context.Context, dir string) error {
	if _, err := gitx.RunBare(ctx, dir, nil, "fetch", "--quiet", "--prune", "origin"); err != nil {
		return err
	}
	out, err := gitx.RunBare(ctx, dir, nil, "ls-remote", "--symref", "origin", "HEAD")
	if err != nil {
		return nil // HEAD is a convenience; the fetch itself succeeded
	}
	for _, line := range strings.Split(out, "\n") {
		if rest, ok := strings.CutPrefix(line, "ref: "); ok {
			if target, _, ok := strings.Cut(rest, "\t"); ok && strings.HasPrefix(target, "refs/heads/") {
				_, _ = gitx.RunBare(ctx, dir, nil, "symbolic-ref", "HEAD", target)
			}
			break
		}
	}
	return nil
}

// ResolveCommit resolves ref (a tag, branch or commit; "" means the default
// branch) to a full commit in the mirror.
func ResolveCommit(ctx context.Context, mirror, ref string) (string, error) {
	if ref == "" {
		ref = "HEAD"
	}
	out, err := gitx.RunBare(ctx, mirror, nil, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	if err != nil || !ValidCommit(out) {
		return "", fmt.Errorf("ref %q not found", ref)
	}
	if !Reachable(ctx, mirror, out) {
		return "", fmt.Errorf("commit %s is not on any branch or tag", out[:12])
	}
	return out, nil
}

// Reachable reports whether commit is on a branch or tag of the mirror. Only
// such commits are installed: a commit the mirror still holds after upstream
// dropped it (a force push, a deleted branch) is no longer published code.
func Reachable(ctx context.Context, mirror, commit string) bool {
	out, err := gitx.RunBare(ctx, mirror, nil, "for-each-ref", "--count=1", "--format=%(refname)", "--contains", commit, "refs/heads", "refs/tags")
	return err == nil && out != ""
}

// HasCommit reports whether the mirror holds commit.
func HasCommit(ctx context.Context, mirror, commit string) bool {
	_, err := gitx.RunBare(ctx, mirror, nil, "cat-file", "-e", commit+"^{commit}")
	return err == nil
}

// EnsureTree exports repo at commit into the store, unless it is there already,
// and returns the tree's path. The tree is checked out into a staging directory
// through a private index, then renamed into place, so a reader never sees a
// partial tree and the mirror is left untouched.
func EnsureTree(ctx context.Context, repo gitx.Repo, mirror, commit string) (string, error) {
	dir, _, err := ExportTree(ctx, repo, mirror, commit)
	return dir, err
}

// ExportTree is EnsureTree that also reports whether this call created the
// tree: false when it was there, or another cg run put it there meanwhile.
func ExportTree(ctx context.Context, repo gitx.Repo, mirror, commit string) (dir string, created bool, err error) {
	if !ValidCommit(commit) {
		return "", false, fmt.Errorf("invalid commit %q", commit)
	}
	dir = TreeDir(repo, commit)
	if _, err := os.Stat(dir); err == nil {
		return dir, false, nil
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil { //nolint:gosec // user config dir
		return "", false, err
	}
	staging, err := os.MkdirTemp(parent, ".staging-")
	if err != nil {
		return "", false, err
	}
	defer func() { _ = os.RemoveAll(staging) }() // no-op once renamed
	// A private index beside the staging dir, so the tree can hold any file
	// name and concurrent exports never share an index.
	index := staging + ".index"
	defer func() { _ = os.Remove(index) }()
	env := []string{"GIT_INDEX_FILE=" + index}
	if _, err := gitx.RunBare(ctx, mirror, env, "read-tree", commit); err != nil {
		return "", false, err
	}
	// The tree holds the repo's own bytes on every machine: the user's
	// core.autocrlf (on by default with Git for Windows) would otherwise write
	// CRLF, which breaks shell scripts and makes the tree differ per machine.
	// The extension's own .gitattributes still apply.
	if _, err := gitx.RunBare(ctx, mirror, env, "-c", "core.autocrlf=false", "-c", "core.eol=lf",
		"--work-tree="+staging, "checkout-index", "--all"); err != nil {
		return "", false, err
	}
	if err := os.Rename(staging, dir); err != nil {
		if _, serr := os.Stat(dir); serr == nil {
			return dir, false, nil // a concurrent install exported it first
		}
		return "", false, err
	}
	return dir, true, nil
}

// FetchTree returns the tree of repo at commit, creating the mirror and
// fetching only when the commit is not available locally, or can't be exported
// from an older cg's mirror.
func FetchTree(ctx context.Context, repo gitx.Repo, commit string) (string, error) {
	if !ValidCommit(commit) {
		return "", fmt.Errorf("invalid commit %q", commit)
	}
	if dir := TreeDir(repo, commit); dirExists(dir) {
		return dir, nil
	}
	mirror, err := EnsureMirror(ctx, repo, false)
	if err != nil {
		return "", err
	}
	var oldErr error
	if HasCommit(ctx, mirror, commit) && Reachable(ctx, mirror, commit) {
		tree, err := EnsureTree(ctx, repo, mirror, commit)
		if err == nil || mirror == mirrorPath(repoKey(repo.Raw())) {
			return tree, err
		}
		// Most likely a damaged file in an older cg's mirror: get it from the remote.
		oldErr = err
	}
	if mirror, err = EnsureMirror(ctx, repo, true); err != nil { // may be another one
		if oldErr != nil {
			err = repo.RedactErr(fmt.Errorf("%w (needed because the copy on this machine can't be used: %w)", err, oldErr))
		}
		return "", err
	}
	if !HasCommit(ctx, mirror, commit) || !Reachable(ctx, mirror, commit) {
		return "", errors.New("commit " + commit[:12] + " is not on any branch or tag of " + session.Neutralise(repo.String()))
	}
	return EnsureTree(ctx, repo, mirror, commit)
}

func dirExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

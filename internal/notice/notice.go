// Package notice keeps the notice about a commit that cg made to a workspace in the
// background, until a session start shows it.
package notice

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/jsonx"
	"github.com/mnemcik/consigliere/internal/nofollow"
	"github.com/mnemcik/consigliere/internal/worktree"
)

// Record is a notice. It is shown once the main checkout has Commit.
type Record struct {
	Commit string `json:"commit"` // its full hash
	User   string `json:"user"`   // for the user
	Claude string `json:"claude"` // for Claude
	// What the texts name, for a notice that replaces this one before it was shown:
	// the sections of CLAUDE.md that changed, and the full hashes of the commits,
	// the newest first.
	Sections []string `json:"sections,omitempty"`
	Commits  []string `json:"commits,omitempty"`
}

// file is in the git folder that all worktrees of the repository share.
const file = "cg-notice.json"

const maxBytes = 64 << 10

var fullHash = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// Write keeps r for the next session start of the repository dir is in. It replaces
// the record before it, shown or not. As for a hook, the environment must name no
// repository (gitx.ClearRepoLocation).
func Write(ctx context.Context, dir string, r *Record) error {
	if _, err := encode(r); err != nil {
		return err
	}
	return Replace(ctx, dir, func(*Record) *Record { return r })
}

// Replace is Write for a record that depends on the one it replaces: next gets
// that one, or nil when there is none. No other process reads or writes the record
// in between.
func Replace(ctx context.Context, dir string, next func(unshown *Record) *Record) error {
	dir, err := filepath.EvalSymlinks(dir) // see Take
	if err != nil {
		return err
	}
	if !gitx.FoundByDotGit(ctx, dir) {
		return errors.New("no repository with a .git here, so Take would read no notice")
	}
	common, err := gitx.OwnCommonDir(ctx, dir)
	if err != nil {
		return err
	}
	// Take reads HEAD in the folder beside the shared git folder. In a submodule, or with
	// --separate-git-dir, that isn't this repository, so no start would show the notice.
	root, err := gitx.CommonRoot(ctx, dir)
	if err != nil {
		return err
	}
	beside, err := gitx.OwnCommonDir(ctx, root)
	if err != nil || !sameFolder(beside, common) {
		return errors.New("the main checkout isn't beside its git folder, so Take would show no notice")
	}
	release, err := worktree.AcquireNoticeLock(ctx, common)
	if err != nil {
		return err
	}
	defer release()
	data, err := encode(next(read(common)))
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(common, file+".tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(common, file))
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

func encode(r *Record) ([]byte, error) {
	if !fullHash.MatchString(r.Commit) {
		return nil, errors.New("a notice needs the full hash of its commit")
	}
	if r.User == "" {
		return nil, errors.New("a notice needs a text for the user")
	}
	data, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes {
		return nil, errors.New("the notice is too long")
	}
	return data, nil
}

func sameFolder(a, b string) bool {
	ai, errA := os.Stat(a)
	bi, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ai, bi)
}

// Take returns the record of the repository dir is in and deletes it, once the
// commit that is checked out in the main checkout is the record's or comes after it.
// Else it returns nil, also when the record can't be deleted: it would be shown at
// every start. When ctx ends first, the record stays. It doesn't wait for another process
// that reads or writes the record.
func Take(ctx context.Context, dir string) *Record {
	// Through a link to a subfolder, git's relative path of the shared git folder
	// leads somewhere else.
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil
	}
	common, err := gitx.OwnCommonDir(ctx, dir)
	if err != nil {
		return nil // in no git repository
	}
	if _, err := os.Lstat(filepath.Join(common, file)); err != nil {
		return nil // the usual case, without a lock file left behind
	}
	if !gitx.FoundByDotGit(ctx, dir) {
		return nil // files that a cloned repository tracks can look like a git folder
	}
	release, err := worktree.TryLockNotice(common)
	if err != nil {
		return nil
	}
	defer release()
	r := read(common)
	if r == nil {
		return nil
	}
	root, err := gitx.CommonRoot(ctx, dir)
	if err != nil {
		return nil
	}
	head, err := gitx.RevParse(ctx, root, "HEAD")
	if err != nil {
		return nil
	}
	// As gitx.IsAncestor, but in a partial clone git doesn't ask the remote for a commit
	// that was dropped. git before 2.45 may not know this setting; ctx ends it then.
	if _, err := gitx.HistoryEnv(ctx, root, []string{"GIT_NO_LAZY_FETCH=1"}, "merge-base", "--is-ancestor", r.Commit, head); err != nil {
		return nil
	}
	if os.Remove(filepath.Join(common, file)) != nil {
		return nil
	}
	return r
}

func read(common string) *Record {
	f, err := nofollow.OpenUnder(common, file)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(data) > maxBytes {
		return nil
	}
	var r Record
	if jsonx.Unmarshal(data, &r) != nil || !fullHash.MatchString(r.Commit) || r.User == "" {
		return nil
	}
	r.Commits = slices.DeleteFunc(r.Commits, func(c string) bool { return !fullHash.MatchString(c) })
	return &r
}

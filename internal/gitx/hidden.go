package gitx

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// HiddenEdits returns the tracked files of the worktree whose top level is dir that
// were changed on disk without git status saying so, because they are marked
// skip-worktree or assume-unchanged (git update-index; core.ignoreStat marks every
// file git checks out). Paths are relative to dir with `/` separators.
//
// A marked file that isn't on disk, as in a sparse checkout, has no edit to lose and
// isn't returned. Submodules aren't either: WorktreeIgnored reports those.
//
// git compares the files itself, through an index of their own that has the same
// entries without the marks. The worktree, its index and its marks stay as they are.
func HiddenEdits(ctx context.Context, dir string) ([]string, error) {
	index, err := runLocated(ctx, dir, "-c", "core.fsmonitor=false", "ls-files", "-v", "--stage", "-z")
	if err != nil {
		return nil, err
	}
	var marked bytes.Buffer // as update-index --index-info reads them
	for _, rec := range bytes.Split(index, []byte{0}) {
		// "<tag> <mode> <id> <stage>\t<path>"; the tag is S for skip-worktree and
		// in lower case for assume-unchanged.
		if len(rec) < 2 || rec[0] != 'S' && (rec[0] < 'a' || rec[0] > 'z') {
			continue
		}
		entry := rec[2:]
		_, name, found := bytes.Cut(entry, []byte{'\t'})
		if !found || bytes.HasPrefix(entry, []byte("160000 ")) {
			continue
		}
		_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(string(name))))
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
			continue
		}
		if err != nil {
			return nil, err // git would skip a file it can't look at
		}
		marked.Write(entry)
		marked.WriteByte(0)
	}
	if marked.Len() == 0 {
		return nil, nil
	}

	tmp, err := os.MkdirTemp("", "cg-index-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	env, err := locatedEnv(ctx)
	if err != nil {
		return nil, err
	}
	env = append(env, "GIT_INDEX_FILE="+filepath.Join(tmp, "index"))
	git := func(args ...string) ([]byte, error) {
		// Settings that would mark the entries again, write outside tmp, start a
		// program or a hook, or leave out an entry without an error (the protect
		// ones and ignoreCase; see TreeIndex).
		all := append([]string{"--no-optional-locks",
			"-c", "core.ignoreStat=false", "-c", "core.splitIndex=false", "-c", "core.fsmonitor=false",
			"-c", "core.untrackedCache=false", "-c", "core.sparseCheckout=false", "-c", "index.sparse=false",
			"-c", "core.ignoreCase=false", "-c", "core.protectNTFS=false", "-c", "core.protectHFS=false",
			"-c", "core.hooksPath=" + filepath.Join(tmp, "no-hooks"),
			// Without this, git diff names files that differ only in their timestamps.
			"-c", "diff.autoRefreshIndex=true"}, args...)
		cmd := newCommand(ctx, dir, env, false, all)
		cmd.Stdin = &marked
		return runRaw(cmd, all)
	}
	if _, err := git("update-index", "-z", "--index-info"); err != nil {
		return nil, err
	}
	out, err := git("diff", "--name-only", "--no-renames", "--no-relative", "--no-ext-diff", "-z")
	if err != nil || len(out) == 0 {
		return nil, err
	}
	return strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00"), nil
}

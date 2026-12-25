package gitx

import (
	"bytes"
	"context"
	"crypto/sha1" //nolint:gosec // git's own name for the content
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/mnemcik/consigliere/internal/nofollow"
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
// entries without the marks. It is deleted when the function returns. The worktree, its
// index and its marks stay as they are, and git 2.45 or later fetches nothing into a
// partial clone. As in any git status, git may run the clean filters the attributes name.
//
// A file with exactly the bytes git has for it is no edit either, also when the filters
// or line endings would now make something else of them.
//
// A file that checkout itself writes in another form than git would store, such as one
// with mixed line endings under eol=crlf, counts as edited, as it does in git status.
//
// One case isn't found: an empty file added with git add -N and then marked.
func HiddenEdits(ctx context.Context, dir string) ([]string, error) {
	index, err := runLocated(ctx, dir, "-c", "core.fsmonitor=false", "ls-files", "-v", "--stage", "-z")
	if err != nil {
		return nil, err
	}
	var attributes []string       // the folders with a .gitattributes
	var ids bytes.Buffer          // the ids of those files, one on a line
	var entries bytes.Buffer      // as update-index --index-info reads them
	marked := map[string]string{} // the ids of the marked files on disk
	for _, rec := range bytes.Split(index, []byte{0}) {
		// "<tag> <mode> <id> <stage>\t<path>"; the tag is S for skip-worktree and
		// in lower case for assume-unchanged.
		meta, name, found := strings.Cut(string(rec), "\t")
		if !found || len(meta) < 2 {
			continue
		}
		if tag := meta[0]; (tag == 'S' || tag >= 'a' && tag <= 'z') && !strings.HasPrefix(meta[2:], "160000 ") {
			there, err := onDisk(filepath.Join(dir, filepath.FromSlash(name)))
			if err != nil {
				return nil, err // git would skip a file it can't look at
			}
			if _, rest, _ := strings.Cut(meta[2:], " "); there {
				marked[name], _, _ = strings.Cut(rest, " ")
			}
		}
		// git reads the attributes of a folder from the index when their file isn't
		// on disk, and they decide how it compares the files there.
		if marked[name] != "" || path.Base(name) == ".gitattributes" {
			entries.WriteString(meta[2:] + "\t" + name + "\x00")
		}
		if f := strings.Fields(meta); path.Base(name) == ".gitattributes" && len(f) == 4 {
			attributes = append(attributes, path.Dir(name))
			ids.WriteString(f[2] + "\n")
		}
	}
	if len(marked) == 0 {
		return nil, nil
	}

	tmp, err := os.MkdirTemp("", "cg-index-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	if tmp, err = filepath.Abs(tmp); err != nil { // git runs in dir
		return nil, err
	}
	env, err := locatedEnv(ctx)
	if err != nil {
		return nil, err
	}
	// In a partial clone, git would fetch content it wants for line endings or attributes
	// and doesn't have. git before 2.45 may not know this setting.
	env = append(env, "GIT_INDEX_FILE="+filepath.Join(tmp, "index"), "GIT_NO_LAZY_FETCH=1")
	git := func(stdin io.Reader, args ...string) ([]byte, error) {
		// Settings that would mark the entries again, write outside tmp, start the
		// file monitor or a hook from the hooks folder, or leave out an entry
		// without an error (the protect ones; see TreeIndex).
		all := append([]string{"--no-optional-locks",
			"-c", "core.ignoreStat=false", "-c", "core.splitIndex=false", "-c", "core.fsmonitor=false",
			"-c", "core.untrackedCache=false", "-c", "index.sparse=false",
			"-c", "core.protectNTFS=false", "-c", "core.protectHFS=false",
			"-c", "core.hooksPath=" + filepath.Join(tmp, "no-hooks")}, args...)
		cmd := newCommand(ctx, dir, env, false, all)
		cmd.Stdin = stdin
		return runRaw(cmd, all)
	}
	if _, err := git(&entries, "-c", "core.ignoreCase=false", "update-index", "-z", "--index-info"); err != nil {
		return nil, err
	}
	// This compares the files by the ids of their content. git diff would do so too,
	// but then load what it has for a changed file, and in a partial clone fetch it.
	if _, err := git(nil, "update-index", "-q", "--unmerged", "--refresh"); err != nil {
		return nil, err
	}
	out, err := git(nil, "diff-files", "--raw", "--no-renames", "--no-relative", "--no-ext-diff",
		"-O/dev/null", "-z") // no diff.orderFile, which can name a missing file
	if err != nil {
		return nil, err
	}
	var edited []string
	// ":<old mode> <new mode> <old id> <new id> <status>", then the path.
	for recs := strings.Split(string(out), "\x00"); len(recs) >= 2; recs = recs[2:] {
		name, id := recs[1], marked[recs[1]]
		if id == "" {
			continue // attributes that aren't marked
		}
		change := strings.Fields(strings.TrimPrefix(recs[0], ":"))
		if len(change) == 5 && change[4] == "M" && change[0] == change[1] && strings.HasPrefix(change[0], "100") &&
			hasContent(filepath.Join(dir, filepath.FromSlash(name)), id) {
			continue
		}
		edited = append(edited, name)
	}

	// git compares without attributes it has nowhere, and says nothing. An edit in the
	// line endings can then look like none, so below such a folder only a file with
	// exactly git's bytes has no edit.
	if len(attributes) == 0 {
		return edited, nil
	}
	if out, err = git(&ids, "cat-file", "--batch-check"); err != nil {
		return nil, err
	}
	answers := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(answers) != len(attributes) {
		return nil, fmt.Errorf("git cat-file: %d answers for %d files", len(answers), len(attributes))
	}
	for i, folder := range attributes {
		if !strings.HasSuffix(strings.TrimSpace(answers[i]), " missing") {
			continue
		}
		for name, id := range marked {
			if folder != "." && !strings.HasPrefix(name, folder+"/") || slices.Contains(edited, name) {
				continue
			}
			p := filepath.Join(dir, filepath.FromSlash(name))
			// Attributes have no say in links.
			if info, err := os.Lstat(p); err == nil && info.Mode()&fs.ModeSymlink != 0 || hasContent(p, id) {
				continue
			}
			edited = append(edited, name)
		}
	}
	slices.Sort(edited)
	return edited, nil
}

// hasContent is HasContent for a caller to whom a file it can't read has not that
// content.
func hasContent(p, id string) bool {
	same, err := HasContent(p, id)
	return same && err == nil
}

// HasContent reports whether the regular file at p has exactly the bytes of the
// blob id. It starts no git process.
func HasContent(p, id string) (bool, error) {
	f, err := nofollow.Open(p)
	if err != nil {
		return false, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return false, err
	}
	sum := sha1.New() //nolint:gosec // git's own name for the content
	if len(id) == sha256.Size*2 {
		sum = sha256.New()
	}
	_, _ = fmt.Fprintf(sum, "blob %d\x00", info.Size())
	if _, err := io.Copy(sum, f); err != nil {
		return false, err
	}
	return hex.EncodeToString(sum.Sum(nil)) == id, nil
}

// onDisk reports whether something is at p. A name the disk can't have is not there.
func onDisk(p string) (bool, error) {
	_, err := os.Lstat(p)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, syscall.ENOTDIR), errors.Is(err, syscall.ELOOP):
		return false, nil
	case errors.Is(err, syscall.ENAMETOOLONG) && len(p) < shortestPathMax:
		return false, nil // so one name in it is too long
	case filepathFoldsOnWindows() && errors.Is(err, errInvalidName):
		return false, nil
	}
	return false, err
}

const (
	// shortestPathMax is the lowest limit for a whole path here, that of macOS.
	shortestPathMax = 1024
	// errInvalidName is Windows' ERROR_INVALID_NAME, for example for a "?".
	errInvalidName = syscall.Errno(123)
)

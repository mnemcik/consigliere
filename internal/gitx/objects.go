package gitx

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// TreeEntry is a file, link or submodule in a commit's tree.
type TreeEntry struct {
	Mode string // "100644", "100755", "120000" (a link) or "160000" (a submodule)
	ID   string
	Path string
}

// Regular reports whether the entry is a regular file.
func (e *TreeEntry) Regular() bool { return strings.HasPrefix(e.Mode, "100") }

// ListTree returns every file, link and submodule in rev's tree, by its path
// from the top of the repository.
func ListTree(ctx context.Context, dir, rev string) ([]TreeEntry, error) {
	out, err := RunRaw(ctx, dir, "ls-tree", "-r", "-z", "--full-tree", "--end-of-options", rev)
	if err != nil {
		return nil, err
	}
	var list []TreeEntry
	for _, line := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if line == "" {
			continue
		}
		meta, path, ok := strings.Cut(line, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 {
			return nil, errors.New("git ls-tree printed a line of an unknown form")
		}
		list = append(list, TreeEntry{Mode: f[0], ID: f[2], Path: path})
	}
	return list, nil
}

// ReadBlobs calls read with the size and content of each blob, in the order of
// ids. What read leaves unread is skipped. An error from read ends it.
func ReadBlobs(ctx context.Context, dir string, ids []string, read func(i int, size int64, r io.Reader) error) error {
	if len(ids) == 0 {
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // ends git when read fails
	args := []string{"cat-file", "--batch"}
	cmd := newCommand(ctx, dir, nil, true, args) // it can fetch in a partial clone
	cmd.Stdin = strings.NewReader(strings.Join(ids, "\n") + "\n")
	var errb bytes.Buffer
	cmd.Stderr = &errb
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	err = readBatch(bufio.NewReaderSize(pipe, 64<<10), ids, read)
	if err != nil {
		cancel()
		_ = cmd.Wait()
		return err
	}
	if err := cmd.Wait(); err != nil {
		return runError(args, err, errb.String())
	}
	return nil
}

func readBatch(r *bufio.Reader, ids []string, read func(int, int64, io.Reader) error) error {
	for i, id := range ids {
		head, err := r.ReadString('\n')
		if err != nil {
			return fmt.Errorf("git cat-file ended before object %s: %w", id, err)
		}
		f := strings.Fields(head)
		if len(f) != 3 || f[1] != "blob" {
			return fmt.Errorf("git can't read the file with object id %s", id)
		}
		size, err := strconv.ParseInt(f[2], 10, 64)
		if err != nil {
			return err
		}
		body := io.LimitReader(r, size)
		if err := read(i, size, body); err != nil {
			return err
		}
		if _, err := io.Copy(io.Discard, body); err != nil {
			return err
		}
		if _, err := r.Discard(1); err != nil {
			return err
		}
	}
	return nil
}

// WriteBlobs stores each content as a blob, and returns the ids. tmp is a
// folder for the files git reads them from.
func WriteBlobs(ctx context.Context, dir, tmp string, contents [][]byte) ([]string, error) {
	if len(contents) == 0 {
		return nil, nil
	}
	var list strings.Builder
	for i, c := range contents {
		p := filepath.Join(tmp, "blob"+strconv.Itoa(i))
		if err := os.WriteFile(p, c, 0o600); err != nil {
			return nil, err
		}
		list.WriteString(p + "\n")
	}
	out, err := RunInput(ctx, dir, strings.NewReader(list.String()), "hash-object", "-w", "--no-filters", "--stdin-paths")
	if err != nil {
		return nil, err
	}
	ids := strings.Fields(string(out))
	if len(ids) != len(contents) {
		return nil, fmt.Errorf("git hash-object gave %d ids for %d files", len(ids), len(contents))
	}
	return ids, nil
}

// EditTree returns the tree that the one of rev, a commit's full id, becomes
// when the paths in remove are taken out and the entries in add put in. index
// is the path of a file that doesn't exist yet, for an index of its own: no
// checkout is involved.
func EditTree(ctx context.Context, dir, index, rev string, remove []string, add []TreeEntry) (string, error) {
	// The user's settings for a checkout's index have no use here, and
	// core.ignoreCase could take two entries for one. The two protect settings
	// make git leave out, without an error, a path that Windows or macOS can't
	// check out; none is checked out here.
	set := []string{"-c", "core.ignoreCase=false", "-c", "core.splitIndex=false", "-c", "core.fsmonitor=false",
		"-c", "core.untrackedCache=false", "-c", "index.sparse=false", "-c", "core.sparseCheckout=false",
		"-c", "core.protectNTFS=false", "-c", "core.protectHFS=false"}
	run := func(in string, args ...string) (string, error) {
		args = append(append([]string(nil), set...), args...)
		cmd := newCommand(ctx, dir, append(os.Environ(), "GIT_INDEX_FILE="+index), false, args)
		cmd.Stdin = strings.NewReader(in)
		out, err := runRaw(cmd, args)
		var exit *exec.ExitError
		switch {
		case ctx.Err() != nil:
			err = ctx.Err()
		case errors.As(err, &exit): // git's own text can have paths of the tree in it
			err = fmt.Errorf("git couldn't make the new tree: git %s failed (%w)", args[len(set)], exit)
		}
		return strings.TrimSpace(string(out)), err
	}
	if _, err := run("", "read-tree", "--end-of-options", rev); err != nil {
		return "", err
	}
	var b strings.Builder
	for _, p := range remove {
		b.WriteString("0 " + strings.Repeat("0", len(rev)) + "\t" + p + "\x00")
	}
	for i := range add {
		b.WriteString(add[i].Mode + " " + add[i].ID + "\t" + add[i].Path + "\x00")
	}
	if _, err := run(b.String(), "update-index", "-z", "--index-info"); err != nil {
		return "", err
	}
	return run("", "write-tree")
}

// CommitTree makes a commit of tree on parent, by the user git is configured
// for and signed when git is set to sign commits. No hook runs.
func CommitTree(ctx context.Context, dir, tree, parent, message string) (string, error) {
	args := []string{"commit-tree", "-p", parent}
	// Unlike git commit, commit-tree doesn't read commit.gpgSign.
	if sign, err := Run(ctx, dir, "config", "--type=bool", "--get", "commit.gpgSign"); err == nil && sign == "true" {
		args = append(args, "-S")
	}
	out, err := RunInput(ctx, dir, strings.NewReader(message), append(args, tree)...)
	return strings.TrimSpace(string(out)), err
}

package gitx

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// IgnoredFiles is what git ignores in one worktree (WorktreeIgnored).
type IgnoredFiles struct {
	// Paths are relative to the worktree's top level with `/` separators, a
	// directory with a trailing one. A directory with no tracked file and no
	// untracked file that isn't ignored is one path, the topmost such directory.
	// A .git entry below the top level is one too: git never reports it.
	Paths []string
	// Submodule, when not empty, says which submodule files Paths can't include:
	// git lists no ignored files inside a submodule.
	Submodule string
	// Uncommitted holds the paths git status reports without ignoring them.
	Uncommitted []string
}

// WorktreeIgnored lists the ignored files of the worktree whose top level is dir.
// It takes no lock and writes nothing, also not git's index. It reads the same git
// settings as StatusPorcelain and WorktreeRemove, also those in the environment, so
// that no file is ignored for one of them and not for another.
//
// git status alone names a directory only when a rule matches the directory. For a
// cache that carries its own .gitignore with "*", it lists the contents instead.
// Nor does it fail for a directory it can't read, or name a .git entry below the top
// level, so WorktreeIgnored looks for both itself.
func WorktreeIgnored(ctx context.Context, dir string) (IgnoredFiles, error) {
	var res IgnoredFiles
	// Without a working .git file of its own, a worktree inside another
	// repository would get that repository's answers.
	top, err := runLocated(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return res, err
	}
	if same, err := sameFile(OSPath(strings.TrimRight(string(top), "\r\n")), dir); err != nil || !same {
		return res, fmt.Errorf("%s is not the top level of a git worktree", dir)
	}
	index, err := runLocated(ctx, dir, "-c", "core.fsmonitor=false", "ls-files", "--stage", "-z")
	if err != nil {
		return res, err
	}
	status, err := runLocated(ctx, dir, "--no-optional-locks", "-c", "core.fsmonitor=false", "status", "--porcelain=v1", "-z",
		"--ignored=matching", "--untracked-files=all", "--ignore-submodules=all")
	if err != nil {
		return res, err
	}

	occupied := map[string]bool{} // the directories holding a file git doesn't ignore
	known := map[string]bool{}    // the directories git answers for as a whole
	for _, rec := range bytes.Split(index, []byte{0}) {
		meta, name, found := strings.Cut(string(rec), "\t")
		if !found {
			continue
		}
		occupy(occupied, name)
		if !strings.HasPrefix(meta, "160000 ") {
			continue
		}
		known[diskName(name)] = true
		if res.Submodule == "" && holdsFiles(filepath.Join(dir, filepath.FromSlash(name))) {
			res.Submodule = "submodule " + name + " has files"
		}
	}
	if res.Submodule == "" {
		own, err := runLocated(ctx, dir, "rev-parse", "--absolute-git-dir")
		if err != nil {
			return res, err
		}
		if holdsFiles(filepath.Join(OSPath(strings.TrimRight(string(own), "\r\n")), "modules")) {
			res.Submodule = "it has submodule repositories of its own"
		}
	}
	entries := parseStatusZ(status)
	for i, e := range entries {
		d, isDir := strings.CutSuffix(e.path, "/")
		if isDir {
			known[diskName(d)] = true
		}
		if !e.ignored {
			occupy(occupied, e.path)
			res.Uncommitted = append(res.Uncommitted, e.path)
			// An untracked directory is one with a repository in it. git looks
			// at nothing inside, so all of it counts as one ignored path.
			entries[i].ignored = isDir
		}
	}
	repos, err := nestedGit(dir, "", known)
	if err != nil {
		return res, err
	}
	for _, p := range repos {
		entries = append(entries, statusEntry{path: p, ignored: true})
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if !e.ignored {
			continue
		}
		p := e.path
		for i, c := range p {
			if c == '/' && !occupied[foldPath(p[:i])] {
				p = p[:i+1]
				break
			}
		}
		if !seen[p] {
			seen[p] = true
			res.Paths = append(res.Paths, p)
		}
	}
	return res, nil
}

// nestedGit returns the entries named .git below the directory rel of the worktree
// at root, a directory with a trailing slash. It doesn't look into the known
// directories, and fails when it can't read another one.
func nestedGit(root, rel string, known map[string]bool) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(rel)))
	if rel != "" && errors.Is(err, fs.ErrNotExist) {
		return nil, nil // deleted since its parent was read
	}
	if err != nil {
		return nil, err
	}
	var found []string
	for _, e := range entries {
		p := path.Join(rel, e.Name())
		switch {
		case rel == "" && ownGit(root, e):
		case strings.EqualFold(e.Name(), ".git"):
			if e.IsDir() {
				p += "/"
			}
			found = append(found, p)
		case e.IsDir() && !known[diskName(p)]:
			below, err := nestedGit(root, p, known)
			if err != nil {
				return nil, err
			}
			found = append(found, below...)
		}
	}
	return found, nil
}

// ownGit reports whether e, an entry of the worktree at root, is the worktree's own
// .git. A disk that ignores case may spell it in another way; on one that doesn't, a
// .GIT is something else.
func ownGit(root string, e fs.DirEntry) bool {
	if e.Name() == ".git" {
		return true
	}
	if !strings.EqualFold(e.Name(), ".git") {
		return false
	}
	own, err := os.Lstat(filepath.Join(root, ".git"))
	if err != nil {
		return false
	}
	info, err := e.Info()
	return err == nil && os.SameFile(own, info)
}

// occupy marks every directory above name, and name itself when it is one.
func occupy(dirs map[string]bool, name string) {
	d := path.Dir(name)
	if rest, isDir := strings.CutSuffix(name, "/"); isDir {
		d = rest
	}
	for ; d != "." && d != "/" && !dirs[foldPath(d)]; d = path.Dir(d) {
		dirs[foldPath(d)] = true
	}
}

// foldPath is p as the usual file systems here compare it.
func foldPath(p string) string {
	if !foldsCase {
		return p
	}
	return strings.ToLower(norm.NFC.String(p))
}

// diskName is p in one Unicode encoding on macOS, where git encodes the names it
// prints in another way than the disk may. Unlike foldPath it keeps names apart that
// differ in case: a disk can do so too, and a folder taken for another isn't searched.
func diskName(p string) string {
	if runtime.GOOS != "darwin" {
		return p
	}
	return norm.NFC.String(p)
}

// holdsFiles reports whether dir has an entry. One that can't be read may have.
func holdsFiles(dir string) bool {
	entries, err := os.ReadDir(dir)
	return len(entries) > 0 || err != nil && !errors.Is(err, fs.ErrNotExist)
}

func sameFile(a, b string) (bool, error) {
	ai, err := os.Stat(a)
	if err != nil {
		return false, err
	}
	bi, err := os.Stat(b)
	if err != nil {
		return false, err
	}
	return os.SameFile(ai, bi), nil
}

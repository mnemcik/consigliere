// Package known remembers the workspaces in which a session was started on
// this machine (specs/gh-309-workspace-trust). A session's commands follow the
// agent into another workspace only when it is one of them, so a repository
// cloned from someone else can't give a session its state by carrying a
// .cg.json. The entries are in the user's config folder, where a repository
// can't write. Nothing here runs git.
package known

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/mnemcik/consigliere/internal/jsonx"
	"github.com/mnemcik/consigliere/internal/nofollow"
)

// maxFile is the most that is read of an entry or of a git pointer file: far
// more than a path takes.
const maxFile = 64 << 10

// errNoConfigDir says that there is no config folder to keep entries in.
var errNoConfigDir = errors.New("no config folder: the home folder isn't known, or XDG_CONFIG_HOME isn't an absolute path")

// Place identifies a workspace in all checkouts of its repository.
type Place struct {
	// Dir is the repository's shared git folder, or the workspace's own folder
	// outside git and where the checkout can't be confirmed.
	Dir string `json:"dir"`
	// Path leads from the top of the checkout to the workspace, with "/"; ""
	// when it is the top, or when Dir is the workspace's own folder.
	Path string `json:"path"`
}

// PlaceOf returns the place of the workspace at root. The top of its checkout
// is the nearest folder with a .git of any kind. A .git that is a real folder is
// the shared git folder; a file is followed only when the repository's git
// folder names the checkout back; a link never is, because an unpacked archive
// can bring one that leads to another repository.
func PlaceOf(root string) Place {
	dir := filepath.Clean(root)
	if r, err := filepath.EvalSymlinks(dir); err == nil {
		dir = r
	}
	own := Place{Dir: filepath.ToSlash(dir)}
	for top := dir; ; {
		dotGit := filepath.Join(top, ".git")
		info, err := os.Lstat(dotGit)
		if err == nil {
			common := ""
			switch {
			case nofollow.IsDir(dotGit):
				common = dotGit
			case info.Mode()&fs.ModeSymlink == 0:
				if c := CommonDir(top); c != "" && GitDirIn(top, c) {
					common = c
				}
			}
			rel, rerr := filepath.Rel(top, dir)
			if common == "" || rerr != nil {
				return own
			}
			if rel == "." {
				rel = ""
			}
			return Place{Dir: filepath.ToSlash(common), Path: filepath.ToSlash(rel)}
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return own // it may be a checkout: nothing confirms which
		}
		parent := filepath.Dir(top)
		if parent == top {
			return own
		}
		top = parent
	}
}

// Same reports whether two places are the same workspace.
func (p Place) Same(q Place) bool {
	return p.Path == q.Path && SamePath(filepath.FromSlash(p.Dir), filepath.FromSlash(q.Dir))
}

// Is reports whether a session was started in the workspace at root on this
// machine. An entry that can't be read says nothing.
func Is(root string) bool {
	dir, err := entriesDir()
	if err != nil {
		return false
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) == 0 {
		return false
	}
	place := PlaceOf(root)
	for _, f := range files {
		if filepath.Ext(f.Name()) != ".json" {
			continue
		}
		data, err := readSmall(filepath.Join(dir, f.Name()))
		if err != nil {
			continue
		}
		var p Place
		if jsonx.Unmarshal(data, &p) == nil && filepath.IsAbs(filepath.FromSlash(p.Dir)) && p.Same(place) {
			return true
		}
	}
	return false
}

// Record remembers the workspace at root, unless it is known already. The entry
// gets its name only when it is complete, so sessions that start at the same
// time neither see half of one nor undo each other's.
func Record(root string) error {
	if Is(root) {
		return nil
	}
	dir, err := entriesDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	place := PlaceOf(root)
	data, err := json.MarshalIndent(place, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".new-*") // readable by the user only
	if err != nil {
		return err
	}
	_, werr := tmp.Write(append(data, '\n'))
	if err := errors.Join(werr, tmp.Close()); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	sum := sha256.Sum256([]byte(place.Dir + "\x00" + place.Path))
	if err := os.Rename(tmp.Name(), filepath.Join(dir, hex.EncodeToString(sum[:12])+".json")); err != nil {
		_ = os.Remove(tmp.Name())
		if Is(root) {
			return nil // another session was first (Windows, while it is read)
		}
		return err
	}
	return nil
}

// entriesDir is the folder of the entries. It never falls back to a temporary
// folder or one below the current folder, as cg's other state does: someone
// else could have put entries there.
func entriesDir() (string, error) {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", errNoConfigDir
		}
		base = filepath.Join(home, ".config")
	}
	if !filepath.IsAbs(base) {
		return "", errNoConfigDir
	}
	return filepath.Join(base, "consigliere", "known-workspaces"), nil
}

// readSmall reads the file at path, following a link. A FIFO or a device is
// refused: reading one could wait forever.
func readSmall(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if info.IsDir() || info.Mode()&(fs.ModeNamedPipe|fs.ModeSocket|fs.ModeDevice|fs.ModeCharDevice) != 0 || info.Size() > maxFile {
		return nil, errors.New("it isn't a small regular file")
	}
	f, err := os.Open(path) //nolint:gosec // an entry of cg's own, or a git pointer file that is only compared
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, maxFile))
}

// readPointer returns the path a git pointer file holds, against base when it is
// relative, or "". prefix is what the file starts with.
func readPointer(path, prefix, base string) string {
	data, err := readSmall(path)
	if err != nil {
		return ""
	}
	p, ok := strings.CutPrefix(strings.TrimSpace(string(data)), prefix)
	if p = strings.TrimSpace(p); !ok || p == "" {
		return ""
	}
	p = filepath.FromSlash(p)
	if !filepath.IsAbs(p) {
		p = filepath.Join(base, p)
	}
	return filepath.Clean(p)
}

// CommonDir returns the common git directory of the checkout at dir, read from
// its .git (a directory, or a linked worktree's file and its commondir), or ""
// when that can't be read. It is what the checkout says: GitDirIn confirms it.
func CommonDir(dir string) string {
	dotGit := filepath.Join(dir, ".git")
	info, err := os.Stat(dotGit)
	if err != nil {
		return ""
	}
	if info.IsDir() {
		return dotGit
	}
	gd := readPointer(dotGit, "gitdir:", dir)
	if gd == "" {
		return ""
	}
	return readPointer(filepath.Join(gd, "commondir"), "", gd)
}

// GitDirIn reports whether dir's .git belongs to the repository whose common
// git directory is common: .git is that directory (the main checkout), or a
// file whose "gitdir:" names an entry of its worktrees/ directory whose own
// gitdir file names dir's .git back (a linked worktree). It follows a .git that
// is a link. (A main checkout made with --separate-git-dir never gets here: git
// lists it under the git directory's path, not the checkout's.)
func GitDirIn(dir, common string) bool {
	dotGit := filepath.Join(dir, ".git")
	info, err := os.Stat(dotGit)
	if err != nil {
		return false
	}
	if info.IsDir() {
		return SamePath(dotGit, common)
	}
	gd := readPointer(dotGit, "gitdir:", dir)
	if gd == "" || !SamePath(filepath.Dir(gd), filepath.Join(common, "worktrees")) {
		return false
	}
	back := readPointer(filepath.Join(gd, "gitdir"), "", gd)
	return back != "" && SamePath(back, dotGit)
}

// SamePath reports whether a and b are the same existing file or directory,
// whatever the spelling. Both must be the same file (os.SameFile) and resolve
// (symlinks followed) to the same path compared ignoring case and Unicode
// normalisation (NFC vs NFD names on macOS). The file check catches a
// different directory that happens to share a name on a case-sensitive
// filesystem; the path check catches filesystems whose file IDs aren't unique
// (some network, FUSE and overlay mounts). A path that can't be resolved, or
// two spellings the string check can't equate (a bind mount, a Windows
// junction), match nothing: the callers then fail closed.
func SamePath(a, b string) bool {
	ra, err := filepath.EvalSymlinks(a)
	if err != nil {
		return false
	}
	rb, err := filepath.EvalSymlinks(b)
	if err != nil {
		return false
	}
	if !strings.EqualFold(norm.NFC.String(filepath.Clean(ra)), norm.NFC.String(filepath.Clean(rb))) {
		return false
	}
	ia, err := os.Stat(ra)
	if err != nil {
		return false
	}
	ib, err := os.Stat(rb)
	if err != nil {
		return false
	}
	return os.SameFile(ia, ib)
}

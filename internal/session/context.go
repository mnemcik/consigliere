// Package session implements the Claude Code hook bodies promoted from the
// earlier workspace shell hooks: the session-start gate, the dirty-flag
// marker, the pull-latest-main refresh, and the status-line renderer. Each is a
// deterministic, cross-platform port that reads the hook's stdin JSON and emits
// the hook's expected stdout, replacing jq/awk/stat/timeout shell plumbing.
package session

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/mnemcik/consigliere/internal/jsonx"
)

// isWindows selects Windows rules (case-insensitive paths, the upstream
// status line run through Git Bash).
const isWindows = runtime.GOOS == "windows"

// ContextDirName is the per-session badge state directory, relative to the
// workspace root.
var ContextDirName = filepath.Join(".claude", "session-context")

// ContextDir returns the session-context directory under the workspace root.
func ContextDir(root string) string { return filepath.Join(root, ContextDirName) }

// errNotContextDir is why cg doesn't use a session-context folder: it, or
// its parent (.claude), is a link, a junction or another entry that isn't a
// real directory, so badges read or written there would land wherever it
// points. It satisfies errors.Is(err, fs.ErrNotExist), so readers treat such
// a folder as holding no badges, while its message tells a writer's user
// that the entry exists but isn't used.
var errNotContextDir error = notContextDirError{}

// notContextDirError is errNotContextDir's type.
type notContextDirError struct{}

func (notContextDirError) Error() string {
	return "is a link or not a directory; cg keeps no session state there"
}

func (notContextDirError) Is(target error) bool { return target == fs.ErrNotExist }

// checkContextDir reports whether dir, a session-context folder, and its
// parent are real directories, without following a link at either. A
// missing one is its Lstat error (fs.ErrNotExist); an entry that isn't a
// real directory is an error wrapping errNotContextDir. On Windows a
// directory whose reparse point holds its own data (such as one a cloud sync
// client manages) counts as a real directory; a link or a junction doesn't.
func checkContextDir(dir string) error {
	for _, d := range []string{filepath.Dir(dir), dir} {
		if err := checkRealDir(d); err != nil {
			return err
		}
	}
	return nil
}

// checkRealDir reports whether d is a real directory (checkContextDir).
func checkRealDir(d string) error {
	fi, err := os.Lstat(d)
	if err != nil {
		return err
	}
	if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
		return &fs.PathError{Op: opOpen, Path: d, Err: errNotContextDir}
	}
	return nil
}

// ensureContextDir creates the session-context directory under root when
// absent, one component at a time so that a link at .claude is never
// followed, and checks that it and its parent are real directories
// (checkContextDir).
func ensureContextDir(root string) error {
	dir := ContextDir(root)
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(filepath.Dir(parent), 0o755); err != nil {
		return err
	}
	for _, d := range []string{parent, dir} {
		if err := os.Mkdir(d, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
		if err := checkRealDir(d); err != nil {
			return err
		}
	}
	return nil
}

// ContextFile returns the badge state file path for a session.
func ContextFile(root, sessionID string) string {
	return filepath.Join(ContextDir(root), sessionID+".json")
}

// Badge file keys. Writers update the file as a generic map (readContextMap)
// so fields they do not own survive; these keys must match Context's JSON tags.
const (
	keyArea     = "area"
	keyProject  = "project"
	keyDirty    = "dirty"
	keyPaused   = "paused"
	keyPausedAt = "pausedAt"
	keyWorktree = "worktree"
	keyHold     = "hold"
	// keyRepoWorktrees holds the session's worktrees of external repositories
	// (cg worktree create in a repository other than the workspace's).
	keyRepoWorktrees = "repoWorktrees"
)

// RepoWorktree is a session worktree of an external repository, as the state
// file records it under "repoWorktrees": the repository's main worktree root,
// the worktree's path and its branch ("" when detached).
type RepoWorktree struct {
	Repo   string `json:"repo"`
	Path   string `json:"path"`
	Branch string `json:"branch"`
}

// Context is the per-session badge state the status line renders.
type Context struct {
	Area    string `json:"area"`
	Project string `json:"project"`
	Dirty   bool   `json:"dirty"`
	// Paused and PausedAt mark the badge of the session that paused its
	// project (cg session pause). Claiming a project clears both.
	Paused   bool   `json:"paused,omitempty"`
	PausedAt string `json:"pausedAt,omitempty"`
	// Worktree is the session's worktree (absolute path), recorded by
	// cg worktree create or cg session set-context --worktree.
	Worktree string `json:"worktree,omitempty"`
	// RepoWorktrees are the session's worktrees of external repositories
	// (OS path form), recorded by cg worktree create. ReadContext fills it
	// leniently, so a malformed value never costs the badge; nothing renders
	// it.
	RepoWorktrees []RepoWorktree `json:"-"`
	// Hold is set while the session waits or is set aside (cg hold). It is read
	// as leniently as RepoWorktrees.
	Hold *Hold `json:"-"`
}

// Claim is what a session records in its badge when it takes on work: the
// area and project it works on.
type Claim struct {
	Area    string
	Project string
}

// ReadContext loads the badge state for a session. It returns (nil, nil) when
// there is no badge file (tracking is opt-in — no file means no badge), and
// when the entry at its path isn't a file cg reads (see readBadgeFile). An
// invalid session ID is an error, and no file is read.
func ReadContext(root, sessionID string) (*Context, error) {
	c, _, err := readContextAt(root, sessionID)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return c, err
}

// readContextAt loads a session's badge and its modification time, both from
// one open of the file (readBadgeFile). An entry that isn't a file cg reads
// is an error satisfying errors.Is(err, fs.ErrNotExist), as a missing file is.
func readContextAt(root, sessionID string) (*Context, time.Time, error) {
	if !ValidSessionID(sessionID) {
		return nil, time.Time{}, fmt.Errorf("invalid session id %q", sessionID)
	}
	data, mtime, err := readBadgeFile(ContextFile(root, sessionID))
	if err != nil {
		return nil, time.Time{}, err
	}
	c, err := parseContext(data)
	if err != nil {
		return nil, time.Time{}, err
	}
	return c, mtime, nil
}

// errNotBadgeFile is why an entry named like a badge isn't read: it isn't a
// file cg reads. It satisfies errors.Is(err, fs.ErrNotExist), so every reader
// treats it as no badge, and a writer replaces it with a new file.
var errNotBadgeFile = fmt.Errorf("not a regular file (%w)", fs.ErrNotExist)

// IsBadgeFileMode reports whether an entry of mode m, as os.Lstat reports it
// (links not followed), can be a badge file: not a link, a directory, a FIFO,
// a device or a socket. It is the existence checks' counterpart of the
// readers' check on the open file; on Windows a file Go reports as irregular
// (such as one a cloud sync client manages) passes, and the readers decide.
func IsBadgeFileMode(m os.FileMode) bool {
	return m&(os.ModeSymlink|os.ModeDir|os.ModeNamedPipe|os.ModeDevice|os.ModeSocket) == 0
}

// badgeFilePresent reports whether p is an entry that can be a badge file
// (IsBadgeFileMode), without following a link.
func badgeFilePresent(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && IsBadgeFileMode(fi.Mode())
}

// notBadgeFile is the error for an entry at path that isn't a file cg reads.
func notBadgeFile(path string) error {
	return &fs.PathError{Op: "read", Path: path, Err: errNotBadgeFile}
}

// readBadgeFile reads a badge state file and its modification time. The file
// is opened once (openBadge: a link isn't followed, and the open doesn't
// block; an open that fails because the entry is a link or a socket counts as
// such an entry), must be a file cg reads on the open file (badgeIsFile), and both
// the content and the time come from that open file, so a link, a FIFO, a
// device or a directory at the path is never read or waited on, and an entry
// swapped in between a listing and the read is checked like any other. Such
// an entry is an error wrapping errNotBadgeFile. A session-context folder
// that isn't a real directory (checkContextDir) isn't read at all.
func readBadgeFile(path string) ([]byte, time.Time, error) {
	if err := checkContextDir(filepath.Dir(path)); err != nil {
		return nil, time.Time{}, err
	}
	f, err := openBadge(path)
	if err != nil {
		if isNotFileOpenErr(err) {
			return nil, time.Time{}, notBadgeFile(path)
		}
		return nil, time.Time{}, err
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil {
		return nil, time.Time{}, err
	}
	ok, err := badgeIsFile(f, fi)
	if err != nil {
		return nil, time.Time{}, err
	}
	if !ok {
		return nil, time.Time{}, notBadgeFile(path)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, time.Time{}, err
	}
	return data, fi.ModTime(), nil
}

// parseContext decodes the content of a badge state file.
func parseContext(data []byte) (*Context, error) {
	var c Context
	if err := jsonx.Unmarshal(data, &c); err != nil {
		return nil, err
	}
	c.Worktree = filepath.FromSlash(c.Worktree)
	c.RepoWorktrees = parseRepoWorktrees(data)
	c.Hold = parseHold(data)
	return &c, nil
}

// parseRepoWorktrees reads the "repoWorktrees" array of a state file, in the
// OS's path form. A value that isn't an array is ignored, and so is an
// element that isn't an object with a non-empty path.
func parseRepoWorktrees(data []byte) []RepoWorktree {
	var f struct {
		R json.RawMessage `json:"repoWorktrees"`
	}
	if jsonx.Unmarshal(data, &f) != nil || len(f.R) == 0 {
		return nil
	}
	var raw []json.RawMessage
	if jsonx.Unmarshal(f.R, &raw) != nil {
		return nil
	}
	var out []RepoWorktree
	for _, r := range raw {
		var e RepoWorktree
		if jsonx.Unmarshal(r, &e) != nil || e.Path == "" {
			continue
		}
		e.Repo, e.Path = filepath.FromSlash(e.Repo), filepath.FromSlash(e.Path)
		out = append(out, e)
	}
	return out
}

// sessionIDPattern is the allowlist for session IDs used as badge file names.
// Agents issue UUID-like IDs; anything else (separators, dots, drive or stream
// colons, spaces) could escape the directory or misbehave on some filesystem.
var sessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// ValidSessionID reports whether id is safe to use as a badge file name: one or
// more ASCII letters, digits, underscores or hyphens.
func ValidSessionID(id string) bool {
	return sessionIDPattern.MatchString(id)
}

// WriteContext records a session's claim (area and project) in its badge state
// file, creating the session-context directory and file when absent. Fields
// already present (dirty, or keys added by other tools) are preserved, so it
// is safe to call again when a session switches area or project. The pause
// marker and a hold are cleared.
func WriteContext(root, sessionID string, c Claim) error {
	if !ValidSessionID(sessionID) {
		return fmt.Errorf("invalid session id %q", sessionID)
	}
	if err := ensureContextDir(root); err != nil {
		return err
	}
	return withBadgeLock(root, sessionID, func() error {
		path := ContextFile(root, sessionID)
		m, err := readContextMap(path)
		if errors.Is(err, fs.ErrNotExist) {
			m, err = map[string]any{}, nil
		}
		if err != nil {
			return err
		}
		m[keyArea] = c.Area
		m[keyProject] = c.Project
		// Claiming a project makes this session the active one on it, including a
		// session resuming its own pause (session IDs survive a resume).
		delete(m, keyPaused)
		delete(m, keyPausedAt)
		delete(m, keyHold)
		if _, ok := m[keyDirty]; !ok {
			m[keyDirty] = false
		}
		return writeJSONAtomic(path, m)
	})
}

// readContextMap loads a badge file as a generic map so writers can update
// their own fields and keep the rest. UseNumber keeps numeric fields written
// by other tools exact instead of round-tripping them through float64. A
// missing file, or an entry that isn't a file cg reads (readBadgeFile),
// returns an error satisfying errors.Is(err, fs.ErrNotExist).
func readContextMap(path string) (map[string]any, error) {
	m, _, err := readContextMapAt(path)
	return m, err
}

// readContextMapAt is readContextMap that also returns the file's
// modification time, taken from the same open file as the content.
func readContextMapAt(path string) (map[string]any, time.Time, error) {
	data, mtime, err := readBadgeFile(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	var m map[string]any
	dec := jsonx.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		return nil, time.Time{}, err
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, mtime, nil
}

// IsContextPath reports whether p targets the session-context directory (or a
// file within it) for the given root. Writes there are framework bookkeeping,
// not user work, so the dirty-marker ignores them.
func IsContextPath(root, p string) bool {
	if p == "" {
		return false
	}
	dir := ContextDir(root)
	abs := p
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, p)
	}
	abs = filepath.Clean(abs)
	return abs == dir || strings.HasPrefix(abs, dir+string(filepath.Separator))
}

// writeJSONAtomic writes v as indented JSON to path via a temp file + rename so
// a concurrent reader never sees a partial file. path is a badge in a
// session-context folder, which must be a real directory (checkContextDir).
func writeJSONAtomic(path string, v any) error {
	return writeJSONAtomicAt(path, v, time.Time{})
}

// writeJSONAtomicAt is writeJSONAtomic that, for a non-zero mtime, gives the
// temporary file that modification time before the rename, so the file never
// appears with a fresh one and no later writer's time is changed.
func writeJSONAtomicAt(path string, v any, mtime time.Time) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := checkContextDir(filepath.Dir(path)); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".cg-ctx-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }() // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if !mtime.IsZero() {
		// Best effort: a filesystem that refuses it still gets the content.
		_ = os.Chtimes(tmpName, mtime, mtime)
	}
	return os.Rename(tmpName, path)
}

// SetWorktree records the session's worktree (an absolute path) in its state
// file, creating the session-context directory and file when absent and
// keeping every other field.
func SetWorktree(root, sessionID, path string) error {
	if !ValidSessionID(sessionID) {
		return fmt.Errorf("invalid session id %q", sessionID)
	}
	if err := ensureContextDir(root); err != nil {
		return err
	}
	return withBadgeLock(root, sessionID, func() error {
		file := ContextFile(root, sessionID)
		m, err := readContextMap(file)
		if errors.Is(err, fs.ErrNotExist) {
			m, err = map[string]any{}, nil
		}
		if err != nil {
			return err
		}
		m[keyWorktree] = filepath.ToSlash(path) // files cg stores use '/' on every OS
		return writeJSONAtomic(file, m)
	})
}

// ClearWorktree removes the session's recorded worktree when it is path, and
// reports whether it did. A missing state file is left missing.
func ClearWorktree(root, sessionID, path string) (bool, error) {
	if !ValidSessionID(sessionID) {
		return false, fmt.Errorf("invalid session id %q", sessionID)
	}
	cleared := false
	err := withBadgeLock(root, sessionID, func() error {
		file := ContextFile(root, sessionID)
		m, err := readContextMap(file)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !sameRecord(m, path) {
			return nil
		}
		delete(m, keyWorktree)
		cleared = true
		return writeJSONAtomic(file, m)
	})
	return cleared, err
}

// ClearWorktreeAll clears every session's record of the worktree path, so a
// worktree created again at that path later isn't taken for theirs.
func ClearWorktreeAll(root, path string) error {
	return forEachRecording(root, func(m map[string]any) bool { return sameRecord(m, path) },
		func(id string) error {
			_, err := ClearWorktree(root, id, path)
			return err
		})
}

// forEachRecording calls fn for every session whose state file under root
// matches. The directory is listed, not globbed: the root's path may contain
// glob metacharacters. A file that doesn't match is read without its lock, so
// sessions this doesn't concern aren't waited on; fn takes the lock itself.
func forEachRecording(root string, match func(map[string]any) bool, fn func(id string) error) error {
	entries, err := os.ReadDir(ContextDir(root))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || e.IsDir() || !ValidSessionID(id) {
			continue
		}
		m, rerr := readContextMap(ContextFile(root, id))
		if rerr != nil {
			if !errors.Is(rerr, fs.ErrNotExist) {
				errs = append(errs, fmt.Errorf("%s: %w", Neutralise(ContextFile(root, id)), rerr))
			}
			continue
		}
		if !match(m) {
			continue
		}
		if err := fn(id); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// sameRecord reports whether the state map records the worktree path,
// comparing both with '/' separators (a record written in the OS's form by an
// earlier build still matches).
func sameRecord(m map[string]any, path string) bool {
	v, _ := m[keyWorktree].(string)
	return sameRecordedPath(v, path)
}

// sameRecordedPath reports whether the recorded path v (any separator) names
// path. An empty record names nothing.
func sameRecordedPath(v, path string) bool {
	if v == "" {
		return false
	}
	a, b := filepath.ToSlash(v), filepath.ToSlash(path)
	if a == b {
		return true
	}
	// Case-insensitive file systems are the default there, but a volume can
	// be case-sensitive (APFS, NTFS directories), where /w/Task and /w/task
	// are two worktrees.
	return (isWindows || runtime.GOOS == "darwin") && strings.EqualFold(a, b) && sameEntry(filepath.FromSlash(v), path)
}

// sameEntry reports whether two spellings of a path that differ only in case
// name one entry: both exist and are the same file. If only one exists, the
// volume tells them apart; if neither does (a removed worktree), there is
// nothing left to tell apart and they count as one. A spelling that can't be
// checked (permission denied, an I/O error) might be a live worktree, so they
// don't count as one.
func sameEntry(a, b string) bool {
	fa, errA := statPath(a)
	fb, errB := statPath(b)
	switch {
	case errA == nil && errB == nil:
		return os.SameFile(fa, fb)
	case errA == nil || errB == nil:
		return false
	}
	return errors.Is(errA, fs.ErrNotExist) && errors.Is(errB, fs.ErrNotExist)
}

// statPath is os.Stat, a variable so tests can simulate a case-sensitive
// volume.
var statPath = os.Stat

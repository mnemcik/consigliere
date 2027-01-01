package workspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/jsonx"
	"github.com/mnemcik/consigliere/internal/nofollow"
)

const ConfigFile = ".cg.json"

// TypeConsigliere is the value of the .cg.json "type" field that marks a
// directory as a Consigliere workspace.
const TypeConsigliere = "consigliere"

// Default values for the optional v1.1 config blocks. They are baked into the
// binary so an absent or pre-1.1 .cg.json behaves exactly as before: the
// *Settings() accessors fill any zero field with these.
const (
	DefaultBranchPrefix    = "session/"
	DefaultLandingBranch   = "main"
	DefaultLandingStrategy = "direct-to-main"
	DefaultActiveWindowMin = 240  // 4h — clean-session liveness window
	DefaultDirtyWindowMin  = 2880 // 48h — dirty-session liveness window
	DefaultPruneDays       = 7
	DefaultBadgeFormat     = "[{area}/{project}]"
	// DefaultAgentCommand is the program `cg start` runs when session.agent is unset.
	DefaultAgentCommand     = "claude"
	DefaultPushPolicySource = "areas"
)

// Landing strategies recognised by `cg worktree land`.
const (
	StrategyDirectToMain = "direct-to-main"
	StrategyPR           = "pr"
	// StrategyLocal lands onto the local landing branch with no remote: the
	// workspace has no origin, and the local branch is the integration point.
	StrategyLocal = "local"
)

type Config struct {
	Type    string            `json:"type"`
	Version string            `json:"version"`
	Indexes map[string]string `json:"indexes,omitempty"`

	// v1.1 additive blocks. All optional; nil means "use defaults".
	Worktree   *WorktreeConfig   `json:"worktree,omitempty"`
	Session    *SessionConfig    `json:"session,omitempty"`
	PushPolicy *PushPolicyConfig `json:"pushPolicy,omitempty"`

	// v1.2 additive block: extensions installed in this workspace, so a fresh
	// clone + `cg init` can re-install them. Empty/absent means none.
	Extensions []ExtensionRef `json:"extensions,omitempty"`

	// v1.3 additive block: named extension registries. Maps a short alias to a
	// registry source — either a raw index.json URL (fetched anonymously over
	// HTTPS) or a git repo URL (cloned, its root index.json read; lets a private
	// repo serve as a registry over authenticated transport). Installs are always
	// fully qualified — `cg extension install <alias>/<name>` — so the source is
	// unambiguous; there is no bare-name resolution and no first-match search.
	// `cg init` seeds the public registry under the "cg" alias.
	Registries map[string]gitx.Repo `json:"registries,omitempty"`

	// v1.4 additive block: read-only project sharing. Nil means nothing is
	// shared. See ShareConfig and docs/share.md.
	Share *ShareConfig `json:"share,omitempty"`

	// Skills tunes how extension skills are installed. Nil means defaults.
	Skills *SkillsConfig `json:"skills,omitempty"`

	// Sync tunes the automatic update of the framework content. It is raw for the
	// same reasons as PushPolicyConfig.GitHubSSHHosts. Read it with [Config.AutoSync].
	Sync json.RawMessage `json:"sync,omitempty"`
}

// AutoSync reports whether cg may update the workspace's framework content by
// itself: yes, unless sync.auto says otherwise. What isn't true there counts as
// false, because whoever wrote it wanted something else than the default. Safe on
// a nil *Config.
func (c *Config) AutoSync() bool {
	if c == nil || len(c.Sync) == 0 {
		return true
	}
	var s struct {
		Auto json.RawMessage `json:"auto"`
	}
	return jsonx.Unmarshal(c.Sync, &s) == nil && (s.Auto == nil || string(s.Auto) == "true")
}

// DefaultSkillTarget is the agent tool extension skills install for when
// skills.targets is absent.
const DefaultSkillTarget = "claude"

// SkillsConfig tunes extension skills.
type SkillsConfig struct {
	// Targets names the agent tools extension skills are installed for. A
	// pointer, so an absent key (nil: the default) and an empty list (no
	// skills installed) stay distinct through Save.
	Targets *[]string `json:"targets,omitempty"`
}

// SkillTargets returns the configured skill targets: the list as written, or
// [DefaultSkillTarget] when the key is absent. Safe on a nil *Config. Names
// are not checked here (see extension.CheckSkillTargets).
func (c *Config) SkillTargets() []string {
	if c == nil || c.Skills == nil || c.Skills.Targets == nil {
		return []string{DefaultSkillTarget}
	}
	return append([]string{}, (*c.Skills.Targets)...)
}

// ExtensionRef records an installed extension in .cg.json (schema v1.2). The
// per-workspace ledger (.cg/ext/<name>.json) records what each install applied;
// this is the lighter "what is installed + where from" index.
type ExtensionRef struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Source  string `json:"source"` // "registry" | "direct"
	// Registry is the alias the extension was resolved through (Source ==
	// "registry"); empty for direct repo-URL installs. Recorded so `cg extension
	// list` can show the fully-qualified name it was installed as.
	Registry string    `json:"registry,omitempty"`
	Repo     gitx.Repo `json:"repo"`
	// Path is the subdir within Repo holding cg-extension.json (and its payload
	// files) when an extension is co-located with others in one repo (a monorepo).
	// Empty means the repo root — the single-extension-per-repo default.
	Path string `json:"path,omitempty"`
	// Commit is the full commit of Repo the workspace installed. Install,
	// update and re-install read the extension from the store's tree for this
	// commit, so another workspace's install can't change it. Empty for an entry
	// recorded before the store existed, which reads the legacy clone.
	Commit    string `json:"commit,omitempty"`
	Installed string `json:"installed"` // RFC3339 timestamp

	// Was is the name the workspace still has the extension under while a run
	// renames it (#440), and "" otherwise. It is never written to .cg.json.
	Was string `json:"-"`
}

// InstalledAs is the name the workspace has the extension under now: in
// .cg.json, its ledger and the files it installed.
func (r *ExtensionRef) InstalledAs() string {
	if r.Was != "" {
		return r.Was
	}
	return r.Name
}

// Extension sources.
const (
	ExtSourceRegistry = "registry"
	ExtSourceDirect   = "direct"
)

// UpsertExtension adds ref, or replaces the existing entry with the same Name.
// A nil ref is a no-op.
func (c *Config) UpsertExtension(ref *ExtensionRef) {
	if ref == nil {
		return
	}
	for i := range c.Extensions {
		if c.Extensions[i].Name == ref.Name {
			c.Extensions[i] = *ref
			return
		}
	}
	c.Extensions = append(c.Extensions, *ref)
}

// ReplaceExtension puts ref in the place of the i-th entry, also under another
// name. The run that renames the extension is then done with it, so Was goes.
func (c *Config) ReplaceExtension(i int, ref *ExtensionRef) {
	c.Extensions[i] = *ref
	c.Extensions[i].Was = ""
}

// RemoveExtension drops the entry with the given name, reporting whether one was
// removed.
func (c *Config) RemoveExtension(name string) bool {
	for i := range c.Extensions {
		if c.Extensions[i].Name == name {
			c.Extensions = append(c.Extensions[:i], c.Extensions[i+1:]...)
			return true
		}
	}
	return false
}

// Save writes the config back to <dir>/.cg.json as indented JSON, atomically. Round-trips
// through the typed Config, matching how `cg init` writes the file; any field
// not modeled here is not preserved (the struct models the full schema).
func (c *Config) Save(dir string) error {
	data, err := c.MarshalFile()
	if err != nil {
		return err
	}
	// Atomic, so a cg command in a parallel session never reads a truncated
	// .cg.json while an extension install or update rewrites it.
	// A symlinked .cg.json is written through, as os.WriteFile did, rather
	// than replaced by a regular file.
	path := filepath.Join(dir, ConfigFile)
	resolved, err := filepath.EvalSymlinks(path)
	switch {
	case err == nil:
		path = resolved
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	perm := os.FileMode(0o644)
	info, err := os.Stat(path)
	switch {
	case err == nil:
		// A file without its owner write bit is refused, as the in-place
		// write was; the rename would otherwise drop the protection.
		if info.Mode().Perm()&0o200 == 0 {
			return &fs.PathError{Op: "write", Path: path, Err: fs.ErrPermission}
		}
		perm = info.Mode().Perm()
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	return replaceFile(path, append(data, '\n'), perm)
}

// WorktreeConfig tunes `cg worktree`. Root overrides the prefix used to derive
// the worktree directory (default: the main workspace root); the worktree path
// is "<root>--<slug>" and the branch is "<branchPrefix><slug>".
type WorktreeConfig struct {
	Root            string `json:"root,omitempty"`
	BranchPrefix    string `json:"branchPrefix,omitempty"`
	LandingBranch   string `json:"landingBranch,omitempty"`
	LandingStrategy string `json:"landingStrategy,omitempty"`
}

// SessionConfig tunes the `cg session` hook bodies.
type SessionConfig struct {
	ActiveWindowMin int    `json:"activeWindowMin,omitempty"`
	DirtyWindowMin  int    `json:"dirtyWindowMin,omitempty"`
	PruneDays       int    `json:"pruneDays,omitempty"`
	GateTemplate    string `json:"gateTemplate,omitempty"`
	// StatuslineUpstream is a shell command (run via "bash -c") whose stdout is
	// prepended to the area/project badge, letting the badge layer on top of an
	// existing status line instead of replacing it. `cg init` seeds it from the
	// user's prior statusLine command. Empty = badge only.
	StatuslineUpstream string `json:"statuslineUpstream,omitempty"`
	BadgeFormat        string `json:"badgeFormat,omitempty"`
	// Agent is the command `cg start` (and bare `cg` in a workspace) runs to
	// start the workspace's AI session, as an argv array: the program, then its
	// arguments. Empty = [DefaultAgentCommand].
	Agent []string `json:"agent,omitempty"`
}

// PushPolicyConfig tunes `cg push-policy`.
type PushPolicyConfig struct {
	Source string `json:"source,omitempty"`
	// GitHubSSHHosts lists the names from the user's SSH settings that stand
	// for github.com. It is raw, so that a value cg can't use neither makes
	// .cg.json unreadable, which would lose every other setting, nor gets lost
	// in Save. Read it with [Config.GitHubSSHHosts].
	GitHubSSHHosts json.RawMessage `json:"githubSshHosts,omitempty"`
}

// sshHostRe matches a name that can stand in pushPolicy.githubSshHosts.
var sshHostRe = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._-]*$`)

// GitHubSSHHosts returns the usable names in pushPolicy.githubSshHosts: none
// when it isn't a list, and without the entries that aren't a plain host name.
// Safe on a nil *Config.
func (c *Config) GitHubSSHHosts() []string {
	if c == nil || c.PushPolicy == nil {
		return nil
	}
	var entries []json.RawMessage
	if jsonx.Unmarshal(c.PushPolicy.GitHubSSHHosts, &entries) != nil {
		return nil
	}
	var hosts []string
	for _, e := range entries {
		var host string
		if jsonx.Unmarshal(e, &host) == nil && sshHostRe.MatchString(host) {
			hosts = append(hosts, host)
		}
	}
	return hosts
}

// WorktreeSettings returns the effective worktree settings with defaults
// applied. Safe to call on a nil *Config (returns all-defaults).
func (c *Config) WorktreeSettings() WorktreeConfig {
	var w WorktreeConfig
	if c != nil && c.Worktree != nil {
		w = *c.Worktree
	}
	if w.BranchPrefix == "" {
		w.BranchPrefix = DefaultBranchPrefix
	}
	if w.LandingBranch == "" {
		w.LandingBranch = DefaultLandingBranch
	}
	if w.LandingStrategy == "" {
		w.LandingStrategy = DefaultLandingStrategy
	}
	return w
}

// ValidLandingStrategy reports whether s is a landing strategy cg knows.
func ValidLandingStrategy(s string) bool {
	switch s {
	case StrategyDirectToMain, StrategyPR, StrategyLocal:
		return true
	}
	return false
}

// ConfiguredLandingStrategy returns worktree.landingStrategy exactly as written
// in .cg.json, or "" when unset. WorktreeSettings fills the default in, which
// hides whether the value was chosen; strategy resolution needs to know.
func (c *Config) ConfiguredLandingStrategy() string {
	if c == nil || c.Worktree == nil {
		return ""
	}
	return c.Worktree.LandingStrategy
}

// SessionSettings returns the effective session settings with defaults applied.
// Safe to call on a nil *Config.
func (c *Config) SessionSettings() SessionConfig {
	var s SessionConfig
	if c != nil && c.Session != nil {
		s = *c.Session
	}
	if s.ActiveWindowMin == 0 {
		s.ActiveWindowMin = DefaultActiveWindowMin
	}
	if s.DirtyWindowMin == 0 {
		s.DirtyWindowMin = DefaultDirtyWindowMin
	}
	if s.PruneDays == 0 {
		s.PruneDays = DefaultPruneDays
	}
	if s.BadgeFormat == "" {
		s.BadgeFormat = DefaultBadgeFormat
	}
	if len(s.Agent) == 0 {
		s.Agent = []string{DefaultAgentCommand}
	}
	return s
}

// PushPolicySettings returns the effective push-policy settings with defaults
// applied. Safe to call on a nil *Config.
func (c *Config) PushPolicySettings() PushPolicyConfig {
	var p PushPolicyConfig
	if c != nil && c.PushPolicy != nil {
		p = *c.PushPolicy
	}
	if p.Source == "" {
		p.Source = DefaultPushPolicySource
	}
	return p
}

// Detect checks if the given directory is a Consigliere workspace.
// Returns the config if found, nil otherwise.
func Detect(dir string) (*Config, error) {
	path := filepath.Join(dir, ConfigFile)
	data, err := readConfig(path, filepath.Dir(path))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}

	var cfg Config
	if err := jsonx.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}

	if cfg.Type != TypeConsigliere {
		return nil, nil
	}

	return &cfg, nil
}

// FindRoot walks up from startDir looking for the workspace root: the nearest
// ancestor containing a valid .cg.json. As a fallback (for workspaces that
// predate .cg.json or whose config is being repaired) it also accepts a
// directory carrying the structural markers CLAUDE.md + areas/INDEX.md +
// projects/TODO.md. It returns the root and its config (cfg may be nil when the
// root was matched only by the structural fallback). If no root is found it
// returns ("", nil, nil) — absence is not an error. This ports the workspace
// root detection the bash hooks performed from an arbitrary cwd.
func FindRoot(startDir string) (root string, cfg *Config, err error) {
	dir := filepath.Clean(startDir)
	for {
		if c, derr := Detect(dir); derr != nil {
			return "", nil, derr
		} else if c != nil {
			return dir, c, nil
		}
		if HasStructuralMarkers(dir) {
			return dir, nil, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil, nil // reached filesystem root
		}
		dir = parent
	}
}

// readConfig reads the .cg.json at path, following a link, for one that looks
// from the folder root. A FIFO or a device is refused: reading it could wait
// forever, and a hook that is waited for in vain decides nothing. So is a link that
// leads to another machine or a device, where a lookup can take as long, and a file
// with more than MaxManagedBytes.
func readConfig(path, root string) ([]byte, error) {
	if err := nofollow.Leads(path, root); err != nil {
		return nil, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	f, err := openFollowNoBlock(path)
	if err != nil {
		return nil, err
	}
	return readOpened(f)
}

// readOpened reads f, unless it is a device or a pipe or has more than
// MaxManagedBytes. It closes f.
func readOpened(f *os.File) ([]byte, error) {
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	// Not "anything but a regular file": Go calls a file that a cloud sync
	// client manages on Windows irregular.
	if info.Mode()&(fs.ModeNamedPipe|fs.ModeSocket|fs.ModeDevice|fs.ModeCharDevice) != 0 {
		return nil, &fs.PathError{Op: "read", Path: f.Name(), Err: errNotRegular}
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxManagedBytes+1))
	if err == nil && len(data) > MaxManagedBytes {
		return nil, &fs.PathError{Op: "read", Path: f.Name(), Err: errTooBig}
	}
	return data, err
}

// ReadSettings reads path, a settings file of the workspace at root, as .cg.json
// is read.
func ReadSettings(path, root string) ([]byte, error) { return readConfig(path, root) }

var (
	errNotRegular = errors.New("it isn't a regular file")
	errTooBig     = errors.New("it is too big")
)

// Refused reports whether ReadManaged failed for a file that is there, because cg
// doesn't read such a one: a device, a pipe, or one that is too big. It isn't missing,
// so nothing may be written in its place.
func Refused(err error) bool {
	return errors.Is(err, errNotRegular) || errors.Is(err, errTooBig)
}

// MaxManagedBytes is far more than any file that cg manages has.
const MaxManagedBytes = 16 << 20

// ReadManaged is os.ReadFile for a file that cg manages in a workspace, where a link
// can lead anywhere. It fails for a device, a pipe, and more than MaxManagedBytes. A
// session start, which a slow share would hold up, asks nofollow.Leads first.
func ReadManaged(path string) ([]byte, error) {
	f, err := openFollowNoBlock(path)
	if err != nil {
		return nil, err
	}
	return readOpened(f)
}

// Why Inspect finds no workspace's .cg.json in a folder where none is broken.
var (
	// ErrNoConfig says that the folder has no .cg.json.
	ErrNoConfig = errors.New("it has no " + ConfigFile)
	// ErrOtherType says that its .cg.json isn't a Consigliere workspace's.
	ErrOtherType = errors.New("its " + ConfigFile + " isn't a Consigliere workspace's")
)

// Inspect reads dir's .cg.json for a caller that has to tell a file that can't
// be read from none. It returns the config of a Consigliere workspace, else
// ErrNoConfig, ErrOtherType, or why the file that is there can't be read: it
// can't be opened (a directory, a link that leads nowhere, no permission), is
// empty, or doesn't decode to an object with the types cg knows. When the
// folder can't be looked at, so that nothing shows such a file, the error is a
// LookupError.
func Inspect(dir string) (*Config, error) {
	p := filepath.Join(dir, ConfigFile)
	if _, err := os.Lstat(p); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNoConfig
		}
		return nil, &LookupError{err}
	}
	data, err := readConfig(p, filepath.Dir(p))
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(data)
	switch {
	case len(trimmed) == 0:
		return nil, errors.New("it is empty")
	case bytes.Equal(trimmed, []byte("null")) || trimmed[0] != '{':
		return nil, errors.New("it isn't a JSON object")
	}
	var cfg Config
	if err := jsonx.Unmarshal(data, &cfg); err != nil {
		return nil, err
	}
	if cfg.Type != TypeConsigliere {
		return nil, ErrOtherType
	}
	return &cfg, nil
}

// LookupError says that a folder can't be looked at (a file where a folder on
// the path should be, a folder that can't be entered).
type LookupError struct{ Err error }

func (e *LookupError) Error() string { return e.Err.Error() }
func (e *LookupError) Unwrap() error { return e.Err }

// Unreadable reports whether err, from Inspect, leaves a .cg.json unread: it is
// there and can't be read, or the folder can't be looked at.
func Unreadable(err error) bool {
	return err != nil && !errors.Is(err, ErrNoConfig) && !errors.Is(err, ErrOtherType)
}

// Held reports whether err, from Inspect or LocateForHook, says that a .cg.json or a
// marker is there and can't be read.
func Held(err error) bool {
	var lookup *LookupError
	return Unreadable(err) && !errors.As(err, &lookup)
}

// Locate walks up from startDir as FindRoot does, but a folder that holds a
// .cg.json that can't be read is the workspace too: it returns that folder and
// why. cfg is nil then, and when only the structural markers matched. passed
// says that a folder on the way up couldn't be looked at, or that cg doesn't follow
// one of its markers: it may be the nearer workspace.
func Locate(startDir string) (root string, cfg *Config, passed bool, unreadable error) {
	return locate(startDir, false)
}

// LocateForHook is Locate for the settings and the push rules of a hook. A folder that
// may be a workspace, but for a marker that cg doesn't follow, is the workspace too, as
// one whose .cg.json can't be read is: its push rules must not go unread. unreadable
// is a MarkerError then.
func LocateForHook(startDir string) (root string, cfg *Config, passed bool, unreadable error) {
	return locate(startDir, true)
}

// MarkerError says that cg doesn't follow a marker of a folder that has all of them.
type MarkerError struct {
	File string // the marker, below the folder
	Err  error
}

func (e *MarkerError) Error() string { return e.File + ": " + e.Err.Error() }
func (e *MarkerError) Unwrap() error { return e.Err }

func locate(startDir string, forHook bool) (root string, cfg *Config, passed bool, unreadable error) {
	for dir := filepath.Clean(startDir); ; {
		cfg, err := Inspect(dir)
		passed = passed || Unreadable(err)
		switch {
		case err == nil:
			return dir, cfg, passed, nil
		case Held(err):
			return dir, nil, passed, err
		}
		found, unsure := markers(dir)
		var unfollowed *MarkerError
		switch {
		case found:
			return dir, nil, passed, nil
		case forHook && errors.As(unsure, &unfollowed):
			return dir, nil, passed, unfollowed
		}
		passed = passed || unsure != nil
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil, passed, nil
		}
		dir = parent
	}
}

// HasStructuralMarkers reports whether dir carries the markers of a workspace
// that predates .cg.json (CLAUDE.md, areas/INDEX.md, projects/TODO.md), the
// fallback FindRoot accepts. One that leads to another machine or a device doesn't
// count.
func HasStructuralMarkers(dir string) bool {
	found, _ := markers(dir)
	return found
}

// markers is HasStructuralMarkers for a caller that has to know when no marker is
// missing, as far as cg can tell, but not all were found. unsure is a MarkerError for
// the first one that cg doesn't follow. When cg can't look at where one leads, which
// only Windows needs, it is why: nothing shows then that the folder has all three. One
// that os.Stat can't look up counts as missing.
func markers(dir string) (found bool, unsure error) {
	for _, m := range []string{
		"CLAUDE.md",
		filepath.Join("areas", "INDEX.md"),
		filepath.Join("projects", "TODO.md"),
	} {
		p := filepath.Join(dir, m)
		if err := nofollow.Leads(p, dir); err != nil {
			switch {
			case !errors.Is(err, nofollow.ErrElsewhere) && !errors.Is(err, nofollow.ErrLinks):
				unsure = err
			case unsure == nil:
				unsure = &MarkerError{File: m, Err: err}
			}
			continue
		}
		if _, err := os.Stat(p); err != nil {
			return false, nil
		}
	}
	return unsure == nil, unsure
}

// MarshalFile is c as .cg.json holds it: indented JSON with repo and registry
// values written raw, credentials included. Use it only to write .cg.json;
// marshalled any other way, those values hide their credentials (gitx.Repo).
func (c *Config) MarshalFile() ([]byte, error) {
	return json.MarshalIndent(c.forStorage(), "", "  ")
}

// forStorage returns a copy of c whose repo and registry values marshal raw,
// for writing .cg.json: everywhere else they marshal with their credentials
// hidden (gitx.Repo). c itself is not changed.
func (c *Config) forStorage() *Config {
	out := *c
	if c.Extensions != nil {
		out.Extensions = make([]ExtensionRef, len(c.Extensions))
		for i := range c.Extensions {
			out.Extensions[i] = c.Extensions[i]
			out.Extensions[i].Repo = c.Extensions[i].Repo.ForStorage()
		}
	}
	if c.Registries != nil {
		out.Registries = make(map[string]gitx.Repo, len(c.Registries))
		for k, v := range c.Registries {
			out.Registries[k] = v.ForStorage()
		}
	}
	if c.Share != nil {
		sc := *c.Share
		if c.Share.Audiences != nil {
			sc.Audiences = make(map[string]ShareAudience, len(c.Share.Audiences))
			for k, a := range c.Share.Audiences {
				a.Repo = a.Repo.ForStorage()
				sc.Audiences[k] = a
			}
		}
		out.Share = &sc
	}
	return &out
}

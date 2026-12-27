package workspace

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/mnemcik/consigliere/internal/jsonx"
	"github.com/mnemcik/consigliere/internal/session"
)

// LocalConfigFile holds a workspace's machine-local settings: settings that
// belong to one person on one machine (a path in their home folder, say) and
// so can't go in the committed .cg.json. It lives in the workspace's main
// checkout, is never committed (`cg init` adds it to .gitignore), and is shared
// by every worktree of the workspace.
const LocalConfigFile = ".cg.local.json"

// maxLocalConfigSize caps what LoadLocal reads: the file holds one short path.
const maxLocalConfigSize = 64 << 10

// LocalConfig is the content of .cg.local.json. Only the keys declared here
// are allowed; any other key is an error, so the file doesn't grow into a
// second .cg.json without a decision.
type LocalConfig struct {
	Session *LocalSessionConfig `json:"session,omitempty"`
}

// LocalSessionConfig is the session block of .cg.local.json.
type LocalSessionConfig struct {
	// ClaudeConfigDir is the Claude config folder (CLAUDE_CONFIG_DIR) the
	// sessions `cg start` starts in this workspace use: an absolute path, or
	// one starting with "~/" for the home folder.
	ClaudeConfigDir *string `json:"claudeConfigDir,omitempty"`
}

// ClaudeConfigDir returns session.claudeConfigDir as written, "" when unset.
// Safe to call on a nil *LocalConfig.
func (c *LocalConfig) ClaudeConfigDir() string {
	if c == nil || c.Session == nil || c.Session.ClaudeConfigDir == nil {
		return ""
	}
	return *c.Session.ClaudeConfigDir
}

// LoadLocal reads dir's .cg.local.json. It returns nil and no error when there
// is no such file. A file that isn't a regular file, isn't valid JSON, has a
// key other than session.claudeConfigDir, or a value that isn't an absolute or
// "~/" path is an error that names the file. The returned config's
// claudeConfigDir is expanded ("~" replaced by the home folder) and cleaned.
func LoadLocal(dir string) (*LocalConfig, error) {
	path := filepath.Join(dir, LocalConfigFile)
	shown := session.Neutralise(path)
	// Only a regular file is opened, never a link (it could lead to a file the
	// repository holds), a FIFO or a device (one would block or never end,
	// and opening some devices does something). The open looks the path
	// up again, so an entry swapped in between is opened, without blocking on
	// a FIFO (see openNoBlock), but never read: the opened file must be
	// regular, and on Unix the same file the check saw (os.SameFile; on
	// Windows it looks the path up once more, so only the type check holds).
	pre, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", shown, err)
	}
	if pre.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s: is a link, which cg doesn't follow", shown)
	}
	if !pre.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", shown)
	}
	f, err := openNoBlock(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", shown, err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", shown, err)
	}
	if !info.Mode().IsRegular() || !os.SameFile(pre, info) {
		return nil, fmt.Errorf("%s: changed while being read", shown)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxLocalConfigSize+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", shown, err)
	}
	if len(data) > maxLocalConfigSize {
		return nil, fmt.Errorf("%s: larger than %d bytes", shown, maxLocalConfigSize)
	}
	c, err := parseLocal(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", shown, err)
	}
	return c, nil
}

// parseLocal decodes and checks the content of .cg.local.json.
func parseLocal(data []byte) (*LocalConfig, error) {
	if err := checkLocalKeys(data); err != nil {
		return nil, err
	}
	var c LocalConfig
	if err := jsonx.Unmarshal(data, &c); err != nil {
		return nil, err
	}
	if c.Session == nil || c.Session.ClaudeConfigDir == nil {
		return &c, nil
	}
	dir, err := expandConfigDir(*c.Session.ClaudeConfigDir)
	if err != nil {
		return nil, fmt.Errorf("session.claudeConfigDir: %w", err)
	}
	c.Session.ClaudeConfigDir = &dir
	return &c, nil
}

// checkLocalKeys checks that data is one JSON value whose keys are exactly the
// allowed ones, each at most once. encoding/json matches field names without
// regard to case, so DisallowUnknownFields alone would accept "SESSION", and a
// repeated key would replace the value checked before it; the keys are read
// here as written, every occurrence.
func checkLocalKeys(data []byte) error {
	dec := jsonx.NewDecoder(bytes.NewReader(data))
	var top json.RawMessage
	if err := dec.Decode(&top); err != nil {
		return fmt.Errorf("invalid JSON: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("invalid JSON: more than one value")
	}
	unknown := func(key string) error {
		return fmt.Errorf("unknown key %q (the only key allowed is session.claudeConfigDir)", key)
	}
	members, err := objectMembers(top)
	if errors.Is(err, errRepeatedKey) {
		return err
	}
	if err != nil {
		return fmt.Errorf("must be a JSON object: %w", err)
	}
	for _, m := range members {
		if m.key != "session" {
			return unknown(m.key)
		}
		if string(bytes.TrimSpace(m.value)) == "null" {
			continue
		}
		members, err := objectMembers(m.value)
		if errors.Is(err, errRepeatedKey) {
			return fmt.Errorf("session: %w", err)
		}
		if err != nil {
			return fmt.Errorf("session: must be a JSON object: %w", err)
		}
		for _, sm := range members {
			if sm.key != "claudeConfigDir" {
				return unknown("session." + sm.key)
			}
		}
	}
	return nil
}

// member is one key of a JSON object, as written, and its raw value.
type member struct {
	key   string
	value json.RawMessage
}

// errRepeatedKey is a key written twice in one object.
var errRepeatedKey = errors.New("a key appears more than once")

// objectMembers returns the members of the JSON object raw, in order. A key
// that appears twice is an error: decoding would keep only its last value.
func objectMembers(raw json.RawMessage) ([]member, error) {
	dec := jsonx.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, errors.New("not an object")
	}
	var out []member
	seen := map[string]bool{}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := tok.(string) // an object key is always a string
		if seen[key] {
			return nil, fmt.Errorf("%w: %q", errRepeatedKey, key)
		}
		seen[key] = true
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		out = append(out, member{key, v})
	}
	return out, nil
}

// expandConfigDir turns a configured folder into an absolute, clean path: "~"
// and "~/…" (also "~\…" on Windows) start at the home folder; any other path
// must already be absolute, since there is no obvious folder a relative one
// would start from.
func expandConfigDir(p string) (string, error) {
	if p == "" {
		return "", errors.New("empty; remove the key to use the default")
	}
	if p == "~" || strings.HasPrefix(p, "~/") || (filepath.Separator == '\\' && strings.HasPrefix(p, `~\`)) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("%q: can't find the home folder: %w", p, err)
		}
		p = filepath.Join(home, p[1:])
	} else if strings.HasPrefix(p, "~") {
		return "", fmt.Errorf("%q: only ~/ (your own home folder) is expanded", p)
	}
	if !filepath.IsAbs(p) {
		return "", fmt.Errorf("%q: must be an absolute path or start with ~/", p)
	}
	return filepath.Clean(p), nil
}

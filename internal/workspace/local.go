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
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		// A FIFO or device would block or never end; a folder isn't a file.
		return nil, fmt.Errorf("%s: not a regular file", path)
	}
	f, err := os.Open(path) //nolint:gosec // fixed name in the workspace's main checkout
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxLocalConfigSize+1))
	_ = f.Close()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(data) > maxLocalConfigSize {
		return nil, fmt.Errorf("%s: larger than %d bytes", path, maxLocalConfigSize)
	}
	c, err := parseLocal(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return c, nil
}

// parseLocal decodes and checks the content of .cg.local.json.
func parseLocal(data []byte) (*LocalConfig, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var c LocalConfig
	if err := dec.Decode(&c); err != nil {
		var syn *json.SyntaxError
		switch {
		case strings.HasPrefix(err.Error(), "json: unknown field "):
			return nil, fmt.Errorf("%w (the only key allowed is session.claudeConfigDir)", err)
		case errors.As(err, &syn), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
			return nil, fmt.Errorf("invalid JSON: %w", err)
		}
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("invalid JSON: more than one value")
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

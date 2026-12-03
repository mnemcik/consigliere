package workspace

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writeLocal(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, LocalConfigFile), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoadLocalMissingFile(t *testing.T) {
	c, err := LoadLocal(t.TempDir())
	if err != nil || c != nil {
		t.Fatalf("LoadLocal(no file) = (%v, %v), want (nil, nil)", c, err)
	}
	if got := c.ClaudeConfigDir(); got != "" {
		t.Errorf("nil config ClaudeConfigDir = %q", got)
	}
}

func TestLoadLocalClaudeConfigDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir on Windows
	abs := filepath.Join(t.TempDir(), "seat")

	for _, tc := range []struct{ name, value, want string }{
		{"absolute", filepath.ToSlash(abs), abs},
		{"home", "~/.claude-other", filepath.Join(home, ".claude-other")},
		{"home itself", "~", home},
		{"cleaned", filepath.ToSlash(abs) + "/x/..", abs},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := `{"session": {"claudeConfigDir": ` + quote(tc.value) + `}}`
			c, err := LoadLocal(writeLocal(t, body))
			if err != nil {
				t.Fatal(err)
			}
			if got := c.ClaudeConfigDir(); got != tc.want {
				t.Errorf("claudeConfigDir = %q, want %q", got, tc.want)
			}
		})
	}
}

func quote(s string) string {
	return `"` + strings.ReplaceAll(s, `\`, `\\`) + `"`
}

func TestLoadLocalWithoutTheKey(t *testing.T) {
	for _, body := range []string{`{}`, `{"session": {}}`, `{"session": null}`, `{"session": {"claudeConfigDir": null}}`} {
		c, err := LoadLocal(writeLocal(t, body))
		if err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		if got := c.ClaudeConfigDir(); got != "" {
			t.Errorf("%s: claudeConfigDir = %q, want unset", body, got)
		}
	}
}

func TestLoadLocalErrorsNameTheFile(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"unknown top-level key", `{"worktree": {}}`, "only key allowed"},
		{"unknown session key", `{"session": {"agent": ["x"]}}`, "only key allowed"},
		{"key in another case", `{"SESSION": {"claudeConfigDir": "/x"}}`, "only key allowed"},
		{"session key in another case", `{"session": {"ClaudeConfigDir": "/x"}}`, "only key allowed"},
		{"session not an object", `{"session": "x"}`, "must be a JSON object"},
		{"not an object", `["x"]`, "must be a JSON object"},
		{"invalid JSON", `{"session": `, "invalid JSON"},
		{"empty file", ``, "invalid JSON"},
		{"two values", `{} {}`, "more than one value"},
		{"session twice", `{"session": {"agent": ["x"]}, "session": {}}`, "more than once"},
		{"key twice in session", `{"session": {"claudeConfigDir": "/x", "claudeConfigDir": "/y"}}`, "more than once"},
		{"wrong type", `{"session": {"claudeConfigDir": 5}}`, "claudeConfigDir"},
		{"empty value", `{"session": {"claudeConfigDir": ""}}`, "empty"},
		{"relative path", `{"session": {"claudeConfigDir": "seat"}}`, "absolute"},
		{"another user's home", `{"session": {"claudeConfigDir": "~bob/x"}}`, "only ~/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeLocal(t, tc.body)
			_, err := LoadLocal(dir)
			if err == nil {
				t.Fatal("no error")
			}
			if !strings.Contains(err.Error(), filepath.Join(dir, LocalConfigFile)) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q should name the file and say %q", err, tc.want)
			}
		})
	}
}

func TestLoadLocalRefusesNonRegularFile(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, LocalConfigFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadLocal(dir); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("err = %v, want not a regular file", err)
	}
}

func TestLoadLocalRefusesLargeFile(t *testing.T) {
	dir := writeLocal(t, `{"session": {"claudeConfigDir": "/x"}}`+strings.Repeat(" ", maxLocalConfigSize))
	if _, err := LoadLocal(dir); err == nil || !strings.Contains(err.Error(), "larger than") {
		t.Errorf("err = %v, want larger than", err)
	}
}

func TestLoadLocalRefusesLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need extra privileges on Windows")
	}
	target := filepath.Join(writeLocal(t, `{"session": {"claudeConfigDir": "/x"}}`), LocalConfigFile)
	dir := t.TempDir()
	if err := os.Symlink(target, filepath.Join(dir, LocalConfigFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadLocal(dir); err == nil || !strings.Contains(err.Error(), "is a link") {
		t.Errorf("err = %v, want is a link", err)
	}
}

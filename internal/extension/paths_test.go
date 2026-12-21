package extension

import (
	"path/filepath"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitx"
)

func TestCleanSubdir(t *testing.T) {
	ok := map[string]string{
		"":          "",
		".":         "",
		"./":        "",
		"1pw":       "1pw",
		"  vault  ": "vault",
		"a/b":       filepath.Join("a", "b"),
		"./1pw":     "1pw",
		"a/../b":    "b",
		`a\b`:       filepath.Join("a", "b"), // either separator, on every OS
	}
	for in, want := range ok {
		got, err := CleanSubdir(in)
		if err != nil {
			t.Errorf("CleanSubdir(%q) unexpected error: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("CleanSubdir(%q) = %q, want %q", in, got, want)
		}
	}

	// Rooted and drive paths are rejected on every OS, not only where
	// filepath.IsAbs calls them absolute.
	for _, bad := range []string{"..", "../escape", "a/../../escape", "/abs/path", `\abs\path`, "C:x", "C:/abs", `c:\abs`, `..\escape`, `a\..\..\escape`} {
		if _, err := CleanSubdir(bad); err == nil {
			t.Errorf("CleanSubdir(%q) should have errored", bad)
		}
	}
}

func TestExtensionsDirHonorsXDG(t *testing.T) {
	base := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", base)

	want := filepath.Join(base, "consigliere", "extensions")
	if got := ExtensionsDir(); got != want {
		t.Errorf("ExtensionsDir() = %q, want %q", got, want)
	}
	if got := CloneDir("foo"); got != filepath.Join(want, "foo") {
		t.Errorf("CloneDir = %q", got)
	}
	if got := MirrorDir(gitx.NewRepo("https://example.com/o/r.git")); filepath.Dir(got) != filepath.Join(want, "mirrors") {
		t.Errorf("MirrorDir = %q", got)
	}
}

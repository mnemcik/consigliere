package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/nofollow"
)

func onShare(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	s := `\\localhost\` + strings.Replace(r, ":", "$", 1)
	if _, err := os.Stat(s); err != nil {
		t.Skipf("no share for the drive here: %v", err)
	}
	return s
}

func put(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target, at string) {
	t.Helper()
	if err := os.Symlink(target, at); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
}

// R4, A4, A6, A7 (specs/gh-586-link-targets): a .cg.json that leads elsewhere is
// there and can't be read; one that leads to a local file works.
func TestLinkedConfig(t *testing.T) {
	there := t.TempDir()
	put(t, there, "c.json", `{"type":"consigliere"}`)
	local, elsewhere := t.TempDir(), t.TempDir()
	symlink(t, filepath.Join(there, "c.json"), filepath.Join(local, ConfigFile))
	symlink(t, filepath.Join(onShare(t, there), "c.json"), filepath.Join(elsewhere, ConfigFile))

	if cfg, err := Inspect(local); cfg == nil || err != nil {
		t.Errorf("a local link: %v, %v", cfg, err)
	}
	if cfg, err := Inspect(elsewhere); cfg != nil || !Held(err) || !errors.Is(err, nofollow.ErrElsewhere) {
		t.Errorf("Inspect: %v, %v", cfg, err)
	}
	if cfg, err := Detect(elsewhere); cfg != nil || !errors.Is(err, nofollow.ErrElsewhere) {
		t.Errorf("Detect: %v, %v", cfg, err)
	}
	if root, _, err := FindRoot(elsewhere); root != "" || err == nil || !strings.Contains(err.Error(), filepath.Join(elsewhere, ConfigFile)) {
		t.Errorf("FindRoot: %q, %v", root, err)
	}
	if root, _, _, err := Locate(elsewhere); root != elsewhere || err == nil {
		t.Errorf("Locate: %q, %v", root, err)
	}
	// Windows itself may refuse to follow a link that is on a share. cg says what
	// a plain read says.
	onIt := onShare(t, there)
	symlink(t, filepath.Join(onIt, "c.json"), filepath.Join(there, ConfigFile))
	_, plain := os.ReadFile(filepath.Join(onIt, ConfigFile)) //nolint:gosec // a test fixture
	if cfg, err := Detect(onIt); (cfg != nil) != (plain == nil) || errors.Is(err, nofollow.ErrElsewhere) {
		t.Errorf("on the same share: %v, %v; a plain read: %v", cfg, err, plain)
	}
}

// R5, A5: a marker that leads elsewhere doesn't make a workspace.
func TestLinkedMarkers(t *testing.T) {
	markers := []string{"CLAUDE.md", filepath.Join("areas", "INDEX.md"), filepath.Join("projects", "TODO.md")}
	there := t.TempDir()
	for _, m := range markers {
		put(t, there, m, "x")
	}
	for _, linked := range append(markers, "areas") {
		for _, tc := range []struct {
			target string
			want   bool
		}{{there, true}, {onShare(t, there), false}} {
			dir := t.TempDir()
			for _, m := range markers {
				put(t, dir, m, "x")
			}
			if err := os.RemoveAll(filepath.Join(dir, linked)); err != nil {
				t.Fatal(err)
			}
			symlink(t, filepath.Join(tc.target, linked), filepath.Join(dir, linked))
			if got := HasStructuralMarkers(dir); got != tc.want {
				t.Errorf("%s, a link to %s: %v, want %v", linked, tc.target, got, tc.want)
			}
			// It may be a workspace, unless another marker is missing.
			if _, _, passed, _ := Locate(dir); passed == tc.want {
				t.Errorf("%s, a link to %s: passed %v", linked, tc.target, passed)
			}
			// For a hook it is one. The commands go on to the folder above.
			var marker *MarkerError
			root, _, passed, err := LocateForHook(dir)
			if root != dir || passed || errors.As(err, &marker) == tc.want {
				t.Errorf("%s, a link to %s: LocateForHook = %q, %v, %v", linked, tc.target, root, passed, err)
			}
			if marker != nil && !strings.HasPrefix(marker.File, linked) {
				t.Errorf("%s, a link to %s: names %s", linked, tc.target, marker.File)
			}
			if root, _, _, err := Locate(dir); (root == dir) != tc.want || err != nil {
				t.Errorf("%s, a link to %s: Locate = %q, %v", linked, tc.target, root, err)
			}
			missing := markers[0]
			if linked == missing {
				missing = markers[1]
			}
			if err := os.Remove(filepath.Join(dir, missing)); err != nil {
				t.Fatal(err)
			}
			if _, _, passed, _ := Locate(dir); passed {
				t.Errorf("%s, a link to %s, without %s: passed", linked, tc.target, missing)
			}
			if root, _, passed, err := LocateForHook(dir); root == dir || passed || err != nil {
				t.Errorf("%s, a link to %s, without %s: LocateForHook = %q, %v, %v", linked, tc.target, missing, root, passed, err)
			}
		}
	}
}

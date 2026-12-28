package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestInspectAndLocate(t *testing.T) {
	for _, tc := range []struct {
		name, body string // body "-" is no file
		want       error  // errAny: the file can't be read
	}{
		{"valid", `{"type":"consigliere"}`, nil},
		{"none", "-", ErrNoConfig},
		{"another type", `{"type":"other"}`, ErrOtherType},
		{"no type", `{}`, ErrOtherType},
		{"empty", " \n", errAny},
		{"null", "null", errAny},
		{"a list", "[]", errAny},
		{"a comma too many", `{"type":"consigliere",}`, errAny},
		{"a wrong value", `{"type":"consigliere","session":{"pruneDays":"7"}}`, errAny},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			sub := filepath.Join(dir, "a", "b")
			if err := os.MkdirAll(sub, 0o750); err != nil {
				t.Fatal(err)
			}
			if tc.body != "-" {
				if err := os.WriteFile(filepath.Join(dir, ConfigFile), []byte(tc.body), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			cfg, err := Inspect(dir)
			if (cfg != nil) != (tc.want == nil) || Unreadable(err) != errors.Is(tc.want, errAny) {
				t.Errorf("Inspect = %+v, %v", cfg, err)
			}
			if !errors.Is(tc.want, errAny) && !errors.Is(err, tc.want) {
				t.Errorf("Inspect: %v, want %v", err, tc.want)
			}

			root, cfg, _, err := Locate(sub)
			if found := root == dir; found != (tc.want == nil || errors.Is(tc.want, errAny)) {
				t.Errorf("Locate = %q, want the folder only when it has a workspace's file or an unreadable one", root)
			}
			if (cfg != nil) != (tc.want == nil) || (err != nil) != errors.Is(tc.want, errAny) {
				t.Errorf("Locate = %+v, %v", cfg, err)
			}
		})
	}
}

// errAny stands for any reason a file can't be read.
var errAny = errors.New("any")

// A folder with the structural markers is found without a .cg.json.
func TestLocateStructuralMarkers(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"CLAUDE.md", "areas/INDEX.md", "projects/TODO.md"} {
		p := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if root, cfg, _, err := Locate(filepath.Join(dir, "areas")); root != dir || cfg != nil || err != nil {
		t.Errorf("Locate = %q, %+v, %v, want %q", root, cfg, err, dir)
	}
}

// Only a folder that can't be looked at counts as passed on the way up, not one
// that is missing, has no .cg.json, or has another type's.
func TestLocatePassed(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(ConfigFile, `{"type":"consigliere"}`)
	write("plain/file", "x")
	write("other/"+ConfigFile, `{"type":"other"}`)
	for start, want := range map[string]bool{
		"":               false,
		"plain":          false,
		"gone/deeper":    false,
		"other":          false,
		"plain/file/sub": runtime.GOOS != "windows", // there it doesn't exist
	} {
		root, cfg, passed, err := Locate(filepath.Join(dir, filepath.FromSlash(start)))
		if root != dir || cfg == nil || err != nil || passed != want {
			t.Errorf("%q: Locate = %q, %+v, %v, %v, want passed %v", start, root, cfg, passed, err, want)
		}
	}
}

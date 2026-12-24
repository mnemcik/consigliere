package extension

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitx"
)

// #440 A1: which names are cg's.
func TestReserved(t *testing.T) {
	for name, want := range map[string]bool{
		"cg": true, "cg-": true, "cg-tmux": true, "cgx": false, "tmux": false, "my-cg-tmux": false, "c": false,
	} {
		if Reserved(name) != want {
			t.Errorf("Reserved(%q) = %v", name, !want)
		}
	}
}

// #440 A2: cg's repository in every accepted spelling, and nothing else.
func TestCgSourceSpellings(t *testing.T) {
	for _, base := range []string{
		"https://github.com/mnemcik/cg-extensions",
		"https://github.com:443/mnemcik/cg-extensions",
		"https://user@github.com/mnemcik/cg-extensions",
		"https://x-access-token:ghp_aB1.~-@github.com/mnemcik/cg-extensions",
		"HTTPS://GitHub.com/Mnemcik/CG-Extensions",
		"ssh://git@github.com/mnemcik/cg-extensions",
		"ssh://git@github.com:22/mnemcik/cg-extensions",
		"git@github.com:mnemcik/cg-extensions",
		"git@GITHUB.com:mnemcik/cg-extensions",
	} {
		for _, end := range []string{"", ".git", "/", ".git/"} {
			if !MayUseReserved(gitx.NewRepo(base + end)) {
				t.Errorf("%s isn't cg's", base+end)
			}
		}
	}
	for _, raw := range []string{
		"",
		"http://github.com/mnemcik/cg-extensions",
		"git://github.com/mnemcik/cg-extensions",
		"github.com/mnemcik/cg-extensions",
		"github.com:mnemcik/cg-extensions",
		"git@github-personal:mnemcik/cg-extensions",
		"root@github.com:mnemcik/cg-extensions",
		"ssh://github.com/mnemcik/cg-extensions",
		"ssh://git:x@github.com/mnemcik/cg-extensions",
		"https://github.com/someone/cg-extensions",
		"https://github.com/mnemcik/cg-extensions2",
		"https://github.com/mnemcik/cg-extensions/tree/main",
		"https://github.com/mnemcik/cg-extensions//",
		"https://github.com/mnemcik/cg-extensions.git.git",
		"https://github.com//mnemcik/cg-extensions",
		"https://github.com:8443/mnemcik/cg-extensions",
		"https://github.com:/mnemcik/cg-extensions",
		"ssh://git@github.com:443/mnemcik/cg-extensions",
		"git@github.com:/mnemcik/cg-extensions",
		"git@github.com:22/mnemcik/cg-extensions",
		"https://githubxcom/mnemcik/cg-extensions",
		"https://github.com.evil.example/mnemcik/cg-extensions",
		"https://evil.example/github.com/mnemcik/cg-extensions",
		// Read differently by different URL parsers.
		"https://github.com@evil.example/mnemcik/cg-extensions",
		"https://evil.example@github.com@evil.example/mnemcik/cg-extensions",
		"https://a@b@github.com/mnemcik/cg-extensions",
		"https://evil.example/@github.com/mnemcik/cg-extensions",
		"https://evil.example#@github.com/mnemcik/cg-extensions",
		"https://evil.example?@github.com/mnemcik/cg-extensions",
		`https://evil.example\@github.com/mnemcik/cg-extensions`,
		"https://evil.example%2F@github.com/mnemcik/cg-extensions",
		"https://@github.com/mnemcik/cg-extensions",
		"https://github.com/mnemcik/cg%2Dextensions",
		"https://github.com/mnemcik/cg-extensions?x",
		"https://github.com/mnemcik/cg-extensions#x",
		"https://github.com/mnemcik/cg-extensions ",
		" https://github.com/mnemcik/cg-extensions",
		"https://github.com/mnemcik/cg-extensions\n",
		"https://github.com/mnemci\u212a/cg-extensions", // the Kelvin sign folds to k
		"https://github.com/mnemcik/cg-exten\u017fions",
		"ext::https://github.com/mnemcik/cg-extensions",
	} {
		if MayUseReserved(gitx.NewRepo(raw)) {
			t.Errorf("%q is taken for cg's", raw)
		}
	}
}

// #440 A3: a file isn't a folder; git could read it as a bundle.
func TestMayUseReservedNeedsAFolder(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "x.bundle")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]struct{ use, keep bool }{
		dir:                        {true, true},
		filepath.Join(dir, "gone"): {false, true},
		file:                       {false, false},
	} {
		repo := gitx.NewRepo(p)
		if use, keep := MayUseReserved(repo), MayKeepReserved(repo); use != want.use || keep != want.keep {
			t.Errorf("%s: may use %v, may keep %v", p, use, keep)
		}
	}
}

// #440 A3: what counts as a folder on this machine.
func TestLocalFolder(t *testing.T) {
	yes := []string{"/tmp/ext", "file:///tmp/ext", "file://localhost/tmp/ext", "file:///tmp/my%20ext"}
	no := []string{
		"", "ext", "./ext", "../ext", "//server/share", `\\server\share`, `/\server\share`, `\/server/share`,
		"file:////server/share", "file://localhost//server/share", `file:///\server\share`,
		"file:///%2Fserver/share", "file://%2F%2Fserver/share", "file:///%5Cserver/share",
		"file://server/share", "file://localhost.evil.example/x", "file://localhost", "file://", "file:///a%zz", "file:///a%00b",
		"/tmp/link/../ext", "file:///tmp/link/%2E%2E/ext",
		"FILE:///tmp/ext", "file:/tmp/ext", "file::/tmp/ext", "https://example.com/x",
	}
	if runtime.GOOS == osWindows {
		yes = []string{`C:\ext`, "C:/ext", "c:/ext", "file:///C:/ext", "file://C:/ext", "file://localhost/C:/ext", "file:///C:/my%20ext"}
		no = append(no, "/tmp/ext", `\ext`, "C:ext", `\\?\C:\ext`, `\\?\UNC\server\share`, `\??\UNC\server\share`, `\\.\C:\ext`)
	} else {
		no = append(no, `C:\ext`, "C:/ext", "file://C:/ext") // git reads "C:/ext" as host C
	}
	for _, raw := range yes {
		if _, ok := localFolder(raw); !ok {
			t.Errorf("%q isn't local", raw)
		}
	}
	for _, raw := range no {
		if p, ok := localFolder(raw); ok {
			t.Errorf("%q is local: %q", raw, p)
		}
	}
}

// #440 B3: two spellings of one source, and two sources.
func TestSameSource(t *testing.T) {
	old := cgAddresses
	cgAddresses = append([]address{{"git.example.org", "cg/extensions"}}, old...)
	t.Cleanup(func() { cgAddresses = old })

	dir := t.TempDir()
	other := t.TempDir()
	slash := filepath.ToSlash(dir)
	fileURL := "file://" + slash
	if runtime.GOOS == osWindows {
		fileURL = "file:///" + slash
	}
	same := [][2]string{
		{"https://example.com/a/b", "https://example.com/a/b.git"},
		{"https://example.com/a/b", "https://Example.COM:443/a/b/"},
		{"https://example.com/a/b", "https://me:tok%40en@example.com/a/b"},
		{"https://example.com/a/b", "ssh://git@example.com/a/b"},
		{"https://example.com/a/b", "ssh://git@example.com:22/a/b.git"},
		{"https://example.com/a/b", "git@example.com:a/b.git"},
		{"https://example.com/a/b", "example.com:a/b"},
		{"https://example.com:8443/a/b", "https://me@example.com:8443/a/b.git"},
		{"https://github.com/mnemcik/cg-extensions", "git@github.com:Mnemcik/CG-extensions.git"},
		{"https://github.com/mnemcik/cg-extensions", "https://git.example.org/cg/extensions"},
		{"https://git.example.com/~u/r", "https://me@git.example.com:443/~u/r/"},
		{"https://example.com/a/~b", "git@example.com:a/~b.git"},
		{"ext::whatever x", "ext::whatever x"},
		{dir, dir + string(filepath.Separator)},
		{dir, slash},
		{dir, fileURL},
	}
	differ := [][2]string{
		{"https://example.com/a/b", "https://example.com/a/B"},
		{"https://example.com/a/b", "https://example.org/a/b"},
		{"https://example.com/a/b", "http://example.com/a/b"},
		{"https://example.com/a/b", "https://example.com:4430/a/b"},
		{"https://example.com:8443/a/b", "ssh://git@example.com:8443/a/b"},
		{"https://example.com/a/b", "https://example.com@evil.example/a/b"},
		{"https://example.com/a/b", "https://example.com/a/x/../b"},
		{"https://example.com/a/b", "https://example.com/a/b?x"},
		{"git@example.com:a/b", "git@example.com:/a/b"},
		{"git@example.com:~/b", "me@example.com:~/b"},
		{"ssh://git@example.com/~/b", "ssh://me@example.com/~/b"},
		{"https://github.com/mnemcik/cg-extensions", "https://github.com/someone/cg-extensions"},
		{dir, other},
		{dir, "https://example.com" + slash},
		{filepath.Join(dir, "gone"), filepath.Join(dir, "gone2")},
	}
	link := filepath.Join(other, "link")
	if err := os.Symlink(dir, link); err == nil {
		same = append(same, [2]string{dir, link})
	}
	for want, pairs := range map[bool][][2]string{true: same, false: differ} {
		for _, p := range pairs {
			for _, q := range [][2]string{p, {p[1], p[0]}} {
				if SameSource(gitx.NewRepo(q[0]), gitx.NewRepo(q[1])) != want {
					t.Errorf("SameSource(%q, %q) = %v", q[0], q[1], !want)
				}
			}
		}
	}
}

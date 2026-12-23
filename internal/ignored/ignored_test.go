package ignored

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const tag = cacheTag + "\n# a cache\n"

// tree writes files (a name ending in "/" is an empty folder) under root.
func tree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		dir := filepath.Dir(p)
		if strings.HasSuffix(name, "/") {
			dir = p
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if dir == p {
			continue
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func symlink(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("can't create links here: %v", err)
		}
		t.Fatal(err)
	}
}

func classifyOne(t *testing.T, worktree, main, name string) Path {
	t.Helper()
	got, err := Classify(worktree, main, []string{name})
	if err != nil || len(got) != 1 {
		t.Fatalf("Classify(%s) = %v, %v", name, got, err)
	}
	return got[0]
}

// B2, B11: the classes, by the rule and never by a name outside the table.
func TestClassify(t *testing.T) {
	big := strings.Repeat("x", 200<<10)
	for _, tc := range []struct {
		name     string
		wt, main map[string]string
		path     string
		want     Class
	}{
		{"same file", map[string]string{".env": "A=1"}, map[string]string{".env": "A=1"}, ".env", Identical},
		{"empty file", map[string]string{"e": ""}, map[string]string{"e": ""}, "e", Identical},
		{"other content", map[string]string{".env": "A=1"}, map[string]string{".env": "A=2"}, ".env", Undecided},
		{"other size", map[string]string{".env": "A=1"}, map[string]string{".env": "A=10"}, ".env", Undecided},
		{"big file", map[string]string{"b": big}, map[string]string{"b": big}, "b", Identical},
		{"big file, other end", map[string]string{"b": big + "1"}, map[string]string{"b": big + "2"}, "b", Undecided},
		{"only here", map[string]string{".env": "A=1"}, nil, ".env", Undecided},
		{"folder in main", map[string]string{"x": "1"}, map[string]string{"x/": ""}, "x", Undecided},
		{"file in main", map[string]string{"x/a": "1"}, map[string]string{"x": "1"}, "x/", Undecided},
		{"node_modules", map[string]string{"package.json": "{}", "node_modules/a/i.js": "1"}, nil, "node_modules/", Recreatable},
		{"node_modules alone", map[string]string{"node_modules/a/i.js": "1"}, nil, "node_modules/", Undecided},
		{"node_modules, folder beside", map[string]string{"package.json/": "", "node_modules/a": "1"}, nil, "node_modules/", Undecided},
		{"node_modules, other case beside", map[string]string{"Package.json": "{}", "node_modules/a": "1"}, nil, "node_modules/", Undecided},
		{"node_modules file", map[string]string{"package.json": "{}", "node_modules": "1"}, nil, "node_modules", Undecided},
		{"nested node_modules", map[string]string{"out/package.json": "{}", "out/node_modules/a": "1"}, map[string]string{"out/package.json": "{}"}, "out/", Recreatable},
		{"pycache", map[string]string{"src/__pycache__/a.pyc": "1"}, nil, "src/__pycache__/", Recreatable},
		{"pycache, other case", map[string]string{"__PyCache__/a.pyc": "1"}, nil, "__PyCache__/", Undecided},
		{"tagged cache", map[string]string{"c/CACHEDIR.TAG": tag, "c/x": "1"}, nil, "c/", Recreatable},
		{"tag without signature", map[string]string{"c/CACHEDIR.TAG": "Signature: 0", "c/x": "1"}, nil, "c/", Undecided},
		{"long tag without signature", map[string]string{"c/CACHEDIR.TAG": strings.Repeat("x", 99)}, nil, "c/", Undecided},
		{"empty tag", map[string]string{"c/CACHEDIR.TAG": ""}, nil, "c/", Undecided},
		{"tag in another case", map[string]string{"c/cachedir.tag": tag}, nil, "c/", Undecided},
		{"tag below", map[string]string{"c/x": "1", "c/d/CACHEDIR.TAG": tag}, nil, "c/", Undecided},
		{"DS_Store", map[string]string{"a/.DS_Store": "1"}, nil, "a/.DS_Store", Recreatable},
		{"DS_Store folder", map[string]string{".DS_Store/a": "1"}, nil, ".DS_Store/", Undecided},
		{"build", map[string]string{"build/a": "1"}, nil, "build/", Undecided},
		{"dist", map[string]string{"dist/a": "1"}, nil, "dist/", Undecided},
		{"empty folder", map[string]string{"build/": ""}, nil, "build/", Recreatable},
		{"only empty folders", map[string]string{"build/a/b/": ""}, nil, "build/", Recreatable},
		{"identical folder", map[string]string{"d/a": "1", "d/e/b": "2"}, map[string]string{"d/a": "1", "d/e/b": "2", "d/more": "3"}, "d/", Identical},
		{"mixed folder", map[string]string{"d/a": "1", "d/.DS_Store": "2"}, map[string]string{"d/a": "1"}, "d/", Recreatable},
		{"one unclear, deep", map[string]string{"d/a": "1", "d/e/f/note": "2"}, map[string]string{"d/a": "1"}, "d/", Undecided},
		{"gone", nil, nil, "gone", Undecided},
		{"outside", map[string]string{"../a": "1"}, nil, "../a", Undecided},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := t.TempDir()
			wt, main := filepath.Join(base, "wt"), filepath.Join(base, "main")
			tree(t, base, map[string]string{"wt/": "", "main/": ""})
			tree(t, wt, tc.wt)
			tree(t, main, tc.main)
			if got := classifyOne(t, wt, main, tc.path); got.Class != tc.want || got.Detail == "" {
				t.Errorf("%s = %s (%s), want %s", tc.path, got.Class, got.Detail, tc.want)
			}
			if got := classifyOne(t, wt, "", tc.path); got.Class == Identical {
				t.Errorf("%s is identical without a main checkout", tc.path)
			}
		})
	}
}

// Permissions don't count.
func TestClassifyIgnoresPermissions(t *testing.T) {
	base := t.TempDir()
	wt, main := filepath.Join(base, "wt"), filepath.Join(base, "main")
	tree(t, wt, map[string]string{"run": "1"})
	tree(t, main, map[string]string{"run": "1"})
	if err := os.Chmod(filepath.Join(wt, "run"), 0o400); err != nil {
		t.Fatal(err)
	}
	if got := classifyOne(t, wt, main, "run"); got.Class != Identical {
		t.Errorf("got %s (%s)", got.Class, got.Detail)
	}
}

// B3: a folder's detail names up to five undecided entries, in name order.
func TestClassifyDetail(t *testing.T) {
	wt := t.TempDir()
	tree(t, wt, map[string]string{
		"five/e": "", "five/d": "", "five/c/x": "", "five/b": "", "five/a": "", "five/.DS_Store": "",
		"seven/1": "", "seven/2": "", "seven/3": "", "seven/4": "", "seven/5": "", "seven/6": "", "seven/7": "",
	})
	if got, want := classifyOne(t, wt, "", "five/").Detail, "undecided in it: a, b, c/, d, e"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got, want := classifyOne(t, wt, "", "seven/").Detail, "undecided in it: 1, 2, 3, 4, 5 and 2 more"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// B10: a link is identical only to the same link, and the main checkout's place
// for a path is never reached through a link.
func TestClassifyLinks(t *testing.T) {
	base := t.TempDir()
	wt, main := filepath.Join(base, "wt"), filepath.Join(base, "main")
	tree(t, wt, map[string]string{"file": "1", "dir/a": "1", "back/a": "1", "deep/in/a": "1", "up/sub/a": "1", "cache/x": "1", "real.tag": tag})
	tree(t, main, map[string]string{"target": "1", "elsewhere/a": "1", "elsewhere/sub/a": "1", "deep/": ""})
	symlink(t, "target", filepath.Join(wt, "same"))
	symlink(t, "target", filepath.Join(main, "same"))
	symlink(t, "target", filepath.Join(wt, "other"))
	symlink(t, "elsewhere", filepath.Join(main, "other"))
	symlink(t, "target", filepath.Join(wt, "alone"))
	symlink(t, filepath.Join(main, "target"), filepath.Join(wt, "target"))
	symlink(t, "target", filepath.Join(main, "file"))
	symlink(t, "elsewhere", filepath.Join(main, "dir"))
	symlink(t, "elsewhere", filepath.Join(main, "up"))
	symlink(t, "file", filepath.Join(wt, ".DS_Store"))
	symlink(t, filepath.Join(wt, "back"), filepath.Join(main, "back"))
	symlink(t, filepath.Join(wt, "deep", "in"), filepath.Join(main, "deep", "in"))
	symlink(t, filepath.Join("..", "real.tag"), filepath.Join(wt, "cache", "CACHEDIR.TAG"))
	for name, want := range map[string]Class{
		"same": Identical, "other": Undecided, "alone": Undecided, "target": Undecided, "file": Undecided,
		"dir/": Undecided, "dir/a": Undecided, "back/": Undecided, "back/a": Undecided,
		"deep/in/a": Undecided, "up/sub/a": Undecided, ".DS_Store": Undecided, "deep/": Undecided, "cache/": Undecided,
	} {
		if got := classifyOne(t, wt, main, name); got.Class != want {
			t.Errorf("%s = %s (%s), want %s", name, got.Class, got.Detail, want)
		}
	}
}

// A worktree inside the main checkout, or around it, is never its own copy.
// A folder that is a repository of its own is never recreatable by its name or mark.
func TestClassifyRepository(t *testing.T) {
	wt := t.TempDir()
	tree(t, wt, map[string]string{
		"package.json": "{}", "node_modules/.git/HEAD": "x", "__pycache__/.git/HEAD": "x",
		"cache/CACHEDIR.TAG": tag, "cache/.git": "gitdir: elsewhere",
		"repo/.git/CACHEDIR.TAG": tag, "repo/.git/HEAD": "x", "other/.git/refs/__pycache__/x": "x",
	})
	for _, name := range []string{"node_modules/", "__pycache__/", "cache/", "repo/", "other/"} {
		if p := classifyOne(t, wt, "", name); p.Class != Undecided || !strings.Contains(p.Detail, ".git") {
			t.Errorf("got %+v", p)
		}
	}
}

// A folder above the path that became a link since git listed it leads elsewhere, here
// to the main checkout's own copy.
func TestClassifyFolderReplaced(t *testing.T) {
	wt, main := t.TempDir(), t.TempDir()
	tree(t, main, map[string]string{"d/in/a.env": "x"})
	symlink(t, filepath.Join(main, "d"), filepath.Join(wt, "d"))
	if p := classifyOne(t, wt, main, "d/in/a.env"); p.Class != Undecided {
		t.Errorf("got %+v", p)
	}
}

func TestClassifyNestedCheckouts(t *testing.T) {
	main := t.TempDir()
	wt := filepath.Join(main, "trees", "one")
	tree(t, wt, map[string]string{"note": "1", "trees/one/note": "1", ".env": "1"})
	tree(t, main, map[string]string{".env": "1"})
	for name, want := range map[string]Class{"trees/one/note": Undecided, "trees/": Undecided, ".env": Identical} {
		if got := classifyOne(t, wt, main, name); got.Class != want {
			t.Errorf("%s = %s (%s), want %s", name, got.Class, got.Detail, want)
		}
	}
	tree(t, wt, map[string]string{"main/.env": "1"})
	if got := classifyOne(t, wt, filepath.Join(wt, "main"), ".env"); got.Class != Undecided {
		t.Errorf("a main checkout inside the worktree: .env = %s", got.Class)
	}
}

// What cg can't read is undecided.
func TestClassifyUnreadable(t *testing.T) {
	if runtime.GOOS == "windows" || os.Getuid() == 0 {
		t.Skip("permissions don't stop reading here")
	}
	base := t.TempDir()
	wt, main := filepath.Join(base, "wt"), filepath.Join(base, "main")
	tree(t, wt, map[string]string{"f": "1", "d/a": "1"})
	tree(t, main, map[string]string{"f": "1", "d/a": "1"})
	for _, p := range []string{filepath.Join(wt, "f"), filepath.Join(wt, "d")} {
		if err := os.Chmod(p, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(p, 0o700) }) //nolint:gosec // a folder needs x to be deleted
	}
	for _, name := range []string{"f", "d/"} {
		if got := classifyOne(t, wt, main, name); got.Class != Undecided || !strings.Contains(got.Detail, "permission denied") {
			t.Errorf("%s = %s (%s)", name, got.Class, got.Detail)
		}
	}
}

// B4 and the matching of --discard.
func TestPathNames(t *testing.T) {
	dir, file, odd := Path{Name: "build/"}, Path{Name: "a?b"}, Path{Name: "a\nb"}
	for _, tc := range []struct {
		p    *Path
		arg  string
		want bool
	}{
		{&dir, "build", true}, {&dir, "build/", true}, {&dir, "build//", false}, {&dir, "./build", false}, {&dir, "buil", false},
		{&dir, "", false}, {&dir, "build/x", false}, {&file, "a?b", true}, {&file, "a?b/", false}, {&odd, "a?b", false}, {&odd, "a\nb", false},
	} {
		if got := tc.p.NamedBy(tc.arg); got != tc.want {
			t.Errorf("%q named by %q = %v, want %v", tc.p.Name, tc.arg, got, tc.want)
		}
	}
	nested := Path{Name: "a/b/"}
	if got := nested.NamedBy(`a\b`); got != (runtime.GOOS == "windows") {
		t.Errorf(`a/b/ named by a\b = %v`, got)
	}

	wt := t.TempDir()
	got := classifyOne(t, wt, "", "x\ty\n")
	if line := got.Line(); strings.Count(line, "\t") != 2 || strings.Contains(line, "\n") || !strings.Contains(line, "--discard can't name it") {
		t.Errorf("line = %q", line)
	}
}

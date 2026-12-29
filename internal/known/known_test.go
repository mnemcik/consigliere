package known

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitx"
)

// configHome gives the test a config folder of its own.
func configHome(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	return dir
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	if !gitx.Available() {
		t.Skip("git not available")
	}
	if out, err := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...).CombinedOutput(); err != nil { //nolint:gosec // fixed test commands
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// repo is a repository with a workspace folder ws below its top, and a linked
// worktree of it.
func repo(t *testing.T) (main, linked string) {
	t.Helper()
	main = filepath.Join(t.TempDir(), "main")
	mkdir(t, filepath.Join(main, "ws"))
	write(t, filepath.Join(main, "ws", "f"), "x")
	git(t, main, "init", "-q")
	git(t, main, "add", "-A")
	git(t, main, "commit", "-qm", "i")
	linked = filepath.Join(t.TempDir(), "linked")
	git(t, main, "worktree", "add", "-q", "-b", "wt", linked)
	return main, linked
}

func mkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil { //nolint:gosec // a test fixture
		t.Fatal(err)
	}
}

func record(t *testing.T, root string) {
	t.Helper()
	if err := Record(root); err != nil {
		t.Fatal(err)
	}
}

func wantKnown(t *testing.T, what, root string, want bool) {
	t.Helper()
	if got := Is(root); got != want {
		t.Errorf("%s: known = %v, want %v (place %+v)", what, got, want, PlaceOf(root))
	}
}

// R3, A4: all checkouts of a repository are one entry, by the workspace's place
// in it, whichever of them was recorded.
func TestCheckoutsAreOneWorkspace(t *testing.T) {
	main, linked := repo(t)
	for _, tc := range []struct{ name, recorded, other, not string }{
		{"top, from the main checkout", main, linked, filepath.Join(main, "ws")},
		{"top, from the linked worktree", linked, main, filepath.Join(linked, "ws")},
		{"below the top, from the main checkout", filepath.Join(main, "ws"), filepath.Join(linked, "ws"), linked},
		{"below the top, from the linked worktree", filepath.Join(linked, "ws"), filepath.Join(main, "ws"), main},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := configHome(t)
			wantKnown(t, "before", tc.recorded, false)
			record(t, tc.recorded)
			record(t, tc.other) // the same: no second entry
			wantKnown(t, "recorded", tc.recorded, true)
			wantKnown(t, "its other checkout", tc.other, true)
			wantKnown(t, "another workspace of the repository", tc.not, false)
			if files, _ := os.ReadDir(filepath.Join(home, "consigliere", "known-workspaces")); len(files) != 1 {
				t.Errorf("%d entries, want 1: %v", len(files), files)
			}
		})
	}
}

// R3, A4, A10: a folder can't pass itself off as a checkout of a known repository.
func TestPlantedCheckoutIsNotKnown(t *testing.T) {
	main, linked := repo(t)
	configHome(t)
	record(t, main)
	pointer, err := os.ReadFile(filepath.Join(linked, ".git")) //nolint:gosec // a test fixture
	if err != nil {
		t.Fatal(err)
	}
	planted := func(name string, setUp func(dir string)) {
		dir := filepath.Join(t.TempDir(), "planted")
		mkdir(t, dir)
		setUp(dir)
		wantKnown(t, name, dir, false)
	}
	planted("a .git file naming one of its worktrees", func(dir string) { write(t, filepath.Join(dir, ".git"), string(pointer)) })
	planted("a .git file naming its git folder", func(dir string) {
		write(t, filepath.Join(dir, ".git"), "gitdir: "+filepath.ToSlash(filepath.Join(main, ".git"))+"\n")
	})
	planted("a git folder of its own that names the known one as common", func(dir string) {
		gd := filepath.Join(dir, "gd")
		mkdir(t, gd)
		write(t, filepath.Join(gd, "commondir"), filepath.ToSlash(filepath.Join(main, ".git")))
		write(t, filepath.Join(gd, "gitdir"), filepath.ToSlash(filepath.Join(dir, ".git")))
		write(t, filepath.Join(dir, ".git"), "gitdir: gd\n")
	})
	planted("a repository of its own", func(dir string) { git(t, dir, "init", "-q") })
	for _, target := range []string{filepath.Join(main, ".git"), filepath.Join(linked, ".git")} {
		planted("a .git that is a link to "+target, func(dir string) {
			if err := os.Symlink(target, filepath.Join(dir, ".git")); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}
		})
	}
	if runtime.GOOS == "windows" {
		planted("a .git that is a junction", func(dir string) {
			if out, err := exec.CommandContext(t.Context(), "cmd", "/c", "mklink", "/J", filepath.Join(dir, ".git"), filepath.Join(main, ".git")).CombinedOutput(); err != nil { //nolint:gosec // a test fixture
				t.Fatalf("mklink: %v\n%s", err, out)
			}
		})
	}
	// A known folder outside git, and in it a checkout that names it as its shared
	// git folder: first as it is, then with what a git folder has.
	folder := filepath.Join(t.TempDir(), "folder")
	inside := filepath.Join(folder, "worktrees", "w")
	mkdir(t, inside)
	record(t, folder)
	write(t, filepath.Join(inside, ".git"), "gitdir: .\n")
	write(t, filepath.Join(inside, "commondir"), "../..\n")
	write(t, filepath.Join(inside, "gitdir"), ".git\n")
	if c := LookAt(inside); !c.In(folder) || !SamePath(c.CommonDir(), folder) {
		t.Fatal("the checkout doesn't name the folder")
	}
	wantKnown(t, "a shared git folder that isn't one", inside, false)
	if p := PlaceOf(inside); p.Kind != kindFolder {
		t.Errorf("a shared git folder that isn't one: place %+v", p)
	}
	write(t, filepath.Join(folder, "HEAD"), "ref: refs/heads/main\n")
	mkdir(t, filepath.Join(folder, "objects"))
	mkdir(t, filepath.Join(folder, "refs"))
	wantKnown(t, "a shared git folder that is recorded as a folder", inside, false)
	wantKnown(t, "the folder itself", folder, true)
	home := configHome(t)
	record(t, inside)
	wantKnown(t, "the checkout, recorded", inside, true)
	wantKnown(t, "the folder, when only the checkout is recorded", folder, false)
	record(t, folder) // it doesn't replace the checkout's entry
	wantKnown(t, "the folder, recorded too", folder, true)
	wantKnown(t, "the checkout, beside it", inside, true)
	if files, _ := os.ReadDir(filepath.Join(home, "consigliere", "known-workspaces")); len(files) != 2 {
		t.Errorf("%d entries, want 2: %v", len(files), files)
	}
	configHome(t)
	record(t, main)

	wantKnown(t, "a folder without a .git inside the known one", filepath.Join(main, "ws"), false)
}

// R3: outside git the folder itself counts, whatever the spelling.
func TestFolderOutsideGit(t *testing.T) {
	configHome(t)
	dir, other := t.TempDir(), t.TempDir()
	record(t, dir)
	wantKnown(t, "recorded", dir, true)
	wantKnown(t, "another folder", other, false)
	link := filepath.Join(other, "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	wantKnown(t, "through a link", link, true)
}

// R4, A5: no config folder means that nothing is known, and an entry planted
// where a relative one would lead isn't read.
func TestNoConfigFolder(t *testing.T) {
	dir := t.TempDir()
	home := configHome(t)
	record(t, dir)
	t.Chdir(filepath.Dir(home))
	t.Setenv("XDG_CONFIG_HOME", filepath.Base(home))
	wantKnown(t, "a relative XDG_CONFIG_HOME", dir, false)
	if err := Record(dir); err == nil {
		t.Error("Record with a relative XDG_CONFIG_HOME: no error")
	}
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	t.Setenv("USERPROFILE", "")
	wantKnown(t, "no home folder", dir, false)
	if err := Record(dir); err == nil {
		t.Error("Record without a home folder: no error")
	}
}

// R5, A5: a damaged entry says nothing, doesn't hide the others, and is
// replaced by the next record; a file in the folder's place is an error.
func TestDamagedEntries(t *testing.T) {
	home := configHome(t)
	dir, other := t.TempDir(), t.TempDir()
	record(t, dir)
	entries := filepath.Join(home, "consigliere", "known-workspaces")
	files, err := os.ReadDir(entries)
	if err != nil || len(files) != 1 {
		t.Fatalf("entries: %v %v", files, err)
	}
	place := PlaceOf(dir)
	kindless := `{"dir":"` + place.Dir + `","path":""}`
	unknown := `{"dir":"` + place.Dir + `","path":"","kind":"other"}`
	for _, content := range []string{"", "null", "[]", `{"dir":`, `{"dir":7}`, `{"dir":""}`, kindless, unknown, `{"dir":".","path":""}`} {
		write(t, filepath.Join(entries, files[0].Name()), content)
		wantKnown(t, "damaged: "+content, dir, false)
	}
	record(t, other)
	wantKnown(t, "beside a damaged one", other, true)
	write(t, filepath.Join(entries, "older.json"), kindless) // under another name
	wantKnown(t, "an entry without a kind", dir, false)
	record(t, dir)
	wantKnown(t, "recorded again", dir, true)

	home = configHome(t)
	mkdir(t, filepath.Join(home, "consigliere"))
	write(t, filepath.Join(home, "consigliere", "known-workspaces"), "")
	wantKnown(t, "a file in the folder's place", dir, false)
	if err := Record(dir); err == nil {
		t.Error("Record with a file in the folder's place: no error")
	}
}

// R4, A6: sessions that start at once don't undo each other's entries.
func TestRecordedAtTheSameTime(t *testing.T) {
	configHome(t)
	dirs := make([]string, 8)
	for i := range dirs {
		dirs[i] = t.TempDir()
	}
	var wg sync.WaitGroup
	for _, d := range append(dirs, dirs...) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := Record(d); err != nil {
				t.Errorf("Record: %v", err)
			}
		}()
	}
	wg.Wait()
	for _, d := range dirs {
		wantKnown(t, d, d, true)
	}
}

// R4: only the user can read the entries.
func TestEntriesArePrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("file modes on Windows: only the read-only bit exists")
	}
	home := configHome(t)
	record(t, t.TempDir())
	entries := filepath.Join(home, "consigliere", "known-workspaces")
	files, err := os.ReadDir(entries)
	if err != nil || len(files) != 1 {
		t.Fatalf("entries: %v %v", files, err)
	}
	for p, want := range map[string]os.FileMode{entries: 0o700, filepath.Join(entries, files[0].Name()): 0o600} {
		if info, err := os.Stat(p); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: mode %v (%v), want %v", p, info.Mode().Perm(), err, want)
		}
	}
}

// R4: a path that JSON would change isn't recorded: the entry would name another
// folder.
func TestPathThatIsNotUTF8(t *testing.T) {
	home := configHome(t)
	if err := Record(t.TempDir() + "\xff"); err == nil {
		t.Error("no error")
	}
	if _, err := os.Stat(filepath.Join(home, "consigliere")); err == nil {
		t.Error("something was written")
	}
}

// R5, A5: an entry that can't be read says nothing and doesn't hide the others.
func TestUnreadableEntry(t *testing.T) {
	home := configHome(t)
	dir, other := t.TempDir(), t.TempDir()
	record(t, dir)
	entries := filepath.Join(home, "consigliere", "known-workspaces")
	files, err := os.ReadDir(entries)
	if err != nil || len(files) != 1 {
		t.Fatalf("entries: %v %v", files, err)
	}
	// A folder in the entry's place: unreadable on every platform, for root too.
	entry := filepath.Join(entries, files[0].Name())
	if err := os.Remove(entry); err != nil {
		t.Fatal(err)
	}
	mkdir(t, entry)
	record(t, other)
	wantKnown(t, "unreadable", dir, false)
	wantKnown(t, "beside an unreadable one", other, true)
}

// A lookup touches no recorded folder but one that is spelled like the workspace:
// another one can be on a drive that doesn't answer.
func TestLookupTouchesNoOtherFolder(t *testing.T) {
	configHome(t)
	main, linked := repo(t)
	other, dir := t.TempDir(), t.TempDir()
	for _, r := range []string{main, other, dir} {
		record(t, r)
	}
	var looked []string
	t.Cleanup(func() { evalSymlinks = filepath.EvalSymlinks })
	evalSymlinks = func(p string) (string, error) {
		looked = append(looked, p)
		return filepath.EvalSymlinks(p)
	}
	for _, tc := range []struct {
		root   string
		want   bool
		others []string
	}{
		{dir, true, []string{main, other}},
		{linked, true, []string{dir, other}},
		{t.TempDir(), false, []string{main, dir, other}},
	} {
		looked = nil
		wantKnown(t, "looked up", tc.root, tc.want)
		if len(looked) == 0 {
			t.Fatal("nothing is counted")
		}
		for _, o := range tc.others {
			r, err := filepath.EvalSymlinks(o)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range looked {
				if p == o || p == r || p == filepath.Join(r, ".git") {
					t.Errorf("looking up %s touched the recorded %s", tc.root, p)
				}
			}
		}
	}
}

// What is compared must still be the entry that was looked at, a folder or a file:
// a link put in its place meanwhile counts for nothing.
func TestCheckoutSwappedAfterTheLook(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("os.SameFile looks the path up again on Windows")
	}
	main, linked := repo(t)
	common := filepath.Join(main, ".git")
	pointer, err := os.ReadFile(filepath.Join(linked, ".git")) //nolint:gosec // a test fixture
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		setUp  func(dir string)
		target string
	}{
		"a folder": {func(dir string) { git(t, dir, "init", "-q") }, common},
		"a file":   {func(dir string) { write(t, filepath.Join(dir, ".git"), string(pointer)) }, filepath.Join(linked, ".git")},
	} {
		dir := t.TempDir()
		tc.setUp(dir)
		c := LookAt(dir)
		dotGit := filepath.Join(dir, ".git")
		if err := os.Rename(dotGit, filepath.Join(dir, "away")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(tc.target, dotGit); err != nil {
			t.Fatal(err)
		}
		if c.In(common) {
			t.Errorf("a link put in the place of %s counts", name)
		}
	}
}

// R3: a repository that was moved, with a link left at its old place, and used at
// the new one: its linked worktree still names the old place, and is known.
func TestWorktreeOfAMovedRepository(t *testing.T) {
	configHome(t)
	main, linked := repo(t)
	moved := filepath.Join(t.TempDir(), "moved")
	if err := os.Rename(main, moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, main); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	record(t, moved)
	wantKnown(t, "the linked worktree", linked, true)
}

// R3 (#586): the main checkout and the worktrees of a bare repository have the
// shared git folder as their place; one that lost a part of it doesn't.
func TestSharedGitFolder(t *testing.T) {
	configHome(t)
	main, linked := repo(t)
	bare := filepath.Join(t.TempDir(), "bare.git")
	git(t, main, "clone", "-q", "--bare", main, bare)
	a, b := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	git(t, bare, "worktree", "add", "-q", "-b", "a", a)
	git(t, bare, "worktree", "add", "-q", "-b", "b", b)
	record(t, a)
	wantKnown(t, "another worktree of a bare repository", b, true)
	for _, dir := range []string{main, linked, a} {
		if p := PlaceOf(dir); p.Kind != kindRepository {
			t.Errorf("%s: place %+v", dir, p)
		}
	}
	for _, part := range []string{"HEAD", "objects", "refs"} {
		at := filepath.Join(main, ".git", part)
		if err := os.Rename(at, at+".away"); err != nil {
			t.Fatal(err)
		}
		for _, dir := range []string{main, linked} {
			if p := PlaceOf(dir); p.Kind != kindFolder {
				t.Errorf("without %s, %s: place %+v", part, dir, p)
			}
		}
		if err := os.Rename(at+".away", at); err != nil {
			t.Fatal(err)
		}
	}
}

// R8 (#586): the paths in a git folder are read from where that folder really is,
// so a repository's own worktree with relative paths is known, and a folder that
// reaches the git folder through a link isn't.
func TestRelativePathsInTheGitFolder(t *testing.T) {
	configHome(t)
	main, linked := repo(t)
	common := filepath.Join(main, ".git")
	entries, err := os.ReadDir(filepath.Join(common, "worktrees"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("worktrees: %v %v", entries, err)
	}
	entry := filepath.Join(common, "worktrees", entries[0].Name())
	relative := func(from, to string) string {
		r, err := filepath.Rel(from, to)
		if err != nil {
			t.Fatal(err)
		}
		return filepath.ToSlash(r)
	}
	write(t, filepath.Join(linked, ".git"), "gitdir: "+relative(linked, entry)+"\n")
	write(t, filepath.Join(entry, "gitdir"), relative(entry, filepath.Join(linked, ".git"))+"\n")
	record(t, main)
	wantKnown(t, "the linked worktree", linked, true)

	// The same relative path, seen from a link in another folder, leads to that folder.
	write(t, filepath.Join(entry, "gitdir"), "../../../../planted/.git\n")
	planted := filepath.Join(t.TempDir(), "planted")
	mkdir(t, planted)
	if err := os.Symlink(common, filepath.Join(planted, "g")); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	write(t, filepath.Join(planted, ".git"), "gitdir: g/worktrees/"+entries[0].Name()+"\n")
	wantKnown(t, "through a link to the git folder", planted, false)
	if c := LookAt(planted); c.In(common) {
		t.Error("through a link to the git folder: it belongs to the repository")
	}
}

// R1a (specs/gh-586-link-targets): cg checks that a resolved folder is the folder it was
// given. Not parallel: it changes what a path resolves to.
func TestResolvedFolderIsTheOneGiven(t *testing.T) {
	configHome(t)
	dir := t.TempDir()
	ws, other, link := filepath.Join(dir, "ws"), filepath.Join(dir, "other"), filepath.Join(dir, "link")
	mkdir(t, ws)
	mkdir(t, other)
	record(t, ws)
	wantKnown(t, "another folder", other, false)
	if err := os.Symlink(ws, link); err != nil {
		t.Logf("no symlinks here: %v", err)
	} else {
		wantKnown(t, "a link to the workspace", link, true)
	}
	t.Cleanup(func() { evalSymlinks = filepath.EvalSymlinks })
	evalSymlinks = func(p string) (string, error) {
		if p == other {
			p = ws
		}
		return filepath.EvalSymlinks(p)
	}
	wantKnown(t, "a folder that resolves to the workspace and isn't it", other, false)
	if p := PlaceOf(other); p.Kind != kindFolder || p.Dir != filepath.ToSlash(other) {
		t.Errorf("place %+v", p)
	}
	wantKnown(t, "the workspace", ws, true)
}

// SamePath opens the paths it was given, not what they resolve to: on Windows that can
// have names that nobody has checked. Not parallel: it changes what a path resolves to.
func TestSamePathOpensTheGivenPaths(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	mkdir(t, a)
	mkdir(t, b)
	t.Cleanup(func() { evalSymlinks = filepath.EvalSymlinks })
	evalSymlinks = func(string) (string, error) { return filepath.Join(dir, "none"), nil }
	if !SamePath(a, a) {
		t.Error("the resolved path was opened")
	}
	if SamePath(a, b) {
		t.Error("two folders are one")
	}
}

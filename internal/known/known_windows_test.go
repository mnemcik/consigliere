package known

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// R7, A6 (#586): what a local checkout's files name on another machine, or as a
// device path, isn't looked up: a machine that doesn't answer would hold up every
// hook.
func TestPathsElsewhereAreNotLookedUp(t *testing.T) {
	const local, share = `C:\w`, `\\localhost\C$\w`
	for _, tc := range []struct{ path, base, want string }{
		{"//192.0.2.1/share/r", local, ""},
		{`\\192.0.2.1\share\r`, local, ""},
		{`\\?\UNC\192.0.2.1\share\r`, local, ""},
		{`\\?\C:\r`, local, ""},
		{`\\.\pipe\r`, local, ""},
		{`\??\UNC\192.0.2.1\share\r`, local, ""},
		{"//localhost/no-other/r", share, ""},
		{"//LOCALHOST/c$/r", share, `\\LOCALHOST\c$\r`},
		{"../r", share, `\\localhost\C$\r`},
		{"../r", local, `C:\r`},
		{`\r`, local, `C:\w\r`},
		{"/r", share, `\\localhost\C$\w\r`},
		{"D:/r", local, `D:\r`},
		{"D:/r", share, `D:\r`},
	} {
		if got := pointer([]byte(tc.path+"\n"), "", tc.base); got != tc.want {
			t.Errorf("%s in %s: %q, want %q", tc.path, tc.base, got, tc.want)
		}
	}
}

// R7, A6 (#586): a linked worktree is known when its repository is on the same share.
func TestWorktreeOnAShare(t *testing.T) {
	configHome(t)
	main, linked := repo(t)
	onShare := func(p string) string {
		r, err := filepath.EvalSymlinks(p)
		if err != nil {
			t.Fatal(err)
		}
		return `\\localhost\` + strings.Replace(r, ":", "$", 1)
	}
	smain, slinked := onShare(main), onShare(linked)
	if _, err := os.Stat(smain); err != nil {
		t.Skipf("no share for the drive here: %v", err)
	}
	names, err := os.ReadDir(filepath.Join(main, ".git", "worktrees"))
	if err != nil || len(names) != 1 {
		t.Fatalf("worktrees: %v %v", names, err)
	}
	entry := filepath.Join(".git", "worktrees", names[0].Name())
	write(t, filepath.Join(linked, ".git"), "gitdir: "+filepath.ToSlash(filepath.Join(smain, entry))+"\n")
	write(t, filepath.Join(main, entry, "gitdir"), filepath.ToSlash(filepath.Join(slinked, ".git"))+"\n")

	record(t, smain)
	wantKnown(t, "the main checkout", smain, true)
	wantKnown(t, "the linked worktree", slinked, true)
	if c := LookAt(linked); c.CommonDir() != "" {
		t.Errorf("a local checkout's folder on a share was looked up: %q", c.CommonDir())
	}
}

// onShare is the folder or file p, spelled as on a share of this machine.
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

func symlink(t *testing.T, target, at string) {
	t.Helper()
	if err := os.Symlink(target, at); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
}

func junction(t *testing.T, target, at string) {
	t.Helper()
	if out, err := exec.CommandContext(t.Context(), "cmd", "/c", "mklink", "/J", at, target).CombinedOutput(); err != nil { //nolint:gosec // a test fixture
		t.Fatalf("junction: %v %s", err, out)
	}
}

// replace puts a link to its own content on the share in the place of p.
func replace(t *testing.T, p string) {
	t.Helper()
	away := p + ".away"
	if err := os.Rename(p, away); err != nil {
		t.Fatal(err)
	}
	symlink(t, onShare(t, away), p)
}

// R3, A1, A2, A3 (specs/gh-586-link-targets): cg takes nothing from where a link
// leads elsewhere. Everything it leads to is a real repository.
func TestLinksElsewhereAreNotFollowed(t *testing.T) {
	const entry = "worktrees"
	// at makes dir's .git name the linked worktree's git folder through name.
	at := func(t *testing.T, dir, main, name string) {
		t.Helper()
		names, err := os.ReadDir(filepath.Join(main, ".git", entry))
		if err != nil || len(names) != 1 {
			t.Fatalf("worktrees: %v %v", names, err)
		}
		write(t, filepath.Join(dir, ".git"), "gitdir: "+name+"/.git/worktrees/"+names[0].Name()+"\n")
	}
	none := func(t *testing.T, dir string) {
		t.Helper()
		if c := LookAt(dir); c.isDir || c.gitDir != "" || c.CommonDir() != "" {
			t.Errorf("isDir %v, git folder %q, common %q", c.isDir, c.gitDir, c.CommonDir())
		}
	}
	for name, tc := range map[string]func(t *testing.T, dir, main, linked string){
		".git, to a folder": func(t *testing.T, dir, main, _ string) {
			symlink(t, onShare(t, filepath.Join(main, ".git")), filepath.Join(dir, ".git"))
			none(t, dir)
		},
		".git, to a file": func(t *testing.T, dir, _, linked string) {
			symlink(t, onShare(t, filepath.Join(linked, ".git")), filepath.Join(dir, ".git"))
			none(t, dir)
		},
		"on the way to the git folder": func(t *testing.T, dir, main, _ string) {
			symlink(t, onShare(t, main), filepath.Join(dir, "l"))
			at(t, dir, main, "l")
			none(t, dir)
		},
		"through another link": func(t *testing.T, dir, main, _ string) {
			symlink(t, onShare(t, main), filepath.Join(dir, "l"))
			symlink(t, filepath.Join(dir, "l"), filepath.Join(dir, "m"))
			at(t, dir, main, "m")
			none(t, dir)
		},
		"through a junction": func(t *testing.T, dir, main, _ string) {
			symlink(t, onShare(t, main), filepath.Join(dir, "l"))
			junction(t, filepath.Join(dir, "l"), filepath.Join(dir, "j"))
			at(t, dir, main, "j")
			none(t, dir)
		},
		"a junction to a local folder": func(t *testing.T, dir, main, _ string) {
			junction(t, main, filepath.Join(dir, "j"))
			at(t, dir, main, "j")
			none(t, dir)
		},
		"on the way to the shared git folder": func(t *testing.T, dir, main, _ string) {
			symlink(t, onShare(t, main), filepath.Join(dir, "l"))
			mkdir(t, filepath.Join(dir, "g"))
			write(t, filepath.Join(dir, "g", "commondir"), "../l/.git\n")
			write(t, filepath.Join(dir, ".git"), "gitdir: g\n")
			if c := LookAt(dir); c.gitDir == "" || c.CommonDir() != "" {
				t.Errorf("git folder %q, common %q", c.gitDir, c.CommonDir())
			}
		},
		"commondir": func(t *testing.T, _, main, linked string) {
			c := LookAt(linked)
			if c.CommonDir() == "" {
				t.Fatal("not a linked worktree")
			}
			replace(t, filepath.Join(c.gitDir, "commondir"))
			if d := c.CommonDir(); d != "" {
				t.Errorf("common %q", d)
			}
		},
		"gitdir": func(t *testing.T, _, main, linked string) {
			c := LookAt(linked)
			if !c.In(filepath.Join(main, ".git")) {
				t.Fatal("not a linked worktree")
			}
			replace(t, filepath.Join(c.gitDir, "gitdir"))
			if c.In(filepath.Join(main, ".git")) {
				t.Error("confirmed")
			}
		},
		"in the path gitdir names": func(t *testing.T, dir, _, linked string) {
			symlink(t, onShare(t, linked), filepath.Join(dir, "l"))
			write(t, filepath.Join(dir, "gitdir"), "l/.git\n")
			if p := readPointer(filepath.Join(dir, "gitdir"), dir); p != "" {
				t.Errorf("%q", p)
			}
		},
		"objects": func(t *testing.T, _, main, _ string) { isFolder(t, main, "objects") },
		"refs":    func(t *testing.T, _, main, _ string) { isFolder(t, main, "refs") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			main, linked := repo(t)
			tc(t, dir, main, linked)
		})
	}
}

// isFolder checks that main's git folder doesn't count with a link to a share in the
// place of part.
func isFolder(t *testing.T, main, part string) {
	t.Helper()
	if p := PlaceOf(main); p.Kind != kindRepository {
		t.Fatalf("place %+v", p)
	}
	replace(t, filepath.Join(main, ".git", part))
	if p := PlaceOf(main); p.Kind != kindFolder {
		t.Errorf("place %+v", p)
	}
}

// A6: a .git that is a junction to a local folder is followed as before.
func TestGitJunctionToALocalFolder(t *testing.T) {
	main, _ := repo(t)
	dir := t.TempDir()
	junction(t, filepath.Join(main, ".git"), filepath.Join(dir, ".git"))
	if c := LookAt(dir); !c.Linked() || !c.isDir {
		t.Errorf("linked %v, isDir %v", c.linked, c.isDir)
	}
}

// R2, A7: a checkout on a share that is reached through a local link is known.
func TestCheckoutThroughALinkToAShare(t *testing.T) {
	configHome(t)
	main, _ := repo(t)
	smain := onShare(t, main)
	at := filepath.Join(t.TempDir(), "l")
	symlink(t, smain, at)
	record(t, smain)
	wantKnown(t, "the checkout through a link", at, true)
	if c := LookAt(at); !c.In(filepath.Join(smain, ".git")) {
		t.Error("its .git isn't confirmed")
	}
}

// R3: a worktrees folder that is a link to a share isn't looked up. Not parallel: it
// counts what is.
func TestWorktreesFolderElsewhereIsNotLookedUp(t *testing.T) {
	main, linked := repo(t)
	c := LookAt(linked)
	common := filepath.Join(main, ".git")
	if !c.In(common) {
		t.Fatal("not a linked worktree")
	}
	replace(t, filepath.Join(common, "worktrees"))
	t.Cleanup(func() { evalSymlinks = filepath.EvalSymlinks })
	evalSymlinks = func(p string) (string, error) {
		t.Errorf("looked up %s", p)
		return filepath.EvalSymlinks(p)
	}
	if c.In(common) {
		t.Error("confirmed")
	}
}

// R1a: git writes its files with "/". A linked worktree as git makes it is confirmed,
// and its paths are put into the form that is followed.
func TestWorktreeAsGitMakesIt(t *testing.T) {
	configHome(t)
	main, linked := repo(t)
	data, err := os.ReadFile(filepath.Join(linked, ".git")) //nolint:gosec // a test fixture
	if err != nil || !strings.Contains(string(data), ":/") || strings.Contains(string(data), `\`) {
		t.Fatalf("the git file: %q %v", data, err)
	}
	c := LookAt(linked)
	if c.gitDir == "" || strings.Contains(c.gitDir, "/") || !c.In(filepath.Join(main, ".git")) {
		t.Errorf("not confirmed: %q", c.gitDir)
	}
	record(t, main)
	wantKnown(t, "the linked worktree", linked, true)
}

// A6: the same for a junction whose target ends in a backslash.
func TestGitJunctionWithABackslash(t *testing.T) {
	main, _ := repo(t)
	dir := t.TempDir()
	junction(t, filepath.Join(main, ".git")+`\`, filepath.Join(dir, ".git"))
	if c := LookAt(dir); !c.Linked() || !c.isDir {
		t.Errorf("linked %v, isDir %v", c.linked, c.isDir)
	}
}

// R1a: a path that Go resolved is a new one. It isn't used when it isn't written in the
// form that is followed. Not parallel: it changes what a path resolves to.
func TestResolvedPathInAnotherForm(t *testing.T) {
	main, linked := repo(t)
	if c := LookAt(linked); !c.In(filepath.Join(main, ".git")) {
		t.Fatal("not a linked worktree")
	}
	t.Cleanup(func() { evalSymlinks = filepath.EvalSymlinks })
	// dotted puts a dot after the folder name in each resolved path that ends in end.
	dotted := func(name, end string) *bool {
		changed := false
		evalSymlinks = func(p string) (string, error) {
			r, err := filepath.EvalSymlinks(p)
			if strings.HasSuffix(r, end) {
				changed = true
				r = strings.Replace(r+`\`, `\`+name+`\`, `\`+name+`.\`, 1)
				r = strings.TrimSuffix(r, `\`)
			}
			return r, err
		}
		return &changed
	}
	changed := dotted("main", `\worktrees\`+filepath.Base(linked))
	if c := LookAt(linked); c.gitDir != "" || !*changed {
		t.Errorf("the git folder: %q, changed %v", c.gitDir, *changed)
	}
	changed = dotted("main", `\main\.git`)
	if p := PlaceOf(linked); p.Kind != kindFolder || !*changed {
		t.Errorf("the common git folder: place %+v, changed %v", p, *changed)
	}
	changed = dotted("main", `\main`)
	if p := PlaceOf(main); p.Kind != kindFolder || p.Dir != filepath.ToSlash(main) || !*changed {
		t.Errorf("the folder itself: place %+v, changed %v", p, *changed)
	}
}

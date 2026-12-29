package known

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// R7, A6 (#586): what a local checkout's files name on another machine, or as a
// device path, isn't looked up: a machine that doesn't answer would hold up every
// hook.
func TestPathsElsewhereAreNotLookedUp(t *testing.T) {
	const local, share = `C:\w`, `\\srv\share\w`
	for _, tc := range []struct{ path, base, want string }{
		{"//192.0.2.1/share/r", local, ""},
		{`\\192.0.2.1\share\r`, local, ""},
		{`\\?\UNC\192.0.2.1\share\r`, local, ""},
		{`\\?\C:\r`, local, ""},
		{`\\.\pipe\r`, local, ""},
		{`\??\UNC\192.0.2.1\share\r`, local, ""},
		{"//srv/other/r", share, ""},
		{"//SRV/Share/r", share, `\\SRV\Share\r`},
		{"../r", share, `\\srv\share\r`},
		{"../r", local, `C:\r`},
		{`\r`, local, `C:\w\r`},
		{"/r", share, `\\srv\share\w\r`},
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

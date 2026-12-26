package gitx

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"
)

// WorktreeList gives a path as it is, whatever it reads like, and what git says
// about the worktree next to it.
func TestWorktreeListOddPaths(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder name can't end in a space or hold a line break on Windows")
	}
	ctx, dir := initRepo(t)
	head := mustRun(t, ctx, dir, "rev-parse", "HEAD")
	ends := []string{" ", "\nx", "\n", "\n\nx", "\nbare", "\nHEAD 1\nprunable x\n\nworktree y"}
	want := make([]Worktree, 1, 1+len(ends))
	want[0] = Worktree{Path: dir, Branch: "main", Head: head}
	for i, end := range ends {
		w := Worktree{Path: dir + "--" + fmt.Sprint(i) + end, Branch: fmt.Sprintf("b%d", i), Head: head}
		mustRun(t, ctx, dir, "worktree", "add", "--quiet", "-b", w.Branch, w.Path)
		switch i {
		case 0:
			mustRun(t, ctx, dir, "worktree", "lock", "--reason", "a\n\nworktree z", w.Path)
			w.Locked = true
		case 1:
			if err := os.RemoveAll(w.Path); err != nil {
				t.Fatal(err)
			}
			w.Prunable = true
		case 2:
			mustRun(t, ctx, w.Path, "checkout", "--quiet", "--detach")
			w.Branch, w.Detached = "", true
		}
		want = append(want, w)
	}
	got, err := WorktreeList(ctx, dir)
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("WorktreeList = %v\n%+v\nwant\n%+v", err, got, want)
	}
	paths, err := WorktreePaths(ctx, dir)
	if err != nil || len(paths) != len(want) {
		t.Fatalf("WorktreePaths = %q, %v", paths, err)
	}
	for i := range want {
		if paths[i] != want[i].Path {
			t.Errorf("path %d is %q, want %q", i, paths[i], want[i].Path)
		}
	}
	for _, w := range want[3:] {
		if got := ShowToplevel(ctx, w.Path); got != w.Path {
			t.Errorf("ShowToplevel = %q, want %q", got, w.Path)
		}
	}
	if got := ShowToplevel(ctx, want[1].Path); got != want[1].Path {
		t.Errorf("ShowToplevel = %q, want %q", got, want[1].Path)
	}
}

// What git before 2.36 prints is read by line. A path that isn't clear is Misread,
// and a line of it isn't taken for something git says about the worktree.
func TestWorktreeLines(t *testing.T) {
	const rest = "HEAD abc\nbranch refs/heads/b\n"
	main := "worktree /ws\nHEAD abc\nbranch refs/heads/main\n\n"
	for name, tc := range map[string]struct {
		out  string
		want Worktree
	}{
		"ordinary":      {"worktree /w\n" + rest, Worktree{Path: "/w"}},
		"locked":        {"worktree /w\n" + rest + "locked why\n", Worktree{Path: "/w", Locked: true}},
		"prunable":      {"worktree /w\n" + rest + "prunable gone\n", Worktree{Path: "/w", Prunable: true}},
		"space":         {"worktree /w \n" + rest, Worktree{Path: "/w", Misread: true}},
		"line break":    {"worktree /w\nx\n" + rest, Worktree{Path: "/w", Misread: true}},
		"like prunable": {"worktree /w\nprunable\n" + rest, Worktree{Path: "/w", Misread: true}},
		"like HEAD":     {"worktree /w\nHEAD 1\nprunable x\n" + rest, Worktree{Path: "/w", Misread: true}},
	} {
		t.Run(name, func(t *testing.T) {
			tc.want.Path, tc.want.Head, tc.want.Branch = OSPath(tc.want.Path), "abc", "b"
			got := worktreeLines(main + tc.out + "\n")
			if len(got) != 2 || !reflect.DeepEqual(got[1], tc.want) || got[0].Misread {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
	got := worktreeLines("worktree /r.git\nbare\n\nworktree /w\nHEAD abc\ndetached\n\n")
	if len(got) != 2 || !got[0].Bare || got[0].Misread || !got[1].Detached || got[1].Bare {
		t.Errorf("bare: %+v", got)
	}
}

// With a git that doesn't know -z the list is read by line; another failure is one.
func TestWorktreeListOldGit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for git is a shell script")
	}
	ctx, dir := initRepo(t)
	bin := t.TempDir()
	script := func(code int) {
		t.Helper()
		text := "#!/bin/sh\ncase \" $* \" in *' -z '*) exit " + fmt.Sprint(code) + ";; esac\nprintf 'worktree /ws\\nHEAD abc\\nbranch refs/heads/main\\n\\n'\n"
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte(text), 0o700); err != nil { //nolint:gosec // it has to run
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(filepath.ListSeparator)+os.Getenv("PATH"))
	script(129)
	if list, err := WorktreeList(ctx, dir); err != nil || len(list) != 1 || list[0].Path != "/ws" {
		t.Errorf("without -z: %+v, %v", list, err)
	}
	script(128)
	if list, err := WorktreeList(ctx, dir); err == nil {
		t.Errorf("a failure is dropped: %+v", list)
	}
}

func TestIsBare(t *testing.T) {
	ctx, dir := initRepo(t)
	bare, store := filepath.Join(t.TempDir(), "bare"), filepath.Join(t.TempDir(), "store")
	mustRun(t, ctx, dir, "clone", "--quiet", "--bare", dir, bare)
	mustRun(t, ctx, dir, "clone", "--quiet", "--separate-git-dir", store, dir, filepath.Join(t.TempDir(), "work"))
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "safe.bareRepository")
	t.Setenv("GIT_CONFIG_VALUE_0", "explicit")
	for path, want := range map[string]bool{bare: true, store: false} {
		if got, err := IsBare(ctx, path); err != nil || got != want {
			t.Errorf("IsBare(%s) = %v, %v", path, got, err)
		}
	}
	t.Setenv("GIT_DIR", store) // as in a git hook
	if got, err := IsBare(ctx, bare); err != nil || !got {
		t.Errorf("with a GIT_DIR: IsBare = %v, %v", got, err)
	}
	// Another user's repository, trusted by a setting in the environment.
	t.Setenv("GIT_TEST_ASSUME_DIFFERENT_OWNER", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull) // it can trust every folder
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	if _, err := IsBare(ctx, bare); err == nil {
		t.Error("git trusts another user's repository")
	}
	t.Setenv("GIT_CONFIG_KEY_0", "safe.directory")
	t.Setenv("GIT_CONFIG_VALUE_0", "*")
	if got, err := IsBare(ctx, bare); err != nil || !got {
		t.Errorf("with a safe.directory from the environment: IsBare = %v, %v", got, err)
	}
	if _, err := IsBare(ctx, filepath.Join(bare, "missing")); err == nil {
		t.Error("a missing folder gives no error")
	}
}

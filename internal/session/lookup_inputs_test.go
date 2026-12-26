package session

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/gitx"
)

// The tests here follow specs/gh-506-missed-pauses: whatever the lookup reads gives
// an answer, isn't there, or makes the lookup incomplete.

func needPermissions(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs POSIX permissions and a non-root user")
	}
}

// mode sets path's mode, and restores it so that TempDir's cleanup can remove it.
func mode(t *testing.T, path string, m os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, m); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o700) }) //nolint:gosec // a test's own folder
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	if _, err := gitx.Run(context.Background(), dir, args...); err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
}

func wantUnknown(t *testing.T, ws, project, reason string) {
	t.Helper()
	if got, err := lookUp(ws).Find(project); err != nil || !got.Unknown() || !strings.Contains(got.Incomplete, reason) {
		t.Errorf("Find(%s) = %+v, %v; want unknown: %s", project, got, err, reason)
	}
}

func wantPaused(t *testing.T, ws, project string) {
	t.Helper()
	if got, err := lookUp(ws).Find(project); err != nil || len(got.Resumes) != 1 || got.Incomplete != "" {
		t.Errorf("Find(%s) = %+v, %v; want one pause and a complete lookup", project, got, err)
	}
}

func wantNone(t *testing.T, ws, project string) {
	t.Helper()
	if got, err := lookUp(ws).Find(project); err != nil || len(got.Resumes) != 0 || got.Incomplete != "" {
		t.Errorf("Find(%s) = %+v, %v; want none and a complete lookup", project, got, err)
	}
}

// A1 and A2.
func TestLookupUnusableRecord(t *testing.T) {
	write := func(content string) func(*testing.T, string) {
		return func(t *testing.T, file string) {
			if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	link := func(t *testing.T, path string) {
		t.Helper()
		if err := os.Rename(path, path+".away"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path+".away", path); err != nil {
			t.Skipf("no links here: %v", err)
		}
	}
	for name, spoil := range map[string]func(t *testing.T, file string){
		"merge conflict": write("<<<<<<< HEAD\n{\"renames\": []}\n=======\n{}\n>>>>>>> other\n"),
		"empty":          write(""),
		"too large":      write(strings.Repeat(" ", MaxRenamesBytes+1)),
		"no permission":  func(t *testing.T, file string) { needPermissions(t); mode(t, file, 0) },
		"a link":         func(t *testing.T, file string) { link(t, file) },
		"a linked .cg":   func(t *testing.T, file string) { link(t, filepath.Dir(file)) },
		"a file as .cg": func(t *testing.T, file string) {
			if err := os.RemoveAll(filepath.Dir(file)); err != nil {
				t.Fatal(err)
			}
			write("")(t, filepath.Dir(file))
		},
	} {
		t.Run(name, func(t *testing.T) {
			widerLimit(t)
			mainWS, _ := renamedPause(t, "Old One", "new-one")
			wantPaused(t, mainWS, "new-one")
			file := filepath.Join(mainWS, filepath.FromSlash(RenamesFile))
			spoil(t, file)
			wantUnknown(t, mainWS, "new-one", QuotePath(file))

			root := t.TempDir()
			writeCtx(t, root, "pauser", `{"area":"a","project":"new-one","dirty":false,"paused":true}`)
			got, incomplete, err := ActiveProjects(root, ActiveOptions{WorkspaceRoot: mainWS, Now: time.Now(), ActiveWindow: time.Hour, DirtyWindow: time.Hour})
			if err != nil || len(got) == 0 || got[0].SessionID != "pauser" || got[0].State != "paused" || incomplete == "" {
				t.Errorf("ActiveProjects = %+v, %q, %v", got, incomplete, err)
			}
			if retired, err := handOver(root, mainWS, "me", "new-one"); err != nil || len(retired) != 0 {
				t.Errorf("HandOver = %v, %v; want none", retired, err)
			}
			if released, err := EndSession(root, mainWS, "pauser"); err != nil || released {
				t.Errorf("EndSession = %v, %v; want kept", released, err)
			}
		})
	}
	t.Run("missing", func(t *testing.T) {
		widerLimit(t)
		mainWS, _ := renamedPause(t, "Old One", "new-one")
		if err := os.RemoveAll(filepath.Join(mainWS, ".cg")); err != nil {
			t.Fatal(err)
		}
		wantNone(t, mainWS, "new-one")
	})
}

// The same unusable record is named for each checkout that has it.
func TestLookupUnusableRecordInTwoCheckouts(t *testing.T) {
	widerLimit(t)
	mainWS, linkedWS := renamedPause(t, "Old One", "new-one")
	for _, ws := range []string{mainWS, linkedWS} {
		record(t, ws)
		if err := os.WriteFile(filepath.Join(ws, filepath.FromSlash(RenamesFile)), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, ws := range []string{mainWS, linkedWS} {
		wantUnknown(t, mainWS, "new-one", QuotePath(filepath.Join(ws, filepath.FromSlash(RenamesFile))))
	}
}

// A3.
func TestLookupMainCheckoutElsewhere(t *testing.T) {
	widerLimit(t)
	src, _ := pausedWorktreeRepo(t, "")
	git(t, src, "add", ".cg.json")
	git(t, src, "commit", "--quiet", "-m", "workspace")
	base := filepath.Dir(src)
	super := filepath.Join(base, "super")
	store := filepath.Join(base, "store")
	git(t, base, "init", "--quiet", super)
	git(t, super, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", src, "sub")
	git(t, base, "clone", "--quiet", "--separate-git-dir", store, src, filepath.Join(base, "work"))
	cases := map[string][2]string{
		"separate git folder": {filepath.Join(base, "work"), store},
		"submodule":           {filepath.Join(super, "sub"), filepath.Join(super, ".git", "modules", "sub")},
	}
	if runtime.GOOS != "windows" { // a folder name can't end in a space there
		git(t, base, "clone", "--quiet", "--separate-git-dir", store+" ", src, filepath.Join(base, "work2"))
		cases["a space at the end"] = [2]string{filepath.Join(base, "work2"), store + " "}
	}
	for name, dirs := range cases {
		t.Run(name, func(t *testing.T) {
			main, listed := dirs[0], dirs[1]
			linked := main + "--linked"
			git(t, main, "worktree", "add", "--quiet", "-b", "linked", linked)
			writeResume(t, main, "here", time.Now())
			wantUnknown(t, linked, "here", "the main checkout isn't at "+QuotePath(listed))
			wantPaused(t, main, "here")
			if bare, err := gitx.IsBare(context.Background(), listed); err != nil || bare {
				t.Errorf("IsBare = %v, %v", bare, err)
			}
		})
	}
	t.Run("bare", func(t *testing.T) {
		bare, wt := filepath.Join(base, "bare"), filepath.Join(base, "bare--wt")
		git(t, base, "clone", "--quiet", "--bare", src, bare)
		git(t, bare, "worktree", "add", "--quiet", "-b", "wt", wt)
		wantNone(t, wt, "here")
		t.Setenv("GIT_CONFIG_COUNT", "1")
		t.Setenv("GIT_CONFIG_KEY_0", "safe.bareRepository")
		t.Setenv("GIT_CONFIG_VALUE_0", "explicit")
		if is := isMain(context.Background(), bare); !is {
			t.Error("a bare repository has no main checkout to look for")
		}
	})
	t.Run("main checkout without the workspace", func(t *testing.T) {
		linked := src + "--ws"
		git(t, src, "worktree", "add", "--quiet", "-b", "ws", linked)
		git(t, src, "checkout", "--quiet", "-b", "before", "HEAD~1")
		if _, err := os.Stat(filepath.Join(src, ".cg.json")); err == nil {
			t.Fatal("the workspace is still there")
		}
		wantNone(t, linked, "here")
	})
}

// A4 and A5.
func TestLookupOddWorktreePaths(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder name can't end in a space or hold a line break on Windows")
	}
	for name, end := range map[string]string{
		"space": " ", "line break": "\nfoo", "line break at the end": "\n",
		"like prunable": "\nHEAD 1\nprunable x", "like two entries": "\nHEAD 1\nprunable x\n\nworktree y",
	} {
		t.Run(name, func(t *testing.T) {
			widerLimit(t)
			mainWS, _ := pausedWorktreeRepo(t, "")
			odd := mainWS + end
			git(t, mainWS, "worktree", "add", "--quiet", "-b", "session/odd", odd)
			writeResume(t, odd, "hidden", time.Now())
			wantPaused(t, mainWS, "hidden")
			wantPaused(t, odd, "hidden")
			wantPaused(t, odd, "p")
			if os.Geteuid() != 0 {
				mode(t, odd, 0)
				wantUnknown(t, mainWS, "hidden", "can't read "+QuotePath(filepath.Join(odd, "projects")))
				mode(t, odd, 0o700)
			}
			if err := os.RemoveAll(odd); err != nil {
				t.Fatal(err)
			}
			wantNone(t, mainWS, "hidden")
		})
	}
}

// A6.
func TestLookupFolderThatCantBeListedOrEntered(t *testing.T) {
	needPermissions(t)
	t.Run("own projects", func(t *testing.T) {
		widerLimit(t)
		mainWS, _ := renamedPause(t, "Else", "else")
		record(t, mainWS, Rename{RenameProject, "Old One", "new-one"})
		writeResume(t, mainWS, "Old One", time.Now())
		writeResume(t, mainWS, "mine", time.Now())
		wantPaused(t, mainWS, "new-one")
		projects := filepath.Join(mainWS, "projects")
		mode(t, projects, 0o311)
		wantUnknown(t, mainWS, "new-one", "can't read "+QuotePath(projects))
		if got, err := lookUp(mainWS).Find("mine"); err != nil || len(got.Resumes) != 1 {
			t.Errorf("Find(mine) = %+v, %v", got, err)
		}
	})
	t.Run("a paused folder in no record", func(t *testing.T) {
		widerLimit(t)
		mainWS, linkedWS := renamedPause(t, "Old One", "")
		wantPaused(t, mainWS, "old-one")
		mode(t, filepath.Join(linkedWS, "projects", "Old One"), 0)
		wantUnknown(t, mainWS, "old-one", "can't read "+QuotePath(ResumeFile(linkedWS, "Old One")))
		wantNone(t, mainWS, "other")
	})
}

// R1: a file in the path of the caller's own resume.md means that it isn't there.
func TestLookupFileInPlaceOfOwnFolder(t *testing.T) {
	widerLimit(t)
	mainWS, _ := pausedWorktreeRepo(t, "")
	if err := os.MkdirAll(filepath.Join(mainWS, "projects"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mainWS, "projects", "p"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	wantPaused(t, mainWS, "p")
}

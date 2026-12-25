package cmd

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// Tests for #501: a landing and the commands that change a workspace take turns.

const (
	saysPushedWaiting = "the push succeeded; another cg command is working in this workspace"
	saysCatchUp       = "once that command has ended and its changes, if there are any, are committed or stashed, run 'git pull --rebase' there"
	saysNotUpdated    = "was not updated to origin/main"
)

// landing is a workspace with a session's worktree that has a commit to land.
type landing struct {
	ws, wt string
	waits  string // what a landing says when it waits
	pushes bool
}

// forEachLanding runs test for each way to land that moves a checkout.
func forEachLanding(t *testing.T, test func(t *testing.T, l landing)) {
	t.Helper()
	for _, strategy := range []string{workspace.StrategyLocal, workspace.StrategyDirectToMain} {
		t.Run(strategy, func(t *testing.T) { test(t, newLanding(t, strategy)) })
	}
}

func newLanding(t *testing.T, strategy string) landing {
	t.Helper()
	l := landing{waits: saysWaiting}
	if strategy == workspace.StrategyLocal {
		strategy = ""
	} else {
		l.waits, l.pushes = saysPushedWaiting, true
	}
	l.ws, _ = applyWorkspace(t, strategy)
	saveConfig(t, l.ws, func(c *workspace.Config) {
		c.Session = &workspace.SessionConfig{PruneDays: 30}
		c.Share = &workspace.ShareConfig{Owner: "Me"}
	})
	writeFile(t, l.ws, "CLAUDE.md", "# Mine\n\nSee [P](projects/My%20Project/README.md).\n")
	commitAll(t, l.ws)
	if l.pushes {
		gitOut(t, l.ws, "push", "--quiet")
	}
	l.wt = addWorktree(t, l.ws)
	saveConfig(t, l.wt, func(c *workspace.Config) { c.Indexes = map[string]string{"notes": "notes/INDEX.md"} })
	writeFile(t, l.wt, "CLAUDE.md", "# Mine\n\nLanded. See [P](projects/My%20Project/README.md).\n")
	commitAll(t, l.wt)
	return l
}

// saveConfig changes .cg.json in dir and saves it as cg does.
func saveConfig(t *testing.T, dir string, change func(*workspace.Config)) {
	t.Helper()
	cfg, err := workspace.Detect(dir)
	if err != nil {
		t.Fatal(err)
	}
	change(cfg)
	if err := cfg.Save(dir); err != nil {
		t.Fatal(err)
	}
}

func (l landing) land(t *testing.T) *cgProcess {
	t.Helper()
	return startCg(t, l.wt, "worktree", "land")
}

func (l landing) config(t *testing.T) string {
	t.Helper()
	return readFile(t, filepath.Join(l.ws, ".cg.json"))
}

// wantLanded checks that the main checkout is clean and at the session's commit.
func (l landing) wantLanded(t *testing.T) {
	t.Helper()
	if at, want := gitOut(t, l.ws, "rev-parse", "HEAD"), gitOut(t, l.wt, "rev-parse", "HEAD"); at != want {
		t.Errorf("the main checkout is at %s, want %s", at, want)
	}
	if got := gitOut(t, l.ws, "status", "--porcelain"); got != "" {
		t.Errorf("status:\n%s", got)
	}
}

func wantOK(t *testing.T, p *cgProcess) string {
	t.Helper()
	out, err := p.end()
	if err != nil {
		t.Errorf("%v: %v\n%s", p.cmd.Args[1:], err, out)
	}
	return out
}

// landAtFirstWrite starts the landing when the next command has changed its first
// file, and goes on once the landing waits or has ended. Then that change has the
// result err.
func (l landing) landAtFirstWrite(t *testing.T, err error) (started func() *cgProcess) {
	t.Helper()
	t.Setenv(envTestLockWait, "2m")
	var p *cgProcess
	extension.AfterWrite = func(string) error {
		if p != nil {
			return nil
		}
		p = l.land(t)
		if !p.says(l.waits) {
			t.Error("the landing didn't wait for the command")
		}
		return err
	}
	t.Cleanup(func() { extension.AfterWrite = nil })
	return func() *cgProcess {
		extension.AfterWrite = nil
		if p == nil {
			t.Fatal("the command changed no file")
		}
		return p
	}
}

// A1: a landing during an install undoes nothing of it, and the other way round.
func TestLandingDuringInstall(t *testing.T) {
	forEachLanding(t, func(t *testing.T, l landing) {
		started := l.landAtFirstWrite(t, nil)
		mustRunExt(t, t.TempDir(), l.ws, "install", makeExtRepo(t, noteExt))
		out, err := started().end()

		if got := l.config(t); !strings.Contains(got, `"alpha"`) {
			t.Errorf("the extension's entry is gone:\n%s", got)
		}
		if strings.Contains(gitOut(t, l.ws, "show", "HEAD:.cg.json"), "indexes") && !strings.Contains(l.config(t), "indexes") {
			t.Errorf("the landed change is undone:\n%s", l.config(t))
		}

		commitAll(t, l.ws)
		if l.pushes {
			if err != nil || !strings.Contains(out, "run 'git pull --rebase' there once they are committed or stashed") {
				t.Errorf("%v\n%s", err, out)
			}
			gitOut(t, l.ws, "pull", "--quiet", "--rebase")
		} else if err != nil {
			wantOK(t, l.land(t))
		}
		if got := l.config(t); !strings.Contains(got, `"alpha"`) || !strings.Contains(got, "indexes") {
			t.Errorf(".cg.json doesn't have both changes:\n%s", got)
		}
		if got := readFile(t, filepath.Join(l.ws, "CLAUDE.md")); !strings.Contains(got, "Landed.") {
			t.Errorf("CLAUDE.md:\n%s", got)
		}
	})
}

// A2: an install that fails puts back what was there, and then the landing goes on.
func TestLandingDuringFailingInstall(t *testing.T) {
	forEachLanding(t, func(t *testing.T, l landing) {
		started := l.landAtFirstWrite(t, errStopped)
		if out, err := runExtCfg(t, t.TempDir(), l.ws, "install", makeExtRepo(t, noteExt)); err == nil || !strings.Contains(err.Error(), errStopped.Error()) {
			t.Fatalf("%v\n%s", err, out)
		}
		wantOK(t, started())
		l.wantLanded(t)
		for file, text := range files(t, l.ws) {
			if strings.Contains(file+text, "alpha") {
				t.Errorf("%s is left of the extension:\n%s", file, text)
			}
		}
	})
}

// A3: an install that starts while a landing moves the checkout waits.
func TestInstallDuringLanding(t *testing.T) {
	forEachLanding(t, func(t *testing.T, l landing) {
		t.Setenv(envTestLockWait, "2m")
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		repo := makeExtRepo(t, noteExt)
		dir := mergeHook(t, l.ws, "", true)
		land := l.land(t)
		waitForFile(t, filepath.Join(dir, "reached"))
		install := startCg(t, l.ws, "extension", "install", repo)
		if !install.says(saysWaiting) {
			t.Error("the install didn't wait for the landing")
		}
		writeFile(t, dir, "go", "")
		wantOK(t, land)
		wantOK(t, install)
		if got := l.config(t); !strings.Contains(got, `"alpha"`) || !strings.Contains(got, "indexes") {
			t.Errorf(".cg.json doesn't have both changes:\n%s", got)
		}
	})
}

// A4: when the lock stays busy, a local landing lands nothing, and one that has
// pushed leaves the checkout.
func TestLandingWaitRunsOut(t *testing.T) {
	forEachLanding(t, func(t *testing.T, l landing) {
		// Long enough that a slow machine tries the lock before the time is up:
		// only then does it say that it waits.
		t.Setenv(envTestLockWait, "2s")
		release := holdLock(t, l.ws)
		before := gitOut(t, l.ws, "rev-parse", "main")
		landed := gitOut(t, l.wt, "rev-parse", "HEAD")
		out, err := l.land(t).end()
		if !strings.Contains(out, l.waits) {
			t.Errorf("it doesn't say that it waits:\n%s", out)
		}
		if at := gitOut(t, l.ws, "rev-parse", "HEAD", "main"); at != before+"\n"+before {
			t.Errorf("main moved from %s to:\n%s", before, at)
		}
		if !l.pushes {
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != cgerr.ExitPushFail {
				t.Errorf("%v\n%s", err, out)
			}
			for _, text := range []string{"nothing has landed", "there is no file to delete"} {
				if !strings.Contains(out, text) {
					t.Errorf("it doesn't say %q:\n%s", text, out)
				}
			}
			release()
			wantOK(t, l.land(t))
			l.wantLanded(t)
			return
		}
		if err != nil || !strings.Contains(out, "\n"+landed+"\n") || !strings.Contains(out, saysNotUpdated) || !strings.Contains(out, saysCatchUp) {
			t.Errorf("%v\n%s", err, out)
		}
		if at := gitOut(t, l.ws, "ls-remote", "origin", "refs/heads/main"); !strings.HasPrefix(at, landed) {
			t.Errorf("origin has %s, want %s", at, landed)
		}
		release()
		gitOut(t, l.ws, "pull", "--quiet", "--rebase")
		l.wantLanded(t)
	})
}

// A4: the same command catches up when the other cg command's changes were committed.
func TestCatchUpAfterACommit(t *testing.T) {
	l := newLanding(t, workspace.StrategyDirectToMain)
	t.Setenv(envTestLockWait, "50ms")
	release := holdLock(t, l.ws)
	wantOK(t, l.land(t))
	release()
	writeFile(t, l.ws, "notes/other.md", "x\n")
	commitAll(t, l.ws)
	gitOut(t, l.ws, "pull", "--quiet", "--rebase")
	mustExist(t, filepath.Join(l.ws, "notes", "other.md"))
	if !strings.Contains(l.config(t), "indexes") {
		t.Error("the landed change is missing")
	}
}

// L3, A4: a landing that has pushed doesn't wait where there is nothing it could update.
func TestPushedLandingWaitsForNothing(t *testing.T) {
	for name, c := range map[string]struct {
		prepare func(t *testing.T, l landing)
		says    string
	}{
		"checked out nowhere": {func(t *testing.T, l landing) { gitOut(t, l.ws, "checkout", "--quiet", "--detach") }, "moved local main to origin/main"},
		"commits not on origin": {func(t *testing.T, l landing) {
			writeFile(t, l.ws, "notes/own.md", "x\n")
			commitAll(t, l.ws)
		}, "it has commits that are not on origin/main"},
	} {
		t.Run(name, func(t *testing.T) {
			l := newLanding(t, workspace.StrategyDirectToMain)
			c.prepare(t, l)
			defer holdLock(t, l.ws)()
			t.Setenv(envTestLockWait, "2m")
			out := wantOK(t, l.land(t))
			if !strings.Contains(out, c.says) || strings.Contains(out, saysPushedWaiting) || strings.Contains(out, saysCatchUp) {
				t.Errorf("it says:\n%s", out)
			}
		})
	}
}

// A5: the push doesn't wait for the lock.
func TestPushDoesNotWait(t *testing.T) {
	l := newLanding(t, workspace.StrategyDirectToMain)
	t.Setenv(envTestLockWait, "2m")
	release := holdLock(t, l.ws)
	p := l.land(t)
	if !p.says(saysPushedWaiting) {
		t.Fatalf("it didn't wait:\n%s", p.out.String())
	}
	if at := gitOut(t, l.ws, "ls-remote", "origin", "refs/heads/main"); !strings.HasPrefix(at, gitOut(t, l.wt, "rev-parse", "HEAD")) {
		t.Errorf("origin has %s", at)
	}
	release()
	wantOK(t, p)
	l.wantLanded(t)
}

// A5: a landing through a pull request never waits.
func TestPullRequestLandingDoesNotWait(t *testing.T) {
	l := newLanding(t, workspace.StrategyPR)
	cgFakeGh(t)
	defer holdLock(t, l.ws)()
	t.Setenv(envTestLockWait, "2m")
	if out := wantOK(t, l.land(t)); strings.Contains(out, "is working in this workspace") {
		t.Error(out)
	}
}

// A6: a rename and a landing take turns, whichever is first.
func TestRenameAndLanding(t *testing.T) {
	forEachLanding(t, func(t *testing.T, l landing) {
		for _, first := range []string{"landing", "rename"} {
			t.Run(first+" first", func(t *testing.T) {
				l := newLanding(t, map[bool]string{false: workspace.StrategyLocal, true: workspace.StrategyDirectToMain}[l.pushes])
				t.Setenv(envTestLockWait, "2m")
				dir := mergeHook(t, l.ws, "", true)
				start := map[string]func() *cgProcess{
					"landing": func() *cgProcess { return l.land(t) },
					"rename":  func() *cgProcess { return startCg(t, l.ws, "migrate", "names", "--apply") },
				}
				one := start[first]()
				waitForFile(t, filepath.Join(dir, "reached"))
				second, waits := "rename", saysWaiting
				if first == "rename" {
					second, waits = "landing", l.waits
				}
				two := start[second]()
				if !two.says(waits) {
					t.Errorf("the %s didn't wait", second)
				}
				writeFile(t, dir, "go", "")
				for _, p := range []*cgProcess{one, two} {
					if out := wantOK(t, p); strings.Contains(out, saysNotUpdated) {
						t.Errorf("a checkout was left behind:\n%s", out)
					}
				}
				mustExist(t, filepath.Join(l.ws, "projects", "my-project", "README.md"))
				if got := readFile(t, filepath.Join(l.ws, "CLAUDE.md")); !strings.Contains(got, "Landed.") || !strings.Contains(got, "projects/my-project/") {
					t.Errorf("CLAUDE.md:\n%s", got)
				}
				if got := gitOut(t, l.ws, "status", "--porcelain"); got != "" {
					t.Errorf("status:\n%s", got)
				}
			})
		}
	})
}

// A7: a command in a git hook doesn't wait for the landing that waits for the hook.
func TestHookOfALandingDoesNotWait(t *testing.T) {
	forEachLanding(t, func(t *testing.T, l landing) {
		dir := mergeHook(t, l.ws, hookCommand(t), false)
		wantOK(t, l.land(t))
		wantWentOn(t, dir)
		l.wantLanded(t)
	})
}

// L6: a landing that a holder's git hook started tries once.
func TestMarkedLandingDoesNotWait(t *testing.T) {
	forEachLanding(t, func(t *testing.T, l landing) {
		defer holdLock(t, l.ws)()
		t.Setenv(envTestLockWait, "2m")
		out := wantOK(t, startCgMarked(t, l.wt, "1", "worktree", "land"))
		if strings.Contains(out, "wait") {
			t.Errorf("it waited:\n%s", out)
		}
		if !l.pushes {
			if !strings.Contains(out, saysUnprotected) {
				t.Errorf("no warning:\n%s", out)
			}
			l.wantLanded(t)
		} else if !strings.Contains(out, saysCatchUp) {
			t.Errorf("no note:\n%s", out)
		}
	})
}

// A8: with a lock that can't be opened, a landing warns and lands.
func TestLandingWithoutALock(t *testing.T) {
	forEachLanding(t, func(t *testing.T, l landing) {
		if err := os.Mkdir(filepath.Join(l.ws, ".git", "cg-rename.lock"), 0o750); err != nil {
			t.Fatal(err)
		}
		if out := wantOK(t, l.land(t)); strings.Count(out, saysUnprotected) != 1 {
			t.Error(out)
		}
		l.wantLanded(t)
	})
}

// A9: two landings at once both land and leave the checkout at the last one.
func TestTwoLandings(t *testing.T) {
	forEachLanding(t, func(t *testing.T, l landing) {
		t.Setenv(envTestLockWait, "2m")
		other := l
		other.wt = filepath.Join(filepath.Dir(l.ws), filepath.Base(l.ws)+"--two")
		gitOut(t, l.ws, "worktree", "add", "--quiet", "-b", "session/two", other.wt)
		writeFile(t, other.wt, "notes/two.md", "x\n")
		commitAll(t, other.wt)
		dir := mergeHook(t, l.ws, "", true)
		one := l.land(t)
		waitForFile(t, filepath.Join(dir, "reached"))
		two := other.land(t)
		if !two.says(l.waits) {
			t.Error("the second landing didn't wait")
		}
		writeFile(t, dir, "go", "")
		wantOK(t, one)
		wantOK(t, two)
		other.wantLanded(t)
		if !strings.Contains(l.config(t), "indexes") {
			t.Error("the first landing's change is missing")
		}
	})
}

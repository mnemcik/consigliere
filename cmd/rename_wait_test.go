package cmd

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/rename"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// Tests for #508: a rename that waits for the workspace's lock goes by what the
// workspace is like after the wait.

// changeDuringWait runs cg while another process has the lock of the workspace at
// ws, calls change once cg waits, and lets it go on. The lock is free afterwards,
// unless change moved the workspace away.
func changeDuringWait(t *testing.T, ws string, args []string, change func()) (string, error) {
	t.Helper()
	release := holdLock(t, ws)
	p := startCg(t, ws, args...)
	waits := p.says(saysWaiting)
	if waits {
		change()
	}
	release()
	out, err := p.end()
	if !waits {
		t.Fatalf("it didn't wait: %v\n%s", err, out)
	}
	if _, gone := os.Stat(ws); gone == nil {
		holdLock(t, ws)()
	}
	return out, err
}

func landThroughPullRequests(t *testing.T, ws string) {
	t.Helper()
	cfg := filepath.Join(ws, ".cg.json")
	was := readFile(t, cfg)
	now := strings.Replace(was, workspace.StrategyDirectToMain, workspace.StrategyPR, 1)
	if now == was {
		t.Fatalf("no strategy to change in %s", was)
	}
	mustWrite(t, cfg, now)
}

// A1: the command opens a pull request when the workspace has come to land that way.
func TestRenameByTheSettingsAfterTheWait(t *testing.T) {
	ws, origin := applyWorkspace(t, workspace.StrategyDirectToMain)
	cgFakeGh(t)
	tip := gitOut(t, origin, "rev-parse", "main")
	out, err := changeDuringWait(t, ws, []string{"migrate", "names", "--apply"}, func() { landThroughPullRequests(t, ws) })
	if err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	if gitOut(t, origin, "rev-parse", "main") != tip {
		t.Error("it pushed to main")
	}
	wantLines(t, out, "Pull request: https://example.com/pull/7\n")
	wantRenamed(t, origin, "session/cg-rename-names")
}

// A2: the rename at session start does nothing then.
func TestBackgroundRenameByTheSettingsAfterTheWait(t *testing.T) {
	ws, origin := applyWorkspace(t, workspace.StrategyDirectToMain)
	refs := gitOut(t, origin, "for-each-ref")
	out, err := changeDuringWait(t, ws, []string{"session", "rename-names", ws}, func() { landThroughPullRequests(t, ws) })
	if err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	if got := gitOut(t, origin, "for-each-ref"); got != refs {
		t.Errorf("it pushed:\n%s", got)
	}
	if got := rename.ReadAuto(context.Background(), ws); len(got.Done) != 0 {
		t.Errorf("remembered %+v", got)
	}
}

// A3: a worktree that came during the wait counts.
func TestRenameSeesAWorktreeAddedDuringTheWait(t *testing.T) {
	ws, _ := applyWorkspace(t, "")
	out, err := changeDuringWait(t, ws, []string{"migrate", "names", "--apply"}, func() {
		wt := filepath.Join(filepath.Dir(ws), "added")
		mustGit(t, context.Background(), ws, "worktree", "add", "--quiet", "-b", "added", wt)
		writeFile(t, wt, "projects/Only There/README.md", "x")
	})
	if err != nil {
		t.Errorf("%v\n%s", err, out)
	}
	wantLines(t, out, "Not on the landing branch.", `project "Only There" in `)
}

// A4: when the workspace's config is gone, nothing is changed. The rename at session
// start keeps that it failed.
func TestRenameWithoutAConfigAfterTheWait(t *testing.T) {
	for _, background := range []bool{false, true} {
		ws, _ := applyWorkspace(t, "")
		args := []string{"migrate", "names", "--apply"}
		if background {
			args = []string{"session", "rename-names", ws}
		}
		t.Run(args[0], func(t *testing.T) {
			tip := gitOut(t, ws, "rev-parse", "main")
			out, err := changeDuringWait(t, ws, args, func() {
				if err := os.Remove(filepath.Join(ws, ".cg.json")); err != nil {
					t.Fatal(err)
				}
			})
			if !background && (err == nil || !strings.Contains(out, "is not a Consigliere workspace")) {
				t.Errorf("%v\n%s", err, out)
			}
			if gitOut(t, ws, "rev-parse", "main") != tip {
				t.Error("it renamed")
			}
			got := rename.ReadAuto(context.Background(), ws).Done
			if background && (len(got) != 1 || rename.KindOf(got[0].Failure) != rename.FailedOther) || !background && len(got) != 0 {
				t.Errorf("remembered %+v", got)
			}
		})
	}
}

// A5: a link that leads elsewhere after the wait. Neither place is renamed, and the
// failure isn't kept in the other one.
func TestBackgroundRenameThroughAChangedLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need a privilege on Windows, and a junction can't be replaced safely while cg runs")
	}
	for name, c := range map[string]struct {
		noConfig bool // the second has none
		away     bool // the first is moved away too, so that its lock can't be taken
	}{
		"to a workspace":      {},
		"to another folder":   {noConfig: true},
		"and the lock failed": {away: true},
	} {
		t.Run(name, func(t *testing.T) {
			first, _ := applyWorkspace(t, "")
			second, _ := applyWorkspace(t, "")
			if c.noConfig {
				if err := os.Remove(filepath.Join(second, ".cg.json")); err != nil {
					t.Fatal(err)
				}
			}
			link := filepath.Join(t.TempDir(), "link")
			makeLink(t, first, link)
			tips := []string{gitOut(t, first, "rev-parse", "main"), gitOut(t, second, "rev-parse", "main")}
			out, err := changeDuringWait(t, first, []string{"session", "rename-names", link}, func() {
				if err := os.Remove(link); err != nil {
					t.Fatal(err)
				}
				makeLink(t, second, link)
				if c.away {
					if err := os.Rename(first, first+"-away"); err != nil {
						t.Fatal(err)
					}
				}
			})
			if c.away {
				first += "-away"
			}
			if err == nil || !strings.Contains(out, "was moved") {
				t.Errorf("%v\n%s", err, out)
			}
			for i, ws := range []string{first, second} {
				if gitOut(t, ws, "rev-parse", "main") != tips[i] {
					t.Errorf("%s was renamed", ws)
				}
				if got := rename.ReadAuto(context.Background(), ws).Done; len(got) != 0 {
					t.Errorf("%s remembers %+v", ws, got)
				}
			}
		})
	}
}

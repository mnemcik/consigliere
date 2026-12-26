package worktree

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// Landing on a branch that is an alias of the one git has checked out (#520).

// landStrategies are the ones that move the local landing branch.
var landStrategies = []string{workspace.StrategyLocal, workspace.StrategyDirectToMain}

// aliasWorkspace is a workspace on the branch trunk, which has the file f and
// tracks nothing. main is an alias of it.
func aliasWorkspace(t *testing.T, strategy string) (ctx context.Context, root string) {
	t.Helper()
	if strategy == workspace.StrategyLocal {
		ctx, root = setupLocalWorkspace(t)
		commitFile(t, ctx, root, "f", "old\n", "f")
	} else {
		ctx, root = setupWorkspace(t)
		commitFile(t, ctx, root, "f", "old\n", "f")
		mustGit(t, ctx, root, "push", "--quiet", "origin", "main")
		mustGit(t, ctx, root, "branch", "--unset-upstream")
	}
	mustGit(t, ctx, root, "branch", "-m", "main", "trunk")
	mustGit(t, ctx, root, "symbolic-ref", "refs/heads/main", "refs/heads/trunk")
	return ctx, root
}

// aliasSession makes a session's worktree that changes f and adds g.
func aliasSession(t *testing.T, ctx context.Context, root, strategy string) (wt string, opt *LandOptions) {
	t.Helper()
	o := defaultOpts(root)
	o.Local = strategy == workspace.StrategyLocal
	var log bytes.Buffer
	wt, err := Create(ctx, "s", o, &log)
	if err != nil {
		t.Fatalf("Create: %v\nlog: %s", err, log.String())
	}
	commitFile(t, ctx, wt, "f", "new\n", "change f")
	commitFile(t, ctx, wt, "g", "g\n", "add g")
	opt = landOpts(wt)
	opt.Strategy = strategy
	return wt, opt
}

func gitText(t *testing.T, ctx context.Context, dir string, args ...string) string {
	t.Helper()
	out, err := gitx.Run(ctx, dir, args...)
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return out
}

// wantLandedIn checks that the checkout at root has what aliasSession landed.
func wantLandedIn(t *testing.T, ctx context.Context, root, sha string) {
	t.Helper()
	if got := headSHA(t, ctx, root); got != sha {
		t.Errorf("the checkout is at %s, want %s", got, sha)
	}
	if got := gitText(t, ctx, root, "status", "--porcelain", "--untracked-files=no"); got != "" {
		t.Errorf("status:\n%s", got)
	}
	for name, want := range map[string]string{"f": "new", "g": "g"} {
		if got, err := os.ReadFile(filepath.Join(root, name)); err != nil || strings.TrimSpace(string(got)) != want {
			t.Errorf("%s = %q, %v, want %q", name, got, err, want)
		}
	}
}

// A1.
func TestLandOnAliasUpdatesTheCheckout(t *testing.T) {
	for _, strategy := range landStrategies {
		for _, head := range []string{"trunk", "main"} {
			t.Run(strategy+" with HEAD on "+head, func(t *testing.T) {
				ctx, root := aliasWorkspace(t, strategy)
				mustGit(t, ctx, root, "symbolic-ref", "HEAD", "refs/heads/"+head)
				_, opt := aliasSession(t, ctx, root, strategy)
				var log bytes.Buffer
				res, err := Land(ctx, opt, &log)
				if err != nil {
					t.Fatalf("Land: %v\nlog: %s", err, log.String())
				}
				wantLandedIn(t, ctx, root, res.SHA)
			})
		}
	}
}

// A2: it refuses for the same reasons as without an alias.
func TestLocalLandOnAliasBlocked(t *testing.T) {
	for name, block := range map[string]func(t *testing.T, ctx context.Context, root string){
		"uncommitted change": func(t *testing.T, _ context.Context, root string) {
			if err := os.WriteFile(filepath.Join(root, "f"), []byte("mine\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"rebase": func(t *testing.T, ctx context.Context, root string) {
			if _, err := gitx.RunEnv(ctx, root, []string{"GIT_SEQUENCE_EDITOR=true"}, "rebase", "-i", "--exec", "false", "HEAD~1"); err == nil {
				t.Fatal("expected the rebase to stop")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, root := aliasWorkspace(t, workspace.StrategyLocal)
			_, opt := aliasSession(t, ctx, root, workspace.StrategyLocal)
			before := gitText(t, ctx, root, "rev-parse", "refs/heads/trunk")
			block(t, ctx, root)
			var log bytes.Buffer
			_, err := Land(ctx, opt, &log)
			wantExit(t, err, cgerr.ExitLandingBlocked, &log)
			if got := gitText(t, ctx, root, "rev-parse", "refs/heads/trunk"); got != before {
				t.Errorf("trunk moved from %s to %s", before, got)
			}
		})
	}
}

// landUnmoved lands and checks that trunk and the files at root stay as they are:
// a local land refuses, one that pushes succeeds. It returns what was said.
func landUnmoved(t *testing.T, ctx context.Context, root string, opt *LandOptions) string {
	t.Helper()
	trunk, head := gitText(t, ctx, root, "rev-parse", "refs/heads/trunk"), headSHA(t, ctx, root)
	status := gitText(t, ctx, root, "status", "--porcelain")
	var log bytes.Buffer
	res, err := Land(ctx, opt, &log)
	said := log.String()
	if opt.Strategy == workspace.StrategyLocal {
		wantExit(t, err, cgerr.ExitLandingBlocked, &log)
		said = err.Error()
	} else if err != nil {
		t.Fatalf("Land: %v\nlog: %s", err, said)
	} else if got := gitText(t, ctx, root, "rev-parse", "refs/remotes/origin/main"); got != res.SHA {
		t.Errorf("origin/main = %s, want %s", got, res.SHA)
	}
	if got := gitText(t, ctx, root, "rev-parse", "refs/heads/trunk"); got != trunk {
		t.Errorf("trunk moved from %s to %s", trunk, got)
	}
	if headSHA(t, ctx, root) != head || gitText(t, ctx, root, "status", "--porcelain") != status {
		t.Error("the main checkout changed")
	}
	return said
}

// stopRebase starts a rebase of the branch at dir and leaves it in progress. git
// records the name it is started by: onto, or else the branch HEAD is on.
func stopRebase(t *testing.T, ctx context.Context, dir string, onto ...string) {
	t.Helper()
	if _, err := gitx.RunEnv(ctx, dir, []string{"GIT_SEQUENCE_EDITOR=true"}, append([]string{"rebase", "-i", "--exec", "false", "HEAD~1"}, onto...)...); err == nil {
		t.Fatal("expected the rebase to stop")
	}
}

// A2: git records the name a rebase was started by, which can be the alias. The
// rebase can be in the main checkout, or in a worktree listed after it. In none of
// these cases is it safe to finish it, nor to abort it: the branch has got a commit
// since it began. What cg says to do keeps that commit.
func TestLandDuringRebaseOfAliased(t *testing.T) {
	for _, strategy := range landStrategies {
		for _, c := range []struct {
			by     string
			second bool
		}{{"main", false}, {"main", true}, {"trunk", true}} {
			t.Run(fmt.Sprintf("%s, by %s, in a second worktree %v", strategy, c.by, c.second), func(t *testing.T) {
				ctx, root := aliasWorkspace(t, strategy)
				_, opt := aliasSession(t, ctx, root, strategy)
				at := root
				if c.second {
					at = filepath.Join(t.TempDir(), "second")
					mustGit(t, ctx, root, "worktree", "add", "--quiet", at, "main")
				}
				if c.by == "main" {
					stopRebase(t, ctx, at, "main")
				} else {
					stopRebase(t, ctx, at)
				}
				if got := gitx.RebasingBranch(ctx, at); got != "refs/heads/"+c.by {
					t.Fatalf("git recorded %q", got)
				}
				later := gitText(t, ctx, root, "commit-tree", "-p", "refs/heads/trunk", "-m", "later", "refs/heads/trunk^{tree}")
				mustGit(t, ctx, root, "update-ref", "refs/heads/trunk", later)
				if strategy != workspace.StrategyLocal {
					mustGit(t, ctx, root, "push", "--quiet", "origin", "refs/heads/trunk:refs/heads/main")
				}

				said := landUnmoved(t, ctx, root, opt)
				if !strings.Contains(said, "a rebase of it") || !strings.Contains(said, filepath.Base(at)) ||
					!strings.Contains(said, "run 'git rebase --quit' ") || !strings.Contains(said, "the worktree on no branch") ||
					strings.Contains(said, "finish or abort") {
					t.Errorf("it says:\n%s", said)
				}
				mustGit(t, ctx, at, "rebase", "--quit")
				landed := "refs/heads/main"
				if strategy == workspace.StrategyLocal {
					var log bytes.Buffer
					if _, err := Land(ctx, opt, &log); err != nil {
						t.Fatalf("Land: %v\nlog: %s", err, log.String())
					}
				} else {
					landed = "refs/remotes/origin/main"
				}
				if !c.second {
					mustGit(t, ctx, root, "checkout", "--quiet", "trunk")
				}
				if strategy != workspace.StrategyLocal {
					pull := []string{"pull", "--rebase", "origin", "refs/heads/main"}
					if !strings.Contains(said, "run 'git "+strings.Join(pull, " ")+"' there") || !c.second && !strings.Contains(said, "Then check out trunk and run") {
						t.Errorf("no command in the note:\n%s", said)
					}
					mustGit(t, ctx, root, pull...)
				}
				wantLandedIn(t, ctx, root, gitText(t, ctx, root, "rev-parse", landed))
				if !gitx.IsAncestor(ctx, root, later, "refs/heads/trunk") {
					t.Error("the commit made during the rebase is gone")
				}
				if got := gitText(t, ctx, root, "symbolic-ref", "refs/heads/main"); got != "refs/heads/trunk" {
					t.Errorf("main leads to %s", got)
				}
				if got := gitText(t, ctx, at, "status", "--porcelain"); got != "" {
					t.Errorf("status where the rebase was:\n%s", got)
				}
			})
		}
	}
}

// Finishing one of two rebases moves the branch, and aborting the other one then
// takes that back. It doesn't matter which name they were started by.
func TestLandDuringTwoRebases(t *testing.T) {
	for _, strategy := range landStrategies {
		for _, onto := range [][]string{{"main"}, nil} {
			t.Run(fmt.Sprint(strategy, onto), func(t *testing.T) {
				ctx, root := aliasWorkspace(t, strategy)
				_, opt := aliasSession(t, ctx, root, strategy)
				second := filepath.Join(t.TempDir(), "second")
				mustGit(t, ctx, root, "worktree", "add", "--quiet", second, "main")
				stopRebase(t, ctx, root)
				stopRebase(t, ctx, second, onto...)
				said := landUnmoved(t, ctx, root, opt)
				if !regexp.MustCompile(`run 'git rebase --quit' in \S+ and \S+second `).MatchString(said) || strings.Contains(said, "finish or abort") {
					t.Errorf("it says:\n%s", said)
				}
			})
		}
	}
}

// A rebase is still in progress when its branch was checked out again meanwhile.
// Aborted, it would take the commits made since then off the branch.
func TestLandDuringRebaseBackOnTheBranch(t *testing.T) {
	for _, strategy := range landStrategies {
		t.Run(strategy, func(t *testing.T) {
			ctx, root := aliasWorkspace(t, strategy)
			_, opt := aliasSession(t, ctx, root, strategy)
			stopRebase(t, ctx, root)
			mustGit(t, ctx, root, "checkout", "--quiet", "trunk")
			commitFile(t, ctx, root, "own", "x\n", "own")
			own := headSHA(t, ctx, root)
			said := landUnmoved(t, ctx, root, opt)
			if !strings.Contains(said, "run 'git rebase --quit' there") || strings.Contains(said, "finish or abort") {
				t.Errorf("it says:\n%s", said)
			}
			mustGit(t, ctx, root, "rebase", "--quit")
			if strategy == workspace.StrategyLocal {
				var log bytes.Buffer
				if _, err := Land(ctx, opt, &log); err != nil {
					t.Fatalf("Land: %v\nlog: %s", err, log.String())
				}
			} else {
				if !strings.Contains(said, "run 'git pull --rebase origin refs/heads/main' there") {
					t.Errorf("no command in the note:\n%s", said)
				}
				mustGit(t, ctx, root, "pull", "--rebase", "origin", "refs/heads/main")
				own = "refs/remotes/origin/main"
			}
			if !gitx.IsAncestor(ctx, root, own, "refs/heads/trunk") || gitText(t, ctx, root, "ls-files", "own", "g") != "g\nown" {
				t.Error("a commit is missing on trunk, or its files are")
			}
		})
	}
}

// The advice for every state: how many checkouts and rebases, by which name, and
// which directory is missing.
func TestBlockerOf(t *testing.T) {
	there := func(name string) gitx.Worktree {
		w := gitx.Worktree{Path: filepath.Join(t.TempDir(), name)}
		if err := os.Mkdir(w.Path, 0o700); err != nil {
			t.Fatal(err)
		}
		return w
	}
	a, b, c := there("a"), there("b"), there("c")
	gone := gitx.Worktree{Path: filepath.Join(t.TempDir(), "gone")}
	away := gitx.Worktree{Path: filepath.Join(t.TempDir(), "away"), Locked: true}
	own := func(w gitx.Worktree) gitx.RebaseOf { return gitx.RebaseOf{Worktree: w} }
	alias := func(w gitx.Worktree) gitx.RebaseOf { return gitx.RebaseOf{Worktree: w, ByAlias: true} }
	type (
		at   = []gitx.Worktree
		reb  = []gitx.RebaseOf
		want = []string
	)
	const (
		prune  = "run 'git worktree prune' to drop the stale entry"
		unlock = ", or, if it is gone for good, run 'git worktree unlock' with its path and then 'git worktree prune'"
	)
	quit := "run 'git rebase --quit' in "
	for name, c := range map[string]struct {
		use  gitx.BranchUse
		todo want // in this order; none: nothing is in the way
	}{
		"nothing":                      {gitx.BranchUse{}, nil},
		"one checkout":                 {gitx.BranchUse{At: at{a}}, nil},
		"one checkout, gone":           {gitx.BranchUse{At: at{gone}}, want{prune}},
		"one checkout, away":           {gitx.BranchUse{At: at{away}}, want{"it is locked, so connect its drive" + unlock}},
		"two checkouts":                {gitx.BranchUse{At: at{a, b}}, want{"check out another branch in " + b.Path}},
		"three checkouts":              {gitx.BranchUse{At: at{a, b, c}}, want{"check out another branch in " + b.Path + " and " + c.Path}},
		"two checkouts, first gone":    {gitx.BranchUse{At: at{gone, b}}, want{"the directory of " + gone.Path + " is missing: " + prune}},
		"two checkouts, second away":   {gitx.BranchUse{At: at{a, away}}, want{"the directory of " + away.Path + " is missing: it is locked, so connect its drive and check out another branch there" + unlock}},
		"own rebase":                   {gitx.BranchUse{Rebasing: reb{own(a)}}, want{finishOrAbort}},
		"alias rebase":                 {gitx.BranchUse{Rebasing: reb{alias(a)}}, want{"run 'git rebase --quit' there" + quitRebase}},
		"own rebase, gone":             {gitx.BranchUse{Rebasing: reb{own(gone)}}, want{"the directory of " + gone.Path + " is missing: " + prune}},
		"own rebase, back on it":       {gitx.BranchUse{At: at{a}, Rebasing: reb{own(a)}}, want{"run 'git rebase --quit' there" + quitRebase}},
		"two own rebases":              {gitx.BranchUse{Rebasing: reb{own(a), own(b)}}, want{quit + a.Path + " and " + b.Path + quitRebase}},
		"two rebases, one away":        {gitx.BranchUse{Rebasing: reb{own(a), alias(away)}}, want{"the directory of " + away.Path + " is missing: it is locked, so connect its drive and run 'git rebase --quit' there" + unlock, quit + a.Path + quitRebase}},
		"checkout and own rebase":      {gitx.BranchUse{At: at{a}, Rebasing: reb{own(b)}}, want{quit + b.Path + quitRebase}},
		"two checkouts and a rebase":   {gitx.BranchUse{At: at{a, b}, Rebasing: reb{own(c)}}, want{quit + c.Path + quitRebase, "check out another branch in " + b.Path}},
		"back on it beside a checkout": {gitx.BranchUse{At: at{a, b}, Rebasing: reb{own(b)}}, want{quit + b.Path + quitRebase, "check out another branch in " + b.Path}},
		"back on it, and it stays":     {gitx.BranchUse{At: at{a, b}, Rebasing: reb{own(a)}}, want{quit + a.Path + quitRebase, "check out another branch in " + b.Path}},
		"the same, and away":           {gitx.BranchUse{At: at{a, away}, Rebasing: reb{own(away)}}, want{"the directory of " + away.Path + " is missing: it is locked, so connect its drive and run 'git rebase --quit' there and check out another branch there" + unlock}},
	} {
		got := ""
		if b := blockerOf(c.use); b != nil {
			got = b.todo
		}
		if want := strings.Join(c.todo, "; "); got != want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, want)
		}
	}
}

// The ordinary case keeps its advice.
func TestLocalLandDuringPlainRebase(t *testing.T) {
	ctx, root := aliasWorkspace(t, workspace.StrategyLocal)
	_, opt := aliasSession(t, ctx, root, workspace.StrategyLocal)
	stopRebase(t, ctx, root)
	if said := landUnmoved(t, ctx, root, opt); !strings.Contains(said, "a rebase of it is in progress \u2014 finish or abort the rebase there, then re-run") {
		t.Errorf("it says:\n%s", said)
	}
}

// Two checkouts and a rebase in a third worktree: all of it is named at once.
func TestLandNoteNamesARebaseBesideTwoCheckouts(t *testing.T) {
	for _, strategy := range landStrategies {
		t.Run(strategy, func(t *testing.T) {
			ctx, root := aliasWorkspace(t, strategy)
			_, opt := aliasSession(t, ctx, root, strategy)
			folder := t.TempDir()
			for _, name := range []string{"second", "third"} {
				mustGit(t, ctx, root, "worktree", "add", "--quiet", filepath.Join(folder, name), "main")
			}
			stopRebase(t, ctx, filepath.Join(folder, "third"))
			said := landUnmoved(t, ctx, root, opt)
			if !regexp.MustCompile(`run 'git rebase --quit' in \S+third .*; check out another branch in \S+second\b`).MatchString(said) {
				t.Errorf("it says:\n%s", said)
			}
		})
	}
}

// A rebase in a worktree on a drive that is away goes on when the drive is back.
func TestLandDuringRebaseInAWorktreeAway(t *testing.T) {
	for _, strategy := range landStrategies {
		t.Run(strategy, func(t *testing.T) {
			ctx, root := aliasWorkspace(t, strategy)
			_, opt := aliasSession(t, ctx, root, strategy)
			second := filepath.Join(t.TempDir(), "second")
			mustGit(t, ctx, root, "worktree", "add", "--quiet", "--lock", second, "main")
			stopRebase(t, ctx, second, "main")
			if err := os.RemoveAll(second); err != nil {
				t.Fatal(err)
			}
			if said := landUnmoved(t, ctx, root, opt); !strings.Contains(said, "a rebase of it") || !strings.Contains(said, "second is missing: it is locked, so connect its drive and run 'git rebase --quit' there, or, if") {
				t.Errorf("it says:\n%s", said)
			}
		})
	}
}

// A11: the note names every checkout, also when the first one has commits of its
// own or the second one's folder is missing.
func TestLandNoteNamesEveryCheckout(t *testing.T) {
	for name, missing := range map[string]bool{"commits of its own": false, "missing folder": true} {
		t.Run(name, func(t *testing.T) {
			ctx, root := aliasWorkspace(t, workspace.StrategyDirectToMain)
			_, opt := aliasSession(t, ctx, root, workspace.StrategyDirectToMain)
			second := filepath.Join(t.TempDir(), "second")
			mustGit(t, ctx, root, "worktree", "add", "--quiet", second, "main")
			if missing {
				if err := os.RemoveAll(second); err != nil {
					t.Fatal(err)
				}
			} else {
				commitFile(t, ctx, root, "own", "x\n", "own")
				mustGit(t, ctx, second, "reset", "--quiet", "--hard")
			}
			said := landUnmoved(t, ctx, root, opt)
			if !strings.Contains(said, filepath.Base(root)+" and ") || !strings.Contains(said, "second (main)") ||
				!strings.Contains(said, "run 'git pull --rebase origin refs/heads/main' there") ||
				missing && !strings.Contains(said, "second is missing: run 'git worktree prune'") {
				t.Errorf("it says:\n%s", said)
			}
			if missing {
				mustGit(t, ctx, root, "worktree", "prune")
			} else {
				mustGit(t, ctx, second, "switch", "--quiet", "-c", "elsewhere")
			}
			mustGit(t, ctx, root, "pull", "--rebase", "origin", "refs/heads/main")
			if !gitx.IsAncestor(ctx, root, "refs/remotes/origin/main", "refs/heads/trunk") || gitText(t, ctx, root, "status", "--porcelain") != "" {
				t.Error("what it says to do doesn't bring the main checkout up to date")
			}
		})
	}
}

// A11: with the branch in two worktrees, only one would get the files.
func TestLandOnBranchCheckedOutTwice(t *testing.T) {
	for _, strategy := range landStrategies {
		t.Run(strategy, func(t *testing.T) {
			ctx, root := aliasWorkspace(t, strategy)
			wt, opt := aliasSession(t, ctx, root, strategy)
			if strategy == workspace.StrategyLocal { // so that a land would rebase
				commitFile(t, ctx, root, "later", "x\n", "later")
			}
			second := filepath.Join(t.TempDir(), "second")
			mustGit(t, ctx, root, "worktree", "add", "--quiet", second, "main")
			session := headSHA(t, ctx, wt)
			said := landUnmoved(t, ctx, root, opt)
			if headSHA(t, ctx, wt) != session {
				t.Error("the session's branch moved")
			}
			if !strings.Contains(said, filepath.Base(root)+" and ") || !strings.Contains(said, "second (main)") || !regexp.MustCompile(`check out another branch in \S+second\b`).MatchString(said) {
				t.Errorf("it says:\n%s", said)
			}
			if got := gitText(t, ctx, second, "status", "--porcelain"); got != "" {
				t.Errorf("status of the second:\n%s", got)
			}
			// What it says to do helps.
			mustGit(t, ctx, second, "switch", "--quiet", "-c", "elsewhere")
			if strategy == workspace.StrategyLocal {
				var log bytes.Buffer
				res, err := Land(ctx, opt, &log)
				if err != nil {
					t.Fatalf("Land: %v\nlog: %s", err, log.String())
				}
				wantLandedIn(t, ctx, root, res.SHA)
				return
			}
			pull := regexp.MustCompile(`run 'git (pull [^']+)' there`).FindStringSubmatch(said)
			if pull == nil {
				t.Fatalf("no command in the note:\n%s", said)
			}
			mustGit(t, ctx, root, strings.Fields(pull[1])...)
			wantLandedIn(t, ctx, root, gitText(t, ctx, root, "rev-parse", "refs/remotes/origin/main"))
		})
	}
}

// A second worktree that is away and locked: git worktree prune alone keeps it.
func TestLandWithALockedWorktreeAway(t *testing.T) {
	for _, strategy := range landStrategies {
		t.Run(strategy, func(t *testing.T) {
			ctx, root := aliasWorkspace(t, strategy)
			wt, opt := aliasSession(t, ctx, root, strategy)
			second := filepath.Join(t.TempDir(), "second")
			mustGit(t, ctx, root, "worktree", "add", "--quiet", "--lock", second, "main")
			if err := os.RemoveAll(second); err != nil {
				t.Fatal(err)
			}
			if said := landUnmoved(t, ctx, root, opt); !strings.Contains(said, "second is missing: it is locked, so connect its drive and check out another branch there, or, if") || !strings.Contains(said, "'git worktree unlock' with its path and then 'git worktree prune'") {
				t.Errorf("it says:\n%s", said)
			}
			mustGit(t, ctx, root, "worktree", "unlock", second)
			mustGit(t, ctx, root, "worktree", "prune")
			commitFile(t, ctx, wt, "h", "h\n", "add h")
			var log bytes.Buffer
			res, err := Land(ctx, opt, &log)
			if err != nil {
				t.Fatalf("Land: %v\nlog: %s", err, log.String())
			}
			wantLandedIn(t, ctx, root, res.SHA)
		})
	}
}

// onWaiting calls do once, when a land says that it waits for another one.
type onWaiting struct{ do func() }

func (w *onWaiting) Write(p []byte) (int, error) {
	if w.do != nil && bytes.Contains(p, []byte("waiting for another session's land")) {
		w.do()
		w.do = nil
	}
	return len(p), nil
}

// A3: also when the alias is changed while the land waits.
func TestLocalLandAliasChangedWhileWaiting(t *testing.T) {
	ctx, root := aliasWorkspace(t, workspace.StrategyLocal)
	wt, opt := aliasSession(t, ctx, root, workspace.StrategyLocal)
	commitFile(t, ctx, root, "later", "x\n", "later")
	mustGit(t, ctx, root, "tag", "v1")
	path, err := landFile(ctx, root, landLockName)
	if err != nil {
		t.Fatal(err)
	}
	release, err := tryLock(path)
	if err != nil {
		t.Fatal(err)
	}
	session, waited := headSHA(t, ctx, wt), false
	_, err = Land(ctx, opt, &onWaiting{func() {
		waited = true
		mustGit(t, ctx, root, "symbolic-ref", "refs/heads/main", "refs/tags/v1")
		release()
	}})
	var log bytes.Buffer
	wantExit(t, err, cgerr.ExitLandingBlocked, &log)
	if !waited || headSHA(t, ctx, wt) != session {
		t.Errorf("waited %v, and the session's branch is at %s, want %s", waited, headSHA(t, ctx, wt), session)
	}
}

// A2: the command of the note works although trunk tracks nothing.
func TestLandOnAliasSaysWhatToPull(t *testing.T) {
	ctx, root := aliasWorkspace(t, workspace.StrategyDirectToMain)
	_, opt := aliasSession(t, ctx, root, workspace.StrategyDirectToMain)
	if err := os.WriteFile(filepath.Join(root, "mine"), []byte("mine\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mustGit(t, ctx, root, "add", "mine")
	before := headSHA(t, ctx, root)
	var log bytes.Buffer
	res, err := Land(ctx, opt, &log)
	if err != nil {
		t.Fatalf("Land: %v\nlog: %s", err, log.String())
	}
	if headSHA(t, ctx, root) != before || gitText(t, ctx, root, "status", "--porcelain") != "A  mine" {
		t.Error("the checkout with an uncommitted change was touched")
	}
	said := regexp.MustCompile(`run 'git (pull [^']+)' there`).FindStringSubmatch(log.String())
	if said == nil {
		t.Fatalf("no command in the note:\n%s", log.String())
	}
	mustGit(t, ctx, root, "commit", "--quiet", "-m", "mine")
	mustGit(t, ctx, root, strings.Fields(said[1])...)
	if !gitx.IsAncestor(ctx, root, res.SHA, "HEAD") {
		t.Errorf("after git %s the checkout doesn't have the landed commit", said[1])
	}
}

// A3: what an alias of no branch leads to is never moved, nor is the session's
// branch, although it would need a rebase.
func TestLandOnAliasOfNoBranch(t *testing.T) {
	setUp := func(t *testing.T, strategy string) (ctx context.Context, root, wt string, opt *LandOptions) {
		ctx, root = aliasWorkspace(t, strategy)
		wt, opt = aliasSession(t, ctx, root, strategy)
		commitFile(t, ctx, root, "later", "x\n", "later")
		mustGit(t, ctx, root, "tag", "v1")
		return ctx, root, wt, opt
	}
	toTag := func(t *testing.T, ctx context.Context, root string) {
		mustGit(t, ctx, root, "symbolic-ref", "refs/heads/main", "refs/tags/v1")
	}
	inACircle := func(t *testing.T, _ context.Context, root string) {
		for from, to := range map[string]string{"main": "other", "other": "main"} {
			if err := os.WriteFile(filepath.Join(root, ".git", "refs", "heads", from), []byte("ref: refs/heads/"+to+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, alias := range map[string]func(*testing.T, context.Context, string){"a tag": toTag, "a circle": inACircle} {
		for _, detached := range []bool{false, true} {
			t.Run(fmt.Sprintf("local, %s, detached %v", name, detached), func(t *testing.T) {
				ctx, root, wt, opt := setUp(t, workspace.StrategyLocal)
				if detached {
					mustGit(t, ctx, wt, "switch", "--quiet", "--detach")
					mustGit(t, ctx, root, "branch", "-D", "session/s")
				}
				alias(t, ctx, root)
				session, tag, trunk := headSHA(t, ctx, wt), gitText(t, ctx, root, "rev-parse", "refs/tags/v1"), headSHA(t, ctx, root)
				var log bytes.Buffer
				_, err := Land(ctx, opt, &log)
				wantExit(t, err, cgerr.ExitLandingBlocked, &log)
				if headSHA(t, ctx, wt) != session || gitText(t, ctx, root, "rev-parse", "refs/tags/v1") != tag || headSHA(t, ctx, root) != trunk {
					t.Error("something moved")
				}
				if detached && gitx.RefExists(ctx, root, "refs/heads/session/s") {
					t.Error("a refused land made the branch")
				}
			})
		}
	}
	t.Run("pushed, a tag", func(t *testing.T) {
		ctx, root, _, opt := setUp(t, workspace.StrategyDirectToMain)
		toTag(t, ctx, root)
		tag := gitText(t, ctx, root, "rev-parse", "refs/tags/v1")
		var log bytes.Buffer
		res, err := Land(ctx, opt, &log)
		if err != nil {
			t.Fatalf("Land: %v\nlog: %s", err, log.String())
		}
		if got := gitText(t, ctx, root, "rev-parse", "refs/remotes/origin/main"); got != res.SHA {
			t.Errorf("origin/main = %s, want %s", got, res.SHA)
		}
		if gitText(t, ctx, root, "rev-parse", "refs/tags/v1") != tag || headSHA(t, ctx, root) != tag {
			t.Error("something moved")
		}
		if !strings.Contains(log.String(), `was not moved to origin/main: refs/heads/main is an alias of "refs/tags/v1", which is not a branch`) {
			t.Errorf("no note:\n%s", log.String())
		}
	})
}

// ignoresCase reports whether the disk of the tests' folders does.
func ignoresCase(t *testing.T) bool {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := os.Stat(filepath.Join(dir, "A"))
	return err == nil
}

// A5: the setting can have another letter case than the branch, where git finds
// the branch by it.
func TestLocalLandInAnotherCase(t *testing.T) {
	if !ignoresCase(t) {
		t.Skip("this disk tells names apart by case")
	}
	for name, c := range map[string]struct{ checkout, landing string }{
		"the setting":  {"trunk", "Trunk"},
		"git's folder": {"Release/x", "Release/x"}, // git lists it as release/x
	} {
		t.Run(name, func(t *testing.T) {
			ctx, root := setupLocalWorkspace(t)
			commitFile(t, ctx, root, "f", "old\n", "f")
			mustGit(t, ctx, root, "branch", "release/y")
			mustGit(t, ctx, root, "checkout", "--quiet", "-b", c.checkout)
			o := localOpts(root)
			o.LandingBranch = c.landing
			var log bytes.Buffer
			wt, err := Create(ctx, "s", o, &log)
			if err != nil {
				t.Fatalf("Create: %v\nlog: %s", err, log.String())
			}
			commitFile(t, ctx, wt, "f", "new\n", "change f")
			commitFile(t, ctx, wt, "g", "g\n", "add g")
			opt := localLandOpts(wt)
			opt.LandingBranch = c.landing
			res, err := Land(ctx, opt, &log)
			if err != nil {
				t.Fatalf("Land: %v\nlog: %s", err, log.String())
			}
			wantLandedIn(t, ctx, root, res.SHA)
		})
	}
}

// A5: where git tells the two names apart, they are two branches.
func TestLocalLandBesideAnotherCase(t *testing.T) {
	if ignoresCase(t) {
		t.Skip("this disk ignores case")
	}
	ctx, root := setupLocalWorkspace(t)
	mustGit(t, ctx, root, "branch", "Main")
	o := localOpts(root)
	o.LandingBranch = "Main"
	var log bytes.Buffer
	wt, err := Create(ctx, "s", o, &log)
	if err != nil {
		t.Fatal(err)
	}
	commitFile(t, ctx, wt, "g", "g\n", "add g")
	opt := localLandOpts(wt)
	opt.LandingBranch = "Main"
	before := headSHA(t, ctx, root)
	res, err := Land(ctx, opt, &log)
	if err != nil {
		t.Fatalf("Land: %v\nlog: %s", err, log.String())
	}
	if got := headSHA(t, ctx, root); got != before {
		t.Errorf("the checkout of main moved to %s", got)
	}
	if got := gitText(t, ctx, root, "rev-parse", "refs/heads/Main"); got != res.SHA {
		t.Errorf("Main = %s, want %s", got, res.SHA)
	}
}

// A7: with trunk checked out nowhere, only the branch moves.
func TestLandOnAliasCheckedOutNowhere(t *testing.T) {
	for _, strategy := range landStrategies {
		t.Run(strategy, func(t *testing.T) {
			ctx, root := aliasWorkspace(t, strategy)
			mustGit(t, ctx, root, "switch", "--quiet", "-c", "elsewhere")
			mustGit(t, ctx, root, "config", "branch.trunk.remote", ".")
			mustGit(t, ctx, root, "config", "branch.trunk.merge", "refs/heads/elsewhere")
			_, opt := aliasSession(t, ctx, root, strategy)
			before := headSHA(t, ctx, root)
			var log bytes.Buffer
			res, err := Land(ctx, opt, &log)
			if err != nil {
				t.Fatalf("Land: %v\nlog: %s", err, log.String())
			}
			if got := gitText(t, ctx, root, "rev-parse", "refs/heads/trunk"); got != res.SHA {
				t.Errorf("trunk = %s, want %s\nlog: %s", got, res.SHA, log.String())
			}
			if got := gitText(t, ctx, root, "symbolic-ref", "refs/heads/main"); got != "refs/heads/trunk" {
				t.Errorf("main leads to %s", got)
			}
			if got := gitText(t, ctx, root, "config", "--get-regexp", `^branch\.(trunk|main)\.`); got != "branch.trunk.remote .\nbranch.trunk.merge refs/heads/elsewhere" {
				t.Errorf("tracking:\n%s", got)
			}
			if headSHA(t, ctx, root) != before {
				t.Error("the main checkout moved")
			}
		})
	}
}

// A rename keeps ignored files that are in the way. A pull would replace them.
func TestRebaseNoteOfARenameKeepsFiles(t *testing.T) {
	ctx, root := aliasWorkspace(t, workspace.StrategyDirectToMain)
	_, opt := aliasSession(t, ctx, root, workspace.StrategyDirectToMain)
	if _, err := gitx.RunEnv(ctx, root, []string{"GIT_SEQUENCE_EDITOR=true"}, "rebase", "-i", "--exec", "false", "HEAD~1", "main"); err == nil {
		t.Fatal("expected the rebase to stop")
	}
	landUnmoved(t, ctx, root, opt) // so that origin is ahead
	var log bytes.Buffer
	syncLandingCheckout(ctx, root, "main", true, []string{"--no-overwrite-ignore"}, neutralLogf(&log))
	if said := log.String(); strings.Contains(said, "git pull") ||
		!strings.Contains(said, "Then check out trunk and run 'git merge --ff-only --quiet --no-overwrite-ignore FETCH_HEAD' there after a 'git fetch origin refs/heads/main'") {
		t.Errorf("it says:\n%s", said)
	}
}

// The note says to pull in a checkout that is there, also when a missing one is
// listed before it.
func TestLandNotePullsInACheckoutThatIsThere(t *testing.T) {
	ctx, root := aliasWorkspace(t, workspace.StrategyDirectToMain)
	_, opt := aliasSession(t, ctx, root, workspace.StrategyDirectToMain)
	folder := t.TempDir()
	gone, there := filepath.Join(folder, "a-gone"), filepath.Join(folder, "b-there")
	mustGit(t, ctx, root, "checkout", "--quiet", "--detach")
	mustGit(t, ctx, root, "worktree", "add", "--quiet", gone, "trunk")
	mustGit(t, ctx, root, "worktree", "add", "--quiet", there, "main")
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	if _, err := Land(ctx, opt, &log); err != nil {
		t.Fatalf("Land: %v\nlog: %s", err, log.String())
	}
	if !regexp.MustCompile(`a-gone is missing: .* Then, for \S+b-there: run 'git pull`).MatchString(log.String()) {
		t.Errorf("it says:\n%s", log.String())
	}
}

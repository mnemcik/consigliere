package worktree

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
)

// pausedAndLanded is a workspace whose session p was paused (its branch pushed
// to origin with a pause cursor), resumed, rebased past someone else's commit
// and landed. It returns the pause's commit, where origin's copy is.
func pausedAndLanded(t *testing.T) (ctx context.Context, root, pausedAt string) {
	t.Helper()
	ctx, root = setupWorkspace(t)
	wt := pauseSession(ctx, t, root)
	pausedAt = revParse(ctx, t, wt, "HEAD")

	mustGit(t, ctx, root, "commit", "--quiet", "--allow-empty", "-m", "someone else's")
	mustGit(t, ctx, root, "push", "--quiet", "origin", "main")
	mustGit(t, ctx, wt, "rm", "--quiet", "projects/p/resume.md")
	mustGit(t, ctx, wt, "commit", "--quiet", "-m", "resumed")
	mustGit(t, ctx, wt, "fetch", "--quiet", "origin")
	mustGit(t, ctx, wt, "rebase", "--quiet", "origin/main")
	mustGit(t, ctx, wt, "push", "--quiet", "origin", "HEAD:main")
	return ctx, root, pausedAt
}

// pauseSession creates the worktree of session p, or reuses it, and pauses it as the wrap does.
func pauseSession(ctx context.Context, t *testing.T, root string) string {
	t.Helper()
	wt, err := Create(ctx, "p", defaultOpts(root), &bytes.Buffer{})
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"work.txt": "half", "projects/p/resume.md": "cursor"} {
		path := filepath.Join(wt, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mustGit(t, ctx, wt, "add", "--", "work.txt", "projects/p/resume.md")
	mustGit(t, ctx, wt, "commit", "--quiet", "-m", "WIP pause")
	mustGit(t, ctx, wt, "push", "--quiet", "origin", "session/p")
	return wt
}

func revParse(ctx context.Context, t *testing.T, dir, rev string) string {
	t.Helper()
	id, err := gitx.RevParse(ctx, dir, rev)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// removeP removes session p, which must succeed, and returns what cg printed
// and the commit of origin's copy, "" when it is gone.
func removeP(ctx context.Context, t *testing.T, root string, change func(*RemoveOptions)) (log, left string) {
	t.Helper()
	opt := RemoveOptions{Options: defaultOpts(root), Backup: BackupDirect}
	if change != nil {
		change(&opt)
	}
	var buf bytes.Buffer
	if err := RemoveWith(ctx, "p", &opt, &buf); err != nil {
		t.Fatalf("%v\n%s", err, buf.String())
	}
	return buf.String(), backupAt(ctx, t, root)
}

func backupAt(ctx context.Context, t *testing.T, root string) string {
	t.Helper()
	at, err := gitx.RemoteBranchCommit(ctx, root, "origin", "session/p")
	if err != nil && !errors.Is(err, gitx.ErrNoRemoteBranch) {
		t.Fatal(err)
	}
	return at
}

// D1: the backup goes, cg names its commit, and the next pause can push.
func TestRemoveDeletesBackup(t *testing.T) {
	ctx, root, at := pausedAndLanded(t)
	log, left := removeP(ctx, t, root, nil)
	if left != "" || !strings.Contains(log, "deleted the backup session/p on origin (last commit "+at+")") {
		t.Errorf("origin still at %q\n%s", left, log)
	}
	pauseSession(ctx, t, root)
}

// D1 without a rebase, and through pull requests: the copy is the local tip or behind it.
func TestRemoveDeletesBackupAtTip(t *testing.T) {
	for _, behind := range []bool{false, true} {
		ctx, root := setupWorkspace(t)
		wt := pauseSession(ctx, t, root)
		mustGit(t, ctx, wt, "rm", "--quiet", "projects/p/resume.md")
		mustGit(t, ctx, wt, "commit", "--quiet", "-m", "resumed")
		if !behind {
			mustGit(t, ctx, wt, "push", "--quiet", "origin", "session/p")
		}
		mustGit(t, ctx, wt, "push", "--quiet", "origin", "HEAD:main")
		if log, left := removeP(ctx, t, root, func(o *RemoveOptions) { o.Backup = BackupPR }); left != "" {
			t.Errorf("behind %v: origin still at %s\n%s", behind, left, log)
		}
	}
}

// D2: a commit the local branch never had keeps the copy.
func TestRemoveKeepsForeignBackup(t *testing.T) {
	ctx, root, _ := pausedAndLanded(t)
	other := filepath.Join(t.TempDir(), "other")
	url, err := gitx.RemoteURL(ctx, root, "origin")
	if err != nil {
		t.Fatal(err)
	}
	mustGit(t, ctx, "", "clone", "--quiet", "--branch", "session/p", url, other)
	mustGit(t, ctx, other, "-c", "user.name=T", "-c", "user.email=t@example.com", "commit", "--quiet", "--allow-empty", "-m", "elsewhere")
	mustGit(t, ctx, other, "push", "--quiet", "origin", "session/p")
	want := revParse(ctx, t, other, "HEAD")
	if log, left := removeP(ctx, t, root, nil); left != want || !strings.Contains(log, "kept session/p on origin: its last commit "+want) {
		t.Errorf("origin at %q, want %s\n%s", left, want, log)
	}
}

// D2: without the reflog entry nothing shows that the local branch had the commit;
// nor does an entry that isn't a pause's.
func TestRemoveKeepsUnprovenBackup(t *testing.T) {
	t.Run("no reflog", func(t *testing.T) {
		ctx, root, at := pausedAndLanded(t)
		mustGit(t, ctx, root, "reflog", "expire", "--expire=all", "refs/heads/session/p")
		if log, left := removeP(ctx, t, root, nil); left != at || !strings.Contains(log, "kept session/p on origin") {
			t.Errorf("origin at %q, want %s\n%s", left, at, log)
		}
	})
	t.Run("not a pause", func(t *testing.T) {
		ctx, root := setupWorkspace(t)
		wt, err := Create(ctx, "p", defaultOpts(root), &bytes.Buffer{})
		if err != nil {
			t.Fatal(err)
		}
		mustGit(t, ctx, wt, "commit", "--quiet", "--allow-empty", "-m", "dropped")
		mustGit(t, ctx, wt, "push", "--quiet", "origin", "session/p")
		at := revParse(ctx, t, wt, "HEAD")
		mustGit(t, ctx, wt, "reset", "--quiet", "--hard", "origin/main")
		if log, left := removeP(ctx, t, root, nil); left != at || !strings.Contains(log, "kept session/p on origin") {
			t.Errorf("origin at %q, want %s\n%s", left, at, log)
		}
	})
}

// D2, just before the deletion: the copy moves between the question and the push.
func TestRemoveKeepsMovedBackup(t *testing.T) {
	ctx, root, _ := pausedAndLanded(t)
	main := revParse(ctx, t, root, "origin/main")
	prev := deleteRemoteBranch
	t.Cleanup(func() { deleteRemoteBranch = prev })
	deleteRemoteBranch = func(ctx context.Context, dir, remote, branch, commit string) error {
		mustGit(t, ctx, dir, "push", "--quiet", "--force", remote, main+":refs/heads/"+branch)
		return prev(ctx, dir, remote, branch, commit)
	}
	if log, left := removeP(ctx, t, root, nil); left != main || strings.Contains(log, "warning") ||
		!strings.Contains(log, "kept session/p on origin: it changed meanwhile, its last commit is now "+main) {
		t.Errorf("origin at %q, want %s\n%s", left, main, log)
	}
}

// D3: no copy, no word about one.
func TestRemoveNoBackup(t *testing.T) {
	ctx, root, _ := pausedAndLanded(t)
	mustGit(t, ctx, root, "push", "--quiet", "origin", ":session/p")
	if log, _ := removeP(ctx, t, root, nil); strings.Contains(log, "on origin") || strings.Contains(log, "warning") {
		t.Errorf("%s", log)
	}
}

// D4: an origin that can't be reached or refuses is a warning.
func TestRemoveBackupFailures(t *testing.T) {
	t.Run("ask", func(t *testing.T) {
		ctx, root, at := pausedAndLanded(t)
		prev := remoteBranchCommit
		remoteBranchCommit = func(context.Context, string, string, string) (string, error) { return "", errors.New("unreachable") }
		log, left := removeP(ctx, t, root, nil)
		remoteBranchCommit = prev
		if left != at || !strings.Contains(log, "warning: could not check the backup") {
			t.Errorf("origin at %q\n%s", left, log)
		}
	})
	t.Run("refused", func(t *testing.T) {
		ctx, root, at := pausedAndLanded(t)
		url, err := gitx.RemoteURL(ctx, root, "origin")
		if err != nil {
			t.Fatal(err)
		}
		mustGit(t, ctx, url, "config", "receive.denyDeletes", "true")
		if log, left := removeP(ctx, t, root, nil); left != at || !strings.Contains(log, "warning: could not delete the backup") {
			t.Errorf("origin at %q\n%s", left, log)
		}
	})
	t.Run("gone meanwhile", func(t *testing.T) {
		ctx, root, _ := pausedAndLanded(t)
		prev := deleteRemoteBranch
		t.Cleanup(func() { deleteRemoteBranch = prev })
		deleteRemoteBranch = func(ctx context.Context, dir, remote, branch, commit string) error {
			mustGit(t, ctx, dir, "push", "--quiet", remote, ":refs/heads/"+branch)
			return errors.New("refused")
		}
		if log, left := removeP(ctx, t, root, nil); left != "" || strings.Contains(log, "warning") || !strings.Contains(log, "is gone already") {
			t.Errorf("origin at %q\n%s", left, log)
		}
	})
}

// Whoever stops cg while it talks to origin still learns what is left to do: the
// local branch is gone by then, so a second run wouldn't look again.
func TestRemoveBackupSaysWhatItStarts(t *testing.T) {
	ctx, root, at := pausedAndLanded(t)
	var buf bytes.Buffer
	var asking, deleting string // what cg had printed by then
	prevAsk, prevDelete := remoteBranchCommit, deleteRemoteBranch
	t.Cleanup(func() { remoteBranchCommit, deleteRemoteBranch = prevAsk, prevDelete })
	remoteBranchCommit = func(ctx context.Context, dir, remote, branch string) (string, error) {
		asking = buf.String()
		return prevAsk(ctx, dir, remote, branch)
	}
	deleteRemoteBranch = func(ctx context.Context, dir, remote, branch, commit string) error {
		deleting = buf.String()
		return prevDelete(ctx, dir, remote, branch, commit)
	}
	opt := RemoveOptions{Options: defaultOpts(root), Backup: BackupDirect}
	if err := RemoveWith(ctx, "p", &opt, &buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(asking, "looking for the backup of session/p on origin") {
		t.Errorf("before the question:\n%s", asking)
	}
	want := "run `git -C " + session.ShellWord(root) + " push --quiet --no-follow-tags --recurse-submodules=no --force-with-lease=refs/heads/session/p:" + at + " origin :refs/heads/session/p`"
	if !strings.Contains(deleting, want) {
		t.Errorf("before the deletion, want %s in:\n%s", want, deleting)
	}
}

// Where git pushes to another place than it fetches from, or to several, the
// question says nothing about what would be deleted.
func TestRemoveKeepsBackupAtAnotherPushURL(t *testing.T) {
	for name, both := range map[string]bool{"another": false, "both": true} {
		t.Run(name, func(t *testing.T) {
			ctx, root, at := pausedAndLanded(t)
			url, err := gitx.RemoteURL(ctx, root, "origin")
			if err != nil {
				t.Fatal(err)
			}
			second := filepath.Join(t.TempDir(), "second.git")
			mustGit(t, ctx, "", "clone", "--quiet", "--bare", url, second)
			mustGit(t, ctx, second, "branch", "-m", "session/p", "shared")
			mustGit(t, ctx, second, "symbolic-ref", "refs/heads/session/p", "refs/heads/shared")
			if both {
				mustGit(t, ctx, root, "remote", "set-url", "--push", "--add", "origin", url)
			}
			mustGit(t, ctx, root, "remote", "set-url", "--push", "--add", "origin", second)
			log, left := removeP(ctx, t, root, nil)
			if left != at || !strings.Contains(log, "kept session/p on origin, if it is there") {
				t.Errorf("origin at %q, want %s\n%s", left, at, log)
			}
			if shared := revParse(ctx, t, second, "refs/heads/shared"); shared != at {
				t.Errorf("shared at %q, want %s", shared, at)
			}
		})
	}
}

// A link on origin stays: git would delete the branch it points to.
func TestRemoveKeepsLinkedBackup(t *testing.T) {
	ctx, root, at := pausedAndLanded(t)
	url, err := gitx.RemoteURL(ctx, root, "origin")
	if err != nil {
		t.Fatal(err)
	}
	mustGit(t, ctx, url, "branch", "-m", "session/p", "shared")
	mustGit(t, ctx, url, "symbolic-ref", "refs/heads/session/p", "refs/heads/shared")
	log, left := removeP(ctx, t, root, nil)
	if left != at || !strings.Contains(log, "is a link to refs/heads/shared") {
		t.Errorf("origin at %q\n%s", left, log)
	}
	if shared := revParse(ctx, t, url, "refs/heads/shared"); shared != at {
		t.Errorf("shared at %q, want %s", shared, at)
	}
}

// D5 and D6: where the copy isn't cg's to judge, it stays; D5 doesn't even ask.
func TestRemoveLeavesOriginAlone(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(context.Context, *testing.T, string, *RemoveOptions)
		asks   bool
	}{
		"not the workspace": {change: func(_ context.Context, _ *testing.T, _ string, o *RemoveOptions) { o.Backup = BackupKeep }},
		"force":             {change: func(_ context.Context, _ *testing.T, _ string, o *RemoveOptions) { o.Force = true }},
		"local": {change: func(ctx context.Context, t *testing.T, root string, o *RemoveOptions) {
			mustGit(t, ctx, root, "merge", "--quiet", "--ff-only", "origin/main")
			o.Local = true
		}},
		"prefix": {change: func(ctx context.Context, t *testing.T, root string, o *RemoveOptions) {
			o.BranchPrefix = "s/"
			mustGit(t, ctx, root+"--p", "branch", "-m", "s/p")
			mustGit(t, ctx, root, "push", "--quiet", "origin", "s/p")
		}},
		"another branch": {change: func(ctx context.Context, t *testing.T, root string, o *RemoveOptions) {
			o.Branch = "feature"
			mustGit(t, ctx, root+"--p", "branch", "-m", "feature")
			mustGit(t, ctx, root, "push", "--quiet", "origin", "feature")
		}},
		"pull requests": {asks: true, change: func(_ context.Context, _ *testing.T, _ string, o *RemoveOptions) { o.Backup = BackupPR }},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, root, at := pausedAndLanded(t)
			asked := false
			prev := remoteBranchCommit
			t.Cleanup(func() { remoteBranchCommit = prev })
			remoteBranchCommit = func(ctx context.Context, dir, remote, branch string) (string, error) {
				asked = true
				return prev(ctx, dir, remote, branch)
			}
			log, left := removeP(ctx, t, root, func(o *RemoveOptions) { tc.change(ctx, t, root, o) })
			if left != at || asked != tc.asks || strings.Contains(log, "kept session/p on origin") != tc.asks {
				t.Errorf("origin at %q, want %s; asked %v\n%s", left, at, asked, log)
			}
		})
	}
}

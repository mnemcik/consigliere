package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/rename"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// startSession runs the session-start hook in repo, and returns what it says to
// the user and to Claude. The run it starts is a process of its own, and the
// hook waits for its end, however slow the machine is.
func startSession(t *testing.T, repo string) (user, claude string) {
	t.Helper()
	was := namesLimits
	defer func() { namesLimits = was }()
	namesLimits.hook, namesLimits.wait, namesLimits.origin = 4*time.Minute, 2*time.Minute, time.Minute
	return startSessionWithLimits(t, repo)
}

func startSessionWithLimits(t *testing.T, repo string) (user, claude string) {
	t.Helper()
	t.Setenv("CLAUDE_PROJECT_DIR", repo)
	if os.Getenv(envTestAsCg) == "" {
		t.Setenv(envTestAsCg, "0s")
	}
	out, err := runSession(t, repo, "{}", "pull-latest")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return hookTexts(t, out)
}

func hookTexts(t *testing.T, out string) (user, claude string) {
	t.Helper()
	if out == "" {
		return "", ""
	}
	var got struct {
		SystemMessage      string
		HookSpecificOutput struct{ AdditionalContext string }
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("not one JSON object: %v\n%s", err, out)
	}
	return got.SystemMessage, got.HookSpecificOutput.AdditionalContext
}

const renamedLine = "cg: Renamed 1 project and 1 area to the new name rule. The record: .cg/renames.json."

func silent(t *testing.T, repo string) {
	t.Helper()
	if user, claude := startSession(t, repo); user != "" || claude != "" {
		t.Errorf("it says %q, and to Claude %q", user, claude)
	}
}

// C1, C10, C11: it renames by itself, says so once and is silent after that.
func TestSessionStartRenames(t *testing.T) {
	for _, strategy := range []string{"", workspace.StrategyDirectToMain} {
		t.Run("strategy "+strategy, func(t *testing.T) {
			repo, origin := applyWorkspace(t, strategy)
			writeFile(t, repo, "projects/My Project/local.txt", "x")
			writeFile(t, repo, ".git/info/exclude", "local.txt\n")
			user, claude := startSession(t, repo)
			want := renamedLine + " Files git doesn't track, moved to the new folders of renamed projects: 1."
			if user != want || claude != want {
				t.Errorf("user %q, Claude %q", user, claude)
			}
			wantRenamed(t, repo, "HEAD")
			if origin != "" {
				wantRenamed(t, origin, "main")
			}
			if _, err := os.Stat(filepath.Join(repo, "projects", "my-project", "local.txt")); err != nil {
				t.Error(err)
			}
			silent(t, repo)
			if got := gitOut(t, repo, "status", "--porcelain"); got != "" {
				t.Errorf("status:\n%s", got)
			}
		})
	}
}

// C10: valid names start nothing.
func TestSessionStartWithNothingToRename(t *testing.T) {
	repo, _ := applyWorkspace(t, "")
	mustGit(t, context.Background(), repo, "rm", "-rq", "projects/My Project", "areas/Ops.md")
	commitAll(t, repo)
	stubNamesRun(t, func(string) { t.Error("a run was started") })
	silent(t, repo)
}

// stubNamesRun puts run in place of the process that renames.
func stubNamesRun(t *testing.T, run func(root string)) {
	t.Helper()
	was := startNamesRun
	t.Cleanup(func() { startNamesRun = was })
	startNamesRun = func(root string) (<-chan struct{}, error) {
		done := make(chan struct{})
		defer close(done)
		run(root)
		return done, nil
	}
}

// C2: a main checkout that is only behind the rename starts nothing.
func TestSessionStartBehindTheRename(t *testing.T) {
	ctx := context.Background()
	repo, origin := applyWorkspace(t, workspace.StrategyDirectToMain)
	other := filepath.Join(t.TempDir(), "other")
	mustGit(t, ctx, "", "clone", "--quiet", origin, other)
	mustGit(t, ctx, other, "config", "user.name", "o")
	mustGit(t, ctx, other, "config", "user.email", "o@example.com")
	mustGit(t, ctx, other, "config", "commit.gpgsign", "false")
	if _, _, err := runCgSplit(t, other, "migrate", "names", "--apply"); err != nil {
		t.Fatal(err)
	}
	mustGit(t, ctx, repo, "fetch", "--quiet")
	writeFile(t, repo, "ideas/i.md", "changed") // no pull into a tree with changes
	stubNamesRun(t, func(string) { t.Error("a run was started") })
	silent(t, repo)
	if _, err := os.Stat(filepath.Join(repo, "projects", "My Project")); err != nil {
		t.Error(err)
	}
}

// C3: the hook doesn't wait for a slow run, which goes on and is reported at the
// next start.
func TestSessionStartLeavesASlowRun(t *testing.T) {
	repo, _ := applyWorkspace(t, "")
	t.Setenv(envTestAsCg, "15s")
	before := time.Now()
	if user, claude := startSessionWithLimits(t, repo); user != "" || claude != "" {
		t.Errorf("it says %q, %q", user, claude)
	}
	if took := time.Since(before); took < namesLimits.wait || took > namesLimits.wait+8*time.Second {
		t.Errorf("the hook took %v", took)
	}
	for deadline := time.Now().Add(time.Minute); len(rename.ReadAuto(context.Background(), repo).Done) == 0; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the run left no result")
		}
	}
	wantRenamed(t, repo, "HEAD")
	t.Setenv(envTestAsCg, "0s")
	if user, _ := startSession(t, repo); user != renamedLine {
		t.Errorf("the next start says %q", user)
	}
	silent(t, repo)
}

// C4: two starts together make one rename and one line.
func TestTwoSessionStartsTogether(t *testing.T) {
	repo, _ := applyWorkspace(t, "")
	before := gitOut(t, repo, "rev-list", "--count", "HEAD")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_PROJECT_DIR", repo)
	t.Setenv(envTestAsCg, "0s")
	t.Setenv("CONSIGLIERE_AUTO_UPDATE", "0")
	outs := make([]strings.Builder, 2)
	cmds := make([]*exec.Cmd, 2)
	for i := range cmds {
		cmds[i] = exec.Command(exe, "session", "pull-latest") //nolint:gosec,noctx // this test's own program
		cmds[i].Dir, cmds[i].Stdout, cmds[i].Stderr = repo, &outs[i], &outs[i]
		if err := cmds[i].Start(); err != nil {
			t.Fatal(err)
		}
	}
	for i := range cmds {
		if err := cmds[i].Wait(); err != nil {
			t.Errorf("%v\n%s", err, outs[i].String())
		}
	}
	for deadline := time.Now().Add(time.Minute); gitOut(t, repo, "rev-list", "--count", "HEAD") == before || rename.ReadAuto(context.Background(), repo).Run != nil; time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no run finished")
		}
	}
	// One hook says it to the user and to Claude. On a slow machine neither does,
	// and the next start does.
	said := outs[0].String() + outs[1].String()
	want := 2
	if user, _ := startSession(t, repo); user != "" {
		said, want = said+user, 1
	}
	if n := strings.Count(said, "Renamed 1 project"); n != want {
		t.Errorf("said %d times, want %d:\n%s", n, want, said)
	}
	if after := gitOut(t, repo, "rev-list", "--count", "HEAD"); before != "2" || after != "3" {
		t.Errorf("commits: %s before, %s after", before, after)
	}
}

// C5: a failure is said once, and tried again at every start.
func TestSessionStartRenameFails(t *testing.T) {
	repo, _ := applyWorkspace(t, "")
	writeFile(t, repo, ".cg/renames.json", "{") // it would lose entries
	commitAll(t, repo)
	head := gitOut(t, repo, "rev-parse", "HEAD")
	runs := 0
	was := startNamesRun
	t.Cleanup(func() { startNamesRun = was })
	startNamesRun = func(root string) (<-chan struct{}, error) { runs++; return was(root) }

	user, claude := startSession(t, repo)
	if !strings.Contains(user, "couldn't rename") || !strings.Contains(user, migrateNamesCommand) || claude != user ||
		strings.Contains(user, "renames.json") || strings.Contains(user, "My Project") {
		t.Errorf("user %q, Claude %q", user, claude)
	}
	silent(t, repo)
	if runs != 2 || gitOut(t, repo, "rev-parse", "HEAD") != head {
		t.Errorf("%d runs", runs)
	}
	// Another reason is said, and then the rename once nothing is in the way.
	writeFile(t, repo, ".cg/renames.json", strings.Repeat(" ", session.MaxRenamesBytes+1))
	commitAll(t, repo)
	if user, _ := startSession(t, repo); !strings.Contains(user, "couldn't rename") {
		t.Errorf("another reason: %q", user)
	}
	mustGit(t, context.Background(), repo, "rm", "-q", ".cg/renames.json")
	commitAll(t, repo)
	if user, _ := startSession(t, repo); user != renamedLine {
		t.Errorf("after that: %q", user)
	}
	if got := rename.ReadAuto(context.Background(), repo); got.Said != "" || got.Run != nil {
		t.Errorf("remembered: %+v", got)
	}
}

// C6.
func TestSessionStartWithUnpushedCommits(t *testing.T) {
	repo, origin := applyWorkspace(t, workspace.StrategyDirectToMain)
	writeFile(t, repo, "ideas/j.md", "x")
	commitAll(t, repo)
	user, claude := startSession(t, repo)
	if !strings.Contains(user, "has commits that origin doesn't have, so nothing was renamed") || claude != user {
		t.Errorf("user %q, Claude %q", user, claude)
	}
	silent(t, repo)
	mustGit(t, context.Background(), repo, "push", "--quiet", "origin", "main")
	if user, _ := startSession(t, repo); user != renamedLine {
		t.Errorf("after the push: %q", user)
	}
	if got := gitOut(t, origin, "ls-tree", "-r", "--name-only", "main"); !strings.Contains(got, "projects/my-project/README.md") {
		t.Errorf("origin has\n%s", got)
	}
}

// C7: cg asks Claude to offer it, unless an earlier run's branch exists or
// origin doesn't answer.
func TestSessionStartThroughPullRequests(t *testing.T) {
	ctx := context.Background()
	repo, origin := applyWorkspace(t, "pr")
	stubNamesRun(t, func(string) { t.Error("a run was started") })
	head := gitOut(t, repo, "rev-parse", "HEAD")
	for range 2 {
		user, claude := startSession(t, repo)
		if user != "" || !strings.Contains(claude, "Offer the user to run `"+migrateNamesCommand+"`") {
			t.Errorf("user %q, Claude %q", user, claude)
		}
	}
	mustGit(t, ctx, repo, "branch", "session/cg-rename-names")
	silent(t, repo)
	mustGit(t, ctx, repo, "push", "--quiet", "origin", "session/cg-rename-names")
	mustGit(t, ctx, repo, "branch", "-D", "session/cg-rename-names")
	silent(t, repo)
	mustGit(t, ctx, repo, "push", "--quiet", "origin", ":session/cg-rename-names")
	if _, claude := startSession(t, repo); claude == "" {
		t.Error("not offered after the branch was deleted")
	}
	if err := os.Rename(origin, origin+".gone"); err != nil {
		t.Fatal(err)
	}
	if _, claude := startSession(t, repo); claude != "" {
		t.Errorf("origin doesn't answer, and it says %q", claude)
	}
	// Also when the settings changed after the run was started.
	if err := os.Rename(origin+".gone", origin); err != nil {
		t.Fatal(err)
	}
	if out, err := runSession(t, repo, "", "rename-names", repo); err != nil || out != "" {
		t.Errorf("a run: %v, %q", err, out)
	}
	if got := rename.ReadAuto(ctx, repo); got.Run != nil || len(got.Done) != 0 {
		t.Errorf("the run tried to rename: %+v", got)
	}
	if gitOut(t, repo, "rev-parse", "HEAD") != head || gitOut(t, repo, "for-each-ref", "refs/heads", "--format=%(refname)") != "refs/heads/main" ||
		strings.Contains(gitOut(t, origin, "for-each-ref"), "cg-rename") {
		t.Error("something was committed")
	}
}

// C8, C11.
func TestSessionStartAsksForNames(t *testing.T) {
	repo, _ := applyWorkspace(t, "")
	writeFile(t, repo, "projects/###/README.md", "x")
	if err := os.Symlink("my-target", filepath.Join(repo, "projects", "A Link")); err != nil {
		t.Skip(err)
	}
	commitAll(t, repo)
	user, claude := startSession(t, repo)
	wantLines(t, user, renamedLine, "1 with an old name can't be renamed by cg, because it is a link")
	wantLines(t, claude, renamedLine, "ask the user", migrateNamesCommand+" --name <ID>=<new name>", "\nIDs: p-")
	if strings.Contains(user+claude, "###") || strings.Contains(user+claude, "A Link") || strings.Contains(user, "p-") {
		t.Errorf("a name:\n%s\n%s", user, claude)
	}
	user, claude = startSession(t, repo)
	if user != "" || !strings.Contains(claude, "\nIDs: p-") || strings.Contains(claude, "link") {
		t.Errorf("the next start: %q, %q", user, claude)
	}
	// The link isn't named again together with another result.
	if err := changeAuto(context.Background(), repo, func(a *rename.Auto) { a.Done = []rename.AutoDone{{Moved: 1}} }); err != nil {
		t.Fatal(err)
	}
	if user, _ = startSession(t, repo); !strings.Contains(user, "moved") || strings.Contains(user, "link") {
		t.Errorf("another result: %q", user)
	}
	// An old name that comes back can be what an older branch left.
	if strings.Contains(claude, "leftover") {
		t.Errorf("not renamed before: %q", claude)
	}
	id := claude[strings.Index(claude, "IDs: ")+len("IDs: "):]
	if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply", "--name", id+"=asked"); err != nil {
		t.Fatal(err)
	}
	silent(t, repo)
}

// C9: a rename that a pull brings is finished here, and only then.
func TestSessionStartFinishesAPulledRename(t *testing.T) {
	ctx := context.Background()
	repo, origin := applyWorkspace(t, workspace.StrategyDirectToMain)
	other := filepath.Join(t.TempDir(), "other")
	mustGit(t, ctx, "", "clone", "--quiet", origin, other)
	mustGit(t, ctx, other, "config", "user.name", "o")
	mustGit(t, ctx, other, "config", "user.email", "o@example.com")
	mustGit(t, ctx, other, "config", "commit.gpgsign", "false")
	// The new folder comes with a file where this checkout has an ignored one.
	writeFile(t, repo, ".git/info/exclude", "*.local\n")
	writeFile(t, repo, "projects/My Project/a.local", "mine")
	writeFile(t, repo, "projects/My Project/sub/b.local", "mine")
	if _, _, err := runCgSplit(t, other, "migrate", "names", "--apply"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, other, "projects/my-project/a.local", "theirs")
	commitAll(t, other)
	mustGit(t, ctx, other, "push", "--quiet", "origin", "HEAD:main")

	user, _ := startSession(t, repo)
	wantLines(t, user, "Pulled origin/main", "moved to the new folders of renamed projects: 1.", "Left in the old folders of renamed projects: 1.", ".cg/renames.json has the old and the new names.")
	read := func(p string) string {
		b, _ := os.ReadFile(filepath.Join(repo, filepath.FromSlash(p))) //nolint:gosec // a path of this test
		return string(b)
	}
	if read("projects/my-project/sub/b.local") != "mine" || read("projects/my-project/a.local") != "theirs" || read("projects/My Project/a.local") != "mine" {
		t.Error("the files aren't where they belong")
	}
	silent(t, repo)
	// No later start moves anything, also when nothing is in the way any more: the
	// old folder can be a new project by then.
	if err := os.Remove(filepath.Join(repo, "projects", "my-project", "a.local")); err != nil {
		t.Fatal(err)
	}
	silent(t, repo)
	if read("projects/My Project/a.local") != "mine" {
		t.Error("a later start moved a file")
	}
}

// C12: a file that can't be read counts as empty. A run that was cut off after
// it landed is reported, and the files it didn't move stay.
func TestSessionStartAfterACutOffRun(t *testing.T) {
	ctx := context.Background()
	repo, _ := applyWorkspace(t, "")
	if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); err != nil {
		t.Fatal(err)
	}
	landed := gitOut(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, ".git/cg-rename.json", "{")
	silent(t, repo)
	writeFile(t, repo, "projects/My Project/left.txt", "x")
	writeFile(t, repo, ".git/info/exclude", "left.txt\n")
	if err := (&rename.Auto{Run: &rename.AutoRun{Commit: landed}}).Write(ctx, repo); err != nil {
		t.Fatal(err)
	}
	user, _ := startSession(t, repo)
	wantLines(t, user, renamedLine, "That run was cut off. Files that git doesn't track can still be in the old folders", ".cg/renames.json has the old and the new names.")
	silent(t, repo)
	if _, err := os.Stat(filepath.Join(repo, "projects", "My Project", "left.txt")); err != nil {
		t.Error(err)
	}
	if got := gitOut(t, repo, "status", "--porcelain"); got != "" {
		t.Errorf("status:\n%s", got)
	}
}

const unignoredText = "git ignored 1 of them before and doesn't any more"

// What a run leaves to correct is said, as a number: files that git ignored
// under the old name only, and an index in a renamed project.
func TestSessionStartSaysWhatToCorrect(t *testing.T) {
	repo, _ := applyWorkspace(t, "")
	writeFile(t, repo, ".cg.json", `{"type":"consigliere","indexes":{"ideas":"projects/My Project/ideas.md"}}`)
	writeFile(t, repo, "projects/My Project/ideas.md", "x")
	writeFile(t, repo, ".gitignore", "/projects/My Project/secret.env\n")
	commitAll(t, repo)
	writeFile(t, repo, "projects/My Project/secret.env", "x")
	user, claude := startSession(t, repo)
	wantLines(t, user, renamedLine, unignoredText, "Paths under indexes in .cg.json that still have an old name, to correct so that cg finds the index: 1.")
	if claude != user || strings.Contains(user, "secret") || strings.Contains(user, "My Project") {
		t.Errorf("user %q, Claude %q", user, claude)
	}
	if got := gitOut(t, repo, "status", "--porcelain"); got != "?? projects/my-project/secret.env" {
		t.Errorf("status:\n%s", got)
	}
}

// The same when a pull brings the rename. Claude is told too, because it often
// commits.
func TestSessionStartSaysWhatAPulledRenameUnignored(t *testing.T) {
	ctx := context.Background()
	repo, origin := applyWorkspace(t, workspace.StrategyDirectToMain)
	writeFile(t, repo, ".gitignore", "/projects/My Project/*.env\n")
	commitAll(t, repo)
	mustGit(t, ctx, repo, "push", "--quiet", "origin", "main")
	other := filepath.Join(t.TempDir(), "other")
	mustGit(t, ctx, "", "clone", "--quiet", origin, other)
	mustGit(t, ctx, other, "config", "user.name", "o")
	mustGit(t, ctx, other, "config", "user.email", "o@example.com")
	mustGit(t, ctx, other, "config", "commit.gpgsign", "false")
	if _, _, err := runCgSplit(t, other, "migrate", "names", "--apply"); err != nil {
		t.Fatal(err)
	}
	mustGit(t, ctx, other, "push", "--quiet", "origin", "HEAD:main")
	writeFile(t, repo, "projects/My Project/a.env", "mine")
	user, claude := startSession(t, repo)
	if !strings.Contains(user, unignoredText) || !strings.Contains(claude, unignoredText) {
		t.Errorf("user %q, Claude %q", user, claude)
	}
}

// A pull that leaves no time for the files: it is said, and no later start walks
// the old folder, which can be a new project by then.
func TestSessionStartWithoutTimeAfterThePull(t *testing.T) {
	ctx := context.Background()
	repo, _ := applyWorkspace(t, "")
	from := gitOut(t, repo, "rev-parse", "HEAD")
	if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); err != nil {
		t.Fatal(err)
	}
	to := gitOut(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, ".git/info/exclude", "a.env\n")
	writeFile(t, repo, "projects/My Project/a.env", "x") // as the pull would have left it
	was := namesLimits
	defer func() { namesLimits = was }()
	namesLimits.hook, namesLimits.late = time.Second, time.Minute
	started := time.Now().Add(-time.Hour)
	for _, c := range []struct {
		from string
		said bool
	}{{from, true}, {to, false}} {
		user, claude := namesAtStart(ctx, repo, started, &session.PullResult{From: c.from, To: to})
		if got := strings.Contains(strings.Join(user, ""), "There was no time to move"); got != c.said || !slices.Equal(user, claude) {
			t.Errorf("%+v: user %q, Claude %q", c, user, claude)
		}
	}
	// Nothing in the old folder, so nothing to say.
	if err := os.RemoveAll(filepath.Join(repo, "projects", "My Project")); err != nil {
		t.Fatal(err)
	}
	if user, _ := namesAtStart(ctx, repo, started, &session.PullResult{From: from, To: to}); len(user) != 0 {
		t.Errorf("without an old folder: %q", user)
	}
	writeFile(t, repo, "projects/My Project/a.env", "x")
	// Not even time to find out what the pull brought.
	n := &namesStart{root: repo}
	ended, cancel := context.WithCancel(ctx)
	cancel()
	if got := n.tidy(ended, ended, &session.PullResult{From: from, To: to}); len(got) != 1 || !strings.Contains(got[0], "it isn't known whether the pull brought new names") {
		t.Errorf("%q", got)
	}
	namesLimits = was
	silent(t, repo)
	if _, err := os.Stat(filepath.Join(repo, "projects", "My Project", "a.env")); err != nil {
		t.Error(err)
	}
}

func TestDoneTextWithNothingToSay(t *testing.T) {
	if got := doneText(&rename.AutoDone{Moved: -1}); got != "" {
		t.Errorf("%q", got)
	}
}

func TestSessionStartWithTheMainCheckoutElsewhere(t *testing.T) {
	repo, _ := applyWorkspace(t, "")
	mustGit(t, context.Background(), repo, "checkout", "--quiet", "-b", "elsewhere")
	user, _ := startSession(t, repo)
	wantLines(t, user, renamedLine, "The main checkout doesn't have the rename yet.")
	silent(t, repo)
}

// A run that only finishes one that was cut off lands nothing, and neither does
// one that finds commits which origin doesn't have.
func TestSessionRenameRunLandsNothing(t *testing.T) {
	ctx := context.Background()
	repo, origin := applyWorkspace(t, workspace.StrategyDirectToMain)
	t.Setenv("CLAUDE_PROJECT_DIR", repo)
	run := func(why string) {
		t.Helper()
		before := gitOut(t, origin, "rev-parse", "main")
		if out, err := runSession(t, repo, "", "rename-names", repo); err != nil || out != "" {
			t.Errorf("%s: %v, %q", why, err, out)
		}
		if gitOut(t, origin, "rev-parse", "main") != before {
			t.Errorf("%s: something was pushed", why)
		}
		if got := rename.ReadAuto(ctx, repo); got.Run != nil || len(got.Done) != 0 {
			t.Errorf("%s: remembered %+v", why, got)
		}
	}
	writeFile(t, repo, "ideas/unpushed.md", "x")
	commitAll(t, repo)
	run("commits that origin doesn't have")
	mustGit(t, ctx, repo, "push", "--quiet", "origin", "main")
	if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); err != nil {
		t.Fatal(err)
	}
	writeFile(t, repo, "ideas/older.md", "See [P](../projects/My%20Project/README.md).") // as an older branch brings it
	commitAll(t, repo)
	mustGit(t, ctx, repo, "push", "--quiet", "origin", "main")
	run("only a reference to an earlier rename")
}

// A run that was cut off right after its push: git here doesn't know of it yet.
func TestSessionRenameFindsAnUnnoticedPush(t *testing.T) {
	ctx := context.Background()
	repo, _ := applyWorkspace(t, workspace.StrategyDirectToMain)
	t.Setenv("CLAUDE_PROJECT_DIR", repo)
	head := gitOut(t, repo, "rev-parse", "HEAD")
	if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); err != nil {
		t.Fatal(err)
	}
	landed := gitOut(t, repo, "rev-parse", "HEAD")
	mustGit(t, ctx, repo, "reset", "--quiet", "--hard", head)
	mustGit(t, ctx, repo, "update-ref", "refs/remotes/origin/main", head)
	if err := (&rename.Auto{Run: &rename.AutoRun{Commit: landed}}).Write(ctx, repo); err != nil {
		t.Fatal(err)
	}
	if _, err := runSession(t, repo, "", "rename-names", repo); err != nil {
		t.Fatal(err)
	}
	got := rename.ReadAuto(ctx, repo)
	if got.Run != nil || len(got.Done) != 1 || got.Done[0] != (rename.AutoDone{Projects: 1, Areas: 1, CutOff: true, Pending: true}) {
		t.Errorf("remembered %+v", got)
	}
}

// lostPush is a workspace whose run could read origin and not push to it, so that
// it isn't known whether the push arrived. commit is what it wanted to land.
func lostPush(t *testing.T) (repo, origin, head, commit string) {
	t.Helper()
	ctx := context.Background()
	repo, origin = applyWorkspace(t, workspace.StrategyDirectToMain)
	t.Setenv("CLAUDE_PROJECT_DIR", repo)
	head = gitOut(t, repo, "rev-parse", "HEAD")
	mustGit(t, ctx, repo, "config", "remote.origin.pushurl", unreachable)
	got := runNames(t, repo)
	if got.Run == nil || len(got.Done) != 1 || rename.KindOf(got.Done[0].Failure) != rename.FailedRemote {
		t.Fatalf("remembered %+v", got)
	}
	mustGit(t, ctx, repo, "config", "--unset", "remote.origin.pushurl")
	return repo, origin, head, got.Run.Commit
}

const unreachable = "https://127.0.0.1:1/x.git"

// runNames runs what a session start starts, and returns what is remembered.
func runNames(t *testing.T, repo string) *rename.Auto {
	t.Helper()
	_, _ = runSession(t, repo, "", "rename-names", repo) // it can end with an error
	return rename.ReadAuto(context.Background(), repo)
}

// A run that loses origin can have pushed all the same: the next one finds out.
func TestSessionRenameAfterOriginWasLost(t *testing.T) {
	repo, origin, head, commit := lostPush(t)
	mustGit(t, context.Background(), repo, "push", "--quiet", origin, commit+":refs/heads/main")
	if gitOut(t, repo, "rev-parse", "HEAD") != head {
		t.Fatal("the checkout moved")
	}
	if got := runNames(t, repo); got.Run != nil || len(got.Done) != 2 || got.Done[1] != (rename.AutoDone{Projects: 1, Areas: 1, CutOff: true, Pending: true}) {
		t.Errorf("remembered %+v", got)
	}
}

// A push that didn't arrive, and then the same rename by someone else: cg claims
// nothing. Neither does it after a run that couldn't even read origin.
func TestSessionRenameClaimsOnlyItsOwn(t *testing.T) {
	ctx := context.Background()
	repo, _, _, _ := lostPush(t)
	// Made in the same second on the same parent, both commits would be one.
	writeFile(t, repo, "ideas/other.md", "x")
	commitAll(t, repo)
	mustGit(t, ctx, repo, "push", "--quiet", "origin", "main")
	if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); err != nil {
		t.Fatal(err)
	}
	if user, _ := startSession(t, repo); strings.Contains(user, "Renamed") || strings.Contains(user, "cut off") {
		t.Errorf("it says %q", user)
	}
	silent(t, repo)

	repo, _ = applyWorkspace(t, workspace.StrategyDirectToMain)
	t.Setenv("CLAUDE_PROJECT_DIR", repo)
	mustGit(t, ctx, repo, "remote", "set-url", "origin", unreachable)
	if got := runNames(t, repo); got.Run != nil || len(got.Done) != 1 || rename.KindOf(got.Done[0].Failure) != rename.FailedRemote {
		t.Errorf("offline: remembered %+v", got)
	}
}

// C5, C10: renamed by hand after a lost push, then offline. Nothing is left to
// rename, so no start says that it couldn't.
func TestSessionStartOfflineWithNothingLeft(t *testing.T) {
	ctx := context.Background()
	repo, _, _, _ := lostPush(t)
	if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); err != nil {
		t.Fatal(err)
	}
	mustGit(t, ctx, repo, "remote", "set-url", "origin", unreachable)
	for range 2 {
		if user, _ := startSession(t, repo); strings.Contains(user, "couldn't rename") {
			t.Errorf("it says %q", user)
		}
	}
	if rename.ReadAuto(ctx, repo).Run == nil {
		t.Error("the run is forgotten before origin could be asked")
	}
}

// The commit of an earlier run can be gone, after a rewrite and git gc: it is
// said once, and the rename goes on.
func TestSessionStartWhenTheCommitIsGone(t *testing.T) {
	repo, _ := applyWorkspace(t, "")
	if err := (&rename.Auto{Run: &rename.AutoRun{Commit: strings.Repeat("1", 40)}}).Write(context.Background(), repo); err != nil {
		t.Fatal(err)
	}
	user, _ := startSession(t, repo)
	wantLines(t, user, "What an earlier run did isn't known any more", renamedLine)
	silent(t, repo)
}

// A run that only found another one at work leaves the result to that one.
func TestSessionRenameWhileAnotherRuns(t *testing.T) {
	ctx := context.Background()
	repo, _ := applyWorkspace(t, "")
	if err := noteUnstarted(ctx, repo, cgerr.New(cgerr.ExitPushFail, "another rename")); err == nil {
		t.Error("the error is lost")
	}
	if got := rename.ReadAuto(ctx, repo); len(got.Done) != 0 {
		t.Errorf("remembered %+v", got)
	}
	if err := noteUnstarted(ctx, repo, errors.New("x")); err != nil {
		t.Error(err)
	}
	if got := rename.ReadAuto(ctx, repo); len(got.Done) != 1 {
		t.Errorf("remembered %+v", got)
	}
}

// The result of a run that was cut off is kept before the next one goes on, and
// it isn't lost when that one fails.
func TestSessionRenameKeepsWhatACutOffRunDid(t *testing.T) {
	ctx := context.Background()
	repo, _ := applyWorkspace(t, "")
	if _, _, err := runCgSplit(t, repo, "migrate", "names", "--apply"); err != nil {
		t.Fatal(err)
	}
	landed := gitOut(t, repo, "rev-parse", "HEAD")
	writeFile(t, repo, "projects/Another One/README.md", "x")
	writeFile(t, repo, "ideas/k.md", "[x](../projects/Another%20One/README.md)")
	commitAll(t, repo)
	if err := (&rename.Auto{Run: &rename.AutoRun{Commit: landed}}).Write(ctx, repo); err != nil {
		t.Fatal(err)
	}
	mustGit(t, ctx, repo, "config", "commit.gpgsign", "true")
	mustGit(t, ctx, repo, "config", "gpg.program", filepath.Join(t.TempDir(), "none"))
	user, _ := startSession(t, repo)
	wantLines(t, user, renamedLine, "That run was cut off.", "couldn't rename")
}

// C7: a git command that is slow to end doesn't hold up the start.
func TestSessionStartDoesntWaitForOrigin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in for ssh is a shell command")
	}
	ctx := context.Background()
	repo, _ := applyWorkspace(t, "pr")
	mustGit(t, ctx, repo, "remote", "set-url", "origin", "ssh://git@example.invalid/x.git")
	mustGit(t, ctx, repo, "config", "core.sshCommand", "sleep 20 #") // it keeps git's output open
	mustGit(t, ctx, repo, "config", "ssh.variant", "simple")
	cfg, err := workspace.Detect(repo)
	if err != nil {
		t.Fatal(err)
	}
	l, err := namesLander(ctx, io.Discard, repo, cfg)
	if err != nil {
		t.Fatal(err)
	}
	was := namesLimits
	defer func() { namesLimits = was }()
	namesLimits.origin = 500 * time.Millisecond
	before := time.Now()
	if (&namesStart{root: repo, l: l}).mayOffer(ctx) {
		t.Error("offered without an answer")
	}
	if took := time.Since(before); took > 3*time.Second {
		t.Errorf("it took %v", took)
	}
}

func TestFailureTexts(t *testing.T) {
	for _, k := range []rename.FailureKind{rename.FailedTimeout, rename.FailedBusy, rename.FailedUnsure, rename.FailedBlocked, rename.FailedRemote, rename.FailedOther} {
		if got := failureText(k); !strings.HasPrefix(got, "cg: ") || strings.Contains(got, "nothing") {
			t.Errorf("%s: %q", k, got)
		}
	}
	if got := askNames(&rename.Open{NoName: make([]string, 30), Leftovers: 2}); !strings.Contains(got, " and 10 more") || !strings.Contains(got, "For 2 of them") {
		t.Errorf("%q", got)
	}
}

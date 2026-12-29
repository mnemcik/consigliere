package cmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/notice"
	"github.com/mnemcik/consigliere/internal/workspace"
)

const updatedLine = "✅ cg updated to v1.2.0 (from v1.0.0)"

// updatedCg makes this cg one that the background update has just installed, with a
// config folder of its own, which it returns.
func updatedCg(t *testing.T) string {
	t.Helper()
	was := Version
	Version = "1.2.0"
	t.Cleanup(func() { Version = was })
	t.Setenv("CONSIGLIERE_AUTO_UPDATE", "0")
	t.Setenv("CONSIGLIERE_NO_UPDATE_NOTICE", "")
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	writeFile(t, config, "consigliere/updated.json", `{"fromVersion":"v1.0.0","toVersion":"v1.2.0","updatedAt":"2026-01-01T00:00:00Z"}`)
	return filepath.Join(config, "consigliere")
}

func wantUpdatedOnce(t *testing.T, ws string) {
	t.Helper()
	user, claude := startSession(t, ws)
	if first, _, _ := strings.Cut(user, "\n"); first != updatedLine {
		t.Errorf("the user is told %q", user)
	}
	if !strings.HasPrefix(claude, "cg, the program") || !strings.Contains(claude, "v1.2.0 (from v1.0.0)") {
		t.Errorf("Claude is told %q", claude)
	}
	if user, claude := startSession(t, ws); strings.Contains(user+claude, "v1.2.0") {
		t.Errorf("again: %q, and to Claude %q", user, claude)
	}
}

// namedWorkspace is a workspace in a repository that lands locally, without old names.
func namedWorkspace(t *testing.T) string {
	t.Helper()
	repo, _ := applyWorkspace(t, "")
	mustGit(t, context.Background(), repo, "rm", "-rq", "projects/My Project", "areas/Ops.md")
	commitAll(t, repo)
	return repo
}

func TestSessionStartShowsTheUpdate(t *testing.T) {
	t.Run("local landing", func(t *testing.T) {
		updatedCg(t)
		wantUpdatedOnce(t, namedWorkspace(t))
	})
	t.Run("without git", func(t *testing.T) {
		updatedCg(t)
		ws := t.TempDir()
		writeFile(t, ws, workspace.ConfigFile, `{"type":"consigliere"}`)
		wantUpdatedOnce(t, ws)
	})
	t.Run("unreadable .cg.json", func(t *testing.T) {
		updatedCg(t)
		ws := namedWorkspace(t)
		writeFile(t, ws, workspace.ConfigFile, `null`)
		wantUpdatedOnce(t, ws)
	})
	t.Run("outside a workspace", func(t *testing.T) {
		state := updatedCg(t)
		if user, claude := startSession(t, t.TempDir()); user != "" || claude != "" {
			t.Errorf("it says %q, and to Claude %q", user, claude)
		}
		if _, err := os.Stat(filepath.Join(state, "updated-shown-session")); !os.IsNotExist(err) {
			t.Errorf("it counts as shown (%v)", err)
		}
	})
}

// shippedHooks are the commands that the hook wrappers and the status line run.
func shippedHooks(t *testing.T) [][]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join("..", "templates", "workspace", ".claude", "hooks", "*.sh"))
	if err != nil || len(files) < 6 {
		t.Fatalf("%d hook wrappers: %v", len(files), err)
	}
	cmds := make([][]string, 0, len(files)+1)
	for _, f := range append(files, filepath.Join("..", "templates", "workspace", ".claude", "statusline.sh")) {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		m := regexp.MustCompile(`(?m)^exec cg (.+?)\r?$`).FindSubmatch(data)
		if m == nil {
			t.Fatalf("%s runs no cg command", f)
		}
		cmds = append(cmds, strings.Fields(string(m[1])))
	}
	return cmds
}

func TestShippedHooksAreMarked(t *testing.T) {
	for _, args := range append(shippedHooks(t), []string{"session", sessionRenameCmd.Name()}) {
		c, _, err := rootCmd.Find(args)
		if err != nil || c.Name() != args[len(args)-1] || !isHookCommand(c) {
			t.Errorf("cg %s isn't marked as a hook (%v)", strings.Join(args, " "), err)
		}
	}
	for _, c := range sessionCmd.Commands() {
		if c.Hidden && !isHookCommand(c) {
			t.Errorf("cg session %s is hidden and isn't marked as a hook", c.Name())
		}
	}
}

// Neither a hook nor a command takes the update from the session, or from each other.
func TestUpdateIsShownInBothPlaces(t *testing.T) {
	hooks := shippedHooks(t) // before runSession leaves this folder
	updatedCg(t)
	ws := namedWorkspace(t)
	t.Setenv("CLAUDE_PROJECT_DIR", ws)
	for _, args := range hooks {
		if args[1] == "pull-latest" {
			continue
		}
		var out string
		if args[0] == "session" {
			out, _ = runSession(t, ws, "{}", args[1:]...)
		} else {
			out = runHook(t, ws, map[string]any{}, args...)
		}
		if strings.Contains(out, "cg updated") {
			t.Errorf("cg %s: %q", strings.Join(args, " "), out)
		}
	}
	command := func(want int) {
		t.Helper()
		out, err := runSession(t, ws, "", "active")
		if n := strings.Count(out, updatedLine); err != nil || n != want {
			t.Errorf("a command shows it %d times, want %d: %v\n%s", n, want, err, out)
		}
	}
	command(1)
	wantUpdatedOnce(t, ws)
	command(0)

	updatedCg(t)
	wantUpdatedOnce(t, ws)
	command(1)
}

// A notice about a commit that the pull of the same start brings.
func TestSessionStartShowsTheNoticeAboutACommit(t *testing.T) {
	updatedCg(t)
	t.Setenv("CONSIGLIERE_NO_UPDATE_NOTICE", "1") // not for this one
	repo, _ := applyWorkspace(t, workspace.StrategyDirectToMain)
	ctx := context.Background()
	mustGit(t, ctx, repo, "rm", "-rq", "projects/My Project", "areas/Ops.md")
	commitAll(t, repo)
	hash := strings.TrimSpace(gitOut(t, repo, "rev-parse", "HEAD"))
	mustGit(t, ctx, repo, "push", "-q", "origin", "HEAD:refs/heads/later")
	mustGit(t, ctx, repo, "reset", "-q", "--hard", "HEAD~1")
	stubNamesRun(t, func(string) {})
	if err := notice.Write(ctx, repo, &notice.Record{Commit: hash, User: "for the user\x1b[2J", Claude: "for Claude"}); err != nil {
		t.Fatal(err)
	}
	if user, _ := startSession(t, repo); strings.Contains(user, "for the user") {
		t.Errorf("before the main checkout has the commit: %q", user)
	}
	mustGit(t, ctx, repo, "push", "-q", "origin", "refs/remotes/origin/later:refs/heads/main")
	user, claude := startSession(t, repo)
	if want := "for the user?[2J\nPulled "; !strings.HasPrefix(user, want) {
		t.Errorf("the user is told %q, want %q first", user, want)
	}
	if !strings.HasPrefix(claude, "for Claude") {
		t.Errorf("Claude is told %q", claude)
	}
	if user, claude := startSession(t, repo); strings.Contains(user+claude, "for ") {
		t.Errorf("again: %q, and to Claude %q", user, claude)
	}
}

// Both for one start: the update first. The variable silences only the update.
func TestNoticeAboutACommitWithTheUpdate(t *testing.T) {
	updatedCg(t)
	ws := namedWorkspace(t)
	hash := strings.TrimSpace(gitOut(t, ws, "rev-parse", "HEAD"))
	for _, c := range []struct{ silent, want string }{{"1", "for the user"}, {"", updatedLine + "\nfor the user"}} {
		if err := notice.Write(context.Background(), ws, &notice.Record{Commit: hash, User: "for the user", Claude: "for Claude"}); err != nil {
			t.Fatal(err)
		}
		t.Setenv("CONSIGLIERE_NO_UPDATE_NOTICE", c.silent)
		if user, _ := startSession(t, ws); user != c.want {
			t.Errorf("with %q, the user is told %q, want %q", c.silent, user, c.want)
		}
	}
}

// A shell throws away what a completion request writes to stderr.
func TestCompletionLeavesTheUpdateAlone(t *testing.T) {
	state := updatedCg(t)
	ws := namedWorkspace(t)
	for _, verb := range []string{"__complete", "__completeNoDesc"} {
		var out, errOut bytes.Buffer
		rootCmd.SetOut(&out)
		rootCmd.SetErr(&errOut)
		rootCmd.SetArgs([]string{verb, "stat"})
		if err := rootCmd.Execute(); err != nil || !strings.Contains(out.String(), "status") {
			t.Errorf("%s: %v\n%s", verb, err, &out)
		}
		if strings.Contains(errOut.String(), "cg updated") {
			t.Errorf("%s shows the update: %q", verb, &errOut)
		}
		if _, err := os.Stat(filepath.Join(state, "updated-shown-command")); !os.IsNotExist(err) {
			t.Errorf("after %s it counts as shown (%v)", verb, err)
		}
	}
	if out, err := runSession(t, ws, "", "active"); err != nil || !strings.Contains(out, updatedLine) {
		t.Errorf("the next command: %v\n%s", err, out)
	}
}

// The hook can be ended while git runs, so the update counts as shown only after that.
func TestUpdateCountsAsShownAfterGit(t *testing.T) {
	state := updatedCg(t)
	was := takeNotice
	defer func() { takeNotice = was }()
	taken := false
	takeNotice = func(ctx context.Context, dir string) *notice.Record {
		taken = true
		if _, err := os.Stat(filepath.Join(state, "updated-shown-session")); !os.IsNotExist(err) {
			t.Errorf("it counts as shown before git ran (%v)", err)
		}
		return was(ctx, dir)
	}
	ws := namedWorkspace(t)
	if user, _ := startSession(t, ws); !taken || user != updatedLine {
		t.Errorf("taken %v, the user is told %q", taken, user)
	}
}

// After the hook's time, the record is for the next start, and the update still shows.
func TestNoticeAboutACommitEndsWithTheHooksTime(t *testing.T) {
	updatedCg(t)
	ctx := context.Background()
	ws := namedWorkspace(t)
	hash := strings.TrimSpace(gitOut(t, ws, "rev-parse", "HEAD"))
	if err := notice.Write(ctx, ws, &notice.Record{Commit: hash, User: "for the user", Claude: "for Claude"}); err != nil {
		t.Fatal(err)
	}
	if user, _ := updatesAtStart(ctx, ws, time.Now().Add(-time.Hour)); len(user) != 1 || user[0] != updatedLine {
		t.Errorf("late, the user is told %q", user)
	}
	if user, _ := startSession(t, ws); user != "for the user" {
		t.Errorf("at the next start, the user is told %q", user)
	}
}

// R5: a hook still starts the background check for updates.
func TestHooksStartTheUpdateCheck(t *testing.T) {
	updatedCg(t)
	ws := namedWorkspace(t)
	t.Setenv("CLAUDE_PROJECT_DIR", ws)
	was := bootstrap
	defer func() { bootstrap = was }()
	started := 0
	bootstrap = func(disabled bool) {
		if !disabled {
			started++
		}
	}
	if _, err := runSession(t, ws, "{}", "mark-dirty"); err != nil || started != 1 {
		t.Errorf("started %d times (%v)", started, err)
	}
}

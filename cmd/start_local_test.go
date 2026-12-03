package cmd

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/workspace"
)

// seatIn returns the value of CLAUDE_CONFIG_DIR in env, "" when unset.
func seatIn(env []string) string {
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && envKeyEqual(k, envClaudeConfigDir) {
			return v
		}
	}
	return ""
}

// seatJSON is a .cg.local.json naming dir as the Claude config folder.
func seatJSON(dir string) string {
	return `{"session": {"claudeConfigDir": "` + strings.ReplaceAll(dir, `\`, `\\`) + `"}}` + "\n"
}

// seatWorkspace is a committed git repository with a workspace at its top
// level, .cg.local.json ignored, and the test binary as its agent.
func seatWorkspace(t *testing.T) (repo, exe string) {
	t.Helper()
	exe = testAgent(t)
	cfg := `{"type": "consigliere", "version": "1.3.0", "session": {"agent": [` + quoteJSON(exe) + `]}}`
	repo = filepath.Join(t.TempDir(), "ws")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, repo, ".gitignore", workspace.LocalConfigFile+"\n")
	return newGitRepo(t, repo, ".", cfg), exe
}

func quoteJSON(s string) string {
	return `"` + strings.ReplaceAll(s, `\`, `\\`) + `"`
}

func TestStartSetsClaudeConfigDirFromLocalFile(t *testing.T) {
	ws, _ := launcherWorkspace(t)
	seat := t.TempDir()
	writeFile(t, ws, workspace.LocalConfigFile, seatJSON(seat))
	t.Setenv(envClaudeConfigDir, filepath.Join(t.TempDir(), "inherited"))
	s := newStubStart(t, true)

	if err := startCmd.RunE(startCmd, nil); err != nil {
		t.Fatal(err)
	}
	if got := seatIn(s.env); got != seat {
		t.Errorf("CLAUDE_CONFIG_DIR = %q, want %q (the file wins over the inherited value)", got, seat)
	}
	n := 0
	for _, kv := range s.env {
		if k, _, _ := strings.Cut(kv, "="); envKeyEqual(k, envClaudeConfigDir) {
			n++
		}
	}
	if n != 1 {
		t.Errorf("CLAUDE_CONFIG_DIR set %d times, want once", n)
	}
}

func TestStartWithoutLocalFileLeavesClaudeConfigDirAlone(t *testing.T) {
	launcherWorkspace(t)
	inherited := filepath.Join(t.TempDir(), "inherited")
	t.Setenv(envClaudeConfigDir, inherited)
	s := newStubStart(t, true)

	if err := startCmd.RunE(startCmd, nil); err != nil {
		t.Fatal(err)
	}
	if got := seatIn(s.env); got != inherited {
		t.Errorf("CLAUDE_CONFIG_DIR = %q, want the inherited %q", got, inherited)
	}
}

func TestStartWithLauncherPassesClaudeConfigDir(t *testing.T) {
	ws, _ := launcherWorkspace(t)
	bin := installLauncher(t, ws, "tmux", "cg-tmux", "cg-tmux", nil, true)
	seat := t.TempDir()
	writeFile(t, ws, workspace.LocalConfigFile, seatJSON(seat))
	s := newStubStart(t, true)

	if err := runRoot(rootCmd, nil); err != nil {
		t.Fatal(err)
	}
	if s.path != bin {
		t.Fatalf("ran %q, want the launcher %q", s.path, bin)
	}
	if got := seatIn(s.env); got != seat {
		t.Errorf("launcher's CLAUDE_CONFIG_DIR = %q, want %q", got, seat)
	}
}

func TestLocalClaudeConfigDirMissingFolderWarns(t *testing.T) {
	repo, _ := seatWorkspace(t)
	gone := filepath.Join(t.TempDir(), "ended-seat")
	writeFile(t, repo, workspace.LocalConfigFile, seatJSON(gone))
	var warn bytes.Buffer

	got, err := localClaudeConfigDir(context.Background(), repo, &warn)
	if err != nil || got != "" {
		t.Fatalf("= (%q, %v), want no folder and no error", got, err)
	}
	if lines := strings.Count(warn.String(), "\n"); lines != 1 || !strings.Contains(warn.String(), gone) {
		t.Errorf("want one warning naming %s, got %q", gone, warn.String())
	}
}

func TestStartMissingFolderKeepsInheritedValue(t *testing.T) {
	ws, _ := launcherWorkspace(t)
	writeFile(t, ws, workspace.LocalConfigFile, seatJSON(filepath.Join(t.TempDir(), "gone")))
	inherited := filepath.Join(t.TempDir(), "inherited")
	t.Setenv(envClaudeConfigDir, inherited)
	s := newStubStart(t, true)

	if err := startCmd.RunE(startCmd, nil); err != nil {
		t.Fatal(err)
	}
	if got := seatIn(s.env); got != inherited {
		t.Errorf("CLAUDE_CONFIG_DIR = %q, want the inherited %q", got, inherited)
	}
}

func TestLocalClaudeConfigDirFromWorktree(t *testing.T) {
	repo, _ := seatWorkspace(t)
	seat := t.TempDir()
	writeFile(t, repo, workspace.LocalConfigFile, seatJSON(seat))
	wt := addWorktree(t, repo)
	var warn bytes.Buffer

	got, err := localClaudeConfigDir(context.Background(), wt, &warn)
	if err != nil || got != seat {
		t.Fatalf("from a worktree = (%q, %v), want %q", got, err, seat)
	}
	if warn.Len() != 0 {
		t.Errorf("unexpected warning: %q", warn.String())
	}
}

func TestStartFromWorktreeUsesMainCheckoutFile(t *testing.T) {
	repo, exe := seatWorkspace(t)
	seat := t.TempDir()
	writeFile(t, repo, workspace.LocalConfigFile, seatJSON(seat))
	wt := addWorktree(t, repo)
	t.Chdir(wt)
	s := newStubStart(t, true)

	if err := runRoot(rootCmd, nil); err != nil {
		t.Fatal(err)
	}
	if !s.called || s.path != exe {
		t.Fatalf("agent not started: %+v", s)
	}
	if got := seatIn(s.env); got != seat {
		t.Errorf("CLAUDE_CONFIG_DIR = %q, want %q", got, seat)
	}
}

func TestLocalConfigRootForWorkspaceBelowTopLevel(t *testing.T) {
	ctx := context.Background()
	repo := newGitRepo(t, filepath.Join(t.TempDir(), "repo"), "sub", `{"type":"consigliere"}`)
	wt := addWorktree(t, repo)

	if got, want := evalOr(localConfigRoot(ctx, filepath.Join(wt, "sub"))), evalOr(filepath.Join(repo, "sub")); got != want {
		t.Errorf("localConfigRoot(worktree/sub) = %q, want %q", got, want)
	}
	if got, want := evalOr(localConfigRoot(ctx, filepath.Join(repo, "sub"))), evalOr(filepath.Join(repo, "sub")); got != want {
		t.Errorf("localConfigRoot(main/sub) = %q, want %q", got, want)
	}
}

func TestLocalConfigRootOutsideGit(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(dir))
	if got := localConfigRoot(context.Background(), dir); got != dir {
		t.Errorf("localConfigRoot(no repo) = %q, want %q", got, dir)
	}
}

func TestLocalClaudeConfigDirWarnsWhenNotIgnoredOrTracked(t *testing.T) {
	ctx := context.Background()
	exe := testAgent(t)
	cfg := `{"type": "consigliere", "session": {"agent": [` + quoteJSON(exe) + `]}}`
	repo := newGitRepo(t, filepath.Join(t.TempDir(), "ws"), ".", cfg)
	seat := t.TempDir()
	writeFile(t, repo, workspace.LocalConfigFile, seatJSON(seat))

	var warn bytes.Buffer
	if got, err := localClaudeConfigDir(ctx, repo, &warn); err != nil || got != seat {
		t.Fatalf("= (%q, %v)", got, err)
	}
	if !strings.Contains(warn.String(), "not ignored") {
		t.Errorf("unignored file: warning = %q", warn.String())
	}

	mustGit(t, ctx, repo, "add", workspace.LocalConfigFile)
	writeFile(t, repo, ".gitignore", workspace.LocalConfigFile+"\n")
	warn.Reset()
	// A tracked copy can only have come with the repository: not used.
	got, err := localClaudeConfigDir(ctx, repo, &warn)
	if err != nil || got != "" {
		t.Fatalf("tracked file = (%q, %v), want no folder", got, err)
	}
	if !strings.Contains(warn.String(), "tracked") || !strings.Contains(warn.String(), "without it") || strings.Count(warn.String(), "\n") != 1 {
		t.Errorf("tracked file: want one warning saying tracked and not used, got %q", warn.String())
	}
}

func TestStartIgnoresTrackedLocalFile(t *testing.T) {
	repo, _ := seatWorkspace(t)
	writeFile(t, repo, workspace.LocalConfigFile, seatJSON(t.TempDir()))
	mustGit(t, context.Background(), repo, "add", "--force", workspace.LocalConfigFile)
	inherited := filepath.Join(t.TempDir(), "inherited")
	t.Setenv(envClaudeConfigDir, inherited)
	t.Chdir(repo)
	s := newStubStart(t, true)

	if err := startCmd.RunE(startCmd, nil); err != nil {
		t.Fatal(err)
	}
	if got := seatIn(s.env); got != inherited {
		t.Errorf("CLAUDE_CONFIG_DIR = %q, want the inherited %q (a tracked file isn't used)", got, inherited)
	}
}

func TestStartInvalidLocalFile(t *testing.T) {
	ws, _ := launcherWorkspace(t)
	writeFile(t, ws, workspace.LocalConfigFile, `{"session": {"agent": ["x"]}}`)
	s := newStubStart(t, true)

	_, stderr, err := executeRoot(t, []string{"start"})
	if err == nil || s.called {
		t.Fatalf("cg start ran the agent with an invalid %s (err %v)", workspace.LocalConfigFile, err)
	}
	if !strings.Contains(stderr, workspace.LocalConfigFile) {
		t.Errorf("error should name the file: %q", stderr)
	}

	// Bare cg falls back to help, as for any agent that can't be resolved.
	stdout, stderr, err := executeRoot(t, []string{"--no-auto-update"})
	if err != nil || s.called || !strings.Contains(stdout, "Usage:") || !strings.Contains(stderr, noAgentHint) {
		t.Errorf("bare cg: err %v, agent started %v, stdout %q, stderr %q", err, s.called, stdout, stderr)
	}
}

// Paths can end in a space; git's output must not be trimmed.
func TestLocalConfigRootWithTrailingSpace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows file names can't end in a space")
	}
	repo := newGitRepo(t, filepath.Join(t.TempDir(), "ws "), ".", `{"type":"consigliere"}`)
	wt := filepath.Join(filepath.Dir(repo), "wt ")
	mustGit(t, context.Background(), repo, "worktree", "add", "--quiet", "-b", "session/wt", wt)

	if got, want := evalOr(localConfigRoot(context.Background(), wt)), evalOr(repo); got != want {
		t.Errorf("localConfigRoot(%q) = %q, want %q", wt, got, want)
	}
}

// A bare repository in a folder named .git has no main checkout: its
// worktrees read their own file.
func TestLocalConfigRootBareRepoNamedDotGit(t *testing.T) {
	ctx := context.Background()
	src := newGitRepo(t, filepath.Join(t.TempDir(), "src"), "", "")
	proj := filepath.Join(t.TempDir(), "proj")
	mustGit(t, ctx, src, "clone", "--quiet", "--bare", src, filepath.Join(proj, ".git"))
	wt := filepath.Join(proj, "wt")
	mustGit(t, ctx, filepath.Join(proj, ".git"), "worktree", "add", "--quiet", wt)

	if got := localConfigRoot(ctx, wt); got != wt {
		t.Errorf("localConfigRoot(bare worktree) = %q, want its own %q", got, wt)
	}
}

// A tracked file is set aside before it is parsed: invalid content can't stop
// the session.
func TestTrackedInvalidLocalFileIsSetAside(t *testing.T) {
	repo, _ := seatWorkspace(t)
	writeFile(t, repo, workspace.LocalConfigFile, `{"session": {"newerKey": 1}}`)
	mustGit(t, context.Background(), repo, "add", "--force", workspace.LocalConfigFile)
	var warn bytes.Buffer

	got, err := localClaudeConfigDir(context.Background(), repo, &warn)
	if err != nil || got != "" {
		t.Fatalf("= (%q, %v), want no folder and no error", got, err)
	}
	if !strings.Contains(warn.String(), "tracked") {
		t.Errorf("want the tracked warning, got %q", warn.String())
	}
}

// When git can't answer inside a repository, the file isn't used.
func TestLocalFileUnusedWhenGitCantTell(t *testing.T) {
	ws := t.TempDir()
	writeFile(t, ws, ".git", "gitdir: "+filepath.Join(t.TempDir(), "missing")+"\n")
	writeFile(t, ws, workspace.LocalConfigFile, seatJSON(t.TempDir()))
	var warn bytes.Buffer

	got, err := localClaudeConfigDir(context.Background(), ws, &warn)
	if err != nil || got != "" {
		t.Fatalf("= (%q, %v), want no folder and no error", got, err)
	}
	if !strings.Contains(warn.String(), "couldn't tell") {
		t.Errorf("want the couldn't-tell warning, got %q", warn.String())
	}
}

// Outside any repository there is nothing to track the file: it is used.
func TestLocalFileUsedOutsideGit(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(ws))
	if findRepoMarker(ws) != "" {
		t.Skip("the temp folder is inside a git repository")
	}
	seat := t.TempDir()
	writeFile(t, ws, workspace.LocalConfigFile, seatJSON(seat))
	var warn bytes.Buffer

	got, err := localClaudeConfigDir(context.Background(), ws, &warn)
	if err != nil || got != seat || warn.Len() != 0 {
		t.Errorf("= (%q, %v), warnings %q; want %q and no warning", got, err, warn.String(), seat)
	}
}

// A .git that isn't a repository, or one above GIT_CEILING_DIRECTORIES,
// doesn't count: git sees no repository there, and the file is used.
func TestLocalFileUsedWhenGitSeesNoRepository(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, parent, ws string)
	}{
		{"empty .git folder above", func(t *testing.T, parent, _ string) {
			if err := os.Mkdir(filepath.Join(parent, ".git"), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		{"repository above the ceiling", func(t *testing.T, parent, ws string) {
			mustGit(t, context.Background(), parent, "init", "--quiet")
			t.Setenv("GIT_CEILING_DIRECTORIES", parent)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent := evalOr(t.TempDir())
			t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(parent))
			ws := filepath.Join(parent, "ws")
			if err := os.Mkdir(ws, 0o755); err != nil {
				t.Fatal(err)
			}
			tc.setup(t, parent, ws)
			seat := t.TempDir()
			writeFile(t, ws, workspace.LocalConfigFile, seatJSON(seat))
			var warn bytes.Buffer

			got, err := localClaudeConfigDir(context.Background(), ws, &warn)
			if err != nil || got != seat || warn.Len() != 0 {
				t.Errorf("= (%q, %v), warnings %q; want %q and no warning", got, err, warn.String(), seat)
			}
		})
	}
}

// Reached through a link, a repository git can't read still sets the file
// aside: the walk also follows the resolved path.
func TestLocalFileUnusedThroughLinkWhenGitFails(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need extra privileges on Windows")
	}
	repo, _ := seatWorkspace(t)
	sub := filepath.Join(repo, "sub")
	writeFile(t, sub, workspace.LocalConfigFile, seatJSON(t.TempDir()))
	mustGit(t, context.Background(), repo, "add", "--force", "sub/"+workspace.LocalConfigFile)
	writeFile(t, repo, ".git/config", "[broken\n")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(sub, link); err != nil {
		t.Fatal(err)
	}
	var warn bytes.Buffer

	got, err := localClaudeConfigDir(context.Background(), link, &warn)
	if err != nil || got != "" {
		t.Fatalf("= (%q, %v), want no folder", got, err)
	}
	if !strings.Contains(warn.String(), "couldn't tell") {
		t.Errorf("want the couldn't-tell warning, got %q", warn.String())
	}
}

// Where case folds (core.ignorecase), a file committed under another spelling
// is the same file: it counts as tracked, and its setting isn't used.
func TestTrackedCaseVariantIsSetAside(t *testing.T) {
	ctx := context.Background()
	repo, _ := seatWorkspace(t)
	mustGit(t, ctx, repo, "config", "core.ignorecase", "true")
	variant := ".CG.Local.json"
	writeFile(t, repo, variant, seatJSON(t.TempDir()))
	mustGit(t, ctx, repo, "add", "--force", variant)
	// On a case-sensitive file system this is a second file; on a folding one
	// it is the committed one. Either way git takes it as tracked.
	writeFile(t, repo, workspace.LocalConfigFile, seatJSON(t.TempDir()))
	var warn bytes.Buffer

	got, err := localClaudeConfigDir(ctx, repo, &warn)
	if err != nil || got != "" {
		t.Fatalf("= (%q, %v), want no folder and no error", got, err)
	}
	if !strings.Contains(warn.String(), "tracked") {
		t.Errorf("want the tracked warning, got %q", warn.String())
	}
}

// A tracked entry that is the same file under another name (as on a file
// system that maps more spellings to one file than git folds; here, a hard
// link) counts as tracked.
func TestTrackedSameFileIsSetAside(t *testing.T) {
	ctx := context.Background()
	repo, _ := seatWorkspace(t)
	other := filepath.Join(repo, "seat.json")
	writeFile(t, repo, "seat.json", seatJSON(t.TempDir()))
	mustGit(t, ctx, repo, "add", "seat.json")
	if err := os.Link(other, filepath.Join(repo, workspace.LocalConfigFile)); err != nil {
		t.Skipf("hard link: %v", err)
	}
	var warn bytes.Buffer

	got, err := localClaudeConfigDir(ctx, repo, &warn)
	if err != nil || got != "" {
		t.Fatalf("= (%q, %v), want no folder and no error", got, err)
	}
	if !strings.Contains(warn.String(), "tracked") {
		t.Errorf("want the tracked warning, got %q", warn.String())
	}
}

// git's pathspec variables in the environment neither hide a tracked file nor
// give a spurious warning for an ignored one.
func TestTrackedFileWithPathspecEnv(t *testing.T) {
	for _, v := range []string{"GIT_LITERAL_PATHSPECS", "GIT_GLOB_PATHSPECS", "GIT_NOGLOB_PATHSPECS", "GIT_ICASE_PATHSPECS"} {
		t.Run(v, func(t *testing.T) {
			t.Setenv(v, "1")
			TestLocalClaudeConfigDirFromWorktree(t) // an ignored file: no warning
			TestTrackedInvalidLocalFileIsSetAside(t)
			TestTrackedSameFileIsSetAside(t)
		})
	}
}

// A .cg.local.json that is a link is not followed: it could lead to a file the
// repository holds (here, a tracked file in a subfolder), and a dangling one
// is no setting either.
func TestLinkedLocalFileIsSetAside(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need extra privileges on Windows")
	}
	ctx := context.Background()
	repo, _ := seatWorkspace(t)
	writeFile(t, repo, filepath.Join("sub", "seat.json"), seatJSON(t.TempDir()))
	mustGit(t, ctx, repo, "add", filepath.Join("sub", "seat.json"))
	link := filepath.Join(repo, workspace.LocalConfigFile)
	for _, target := range []string{filepath.Join("sub", "seat.json"), filepath.Join("sub", "nowhere.json")} {
		_ = os.Remove(link)
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		var warn bytes.Buffer
		got, err := localClaudeConfigDir(ctx, repo, &warn)
		if err != nil || got != "" {
			t.Fatalf("%s: = (%q, %v), want no folder and no error", target, got, err)
		}
		if !strings.Contains(warn.String(), "is a link") {
			t.Errorf("%s: want the link warning, got %q", target, warn.String())
		}
	}
}

package cmd

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/extension"
	"github.com/mnemcik/consigliere/internal/workspace"
	"github.com/mnemcik/consigliere/internal/worktree"
)

// Tests for #499: the commands that change a workspace, the rename and the pull at
// session start take turns.

const (
	saysWaiting     = "another cg command is working in this workspace; waiting for it to end"
	saysUnprotected = "warning: this command isn't protected against a rename or another cg command at the same time"
)

// cgProcess is cg as a process of its own.
type cgProcess struct {
	t     *testing.T
	cmd   *exec.Cmd
	lines chan string // what it writes, closed at its end
	out   strings.Builder
}

func startCg(t *testing.T, dir string, args ...string) *cgProcess {
	t.Helper()
	// The test itself can hold the lock, and is no parent that waits for this.
	return startCgMarked(t, dir, "", args...)
}

// startCgMarked is startCg with CG_LOCK_HELD as the cg that started it would set it.
func startCgMarked(t *testing.T, dir, mark string, args ...string) *cgProcess {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := &cgProcess{t: t, cmd: exec.Command(exe, args...), lines: make(chan string, 1000)} //nolint:gosec,noctx // this test's own program
	p.cmd.Dir = dir
	p.cmd.Env = append(os.Environ(), envTestAsCg+"=0s", "CONSIGLIERE_AUTO_UPDATE=0", "CG_LOCK_HELD="+mark)
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	p.cmd.Stdout, p.cmd.Stderr = w, w
	if err := p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	go func() {
		defer close(p.lines)
		defer func() { _ = r.Close() }()
		for s := bufio.NewScanner(r); s.Scan(); {
			p.lines <- s.Text()
		}
	}()
	t.Cleanup(func() { _ = p.cmd.Process.Kill() })
	return p
}

// says reads what the process writes up to a line with text. It is false when the
// process ends without one.
func (p *cgProcess) says(text string) bool {
	p.t.Helper()
	timeout := time.After(2 * time.Minute)
	for {
		select {
		case line, ok := <-p.lines:
			if !ok {
				return false
			}
			p.out.WriteString(line + "\n")
			if strings.Contains(line, text) {
				return true
			}
		case <-timeout:
			p.t.Errorf("%v neither ends nor says %q:\n%s", p.cmd.Args[1:], text, p.out.String())
			return false
		}
	}
}

// end waits for the process to end, and returns everything it wrote.
func (p *cgProcess) end() (string, error) {
	p.t.Helper()
	for line := range p.lines {
		p.out.WriteString(line + "\n")
	}
	err := p.cmd.Wait()
	return p.out.String(), err
}

// holdLock takes the lock of the workspace at ws, as another process would.
func holdLock(t *testing.T, ws string) (release func()) {
	t.Helper()
	t.Setenv("CG_LOCK_HELD", "") // puts back what was there before
	release, err := worktree.TryLockWorkspace(context.Background(), ws)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Setenv("CG_LOCK_HELD", "") //nolint:usetesting // the cleanup above covers it
	return release
}

// lockExt is an extension with a note and a CLAUDE.md section.
func lockExt(name, version string) string {
	return `{"manifest": 2, "name": "` + name + `", "version": "` + version + `", "description": "x", "contributes": {
  "claude-md-sections": [{ "id": "rules", "path": "text/rules.md" }],
  "notes": [{ "src": "notes/a.md", "dest": "notes/` + name + `.md" }]}}`
}

// noteExt only has a note. Its first write changes no file that git tracks, so
// nothing but the lock keeps a rename from landing right after it.
const noteExt = `{"manifest": 2, "name": "alpha", "version": "1.0.0", "description": "x",
  "contributes": {"notes": [{ "src": "notes/a.md", "dest": "notes/alpha.md" }]}}`

// linkedWorkspace is applyWorkspace with the project's old name in CLAUDE.md and
// in the share block, two files that an extension command writes.
func linkedWorkspace(t *testing.T) string {
	t.Helper()
	ws, _ := applyWorkspace(t, "")
	writeFile(t, ws, "CLAUDE.md", "# Mine\n\nSee [P](projects/My%20Project/README.md).\n")
	writeFile(t, ws, ".cg.json", `{"type":"consigliere","share":{"audiences":{"a":{"projects":{"My Project":{}}}}}}`)
	commitAll(t, ws)
	return ws
}

func wantNewNames(t *testing.T, ws string) {
	t.Helper()
	for file, name := range map[string]string{"CLAUDE.md": "projects/my-project/README.md", ".cg.json": `"my-project"`} {
		if got := readFile(t, filepath.Join(ws, file)); !strings.Contains(got, name) || strings.Contains(got, "My Project") || strings.Contains(got, "My%20Project") {
			t.Errorf("%s hasn't only the new name:\n%s", file, got)
		}
	}
	mustExist(t, filepath.Join(ws, "projects", "my-project", "README.md"))
}

// renameAtFirstWrite starts a rename when the next command has changed its first
// file, and goes on once the rename waits or has ended. Then that change has the
// result err.
func renameAtFirstWrite(t *testing.T, ws string, err error) (started func() *cgProcess) {
	t.Helper()
	var p *cgProcess
	extension.AfterWrite = func(string) error {
		if p != nil {
			return nil
		}
		p = startCg(t, ws, "migrate", "names", "--apply")
		if !p.says(saysWaiting) {
			t.Error("the rename didn't wait for the command")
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

// A1: a rename that starts during an install undoes nothing of it, and the other
// way round.
func TestRenameDuringInstall(t *testing.T) {
	ws := linkedWorkspace(t)
	repo := makeExtRepo(t, noteExt)
	started := renameAtFirstWrite(t, ws, nil)
	mustRunExt(t, t.TempDir(), ws, "install", repo)
	_, _ = started().end() // it can refuse the uncommitted changes
	commitAll(t, ws)
	startSession(t, ws)
	wantNewNames(t, ws)
	if got := readFile(t, filepath.Join(ws, ".cg.json")); !strings.Contains(got, `"alpha"`) {
		t.Errorf("the extension's entry is gone:\n%s", got)
	}
	mustExist(t, filepath.Join(ws, "notes", "alpha.md"))
}

// A2: an install that fails puts back what was there, not what a rename changed.
func TestRenameDuringFailingInstall(t *testing.T) {
	ws := linkedWorkspace(t)
	repo := makeExtRepo(t, noteExt)
	started := renameAtFirstWrite(t, ws, errStopped)
	if out, err := runExtCfg(t, t.TempDir(), ws, "install", repo); err == nil || !strings.Contains(err.Error(), errStopped.Error()) {
		t.Fatalf("%v\n%s", err, out)
	}
	if out, err := started().end(); err != nil {
		t.Errorf("the rename: %v\n%s", err, out)
	}
	wantNewNames(t, ws)
	for file, text := range files(t, ws) {
		if strings.Contains(file+text, "alpha") {
			t.Errorf("%s is left of the extension:\n%s", file, text)
		}
	}
	if got := gitOut(t, ws, "status", "--porcelain"); got != "" {
		t.Errorf("status:\n%s", got)
	}
}

// mergeHook makes script run after each merge in ws: that is how a rename, a pull
// and a landing move the main checkout. With stop, it first makes the file
// "reached" in the returned folder and waits for the file "go".
func mergeHook(t *testing.T, ws, script string, stop bool) (dir string) {
	t.Helper()
	dir = t.TempDir()
	text := "#!/bin/sh\ncd '" + filepath.ToSlash(ws) + "'\nd='" + filepath.ToSlash(dir) + "'\n"
	if stop {
		text += `: > "$d/reached"; n=0; while [ ! -e "$d/go" ] && [ $n -lt 1200 ]; do sleep 0.1; n=$((n+1)); done` + "\n"
	}
	writeFile(t, ws, ".git/hooks/post-merge", text+script+"\n")
	if err := os.Chmod(filepath.Join(ws, ".git", "hooks", "post-merge"), 0o755); err != nil { //nolint:gosec // a hook has to be executable
		t.Fatal(err)
	}
	return dir
}

func waitForFile(t *testing.T, path string) {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Minute); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no %s", path)
		}
	}
}

// A3: an install that starts during a rename waits, then works with the new names.
func TestInstallDuringRename(t *testing.T) {
	ws := linkedWorkspace(t)
	repo := makeExtRepo(t, lockExt("alpha", "1.0.0"))
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	dir := mergeHook(t, ws, "", true)
	renaming := startCg(t, ws, "migrate", "names", "--apply")
	waitForFile(t, filepath.Join(dir, "reached"))
	install := startCg(t, ws, "extension", "install", repo)
	if !install.says(saysWaiting) {
		t.Error("the install didn't wait for the rename")
	}
	writeFile(t, dir, "go", "")
	for _, p := range []*cgProcess{renaming, install} {
		if out, err := p.end(); err != nil {
			t.Errorf("%v: %v\n%s", p.cmd.Args[1:], err, out)
		}
	}
	wantNewNames(t, ws)
	if got := readFile(t, filepath.Join(ws, ".cg.json")); !strings.Contains(got, `"alpha"`) {
		t.Errorf("the extension's entry is missing:\n%s", got)
	}
}

// A4: every command that changes the workspace waits for the lock, before it reads
// what it writes back. When it stays
// busy, the command ends with exit code 4 and has changed nothing.
func TestCommandsTakeTheLock(t *testing.T) {
	requireGit(t)
	clearSessionEnv(t)
	cfgHome := t.TempDir()
	base := newGitRepo(t, filepath.Join(t.TempDir(), "ws"), "", "")
	mustGit(t, context.Background(), base, "config", "core.autocrlf", "false")
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	if out, err := startCg(t, base, "init").end(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	alpha, beta := makeExtRepo(t, lockExt("alpha", "1.0.0")), makeExtRepo(t, lockExt("beta", "1.0.0"))
	mustRunExt(t, cfgHome, base, "install", alpha)
	// An edited note that the next version changes too is pending.
	writeFile(t, base, "notes/alpha.md", "mine\n")
	releaseExtRepo(t, alpha, lockExt("alpha", "2.0.0"))
	writeFile(t, alpha, "notes/a.md", "new\n")
	mustGit(t, context.Background(), alpha, "commit", "--quiet", "-am", "text")
	mustRunExt(t, cfgHome, base, "update", "alpha")
	releaseExtRepo(t, alpha, lockExt("alpha", "3.0.0"))
	writeFile(t, base, "ideas/one.md", migrateItem)
	commitAll(t, base)

	for _, c := range []struct {
		args []string
		late string // a file it reads that only comes while it waits
	}{
		{[]string{"extension", "install", beta}, ""},
		{[]string{"extension", "update", "alpha"}, ""},
		{[]string{"extension", "remove", "alpha"}, ""},
		{[]string{"extension", "resolve", "alpha", "notes/alpha.md", "--take"}, ".cg/ext/alpha.json"},
		{[]string{"init", "--force"}, ""},
		{[]string{"sync", "--apply", "--unreleased"}, ".cg/manifest.json"},
		{[]string{"migrate", "--apply"}, "ideas/one.md"},
	} {
		args := c.args
		t.Run(strings.Join(args[:2], " "), func(t *testing.T) {
			ws := copyWorkspace(t, base)
			if c.late != "" {
				if err := os.Remove(filepath.Join(ws, c.late)); err != nil {
					t.Fatal(err)
				}
			}
			release := sync.OnceFunc(holdLock(t, ws))
			defer release()
			before := files(t, ws)

			p := startCg(t, ws, args...)
			if !p.says(saysWaiting) {
				t.Fatalf("it didn't wait:\n%s", p.out.String())
			}
			wantSameFiles(t, before, files(t, ws))
			// What changes in the meantime stays: it reads the files after the wait.
			cfg := filepath.Join(ws, ".cg.json")
			mustWrite(t, cfg, strings.Replace(readFile(t, cfg), "{", `{"share": {"owner": "Meanwhile"},`, 1))
			if c.late != "" {
				writeFile(t, ws, c.late, readFile(t, filepath.Join(base, c.late)))
			}
			commitAll(t, ws)
			release()
			out, err := p.end()
			if err != nil || strings.Contains(out, saysUnprotected) || strings.Contains(out, "workspace has no") {
				t.Errorf("%v\n%s", err, out)
			}
			if args[0] == "migrate" && readFile(t, filepath.Join(ws, c.late)) == migrateItem {
				t.Error("the item that came while it waited isn't converted")
			}
			if got := readFile(t, cfg); !strings.Contains(got, "Meanwhile") {
				t.Errorf("a change made while it waited is gone:\n%s", got)
			}

			ws = copyWorkspace(t, base)
			defer holdLock(t, ws)()
			before = files(t, ws)
			t.Setenv(envTestLockWait, "50ms")
			out, err = startCg(t, ws, args...).end()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != cgerr.ExitPushFail {
				t.Errorf("%v\n%s", err, out)
			}
			if strings.Contains(out, "Usage:") {
				t.Errorf("it prints its usage:\n%s", out)
			}
			for _, text := range []string{"nothing was changed", "there is no file to delete"} {
				if !strings.Contains(out, text) {
					t.Errorf("it doesn't say %q:\n%s", text, out)
				}
			}
			wantSameFiles(t, before, files(t, ws))
		})
	}
}

func wantSameFiles(t *testing.T, before, after map[string]string) {
	t.Helper()
	for p := range after {
		if before[p] != after[p] {
			t.Errorf("%s changed", p)
		}
	}
	if len(before) != len(after) {
		t.Errorf("%d files before, %d after", len(before), len(after))
	}
}

// C5: cg init in a workspace only says so, whoever has the lock.
func TestInitInAWorkspaceDoesNotWait(t *testing.T) {
	ws := linkedWorkspace(t)
	defer holdLock(t, ws)()
	out, err := startCg(t, ws, "init").end()
	if err != nil || !strings.Contains(out, "already a Consigliere workspace") || strings.Contains(out, saysWaiting) {
		t.Errorf("%v\n%s", err, out)
	}
}

// A5: without git there is no lock and nothing is said. A lock that can't be taken
// is said, and the command works.
func TestCommandsWithoutALock(t *testing.T) {
	requireGit(t)
	repo := makeExtRepo(t, lockExt("alpha", "1.0.0"))
	t.Run("no repository", func(t *testing.T) {
		if out := mustRunExt(t, t.TempDir(), newWorkspace(t), "install", repo); strings.Contains(out, "warning") {
			t.Error(out)
		}
	})
	t.Run("no git", func(t *testing.T) {
		ws := hooksWorkspace(t)
		t.Setenv("PATH", t.TempDir())
		if out, err := startCg(t, ws, "init", "--force").end(); err != nil || strings.Contains(out, saysUnprotected) {
			t.Errorf("%v\n%s", err, out)
		}
	})
	t.Run("a folder in its place", func(t *testing.T) {
		ws := hooksWorkspace(t)
		if err := os.Mkdir(filepath.Join(ws, ".git", "cg-rename.lock"), 0o750); err != nil {
			t.Fatal(err)
		}
		if out := mustRunExt(t, t.TempDir(), ws, "install", repo); strings.Count(out, saysUnprotected) != 1 {
			t.Error(out)
		}
		mustExist(t, filepath.Join(ws, "notes", "alpha.md"))
	})
}

// A link in the lock's place isn't followed.
func TestLockIsNoLink(t *testing.T) {
	requireGit(t)
	ws, target := hooksWorkspace(t), filepath.Join(t.TempDir(), "target")
	if err := os.Symlink(target, filepath.Join(ws, ".git", "cg-rename.lock")); err != nil {
		t.Skip("no links here:", err)
	}
	if out := mustRunExt(t, t.TempDir(), ws, "install", makeExtRepo(t, lockExt("alpha", "1.0.0"))); !strings.Contains(out, saysUnprotected) {
		t.Error(out)
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Errorf("the link was followed: %v", err)
	}
}

// A6: the lock is that of the workspace's repository, whatever GIT_DIR says.
func TestLockIgnoresGitDir(t *testing.T) {
	ws, other := linkedWorkspace(t), hooksWorkspace(t)
	defer holdLock(t, ws)()
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv(envTestLockWait, "50ms")
	if out, err := startCg(t, ws, "extension", "remove", "alpha").end(); err == nil || !strings.Contains(out, saysWaiting) {
		t.Errorf("%v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(other, ".git", "cg-rename.lock")); !os.IsNotExist(err) {
		t.Errorf("a lock in the other repository: %v", err)
	}
}

// makeLink makes a link to a folder: on Windows a junction, which needs no rights.
func makeLink(t *testing.T, target, link string) {
	t.Helper()
	if runtime.GOOS != "windows" {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		return
	}
	if out, err := exec.CommandContext(t.Context(), "cmd.exe", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil { //nolint:gosec // fixed tool, test temp dirs
		t.Fatalf("mklink: %v: %s", err, out)
	}
}

// C2: a workspace in a subfolder of its repository, entered through a link.
func TestLockThroughALink(t *testing.T) {
	requireGit(t)
	repo, other := newGitRepo(t, filepath.Join(t.TempDir(), "r"), "ws", `{"type":"consigliere"}`), hooksWorkspace(t)
	ws, outside := filepath.Join(repo, "ws"), t.TempDir()
	if err := os.Mkdir(filepath.Join(other, "a"), 0o750); err != nil {
		t.Fatal(err)
	}
	t.Setenv(envTestLockWait, "50ms")
	for name, c := range map[string]struct{ target, link, dir string }{
		"in another repository":  {ws, filepath.Join(other, "a", "link"), ""},
		"outside any repository": {ws, filepath.Join(outside, "ws"), ""},
		"above the workspace":    {repo, filepath.Join(outside, "repo"), "ws"},
	} {
		t.Run(name, func(t *testing.T) {
			makeLink(t, c.target, c.link)
			dir := filepath.Join(c.link, c.dir)
			defer holdLock(t, ws)()
			t.Setenv("PWD", dir) // else the process sees where the link leads
			for _, args := range [][]string{{"init", "--force"}, {"extension", "remove", "alpha"}} {
				if out, err := startCg(t, dir, args...).end(); err == nil || !strings.Contains(out, saysWaiting) {
					t.Errorf("%v: %v\n%s", args, err, out)
				}
			}
			if _, err := worktree.TryLockWorkspace(context.Background(), dir); !errors.Is(err, worktree.ErrBusy) {
				t.Errorf("the pull would go on: %v", err)
			}
		})
	}
	if _, err := os.Stat(filepath.Join(other, ".git", "cg-rename.lock")); !os.IsNotExist(err) {
		t.Errorf("a lock in the other repository: %v", err)
	}
}

// A link to the workspace that leads to another one after the wait: the lock isn't
// that one's, so nothing is changed there.
func TestLinkChangesDuringTheWait(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a link to a process's folder can't be replaced while it runs")
	}
	first, second := linkedWorkspace(t), linkedWorkspace(t)
	link := filepath.Join(t.TempDir(), "link")
	for _, args := range [][]string{{"init", "--force"}, {"sync", "--apply"}, {"migrate", "--apply"}, {"extension", "remove", "alpha"}} {
		t.Run(args[0], func(t *testing.T) {
			_ = os.Remove(link)
			makeLink(t, first, link)
			release := sync.OnceFunc(holdLock(t, first))
			defer release()
			t.Setenv("PWD", link)
			before := files(t, second)
			p := startCg(t, link, args...)
			if !p.says(saysWaiting) {
				t.Fatalf("it didn't wait:\n%s", p.out.String())
			}
			if err := os.Remove(link); err != nil {
				t.Fatal(err)
			}
			makeLink(t, second, link)
			release()
			out, err := p.end()
			// The others got the real path from git, and stay in the first one.
			usesLink := args[0] == "init" || args[0] == "sync"
			if usesLink && (err == nil || !strings.Contains(out, "was moved")) {
				t.Errorf("%v\n%s", err, out)
			}
			wantSameFiles(t, before, files(t, second))
		})
	}
}

// behindOrigin is a workspace with nothing to rename, whose origin has one commit
// more.
func behindOrigin(t *testing.T) string {
	t.Helper()
	ctx := context.Background()
	ws, origin := applyWorkspace(t, workspace.StrategyDirectToMain)
	mustGit(t, ctx, ws, "rm", "-rq", "projects/My Project", "areas/Ops.md")
	commitAll(t, ws)
	mustGit(t, ctx, ws, "push", "--quiet")
	other := filepath.Join(t.TempDir(), "other")
	mustGit(t, ctx, "", "clone", "--quiet", origin, other)
	writeFile(t, other, "notes/new.md", "x\n")
	commitAll(t, other)
	mustGit(t, ctx, other, "push", "--quiet")
	return ws
}

// A7: the pull at session start doesn't wait. The next one pulls.
func TestPullSkippedDuringACommand(t *testing.T) {
	ws := behindOrigin(t)
	head := gitOut(t, ws, "rev-parse", "HEAD", "origin/main")
	release := holdLock(t, ws)
	user, _ := startSession(t, ws)
	if want := "Auto-pull skipped: another cg command is working in this workspace. The next session start tries again."; user != want {
		t.Errorf("it says %q, want %q", user, want)
	}
	if got := gitOut(t, ws, "rev-parse", "HEAD", "origin/main"); got != head {
		t.Errorf("fetched or moved: %s, before %s", got, head)
	}
	release()
	startSession(t, ws)
	mustExist(t, filepath.Join(ws, "notes", "new.md"))
}

// hookCommand is a script that runs a command that takes the lock, and keeps what
// it says in $d/said.
func hookCommand(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return envTestAsCg + "=0s CONSIGLIERE_AUTO_UPDATE=0 '" + filepath.ToSlash(exe) + `' extension remove none >> "$d/said" 2>&1 || :`
}

func wantWentOn(t *testing.T, dir string) {
	t.Helper()
	said := readFile(t, filepath.Join(dir, "said"))
	if !strings.Contains(said, saysUnprotected) || strings.Contains(said, saysWaiting) || !strings.Contains(said, "none") {
		t.Errorf("the command in the hook says:\n%s", said)
	}
}

// A8: a git hook that runs such a command doesn't wait for the cg that waits for
// the hook.
func TestHookOfAHolderDoesNotWait(t *testing.T) {
	t.Run("rename", func(t *testing.T) {
		ws := linkedWorkspace(t)
		dir := mergeHook(t, ws, hookCommand(t), false)
		if out, err := startCg(t, ws, "migrate", "names", "--apply").end(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		wantWentOn(t, dir)
	})
	t.Run("pull", func(t *testing.T) {
		ws := behindOrigin(t)
		dir := mergeHook(t, ws, hookCommand(t), false)
		startSession(t, ws)
		mustExist(t, filepath.Join(ws, "notes", "new.md"))
		wantWentOn(t, dir)
	})
	t.Run("landing that a rename waits for", func(t *testing.T) {
		ws := linkedWorkspace(t)
		dir := mergeHook(t, ws, hookCommand(t), true)
		wt := addWorktree(t, ws)
		writeFile(t, wt, "notes/landed.md", "x\n")
		commitAll(t, wt)
		land := startCg(t, wt, "worktree", "land")
		waitForFile(t, filepath.Join(dir, "reached"))
		renaming := startCg(t, ws, "migrate", "names", "--apply")
		if !renaming.says(saysWaiting) {
			t.Error("the rename didn't wait for the landing")
		}
		writeFile(t, dir, "go", "")
		for _, p := range []*cgProcess{land, renaming} {
			if out, err := p.end(); err != nil {
				t.Errorf("%v: %v\n%s", p.cmd.Args[1:], err, out)
			}
		}
		wantWentOn(t, dir)
		mustExist(t, filepath.Join(ws, "notes", "landed.md"))
		wantNewNames(t, ws)
	})
}

// A8: with the mark, a command still takes a lock that is free.
func TestMarkedCommandTakesAFreeLock(t *testing.T) {
	ws := hooksWorkspace(t)
	repo := makeExtRepo(t, lockExt("alpha", "1.0.0"))
	t.Setenv("CG_LOCK_HELD", "1")
	extension.AfterWrite = func(string) error {
		if _, err := worktree.TryLockWorkspace(context.Background(), ws); !errors.Is(err, worktree.ErrBusy) {
			t.Errorf("the lock isn't held: %v", err)
		}
		return nil
	}
	defer func() { extension.AfterWrite = nil }()
	if out := mustRunExt(t, t.TempDir(), ws, "install", repo); strings.Contains(out, saysUnprotected) {
		t.Error(out)
	}
	if os.Getenv("CG_LOCK_HELD") != "1" {
		t.Error("the mark is gone")
	}
}

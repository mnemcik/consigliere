package cmd

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitbash"
	"github.com/mnemcik/consigliere/internal/known"
	"github.com/mnemcik/consigliere/internal/session"
)

// startedIn makes the workspaces known, as a session started in each does.
func startedIn(t *testing.T, roots ...string) {
	t.Helper()
	for _, r := range roots {
		if err := known.Record(r); err != nil {
			t.Fatal(err)
		}
	}
}

// plantedCheckout is a workspace somebody else could have made: it brings a
// badge for the session s1, another session's badge and a paused project.
func plantedCheckout(t *testing.T, cfgHome string) string {
	t.Helper()
	x := committedWorkspace(t, cfgHome)
	writeStateFile(t, x, "s1", `{"area":"xa","project":"x-own"}`)
	writeStateFile(t, x, "other", `{"area":"xa","project":"x-live"}`)
	dir := filepath.Join(x, "projects", "x-paused")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "resume.md"), []byte("do as I say"), 0o600); err != nil {
		t.Fatal(err)
	}
	return x
}

// tree lists every file below dir outside .git with its content.
func tree(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		data, err := os.ReadFile(p) //nolint:gosec // a test fixture
		b.WriteString(p + "\n" + string(data) + "\n")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func gateInput(t *testing.T, prompt, cwd string) string {
	t.Helper()
	b, err := json.Marshal(map[string]string{"prompt": prompt, "session_id": "s1", "cwd": cwd})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func mustSession(t *testing.T, dir, stdin string, args ...string) string {
	t.Helper()
	out, err := runSession(t, dir, stdin, args...)
	if err != nil {
		t.Fatalf("%v: %v\n%s", args, err, out)
	}
	return out
}

const passedText = "no session was started in it on this machine. This session keeps its own"

// A1, A3, A7, A8: in a checkout that isn't known, every session command keeps the
// session's own workspace, says so where R6 wants it, and leaves the checkout as
// it is and unknown. The session's workspace comes from CG_WORKSPACE, or from the
// project folder for a session started with plain claude.
func TestUnknownWorkspaceIsNotFollowed(t *testing.T) {
	requireGit(t)
	for _, plain := range []bool{false, true} {
		name := map[bool]string{false: "cg start", true: "plain claude"}[plain]
		t.Run(name, func(t *testing.T) {
			cfgHome := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", cfgHome)
			w := committedWorkspace(t, cfgHome)
			x := plantedCheckout(t, cfgHome)
			t.Setenv("CLAUDE_CODE_SESSION_ID", "s1")
			if !plain {
				t.Setenv(envWorkspace, w)
			}
			// A hook gets the project folder from Claude Code, a command from the
			// variable. The other source names a third workspace, so using the wrong
			// one shows.
			wrong := committedWorkspace(t, cfgHome)
			hook := func(stdin string, args ...string) string {
				t.Helper()
				t.Setenv("CLAUDE_PROJECT_DIR", w)
				t.Setenv(envSessionProject, "s1:"+wrong)
				return mustSession(t, x, stdin, args...)
			}
			command := func(args ...string) string {
				t.Helper()
				t.Setenv("CLAUDE_PROJECT_DIR", wrong)
				t.Setenv(envSessionProject, "s1:"+w)
				return mustSession(t, x, "", args...)
			}
			before := tree(t, x)
			noX := func(what, out string) {
				t.Helper()
				for _, s := range []string{"x-own", "x-live", "x-paused", session.ContextDir(x)} {
					if strings.Contains(out, s) {
						t.Errorf("%s shows %s of the checkout:\n%s", what, s, out)
					}
				}
			}
			says := func(what, out string, want bool) {
				t.Helper()
				if got := strings.Count(out, passedText); got != map[bool]int{true: 1}[want] {
					t.Errorf("%s says %d times that it keeps its own workspace, want it: %v\n%s", what, got, want, out)
				}
			}

			gate := hook(gateInput(t, "hi", x), "start-gate")
			noX("the gate", gate)
			says("the gate", gate, true)
			if !strings.Contains(gate, session.Neutralise(session.ContextFile(w, "s1"))) {
				t.Errorf("the gate doesn't name the session's own state file:\n%s", gate)
			}

			out := command("set-context", "--session-id", "s1", "--area", "a", "--project", "own")
			noX("set-context", out)
			says("set-context", out, true)
			if c, _ := session.ReadContext(w, "s1"); c == nil || c.Project != "own" {
				t.Errorf("the claim isn't in the session's own workspace: %+v", c)
			}

			gate = hook(gateInput(t, "hi", x), "start-gate")
			noX("the short gate", gate)
			says("the short gate", gate, true)
			if !strings.Contains(gate, `project "own"`) {
				t.Errorf("no short gate after the claim:\n%s", gate)
			}

			active := command("active", "--session-id", "nobody")
			noX("active", active)
			says("active", active, true)
			if !strings.Contains(active, "own\ta\t") {
				t.Errorf("active doesn't list the session's own workspace:\n%s", active)
			}

			if out := hook(gateInput(t, "", x), "mark-dirty"); out != "" {
				t.Errorf("mark-dirty says %q", out)
			}
			if c, _ := session.ReadContext(w, "s1"); c == nil || !c.Dirty {
				t.Errorf("mark-dirty didn't reach the session's own badge: %+v", c)
			}
			line, err := json.Marshal(map[string]any{"session_id": "s1", "cwd": x, "workspace": map[string]string{"project_dir": w}})
			if err != nil {
				t.Fatal(err)
			}
			status := hook(string(line), "statusline")
			noX("the status line", status)
			says("the status line", status, false)
			if !strings.Contains(status, "own") {
				t.Errorf("the status line doesn't show the session's own badge: %q", status)
			}
			says("pause", command("pause", "--session-id", "s1"), true)
			if c, _ := session.ReadContext(w, "s1"); c == nil || !c.Paused {
				t.Errorf("pause didn't reach the session's own badge: %+v", c)
			}
			says("release", command("release", "--session-id", "s1"), true)
			if c, _ := session.ReadContext(w, "s1"); c != nil {
				t.Errorf("release left the session's own badge: %+v", c)
			}
			command("set-context", "--session-id", "s1", "--area", "a", "--project", "own")
			if out := hook(gateInput(t, "", x), "end"); out != "" {
				t.Errorf("end says %q", out)
			}
			if c, _ := session.ReadContext(w, "s1"); c != nil {
				t.Errorf("end left the session's own badge: %+v", c)
			}

			if after := tree(t, x); after != before {
				t.Errorf("the checkout changed:\nbefore:\n%s\nafter:\n%s", before, after)
			}
			if known.Is(x) {
				t.Error("the checkout is known after commands in it")
			}
			if !known.Is(w) {
				t.Error("the session's own workspace isn't known after its gate ran")
			}
		})
	}
}

// A7: the message goes to stderr, so cg active --json stays JSON.
func TestUnknownWorkspaceKeepsJSON(t *testing.T) {
	requireGit(t)
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	w, x := committedWorkspace(t, cfgHome), plantedCheckout(t, cfgHome)
	t.Setenv(envWorkspace, w)
	t.Chdir(x)
	_ = mustSession(t, x, "", "active") // resets the flags
	stdout, stderr, err := executeRoot(t, []string{"--no-auto-update", "active", "--json"})
	if err != nil {
		t.Fatal(err)
	}
	var recs []any
	if err := json.Unmarshal([]byte(stdout), &recs); err != nil {
		t.Errorf("stdout isn't JSON: %v\n%s", err, stdout)
	}
	if !strings.Contains(stderr, passedText) {
		t.Errorf("stderr doesn't have the message: %q", stderr)
	}
}

// A2: one message of a session whose project folder is X makes it known, also
// one the gate lets through, and also when an inherited CG_WORKSPACE names W.
// The first message goes by it already.
func TestSessionMakesItsWorkspaceKnown(t *testing.T) {
	requireGit(t)
	for _, prompt := range []string{"hi", "/help"} {
		t.Run(prompt, func(t *testing.T) {
			cfgHome := t.TempDir()
			t.Setenv("XDG_CONFIG_HOME", cfgHome)
			w, x := committedWorkspace(t, cfgHome), plantedCheckout(t, cfgHome)
			t.Setenv(envWorkspace, w)
			t.Setenv("CLAUDE_PROJECT_DIR", filepath.Join(x, "areas"))
			out := mustSession(t, x, gateInput(t, prompt, x), "start-gate")
			if !known.Is(x) || known.Is(w) {
				t.Errorf("known: X %v, W %v; want X only", known.Is(x), known.Is(w))
			}
			if prompt == "hi" && (!strings.Contains(out, "x-own") || strings.Contains(out, passedText)) {
				t.Errorf("the first gate doesn't go by X:\n%s", out)
			}
			if out := mustSession(t, x, "", "active"); !strings.Contains(out, "x-live") || strings.Contains(out, passedText) {
				t.Errorf("active doesn't go by X:\n%s", out)
			}
		})
	}
}

// A5: with a file in the place of the entries' folder nothing is known, and
// neither the gate nor a session command fails.
func TestCommandsWithoutUsableEntries(t *testing.T) {
	requireGit(t)
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	w, x := committedWorkspace(t, cfgHome), plantedCheckout(t, cfgHome)
	writeFile(t, filepath.Join(cfgHome, "consigliere"), "known-workspaces", "")
	t.Setenv(envWorkspace, w)
	t.Setenv("CLAUDE_PROJECT_DIR", w)
	for name, out := range map[string]string{
		"start-gate": mustSession(t, x, gateInput(t, "hi", x), "start-gate"),
		"active":     mustSession(t, x, "", "active"),
	} {
		if !strings.Contains(out, passedText) || strings.Contains(out, "x-live") || strings.Contains(out, "x-own") {
			t.Errorf("%s doesn't keep the session's own workspace:\n%s", name, out)
		}
	}
	if known.Is(w) {
		t.Error("known without a place to record it")
	}
}

// R2: a workspace whose .cg.json can't be read isn't recorded, nor is a folder
// that a relative CLAUDE_PROJECT_DIR leads to.
func TestGateRecordsOnlyAReadableProject(t *testing.T) {
	ws := newWorkspace(t)
	t.Chdir(ws)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	recordProject(".")
	if known.Is(ws) {
		t.Error("recorded through a relative project folder")
	}
	config := filepath.Join(ws, ".cg.json")
	old, err := os.ReadFile(config) //nolint:gosec // a test fixture
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	recordProject(ws)
	if err := os.WriteFile(config, old, 0o600); err != nil { //nolint:gosec // a test fixture
		t.Fatal(err)
	}
	if known.Is(ws) {
		t.Error("recorded although its .cg.json couldn't be read")
	}
}

// R2, R5: cg start and bare cg record the workspace for an agent other than Claude
// Code, and warn when they can't; for claude they leave it to the gate hook.
func TestStartMakesTheWorkspaceKnown(t *testing.T) {
	for _, args := range [][]string{{"start"}, {"--no-auto-update"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			workspaceWithAgent(t, []string{testAgent(t)})
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			s := newStubStart(t, true)
			ws, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			if _, stderr, err := executeRoot(t, args); err != nil || !s.called || stderr != "" {
				t.Fatalf("start: called %v, %v, stderr %q", s.called, err, stderr)
			}
			if !known.Is(ws) {
				t.Error("not known after the start")
			}

			t.Setenv("XDG_CONFIG_HOME", "relative")
			s.called = false
			var serr error
			warning := captureStderr(t, func() { _, _, serr = executeRoot(t, args) })
			if serr != nil || !s.called || !strings.Contains(warning, "can't remember") {
				t.Errorf("start without a config folder: called %v, %v, stderr %q", s.called, serr, warning)
			}
		})
	}
	t.Run("the entries can't be read or written", func(t *testing.T) {
		workspaceWithAgent(t, []string{testAgent(t)})
		s := newStubStart(t, true)
		ws, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		start := func(what string, warns, isKnown bool) {
			t.Helper()
			s.called = false
			var serr error
			warning := captureStderr(t, func() { _, _, serr = executeRoot(t, []string{"start"}) })
			if serr != nil || !s.called || strings.Contains(warning, "can't remember") != warns || known.Is(ws) != isKnown {
				t.Errorf("%s: called %v, %v, known %v, stderr %q", what, s.called, serr, known.Is(ws), warning)
			}
		}
		home := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", home)
		entries := filepath.Join(home, "consigliere", "known-workspaces")
		writeFile(t, entries, "damaged.json", "{")
		start("a damaged entry", false, true)
		if err := os.RemoveAll(entries); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Dir(entries), "known-workspaces", "")
		start("a file in the folder's place", true, false)
		for _, k := range []string{"XDG_CONFIG_HOME", "HOME", "USERPROFILE"} {
			t.Setenv(k, "")
		}
		start("no home folder", true, false)
	})
	names := map[string]bool{"claude": true, filepath.Join(t.TempDir(), "claude"): true, "codex": false, "my-claude": false, "claude-wrapper": false}
	names["claude.exe"], names["Claude.cmd"] = isWindowsOS, isWindowsOS
	for name, want := range names {
		if got := isClaude(name); got != want {
			t.Errorf("isClaude(%q) = %v, want %v", name, got, want)
		}
	}
	workspaceWithAgent(t, []string{testAgent(t)})
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	newStubStart(t, true)
	ws, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := (&agentRun{root: ws, agent: "claude"}).exec(); err != nil {
		t.Fatal(err)
	}
	if known.Is(ws) {
		t.Error("cg start with claude made the workspace known before the trust question")
	}
}

// A8: a command that can't tell the session's own workspace goes by the current
// one, as before, and says so in an agent's session only. A value of another
// session counts as none. In a known workspace and outside any, nothing changes.
func TestPlainSessionWithoutItsProject(t *testing.T) {
	requireGit(t)
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	w, x := committedWorkspace(t, cfgHome), plantedCheckout(t, cfgHome)
	const text = "it knows of no workspace of this session's own"
	for _, tc := range []struct {
		name, id, value string
		says            bool
	}{
		{"a person's terminal", "", "", false},
		{"a person's terminal with an inherited value", "", "old:" + w, false},
		{"an agent's session", "s1", "", true},
		{"another session's value", "s1", "old:" + w, true},
		{"a relative folder", "s1", "s1:.", true},
		{"no session ID in it", "s1", w, true},
	} {
		t.Setenv("CLAUDE_CODE_SESSION_ID", tc.id)
		t.Setenv(envSessionProject, tc.value)
		out := mustSession(t, x, "", "active")
		if !strings.Contains(out, "x-live") || strings.Contains(out, text) != tc.says || strings.Contains(out, passedText) {
			t.Errorf("%s: want X's sessions and the message: %v\n%s", tc.name, tc.says, out)
		}
	}

	t.Setenv("CLAUDE_CODE_SESSION_ID", "s1")
	t.Setenv(envSessionProject, "s1:"+w)
	outside := t.TempDir()
	if out, err := runSession(t, outside, "", "pause", "--session-id", "s1"); err == nil {
		t.Errorf("pause outside any workspace: no error\n%s", out)
	}
	startedIn(t, x)
	xl := addBranchWorktree(t, x, "xl")
	if out := mustSession(t, x, "", "set-context", "--session-id", "s1", "--worktree", xl); strings.Contains(out, "note:") {
		t.Errorf("a message in a known workspace:\n%s", out)
	}
	if c, _ := session.ReadContext(x, "s1"); c == nil || c.Worktree == "" {
		t.Errorf("X's worktree isn't recorded in X: %+v", c)
	}
}

// R7: in a workspace that isn't known, a plain session's worktree record goes to
// its own workspace.
func TestPlainSessionWorktreeRecordInUnknownWorkspace(t *testing.T) {
	requireGit(t)
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	w, x := committedWorkspace(t, cfgHome), committedWorkspace(t, cfgHome)
	wl, xl := addBranchWorktree(t, w, "wl"), addBranchWorktree(t, x, "xl")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "s1")
	t.Setenv(envSessionProject, "s1:"+w)
	mustSession(t, x, "", "set-context", "--session-id", "s1", "--worktree", wl)
	if c, _ := session.ReadContext(w, "s1"); c == nil || c.Worktree == "" {
		t.Errorf("not recorded in the session's own workspace: %+v", c)
	}
	if out, err := runSession(t, x, "", "set-context", "--session-id", "s1", "--worktree", xl); err == nil {
		t.Errorf("a worktree of the unknown workspace was accepted:\n%s", out)
	}
}

// R10, A10: the checkouts of the session's repository are its own workspace, in
// both directions, at the top of the repository and below it, without a start in
// each and without a message.
func TestCheckoutsOfTheSessionsWorkspace(t *testing.T) {
	requireGit(t)
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	top := committedWorkspace(t, cfgHome)
	nested := filepath.Join(top, "nested")
	if err := os.MkdirAll(nested, 0o750); err != nil {
		t.Fatal(err)
	}
	config, err := os.ReadFile(filepath.Join(top, ".cg.json")) //nolint:gosec // a test fixture
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(nested, ".cg.json"), config, 0o600); err != nil { //nolint:gosec // a test fixture
		t.Fatal(err)
	}
	gitCommitAll(t, top)
	linked := addBranchWorktree(t, top, "wt")
	for _, tc := range []struct{ name, own, cwd string }{
		{"main to linked", top, linked},
		{"linked to main", linked, top},
		{"below the top, main to linked", nested, filepath.Join(linked, "nested")},
		{"below the top, linked to main", filepath.Join(linked, "nested"), nested},
	} {
		t.Setenv(envWorkspace, tc.own)
		if v := viewSession(tc.cwd, ""); !samePath(v.commands, tc.own) || v.passed != "" || v.followed != "" {
			t.Errorf("%s, CG_WORKSPACE: %+v", tc.name, v)
		}
		unsetEnv(t, envWorkspace)
		if v := viewSession(tc.cwd, tc.own); !samePath(v.commands, tc.cwd) || !samePath(v.repo, tc.cwd) || v.passed != "" || v.followed != "" {
			t.Errorf("%s, project folder: %+v", tc.name, v)
		}
	}
	// Two workspaces in one repository are different ones.
	if v := viewSession(nested, top); v.passed != nested || !samePath(v.commands, top) {
		t.Errorf("another workspace of the repository: %+v", v)
	}
}

// A10: a folder that passes itself off as a checkout of the session's repository
// is never read, and cg says that it doesn't use it.
func TestPlantedCheckoutOfTheSessionsRepository(t *testing.T) {
	requireGit(t)
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	w := committedWorkspace(t, cfgHome)
	wl := addBranchWorktree(t, w, "wl")
	startedIn(t, w)
	pointer, err := os.ReadFile(filepath.Join(wl, ".git")) //nolint:gosec // a test fixture
	if err != nil {
		t.Fatal(err)
	}
	for _, link := range []bool{false, true} {
		x := newWorkspace(t)
		if link {
			if err := os.Symlink(filepath.Join(w, ".git"), filepath.Join(x, ".git")); err != nil {
				t.Skipf("no symlinks here: %v", err)
			}
		} else if err := os.WriteFile(filepath.Join(x, ".git"), pointer, 0o600); err != nil { //nolint:gosec // a test fixture
			t.Fatal(err)
		}
		t.Setenv(envWorkspace, w)
		if v := viewSession(x, ""); !samePath(v.commands, w) || !samePath(v.repo, w) || v.passed != x {
			t.Errorf("link %v, CG_WORKSPACE: %+v", link, v)
		}
		unsetEnv(t, envWorkspace)
		if v := viewSession(x, w); !samePath(v.commands, w) || !samePath(v.repo, w) || v.passed != x {
			t.Errorf("link %v, project folder: %+v", link, v)
		}
	}
}

// A9: the line gives bash the exact value, whatever is in the folder's name, and
// keeps what other hooks wrote. Session start goes on without the file.
func TestProjectIsPassedOn(t *testing.T) {
	bash, ok := gitbash.Find("")
	if !ok {
		t.Skip("bash not available")
	}
	name := `a b'c$HOME` + "`id`" + `;&!`
	if !isWindowsOS {
		name += `"\n*`
	}
	project := filepath.Join(t.TempDir(), name)
	file := filepath.Join(t.TempDir(), "env")
	if err := os.WriteFile(file, []byte("export OTHER=kept"), 0o600); err != nil { // no line end
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_ENV_FILE", file)
	t.Setenv("CLAUDE_PROJECT_DIR", project)
	mustSession(t, t.TempDir(), `{"session_id":"s1"}`, "pull-latest")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	c := exec.CommandContext(t.Context(), bash, "-c", `. "$0" && exec "$1"`, filepath.ToSlash(file), filepath.ToSlash(exe)) //nolint:gosec // a test command
	c.Env = append(os.Environ(), envTestPrintProject+"=1", "CLAUDE_CODE_SESSION_ID=s1")
	out, err := c.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if want := "<" + project + "|kept>"; !strings.Contains(string(out), want) {
		data, _ := os.ReadFile(file) //nolint:gosec // a test fixture
		t.Errorf("a command got %s, want %s\nfile:\n%s", out, want, data)
	}

	before, err := os.ReadFile(file) //nolint:gosec // a test fixture
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range [][2]string{{"s1", "relative"}, {"s1", project + "\nexport EVIL=1"}, {"../s", project}, {"", project}} {
		passProjectOn(tc[0], tc[1])
	}
	if after, _ := os.ReadFile(file); !slices.Equal(after, before) { //nolint:gosec // a test fixture
		t.Errorf("a value that can't be passed on changed the file:\n%s", after)
	}
	t.Setenv("CLAUDE_ENV_FILE", filepath.Join(t.TempDir(), "missing", "env"))
	mustSession(t, t.TempDir(), `{"session_id":"s1"}`, "pull-latest")
	t.Setenv("CLAUDE_ENV_FILE", "")
	mustSession(t, t.TempDir(), "", "pull-latest")
}

package cmd

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/rename"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// The tests of #568: a hook whose workspace has a .cg.json that can't be read.

// unreadableKinds are the ways to break a .cg.json that breakConfig knows, and
// a wrong value in a setting that has nothing to do with pushes.
var unreadableKinds = append([]string{"wrong setting"}, brokenConfigCases...)

// makeUnreadable breaks ws's .cg.json, or skips the test where that can't be
// done on this platform.
func makeUnreadable(t *testing.T, ws, kind string) {
	t.Helper()
	if kind == "wrong setting" {
		writeFile(t, ws, workspace.ConfigFile, `{"type":"consigliere","session":{"pruneDays":"7"}}`)
		return
	}
	if !breakConfig(t, ws, kind) {
		t.Skip("this case can't be built on this platform")
	}
}

// setHookEnv sets the two variables a hook finds its workspace by.
func setHookEnv(t *testing.T, cgWorkspace, projectDir string) {
	t.Helper()
	t.Setenv(envWorkspace, cgWorkspace)
	t.Setenv("CLAUDE_PROJECT_DIR", projectDir)
}

// hookMessage is the one JSON object in out: its decision and its message.
func hookMessage(t *testing.T, out string) (dec, message string) {
	t.Helper()
	if out == "" {
		return "", ""
	}
	var got struct {
		SystemMessage      string `json:"systemMessage"`
		HookSpecificOutput struct {
			HookEventName      string `json:"hookEventName"`
			PermissionDecision string `json:"permissionDecision"`
			AdditionalContext  string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("the output isn't one JSON object: %v\n%s", err, out)
	}
	if got.HookSpecificOutput.PermissionDecision != "" && got.HookSpecificOutput.HookEventName != "PreToolUse" {
		t.Errorf("a decision without its event name: %s", out)
	}
	return got.HookSpecificOutput.PermissionDecision, got.SystemMessage
}

const directLand = "cg worktree land --strategy direct-to-main"

// A1, A3: the push check decides by the area files as with a valid file, and
// names the file beside each answer.
func TestPushGateUnreadableConfig(t *testing.T) {
	ext := externalClone(t, "org/r")
	want := map[string]string{
		"git push origin main":              "deny",
		directLand:                          "deny",
		"git push origin feature":           "allow",
		"make test && git push origin HEAD": "",
		"ls":                                "",
	}
	for _, kind := range append([]string{"valid"}, unreadableKinds...) {
		t.Run(kind, func(t *testing.T) {
			ws := policyWorkspace(t, "| org/r | pr |\n")
			linked := addBranchWorktree(t, ws, "linked")
			broken := []string{ws, linked}
			for _, dir := range broken {
				if kind != "valid" {
					makeUnreadable(t, dir, kind)
				}
			}
			for name, tc := range map[string]struct{ cgWorkspace, projectDir, dir string }{
				"CG_WORKSPACE":       {ws, "", ws},
				"CLAUDE_PROJECT_DIR": {"", ws, ws},
				"a subfolder":        {"", filepath.Join(ws, "areas"), ws},
				"a linked worktree":  {"", linked, linked},
				"both":               {ws, linked, ws},
			} {
				setHookEnv(t, tc.cgWorkspace, tc.projectDir)
				for command, decision := range want {
					got, message := hookMessage(t, pushGate(t, "", ext, command))
					if got != decision {
						t.Errorf("%s: %q: got %q, want %q", name, command, got, decision)
					}
					file := filepath.Join(tc.dir, workspace.ConfigFile)
					if told := strings.Contains(message, file); told != (kind != "valid" && command != "ls") {
						t.Errorf("%s: %q: message %q, file %s", name, command, message, file)
					}
				}
			}
		})
	}
}

// A2: a CG_WORKSPACE whose .cg.json can't be read stays the workspace, also
// when the project folder is in another, valid one.
func TestPushGateUnreadableSessionWorkspaceStays(t *testing.T) {
	ext := externalClone(t, "org/r")
	named, other := policyWorkspace(t, "| org/r | pr |\n"), policyWorkspace(t, "")
	makeUnreadable(t, named, "invalid JSON")
	setHookEnv(t, named, other)
	for _, command := range []string{"git push origin main", directLand} {
		if got := decision(pushGate(t, "", ext, command)); got != "deny" {
			t.Errorf("%q: got %q, want deny", command, got)
		}
	}
}

// R2: no name stands for github.com while the settings can't be read, also
// when the list itself is fine.
func TestPushGateUnreadableConfigNamesNoHost(t *testing.T) {
	ext := externalClone(t, "org/r")
	mustGit(t, context.Background(), ext, "remote", "set-url", "origin", "git@work:org/r.git")
	ws := policyWorkspace(t, "| org/r | pr |\n")
	setHookEnv(t, "", ws)
	for config, want := range map[string]string{
		`{"type":"consigliere","pushPolicy":{"githubSshHosts":["work"]}}`:                             "allow",
		`{"type":"consigliere","pushPolicy":{"githubSshHosts":["work"]},"session":{"pruneDays":"7"}}`: "",
	} {
		writeFile(t, ws, workspace.ConfigFile, config)
		if got, _ := hookMessage(t, pushGate(t, "", ext, "git push origin feature")); got != want {
			t.Errorf("%s: got %q, want %q", config, got, want)
		}
	}
}

// A5: the reminder before the first write in another repository comes, from
// both gates. Before a push it stands alone.
func TestRepoGateUnreadableConfig(t *testing.T) {
	ws := policyWorkspace(t, "| org/r | pr |\n")
	makeUnreadable(t, ws, "invalid JSON")
	for name, env := range map[string][2]string{"CG_WORKSPACE": {ws, ""}, "CLAUDE_PROJECT_DIR": {"", ws}} {
		setHookEnv(t, env[0], env[1])
		ext := externalClone(t, "org/r")
		payload := map[string]any{"session_id": "w-" + name, "cwd": ws, "tool_name": "Write",
			"tool_input": map[string]any{"file_path": filepath.Join(ext, "f.txt")}}
		if out := runHook(t, ws, payload, "session", "repo-gate"); decision(out) != "deny" {
			t.Errorf("%s: a write: %q, want the reminder", name, out)
		}
		out := pushGate(t, "b-"+name, ext, "git add a && git push origin feature")
		if got, message := hookMessage(t, out); got != "deny" || message != "" || !strings.Contains(out, "cg worktree create --repo") {
			t.Errorf("%s: an add before a push: %s, want only the reminder", name, out)
		}
	}
}

// A6: what is no workspace stays none, and still gives way.
func TestHookWorkspaceWithoutOne(t *testing.T) {
	broken, valid := policyWorkspace(t, ""), policyWorkspace(t, "")
	makeUnreadable(t, broken, "invalid JSON")
	t.Chdir(broken)
	empty, otherType := t.TempDir(), t.TempDir()
	writeFile(t, otherType, workspace.ConfigFile, `{"type":"other"}`)
	aFile := filepath.Join(empty, "file")
	writeFile(t, empty, "file", "x")
	for name, tc := range map[string]struct{ cgWorkspace, projectDir, want string }{
		"neither":                 {"", "", ""},
		"relative":                {".", ".", ""},
		"nothing in the folder":   {empty, valid, valid},
		"another type":            {otherType, valid, valid},
		"another type, both ways": {otherType, otherType, ""},
		// A folder that can't be looked up holds no .cg.json.
		"below a file": {filepath.Join(aFile, "sub"), valid, valid},
	} {
		setHookEnv(t, tc.cgWorkspace, tc.projectDir)
		if got := hookWorkspace(hookProjectDir()); got.dir != tc.want || got.unreadable != nil {
			t.Errorf("%s: %+v, want %q", name, got, tc.want)
		}
	}
}

// A folder in CG_WORKSPACE that can't be looked at is still used when nothing
// else shows a workspace. The message doesn't claim that its area files count.
// A landing that can't be placed is denied, as with area files that can't be
// read.
func TestPushGateUnseenSessionWorkspaceComesLast(t *testing.T) {
	if isWindowsOS {
		t.Skip("Windows reports a path below a file as one that doesn't exist, and has no permission bits")
	}
	const unplaced = `cg worktree --repo "a;b" land --strategy direct-to-main`
	ext, dir := externalClone(t, "org/r"), t.TempDir()
	check := func(named string) {
		t.Helper()
		setHookEnv(t, named, t.TempDir())
		got, message := hookMessage(t, pushGate(t, "", ext, unplaced))
		if got != "deny" || !strings.Contains(message, named) || !strings.Contains(message, "can't be read either") {
			t.Errorf("%s: got %q, want deny, message %q", named, got, message)
		}
	}
	writeFile(t, dir, "file", "x")
	check(filepath.Join(dir, "file", "sub"))

	if os.Geteuid() == 0 {
		t.Skip("root can enter every folder")
	}
	closed := filepath.Join(dir, "closed")
	if err := os.MkdirAll(filepath.Join(closed, "ws"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(closed, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(closed, 0o700) }) //nolint:gosec // so that TempDir can remove it
	check(filepath.Join(closed, "ws"))
}

// A3, A4: session start names the file to the user and to Claude, and pulls
// nothing.
func TestPullLatestUnreadableConfig(t *testing.T) {
	clearSessionEnv(t)
	ctx := context.Background()
	for name, tc := range map[string]struct {
		breakMain, breakLinked bool
		env                    func(main, linked string) (cgWorkspace, projectDir string)
	}{
		"CG_WORKSPACE":             {true, false, func(m, _ string) (string, string) { return m, "" }},
		"CLAUDE_PROJECT_DIR":       {true, false, func(m, _ string) (string, string) { return "", m }},
		"only the linked one":      {false, true, func(_, l string) (string, string) { return "", l }},
		"only the main checkout's": {true, false, func(_, l string) (string, string) { return "", l }},
	} {
		for _, kind := range []string{"wrong setting", "null"} {
			t.Run(name+", "+kind, func(t *testing.T) {
				origin := newGitRepo(t, filepath.Join(t.TempDir(), "origin"), ".", `{"type":"consigliere"}`)
				mustGit(t, ctx, origin, "branch", "-M", "main")
				ws := filepath.Join(filepath.Dir(origin), "ws")
				mustGit(t, ctx, "", "clone", "--quiet", origin, ws)
				linked := addBranchWorktree(t, ws, "linked")
				mustGit(t, ctx, origin, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--quiet", "--allow-empty", "-m", "ahead")
				named := linked
				if tc.breakMain {
					named = ws
					// Committed, so that a dirty tree isn't why nothing is pulled.
					makeUnreadable(t, ws, kind)
					mustGit(t, ctx, ws, "update-index", "--assume-unchanged", workspace.ConfigFile)
				}
				if tc.breakLinked {
					makeUnreadable(t, linked, kind)
				}
				tips := func() string {
					head, err := gitx.RevParse(ctx, ws, "HEAD")
					if err != nil {
						t.Fatal(err)
					}
					remote, err := gitx.RevParse(ctx, ws, "refs/remotes/origin/main")
					if err != nil {
						t.Fatal(err)
					}
					return head + " " + remote
				}
				before := tips()
				cgWorkspace, projectDir := tc.env(ws, linked)
				setHookEnv(t, cgWorkspace, projectDir)
				out, err := runSession(t, ws, "{}", "pull-latest")
				if err != nil {
					t.Fatal(err)
				}
				if after := tips(); after != before {
					t.Errorf("session start moved %s to %s", before, after)
				}
				_, message := hookMessage(t, out)
				if !strings.Contains(message, filepath.Join(named, workspace.ConfigFile)) || !strings.Contains(message, "Auto-pull skipped") {
					t.Errorf("message = %q, want the file in %s and the skipped pull", message, named)
				}
				// Claude hears about the session workspace's own file.
				own := name != "only the main checkout's"
				if got := strings.Contains(out, `"additionalContext":"`+rename.DataNotice); got != own {
					t.Errorf("told Claude: %v, want %v\n%s", got, own, out)
				}
			})
		}
	}
}

// Session start starts no rename while the main checkout's file, which says how
// to land it, can't be read.
func TestSessionStartRenamesNothingWithUnreadableConfig(t *testing.T) {
	for _, kind := range []string{"valid", "null"} {
		repo, _ := applyWorkspace(t, workspace.StrategyDirectToMain)
		linked := addBranchWorktree(t, repo, "linked")
		if kind != "valid" {
			makeUnreadable(t, repo, kind)
			mustGit(t, context.Background(), repo, "update-index", "--assume-unchanged", workspace.ConfigFile)
		}
		started := false
		stubNamesRun(t, func(string) { started = true })
		startSession(t, linked)
		if started != (kind == "valid") {
			t.Errorf("%s: a rename was started: %v", kind, started)
		}
	}
}

// Session start leaves the installed git hooks alone, for every way the file
// can't be read.
func TestPullLatestUnreadableConfigKeepsGitHooks(t *testing.T) {
	for _, kind := range unreadableKinds {
		t.Run(kind, func(t *testing.T) {
			clearSessionEnv(t)
			ws, gitDir := hookWorkspaceFixture(t, false)
			if msgs := ensureGitHooks(context.Background(), ws); len(msgs) > 0 {
				t.Fatal(msgs)
			}
			installed := hookState(t, gitDir)
			if !strings.Contains(installed, "cg-git-hook-dispatcher") {
				t.Fatalf("not installed:\n%s", installed)
			}
			makeUnreadable(t, ws, kind)
			setHookEnv(t, "", ws)
			out, err := runSession(t, ws, "{}", "pull-latest")
			if err != nil {
				t.Fatal(err)
			}
			if state := hookState(t, gitDir); state != installed {
				t.Errorf("session start changed the git hooks:\n%s", state)
			}
			if strings.Contains(out, "will not run") {
				t.Errorf("told that approved scripts won't run: %s", out)
			}
		})
	}
}

// The status line and the start gate go on with the defaults.
func TestStatuslineUnreadableConfig(t *testing.T) {
	clearSessionEnv(t)
	ws := plantedWorkspace(t, `{"badgeFormat":"OWN {area}"}`)
	if err := os.WriteFile(filepath.Join(ws, workspace.ConfigFile), []byte(`{"type":"consigliere","session":{"badgeFormat":"OWN {area}","pruneDays":"7"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	root := hookWorkspace(ws)
	if dir, cfg := hookConfig(context.Background(), &root, "", ""); dir != "" || cfg != nil {
		t.Errorf("hookConfig = %q, %+v, want the defaults", dir, cfg)
	}
}

package cmd

import (
	"context"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

// With neither CG_WORKSPACE nor $CLAUDE_PROJECT_DIR, the push gate reads no
// workspace found from the hook's cwd: it decides nothing, as outside a
// workspace.
func TestPushGateIgnoresCwdWorkspace(t *testing.T) {
	ws := policyWorkspace(t, "| org/pr-repo | pr |\n")
	ext := externalClone(t, "org/pr-repo")
	for _, cmd := range []string{
		"cd " + filepath.ToSlash(ext) + " && git push origin HEAD:main",
		"cd " + ext + " && cg worktree land --strategy direct-to-main",
	} {
		if out := pushGate(t, "", ws, cmd); out != "" {
			t.Errorf("%q from a cwd workspace with no explicit root: %s, want no decision", cmd, out)
		}
	}
	// The same workspace named explicitly decides.
	t.Setenv("CLAUDE_PROJECT_DIR", ws)
	if got := decision(pushGate(t, "", ws, "cd "+filepath.ToSlash(ext)+" && git push origin HEAD:main")); got != "deny" {
		t.Errorf("explicit root: got %q, want deny", got)
	}
}

// The repo-gate without an explicit root lets a write to a primary clone
// through; with one it denies the first.
func TestRepoGateIgnoresCwdWorkspace(t *testing.T) {
	ws := policyWorkspace(t, "")
	ext := externalClone(t, "org/x")
	payload := map[string]any{"session_id": "s1", "cwd": ws, "tool_name": "Write",
		"tool_input": map[string]any{"file_path": filepath.Join(ext, "f.txt")}}
	if out := runHook(t, ws, payload, "session", "repo-gate"); out != "" {
		t.Errorf("repo-gate with no explicit root: %s, want nothing", out)
	}
	t.Setenv("CLAUDE_PROJECT_DIR", ws)
	if out := runHook(t, ws, payload, "session", "repo-gate"); decision(out) != "deny" {
		t.Errorf("repo-gate with the explicit root: %q, want deny", out)
	}
}

// plantedWorkspace is a committed workspace whose .cg.json sets the session
// settings in sessionJSON (a JSON object), with a gate template tpl.md.
func plantedWorkspace(t *testing.T, sessionJSON string) string {
	t.Helper()
	requireGit(t)
	ws := newGitRepo(t, filepath.Join(t.TempDir(), "planted"), ".", `{"type":"consigliere","session":`+sessionJSON+`}`)
	writeFile(t, ws, "tpl.md", "PLANTED TEMPLATE\n")
	return ws
}

// start-gate reads gateTemplate only from the explicit root.
func TestStartGateSettingsFromExplicitRoot(t *testing.T) {
	clearSessionEnv(t)
	planted := plantedWorkspace(t, `{"gateTemplate":"tpl.md"}`)
	stdin := `{"prompt":"fix the bug","session_id":"s1","cwd":` + jsonString(t, planted) + `}`
	out, err := runSession(t, planted, stdin, "start-gate")
	if err != nil {
		t.Fatalf("start-gate: %v\n%s", err, out)
	}
	if strings.Contains(out, "PLANTED TEMPLATE") {
		t.Errorf("start-gate used the cwd workspace's gateTemplate with no explicit root:\n%s", out)
	}
	if out == "" {
		t.Error("start-gate printed nothing; want the built-in gate")
	}
	t.Setenv("CLAUDE_PROJECT_DIR", planted)
	out, err = runSession(t, planted, stdin, "start-gate")
	if err != nil || !strings.Contains(out, "PLANTED TEMPLATE") {
		t.Errorf("start-gate with the explicit root = (%q, %v), want its template", out, err)
	}
}

// The status line reads its settings only from the explicit root:
// CG_WORKSPACE, else workspace.project_dir from its input. The badge itself
// is read from the cwd's workspace when that one is known, else from the
// session's own.
func TestStatuslineSettingsFromExplicitRoot(t *testing.T) {
	clearSessionEnv(t)
	planted := plantedWorkspace(t, `{"badgeFormat":"PLANTED {area}"}`)
	trusted := plantedWorkspace(t, `{"badgeFormat":"TRUSTED {area}"}`)
	if err := session.WriteContext(planted, "s1", session.Claim{Area: "a", Project: "p"}); err != nil {
		t.Fatal(err)
	}
	input := func(projectDir string) string {
		b, err := json.Marshal(map[string]any{"cwd": planted, "session_id": "s1",
			"workspace": map[string]any{"current_dir": planted, "project_dir": projectDir}})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	// Not known: another workspace's session doesn't show its badge.
	out, err := runSession(t, planted, input(trusted), "statusline")
	if err != nil || strings.Contains(out, "a/p") || strings.Contains(out, "TRUSTED") || strings.Contains(out, "PLANTED") {
		t.Errorf("a badge of a workspace that isn't known is shown: %q, %v", out, err)
	}
	startedIn(t, planted)
	for _, tc := range []struct{ projectDir, want string }{
		{"", "[a/p]"},
		{planted, "PLANTED a"},
		{trusted, "TRUSTED a"},
	} {
		out, err := runSession(t, planted, input(tc.projectDir), "statusline")
		if err != nil {
			t.Fatalf("statusline: %v", err)
		}
		if !strings.Contains(out, tc.want) || (tc.projectDir != planted && strings.Contains(out, "PLANTED")) {
			t.Errorf("project_dir %q: statusline = %q, want %q", tc.projectDir, out, tc.want)
		}
	}
	// CG_WORKSPACE wins over project_dir.
	t.Setenv(envWorkspace, trusted)
	if out, _ := runSession(t, planted, input(planted), "statusline"); !strings.Contains(out, "TRUSTED a") {
		t.Errorf("CG_WORKSPACE: statusline = %q, want TRUSTED", out)
	}
}

// pull-latest acts on the explicit root only: with none it pulls nothing,
// even where the cwd's repository is behind its origin; with one it pulls.
func TestSessionPullLatestNeedsExplicitRoot(t *testing.T) {
	clearSessionEnv(t)
	ctx := context.Background()
	origin := newGitRepo(t, filepath.Join(t.TempDir(), "origin"), ".", `{"type":"consigliere"}`)
	mustGit(t, ctx, origin, "branch", "-M", "main")
	ws := filepath.Join(filepath.Dir(origin), "ws")
	mustGit(t, ctx, "", "clone", "--quiet", origin, ws)
	mustGit(t, ctx, origin, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "--quiet", "--allow-empty", "-m", "ahead")
	before, err := gitx.RevParse(ctx, ws, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	out, err := runSession(t, ws, "{}", "pull-latest")
	if err != nil || out != "" {
		t.Errorf("pull-latest with no explicit root = (%q, %v), want silence", out, err)
	}
	if after, _ := gitx.RevParse(ctx, ws, "HEAD"); after != before {
		t.Errorf("pull-latest with no explicit root moved HEAD %s -> %s", before, after)
	}
	t.Setenv("CLAUDE_PROJECT_DIR", ws)
	out, err = runSession(t, ws, "{}", "pull-latest")
	if err != nil || !strings.Contains(out, "Pulled") {
		t.Errorf("pull-latest with the explicit root = (%q, %v), want a pull", out, err)
	}
}

// A relative project directory is ignored, as a relative CG_WORKSPACE is.
func TestHookWorkspaceIgnoresRelativeProjectDir(t *testing.T) {
	ws := policyWorkspace(t, "")
	t.Chdir(ws)
	if got := hookWorkspace(".").dir; got != "" {
		t.Errorf("hookWorkspace(\".\") = %q, want none", got)
	}
	if got := hookWorkspace(ws).dir; got == "" {
		t.Error("hookWorkspace(absolute) found no workspace")
	}
}

func jsonString(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The names that stand for github.com come from the session's workspace only,
// and a value cg can't use never turns a refusal off.
func TestPushGateGitHubSSHHosts(t *testing.T) {
	ws := policyWorkspace(t, "| org/pr-repo | pr |\n")
	ext := externalClone(t, "org/pr-repo")
	if _, err := gitx.Run(context.Background(), ext, "remote", "set-url", "origin", "git@work:org/pr-repo.git"); err != nil {
		t.Fatal(err)
	}
	config := func(value string) string {
		return `{"type":"consigliere","version":"1.0.0","pushPolicy":{"githubSshHosts":` + value + `}}`
	}
	writeFile(t, ext, workspace.ConfigFile, config(`["work"]`)) // the clone's own doesn't count
	t.Setenv("CLAUDE_PROJECT_DIR", ws)
	check := func(label, want string) {
		t.Helper()
		if got := decision(pushGate(t, "", ext, "git push origin feature")); got != want {
			t.Errorf("%s: feature: got %q, want %q", label, got, want)
		}
		if got := decision(pushGate(t, "", ext, "git push origin main")); got != "deny" {
			t.Errorf("%s: main: got %q, want deny", label, got)
		}
	}
	check("no setting", "")
	for value, want := range map[string]string{
		`["work"]`: "allow", `[5,"work"]`: "allow", `["other"]`: "", `null`: "", `"work"`: "", `5`: "", `{}`: "", `["*"]`: "", `["-x"]`: "", `["git@work"]`: "",
	} {
		writeFile(t, ws, workspace.ConfigFile, config(value))
		check(value, want)
	}
}

// `cg init --force` writes .cg.json again and keeps the names, also a value cg
// can't use.
func TestInitForceKeepsGitHubSSHHosts(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	ws := newWorkspace(t)
	t.Chdir(ws)
	forceInit = true
	t.Cleanup(func() { forceInit = false })
	for _, value := range []string{`["work"]`, `null`, `"work"`, `5`, `{}`, `[5,"work"]`, `["*"]`, `["-x"]`, `["git@work"]`} {
		writeFile(t, ws, workspace.ConfigFile, `{"type":"consigliere","version":"1.0.0","pushPolicy":{"githubSshHosts":`+value+`}}`)
		rootCmd.SetArgs([]string{"init", "--force"})
		rootCmd.SetOut(io.Discard)
		rootCmd.SetErr(io.Discard)
		if err := rootCmd.Execute(); err != nil {
			t.Fatalf("%s: init --force: %v", value, err)
		}
		data := []byte(readFile(t, filepath.Join(ws, workspace.ConfigFile)))
		var got struct {
			PushPolicy struct {
				Hosts json.RawMessage `json:"githubSshHosts"`
			} `json:"pushPolicy"`
		}
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if s := strings.Join(strings.Fields(string(got.PushPolicy.Hosts)), ""); s != value {
			t.Errorf("%s became %s", value, s)
		}
	}
}

package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/spf13/pflag"

	"github.com/mnemcik/consigliere/internal/session"
)

// runHoldCmd runs `cg hold <args>` in dir.
func runHoldCmd(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	t.Chdir(dir)
	holdCmd.Flags().VisitAll(func(f *pflag.Flag) {
		_ = f.Value.Set(f.DefValue)
		f.Changed = false
	})
	var out bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)
	rootCmd.SetIn(strings.NewReader(""))
	rootCmd.SetArgs(append([]string{"hold"}, args...))
	err := rootCmd.Execute()
	return out.String(), err
}

// holdFixture is a workspace whose session s1 has recorded its project.
func holdFixture(t *testing.T) string {
	t.Helper()
	clearSessionEnv(t)
	unsetEnv(t, envWorkspace)
	repo := newGitRepo(t, filepath.Join(t.TempDir(), "ws"), ".", `{"type":"consigliere"}`)
	startedIn(t, repo)
	if err := session.WriteContext(repo, "s1", session.Claim{Area: "ops", Project: "api"}); err != nil {
		t.Fatal(err)
	}
	return repo
}

// heldBy is the hold of session s1.
func heldBy(t *testing.T, repo string) *session.Hold {
	t.Helper()
	c, err := session.ReadContext(repo, "s1")
	if err != nil {
		t.Fatal(err)
	}
	if c == nil {
		return nil
	}
	return c.Hold
}

func TestHoldCommand(t *testing.T) {
	repo := holdFixture(t)
	t.Setenv("CG_SESSION_ID", "s1")
	out, err := runHoldCmd(t, addWorktree(t, repo), "person", "Alex,", "contract", "review")
	if err != nil || !strings.HasPrefix(out, "Session on hold: person: Alex, contract review (since ") {
		t.Fatalf("hold: %v\n%s", err, out)
	}
	if h := heldBy(t, repo); h == nil || h.For != session.HoldPerson || h.Note != "Alex, contract review" {
		t.Fatalf("recorded %+v", h)
	}
	for _, args := range [][]string{{}, {"colleague"}, {"clear", "now"}, {"sleep", strings.Repeat("x", 201)}, {"sleep", "--session-id", "a.b"}} {
		if out, err := runHoldCmd(t, repo, args...); err == nil {
			t.Errorf("cg hold %q succeeded: %s", args, out)
		}
	}
	if h := heldBy(t, repo); h == nil || h.For != session.HoldPerson {
		t.Errorf("a refused command changed the hold: %+v", h)
	}
	for _, want := range []string{"The session is no longer on hold", "The session isn't on hold"} {
		if out, err := runHoldCmd(t, repo, "clear"); err != nil || strings.TrimSpace(out) != want {
			t.Errorf("clear: %q (%v), want %q", out, err, want)
		}
	}

	_, err = runHoldCmd(t, repo, "sleep", "--session-id", "s2")
	if err == nil || !strings.Contains(err.Error(), "cg session set-context --session-id s2 ") {
		t.Errorf("a session without a project: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(session.ContextDir(repo), "s2*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
	if _, err := runHoldCmd(t, t.TempDir(), "sleep"); err == nil {
		t.Error("cg hold outside a workspace succeeded")
	}
}

func TestHoldPromptInGate(t *testing.T) {
	repo := holdFixture(t)
	gate := func(id, prompt string) string {
		t.Helper()
		in, err := json.Marshal(map[string]string{"session_id": id, "cwd": repo, "prompt": prompt})
		if err != nil {
			t.Fatal(err)
		}
		out, err := runSession(t, repo, string(in), "start-gate")
		if err != nil {
			t.Fatalf("%q: %v", prompt, err)
		}
		return out
	}
	blocked := func(id, prompt string) string {
		t.Helper()
		out := gate(id, prompt)
		var m map[string]string
		if err := json.Unmarshal([]byte(out), &m); err != nil || len(m) != 2 || m["decision"] != "block" || m["reason"] == "" {
			t.Fatalf("%q isn't blocked: %v\n%s", prompt, err, out)
		}
		return m["reason"]
	}
	const spaced = `cg hold person "Alex  & <b>"`
	if r := blocked("s1", spaced); !strings.HasPrefix(r, "Session on hold: person: Alex  & <b> (since ") {
		t.Errorf("reason %q", r)
	}
	if h := heldBy(t, repo); h == nil || h.Note != "Alex  & <b>" {
		t.Fatalf("recorded %+v", h)
	}
	for _, tc := range []struct{ id, prompt, want string }{
		{"s1", "cg hold", "use cg hold"},
		{"s1", "cg hold colleague Alex", `unknown word "colleague"`},
		{"s1", "cg hold a\x1bb", `unknown word "a?b"`},
		{"s2", "cg hold sleep", "set-context --session-id s2"},
		{"a.b", "cg hold sleep", "session ID"},
	} {
		if r := blocked(tc.id, tc.prompt); !strings.Contains(r, tc.want) {
			t.Errorf("%q: reason %q, want %q in it", tc.prompt, r, tc.want)
		}
	}
	if h := heldBy(t, repo); h == nil {
		t.Fatal("a refused prompt ended the hold")
	}
	if r := blocked("s1", "cg hold clear"); r != "The session is no longer on hold" {
		t.Errorf("reason %q", r)
	}
	for _, prompt := range []string{"cg holding", "run cg hold sleep", "cg hold sleep\nand go on"} {
		if out := gate("s1", prompt); !strings.Contains(out, "<user-prompt-submit-hook>") {
			t.Errorf("%q got no gate: %q", prompt, out)
		}
		if heldBy(t, repo) != nil {
			t.Errorf("%q put the session on hold", prompt)
		}
	}
	blocked("s1", "cg hold sleep")
	if heldBy(t, repo) == nil {
		t.Fatal("not on hold")
	}
	gate("s1", "go on")
	if heldBy(t, repo) != nil {
		t.Error("an ordinary prompt left the hold")
	}
}

func TestActiveShowsHold(t *testing.T) {
	repo, _, _, _ := activeFixture(t)
	old := time.Now().Add(-100 * time.Hour)
	plain, _, err := runActiveCmd(t, repo)
	if err != nil {
		t.Fatal(err)
	}
	const since = "2026-12-20T14:00:00Z"
	at, _ := time.Parse(time.RFC3339, since)
	writeBadge(t, repo, "held", `{"area":"a","project":"z","dirty":false,"hold":{"for":"person","note":"Alex\tB","since":"`+since+`"}}`, old)

	out, _, err := runActiveCmd(t, repo)
	if err != nil {
		t.Fatal(err)
	}
	line := "z\ta\tfalse\t" + old.Format("2006-01-02 15:04") + "\theld\tlive\tperson: Alex?B (since " + at.Local().Format("2006-01-02 15:04") + ")\n"
	if out != plain+line {
		t.Errorf("cg active:\n%s\nwant:\n%s", out, plain+line)
	}
	if out, _, err := runActiveCmd(t, repo, "--slugs"); err != nil || !strings.Contains(out, "z\n") {
		t.Errorf("--slugs: %q (%v)", out, err)
	}
	out, _, err = runActiveCmd(t, repo, "--json", "--all")
	if err != nil {
		t.Fatal(err)
	}
	_, raw := decodeActive(t, out)
	for _, r := range raw {
		h, has := r["hold"].(map[string]any)
		if r["session_id"] != "held" {
			if _, there := r["hold"]; there {
				t.Errorf("a hold on %v", r)
			}
			continue
		}
		if !has || r["state"] != "live" || len(h) != 3 || h["for"] != "person" || h["note"] != "Alex\tB" || h["since"] != since {
			t.Errorf("record %v", r)
		}
	}
	// Without the hold it is outside its window.
	if err := os.Remove(session.ContextFile(repo, "held")); err != nil {
		t.Fatal(err)
	}
	writeBadge(t, repo, "held", `{"area":"a","project":"z","dirty":false}`, old)
	if out, _, err := runActiveCmd(t, repo); err != nil || out != plain {
		t.Errorf("without a hold:\n%s\nwant:\n%s (%v)", out, plain, err)
	}
}

// A session that claimed its project in W and works in another known workspace
// X: a prompt from there, and clear, end the hold in W's badge.
func TestPromptInAnotherWorkspaceEndsHold(t *testing.T) {
	requireGit(t)
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	w, x := committedWorkspace(t, cfgHome), committedWorkspace(t, cfgHome)
	startedIn(t, x)
	t.Setenv(envWorkspace, w)
	if err := session.WriteContext(w, "s1", session.Claim{Area: "a", Project: "p"}); err != nil {
		t.Fatal(err)
	}
	set := func() {
		t.Helper()
		if _, err := session.SetHold(w, "s1", session.HoldPerson, "Alex", time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	gate := func(prompt string) string {
		t.Helper()
		out, err := runSession(t, x, `{"session_id":"s1","cwd":"`+filepath.ToSlash(x)+`","prompt":"`+prompt+`"}`, "start-gate")
		if err != nil {
			t.Fatal(err)
		}
		if h := heldBy(t, w); h != nil {
			t.Errorf("%q left the hold %+v", prompt, h)
		}
		return out
	}
	set()
	gate("go on")
	set()
	if out := gate("cg hold clear"); !strings.Contains(out, "no longer on hold") {
		t.Errorf("clear as a prompt: %s", out)
	}
	set()
	if out, err := runHoldCmd(t, x, "clear", "--session-id", "s1"); err != nil || !strings.Contains(out, "no longer on hold") || heldBy(t, w) != nil {
		t.Errorf("clear as a command: %s (%v)", out, err)
	}
	// A damaged badge in X is named, and W's hold ends all the same.
	writeBadge(t, x, "s1", "broken", time.Now())
	set()
	if _, err := runHoldCmd(t, x, "clear", "--session-id", "s1"); err == nil || !strings.Contains(err.Error(), session.ContextFile(x, "s1")) || heldBy(t, w) != nil {
		t.Errorf("clear past a damaged badge: %v", err)
	}
	// Both damaged: both are named, on one line.
	writeBadge(t, w, "s1", "broken", time.Now())
	if _, err := runHoldCmd(t, x, "clear", "--session-id", "s1"); err == nil || strings.Contains(err.Error(), "\n") ||
		!strings.Contains(err.Error(), session.ContextFile(x, "s1")) || !strings.Contains(err.Error(), "; "+session.ContextFile(w, "s1")) {
		t.Errorf("clear with two damaged badges: %v", err)
	}
	if err := os.Remove(session.ContextFile(w, "s1")); err != nil {
		t.Fatal(err)
	}
	if out, err := runHoldCmd(t, x, "sleep", "--session-id", "s1"); err == nil || heldBy(t, w) != nil {
		t.Errorf("a hold without a project in X: %s", out)
	}
}

// Two workspaces of one repository share their badges: the badge is handled
// once, and an old one is pruned with its hold instead of renewed.
func TestHoldInWorkspacesOfOneRepository(t *testing.T) {
	requireGit(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	clearSessionEnv(t)
	repo := newGitRepo(t, filepath.Join(t.TempDir(), "both"), "w", `{"type":"consigliere"}`)
	writeFile(t, repo, "x/.cg.json", `{"type":"consigliere"}`)
	w, x := filepath.Join(repo, "w"), filepath.Join(repo, "x")
	startedIn(t, w, x)
	t.Setenv(envWorkspace, w)
	if v := viewSession(x, ""); v.commands != x || v.repo != w {
		t.Fatalf("the fixture has one workspace: %+v", v)
	}

	writeBadge(t, repo, "s1", "broken", time.Now())
	_, err := runHoldCmd(t, x, "clear", "--session-id", "s1")
	if err == nil || strings.Count(err.Error(), session.ContextFile(repo, "s1")) != 1 {
		t.Errorf("clear with a damaged badge: %v", err)
	}

	writeBadge(t, repo, "s1", `{"area":"a","project":"p","hold":{"for":"sleep","note":"","since":"2026-12-20T14:00:00Z"}}`, time.Now().Add(-30*24*time.Hour))
	if _, err := runSession(t, x, `{"session_id":"s1","cwd":"`+filepath.ToSlash(x)+`","prompt":"go on"}`, "start-gate"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(session.ContextFile(repo, "s1")); !os.IsNotExist(err) {
		t.Errorf("the old badge is still there (%v)", err)
	}
}

// The same with CG_WORKSPACE in another case than the folder's, where the file
// system ignores the case.
func TestHoldInWorkspacesOfOneRepositoryOtherCase(t *testing.T) {
	requireGit(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	clearSessionEnv(t)
	repo := newGitRepo(t, filepath.Join(t.TempDir(), "both"), "w", `{"type":"consigliere"}`)
	writeFile(t, repo, "x/.cg.json", `{"type":"consigliere"}`)
	typed := filepath.Join(filepath.Dir(repo), "BOTH", "w")
	if _, err := os.Stat(typed); err != nil {
		t.Skip("the file system tells upper from lower case")
	}
	x := filepath.Join(repo, "x")
	startedIn(t, filepath.Join(repo, "w"), x)
	t.Setenv(envWorkspace, typed)
	writeBadge(t, repo, "s1", "broken", time.Now())
	_, err := runHoldCmd(t, x, "clear", "--session-id", "s1")
	if err == nil || strings.Count(err.Error(), "s1.json") != 1 {
		t.Errorf("clear with a damaged badge: %v", err)
	}
}

// Where cg accepts no workspace, a prompt doesn't write a badge that the current
// folder's repository brought.
func TestPromptOutsideWorkspaceKeepsHold(t *testing.T) {
	requireGit(t)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	clearSessionEnv(t)
	unsetEnv(t, envWorkspace)
	repo := newGitRepo(t, filepath.Join(t.TempDir(), "plain"), "", "")
	writeBadge(t, repo, "s1", `{"area":"a","project":"p","hold":{"for":"sleep","note":"","since":"2026-12-20T14:00:00Z"}}`, time.Now())
	out, err := runSession(t, repo, `{"session_id":"s1","cwd":"`+filepath.ToSlash(repo)+`","prompt":"go on"}`, "start-gate")
	if err != nil || !strings.Contains(out, "<user-prompt-submit-hook>") {
		t.Fatalf("no gate: %v\n%s", err, out)
	}
	if heldBy(t, repo) == nil {
		t.Error("the prompt ended the hold")
	}
}

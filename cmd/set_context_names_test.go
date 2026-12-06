package cmd

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/session"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// runSetContext runs `cg session set-context args…` in dir with stdout and
// stderr kept apart.
func runSetContext(t *testing.T, dir string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	t.Chdir(dir)
	for _, c := range []*cobra.Command{sessionSetContextCmd} {
		c.SilenceUsage = false
		c.Flags().VisitAll(func(f *pflag.Flag) {
			_ = f.Value.Set(f.DefValue)
			f.Changed = false
		})
	}
	var out, errb bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errb)
	rootCmd.SetIn(strings.NewReader(""))
	rootCmd.SetArgs(append([]string{"session", "set-context"}, args...))
	err = rootCmd.Execute()
	return out.String(), errb.String(), err
}

func readBadgeMap(t *testing.T, root, id string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(session.ContextFile(root, id))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// #343 N3: each refused class exits non-zero on every platform, the error
// names the flag, the value neutralised and the rule, and no badge is written.
func TestSetContextRefusesNonNames(t *testing.T) {
	clearSessionEnv(t)
	repo := newGitRepo(t, filepath.Join(t.TempDir(), "ws"), ".", `{"type":"consigliere"}`)
	long := strings.Repeat("a", 65)
	cases := []struct {
		name, area, project, flag, shown string
	}{
		{"escape in project", "a", "p\x1b[2J", "--project", `"p?[2J"`},
		{"bell in area", "a\x07", "p", "--area", `"a?"`},
		{"slash", "a", "a/b", "--project", `"a/b"`},
		{"backslash", "a", `a\b`, "--project", `"a\\b"`},
		{"inner space", "a", "a b", "--project", `"a b"`},
		{"upper case", "a", "MyProject", "--project", `"MyProject"`},
		{"upper-case area", "Platform", "p", "--area", `"Platform"`},
		{"leading dot", "a", ".p", "--project", `".p"`},
		{"leading underscore", "_a", "p", "--area", `"_a"`},
		{"leading dash", "a", "-p", "--project", `"-p"`},
		{"trailing dot", "a", "p.", "--project", `"p."`},
		{"device name", "nul", "p", "--area", `"nul"`},
		{"device com1", "a", "com1", "--project", `"com1"`},
		{"device with extension", "a", "con.txt", "--project", `"con.txt"`},
		{"too long", "a", long, "--project", `"` + long + `"`},
		{"empty inner element", "a,,b", "p", "--area", `"a,,b"`},
		{"empty last element", "a,", "p", "--area", `"a,"`},
		{"empty first element", ",a", "p", "--area", `",a"`},
		{"invisible character", "a", "p\u200bq", "--project", `"p?q"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, err := runSetContext(t, repo, "--session-id", "s1", "--area", tc.area, "--project", tc.project)
			if err == nil {
				t.Fatalf("accepted; stdout %q stderr %q", stdout, stderr)
			}
			msg := err.Error()
			if !strings.Contains(msg, tc.flag) || !strings.Contains(msg, tc.shown) ||
				strings.ContainsAny(msg, "\x1b\x07\u200b") {
				t.Errorf("error = %q, want the flag %s and the value %s, neutralised", msg, tc.flag, tc.shown)
			}
			if tc.flag == "--project" || !strings.Contains(msg, "empty element") {
				if !strings.Contains(msg, "lower-case") {
					t.Errorf("error doesn't state the rule: %q", msg)
				}
			}
			if _, serr := os.Stat(session.ContextFile(repo, "s1")); !errors.Is(serr, fs.ErrNotExist) {
				t.Errorf("badge written after a refusal: %v", serr)
			}
		})
	}
}

// #343 N3: a refusal leaves an existing badge unchanged and records no
// --worktree given with it.
func TestSetContextRefusalChangesNothing(t *testing.T) {
	clearSessionEnv(t)
	repo := newGitRepo(t, filepath.Join(t.TempDir(), "ws"), ".", `{"type":"consigliere"}`)
	wt := addWorktree(t, repo)
	if _, stderr, err := runSetContext(t, repo, "--session-id", "s1", "--area", "a", "--project", "p"); err != nil {
		t.Fatalf("set-context: %v\n%s", err, stderr)
	}
	before, err := os.ReadFile(session.ContextFile(repo, "s1"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := runSetContext(t, repo, "--session-id", "s1", "--area", "a", "--project", "P", "--worktree", wt); err == nil {
		t.Fatal("accepted an upper-case project")
	}
	after, err := os.ReadFile(session.ContextFile(repo, "s1"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Errorf("badge changed after a refusal:\n%s\n→\n%s", before, after)
	}
}

// #343 N2: the rule is checked before the workspace lookup, so its error
// wins over "not inside a Consigliere workspace".
func TestSetContextRuleBeforeWorkspace(t *testing.T) {
	clearSessionEnv(t)
	unsetEnv(t, envWorkspace)
	_, _, err := runSetContext(t, t.TempDir(), "--session-id", "s1", "--area", "a", "--project", "P")
	if err == nil || !strings.Contains(err.Error(), "--project") {
		t.Errorf("error = %v, want the rule error", err)
	}
}

// #343 N2, N4: spaces around area elements are trimmed and the list joined
// with ","; with every name present nothing goes to stderr.
func TestSetContextAreaListAndNoWarning(t *testing.T) {
	clearSessionEnv(t)
	repo := newGitRepo(t, filepath.Join(t.TempDir(), "ws"), ".", `{"type":"consigliere"}`)
	writeFile(t, repo, "projects/api-gateway/README.md", "# api\n")
	writeFile(t, repo, "areas/platform.md", "# platform\n")
	writeFile(t, repo, "areas/billing.md", "# billing\n")

	stdout, stderr, err := runSetContext(t, repo, "--session-id", "s1", "--area", "platform", "--project", "api-gateway")
	if err != nil || stderr != "" || !strings.Contains(stdout, "Session badge set: [platform/api-gateway]") {
		t.Fatalf("set-context: err %v, stdout %q, stderr %q", err, stdout, stderr)
	}

	stdout, stderr, err = runSetContext(t, repo, "--session-id", "s1", "--area", " platform , billing ", "--project", " api-gateway ")
	if err != nil || stderr != "" {
		t.Fatalf("set-context: err %v, stdout %q, stderr %q", err, stdout, stderr)
	}
	m := readBadgeMap(t, repo, "s1")
	if m["area"] != "platform,billing" || m["project"] != "api-gateway" {
		t.Errorf("badge = %v", m)
	}
}

// #343 X2: a missing project or area is one stderr warning per name; the badge
// is still written and set-context exits 0. A differently cased entry still
// warns (on every platform).
func TestSetContextWarnsOnMissingNames(t *testing.T) {
	clearSessionEnv(t)
	repo := newGitRepo(t, filepath.Join(t.TempDir(), "ws"), ".", `{"type":"consigliere"}`)
	writeFile(t, repo, "projects/Upper/README.md", "# x\n")
	writeFile(t, repo, "areas/a.md", "# a\n")

	stdout, stderr, err := runSetContext(t, repo, "--session-id", "s1", "--area", "a,b,c", "--project", "upper")
	if err != nil {
		t.Fatalf("set-context: %v\n%s", err, stderr)
	}
	want := "warning: no project folder projects/upper in any checkout of the workspace\n" +
		"warning: no area file areas/b.md in any checkout of the workspace\n" +
		"warning: no area file areas/c.md in any checkout of the workspace\n"
	if stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
	if !strings.Contains(stdout, "Session badge set: [a,b,c/upper]") {
		t.Errorf("stdout = %q", stdout)
	}
	if m := readBadgeMap(t, repo, "s1"); m["area"] != "a,b,c" || m["project"] != "upper" {
		t.Errorf("badge = %v", m)
	}
}

// #343 X3: a project folder that exists only in another worktree of the
// workspace (an unlanded project) gets no warning.
func TestSetContextNoWarningForOtherWorktree(t *testing.T) {
	clearSessionEnv(t)
	repo := newGitRepo(t, filepath.Join(t.TempDir(), "ws"), ".", `{"type":"consigliere"}`)
	wt := addWorktree(t, repo)
	writeFile(t, wt, "projects/fresh/README.md", "# fresh\n")
	writeFile(t, wt, "areas/a.md", "# a\n")

	_, stderr, err := runSetContext(t, repo, "--session-id", "s1", "--area", "a", "--project", "fresh")
	if err != nil || stderr != "" {
		t.Errorf("set-context: err %v, stderr %q", err, stderr)
	}
}

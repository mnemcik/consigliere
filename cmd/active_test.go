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

// runActiveCmd runs `cg active <args>` in dir and returns stdout and stderr
// apart, resetting the command's flags left over from earlier runs.
func runActiveCmd(t *testing.T, dir string, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	t.Chdir(dir)
	activeCmd.SilenceUsage = false
	activeCmd.Flags().VisitAll(func(f *pflag.Flag) {
		_ = f.Value.Set(f.DefValue)
		f.Changed = false
	})
	var out, errb bytes.Buffer
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&errb)
	rootCmd.SetIn(strings.NewReader(""))
	rootCmd.SetArgs(append([]string{"active"}, args...))
	err = rootCmd.Execute()
	return out.String(), errb.String(), err
}

// activeRec is one `cg active --json` record, decoded.
type activeRec struct {
	Project   string `json:"project"`
	Area      string `json:"area"`
	Dirty     bool   `json:"dirty"`
	MTime     string `json:"mtime"`
	SessionID string `json:"session_id"`
	State     string `json:"state"`
	MTimeRFC  string `json:"mtime_rfc3339"`
	Worktree  string `json:"worktree"`
}

func decodeActive(t *testing.T, out string) (recs []activeRec, raw []map[string]any) {
	t.Helper()
	if err := json.Unmarshal([]byte(out), &recs); err != nil {
		t.Fatalf("cg active --json output isn't a JSON array: %v\n%s", err, out)
	}
	if err := json.Unmarshal([]byte(out), &raw); err != nil {
		t.Fatal(err)
	}
	return recs, raw
}

// writeBadge writes a badge under repo with its modification time.
func writeBadge(t *testing.T, repo, id, content string, mt time.Time) {
	t.Helper()
	writeFile(t, repo, filepath.ToSlash(filepath.Join(".claude", "session-context", id+".json")), content)
	if err := os.Chtimes(session.ContextFile(repo, id), mt, mt); err != nil {
		t.Fatal(err)
	}
}

// activeFixture is a workspace with a live badge carrying a worktree, a stale
// one, a badge without a project, the caller's own badge (CG_SESSION_ID=me)
// and a paused project without a badge. It returns the repo and the times.
func activeFixture(t *testing.T) (repo string, liveAt, staleAt, pausedAt time.Time) {
	t.Helper()
	clearSessionEnv(t)
	unsetEnv(t, envWorkspace)
	repo = newGitRepo(t, filepath.Join(t.TempDir(), "ws"), ".", `{"type":"consigliere"}`)
	now := time.Now().Truncate(time.Second)
	liveAt, staleAt, pausedAt = now.Add(-time.Hour), now.Add(-10*time.Hour), now.Add(-2*time.Hour)
	writeBadge(t, repo, "live", `{"area":"a","project":"p","dirty":false,"worktree":"/w/ws--p"}`, liveAt)
	writeBadge(t, repo, "old", `{"area":"a","project":"q","dirty":false}`, staleAt)
	writeBadge(t, repo, "np", `{"dirty":false}`, liveAt)
	writeBadge(t, repo, "me", `{"area":"a","project":"mine","dirty":false}`, liveAt)
	writeFile(t, repo, "projects/r/resume.md", "cursor\n")
	if err := os.Chtimes(filepath.Join(repo, "projects", "r", "resume.md"), pausedAt, pausedAt); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CG_SESSION_ID", "me")
	startedIn(t, repo)
	return repo, liveAt, staleAt, pausedAt
}

// #290 criteria 2 and 3: without --all, the records, their order and the six
// values are today's, each with the two added keys; text output and --slugs
// are today's.
func TestActiveDefaultOutputUnchanged(t *testing.T) {
	requireGit(t)
	repo, liveAt, _, pausedAt := activeFixture(t)
	minute := func(tm time.Time) string { return tm.Format("2006-01-02 15:04") }

	out, errOut, err := runActiveCmd(t, repo)
	if err != nil {
		t.Fatalf("cg active: %v\n%s", err, errOut)
	}
	wantText := "p\ta\tfalse\t" + minute(liveAt) + "\tlive\tlive\n" +
		"r\t\tfalse\t" + minute(pausedAt) + "\t\tpaused\n"
	if out != wantText {
		t.Errorf("text output:\n got %q\nwant %q", out, wantText)
	}

	out, errOut, err = runActiveCmd(t, repo, "--slugs")
	if err != nil || out != "p\n" {
		t.Errorf("--slugs = %q (%v, %s), want \"p\\n\"", out, err, errOut)
	}

	out, errOut, err = runActiveCmd(t, repo, "--json")
	if err != nil {
		t.Fatalf("--json: %v\n%s", err, errOut)
	}
	recs, raw := decodeActive(t, out)
	want := []activeRec{
		{"p", "a", false, minute(liveAt), "live", session.StateLive, liveAt.Format(time.RFC3339), filepath.FromSlash("/w/ws--p")},
		{"r", "", false, minute(pausedAt), "", session.StatePaused, pausedAt.Format(time.RFC3339), ""},
	}
	if len(recs) != len(want) {
		t.Fatalf("--json records = %+v, want %+v", recs, want)
	}
	for i := range want {
		if recs[i] != want[i] {
			t.Errorf("record %d = %+v, want %+v", i, recs[i], want[i])
		}
		if len(raw[i]) != 8 {
			t.Errorf("record %d has %d keys, want 8: %v", i, len(raw[i]), raw[i])
		}
	}
	// The six existing keys keep their order; the two new ones follow.
	order := []string{`"project"`, `"area"`, `"dirty"`, `"mtime"`, `"session_id"`, `"state"`, `"mtime_rfc3339"`, `"worktree"`}
	end := strings.Index(out, "}")
	if end < 0 {
		t.Fatalf("no record in %s", out)
	}
	first := out[:end]
	last := -1
	for _, k := range order {
		i := strings.Index(first, k)
		if i <= last {
			t.Fatalf("key %s out of order in %s", k, first)
		}
		last = i
	}
	// criterion 3: mtime_rfc3339 parses and equals the file's time to the second.
	for _, r := range recs {
		tm, perr := time.Parse(time.RFC3339, r.MTimeRFC)
		if perr != nil {
			t.Errorf("mtime_rfc3339 %q: %v", r.MTimeRFC, perr)
			continue
		}
		wantAt := liveAt
		if r.State == session.StatePaused {
			wantAt = pausedAt
		}
		if !tm.Equal(wantAt) {
			t.Errorf("%s: mtime_rfc3339 = %s, want %s", r.Project, tm, wantAt)
		}
	}
}

// #290 criteria 1–3 through the command: --all lists every badge, the
// caller's own included, with the stale state.
func TestActiveAllJSON(t *testing.T) {
	requireGit(t)
	repo, liveAt, staleAt, pausedAt := activeFixture(t)
	minute := func(tm time.Time) string { return tm.Format("2006-01-02 15:04") }

	out, errOut, err := runActiveCmd(t, repo, "--all", "--json", "--session-id", "me")
	if err != nil {
		t.Fatalf("--all --json: %v\n%s", err, errOut)
	}
	recs, _ := decodeActive(t, out)
	want := []activeRec{
		{"", "", false, minute(liveAt), "np", session.StateLive, liveAt.Format(time.RFC3339), ""},
		{"mine", "a", false, minute(liveAt), "me", session.StateLive, liveAt.Format(time.RFC3339), ""},
		{"p", "a", false, minute(liveAt), "live", session.StateLive, liveAt.Format(time.RFC3339), filepath.FromSlash("/w/ws--p")},
		{"q", "a", false, minute(staleAt), "old", session.StateStale, staleAt.Format(time.RFC3339), ""},
		{"r", "", false, minute(pausedAt), "", session.StatePaused, pausedAt.Format(time.RFC3339), ""},
	}
	if len(recs) != len(want) {
		t.Fatalf("--all --json records = %+v, want %+v", recs, want)
	}
	for i := range want {
		if recs[i] != want[i] {
			t.Errorf("record %d = %+v, want %+v", i, recs[i], want[i])
		}
	}

	// A5: the text output has the same six columns, empty fields kept.
	out, errOut, err = runActiveCmd(t, repo, "--all")
	if err != nil {
		t.Fatalf("--all: %v\n%s", err, errOut)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if len(lines) != len(want) {
		t.Fatalf("--all text has %d lines, want %d:\n%s", len(lines), len(want), out)
	}
	if lines[0] != "\t\tfalse\t"+minute(liveAt)+"\tnp\tlive" {
		t.Errorf("--all text line for a badge without a project = %q", lines[0])
	}
	for _, l := range lines {
		if n := len(strings.Split(l, "\t")); n != 6 {
			t.Errorf("--all text line %q has %d fields, want 6", l, n)
		}
	}
}

// C2 of the spec for #434: --all says when a record couldn't be read, so that
// nobody takes the listing for complete.
func TestActiveAllUnreadable(t *testing.T) {
	requireGit(t)
	repo, _, _, _ := activeFixture(t)
	dir := session.ContextDir(repo)
	if err := os.WriteFile(filepath.Join(dir, "broken.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, err := runActiveCmd(t, repo, "--all", "--json", "--session-id", "me")
	if recs, _ := decodeActive(t, out); err != nil || len(recs) != 5 || strings.Count(errOut, "warning:") != 1 || !strings.Contains(errOut, "session broken,") {
		t.Errorf("%v, %d records\n%s", err, len(recs), errOut)
	}
	if _, errOut, err := runActiveCmd(t, repo, "--json", "--session-id", "me"); err != nil || errOut != "" {
		t.Errorf("without --all: %v\n%s", err, errOut)
	}
}

// #290 criterion 4: --all with --slugs is refused, nothing on stdout.
func TestActiveAllRefusesSlugs(t *testing.T) {
	requireGit(t)
	repo, _, _, _ := activeFixture(t)
	out, errOut, err := runActiveCmd(t, repo, "--all", "--slugs")
	if err == nil || !strings.Contains(err.Error(), "--all and --slugs are mutually exclusive") {
		t.Fatalf("--all --slugs: err = %v, want the refusal", err)
	}
	if !strings.Contains(errOut, "--all and --slugs are mutually exclusive") {
		t.Errorf("refusal not on stderr: %q", errOut)
	}
	if out != "" {
		t.Errorf("--all --slugs printed on stdout: %q", out)
	}
}

// #290 criterion 6: run from a linked worktree, or with CG_WORKSPACE naming
// one, --all reads the main checkout's badges.
func TestActiveAllFromLinkedWorktree(t *testing.T) {
	requireGit(t)
	repo, _, _, _ := activeFixture(t)
	wt := addWorktree(t, repo)
	ids := func(out string) []string {
		recs, _ := decodeActive(t, out)
		s := make([]string, 0, len(recs))
		for _, r := range recs {
			s = append(s, r.SessionID)
		}
		return s
	}
	want := "[np me live old ]"

	out, errOut, err := runActiveCmd(t, wt, "--all", "--json")
	if err != nil {
		t.Fatalf("from the linked worktree: %v\n%s", err, errOut)
	}
	if got := "[" + strings.Join(ids(out), " ") + "]"; got != want {
		t.Errorf("from the linked worktree: sessions %s, want %s", got, want)
	}

	t.Setenv(envWorkspace, wt)
	out, errOut, err = runActiveCmd(t, t.TempDir(), "--all", "--json")
	if err != nil {
		t.Fatalf("with CG_WORKSPACE naming the linked worktree: %v\n%s", err, errOut)
	}
	if got := "[" + strings.Join(ids(out), " ") + "]"; got != want {
		t.Errorf("with CG_WORKSPACE naming the linked worktree: sessions %s, want %s", got, want)
	}
}

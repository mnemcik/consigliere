package session

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var holdTime = time.Date(2026, 12, 29, 14, 0, 0, 0, time.UTC)

// writeRaw writes s1's badge as it is.
func writeRaw(t *testing.T, root, content string) string {
	t.Helper()
	path := ContextFile(root, "s1")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readRaw(t *testing.T, root string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(ContextFile(root, "s1"))
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestSetAndClearHold(t *testing.T) {
	const before = `{"area":"ops","project":"api","dirty":true,"worktree":"/w","other":{"n":12345678901234567890}}`
	for _, what := range []string{HoldSession, HoldPerson, HoldSleep} {
		for _, note := range []string{"", "Alex, contract review"} {
			root := t.TempDir()
			path := writeRaw(t, root, before)
			if _, err := SetHold(root, "s1", what, " "+note+" ", holdTime); err != nil {
				t.Fatal(err)
			}
			m := readRaw(t, root)
			want := map[string]any{"for": what, "note": note, "since": "2026-12-29T14:00:00Z"}
			if !reflect.DeepEqual(m["hold"], want) {
				t.Errorf("hold = %v, want %v", m["hold"], want)
			}
			c, err := ReadContext(root, "s1")
			if err != nil || c.Hold == nil || *c.Hold != (Hold{what, note, holdTime}) {
				t.Errorf("read back %+v (%v)", c, err)
			}
			if data, _ := os.ReadFile(path); !strings.Contains(string(data), "12345678901234567890") {
				t.Errorf("another tool's number changed: %s", data)
			}
			if cleared, err := ClearHold(root, "s1"); err != nil || !cleared {
				t.Errorf("ClearHold = %v, %v", cleared, err)
			}
			var orig map[string]any
			_ = json.Unmarshal([]byte(before), &orig)
			if got := readRaw(t, root); !reflect.DeepEqual(got, orig) {
				t.Errorf("after clear %v, want %v", got, orig)
			}
			if cleared, err := ClearHold(root, "s1"); err != nil || cleared {
				t.Errorf("second ClearHold = %v, %v", cleared, err)
			}
		}
	}
}

func TestSetHoldRefuses(t *testing.T) {
	for name, tc := range map[string]struct{ badge, id, what, note string }{
		"unknown word":  {`{"project":"p"}`, "s1", "colleague", ""},
		"long note":     {`{"project":"p"}`, "s1", HoldPerson, strings.Repeat("é", 201)},
		"invalid ID":    {`{"project":"p"}`, "../s1", HoldPerson, ""},
		"no project":    {`{"worktree":"/w"}`, "s1", HoldPerson, ""},
		"blank project": {`{"project":" "}`, "s1", HoldPerson, ""},
		"other key":     {`{"PROJECT":"p"}`, "s1", HoldPerson, ""},
		"wrong type":    {`{"project":"p","dirty":"yes"}`, "s1", HoldPerson, ""},
		"no badge":      {"", "s1", HoldPerson, ""},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if tc.badge != "" {
				writeRaw(t, root, tc.badge)
			}
			if _, err := SetHold(root, tc.id, tc.what, tc.note, holdTime); err == nil {
				t.Fatal("no error")
			}
			data, err := os.ReadFile(ContextFile(root, "s1"))
			if string(data) != tc.badge || (err != nil) != (tc.badge == "") {
				t.Errorf("badge = %q (%v), want it unchanged", data, err)
			}
			if locks, _ := filepath.Glob(filepath.Join(ContextDir(root), "*.lock")); len(locks) > 0 {
				t.Errorf("left %v", locks)
			}
		})
	}
	root := t.TempDir()
	for _, damaged := range []string{"broken", `{"project":"p","area":5}`} {
		path := writeRaw(t, root, damaged)
		if _, err := SetHold(root, "s1", HoldPerson, "", holdTime); err == nil || !strings.Contains(err.Error(), path) {
			t.Errorf("badge %s: %v, want an error that names the file", damaged, err)
		}
	}
	writeRaw(t, root, `{"project":"p"}`)
	if _, err := SetHold(root, "s1", HoldPerson, strings.Repeat("é", 200), holdTime); err != nil {
		t.Errorf("a note of 200 characters: %v", err)
	}
}

// brokenName is a folder name with a line break, shown as a?b.
const brokenName = "a\nb"

func TestBadgeError(t *testing.T) {
	path := filepath.Join(brokenName, "s1.json")
	shown := filepath.Join("a?b", "s1.json")
	open := &fs.PathError{Op: "open", Path: path, Err: fs.ErrPermission}
	if err := badgeError(path, open); err.Error() != "open "+shown+": "+fs.ErrPermission.Error() || !errors.Is(err, fs.ErrPermission) {
		t.Errorf("an open error: %q", err)
	}
	if err := badgeError(path, errors.New("damaged")); err.Error() != shown+": damaged" {
		t.Errorf("another error: %q", err)
	}
}

// The badge's folder has a line break in its name, which no error passes on.
func TestHoldErrorsNeutralisePath(t *testing.T) {
	root := filepath.Join(t.TempDir(), brokenName)
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Skipf("no line break in a folder's name here (Windows): %v", err)
	}
	for _, damaged := range []string{"broken", `{"project":"p","area":5}`} {
		writeRaw(t, root, damaged)
		if _, err := SetHold(root, "s1", HoldPerson, "", holdTime); err == nil || strings.Contains(err.Error(), "\n") || !strings.Contains(err.Error(), "a?b") {
			t.Errorf("SetHold, badge %s: %q", damaged, err)
		}
	}
	writeRaw(t, root, "broken")
	if _, err := ClearHold(root, "s1"); err == nil || strings.Contains(err.Error(), "\n") || !strings.Contains(err.Error(), "a?b") {
		t.Errorf("ClearHold: %q", err)
	}
}

func TestHoldPrompt(t *testing.T) {
	for prompt, want := range map[string][2]string{
		"cg hold":                              {"", ""},
		"cg hold clear":                        {"clear", ""},
		"  cg hold sleep \n":                   {"sleep", ""},
		"cg hold person Alex, it's  late":      {"person", "Alex, it's  late"},
		`cg hold person "Alex, contract"`:      {"person", "Alex, contract"},
		`cg hold person 'Alex'`:                {"person", "Alex"},
		`cg hold person "`:                     {"person", `"`},
		`cg hold person ask "Alex"`:            {"person", `ask "Alex"`},
		`cg hold person "Alex" and "Bob"`:      {"person", `"Alex" and "Bob"`},
		"cg hold session --session-id x $(id)": {"session", "--session-id x $(id)"},
	} {
		word, note, ok := HoldPrompt(prompt)
		if !ok || word != want[0] || note != want[1] {
			t.Errorf("HoldPrompt(%q) = %q, %q, %v", prompt, word, note, ok)
		}
	}
	for _, prompt := range []string{"cg holding", "please run cg hold sleep", "cg hold sleep\nthen go on", "cg hold sleep\rx", "hold on", "/cg hold", ""} {
		if _, _, ok := HoldPrompt(prompt); ok {
			t.Errorf("HoldPrompt(%q) took it for a command", prompt)
		}
	}
}

func TestDamagedHoldKeepsBadge(t *testing.T) {
	for _, v := range []string{`null`, `"person"`, `[]`, `{}`, `{"for":"x","since":"2026-12-29T14:00:00Z"}`,
		`{"for":"person","note":1,"since":"2026-12-29T14:00:00Z"}`, `{"for":"person","since":"yesterday"}`, `{"for":"person"}`} {
		root := t.TempDir()
		writeRaw(t, root, `{"area":"ops","project":"api","hold":`+v+`}`)
		c, err := ReadContext(root, "s1")
		if err != nil || c == nil || c.Project != "api" || c.Hold != nil {
			t.Errorf("hold %s: %+v (%v)", v, c, err)
		}
		got := Statusline(t.Context(), root, StatuslineInput{SessionID: "s1"}, "", "")
		if !strings.HasSuffix(got, "[ops/api]\x1b[0m") {
			t.Errorf("hold %s: status line %q", v, got)
		}
	}
}

// Only the exact key counts: ClearHold couldn't end another one.
func TestHoldKeyIsExact(t *testing.T) {
	root := t.TempDir()
	writeRaw(t, root, `{"project":"api","HOLD":{"for":"person","note":"","since":"2026-12-29T14:00:00Z"}}`)
	if c, err := ReadContext(root, "s1"); err != nil || c.Hold != nil {
		t.Errorf("read %+v (%v)", c, err)
	}
}

func TestLongNoteIsCut(t *testing.T) {
	h := &Hold{For: HoldPerson, Note: strings.Repeat("é", 201), Since: holdTime}
	if got := h.String(); !strings.HasPrefix(got, "person: "+strings.Repeat("é", 200)+"… (since ") {
		t.Errorf("printed as %q", got)
	}
}

func TestStatuslineHold(t *testing.T) {
	long := strings.Repeat("é", 41)
	for _, tc := range []struct{ what, note, want string }{
		{HoldSession, "", " ⏳"},
		{HoldPerson, "Alex", " 👤 Alex"},
		{HoldSleep, "", " 💤"},
		{HoldPerson, "a\nb\x1b[31m\u202ec", " 👤 a?b?[31m?c"},
		{HoldPerson, long[:80], " 👤 " + long[:80]},
		{HoldPerson, long, " 👤 " + long[:80] + "…"},
	} {
		root := t.TempDir()
		writeRaw(t, root, `{"area":"ops","project":"api","dirty":true}`)
		if _, err := SetHold(root, "s1", tc.what, tc.note, holdTime); err != nil {
			t.Fatal(err)
		}
		got := Statusline(t.Context(), root, StatuslineInput{SessionID: "s1"}, "", "")
		if !strings.HasSuffix(got, "●\x1b[0m"+tc.want) {
			t.Errorf("%s %q: status line %q, want it to end in %q", tc.what, tc.note, got, tc.want)
		}
	}
}

// TestWhatEndsAHold covers the writers; TestGateEndsHold the prompts.
func TestWhatEndsAHold(t *testing.T) {
	for name, tc := range map[string]struct {
		write func(root string) error
		ends  bool
	}{
		"claim":     {func(r string) error { return WriteContext(r, "s1", Claim{"ops", "web"}) }, true},
		"pause":     {func(r string) error { _, err := MarkPaused(r, "s1", holdTime); return err }, true},
		"dirty":     {func(r string) error { return MarkDirty(r, "s1") }, false},
		"worktree":  {func(r string) error { return SetWorktree(r, "s1", "/w") }, false},
		"next hold": {func(r string) error { _, err := SetHold(r, "s1", HoldSleep, "", holdTime); return err }, false},
	} {
		root := t.TempDir()
		claimS1(t, root)
		if _, err := SetHold(root, "s1", HoldPerson, "Alex", holdTime); err != nil {
			t.Fatal(err)
		}
		if err := tc.write(root); err != nil {
			t.Fatal(err)
		}
		if _, held := readRaw(t, root)["hold"]; held == tc.ends {
			t.Errorf("%s: on hold = %v", name, held)
		}
	}
}

func TestGateEndsHold(t *testing.T) {
	root := t.TempDir()
	claimS1(t, root)
	plain := gateText(t, root, root, "")
	path := ContextFile(root, "s1")
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	gateText(t, root, root, "")
	if fi, err := os.Stat(path); err != nil || !fi.ModTime().Equal(old) {
		t.Errorf("the gate wrote a badge without a hold (%v)", err)
	}

	if _, err := SetHold(root, "s1", HoldPerson, "Alex", holdTime); err != nil {
		t.Fatal(err)
	}
	for _, prompt := range []string{"/compact", "just a quick question"} {
		if _, emit := Gate(t.Context(), root, &GateInput{Prompt: prompt, SessionID: "s1", CWD: root, EndHold: true}, "", 0); emit {
			t.Errorf("%q got the gate", prompt)
		}
		if _, held := readRaw(t, root)["hold"]; !held {
			t.Fatalf("%q ended the hold", prompt)
		}
	}
	if got := gateText(t, root, root, ""); got != plain {
		t.Errorf("gate text with a hold:\n%s\nwithout:\n%s", got, plain)
	}
	if _, held := readRaw(t, root)["hold"]; held {
		t.Error("an ordinary prompt left the hold")
	}

	// A badge past its age is pruned with its hold, not renewed by the prompt.
	if _, err := SetHold(root, "s1", HoldPerson, "Alex", holdTime); err != nil {
		t.Fatal(err)
	}
	older := time.Now().Add(-8 * 24 * time.Hour)
	if err := os.Chtimes(path, older, older); err != nil {
		t.Fatal(err)
	}
	Gate(t.Context(), root, &GateInput{Prompt: "go on", SessionID: "s1", CWD: root, EndHold: true}, "", 7)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the old badge is still there (%v)", err)
	}
}

func TestSessionEndDropsHoldOfKeptBadge(t *testing.T) {
	root := t.TempDir()
	path := writeRaw(t, root, `{"area":"ops","project":"api","dirty":true,"other":1}`)
	if _, err := SetHold(root, "s1", HoldSleep, "", holdTime); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if released, err := EndSession(root, root, "s1"); err != nil || released {
		t.Fatalf("EndSession = %v, %v", released, err)
	}
	m := readRaw(t, root)
	if _, held := m["hold"]; held || m["dirty"] != true || m["other"] == nil {
		t.Errorf("badge after the end: %v", m)
	}
	if fi, err := os.Stat(path); err != nil || !fi.ModTime().Equal(old) {
		t.Errorf("the badge's time changed (%v)", err)
	}
}

func TestSessionEndDropsHoldOfPausedBadge(t *testing.T) {
	root := t.TempDir()
	writeRaw(t, root, `{"area":"ops","project":"api","paused":true,"hold":{"for":"sleep","note":"","since":"2026-12-29T14:00:00Z"}}`)
	writeResume(t, root, "api", time.Now())
	if released, err := EndSession(root, root, "s1"); err != nil || released {
		t.Fatalf("EndSession = %v, %v", released, err)
	}
	if m := readRaw(t, root); m["hold"] != nil || m["paused"] != true {
		t.Errorf("badge after the end: %v", m)
	}
}

// The lookup of the pause fails: the badge stays, and its hold ends all the same.
func TestSessionEndDropsHoldWhenLookupFails(t *testing.T) {
	root := t.TempDir()
	writeRaw(t, root, `{"area":"ops","project":"api","paused":true,"hold":{"for":"sleep","note":"","since":"2026-12-29T14:00:00Z"}}`)
	dir := filepath.Join(root, "projects", "api")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // a folder needs its execute bit
	if _, err := os.Stat(filepath.Join(dir, "resume.md")); os.IsNotExist(err) {
		t.Skip("folder permissions aren't enforced here (Windows, or root)")
	}
	if released, err := EndSession(root, root, "s1"); released || err == nil {
		t.Fatalf("EndSession = %v, %v, want a failed lookup", released, err)
	}
	if _, held := readRaw(t, root)["hold"]; held {
		t.Error("still on hold")
	}
}

// A paused project's badge is paused, whatever else it says.
func TestPausedBadgeWithHoldIsPaused(t *testing.T) {
	root := t.TempDir()
	writeRaw(t, root, `{"area":"ops","project":"api","paused":true,"hold":{"for":"sleep","note":"","since":"2026-12-29T14:00:00Z"}}`)
	writeResume(t, root, "api", time.Now())
	got, _, err := ActiveProjects(root, ActiveOptions{WorkspaceRoot: root, Now: time.Now(), ActiveWindow: time.Hour, DirtyWindow: time.Hour})
	if err != nil || len(got) != 1 || got[0].State != StatePaused || got[0].Hold != nil {
		t.Errorf("listed as %+v (%v)", got, err)
	}
}

func TestSessionOnHoldIsLive(t *testing.T) {
	root := t.TempDir()
	writeRaw(t, root, `{"area":"ops","project":"api","repoWorktrees":[{"repo":"/r","path":"/r--x","branch":"b"}]}`)
	opts := ActiveOptions{ActiveWindow: 4 * time.Hour, DirtyWindow: 48 * time.Hour, Now: time.Now().Add(100 * time.Hour)}
	check := func(want int) []ActiveSession {
		t.Helper()
		got, _, err := ActiveProjects(root, opts)
		if err != nil || len(got) != want {
			t.Fatalf("%d sessions, want %d: %+v (%v)", len(got), want, got, err)
		}
		holders, err := RepoWorktreeHolders(root, "/r", opts)
		if err != nil || len(holders) != want {
			t.Fatalf("%d holders, want %d (%v)", len(holders), want, err)
		}
		return got
	}
	check(0)
	if _, err := SetHold(root, "s1", HoldPerson, "Alex", holdTime); err != nil {
		t.Fatal(err)
	}
	if got := check(1); got[0].State != StateLive || got[0].Hold == nil || got[0].Hold.Note != "Alex" {
		t.Errorf("listed as %+v", got[0])
	}
}

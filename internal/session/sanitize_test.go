package session

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// #343 O1, Q1: control characters, the invisible list and invalid UTF-8 are
// replaced, one "?" each; everything else is kept.
func TestNeutralise(t *testing.T) {
	cases := []struct{ in, want string }{
		{"", ""},
		{"api-gateway", "api-gateway"},
		{"Caf\u00e9 \u00dcn\u00efcode \u65e5\u672c", "Caf\u00e9 \u00dcn\u00efcode \u65e5\u672c"},
		{"a\x00b\x1fc", "a?b?c"},
		{"\x1b[31mred\x1b[0m", "?[31mred?[0m"},
		{"tab\there\nnl\rcr", "tab?here?nl?cr"},
		{"del\x7f", "del?"},
		{"\u0080c1\u009f", "?c1?"},
		{"\u00a0nbsp", "\u00a0nbsp"}, // after C1, not in the list
		{"soft\u00adhyphen", "soft?hyphen"},
		{"\u034f\u061c\u115f\u1160\u17b4\u17b5\u180e", "???????"},
		{"zw\u200bsp", "zw?sp"},
		{"zwnj\u200czwj\u200d", "zwnj\u200czwj\u200d"}, // kept, as in the extension
		{"\u200e\u200f", "??"},
		{"\u2027\u2028\u202e\u202f", "\u2027??\u202f"},
		{"\u205f\u2060\u206f\u2070", "\u205f??\u2070"},
		{"\u3164\ufeff\uffa0", "???"},
		{"vs\ufe0f", "vs\ufe0f"}, // variation selector kept
		{"\ufff0\ufffb\ufffc", "??\ufffc"},
		{"\U00013430\U0001343f\U00013440", "??\U00013440"},
		{"\U0001bca0\U0001bca3", "??"},
		{"\U0001d173\U0001d17a", "??"},
		{"\U000e0000\U000e00ff\U000e0100", "??\U000e0100"}, // E0100 is a variation selector
		{"\U000e01ef\U000e01f0\U000e0fff", "\U000e01ef??"},
		{"csi\x9b31m", "csi?31m"},    // a lone 8-bit CSI byte
		{"bad\xff\xfe", "bad??"},     // one "?" per invalid byte
		{"real\ufffd", "real\ufffd"}, // a real U+FFFD is kept
		{"trunc\xe6\x97", "trunc??"}, // truncated sequence: each byte
		{"\u00e9\x1b\u00e9", "\u00e9?\u00e9"},
	}
	for _, c := range cases {
		if got := Neutralise(c.in); got != c.want {
			t.Errorf("Neutralise(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestNeutraliseLines(t *testing.T) {
	if got := NeutraliseLines("a\x1b\nb\tc\n"); got != "a?\nb?c\n" {
		t.Errorf("NeutraliseLines = %q", got)
	}
}

// #343 path-safe, P6: both platform rules are tested on every runner.
func TestPathSafe(t *testing.T) {
	cases := []struct {
		v            string
		unix, window bool
	}{
		{"api-gateway", true, true},
		{"MyProject", true, true},
		{"with space", true, true},
		{"under_score", true, true},
		{"zw\u200bsp", true, true}, // invisible characters are not control characters
		{"", false, false},
		{".", false, false},
		{"..", false, false},
		{"../x", false, false},
		{"a/b", false, false},
		{"/abs", false, false},
		{"esc\x1b", false, false},
		{"nl\n", false, false},
		{"c1\u0085", false, false},
		{"del\x7f", false, false},
		{`a\b`, true, false},
		{`..\x`, true, false},
		{"c:x", true, false},
		{"con", true, false},
		{"CON", true, false},
		{"NUL.txt", true, false},
		{"con.tar.gz", true, false},
		{"con ", true, false},
		{"con .md", true, false},
		{"com1", true, false},
		{"lpt9", true, false},
		{"com\u00b9", true, false},
		{"lpt\u00b3", true, false},
		{"com0", true, true},
		{"console", true, true},
		{"x.con", true, true},
	}
	for _, c := range cases {
		if got := pathSafe(c.v, false); got != c.unix {
			t.Errorf("pathSafe(%q, unix) = %v, want %v", c.v, got, c.unix)
		}
		if got := pathSafe(c.v, true); got != c.window {
			t.Errorf("pathSafe(%q, windows) = %v, want %v", c.v, got, c.window)
		}
	}
	if PathSafe("con") == isWindows {
		t.Errorf("PathSafe(con) doesn't follow the running platform")
	}
}

// plantEscapes writes the files a project value that leaves projects/ would
// name: <ws>/x/resume.md for "../x", projects/a/b/resume.md for "a/b" and
// <ws>/resume.md for "..".
func plantEscapes(t *testing.T, ws string) {
	t.Helper()
	for _, rel := range []string{"x/resume.md", "projects/a/b/resume.md", "resume.md"} {
		p := filepath.Join(ws, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("cursor\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// #343 P1, P2: a project that isn't path-safe has no resume, whatever sits at
// the location it would name.
func TestFindResumeUnsafeProject(t *testing.T) {
	ws := t.TempDir()
	plantEscapes(t, ws)
	cs := []Checkout{{Dir: ws, Own: true}}
	for _, p := range []string{"../x", "a/b", ".."} {
		found, err := findResume(cs, p)
		if err != nil || len(found) != 0 {
			t.Errorf("findResume(%q) = %+v, %v; want none", p, found, err)
		}
		if paused, err := IsPaused(ws, p); err != nil || paused {
			t.Errorf("IsPaused(%q) = %v, %v; want false", p, paused, err)
		}
	}
}

// #343 P2, P3, P7: cg active lists such a badge (never paused) and
// cg session end releases it when clean; nothing is rewritten.
func TestUnsafeProjectBadge(t *testing.T) {
	root := t.TempDir()
	ws := t.TempDir()
	plantEscapes(t, ws)
	now := time.Now()
	const content = `{"area":"a","project":"../x","dirty":false,"paused":true}`
	writeCtx(t, root, "esc", content)
	touch(t, ContextFile(root, "esc"), now.Add(-time.Hour))

	got, err := ActiveProjects(root, ActiveOptions{WorkspaceRoot: ws, Now: now, ActiveWindow: 4 * time.Hour, DirtyWindow: 48 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Project != "../x" || got[0].State != StateLive {
		t.Errorf("ActiveProjects = %+v, want one live ../x", got)
	}
	if b, _ := os.ReadFile(ContextFile(root, "esc")); string(b) != content {
		t.Errorf("badge rewritten: %s", b)
	}
	released, err := EndSession(root, ws, "esc")
	if err != nil || !released {
		t.Errorf("EndSession = %v, %v; want released", released, err)
	}
}

// #343 P5: a path-safe project that isn't a name works as today: paused,
// kept by cg session end, coloured from its README.
func TestNonNameProjectUnchanged(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	writeResume(t, root, "MyProject", now.Add(-time.Hour))
	if err := os.WriteFile(filepath.Join(root, "projects", "MyProject", "README.md"),
		[]byte("# x\n\n- **Color:** bright-cyan\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeCtx(t, root, "s", `{"area":"a","project":"MyProject","dirty":false,"paused":true}`)
	touch(t, ContextFile(root, "s"), now.Add(-2*time.Hour))

	got, err := ActiveProjects(root, ActiveOptions{WorkspaceRoot: root, Now: now, ActiveWindow: 4 * time.Hour, DirtyWindow: 48 * time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].State != StatePaused || got[0].SessionID != "s" {
		t.Errorf("ActiveProjects = %+v, want MyProject paused by s", got)
	}
	if line := Statusline(context.Background(), root, StatuslineInput{SessionID: "s"}, "", ""); !strings.Contains(line, "\033[1;96m[a/MyProject]") {
		t.Errorf("status line = %q, want bright-cyan [a/MyProject]", line)
	}
	if released, err := EndSession(root, root, "s"); err != nil || released {
		t.Errorf("EndSession = %v, %v; want kept", released, err)
	}
}

// #343 O5, O8: the status line neutralises area and project and stays one
// line; badgeFormat is left alone.
func TestStatuslineNeutralises(t *testing.T) {
	root := t.TempDir()
	writeCtx(t, root, "s", `{"area":"a\tb","project":"p\u001b[2Jx\ny\u200b"}`)
	got := Statusline(context.Background(), root, StatuslineInput{SessionID: "s"}, "", "")
	if !strings.Contains(got, "[a?b/p?[2Jx?y?]") || strings.Contains(got, "\n") || strings.Contains(got, "\x1b[2J") {
		t.Errorf("status line = %q", got)
	}
	got = Statusline(context.Background(), root, StatuslineInput{SessionID: "s"}, "", "<{project}>\t")
	if !strings.Contains(got, "<p?[2Jx?y?>\t") {
		t.Errorf("custom format = %q", got)
	}
}

// #343 P4: a project or area that isn't path-safe is never opened; the colour
// falls back to the hash of the stored value.
func TestStatuslineUnsafeColorSource(t *testing.T) {
	root := t.TempDir()
	ws := filepath.Join(root, "ws")
	readme := "# x\n\n- **Color:** white\n" // 97: never a hash colour
	for _, rel := range []string{"x/README.md", "evil.md"} {
		p := filepath.Join(ws, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(readme), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []*Context{
		{Project: "../x"},
		{Area: "../evil"},
	} {
		slug := c.Project
		if slug == "" {
			slug = c.Area
		}
		if got, want := resolveColor(ws, c), colorFromSlug(slug); got != want || got == 97 {
			t.Errorf("resolveColor(%+v) = %d, want hash colour %d", c, got, want)
		}
	}
}

// #343 P6: on Windows a device name is never opened as areas/<name>.md.
func TestStatuslineDeviceNameWindows(t *testing.T) {
	if !isWindows {
		t.Skip("device names are path-safe outside Windows")
	}
	root := t.TempDir()
	for _, a := range []string{"con", "NUL.txt", "con ", "con .md"} {
		if got, want := resolveColor(root, &Context{Area: a}), colorFromSlug(a); got != want {
			t.Errorf("resolveColor(area %q) = %d, want %d", a, got, want)
		}
	}
}

// #343 O7, Q3: the gate's paused notice neutralises a directory name and the
// path that holds it.
func TestPausedNoticeNeutralises(t *testing.T) {
	if isWindows {
		t.Skip("Windows can't create a directory name with a control character")
	}
	ws := t.TempDir()
	writeResume(t, ws, "p\x1b[2Jx", time.Now())
	notice := pausedNotice(PausedProjects(ws))
	if strings.Contains(notice, "\x1b") || !strings.Contains(notice, "  - p?[2Jx: ") ||
		!strings.Contains(notice, filepath.Join("projects", "p?[2Jx", "resume.md")) {
		t.Errorf("notice = %q", notice)
	}
}

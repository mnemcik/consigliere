package session

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestStatuslineNoBadgeWithoutContext(t *testing.T) {
	root := t.TempDir()
	// No context file → base output passed through unchanged (empty, no upstream).
	got := Statusline(context.Background(), root, StatuslineInput{SessionID: "s"}, "", "")
	if got != "" {
		t.Errorf("expected empty output without context, got %q", got)
	}
}

func TestStatuslineBadge(t *testing.T) {
	root := t.TempDir()
	writeCtx(t, root, "s1", `{"area":"consigliere","project":"cg-subcommands","dirty":true}`)
	// Project README with an explicit color.
	projDir := filepath.Join(root, "projects", "cg-subcommands")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "README.md"),
		[]byte("# x\n\n- **Color:** bright-yellow\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := Statusline(context.Background(), root, StatuslineInput{SessionID: "s1"}, "", "")
	if !strings.Contains(got, "[consigliere/cg-subcommands]") {
		t.Errorf("badge label missing: %q", got)
	}
	if !strings.Contains(got, "\033[1;93m") { // 93 is the bright-yellow ANSI foreground
		t.Errorf("expected bright-yellow color code, got %q", got)
	}
	if !strings.Contains(got, "●") {
		t.Errorf("expected dirty dot, got %q", got)
	}
}

func TestStatuslineSingleSide(t *testing.T) {
	root := t.TempDir()
	writeCtx(t, root, "s2", `{"area":"consigliere"}`)
	got := Statusline(context.Background(), root, StatuslineInput{SessionID: "s2"}, "", "")
	if !strings.Contains(got, "[consigliere]") {
		t.Errorf("expected collapsed single-side label, got %q", got)
	}
}

func TestRunUpstreamCommand(t *testing.T) {
	// Upstream is a shell command, not just a script path: a command string runs
	// via bash -c and its stdin is the forwarded hook payload.
	got := runUpstream(context.Background(), `printf '%s' "$(cat)"`, []byte("piped-in"))
	if got != "piped-in" {
		t.Errorf("runUpstream did not forward stdin to the command: got %q", got)
	}
	// A bare executable path still works (back-compat with the old path form).
	script := filepath.Join(t.TempDir(), "up.sh")
	if err := os.WriteFile(script, []byte("#!/usr/bin/env bash\nprintf 'BASE'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := runUpstream(context.Background(), script, nil); got != "BASE" {
		t.Errorf("runUpstream(path) = %q, want %q", got, "BASE")
	}
	// A broken upstream yields "" rather than failing the status line.
	if got := runUpstream(context.Background(), "exit 1", nil); got != "" {
		t.Errorf("runUpstream(failing) = %q, want empty", got)
	}
	// Empty upstream is a no-op.
	if got := runUpstream(context.Background(), "", nil); got != "" {
		t.Errorf("runUpstream(\"\") = %q, want empty", got)
	}
}

func TestRunUpstreamTimesOut(t *testing.T) {
	saved := upstreamTimeout
	upstreamTimeout = 50 * time.Millisecond
	defer func() { upstreamTimeout = saved }()

	start := time.Now()
	// "; :" keeps bash from exec'ing sleep, so killing bash leaves sleep
	// holding stdout open, as killing Git Bash always does on Windows.
	got := runUpstream(context.Background(), "sleep 5; :", nil)
	if got != "" {
		t.Errorf("expected empty output on timeout, got %q", got)
	}
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("runUpstream did not honor the timeout: took %s", elapsed)
	}
}

// An upstream that prints its line and leaves a background child holding
// stdout keeps its line.
func TestRunUpstreamKeepsOutputWithBackgroundChild(t *testing.T) {
	if got := runUpstream(context.Background(), "echo hi; (sleep 1) &", nil); got != "hi" {
		t.Errorf("runUpstream = %q, want hi", got)
	}
}

func TestStatuslineUpstreamThenBadge(t *testing.T) {
	root := t.TempDir()
	writeCtx(t, root, "s3", `{"area":"consigliere","project":"cg"}`)
	got := Statusline(context.Background(), root,
		StatuslineInput{SessionID: "s3"}, `printf 'BASE-LINE'`, "")
	want := "BASE-LINE\n"
	if !strings.HasPrefix(got, want) {
		t.Errorf("expected upstream output first, got %q", got)
	}
	if !strings.Contains(got, "[consigliere/cg]") {
		t.Errorf("expected badge after upstream, got %q", got)
	}
}

func TestReadColor(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		"- **Color:** bright-cyan\n": "bright-cyan",
		"**Color:** red\n":           "red",
		"- **Color:** `blue`\n":      "blue",
		"- **Color:** {color}\n":     "", // placeholder
		"no color here\n":            "",
		// Frontmatter is now read too, and wins over a `## Meta` block.
		"---\ncolor: green\n---\n\n- **Color:** red\n": "green",
		// Frontmatter without a color still falls back to the Meta block.
		"---\ntags: [a]\n---\n\n- **Color:** magenta\n": "magenta",
	}
	i := 0
	for content, want := range cases {
		name := "f" + string(rune('a'+i)) + ".md"
		i++
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := readColor(dir, name); got != want {
			t.Errorf("readColor(%q) = %q, want %q", content, got, want)
		}
	}
}

func TestColorFromSlugDeterministic(t *testing.T) {
	a := colorFromSlug("my-project")
	b := colorFromSlug("my-project")
	if a != b {
		t.Errorf("colorFromSlug not deterministic: %d vs %d", a, b)
	}
	found := false
	for _, c := range brightPalette {
		if c == a {
			found = true
		}
	}
	if !found {
		t.Errorf("color %d not in palette", a)
	}
}

// On Windows a script path upstream is quoted with forward slashes, so bash
// keeps its backslashes, spaces and quotes; elsewhere it passes unchanged.
func TestBashCommandScriptPath(t *testing.T) {
	script := filepath.Join(t.TempDir(), "it's a dir", "up.sh")
	if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(script, []byte("#!/usr/bin/env bash\nprintf 'BASE'\n"), 0o755); err != nil { //nolint:gosec // test fixture
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if got := bashCommand(script); got != script {
			t.Errorf("bashCommand(%q) = %q, want it unchanged", script, got)
		}
		return
	}
	want := "'" + strings.ReplaceAll(filepath.ToSlash(script), "'", `'\''`) + "'"
	if got := bashCommand(script); got != want {
		t.Errorf("bashCommand(%q) = %q, want %q", script, got, want)
	}
	if got := runUpstream(context.Background(), script, nil); got != "BASE" {
		t.Errorf("runUpstream(%q) = %q, want %q", script, got, "BASE")
	}
	if got := bashCommand("echo hi"); got != "echo hi" {
		t.Errorf("a command that is not a file changed: %q", got)
	}
}

// On Windows the upstream runs with Git Bash, not the first bash on PATH, which
// can be WSL's; elsewhere it runs with bash from PATH.
func TestUpstreamShell(t *testing.T) {
	got := upstreamShell()
	if runtime.GOOS != "windows" {
		if got != "bash" {
			t.Errorf("upstreamShell() = %q, want %q", got, "bash")
		}
		return
	}
	if !filepath.IsAbs(got) || !strings.EqualFold(filepath.Base(got), "bash.exe") ||
		strings.Contains(strings.ToLower(got), `\system32\`) {
		t.Errorf("upstreamShell() = %q, want the path of Git for Windows' bash.exe", got)
	}
}

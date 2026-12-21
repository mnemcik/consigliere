package gitx

import (
	"context"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// gitConfig points git at a global config holding only content.
func gitConfig(t *testing.T, content string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", file)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, v := range []string{"GIT_ALLOW_PROTOCOL", "GIT_PROTOCOL_FROM_USER"} {
		t.Setenv(v, "") // restores it after the test
		_ = os.Unsetenv(v)
	}
}

// remoteHelper puts a git-remote-cgtest on PATH and returns the file it
// creates when it runs.
func remoteHelper(t *testing.T) (ran string) {
	t.Helper()
	bin := t.TempDir()
	ran = filepath.Join(t.TempDir(), "ran")
	script := "#!/bin/sh\n: > '" + filepath.ToSlash(ran) + "'\nexit 1\n"
	if err := os.WriteFile(filepath.Join(bin, "git-remote-cgtest"), []byte(script), 0o700); err != nil { //nolint:gosec // a script must be executable
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return ran
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func newTestRepo(t *testing.T, ctx context.Context, args ...string) string {
	t.Helper()
	dir := t.TempDir()
	if _, err := Run(ctx, dir, append([]string{"init", "--quiet"}, args...)...); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRemoteReadsRefuseOtherTransports(t *testing.T) {
	gitConfig(t, "")
	ran := remoteHelper(t)
	ctx := context.Background()
	repo := newTestRepo(t, ctx)
	t.Chdir(repo) // not this checkout, whose own config calls without a dir would read
	for _, url := range []string{"cgtest::address", "cgtest://host/repo", "ext::true", "http://127.0.0.1:1/repo.git"} {
		if _, err := Run(ctx, repo, "config", "remote.origin.url", url); err != nil {
			t.Fatal(err)
		}
		calls := map[string]func() error{
			"Clone": func() error { return Clone(ctx, url, filepath.Join(t.TempDir(), "dest"), "") },
			"Fetch": func() error { return Fetch(ctx, repo, "origin") },
			"ls-remote": func() error {
				_, err := RunEnv(ctx, "", []string{"GIT_TERMINAL_PROMPT=0"}, "ls-remote", url)
				return err
			},
			"pull with global options": func() error {
				_, err := Run(ctx, repo, "-c", "core.autocrlf=false", "pull", "origin")
				return err
			},
			"RunRaw":   func() error { _, err := RunRaw(ctx, repo, "fetch", "origin"); return err },
			"RunClean": func() error { _, err := RunClean(ctx, repo, "fetch", "origin"); return err },
		}
		for name, call := range calls {
			err := call()
			if err == nil || !strings.Contains(err.Error(), "not allowed") || !strings.Contains(err.Error(), "cg clones and fetches only over") {
				t.Errorf("%s %s: err = %v, want the transport refused", name, url, err)
			}
			if err != nil && strings.Contains(err.Error(), "protocol.allow=") {
				t.Errorf("%s %s: the error shows cg's own options: %v", name, url, err)
			}
		}
	}
	if exists(ran) {
		t.Error("git ran the remote helper")
	}
}

func TestRemoteReadsKeepUserProtocolConfig(t *testing.T) {
	ctx := context.Background()
	gitConfig(t, "")
	src := newTestRepo(t, ctx, "--bare")
	t.Chdir(t.TempDir())
	refused := func(err error) bool { return err != nil && strings.Contains(err.Error(), "not allowed") }
	tests := []struct {
		name, config            string
		fileRefused, helperRuns bool
	}{
		{"nothing set", "", false, false},
		{"allows everything", "[protocol]\n\tallow = always\n", false, false},
		{"allows the helper", "[protocol \"cgtest\"]\n\tallow = always\n", false, true},
		{"refuses file", "[protocol \"file\"]\n\tallow = never\n", true, false},
		{"refuses by default", "[protocol]\n\tallow = never\n", true, false},
		{"refuses by default, allows file", "[protocol]\n\tallow = never\n[protocol \"file\"]\n\tallow = always\n", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gitConfig(t, tt.config)
			ran := remoteHelper(t)
			err := Clone(ctx, src, filepath.Join(t.TempDir(), "dest"), "")
			if refused(err) != tt.fileRefused || (err != nil) != tt.fileRefused {
				t.Errorf("clone of a local path: %v, want refused = %v", err, tt.fileRefused)
			}
			_, err = Run(ctx, "", "ls-remote", "cgtest::address")
			if refused(err) == tt.helperRuns {
				t.Errorf("remote helper: %v, want it to run = %v", err, tt.helperRuns)
			}
			// Whether Git for Windows starts a shell script as a helper isn't
			// cg's concern; the refusal above is checked there too.
			if runtime.GOOS != "windows" && exists(ran) != tt.helperRuns {
				t.Errorf("remote helper ran = %v, want %v", exists(ran), tt.helperRuns)
			}
		})
	}
}

// git clone ignores the config of the repository it is started in, so cg must
// not take settings from there either, nor trip over a broken one.
func TestCloneIgnoresSurroundingRepoConfig(t *testing.T) {
	ctx := context.Background()
	for name, local := range map[string]string{
		"allows file":        "[protocol \"file\"]\n\tallow = always\n",
		"refuses by default": "[protocol]\n\tallow = never\n",
		"broken":             "[broken\n",
	} {
		for _, userRefuses := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, user refuses file %v", name, userRefuses), func(t *testing.T) {
				gitConfig(t, "")
				src := newTestRepo(t, ctx, "--bare")
				around := newTestRepo(t, ctx)
				if err := os.WriteFile(filepath.Join(around, ".git", "config"), []byte(local), 0o600); err != nil {
					t.Fatal(err)
				}
				t.Chdir(around)
				if userRefuses {
					gitConfig(t, "[protocol \"file\"]\n\tallow = never\n")
				}
				err := Clone(ctx, src, filepath.Join(t.TempDir(), "dest"), "")
				if userRefuses && (err == nil || !strings.Contains(err.Error(), "your git config")) {
					t.Errorf("err = %v, want the user's refusal kept", err)
				}
				if !userRefuses && err != nil {
					t.Errorf("err = %v, want a clone", err)
				}
			})
		}
	}
}

func TestRemoteReadsFailWhenProtocolConfigUnreadable(t *testing.T) {
	ctx := context.Background()
	gitConfig(t, "")
	src := newTestRepo(t, ctx, "--bare")
	t.Chdir(t.TempDir())
	gitConfig(t, "[broken\n")
	err := Clone(ctx, src, filepath.Join(t.TempDir(), "dest"), "")
	if err == nil || !strings.Contains(err.Error(), "reading git's protocol settings") {
		t.Errorf("err = %v, want the failed read reported", err)
	}
}

// GIT_CONFIG redirects git config alone, so it must not hide the settings the
// clone itself would see.
func TestRemoteReadsIgnoreGitConfigVariable(t *testing.T) {
	ctx := context.Background()
	gitConfig(t, "")
	src := newTestRepo(t, ctx, "--bare")
	t.Chdir(t.TempDir())
	gitConfig(t, "[protocol \"file\"]\n\tallow = never\n")
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG", empty)
	if err := Clone(ctx, src, filepath.Join(t.TempDir(), "dest"), ""); err == nil {
		t.Error("the clone went ahead against the user's protocol.file.allow=never")
	}
}

// A checkout in a partial clone fetches the missing file contents.
func TestRunLimitedCoversLazyFetch(t *testing.T) {
	ctx := context.Background()
	gitConfig(t, "[user]\n\tname = t\n\temail = t@example.com\n")
	ran := remoteHelper(t)
	src := newTestRepo(t, ctx)
	if err := os.WriteFile(filepath.Join(src, "f"), []byte("content\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "dest")
	for _, args := range [][]string{
		{"-C", src, "config", "uploadpack.allowFilter", "true"},
		{"-C", src, "add", "f"},
		{"-C", src, "commit", "--quiet", "-m", "c"},
		{"clone", "--quiet", "--no-checkout", "--filter=blob:none", "--", "file://" + fileURLPath(src), dest},
	} {
		if _, err := Run(ctx, "", args...); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Run(ctx, dest, "config", "remote.origin.url", "cgtest::address"); err != nil {
		t.Fatal(err)
	}
	_, err := RunLimited(ctx, dest, nil, "checkout", "--quiet", "HEAD")
	if err == nil || !strings.Contains(err.Error(), "'cgtest' not allowed") || !strings.Contains(err.Error(), "cg clones and fetches only over") {
		t.Errorf("checkout: err = %v, want the transport refused, with the hint", err)
	}
	if exists(ran) {
		t.Error("git ran the remote helper")
	}
}

// fileURLPath is path as it follows file:// (a drive letter needs a slash).
func fileURLPath(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return p
}

// The redirect goes to ftp from a plain http server that the user's config
// allows, which needs no TLS; https to http takes the same path in git.
func TestRemoteReadsRefuseRedirect(t *testing.T) {
	gitConfig(t, "[protocol \"http\"]\n\tallow = always\n")
	t.Chdir(t.TempDir())
	for _, k := range []string{"no_proxy", "NO_PROXY"} {
		t.Setenv(k, "*")
	}
	srv := httptest.NewServer(http.RedirectHandler("ftp://127.0.0.1/r.git/info/refs?service=git-upload-pack", http.StatusMovedPermanently))
	defer srv.Close()
	_, err := Run(context.Background(), "", "ls-remote", srv.URL+"/r.git")
	if err == nil || !strings.Contains(err.Error(), "the remote redirects to a transport that isn't allowed") {
		t.Errorf("err = %v, want the redirect refused, with the hint", err)
	}
}

// The settings come from the environment the command itself runs in.
func TestRemoteReadsUseTheCommandsEnvironment(t *testing.T) {
	ctx := context.Background()
	gitConfig(t, "")
	src := newTestRepo(t, ctx, "--bare")
	t.Chdir(t.TempDir())
	refuse := []string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=protocol.file.allow", "GIT_CONFIG_VALUE_0=never"}
	if _, err := RunEnv(ctx, "", refuse, "ls-remote", src); err == nil {
		t.Error("RunEnv: the read went ahead against protocol.file.allow=never in its environment")
	}
	for _, kv := range refuse {
		k, v, _ := strings.Cut(kv, "=")
		t.Setenv(k, v)
	}
	if _, err := RunClean(ctx, "", "ls-remote", src); err != nil {
		t.Errorf("RunClean: %v, want the setting it removes ignored", err)
	}
}

func TestInvalidProtocolAllowNamesTheUsersKey(t *testing.T) {
	for _, config := range []string{"[protocol]\n\tallow = sometimes\n", "[protocol]\n\tallow\n"} {
		gitConfig(t, config)
		_, err := Run(context.Background(), t.TempDir(), "ls-remote", "https://127.0.0.1:1/r.git")
		if err == nil || !strings.Contains(err.Error(), "your git config sets protocol.allow to") {
			t.Errorf("%q: err = %v, want it to name protocol.allow", config, err)
		}
	}
}

func TestGitAllowProtocolOverridesInvalidProtocolAllow(t *testing.T) {
	ctx := context.Background()
	gitConfig(t, "[protocol]\n\tallow = sometimes\n")
	src := newTestRepo(t, ctx, "--bare")
	if _, err := RunEnv(ctx, t.TempDir(), []string{"GIT_ALLOW_PROTOCOL=file"}, "ls-remote", src); err != nil {
		t.Errorf("err = %v, want the read to go ahead", err)
	}
}

func TestProtocolHint(t *testing.T) {
	for stderr, want := range map[string]string{
		"fatal: transport 'http' not allowed":                                                             "cg clones and fetches only over",
		"fatal: transport 'file' not allowed":                                                             "protocol.file.allow) or GIT_ALLOW_PROTOCOL refuses it",
		"fatal: unable to access 'http://h/r/': Protocol \"https\" disabled (in redirect)":                "protocol.https.allow",
		"remote: Git over HTTP protocol is disabled on this server":                                       "",
		"remote: SSH protocol has been disabled":                                                          "",
		"fatal: repository not found":                                                                     "",
		"fatal: unable to access 'https://h/r/': Protocol \"http\" disabled (in redirect)":                "the remote redirects",
		"fatal: unable to access 'https://h/r/': Protocol \"http\" not supported or disabled in libcurl":  "the remote redirects",
		"fatal: unable to access 'https://h/r/': Protocol http not supported or disabled in libcurl":      "the remote redirects",
		"fatal: unable to access 'https://h/r/': Protocol \"https\" not supported or disabled in libcurl": "",
		"": "",
	} {
		if got := protocolHint(stderr); (want == "") != (got == "") || !strings.Contains(got, want) {
			t.Errorf("protocolHint(%q) = %q, want %q in it", stderr, got, want)
		}
	}
}

func TestProtocolArgs(t *testing.T) {
	gitConfig(t, "[protocol]\n\tallow = user\n[protocol \"git\"]\n\tallow = never\n")
	got, err := protocolArgs(context.Background(), t.TempDir(), nil, []string{"fetch", "origin"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"-c", "protocol.allow=never", "-c", "protocol.https.allow=user",
		"-c", "protocol.ssh.allow=user", "-c", "protocol.file.allow=user",
	}
	if !slices.Equal(got, want) {
		t.Errorf("protocolArgs() = %q, want %q", got, want)
	}
}

func TestReadsRemote(t *testing.T) {
	for line, want := range map[string]bool{
		"clone --quiet -- u d":        true,
		"fetch origin":                true,
		"-c a=b -C dir pull":          true,
		"--git-dir d ls-remote":       true,
		"push origin main":            false,
		"-c alias.fetch=x status":     false,
		"config --get remote.fetch":   false,
		"worktree add ../fetch fetch": false,
		"--version":                   false,
	} {
		if got := readsRemote(strings.Fields(line)); got != want {
			t.Errorf("readsRemote(%q) = %v, want %v", line, got, want)
		}
	}
}

// cg starts git only through this package, where remote reads get the transport
// allow-list. This catches a direct exec.Command("git", …) on one line; the
// exceptions compare local files only.
func TestGitRunsOnlyThroughGitx(t *testing.T) {
	local := regexp.MustCompile(`"git", "(merge-file|diff)"`)
	root := filepath.Join("..", "..")
	seen := 0
	for _, top := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") ||
				filepath.Base(filepath.Dir(path)) == "gitx" {
				return nil
			}
			seen++
			data, err := os.ReadFile(path) //nolint:gosec // the repo's own sources
			if err != nil {
				return err
			}
			for i, line := range strings.Split(string(data), "\n") {
				if strings.Contains(line, "exec.Command") && strings.Contains(line, `"git"`) && !local.MatchString(line) {
					t.Errorf("%s:%d runs git directly; use gitx", path, i+1)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if seen == 0 {
		t.Error("no source files found")
	}
}

package gitx

import (
	"context"
	"io/fs"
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

func TestRemoteReadsRefuseOtherTransports(t *testing.T) {
	gitConfig(t, "")
	ran := remoteHelper(t)
	ctx := context.Background()
	repo := t.TempDir()
	if _, err := Run(ctx, repo, "init", "--quiet"); err != nil {
		t.Fatal(err)
	}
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
	src := filepath.Join(t.TempDir(), "src.git")
	if _, err := Run(ctx, "", "init", "--quiet", "--bare", src); err != nil {
		t.Fatal(err)
	}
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

func TestProtocolArgs(t *testing.T) {
	gitConfig(t, "[protocol]\n\tallow = user\n[protocol \"git\"]\n\tallow = never\n")
	got := protocolArgs(context.Background(), t.TempDir())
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

// Every git command goes through this package, so the transport allow-list
// can't be missed. The exceptions compare local files only.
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

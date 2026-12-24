package worktree

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestGhRepo(t *testing.T) {
	for remote, want := range map[string]string{
		"https://github.com/o/r.git":            "github.com/o/r",
		"https://user:secret@github.com/o/r":    "github.com/o/r",
		"https://ghe.example.com:8443/o/r.git/": "ghe.example.com:8443/o/r",
		"git@github.com:o/r.git":                "github.com/o/r",
		"ssh://git@ssh.github.com:443/o/r.git":  "github.com/o/r",
		"ssh://git@github.com/o/r":              "github.com/o/r",
		"git@-oProxyCommand=x:o/r":              "-oProxyCommand=x/o/r",
		"/srv/git/r.git":                        "/srv/git/r.git",
		`C:\git\r.git`:                          `C:\git\r.git`,
		"C:/git/r.git":                          "C:/git/r.git",
		"../r":                                  "../r",
		"https://github.com/%zz":                "",
	} {
		if got := ghRepo(context.Background(), remote); got != want {
			t.Errorf("%s: %q, want %q", remote, got, want)
		}
	}
}

// gh is asked only about hosts it is known to be used for.
func TestOpenPRKnownHosts(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake gh is a shell script")
	}
	const other = "https://git.example.com/o/r.git"
	for name, c := range map[string]struct {
		push  []string
		env   string // GH_HOST
		own   string // the repository gh chooses itself
		asked bool   // about the last push URL
	}{
		"github.com":                  {push: []string{"https://GitHub.com/o/r.git"}, asked: true},
		"no owner":                    {push: []string{"https://github.com/r"}, own: "https://github.com/o/r"},
		"an empty owner":              {push: []string{"https://github.com//r//x"}, own: "https://github.com/o/r"},
		"more than owner and name":    {push: []string{"https://github.com/o/r/x"}, own: "https://github.com/o/r"},
		"another host":                {push: []string{other}, own: "https://github.com/o/r"},
		"another host, by ssh":        {push: []string{"git@git.example.com:o/r.git"}, own: "https://github.com/o/r"},
		"another host, second":        {push: []string{"https://github.com/o/r", other}, own: "https://github.com/o/r"},
		"a folder like a host":        {push: []string{"git.example.com/o/r"}, own: "https://github.com/o/r"},
		"another port":                {push: []string{"https://git.example.com:8443/o/r"}, own: "https://git.example.com/o/r"},
		"gh chooses none":             {push: []string{other}},
		"the host in GH_HOST":         {push: []string{other}, env: "Git.example.com", asked: true},
		"another host than GH_HOST":   {push: []string{other}, env: "ghe.example.com"},
		"the host that gh chooses":    {push: []string{other}, own: "https://git.example.com/up/r", asked: true},
		"a host that contains github": {push: []string{"https://github.com.example.com/o/r"}, own: "https://github.com/o/r"},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			dir, bin := t.TempDir(), t.TempDir()
			mustGit(t, ctx, dir, "init", "--quiet")
			mustGit(t, ctx, dir, "remote", "add", "origin", "https://github.com/o/r")
			for _, u := range c.push {
				mustGit(t, ctx, dir, "remote", "set-url", "--push", "--add", "origin", u)
			}
			own := "exit 1"
			if c.own != "" {
				own = `echo '{"url":"` + c.own + `"}'`
			}
			args := filepath.Join(bin, "args")
			script := "#!/bin/sh\necho \"$*\" >> '" + args + "'\ncase \"$*\" in\n'repo view --json=url') " + own +
				" ;;\n'repo view '*) echo '{\"parent\":null,\"isFork\":false}' ;;\n*) echo '[]' ;;\nesac\n"
			if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil { //nolint:gosec // test script
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("GH_HOST", c.env)

			why := (&redoer{dir: dir, branch: "b"}).openPR(ctx)
			log, _ := os.ReadFile(args) //nolint:gosec // test file
			repo := ghRepo(ctx, c.push[len(c.push)-1])
			if asked := strings.Contains(string(log), repo); asked != c.asked || (why == "") != c.asked {
				t.Errorf("asked about %s: %v, want %v; %q\n%s", repo, asked, c.asked, why, log)
			}
			// gh's own choice doesn't matter where the host is known without it.
			if c.asked && c.own == "" && strings.Contains(string(log), "--json=url") {
				t.Errorf("gh was asked which repository it chooses:\n%s", log)
			}
		})
	}
}

package worktree

import (
	"context"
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

package worktree

import (
	"context"
	"encoding/json"
	"net/url"
	"os/exec"
	"slices"
	"strings"

	"github.com/mnemcik/consigliere/internal/gitx"
)

// openPR says why an open pull request, or one that gh can't rule out, keeps the
// branch as it is. gh is asked for the repository it chooses itself, which for a
// fork is the one that pull requests go to, and for each that a push goes to.
func (r *redoer) openPR(ctx context.Context) string {
	const unknown = "gh can't tell whether it has an open pull request"
	urls, err := gitx.PushURLs(ctx, r.dir, "origin")
	if err != nil {
		return unknown
	}
	repos := []string{""}
	for _, u := range urls {
		repo := ghRepo(ctx, u)
		if repo == "" {
			return unknown
		}
		if !slices.Contains(repos, repo) {
			repos = append(repos, repo)
		}
	}
	for _, repo := range repos {
		args := []string{"pr", "list", "--head=" + r.branch, "--state=open", "--json=number", "--limit=1"}
		if repo != "" {
			args = append(args, "--repo="+repo)
		}
		// #nosec G204 -- "gh" is a fixed binary; the values are joined to their options.
		cmd := exec.CommandContext(ctx, "gh", args...)
		cmd.Dir = r.dir
		out, err := cmd.Output()
		var open []struct {
			Number int `json:"number"`
		}
		if err != nil || json.Unmarshal(out, &open) != nil {
			return unknown
		}
		if len(open) > 0 {
			return "it has an open pull request"
		}
	}
	return ""
}

// ghRepo is the repository at a remote's URL as gh takes it, HOST/OWNER/REPO,
// without a user or password. A path stays as it is, and gh refuses it. "" is for
// a URL that can't be read.
func ghRepo(ctx context.Context, remote string) string {
	var host, path string
	if strings.Contains(remote, "://") {
		u, err := url.Parse(remote)
		if err != nil {
			return ""
		}
		host, path = u.Host, u.Path
		if strings.Contains(u.Scheme, "ssh") {
			host = sshHost(ctx, u.Hostname())
		}
	} else {
		at, rest, ok := strings.Cut(remote, ":")
		if !ok || len(at) < 2 || strings.ContainsAny(at, `/\`) {
			return remote // a folder, on Windows also one with a drive
		}
		host, path = sshHost(ctx, at[strings.LastIndex(at, "@")+1:]), rest
	}
	return strings.TrimPrefix(host, "www.") + "/" + strings.TrimSuffix(strings.Trim(path, "/"), ".git")
}

// sshHost is the host that ssh connects to for a name, which can be an alias
// from the user's ssh settings.
func sshHost(ctx context.Context, name string) string {
	if name != "" && !strings.HasPrefix(name, "-") {
		// #nosec G204 -- "ssh" is a fixed binary and the name isn't an option; -G only prints settings.
		out, err := exec.CommandContext(ctx, "ssh", "-G", name).Output()
		for _, line := range strings.Split(string(out), "\n") {
			if host, ok := strings.CutPrefix(strings.TrimSpace(line), "hostname "); ok && err == nil {
				name = host
				break
			}
		}
	}
	if name == "ssh.github.com" { // for networks that block ssh's own port
		return "github.com"
	}
	return name
}

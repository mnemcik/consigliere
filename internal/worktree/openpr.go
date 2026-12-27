package worktree

import (
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/jsonx"
)

// maxParents is how many forks of forks openPR follows.
const maxParents = 10

// openPR says why an open pull request, or one that gh can't rule out, keeps the
// branch as it is. gh is asked for the repository it chooses itself, for each that
// a push goes to, and for those they are forks of: a fork's pull requests can be
// there, and gh doesn't look there by itself. One that is open in another fork of
// the same repository isn't seen.
func (r *redoer) openPR(ctx context.Context) string {
	const unknown = "gh can't tell whether it has an open pull request"
	urls, err := gitx.PushURLs(ctx, r.dir, "origin")
	if err != nil {
		return unknown
	}
	repos := []string{""}
	for _, u := range urls {
		repo := ghRepo(ctx, u)
		if !r.knownHost(ctx, repo) {
			return unknown
		}
		for n := 0; !slices.Contains(repos, repo); n++ {
			repos = append(repos, repo)
			parent, err := r.parentRepo(ctx, repo)
			if err != nil || n == maxParents {
				return unknown
			}
			if parent == "" {
				break
			}
			repo = parent
		}
		if repo == "" {
			return unknown
		}
	}
	for _, repo := range repos {
		args := []string{"pr", "list", "--head=" + r.branch, "--state=open", "--json=number", "--limit=1"}
		if repo != "" {
			args = append(args, "--repo="+repo)
		}
		var open []struct {
			Number int `json:"number"`
		}
		if r.gh(ctx, &open, args...) != nil {
			return unknown
		}
		if len(open) > 0 {
			return "it has an open pull request"
		}
	}
	return ""
}

// knownHost reports whether gh is known to be used for the host of repo, as ghRepo
// gives it: github.com, the one in GH_HOST, or that of the repository gh chooses
// itself. gh takes any host it is given for one of its own. With less than host,
// owner and name it would choose the host itself, so that isn't known either. A
// path that starts with a slash has no host, and gh refuses it; one that starts
// with a drive counts as on another host.
func (r *redoer) knownHost(ctx context.Context, repo string) bool {
	parts := strings.Split(repo, "/")
	host := parts[0]
	if host == "" {
		return true
	}
	if len(parts) != 3 || parts[1] == "" || parts[2] == "" {
		return false
	}
	if strings.EqualFold(host, "github.com") || strings.EqualFold(host, os.Getenv("GH_HOST")) {
		return true
	}
	var view struct {
		URL string `json:"url"`
	}
	if r.gh(ctx, &view, "repo", "view", "--json=url") != nil {
		return false
	}
	own, err := url.Parse(view.URL)
	return err == nil && strings.EqualFold(host, own.Host)
}

// parentRepo is the repository that repo is a fork of, "" when it is none.
func (r *redoer) parentRepo(ctx context.Context, repo string) (string, error) {
	var view struct {
		IsFork *bool `json:"isFork"`
		Parent *struct {
			Name  string `json:"name"`
			Owner struct {
				Login string `json:"login"`
			} `json:"owner"`
		} `json:"parent"`
	}
	if err := r.gh(ctx, &view, "repo", "view", "--json=isFork,parent", "--", repo); err != nil {
		return "", err
	}
	if view.IsFork != nil && !*view.IsFork {
		return "", nil
	}
	if view.IsFork == nil || view.Parent == nil || view.Parent.Name == "" || view.Parent.Owner.Login == "" {
		return "", errors.New("gh doesn't say what it is a fork of")
	}
	host, _, _ := strings.Cut(repo, "/")
	return host + "/" + view.Parent.Owner.Login + "/" + view.Parent.Name, nil
}

// gh reads what a gh command prints as JSON into v.
func (r *redoer) gh(ctx context.Context, v any, args ...string) error {
	// #nosec G204 -- "gh" is a fixed binary; no value can be taken for an option.
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Dir = r.dir
	out, err := cmd.Output()
	if err != nil {
		return err
	}
	return jsonx.Unmarshal(out, v)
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

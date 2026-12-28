package pushpolicy

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// A push gets an allow only where a table row names the repository that origin
// leads to: the same server and the whole path. A refusal goes by Lookup, which
// compares less and so finds more.

// githubHost is the server that a plain `owner/repo` in a table is on.
const githubHost = "github.com"

const (
	schemeHTTPS = "https"
	schemeSSH   = "ssh"
)

var (
	bareRepoRe = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	// linkRe is a cell that is one Markdown link.
	linkRe = regexp.MustCompile(`^\[[^\[\]]*\]\(([^()\s]+)\)$`)
	// authorityRe reads `[user@]host[:port]`. A character it doesn't know makes
	// the address unreadable: git, ssh and curl could take another part of it
	// for the host.
	authorityRe = regexp.MustCompile(`^(?:[A-Za-z0-9_.~%:+=-]*@)?([A-Za-z0-9_][A-Za-z0-9_.-]*)(?::([0-9]+))?$`)
)

// address is where a repository is. Two addresses name the same repository when
// they are equal. The zero address names nothing.
type address struct {
	host, port, path string // over https or ssh; port "" is the protocol's own
	literal          string // any other address, as written
}

// readAddress reads an address as git does. sshHosts are the names that stand
// for GitHub in an ssh address. ok is false for one that names nothing: a
// relative path, a protocol cg doesn't know, or an address it can't read for
// sure.
func readAddress(s string, sshHosts []string) (a address, ok bool) {
	if scheme, rest, found := strings.Cut(s, "://"); found {
		switch scheme {
		case "http", "file":
			return address{literal: s}, true
		case schemeHTTPS, schemeSSH:
			authority, path, _ := strings.Cut(rest, "/")
			return serverAddress(scheme, authority, path, sshHosts)
		}
		return address{}, false
	}
	if filepath.IsAbs(s) || strings.HasPrefix(s, "/") {
		return address{literal: s}, true
	}
	if filepath.VolumeName(s) != "" {
		return address{}, false // on Windows, `C:x` is a relative path
	}
	host, path, found := strings.Cut(s, ":")
	// `x::y` names a program that git runs. An authority with a port or a
	// password isn't possible here: the first colon ends the host.
	if !found || strings.HasPrefix(path, ":") {
		return address{}, false
	}
	return serverAddress(schemeSSH, host, path, sshHosts)
}

func serverAddress(scheme, authority, path string, sshHosts []string) (address, bool) {
	m := authorityRe.FindStringSubmatch(authority)
	path = strings.TrimSuffix(strings.Trim(path, "/"), ".git")
	if m == nil || path == "" {
		return address{}, false
	}
	a := address{host: strings.ToLower(m[1]), port: m[2], path: path}
	if scheme == schemeSSH && a.port == "22" || scheme == schemeHTTPS && a.port == "443" {
		a.port = ""
	}
	if scheme == schemeSSH && a.port == "" && slices.Contains(sshHosts, m[1]) {
		a.host = githubHost
	}
	return a, true
}

// cellAddress is the repository a table cell names.
func cellAddress(cell string, sshHosts []string) (address, bool) {
	cell = strings.TrimSpace(cell)
	if m := linkRe.FindStringSubmatch(cell); m != nil {
		return readAddress(m[1], sshHosts)
	}
	if len(cell) > 1 && strings.HasPrefix(cell, "`") && strings.HasSuffix(cell, "`") {
		cell = strings.TrimSpace(cell[1 : len(cell)-1])
	}
	if bareRepoRe.MatchString(cell) {
		owner, repo, _ := strings.Cut(cell, "/")
		if strings.Trim(owner, ".") == "" || strings.Trim(repo, ".") == "" {
			return address{}, false // `../x` is a path
		}
		return address{host: githubHost, path: cell}, true
	}
	return readAddress(cell, sshHosts)
}

// declares reports whether a table row in the area files names the repository
// at origin with this policy. A row names the repository in the first of its
// cells that names one.
func declares(contents []string, origin, policy string, sshHosts []string) bool {
	at, ok := readAddress(origin, sshHosts)
	if !ok {
		return false
	}
	for _, data := range contents {
		for _, line := range strings.Split(data, "\n") {
			cells := strings.Split(line, "|")
			if rowPolicy(cells) != policy {
				continue
			}
			for _, cell := range cells {
				if named, ok := cellAddress(cell, sshHosts); ok {
					if named == at {
						return true
					}
					break
				}
			}
		}
	}
	return false
}

// rowPolicy is the policy in a table row, Unknown when it has none or both.
func rowPolicy(cells []string) string {
	policy := Unknown
	for _, cell := range cells {
		c := strings.TrimSpace(cell)
		if c != Direct && c != PR {
			continue
		}
		if policy != Unknown && policy != c {
			return Unknown
		}
		policy = c
	}
	return policy
}

package extension

import (
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/mnemcik/consigliere/internal/gitx"
)

// Which extension names belong to cg, whose sources may use them, and when two
// sources are the same one (docs/extensions.md, "Names and sources").
//
// The rule decides whom cg trusts with a name, so an address is matched whole
// by one strict pattern for each form, and never cleaned up or parsed first:
// what no pattern knows isn't cg's.

// ReservedPrefix starts the names of cg's own extensions and skills.
const ReservedPrefix = "cg-"

// Reserved reports whether an extension name belongs to cg.
func Reserved(name string) bool {
	return name == "cg" || strings.HasPrefix(name, ReservedPrefix)
}

// address is a repository on a git host: the host and the path, without ".git".
type address struct{ host, path string }

// cgAddresses are the addresses of cg's own extensions repository, the current
// one first. When the repository moves, a cg that knows the new address has to
// be released before the move (#295), and the old one stays in the list.
var cgAddresses = []address{{"github.com", "mnemcik/cg-extensions"}}

// CgRepository is the https address of cg's own extensions repository.
func CgRepository() string {
	return "https://" + cgAddresses[0].host + "/" + cgAddresses[0].path
}

// MayUseReserved reports whether an extension from repo may have a reserved
// name: cg's own repository, or a folder on this machine, which is how
// extensions are developed.
func MayUseReserved(repo gitx.Repo) bool {
	if folder, ok := localFolder(repo.Raw()); ok {
		info, err := os.Stat(folder) // git also reads a bundle file at such a path
		return err == nil && info.IsDir()
	}
	return cgSource(repo.Raw())
}

// MayKeepReserved is MayUseReserved for an extension that is already installed
// from repo: a folder that is gone still counts, because cg init restores a
// recorded commit from the store without it.
func MayKeepReserved(repo gitx.Repo) bool {
	if folder, ok := localFolder(repo.Raw()); ok {
		if _, err := os.Stat(folder); errors.Is(err, fs.ErrNotExist) {
			return true
		}
	}
	return MayUseReserved(repo)
}

// cgSource reports whether raw is one of cg's addresses, in an https or ssh
// spelling.
func cgSource(raw string) bool {
	if !isASCII(raw) {
		return false // (?i) also matches letters such as U+212A, the Kelvin sign
	}
	for _, a := range cgAddresses {
		host, path := regexp.QuoteMeta(a.host), regexp.QuoteMeta(a.path)+`(\.git)?/?$`
		for _, re := range []string{
			`(?i)^https://([a-z0-9._~-]+(:[a-z0-9._~-]*)?@)?` + host + `(:443)?/` + path,
			`(?i)^ssh://git@` + host + `(:22)?/` + path,
			`(?i)^git@` + host + `:` + path,
		} {
			if regexp.MustCompile(re).MatchString(raw) {
				return true
			}
		}
	}
	return false
}

// SameSource reports whether a and b are one source: one repository on one
// host in two spellings, one folder on this machine, two addresses of cg's
// repository, or else the same text. The folder inside the repository isn't
// part of it.
func SameSource(a, b gitx.Repo) bool {
	ra, rb := a.Raw(), b.Raw()
	if ra == rb || (cgSource(ra) && cgSource(rb)) {
		return true
	}
	fa, la := localFolder(ra)
	fb, lb := localFolder(rb)
	if la || lb {
		return la && lb && sameFolder(fa, fb)
	}
	ka, oka := remoteKey(ra)
	kb, okb := remoteKey(rb)
	return oka && okb && ka == kb
}

const (
	hostPattern = `([A-Za-z0-9][A-Za-z0-9.-]*)`
	pathPattern = `([A-Za-z0-9._~/+-]+)$`
)

var (
	// The userinfo stops at the first '@' and holds no '/', '?', '#' or '\',
	// so the host is the one git and curl connect to.
	httpsRe = regexp.MustCompile(`^(?i:https)://(?:[^@/?#\\\s]*@)?` + hostPattern + `(:[0-9]+)?/` + pathPattern)
	sshRe   = regexp.MustCompile(`^(?i:ssh)://(?:[^@/?#\\\s]*@)?` + hostPattern + `(:[0-9]+)?/` + pathPattern)
	scpRe   = regexp.MustCompile(`^(?:[^@/:?#\\\s]+@)?` + hostPattern + `:` + pathPattern)
)

// remoteKey is one text for the spellings of a repository on a git host: https
// or ssh, any user name, the default port or none, with or without ".git" and
// a final "/". The path keeps its letter case. ok is false for an address in
// no form cg knows.
func remoteKey(raw string) (key string, ok bool) {
	if !isASCII(raw) {
		return "", false
	}
	var scheme, defaultPort, host, port, path string
	if m := httpsRe.FindStringSubmatch(raw); m != nil {
		scheme, defaultPort, host, port, path = "https", ":443", m[1], m[2], m[3]
	} else if m := sshRe.FindStringSubmatch(raw); m != nil {
		scheme, defaultPort, host, port, path = "ssh", ":22", m[1], m[2], m[3]
	} else if m := scpRe.FindStringSubmatch(raw); m != nil {
		host, path = m[1], m[2]
	} else {
		return "", false
	}
	// On a plain ssh server "~/b" depends on the user, and "host:/a/b" is
	// another place than "host:a/b": they count only as the text they are.
	if scheme != "https" && strings.HasPrefix(path, "~") {
		return "", false
	}
	path = strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git")
	for _, seg := range strings.Split(path, "/") {
		if seg == "" || seg == "." || seg == ".." { // "host:/a/b" has an empty one
			return "", false
		}
	}
	host = strings.ToLower(host)
	if port != "" && port != defaultPort {
		// Another server than the one behind the other form's port.
		host = scheme + "://" + host + port
	}
	return host + "/" + path, true
}

// localFolder returns the folder on this machine that raw names, read as git
// reads it: an absolute path, or a file:// address without a host or with
// localhost. A path that starts with two slashes or backslashes is a network
// share on Windows, so it isn't one. Neither is a path with "..", which can lead
// elsewhere through a link than its text says; install records an existing plain
// path without it.
func localFolder(raw string) (string, bool) {
	p := raw
	if rest, ok := strings.CutPrefix(raw, "file://"); ok {
		// git decodes %-escapes here, so "%2F" can add a leading slash.
		dec, err := url.PathUnescape(rest)
		if err != nil {
			return "", false
		}
		if len(dec) > len("localhost") && strings.EqualFold(dec[:len("localhost")], "localhost") && dec[len("localhost")] == '/' {
			dec = dec[len("localhost"):]
		}
		p = dec
		// On Windows a drive letter may follow the third slash.
		if runtime.GOOS == osWindows && len(p) > 1 && p[0] == '/' && hasDrive(p[1:]) {
			p = p[1:]
		}
	}
	if len(p) > 1 && isSlash(p[0]) && isSlash(p[1]) {
		return "", false
	}
	if strings.ContainsRune(p, 0) || !filepath.IsAbs(p) || hasDotDot(p) {
		return "", false
	}
	if runtime.GOOS == osWindows && !hasDrive(p) {
		return "", false // \??\UNC\… names a share too
	}
	return filepath.Clean(p), true
}

func hasDotDot(p string) bool {
	return slices.Contains(strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' }), "..")
}

// hasDrive reports whether a Windows path starts with a drive letter.
func hasDrive(p string) bool {
	v := filepath.VolumeName(p)
	return len(v) == 2 && v[1] == ':'
}

func isSlash(c byte) bool { return c == '/' || c == '\\' }

// sameFolder reports whether two absolute paths name one folder, through links
// and, where the file system ignores it, letter case.
func sameFolder(a, b string) bool {
	if a == b {
		return true
	}
	ia, erra := os.Stat(a)
	ib, errb := os.Stat(b)
	return erra == nil && errb == nil && os.SameFile(ia, ib)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

package gitx

import (
	"regexp"
	"strings"
	"unicode"
)

// One definition of a URL's scheme and authority (RFC 3986 sections 3.1 and
// 3.2), shared by credential redaction (RedactURL) and the check of a value
// cg will print (URLRedactable), so the two can never read a URL differently.
const (
	// urlScheme is a URL scheme: a letter, then letters, digits, '+', '.' or '-'.
	urlScheme = `[A-Za-z][A-Za-z0-9+.-]*`
	// authorityStop holds the characters that end a URL's authority, which
	// runs from "://" to the first of them. Its userinfo is the part before
	// the authority's last '@'.
	authorityStop = "/?#\t\n\f\r "
)

var (
	wholeSchemeRe = regexp.MustCompile(`^` + urlScheme + `$`)
	// transportRe matches git's remote-helper form, <transport>::<address>:
	// git reads the leading run of letters, digits, '+', '.' and '-' followed
	// by "::" as the name of a remote helper (a digit first, or an empty
	// name, included) and hands it the rest. A '+' first, which git doesn't
	// read as a helper, matches too: refusing more is safe.
	transportRe = regexp.MustCompile(`(?s)^([A-Za-z0-9+.-]*::)(.*)$`)
	// userinfoRe matches a scheme, "://" and the authority up to its last
	// '@', so a password that itself contains '@' is hidden whole.
	userinfoRe = regexp.MustCompile(`(` + urlScheme + `://)[^` + regexp.QuoteMeta(authorityStop) + `]+@`)
)

// RedactURL hides the userinfo of every URL in s, so a token embedded in a
// repo URL never reaches a terminal or an error message:
// scheme://user:secret@host becomes scheme://***@host.
func RedactURL(s string) string {
	return userinfoRe.ReplaceAllString(s, "${1}***@")
}

// URLRedactable reports whether RedactURL reads a value holding "://" as one
// URL from its start, so that any userinfo in it is hidden: the text before
// the first "://" is a whole scheme, and the authority after it ends at the
// first '/' or at the end, with no whitespace (any Unicode whitespace, which
// is stricter than authorityStop), '?' or '#' before. The authority may be
// empty only in a file:// URL: git and curl read "https:///user:tok@host"
// as userinfo before a host, which the redaction can't see. A value in
// git's <transport>::<address> form (TransportForm) reports false: the
// redaction reads userinfo only after "://". Any other value without "://"
// is not a URL and reports true.
func URLRedactable(v string) bool {
	if TransportForm(v) {
		return false
	}
	scheme, rest, ok := strings.Cut(v, "://")
	if !ok {
		return true
	}
	if !wholeSchemeRe.MatchString(scheme) {
		return false
	}
	authority, _, _ := strings.Cut(rest, "/")
	if authority == "" {
		return strings.EqualFold(scheme, "file")
	}
	return !strings.ContainsAny(authority, authorityStop) && strings.IndexFunc(authority, unicode.IsSpace) < 0
}

// TransportForm reports whether git may read v in its remote-helper form,
// <transport>::<address> (git-remote-helpers(7)): a run of letters, digits,
// '+', '.' and '-', possibly empty, directly followed by "::". Leading or
// trailing whitespace is ignored, so a value that differs only by it reads
// the same.
func TransportForm(v string) bool {
	return transportRe.MatchString(strings.TrimSpace(v))
}

// RedactRepo hides the credentials in one repo value cg prints. A URL has
// its userinfo hidden, as RedactURL does; a URL whose userinfo RedactURL
// can't find (URLRedactable is false) is hidden whole, as "***". In git's
// <transport>::<address> form (read as TransportForm reads it, ignoring
// surrounding whitespace) the transport is kept and the address is treated
// the same way, and an address without "://" has everything up to its last
// '@' hidden (transport::user:secret@host becomes transport::***@host): a
// helper reads its address its own way, so this may hide part of a path,
// never too little.
func RedactRepo(v string) string {
	prefix, addr := "", v
	if m := transportRe.FindStringSubmatch(strings.TrimSpace(v)); m != nil {
		prefix, addr = m[1], m[2]
	}
	if strings.Contains(addr, "://") {
		if !URLRedactable(addr) {
			return prefix + "***"
		}
		return prefix + RedactURL(addr)
	}
	if prefix != "" {
		if i := strings.LastIndex(addr, "@"); i >= 0 {
			addr = "***" + addr[i:]
		}
	}
	return prefix + addr
}

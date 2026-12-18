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
	// git reads the leading run of scheme characters followed by "::" as the
	// name of a remote helper and hands it the rest.
	transportRe = regexp.MustCompile(`^` + urlScheme + `::`)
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

// TransportForm reports whether git reads v in its remote-helper form,
// <transport>::<address> (git-remote-helpers(7)): a scheme, as RedactURL
// reads one, directly followed by "::". Leading or trailing whitespace is
// ignored, so a value that differs only by it reads the same.
func TransportForm(v string) bool {
	return transportRe.MatchString(strings.TrimSpace(v))
}

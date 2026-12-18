package gitx

import "testing"

// #412 V1, V3: a value holding "://" is accepted only when the redaction reads
// it as one URL from its start.
func TestURLRedactable(t *testing.T) {
	for v, want := range map[string]bool{
		// Refused: the text before the first "://" isn't a whole scheme.
		"://user:tok@host/r":           false,
		"1://user:tok@host/r":          false,
		"1http://user:tok@host/r":      false,
		"é://user:tok@host/r":          false,
		"http\u200b://user:tok@host/r": false,
		"http ://user:tok@host/r":      false,
		" https://user:tok@host/r":     false,
		"x https://user:tok@host/r":    false,
		"/srv/a://b":                   false,
		`C:\a://b`:                     false,
		// Refused: whitespace, '?' or '#' before the path.
		"https://host?user:tok@x/r":          false,
		"https://host#user:tok@x/r":          false,
		"https://user?x:tok@host/r":          false,
		"https://user:se cret@example.com/r": false,
		"https://user:se\u00a0cret@host/r":   false,
		"https://host?x":                     false,
		// Refused: no authority, other than in a file:// URL (#412 A1).
		"https:///user:tok@host/r": false,
		"https:///host/r":          false,
		"https://":                 false,
		"ssh:///r.git":             false,
		"FILE:///srv/share.git":    true,
		"file://":                  true,
		// Refused: git's <transport>::<address> form, whatever the address.
		"ext::user:tok@host/r":             false,
		"x::https://user:tok@host/r":       false,
		"git+ssh::user:tok@host/r":         false,
		" persistent-https::u:tok@host/r ": false,
		"C::r":                             false,
		"1x::user:tok@host/r":              false,
		"::user:tok@host/r":                false,
		// Accepted.
		"https://user:token@example.com/r.git": true,
		"https://user:p@ss@host/x":             true,
		"ssh://git@host:22/r.git":              true,
		"HTTPS://host/r.git":                   true,
		"git+ssh://git@host/r.git":             true,
		"https://host/r.git?x=1#y":             true,
		"https://example.com/my repo.git":      true,
		"https://host":                         true,
		"file:///Volumes/My Drive/s.git":       true,
		"/Users/me/My Drive/share.git":         true,
		`C:\Users\Jane Doe\share`:              true,
		"git@github.com:org/r.git":             true,
		"github-work:Org/Repo":                 true,
		"[::1]:r.git":                          true,
		"/srv/a::b":                            true,
		"host:a::b":                            true,
	} {
		if got := URLRedactable(v); got != want {
			t.Errorf("URLRedactable(%q) = %v, want %v", v, got, want)
		}
	}
}

// #412 R1: the redaction is unchanged.
func TestRedactURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://user:s3cr3t@host/x.git":              "https://***@host/x.git",
		"git clone https://tok@github.com/o/r failed": "git clone https://***@github.com/o/r failed",
		"https://user:p@ss@host/x":                    "https://***@host/x",
		"'https://a:b@h/r' and ssh://c@d/e":           "'https://***@h/r' and ssh://***@d/e",
		"git@github.com:org/repo.git":                 "git@github.com:org/repo.git",
		"/srv/share.git":                              "/srv/share.git",
		"https://host/r?x=a@b":                        "https://host/r?x=a@b",
	} {
		if got := RedactURL(in); got != want {
			t.Errorf("RedactURL(%q) = %q, want %q", in, got, want)
		}
	}
}

// git reads a leading scheme followed by "::" as a remote helper's
// name, with or without "://" in the address.
func TestTransportForm(t *testing.T) {
	for v, want := range map[string]bool{
		"ext::user:tok@host/r":       true,
		"x::https://user:tok@host/r": true,
		"codecommit::eu-west-1://r":  true,
		"git+ssh::u@h/r":             true,
		"  ext::u:tok@h":             true,
		"C::r":                       true,
		"x::u:tok@h/r\nz":            true,
		"https://user:tok@host/r":    false,
		"https://host/a::b":          false,
		"git@github.com:org/r.git":   false,
		"host:a::b":                  false,
		"[::1]:r.git":                false,
		"/srv/a::b":                  false,
		"1x::u:tok@h":                true,
		"::u:tok@h":                  true,
		`C:\Users\Jane Doe\share`:    false,
	} {
		if got := TransportForm(v); got != want {
			t.Errorf("TransportForm(%q) = %v, want %v", v, got, want)
		}
	}
}

// RedactRepo hides credentials in a URL and in the address of git's
// <transport>::<address> form, and hides whole a URL it can't read.
func TestRedactRepo(t *testing.T) {
	for in, want := range map[string]string{
		"https://user:s3cr3t@host/r.git": "https://***@host/r.git",
		"https:///user:s3cr3t@host/r":    "***",
		"https://host#user:s3cr3t@x/r":   "***",
		"https://host?user:s3cr3t@x/r":   "***",
		"x::user:s3cr3t@host/r":          "x::***@host/r",
		"x::s3cr3t@host":                 "x::***@host",
		"1x::u:p@s3cr3t@host/r":          "1x::***@host/r",
		"::u:s3cr3t@h":                   "::***@h",
		"x::https://u:s3cr3t@host/r":     "x::https://***@host/r",
		"x::https:///u:s3cr3t@host/r":    "x::***",
		"x::/srv/a@b/r":                  "x::***@b/r",
		"x::/srv/r":                      "x::/srv/r",
		"x::/a@b/u:s3cr3t@h/r":           "x::***@h/r",
		"x::user:to/k@h/r":               "x::***@h/r",
		" x::user:s3cr3t@h/r":            "x::***@h/r",
		"x::user:s3cr3t@h/r\n":           "x::***@h/r",
		"x::user:s3cr3t@h/r\nz":          "x::***@h/r\nz",
		"ext::ssh u:s3cr3t@h %S /r":      "ext::***@h %S /r",
		"git@github.com:org/r.git":       "git@github.com:org/r.git",
		"/srv/share.git":                 "/srv/share.git",
	} {
		if got := RedactRepo(in); got != want {
			t.Errorf("RedactRepo(%q) = %q, want %q", in, got, want)
		}
	}
}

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

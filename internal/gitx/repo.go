package gitx

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mnemcik/consigliere/internal/jsonx"
)

// Repo is a repository or registry location cg loaded: a git URL, an
// scp-like address, a local path, or a registry's index URL. It may hold
// credentials (https://user:token@host/r), so it never prints them: String,
// every fmt verb and MarshalJSON give the value with its credentials hidden
// (RedactRepo). The value itself is read only with Raw, where git or an HTTP
// request needs it, and written back to the file it came from only through
// ForStorage.
//
// The value sits behind a *string, so that where fmt can't call Format (a
// Repo in an unexported struct field, under any verb) it prints an address,
// never the value: fmt shows a pointer's target only for a struct, array,
// slice or map. reflect.DeepEqual still compares the values. A Repo isn't
// comparable with ==, which would compare the pointers; compare repos with Raw.
type Repo struct {
	_   [0]func()
	raw *string
	// store makes MarshalJSON write the raw value; only ForStorage sets it.
	store bool
}

// NewRepo wraps a repository or registry location.
func NewRepo(raw string) Repo { return Repo{raw: &raw} }

// Raw returns the value as written, credentials included. Use it only to hand
// the value to git or an HTTP request, or to compare or key on it; never print
// it, or put it into an error.
func (r Repo) Raw() string {
	if r.raw == nil {
		return ""
	}
	return *r.raw
}

// IsZero reports whether the value is empty.
func (r Repo) IsZero() bool { return r.Raw() == "" }

// String returns the value with its credentials hidden.
func (r Repo) String() string { return RedactRepo(r.Raw()) }

// GoString keeps %#v from printing the raw value.
func (r Repo) GoString() string { return fmt.Sprintf("%q", r.String()) }

// Format makes every fmt verb (%s, %v, %+v, %q, %x, …) print the value with
// its credentials hidden.
func (r Repo) Format(f fmt.State, verb rune) {
	if verb == 'v' && f.Flag('#') {
		_, _ = fmt.Fprint(f, r.GoString())
		return
	}
	_, _ = fmt.Fprintf(f, fmt.FormatString(f, verb), r.String())
}

// MarshalJSON writes the value with its credentials hidden, so --json output
// never carries them. A value from ForStorage writes the raw value.
func (r Repo) MarshalJSON() ([]byte, error) {
	if r.store {
		return json.Marshal(r.Raw())
	}
	return json.Marshal(r.String())
}

// UnmarshalJSON reads the raw value.
func (r *Repo) UnmarshalJSON(b []byte) error {
	var s string
	if err := jsonx.Unmarshal(b, &s); err != nil {
		return err
	}
	*r = NewRepo(s)
	return nil
}

// ForStorage returns a copy whose MarshalJSON writes the raw value, for
// writing the value back to the configuration file it was read from. Never
// marshal such a copy for output.
func (r Repo) ForStorage() Repo { return Repo{raw: r.raw, store: true} }

// RedactIn returns s with every occurrence of the raw value, and every URL
// userinfo, hidden: for text that may quote the value, such as git's error
// output or a command line.
func (r Repo) RedactIn(s string) string {
	if raw := r.Raw(); raw != "" {
		s = strings.ReplaceAll(s, raw, r.String())
		t := strings.TrimSpace(raw)
		if t != "" && t != raw {
			s = strings.ReplaceAll(s, t, r.String())
		}
		// A remote helper is handed the address alone, and may quote it. A
		// short address of letters and digits only (no room for userinfo)
		// is replaced only where it stands alone, so letters inside other
		// words of the message stay; every other address is replaced
		// wherever it occurs, glued to an ANSI colour code or a %-escape
		// included.
		if m := transportRe.FindStringSubmatch(t); len(m) == 3 && m[2] != "" {
			if plainShortAddress(m[2]) {
				s = replaceStandalone(s, m[2], "***")
			} else {
				s = strings.ReplaceAll(s, m[2], "***")
			}
		}
	}
	return RedactURL(s)
}

// shortAddress is the length below which a remote helper's address of
// letters and digits only is replaced only where it stands alone (see
// RedactIn).
const shortAddress = 8

// plainShortAddress reports whether a helper's address is short and made of
// letters and digits only, so it can't carry userinfo.
func plainShortAddress(a string) bool {
	if len(a) >= shortAddress {
		return false
	}
	for _, r := range a {
		if !isWordRune(r) {
			return false
		}
	}
	return true
}

// replaceStandalone replaces each occurrence of w in s that doesn't continue a
// word: where w starts (ends) with a letter or digit, the character before
// (after) it must not be one. A short address then stays hidden where it is
// quoted, without letters being replaced inside other words.
func replaceStandalone(s, w, repl string) string {
	first, _ := utf8.DecodeRuneInString(w)
	last, _ := utf8.DecodeLastRuneInString(w)
	var b strings.Builder
	done := 0 // s[:done] is written to b
	for from := 0; ; {
		k := strings.Index(s[from:], w)
		if k < 0 {
			b.WriteString(s[done:])
			return b.String()
		}
		i, end := from+k, from+k+len(w)
		before, _ := utf8.DecodeLastRuneInString(s[:i])
		after, _ := utf8.DecodeRuneInString(s[end:])
		if (i > 0 && isWordRune(first) && isWordRune(before)) ||
			(end < len(s) && isWordRune(last) && isWordRune(after)) {
			from = i + 1
			continue
		}
		b.WriteString(s[done:i])
		b.WriteString(repl)
		done, from = end, end
	}
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// RedactErr returns err with its message passed through RedactIn, for an error
// from git or an HTTP request that may quote the value. errors.Is and
// errors.As still see err; nil stays nil.
func (r Repo) RedactErr(err error) error {
	if err == nil {
		return nil
	}
	return &redactedError{msg: r.RedactIn(err.Error()), err: err}
}

type redactedError struct {
	msg string
	err error
}

func (e *redactedError) Error() string { return e.msg }

// Unwrap lets errors.Is and errors.As match the wrapped error. Its message is
// not redacted: print the redacted error, not what it wraps.
func (e *redactedError) Unwrap() error { return e.err }

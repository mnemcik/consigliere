package gitx

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Repo is a repository or registry location cg loaded: a git URL, an
// scp-like address, a local path, or a registry's index URL. It may hold
// credentials (https://user:token@host/r), so it never prints them: String,
// every fmt verb and MarshalJSON give the value with its credentials hidden
// (RedactRepo). The value itself is read only with Raw, where git or an HTTP
// request needs it, and written back to the file it came from only through
// ForStorage.
type Repo struct {
	raw string
	// store makes MarshalJSON write the raw value; only ForStorage sets it.
	store bool
}

// NewRepo wraps a repository or registry location.
func NewRepo(raw string) Repo { return Repo{raw: raw} }

// Raw returns the value as written, credentials included. Use it only to hand
// the value to git or an HTTP request, or to compare or key on it; never print
// it, or put it into an error.
func (r Repo) Raw() string { return r.raw }

// IsZero reports whether the value is empty.
func (r Repo) IsZero() bool { return r.raw == "" }

// String returns the value with its credentials hidden.
func (r Repo) String() string { return RedactRepo(r.raw) }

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
		return json.Marshal(r.raw)
	}
	return json.Marshal(r.String())
}

// UnmarshalJSON reads the raw value.
func (r *Repo) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	*r = Repo{raw: s}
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
	if r.raw != "" {
		s = strings.ReplaceAll(s, r.raw, r.String())
		if t := strings.TrimSpace(r.raw); t != "" && t != r.raw {
			s = strings.ReplaceAll(s, t, r.String())
		}
	}
	return RedactURL(s)
}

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

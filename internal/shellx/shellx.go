// Package shellx holds the small, best-effort shell-text helpers the hooks
// share when they read a Bash command line.
package shellx

import "strings"

// Words splits s into words on spaces and tabs, removing single and double
// quotes (best effort: no escapes, expansions or globbing).
func Words(s string) []string {
	var out []string
	var b strings.Builder
	in := false
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				b.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, in = r, true
		case r == ' ' || r == '\t':
			if in {
				out = append(out, b.String())
				b.Reset()
				in = false
			}
		default:
			b.WriteRune(r)
			in = true
		}
	}
	if in {
		out = append(out, b.String())
	}
	return out
}

// JoinContinuations joins the lines a backslash-newline continues, as the
// shell reads them, so a command split across lines is matched whole.
func JoinContinuations(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\\\r\n", " "), "\\\n", " ")
}

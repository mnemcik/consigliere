// Package shellx holds the small, best-effort shell-text helpers the hooks
// share when they read a Bash command line.
package shellx

import "strings"

// Words splits s into words on spaces, tabs and line breaks, removing single
// and double quotes; outside quotes a backslash before a space or tab keeps
// it in the word (`my\ dir`). Best effort: no other escapes (a Windows path
// keeps its backslashes), expansions or globbing.
func Words(s string) []string {
	out, _ := WordsQuoted(s)
	return out
}

// WordsQuoted is Words that also reports, for each word, whether any of it
// was quoted, so a caller can tell a quoted `>` from a redirection.
func WordsQuoted(s string) (out []string, quoted []bool) {
	var b strings.Builder
	in, q := false, false
	var quote rune
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote == 0 && r == '\\' && i+1 < len(rs) && (rs[i+1] == ' ' || rs[i+1] == '\t'):
			b.WriteRune(rs[i+1])
			in = true
			i++
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				b.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote, in, q = r, true, true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if in {
				out, quoted = append(out, b.String()), append(quoted, q)
				b.Reset()
				in, q = false, false
			}
		default:
			b.WriteRune(r)
			in = true
		}
	}
	if in {
		out, quoted = append(out, b.String()), append(quoted, q)
	}
	return out, quoted
}

// JoinContinuations joins the lines a backslash-newline continues, as the
// shell reads them, so a command split across lines is matched whole.
func JoinContinuations(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\\\r\n", " "), "\\\n", " ")
}

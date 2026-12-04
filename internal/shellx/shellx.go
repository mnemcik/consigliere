// Package shellx holds the small, best-effort shell-text helpers the hooks
// share when they read a Bash command line.
package shellx

import "strings"

// Words splits s into words on spaces, tabs and line breaks, removing single
// and double quotes; outside quotes a backslash before a space or tab keeps
// it in the word (`my\ dir`), as before a `<` or `>` (`a\>b`). Best effort: no other escapes (a Windows path
// keeps its backslashes), expansions or globbing.
func Words(s string) []string {
	out, _ := WordsOps(s)
	return out
}

// WordsOps is Words that also reports, for each word, the byte index in it of
// its first `<` or `>` outside quotes, or -1: a caller can tell a redirection
// (`2>"e.log"`, `"x">/dev/null`) from a quoted `>` in a name (`"a>b"`).
func WordsOps(s string) (out []string, ops []int) {
	var b strings.Builder
	in, op := false, -1
	var quote rune
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote == 0 && r == '\\' && i+1 < len(rs) && strings.ContainsRune(" \t<>", rs[i+1]):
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
			quote, in = r, true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if in {
				out, ops = append(out, b.String()), append(ops, op)
				b.Reset()
				in, op = false, -1
			}
		default:
			if (r == '<' || r == '>') && op < 0 {
				op = b.Len()
			}
			b.WriteRune(r)
			in = true
		}
	}
	if in {
		out, ops = append(out, b.String()), append(ops, op)
	}
	return out, ops
}

// JoinContinuations joins the lines a backslash-newline continues, as the
// shell reads them, so a command split across lines is matched whole.
func JoinContinuations(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\\\r\n", " "), "\\\n", " ")
}

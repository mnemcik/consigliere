// Package shellx holds the small, best-effort shell-text helpers the hooks
// share when they read a Bash command line.
package shellx

import "strings"

// Words splits s into words on spaces, tabs and line breaks, removing single
// and double quotes; outside quotes a backslash before a space or tab keeps
// it in the word (`my\ dir`), as before a `<`, `>`, `;`, `&`, `|`, `(`, `)`,
// `{`, `}`, `#`, `*`, `?`, `[`, `]`, a backtick or a quote (`a\>b`, `R\&D`, `it\'s`); inside double quotes `\"` and `\\`
// are one quote and one backslash. Best effort: no other escapes (a Windows
// path keeps its backslashes, except before one of those characters, as in
// `C:\repos\[x]`), expansions or globbing.
func Words(s string) []string {
	out, _ := WordsMask(s)
	return out
}

// WordsMask is Words that also reports, for each word, which of its bytes
// were quoted (inside quotes, or after a backslash): a caller can tell a
// redirection (`2>"e.log"`, `"x">/dev/null`) from a quoted `>` in a name
// (`"a>b"`) or a quoted fd-like prefix (`"2">x`). Outside quotes `\\` is kept
// as a pair (the shell reads one backslash; kept for Windows paths), so it
// escapes nothing after it.
func WordsMask(s string) (out []string, masks [][]bool) {
	var b strings.Builder
	var m []bool
	in := false
	var quote rune
	write := func(r rune, q bool) {
		n := b.Len()
		b.WriteRune(r)
		for range b.Len() - n {
			m = append(m, q)
		}
		in = true
	}
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote == 0 && r == '\\' && i+1 < len(rs) && rs[i+1] == '\\':
			write(r, false)
			write(r, false)
			i++
		case quote == 0 && r == '\\' && i+1 < len(rs) && strings.ContainsRune(" \t<>'\";&|()#{}`*?[]", rs[i+1]):
			write(rs[i+1], true)
			i++
		case quote == '"' && r == '\\' && i+1 < len(rs) && (rs[i+1] == '"' || rs[i+1] == '\\'):
			write(rs[i+1], true)
			i++
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				write(r, true)
			}
		case r == '"' || r == '\'':
			quote, in = r, true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if in {
				out, masks = append(out, b.String()), append(masks, m)
				b.Reset()
				m, in = nil, false
			}
		default:
			write(r, false)
		}
	}
	if in {
		out, masks = append(out, b.String()), append(masks, m)
	}
	return out, masks
}

// TrimRightUnquoted trims from the end of w the bytes in cutset that its
// mask m (from WordsMask) marks unquoted, so a quoted or escaped `)` of a
// name stays (`cd "r (f)"`, `cd x\}`).
func TrimRightUnquoted(w string, m []bool, cutset string) string {
	n := len(w)
	for n > 0 && n <= len(m) && !m[n-1] && strings.IndexByte(cutset, w[n-1]) >= 0 {
		n--
	}
	return w[:n]
}

// JoinContinuations joins the lines a backslash-newline continues, as the
// shell reads them, so a command split across lines is matched whole.
func JoinContinuations(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "\\\r\n", " "), "\\\n", " ")
}

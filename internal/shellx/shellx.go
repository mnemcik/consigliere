// Package shellx holds the small, best-effort shell-text helpers the hooks
// share when they read a Bash command line.
package shellx

import "regexp"

// MaskQuoted returns s with every byte inside single or double quotes (the
// quotes themselves kept) replaced by '_', so it has the same length and byte
// offsets as s. Outside single quotes a backslash escapes the next byte, as
// in sh. An unterminated quote masks to the end.
func MaskQuoted(s string) string {
	b := []byte(s)
	var quote byte
	for i := 0; i < len(b); i++ {
		c := b[i]
		switch {
		case quote == 0 && c == '\\':
			i++ // the escaped byte stays as it is
		case quote == 0 && (c == '\'' || c == '"'):
			quote = c
		case quote != 0 && c == quote:
			quote = 0
		case quote == '"' && c == '\\' && i+1 < len(b):
			b[i], b[i+1] = '_', '_'
			i++
		case quote != 0:
			b[i] = '_'
		}
	}
	return string(b)
}

// Split splits s at the matches of sep found outside quotes, like
// sep.Split(s, -1) but never inside a quoted string.
func Split(s string, sep *regexp.Regexp) []string {
	locs := sep.FindAllStringIndex(MaskQuoted(s), -1)
	out := make([]string, 0, len(locs)+1)
	start := 0
	for _, l := range locs {
		out = append(out, s[start:l[0]])
		start = l[1]
	}
	return append(out, s[start:])
}

package namecheck

import (
	"html"
	"net/url"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

// text is a piece of a file as cg reads it, for example with its percent
// escapes decoded, together with where in the file each of its bytes is.
type text struct {
	s    string
	base int     // where s starts, when at is nil
	at   []place // of each byte of s, when it was decoded
	lost bool    // where s is in the file isn't known
}

// place is the part of the file that one decoded byte stands for.
type place struct{ from, to int }

func (t text) slice(i, j int) text {
	out := text{s: t.s[i:j], base: t.base + i, lost: t.lost}
	if t.at != nil {
		out.at = t.at[i:j]
	}
	return out
}

// span is the part of the file t stands for. ok is false when that isn't known
// or isn't one piece.
func (t text) span() (start, end int, ok bool) {
	switch {
	case t.lost || t.s == "":
		return 0, 0, false
	case t.at == nil:
		return t.base, t.base + len(t.s), true
	}
	for i := 1; i < len(t.at); i++ {
		if t.at[i].from != t.at[i-1].to && t.at[i].from != t.at[i-1].from {
			return 0, 0, false
		}
	}
	return t.at[0].from, t.at[len(t.at)-1].to, true
}

func (t text) trimLeft(cutset string) text {
	return t.slice(len(t.s)-len(strings.TrimLeft(t.s, cutset)), len(t.s))
}

func (t text) trim(cutset string) text {
	t = t.trimLeft(cutset)
	return t.slice(0, len(strings.TrimRight(t.s, cutset)))
}

func (t text) trimSpace() text {
	left := strings.TrimLeftFunc(t.s, unicode.IsSpace)
	t = t.slice(len(t.s)-len(left), len(t.s))
	return t.slice(0, len(strings.TrimRightFunc(t.s, unicode.IsSpace)))
}

// unquote removes the spaces and backticks around a value.
func (t text) unquote() text {
	return t.trimSpace().trim("`").trimSpace()
}

// split is strings.Split.
func (t text) split(sep string) []text {
	out := make([]text, 0, strings.Count(t.s, sep)+1)
	at := 0
	for {
		i := strings.Index(t.s[at:], sep)
		if i < 0 {
			return append(out, t.slice(at, len(t.s)))
		}
		out = append(out, t.slice(at, at+i))
		at += i + len(sep)
	}
}

// decoder builds a decoded text from src.
type decoder struct {
	src text
	b   strings.Builder
	out text
}

// put adds s, which stands for src's bytes i to j.
func (d *decoder) put(s string, i, j int) {
	p := place{d.src.base + i, d.src.base + j}
	if d.src.at != nil {
		p = place{d.src.at[i].from, d.src.at[j-1].to}
	}
	for range len(s) {
		d.out.at = append(d.out.at, p)
	}
	d.b.WriteString(s)
}

func (d *decoder) text() text {
	d.out.s, d.out.lost = d.b.String(), d.src.lost
	if d.out.at == nil {
		d.out.base = d.src.base
	}
	return d.out
}

// unescape removes the backslash before each punctuation character, as
// Markdown reads it.
func (t text) unescape() text {
	if !escapeRe.MatchString(t.s) {
		return t
	}
	d := decoder{src: t}
	for i := 0; i < len(t.s); i++ {
		if t.s[i] == '\\' && i+1 < len(t.s) && isPunct(t.s[i+1]) {
			d.put(t.s[i+1:i+2], i, i+2)
			i++
			continue
		}
		d.put(t.s[i:i+1], i, i+1)
	}
	return d.text()
}

func isPunct(c byte) bool {
	return c >= '!' && c <= '/' || c >= ':' && c <= '@' || c >= '[' && c <= '`' || c >= '{' && c <= '~'
}

// spellings returns t as it is and, when that differs, percent-decoded. Each
// part of the path is decoded on its own, so a "%" that stands for itself in
// one doesn't keep the others from being read.
func (t text) spellings() []text {
	if !strings.Contains(t.s, "%") {
		return []text{t}
	}
	d := decoder{src: t}
	at := 0
	for n, part := range strings.Split(t.s, "/") {
		if n > 0 {
			d.put("/", at-1, at)
		}
		_, err := url.PathUnescape(part)
		for i := 0; i < len(part); i++ {
			if c, ok := percent(part[i:]); ok && err == nil {
				d.put(string([]byte{c}), at+i, at+i+3)
				i += 2
				continue
			}
			d.put(part[i:i+1], at+i, at+i+1)
		}
		at += len(part) + 1
	}
	if dec := d.text(); dec.s != t.s {
		return []text{t, dec}
	}
	return []text{t}
}

// percent returns the byte that a percent escape at the start of s stands for.
func percent(s string) (byte, bool) {
	if len(s) < 3 || s[0] != '%' {
		return 0, false
	}
	hi, ok1 := unhex(s[1])
	lo, ok2 := unhex(s[2])
	return hi<<4 | lo, ok1 && ok2
}

func unhex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// withoutComments removes the HTML comments from a line.
func (t text) withoutComments() text {
	locs := commentRe.FindAllStringIndex(t.s, -1)
	if locs == nil {
		return t
	}
	d := decoder{src: t}
	at := 0
	for _, loc := range append(locs, []int{len(t.s), len(t.s)}) {
		for ; at < loc[0]; at++ {
			d.put(t.s[at:at+1], at, at+1)
		}
		at = loc[1]
	}
	return d.text()
}

const blanks = " \t\r\n"

// scalar returns the value yaml read for a node whose text starts raw, with
// the place of each byte. When the two can't be matched, the place is lost.
func scalar(raw text, v *yaml.Node) text {
	lost := text{s: v.Value, lost: true}
	i := 0
	skip := func() {
		for i < len(raw.s) && strings.IndexByte(blanks, raw.s[i]) >= 0 {
			i++
		}
	}
	for skip(); i < len(raw.s) && (raw.s[i] == '&' || raw.s[i] == '!'); skip() { // an anchor or a tag
		for i < len(raw.s) && strings.IndexByte(blanks, raw.s[i]) < 0 {
			i++
		}
	}
	quote := byte(0)
	switch {
	case v.Style&yaml.DoubleQuotedStyle != 0:
		quote = '"'
	case v.Style&yaml.SingleQuotedStyle != 0:
		quote = '\''
	case v.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0:
		nl := strings.IndexByte(raw.s[i:], '\n')
		if nl < 0 {
			return lost
		}
		i += nl
		skip()
	}
	if quote != 0 {
		if i >= len(raw.s) || raw.s[i] != quote {
			return lost
		}
		i++
	}
	d := decoder{src: raw}
	val := v.Value
	for j := 0; j < len(val); {
		if i >= len(raw.s) {
			return lost
		}
		if strings.IndexByte(blanks, raw.s[i]) >= 0 {
			// A line break in the file is a space or line breaks in the value;
			// blanks inside a line are the same in both.
			start, n := i, j
			skip()
			if strings.Contains(raw.s[start:i], "\n") {
				for n < len(val) && strings.IndexByte(blanks, val[n]) >= 0 {
					n++
				}
			} else if n += i - start; !strings.HasPrefix(val[j:], raw.s[start:i]) {
				return lost
			}
			d.put(val[j:n], start, i)
			j = n
			continue
		}
		dec, n := raw.s[i:i+1], 1
		switch {
		case quote == '"' && raw.s[i] == '\\':
			if dec, n = yamlEscape(raw.s[i:]); n == 0 {
				return lost
			}
		case quote == '\'' && strings.HasPrefix(raw.s[i:], "''"):
			n = 2
		}
		if !strings.HasPrefix(val[j:], dec) {
			return lost
		}
		if dec != "" {
			d.put(dec, i, i+n)
		}
		i, j = i+n, j+len(dec)
	}
	return d.text()
}

// yamlEscape decodes the escape sequence s starts with in a double-quoted YAML
// scalar, and returns its length, 0 when it isn't one that is read here.
func yamlEscape(s string) (dec string, n int) {
	if len(s) < 2 {
		return "", 0
	}
	digits := map[byte]int{'x': 2, 'u': 4, 'U': 8}[s[1]]
	if digits > 0 {
		if len(s) < 2+digits {
			return "", 0
		}
		r := rune(0)
		for _, c := range []byte(s[2 : 2+digits]) {
			h, ok := unhex(c)
			if !ok {
				return "", 0
			}
			r = r<<4 | rune(h)
		}
		return string(r), 2 + digits
	}
	switch s[1] {
	case '"', '\\', '/', ' ', '\t':
		return s[1:2], 2
	case 't':
		return "\t", 2
	case '\r', '\n': // the line goes on without a space
		rest := strings.TrimLeft(s[1:], blanks)
		return "", len(s) - len(rest)
	}
	return "", 0
}

// htmlDecoded returns s with its HTML entities decoded.
func htmlDecoded(s string) string { return html.UnescapeString(s) }

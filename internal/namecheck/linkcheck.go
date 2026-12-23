package namecheck

import (
	"path"
	"regexp"
	"sort"
	"strings"
)

// Link is a link in a Markdown file. Links finds more of them than uses are
// looked for in: also those whose target is on the next line or has HTML
// entities, so that a rename that would break one is noticed.
type Link struct {
	Line int
	At   int    // where its target starts in the file
	Text string // the target as it is written
	wiki bool
}

// maxTarget bounds how far the end of a link's target is looked for.
const maxTarget = 4096

// Links returns the links of a Markdown file.
func Links(data []byte) []Link {
	s := newScan(nil, "", data)
	var out []Link
	add := func(n int, t text, wiki bool) {
		if t.s = strings.TrimRight(t.s, blanks); t.s != "" {
			out = append(out, Link{Line: n + 1, At: t.base, Text: t.s, wiki: wiki})
		}
	}
	for n := range s.lines {
		line := s.line(n)
		parts := line.split("](")
		for i, rest := range parts[1:] {
			t := rest.slice(0, len(inlineTarget(rest.s)))
			if t.s == "" && i == len(parts)-2 { // it can go on in the next line
				t = s.paragraph(rest.base - s.skip)
				t = t.slice(0, len(inlineTarget(t.s)))
			}
			add(n, t, false)
		}
		if m := refDefRe.FindStringSubmatchIndex(line.s); m != nil {
			add(n, line.slice(m[2], m[3]), false)
		} else if strings.HasSuffix(strings.TrimRight(line.s, " \t"), "]:") && n+1 < len(s.lines) {
			add(n, s.line(n+1).trimLeft(" \t"), false)
		}
		for _, m := range wikiRe.FindAllStringSubmatchIndex(line.s, -1) {
			add(n, line.slice(m[2], m[3]), true)
		}
	}
	s.htmlTargets(func(t text, n int) { add(n, t, false) })
	return out
}

// htmlValueRe is the value of an attribute, from its =.
var htmlValueRe = regexp.MustCompile(
	// A quoted value can go on over lines, in a block quote with its marks at
	// their start, but not over an empty one: that is a quote without its end.
	`^=\s*(?:\n[ \t>]*)?(?:"((?:[^"<>\n]|\n[ \t\r>]*[^"<>\s])*(?:\n[ \t\r>]*)?)"|'((?:[^'<>\n]|\n[ \t\r>]*[^'<>\s])*(?:\n[ \t\r>]*)?)'|([^\s"'<>=` + "`" + `]+))`)

// htmlLinkAttr returns the attribute whose name ends s, before blanks and marks of
// a block quote, when it is one that has a link.
func htmlLinkAttr(s string) string {
	s = strings.TrimRight(s, blanks+">")
	i := len(s)
	for i > 0 && 'a' <= s[i-1]|0x20 && s[i-1]|0x20 <= 'z' {
		i--
	}
	if i > 0 && !strings.ContainsRune(blanks+"\"'>", rune(s[i-1])) {
		return ""
	}
	switch name := strings.ToLower(s[i:]); name {
	case "src", "href", "poster", "data", "srcset":
		return name
	}
	return ""
}

// htmlTargets calls fn with the link targets in the attributes of HTML tags, and
// the line (from 0) each is on.
func (s *scan) htmlTargets(fn func(t text, n int)) {
	// Only what is before a = is looked at: a pattern for the whole attribute
	// would be tried at every blank of the file.
	last := 0 // where the = or the value before ends, its last character included
	for at := 0; ; {
		i := strings.IndexByte(s.data[at:], '=')
		if i < 0 {
			return
		}
		at += i
		name := htmlLinkAttr(s.data[last:at])
		last = at
		var m []int
		if name != "" {
			m = htmlValueRe.FindStringSubmatchIndex(s.data[at:])
		}
		if m == nil {
			at++
			continue
		}
		var v text
		for i := 2; i < len(m); i += 2 {
			if m[i] >= 0 {
				v = text{s: s.data[at+m[i] : at+m[i+1]], base: s.skip + at + m[i]}
			}
		}
		at += m[1]
		last = at - 1
		found := func(t text) { fn(t, sort.SearchInts(s.start, t.base-s.skip+1)-1) }
		if name != "srcset" {
			found(v.trim(blanks + ">"))
			continue
		}
		// Each target ends at a blank, and a comma in it is part of it. Then
		// comes its size, up to a comma.
		for v = v.trimLeft(blanks + ",>"); v.s != ""; v = v.trimLeft(blanks + ",>") {
			end := strings.IndexAny(v.s, blanks)
			if end < 0 {
				end = len(v.s)
			}
			one := v.slice(0, end)
			v = v.slice(end, len(v.s))
			if t := strings.TrimRight(one.s, ","); t != one.s {
				one = one.slice(0, len(t))
			} else if i := strings.IndexByte(v.s, ','); i >= 0 {
				v = v.slice(i, len(v.s))
			} else {
				v = v.slice(len(v.s), len(v.s))
			}
			found(one)
		}
	}
}

// paragraph is the text from at to the next empty line or link.
func (s *scan) paragraph(at int) text {
	rest := s.data[at:min(len(s.data), at+maxTarget)]
	for _, end := range []string{"\n\n", "\n\r\n", "]("} {
		if i := strings.Index(rest, end); i >= 0 {
			rest = rest[:i]
		}
	}
	return text{s: rest, base: s.skip + at}
}

// Works reports whether the link, in the file rel, leads to something in the
// workspace: exists says whether a path is there, and notes has its Markdown
// files as in Scanner.Markdown.
func (l *Link) Works(rel string, exists func(string) bool, notes map[string][]string) bool {
	var dir []string
	if d := path.Dir(rel); d != "." {
		dir = strings.Split(d, "/")
	}
	if l.wiki {
		return wikiWorks(dir, l.Text, exists, notes)
	}
	readings := []string{l.Text}
	if dec := htmlDecoded(l.Text); dec != l.Text {
		readings = append(readings, dec)
	}
	for _, r := range readings {
		for _, d := range destinations(text{s: r}) {
			if up, own, ok := walkDest(dir, d); ok && exists(joined(dir[:up], own)) {
				return true
			}
		}
	}
	return false
}

func wikiWorks(dir []string, target string, exists func(string) bool, notes map[string][]string) bool {
	t := wikiTarget(text{s: target})
	if t.s == "" {
		return false
	}
	for _, t := range t.spellings() {
		if !strings.Contains(t.s, "/") {
			if len(notes[NoteKey(t.s+mdExt)]) == 1 || strings.HasSuffix(t.s, mdExt) && len(notes[NoteKey(t.s)]) == 1 {
				return true
			}
			continue
		}
		if !strings.HasPrefix(t.s, "./") && !strings.HasPrefix(t.s, "../") {
			dir = nil
		}
		if up, own, ok := walkDest(dir, t); ok {
			if p := joined(dir[:up], own); exists(p) || exists(p+mdExt) {
				return true
			}
		}
	}
	return false
}

func joined(dir []string, own []text) string {
	parts := append([]string(nil), dir...)
	for _, o := range own {
		parts = append(parts, o.s)
	}
	return strings.Join(parts, "/")
}

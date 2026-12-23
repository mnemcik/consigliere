package namecheck

import (
	"bytes"
	"io"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Scanner finds and rewrites the uses of renamed items in the files of one
// commit or checkout: the forms that Find lists, and also the Areas column of
// the ideas backlog, wiki links, and paths written out in Markdown.
type Scanner struct {
	// Names gives the new name of each renamed item by its old one.
	Names map[Kind]map[string]string
	// Entries are the entries of the projects and areas folders. A path that
	// goes on with one of these names means that one.
	Entries map[Kind][]string
	// Markdown lists the Markdown files of the workspace by NoteKey.
	Markdown map[string][]string
	// Indexes are the index paths, as IndexPaths returns them.
	Indexes map[string]string
	// ParseIndex reads the rows of a project index.
	ParseIndex func(io.Reader) ([]IndexRow, error)

	tries map[Kind]*trie
}

// Use is a place in a file that has an old name.
type Use struct {
	Kind       Kind
	Name       string // the old name
	Line       int    // from 1
	Start, End int    // the bytes of the file that spell it

	plain bool // it is a YAML value without quotes
}

const (
	ideasDir          = "ideas"
	defaultIdeasIndex = "ideas/BACKLOG.md"
)

// NoteKey is the key of a Markdown file in Scanner.Markdown: its file name,
// with upper and lower case taken as the same.
func NoteKey(file string) string { return foldKey(file[strings.LastIndex(file, "/")+1:]) }

// IsMarkdown reports whether uses are looked for in the file, as Markdown.
func IsMarkdown(rel string) bool {
	i := strings.LastIndex(rel, ".")
	return i >= 0 && strings.EqualFold(rel[i:], mdExt)
}

// ConfigFile is the only file that isn't Markdown whose uses are rewritten,
// apart from an index configured under another name.
const ConfigFile = configFile

// MaxFileBytes is the size of the largest file that is searched and rewritten.
const MaxFileBytes = maxFileBytes

// IndexPaths returns the paths of the projects, areas and ideas indexes: the
// configured ones, or cg's defaults.
func IndexPaths(configured map[string]string) map[string]string {
	out := map[string]string{Project.dir(): defaultProjectsIndex, Area.dir(): defaultAreasIndex, ideasDir: defaultIdeasIndex}
	for key := range out {
		if p := configured[key]; p != "" {
			out[key] = cleanRel(p)
		}
	}
	return out
}

// Reads reports whether Uses can find anything in the file.
func (sc *Scanner) Reads(rel string) bool {
	if IsMarkdown(rel) || rel == configFile {
		return true
	}
	for _, p := range sc.Indexes {
		if rel == p {
			return true
		}
	}
	return false
}

// Uses returns the places in the file rel that have an old name, in order and
// without overlaps.
func (sc *Scanner) Uses(rel string, data []byte) []Use {
	s := newScan(nil, rel, data)
	s.sc = sc
	if rel == configFile {
		_ = s.shareKeys(data) // one that can't be parsed has no keys to change
		return s.sorted()
	}
	if rel == sc.Indexes[Project.dir()] && sc.ParseIndex != nil {
		rows, _ := sc.ParseIndex(bytes.NewReader(data)) // the rows before an error count
		s.indexRows(rows)
	}
	if rel == sc.Indexes[Area.dir()] {
		s.areaTable()
	}
	if rel == sc.Indexes[ideasDir] {
		s.areasColumn()
	}
	_ = s.areasField() // what isn't read stays, and is reported as left
	s.links()
	s.wikiLinks()
	s.written()
	return s.sorted()
}

// Rewrite puts the new names into the file, and returns the uses it replaced.
func (sc *Scanner) Rewrite(rel string, data []byte) ([]byte, []Use) {
	uses := sc.Uses(rel, data)
	if len(uses) == 0 {
		return data, nil
	}
	var out bytes.Buffer
	at := 0
	for i := range uses {
		u := &uses[i]
		out.Write(data[at:u.Start])
		out.WriteString(sc.spelled(u))
		at = u.End
	}
	out.Write(data[at:])
	return out.Bytes(), uses
}

// spelled is the new name as it is written in place of u. A name needs no
// escapes in Markdown, a URL, JSON or YAML; only YAML can read one without
// quotes as something other than text, such as a number.
func (sc *Scanner) spelled(u *Use) string {
	name := sc.Names[u.Kind][u.Name]
	if u.plain {
		var v yaml.Node
		if yaml.Unmarshal([]byte(name), &v) != nil || len(v.Content) != 1 || v.Content[0].Tag != "!!str" {
			return `"` + name + `"`
		}
	}
	return name
}

// Shift returns where the byte at is after Rewrite replaced uses.
func (sc *Scanner) Shift(uses []Use, at int) int {
	out := at
	for i := range uses {
		if uses[i].Start >= at {
			break
		}
		out += len(sc.spelled(&uses[i])) - (uses[i].End - uses[i].Start)
	}
	return out
}

// use notes a use in a file that Uses reads.
func (s *scan) use(k Kind, name text, n int) {
	if _, ok := s.sc.Names[k][name.s]; !ok {
		return
	}
	if start, end, ok := name.span(); ok {
		s.uses = append(s.uses, Use{Kind: k, Name: name.s, Line: n + 1, Start: start, End: end})
	}
}

// plain marks the use t when it is the whole of a YAML value without quotes.
func (s *scan) plain(v *yaml.Node, t text) {
	start, end, ok := t.span()
	if s.sc == nil || v.Style != 0 || t.s != v.Value || !ok {
		return
	}
	// It is the last one added, if the value has an old name.
	if i := len(s.uses) - 1; i >= 0 && s.uses[i].Start == start && s.uses[i].End == end {
		s.uses[i].plain = true
	}
}

// sorted returns the uses in order. Of two that overlap, the longer counts: it
// is the longer name that fits.
func (s *scan) sorted() []Use {
	sort.SliceStable(s.uses, func(i, j int) bool {
		a, b := &s.uses[i], &s.uses[j]
		switch {
		case a.Start != b.Start:
			return a.Start < b.Start
		case a.End != b.End:
			return a.End > b.End
		}
		return a.plain && !b.plain
	})
	out := s.uses[:0]
	end := 0
	for _, u := range s.uses {
		if u.Start >= end {
			out = append(out, u)
			end = u.End
		}
	}
	return out
}

// areasColumn notes the areas in the Areas column of each table.
func (s *scan) areasColumn() {
	inTable, col := false, -1
	for n := range s.lines {
		line := s.line(n).trimSpace()
		if !strings.HasPrefix(line.s, "|") {
			inTable = false
			continue
		}
		cells := rowCells(line)
		if !inTable {
			inTable = true
			col = slices.IndexFunc(cells, func(c text) bool { return strings.EqualFold(c.trimSpace().s, "areas") })
			continue
		}
		if col >= 0 && col < len(cells) {
			s.areaCell(cells[col], n, "")
		}
	}
}

// rowCells splits a table row at its pipes, except the escaped ones. The
// first cell is what is before the first pipe.
func rowCells(line text) []text {
	var out []text
	at := 0
	for i := 0; i < len(line.s); i++ {
		switch line.s[i] {
		case '\\':
			i++
		case '|':
			out = append(out, line.slice(at, i))
			at = i + 1
		}
	}
	return append(out, line.slice(at, len(line.s)))
}

var wikiRe = regexp.MustCompile(`\[\[([^\[\]]+)\]\]`)

// wikiLinks notes the wiki links that lead to an item: by its path, or an area
// by its name alone when no other Markdown file has it.
func (s *scan) wikiLinks() {
	for n := range s.lines {
		line := s.line(n)
		for _, m := range wikiRe.FindAllStringSubmatchIndex(line.s, -1) {
			for _, target := range wikiTarget(line.slice(m[2], m[3])).spellings() {
				k, name, ok := s.wiki(target)
				if !ok {
					if !s.wikiFolded(target, n) {
						continue
					}
				} else {
					s.add(k, name, n, "")
				}
				if start, end, ok := target.span(); ok {
					s.dests = append(s.dests, [2]int{start, end})
				}
			}
		}
	}
}

// wikiTarget is the target of a wiki link, without its heading and label.
func wikiTarget(t text) text {
	if i := strings.IndexAny(t.s, "#|"); i >= 0 {
		t = t.slice(0, i)
	}
	return t.trim("\\").trimSpace() // in a table, the pipe before the label is escaped
}

// wikiFolded notes a wiki link that gives an area's name alone, in other upper
// and lower case than the file has: such a link works in the tools that read
// them.
func (s *scan) wikiFolded(target text, n int) bool {
	if strings.Contains(target.s, "/") {
		return false
	}
	for _, t := range withoutExt(target) {
		found := ""
		for old := range s.sc.Names[Area] {
			if foldKey(old) == foldKey(t.s) {
				if found != "" {
					return false
				}
				found = old
			}
		}
		if found == "" || t.s == s.sc.Names[Area][found] || s.sc.ambiguous(found) {
			continue
		}
		if start, end, ok := t.span(); ok {
			s.uses = append(s.uses, Use{Kind: Area, Name: found, Line: n + 1, Start: start, End: end})
			return true
		}
	}
	return false
}

func (s *scan) wiki(target text) (Kind, text, bool) {
	if !strings.Contains(target.s, "/") {
		for _, name := range withoutExt(target) {
			if _, ok := s.sc.Names[Area][name.s]; ok && !s.sc.ambiguous(name.s) {
				return Area, name, true
			}
		}
		return 0, text{}, false
	}
	own := wikiPath(s.dir, target)
	if len(own) < 2 {
		return 0, text{}, false
	}
	switch own[0].s {
	case Project.dir():
		_, ok := s.sc.Names[Project][own[1].s]
		return Project, own[1], ok
	case Area.dir():
		for _, name := range withoutExt(own[1]) {
			if _, ok := s.sc.Names[Area][name.s]; ok && len(own) == 2 {
				return Area, name, true
			}
		}
	}
	return 0, text{}, false
}

// withoutExt returns the area names a wiki link's text can mean.
func withoutExt(t text) []text {
	if name, ok := strings.CutSuffix(t.s, mdExt); ok {
		return []text{t, t.slice(0, len(name))}
	}
	return []text{t}
}

// wikiPath is the path a wiki link gives, from the top of the workspace. It
// starts there unless it says otherwise. It is nil when the path goes through
// the folder the file is in: then that isn't spelled in the link.
func wikiPath(dir []string, target text) []text {
	if !strings.HasPrefix(target.s, "./") && !strings.HasPrefix(target.s, "../") {
		dir = nil
	}
	up, own, ok := walkDest(dir, target)
	if !ok || up > 0 {
		return nil
	}
	return own
}

// ambiguous reports whether a Markdown file other than the area's own has the
// area's file name. The area can be there under its old or its new name.
func (sc *Scanner) ambiguous(name string) bool {
	for _, f := range sc.Markdown[NoteKey(Area.entry(name))] {
		if f != Area.Path(name) && f != Area.Path(sc.Names[Area][name]) {
			return true
		}
	}
	return false
}

// Path is the path of the item of kind k called name in the workspace.
func (k Kind) Path(name string) string { return k.dir() + "/" + k.entry(name) }

// written notes the paths of items that are written out in the text, outside
// the targets of links, which have their own rules.
func (s *scan) written() {
	slices.SortFunc(s.dests, func(a, b [2]int) int { return a[0] - b[0] })
	next, masked := 0, 0 // the links up to next end at masked at the latest
	for n := range s.lines {
		line := s.lines[n]
		at := s.skip + s.start[n]
		for i := 0; i < len(line); i++ {
			var k Kind
			switch rest := line[i:]; {
			case strings.HasPrefix(rest, "projects/"):
				k = Project
			case strings.HasPrefix(rest, "areas/"):
				k = Area
			default:
				continue
			}
			for next < len(s.dests) && s.dests[next][0] <= at+i {
				masked = max(masked, s.dests[next][1])
				next++
			}
			from := i + len(k.dir()) + 1
			if at+i < masked || continuesLeft(line[:i]) {
				continue
			}
			if name, end, ok := s.sc.trie(k).longest(line[from:]); ok {
				item := true
				if k == Area { // a folder next to the file isn't the area
					name, item = strings.CutSuffix(name, mdExt)
				}
				if _, ok := s.sc.Names[k][name]; ok && item {
					s.uses = append(s.uses, Use{Kind: k, Name: name, Line: n + 1, Start: at + from, End: at + from + end[len(name)]})
				}
			}
			i = from - 1
		}
	}
}

// continuesLeft reports whether what comes after before goes on a longer path
// or a URL. A leading "./", "../" or "/" is part of the path itself.
func continuesLeft(before string) bool {
	if strings.HasSuffix(before, "/") {
		rel := before
		for {
			if r, ok := strings.CutSuffix(rel, "../"); ok {
				rel = r
			} else if r, ok := strings.CutSuffix(rel, "./"); ok {
				rel = r
			} else {
				break
			}
		}
		if rel == before {
			rel = before[:len(before)-1]
		}
		before = rel
	}
	r, _ := utf8.DecodeLastRuneInString(before)
	return before != "" && (wordRune(r) || strings.ContainsRune(`/.-~%\@+=&$#?`, r))
}

// continuesRight reports whether after goes on the name before it.
func continuesRight(after string) bool {
	r, size := utf8.DecodeRuneInString(after)
	switch {
	case after == "" || r == '/':
		return false
	case wordRune(r) || strings.ContainsRune("-+@~=&$", r):
		return true
	case r == '%':
		_, ok := percent(after)
		return ok
	case r == '.': // the end of a sentence, or of a longer name
		after = strings.TrimLeft(after, ".")
		r, _ = utf8.DecodeRuneInString(after)
		return after != "" && (wordRune(r) || r == '-')
	case r == '\\':
		r, _ = utf8.DecodeRuneInString(after[size:])
		return len(after) > size && wordRune(r)
	}
	return false
}

func wordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
}

// trie holds the entries of a folder. The longest one at a place is found in
// one pass, however many there are.
type trie struct {
	next map[byte]*trie
	name string // the entry that ends here
}

func (sc *Scanner) trie(k Kind) *trie {
	if t := sc.tries[k]; t != nil {
		return t
	}
	root := &trie{}
	for _, e := range sc.Entries[k] {
		root.add(e)
	}
	for name := range sc.Names[k] {
		root.add(k.entry(name))
	}
	if sc.tries == nil {
		sc.tries = map[Kind]*trie{}
	}
	sc.tries[k] = root
	return root
}

func (t *trie) add(name string) {
	at := t
	for i := range len(name) {
		if at.next == nil {
			at.next = map[byte]*trie{}
		}
		if at.next[name[i]] == nil {
			at.next[name[i]] = &trie{}
		}
		at = at.next[name[i]]
	}
	at.name = name
}

// longest returns the longest entry that s starts with, as it is or with
// percent escapes, and that s doesn't go on. end[i] is where its first i bytes
// end in s.
func (t *trie) longest(s string) (name string, end []int, ok bool) {
	for _, decode := range []bool{true, false} {
		at, ends := t, []int{0}
		for i := 0; i < len(s); {
			c, size := s[i], 1
			if d, isEscape := percent(s[i:]); decode && isEscape {
				c, size = d, 3
			}
			if at = at.next[c]; at == nil {
				break
			}
			i += size
			ends = append(ends, i)
			if at.name != "" && len(at.name) > len(name) && !continuesRight(s[i:]) {
				name, end = at.name, slices.Clone(ends)
			}
		}
	}
	return name, end, name != ""
}

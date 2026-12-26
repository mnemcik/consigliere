package namecheck

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/mnemcik/consigliere/internal/jsonx"
	"github.com/mnemcik/consigliere/internal/nofollow"
)

// The forms a reference can have, as the listing prints them.
const (
	formFolder    = "project index, Folder"
	formAreas     = "project index, Areas"
	formAreaIndex = "areas index"
	formField     = "areas field"
	formLink      = "link"
	formShare     = "share key"
)

// search looks for references to the items c holds, in one pass over its
// files.
func (f *finder) search(c *checkout) {
	projectsIndex, areasIndex := cleanRel(c.projectsIndex), cleanRel(c.areasIndex)
	files := make([]string, 0, 2)
	f.walk(c, "", &files)
	// An index can be configured in another case than the file has.
	for _, rel := range files {
		if sameFile(c, rel, projectsIndex) {
			projectsIndex = rel
		}
		if sameFile(c, rel, areasIndex) {
			areasIndex = rel
		}
	}
	files = append(files, projectsIndex, areasIndex)
	slices.Sort(files)
	for _, rel := range slices.Compact(files) {
		data, ok := f.read(c, rel)
		if !ok {
			continue
		}
		s := newScan(c, rel, data)
		if rel == projectsIndex {
			rows, err := f.opts.ParseIndex(bytes.NewReader(data))
			if err != nil {
				f.unread(c, rel, cantRead(err))
			}
			s.indexRows(rows)
		}
		if rel == areasIndex {
			s.areaTable()
		}
		if err := s.areasField(); err != nil {
			f.unread(c, rel, err.Error())
		}
		s.links()
		s.record()
	}
	if data, ok := f.read(c, configFile); ok {
		s := newScan(c, configFile, data)
		if s.shareKeys(data) != nil && !c.Own { // the caller's own already loaded
			f.unread(c, configFile, "it can't be parsed")
		}
		s.record()
	}
}

// walk adds the Markdown files under rel to files, leaving out .git,
// node_modules and folders that are a git checkout of their own. A link is
// reported, never followed.
func (f *finder) walk(c *checkout, rel string, files *[]string) {
	dir := filepath.Join(c.Dir, filepath.FromSlash(rel))
	entries, err := os.ReadDir(dir)
	if err != nil {
		f.unread(c, rel, cantRead(err))
	}
	for _, e := range entries {
		p := path.Join(rel, e.Name())
		full := filepath.Join(dir, e.Name())
		switch {
		case e.Name() == ".git" || e.Name() == "node_modules":
		case nofollow.IsDir(full):
			if _, err := os.Lstat(filepath.Join(full, ".git")); err == nil {
				continue
			}
			if strings.Count(p, "/") >= maxDepth {
				f.unread(c, p, fmt.Sprintf("it is more than %d folders deep", maxDepth))
				continue
			}
			f.walk(c, p, files)
		case strings.EqualFold(path.Ext(e.Name()), mdExt):
			*files = append(*files, p)
		case !e.Type().IsRegular():
			switch info, err := os.Stat(full); {
			case err == nil && info.IsDir():
				f.unread(c, p, "it is a link")
			case err != nil && !errors.Is(err, fs.ErrNotExist):
				f.unread(c, p, cantRead(err))
			}
		}
	}
}

// otherIndexes returns the index paths of a checkout other than the caller's.
func (f *finder) otherIndexes(c *checkout) map[string]string {
	data, ok := f.read(c, configFile)
	if !ok {
		return nil
	}
	var cfg struct {
		Indexes map[string]string `json:"indexes"`
	}
	if jsonx.Unmarshal(data, &cfg) != nil {
		f.unread(c, configFile, "it can't be parsed")
		return nil
	}
	return cfg.Indexes
}

// position is a column of a line, counted from 1 in characters, and the byte it
// starts at.
type position struct{ line, col, at int }

// scan is the search of one file.
type scan struct {
	c     *checkout // whose items are looked for, nil in Scanner.Uses
	rel   string
	dir   []string // the folders rel is in, from the top
	data  string   // the file without a byte order mark
	skip  int      // the length of that mark
	lines []string
	start []int                      // where each line starts in data
	found map[*Item]map[int][]string // line (from 0) → forms

	pos position // the last one of a frontmatter value

	sc    *Scanner // set in Scanner.Uses
	uses  []Use
	dests [][2]int // the link destinations found, as places in the file
}

func newScan(c *checkout, rel string, data []byte) *scan {
	trimmed := bytes.TrimPrefix(data, []byte(byteOrderMark))
	s := &scan{c: c, rel: rel, data: string(trimmed), skip: len(data) - len(trimmed), found: map[*Item]map[int][]string{}}
	s.lines = strings.Split(s.data, "\n")
	s.start = make([]int, len(s.lines))
	at := 0
	for i, l := range s.lines {
		s.start[i] = at
		at += len(l) + 1
		s.lines[i] = strings.TrimSuffix(l, "\r")
	}
	if dir := path.Dir(rel); dir != "." {
		s.dir = strings.Split(dir, "/")
	}
	return s
}

const byteOrderMark = "\xef\xbb\xbf"

// line is line n (from 0) with its place in the file.
func (s *scan) line(n int) text { return text{s: s.lines[n], base: s.skip + s.start[n]} }

// add notes that line n (from 0) uses the item called name in the given form.
func (s *scan) add(k Kind, name text, n int, form string) {
	if n < 0 || n >= len(s.lines) {
		return
	}
	if s.sc != nil {
		s.use(k, name, n)
		return
	}
	it := s.c.items[k][name.s]
	if it == nil {
		return
	}
	if s.found[it] == nil {
		s.found[it] = map[int][]string{}
	}
	if !slices.Contains(s.found[it][n], form) {
		s.found[it][n] = append(s.found[it][n], form)
	}
}

// record moves what the scan found to the items. A line whose text the same
// file already gave in an earlier checkout is left out: every checkout of a
// workspace repeats most of its files.
func (s *scan) record() {
	// Hashed once each: a long line can use many items.
	keys := map[int]lineKey{}
	for it, byLine := range s.found {
		if it.known == nil {
			it.known = map[lineKey]string{}
		}
		lines := make([]int, 0, len(byLine))
		for n := range byLine {
			lines = append(lines, n)
		}
		slices.Sort(lines)
		for _, n := range lines {
			key, ok := keys[n]
			if !ok {
				key = lineKey{s.rel, sha256.Sum256([]byte(strings.TrimSpace(s.lines[n])))}
				keys[n] = key
			}
			if dir, ok := it.known[key]; ok && dir != s.c.Dir {
				continue
			}
			it.known[key] = s.c.Dir
			if len(it.Refs) == maxRefs {
				it.MoreRefs++
				continue
			}
			it.Refs = append(it.Refs, Reference{Dir: s.c.Dir, File: s.rel, Line: n + 1, Forms: byLine[n]})
		}
	}
}

// indexRows notes the project index rows that name an item.
func (s *scan) indexRows(rows []IndexRow) {
	for _, r := range rows {
		if r.Line < 1 || r.Line > len(s.lines) {
			continue
		}
		folder := inCell(s.cell(r.Line-1, r.FolderCol), r.Folder)
		for _, name := range folder.spellings() {
			s.add(Project, name, r.Line-1, formFolder)
		}
		s.areaCell(s.cell(r.Line-1, r.AreasCol), r.Line-1, formAreas)
	}
}

// cell is the table cell of line n that comes after the given number of pipes.
func (s *scan) cell(n, pipes int) text {
	line := s.line(n)
	at := 0
	for ; pipes > 0; pipes-- {
		i := strings.IndexByte(line.s[at:], '|')
		if i < 0 {
			return line.slice(0, 0)
		}
		at += i + 1
	}
	line = line.slice(at, len(line.s))
	if i := strings.IndexByte(line.s, '|'); i >= 0 {
		line = line.slice(0, i)
	}
	return line
}

// areaCell notes the areas a table cell lists, separated by commas.
func (s *scan) areaCell(cell text, n int, form string) {
	for _, v := range cell.split(",") {
		s.add(Area, v.trimSpace().trim("`"), n, form)
	}
}

var cellLinkRe = regexp.MustCompile(`\[[^\]]+\]\(([^)]+)\)`)

// inCell finds the folder that a Folder cell names, as it was read from the
// cell, in the cell: the last place where it is a whole part of the path, in
// the target of the cell's link when it has one.
func inCell(cell text, folder string) text {
	if m := cellLinkRe.FindStringSubmatchIndex(cell.s); m != nil {
		cell = cell.slice(m[2], m[3])
	}
	edge := func(s string) bool { return s == "" || strings.ContainsAny(s[:1], "/<> \t") }
	for end := len(cell.s); folder != ""; {
		i := strings.LastIndex(cell.s[:end], folder)
		if i < 0 {
			break
		}
		if edge(cell.s[i+len(folder):]) && (i == 0 || edge(cell.s[i-1:])) {
			return cell.slice(i, i+len(folder))
		}
		end = i + len(folder) - 1
	}
	return text{s: folder, lost: true}
}

var separatorRe = regexp.MustCompile(`^\|?[\s:|-]*-[\s:|-]*$`)

// areaTable notes the table rows of the areas index with a cell that is an
// area's name. The header, a table's first row when a separator follows it,
// isn't one.
func (s *scan) areaTable() {
	inTable := false
	for n := range s.lines {
		line := s.line(n).trimSpace()
		first := !inTable
		inTable = strings.HasPrefix(line.s, "|")
		if !inTable ||
			first && n+1 < len(s.lines) && separatorRe.MatchString(strings.TrimSpace(s.lines[n+1])) {
			continue
		}
		for _, cell := range line.split("|") {
			s.add(Area, cell.unquote(), n, formAreaIndex)
		}
	}
}

var (
	metaAreasRe  = regexp.MustCompile(`^\s*(?:[-*+]\s+)?\*\*Areas?:\*\*(.*)$`)
	bulletRe     = regexp.MustCompile(`^\s*(?:[-*+]|\d+\.)\s+`)
	backtickedRe = regexp.MustCompile("`([^`]+)`")
	commentRe    = regexp.MustCompile(`<!--.*?-->`)
)

// areasField notes the lines of an `areas:` field, in frontmatter or a
// `## Meta` section, that list an area. It returns an error that says why when
// the file has frontmatter that wasn't searched.
func (s *scan) areasField() error {
	err := s.frontmatterAreas()
	inMeta, inField := false, false
	for n, line := range s.lines {
		if strings.HasPrefix(line, "# ") || strings.HasPrefix(line, "## ") {
			inMeta, inField = strings.EqualFold(strings.TrimSpace(strings.TrimLeft(line, "#")), "meta") && line[1] == '#', false
			continue
		}
		if !inMeta {
			continue
		}
		if m := metaAreasRe.FindStringSubmatchIndex(line); m != nil {
			inField = true
			s.areaValues(s.line(n).slice(m[2], m[3]), n)
			continue
		}
		// A bullet can wrap onto indented lines, or have its values as
		// bullets below it, up to one that starts another field.
		value := line[len(bulletRe.FindString(line)):]
		inField = inField && strings.TrimSpace(line) != "" && strings.TrimLeft(line, " \t") != line &&
			(value == line || !strings.HasPrefix(value, "**"))
		if inField {
			s.areaValues(s.line(n).slice(len(line)-len(value), len(line)), n)
		}
	}
	return err
}

// areaValues notes the areas a field's text lists: its values in backticks
// and its comma-separated ones.
func (s *scan) areaValues(t text, n int) {
	t = t.withoutComments()
	for _, m := range backtickedRe.FindAllStringSubmatchIndex(t.s, -1) {
		s.add(Area, t.slice(m[2], m[3]).trimSpace(), n, formField)
	}
	for _, v := range t.split(",") {
		s.add(Area, v.unquote(), n, formField)
	}
}

// node is the value of a scalar of the frontmatter, with its place.
func (s *scan) node(v *yaml.Node) text {
	// yaml counts lines from 1 after the opening "---", which is line 0
	// here, and columns from 1 in characters.
	if v.Line < 1 || v.Line >= len(s.lines) {
		return text{s: v.Value, lost: true}
	}
	// The values of one long line are read from left to right.
	p := &s.pos
	if p.line != v.Line || p.col > v.Column {
		*p = position{line: v.Line, col: 1}
	}
	for ; p.col < v.Column && p.at < len(s.lines[v.Line]); p.col++ {
		_, size := utf8.DecodeRuneInString(s.lines[v.Line][p.at:])
		p.at += size
	}
	at := s.start[v.Line] + p.at
	return scalar(text{s: s.data[at:], base: s.skip + at}, v)
}

func (s *scan) frontmatterAreas() error {
	if strings.TrimRight(s.lines[0], " \t") != "---" {
		return nil
	}
	end := slices.IndexFunc(s.lines[1:], func(l string) bool { return strings.TrimRight(l, " \t") == "---" })
	if end < 0 {
		return nil // a horizontal rule, not frontmatter
	}
	front := strings.Join(s.lines[1:end+1], "\n")
	if len(front) > maxFrontmatterBytes {
		return errors.New("only its frontmatter wasn't searched: it is larger than 64 KiB")
	}
	var doc yaml.Node
	if yaml.Unmarshal([]byte(front), &doc) != nil {
		return errors.New("only its frontmatter wasn't searched: it can't be parsed") // yaml's own error can quote the file
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	m := doc.Content[0].Content
	field := false
	for i := 0; i+1 < len(m); i += 2 {
		if m[i].Value != "areas" {
			continue
		}
		if field {
			// Not valid in YAML. Each could be an alias for one large value.
			return errors.New("only the first areas field in its frontmatter was searched: it has more than one")
		}
		field = true
		v := aliased(m[i+1])
		if v.Kind == yaml.ScalarNode {
			t := s.node(v)
			s.areaValues(t, v.Line)
			s.plain(v, t.unquote())
			continue
		}
		seen := map[*yaml.Node]bool{} // many elements can be aliases for one large value
		for _, e := range v.Content {
			if e = aliased(e); e.Kind == yaml.ScalarNode && !seen[e] {
				seen[e] = true
				t := s.node(e).unquote()
				s.add(Area, t, e.Line, formField)
				s.plain(e, t)
			}
		}
	}
	return nil
}

// aliased returns the node a YAML alias stands for, and any other node itself.
func aliased(n *yaml.Node) *yaml.Node {
	if n.Kind == yaml.AliasNode {
		return n.Alias
	}
	return n
}

// refDefRe matches a link reference definition, also in a quote or a list, not
// a footnote's.
var refDefRe = regexp.MustCompile(`^\s*(?:(?:>|(?:[-*+]|\d+[.)])\s)\s*)*\[[^\]^][^\]]*\]:\s*(\S.*)$`)

// links notes the Markdown links to a project folder, anything in it, or an
// area file.
func (s *scan) links() {
	for n := range s.lines {
		line := s.line(n)
		// Each target is read only up to the next "](", which starts another
		// link, so a crafted line can't make the search quadratic.
		for _, rest := range line.split("](")[1:] {
			s.link(rest.slice(0, len(inlineTarget(rest.s))), n)
		}
		if m := refDefRe.FindStringSubmatchIndex(line.s); m != nil {
			s.link(line.slice(m[2], m[3]), n)
		}
	}
	s.htmlTargets(s.lead) // written also looks at them: a path from the top counts there
}

// inlineTarget returns the text of an inline link's target, the start of s, which
// begins after its "(": up to the ")" that closes it, counting parentheses
// inside. A ")" inside a quoted title that ends the target doesn't close it;
// the title is part of the text returned. When none does, the target ends at
// the first ")", or there is none.
func inlineTarget(s string) string {
	if t := strings.TrimLeft(s, " \t"); strings.HasPrefix(t, "<") {
		if end := strings.Index(t, ">"); end > 0 {
			return s[:len(s)-len(t)+end+1]
		}
	}
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '(':
			depth++
		case ')':
			if depth == 0 {
				return s[:i]
			}
			depth--
		case '"', '\'':
			if i == 0 || s[i-1] != ' ' && s[i-1] != '\t' {
				continue
			}
			if end := strings.IndexByte(s[i+1:], s[i]); end >= 0 &&
				strings.HasPrefix(strings.TrimLeft(s[i+end+2:], " \t"), ")") {
				return s[:i+end+2]
			}
		}
	}
	first, _, ok := strings.Cut(s, ")")
	if !ok {
		return ""
	}
	return first
}

var (
	titleRe  = regexp.MustCompile(`[ \t]+(?:"[^"]*"|'[^']*'|\([^()]*\))[ \t]*$`)
	schemeRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
	escapeRe = regexp.MustCompile(`\\([[:punct:]])`)
)

// link notes the item the link target text leads to, on line n.
func (s *scan) link(target text, n int) {
	if start, end, ok := target.span(); ok {
		s.dests = append(s.dests, [2]int{start, end})
	}
	s.lead(target, n)
}

// lead is link without keeping the target from being read as a path written out.
func (s *scan) lead(target text, n int) {
	for _, d := range destinations(target) {
		if k, name, ok := resolve(s.dir, d); ok {
			s.add(k, name, n, formLink)
		}
	}
}

// destinations returns what the target text of a link can lead to inside the
// workspace: more than one path when it can be read in more than one way.
func destinations(target text) []text {
	target = target.trimSpace()
	if strings.HasPrefix(target.s, "<") {
		if end := strings.IndexByte(target.s, '>'); end > 0 {
			return destination(target.slice(1, end))
		}
		return nil
	}
	out := destination(target)
	// What looks like a title can be the end of a name written with its
	// spaces, "(../projects/Foo (old))" or "(../projects/Foo 'x')", so both
	// readings count.
	if loc := titleRe.FindStringIndex(target.s); loc != nil {
		out = append(out, destination(target.slice(0, loc[0]))...)
	}
	return out
}

func destination(dest text) []text {
	dest = dest.unescape()
	if i := strings.IndexAny(dest.s, "#?"); i >= 0 {
		dest = dest.slice(0, i)
	}
	if dest.s == "" || schemeRe.MatchString(dest.s) || strings.HasPrefix(dest.s, "//") {
		return nil
	}
	return dest.spellings()
}

// resolve returns the project or area a link destination leads to from a file
// in the folders dir, when the destination itself spells the name: a link
// between two files of a project that doesn't keeps working when the folder is
// renamed.
//
// It takes time in proportion to dest alone: a planted file can have many
// links and be many folders deep.
func resolve(dir []string, dest text) (k Kind, name text, ok bool) {
	up, own, ok := walkDest(dir, dest)
	if !ok {
		return 0, text{}, false
	}
	dir = dir[:up]
	top := ""
	switch {
	case len(dir) == 1 && len(own) > 0:
		top = dir[0]
	case len(dir) == 0 && len(own) > 1:
		top, own = own[0].s, own[1:]
	}
	switch top {
	case Project.dir():
		return Project, own[0], true
	case Area.dir():
		if area, isMD := strings.CutSuffix(own[0].s, mdExt); isMD && len(own) == 1 {
			return Area, own[0].slice(0, len(area)), true
		}
	}
	return 0, text{}, false
}

// walkDest follows a destination from the folders dir: it leads to the first
// up of them and then own. ok is false when it leaves the workspace.
func walkDest(dir []string, dest text) (up int, own []text, ok bool) {
	up = len(dir)
	if strings.HasPrefix(dest.s, "/") {
		up = 0
	}
	for _, d := range dest.split("/") {
		switch {
		case d.s == "" || d.s == ".":
		case d.s != "..":
			own = append(own, d)
		case len(own) > 0:
			own = own[:len(own)-1]
		case up > 0:
			up--
		default:
			return 0, nil, false
		}
	}
	return up, own, true
}

// shareKeys notes the project keys of the share block of .cg.json, whose own
// keys can be in any case, as when cg loads it. It returns an error when the
// JSON can't be parsed.
func (s *scan) shareKeys(data []byte) error {
	data = bytes.TrimPrefix(data, []byte(byteOrderMark))
	var doc json.RawMessage // refuses invalid and too deeply nested JSON
	if err := jsonx.Unmarshal(data, &doc); err != nil {
		return err
	}
	dec := jsonx.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()           // a number too large for a float64 is no error
	var at []string           // the keys that lead to the current value; "" in an array
	keys := map[string]bool{} // of the projects object being read
	first := 0                // the first use found in it
	var walk func() error
	walk = func() error {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		delim, _ := tok.(json.Delim)
		if delim != '{' && delim != '[' {
			return nil
		}
		for dec.More() {
			key := ""
			if delim == '{' {
				from := int(dec.InputOffset())
				t, err := dec.Token()
				if err != nil {
					return err
				}
				key, _ = t.(string)
				if len(at) == 4 && strings.EqualFold(at[0], "share") &&
					strings.EqualFold(at[1], "audiences") && strings.EqualFold(at[3], "projects") {
					end := int(dec.InputOffset())
					next, _ := slices.BinarySearch(s.start, end)
					line := next - 1 // the last line that starts before end
					// From the key's opening quote, after a comma and blanks.
					from += strings.IndexByte(s.data[from:], '"') + 1
					name := text{s: key, base: s.skip + from}
					if s.data[from:end-1] != key { // escapes: only the key as a whole has a place
						name.at = wholeKey(len(key), s.skip+from, s.skip+end-1)
					}
					s.add(Project, name, line, formShare)
					keys[key] = true
				}
			}
			at = append(at, key)
			if len(at) == 4 {
				keys, first = map[string]bool{}, len(s.uses)
			}
			if err := walk(); err != nil {
				return err
			}
			if len(at) == 4 && s.sc != nil {
				// A key whose new name is there already stays: two keys of
				// one name would hide one of them.
				s.uses = append(s.uses[:first], slices.DeleteFunc(slices.Clone(s.uses[first:]), func(u Use) bool {
					return keys[s.sc.Names[u.Kind][u.Name]]
				})...)
			}
			at = at[:len(at)-1]
		}
		_, err = dec.Token()
		return err
	}
	return walk()
}

// wholeKey gives each of n bytes the same place in the file.
func wholeKey(n, from, to int) []place {
	at := make([]place, n)
	for i := range at {
		at[i] = place{from, to}
	}
	return at
}

package namecheck

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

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
	files := []string{projectsIndex, areasIndex}
	f.walk(c, "", &files)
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
			f.unread(c, rel, "its frontmatter can't be parsed")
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
			if _, err := os.Lstat(filepath.Join(full, ".git")); err != nil {
				f.walk(c, p, files)
			}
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
	if json.Unmarshal(data, &cfg) != nil {
		f.unread(c, configFile, "it can't be parsed")
		return nil
	}
	return cfg.Indexes
}

// scan is the search of one file.
type scan struct {
	c     *checkout
	rel   string
	lines []string
	found map[*Item]map[int][]string // line (from 0) → forms
}

func newScan(c *checkout, rel string, data []byte) *scan {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	lines := strings.Split(string(data), "\n")
	for i := range lines {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return &scan{c: c, rel: rel, lines: lines, found: map[*Item]map[int][]string{}}
}

// add notes that line n (from 0) uses the item called name in the given form.
func (s *scan) add(k Kind, name string, n int, form string) {
	it := s.c.items[k][name]
	if it == nil || n < 0 || n >= len(s.lines) {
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
			it.Refs = append(it.Refs, Reference{Dir: s.c.Dir, File: s.rel, Line: n + 1, Forms: byLine[n]})
		}
	}
}

// indexRows notes the project index rows that name an item.
func (s *scan) indexRows(rows []IndexRow) {
	for _, r := range rows {
		for _, name := range spellings(r.Folder) {
			s.add(Project, name, r.Line-1, formFolder)
		}
		for _, a := range r.Areas {
			s.add(Area, a, r.Line-1, formAreas)
		}
	}
}

var separatorRe = regexp.MustCompile(`^\|?[\s:|-]*-[\s:|-]*$`)

// areaTable notes the table rows of the areas index with a cell that is an
// area's name. The header, a table's first row when a separator follows it,
// isn't one.
func (s *scan) areaTable() {
	inTable := false
	for n, line := range s.lines {
		line = strings.TrimSpace(line)
		first := !inTable
		inTable = strings.HasPrefix(line, "|")
		if !inTable ||
			first && n+1 < len(s.lines) && separatorRe.MatchString(strings.TrimSpace(s.lines[n+1])) {
			continue
		}
		for _, cell := range strings.Split(line, "|") {
			s.add(Area, unquote(cell), n, formAreaIndex)
		}
	}
}

// unquote removes the spaces and backticks around a value.
func unquote(v string) string {
	return strings.TrimSpace(strings.Trim(strings.TrimSpace(v), "`"))
}

var (
	metaAreasRe  = regexp.MustCompile(`^\s*(?:[-*+]\s+)?\*\*Areas?:\*\*(.*)$`)
	bulletRe     = regexp.MustCompile(`^\s*(?:[-*+]|\d+\.)\s`)
	backtickedRe = regexp.MustCompile("`([^`]+)`")
	commentRe    = regexp.MustCompile(`<!--.*?-->`)
)

// areasField notes the lines of an `areas:` field, in frontmatter or a
// `## Meta` section, that list an area. It returns an error when the file has
// frontmatter that can't be parsed.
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
		if m := metaAreasRe.FindStringSubmatch(line); m != nil {
			inField = true
			s.areaValues(m[1], n)
			continue
		}
		// A bullet can wrap onto indented lines.
		inField = inField && strings.TrimSpace(line) != "" && strings.TrimLeft(line, " \t") != line && !bulletRe.MatchString(line)
		if inField {
			s.areaValues(line, n)
		}
	}
	return err
}

// areaValues notes the areas a field's text lists: its values in backticks
// and its comma-separated ones.
func (s *scan) areaValues(text string, n int) {
	text = commentRe.ReplaceAllString(text, "")
	for _, t := range backtickedRe.FindAllStringSubmatch(text, -1) {
		s.add(Area, strings.TrimSpace(t[1]), n, formField)
	}
	for _, v := range strings.Split(text, ",") {
		s.add(Area, unquote(v), n, formField)
	}
}

func (s *scan) frontmatterAreas() error {
	if strings.TrimRight(s.lines[0], " \t") != "---" {
		return nil
	}
	end := slices.IndexFunc(s.lines[1:], func(l string) bool { return strings.TrimRight(l, " \t") == "---" })
	if end < 0 {
		return nil // a horizontal rule, not frontmatter
	}
	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(strings.Join(s.lines[1:end+1], "\n")), &doc); err != nil {
		return err
	}
	if len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return nil
	}
	m := doc.Content[0].Content
	for i := 0; i+1 < len(m); i += 2 {
		if m[i].Value != "areas" {
			continue
		}
		v := m[i+1]
		if v.Kind == yaml.ScalarNode {
			// yaml counts lines from 1 after the opening "---", which is
			// line 0 here.
			s.areaValues(v.Value, v.Line)
			continue
		}
		for _, e := range v.Content {
			if e.Kind == yaml.ScalarNode {
				s.add(Area, unquote(e.Value), e.Line, formField)
			}
		}
	}
	return nil
}

// refDefRe matches a link reference definition, not a footnote's.
var refDefRe = regexp.MustCompile(`^\s{0,3}(?:>\s*)*\[[^\]^][^\]]*\]:\s*(\S.*)$`)

// links notes the Markdown links to a project folder, anything in it, or an
// area file.
func (s *scan) links() {
	for n, line := range s.lines {
		// Each target is read only up to the next "](", which starts another
		// link, so a crafted line can't make the search quadratic.
		for _, target := range strings.Split(line, "](")[1:] {
			s.link(inlineTarget(target), n)
		}
		if m := refDefRe.FindStringSubmatch(line); m != nil {
			s.link(m[1], n)
		}
	}
}

// inlineTarget returns the text of an inline link's target from s, which
// starts after its "(": up to the ")" that closes it, counting parentheses
// inside. A ")" inside a quoted title that ends the target doesn't close it.
// When none does, the target ends at the first ")", or there is none.
func inlineTarget(s string) string {
	if t := strings.TrimLeft(s, " \t"); strings.HasPrefix(t, "<") {
		if end := strings.Index(t, ">"); end > 0 {
			return t[:end+1]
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
				return s[:i]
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
func (s *scan) link(target string, n int) {
	target = strings.TrimSpace(target)
	if strings.HasPrefix(target, "<") {
		dest, _, ok := strings.Cut(target[1:], ">")
		if ok {
			s.dest(dest, n)
		}
		return
	}
	s.dest(target, n)
	// What looks like a title can be the end of a name written with its
	// spaces, "(../projects/Foo (old))", so both readings count.
	if loc := titleRe.FindStringIndex(target); loc != nil {
		s.dest(target[:loc[0]], n)
	}
}

// dest notes the item a link destination leads to.
func (s *scan) dest(dest string, n int) {
	dest = escapeRe.ReplaceAllString(dest, "$1")
	if i := strings.IndexAny(dest, "#?"); i >= 0 {
		dest = dest[:i]
	}
	if dest == "" || schemeRe.MatchString(dest) || strings.HasPrefix(dest, "//") {
		return
	}
	for _, d := range spellings(dest) {
		if k, name, ok := resolve(s.rel, d); ok {
			s.add(k, name, n, formLink)
		}
	}
}

// resolve returns the project or area a link destination in the file rel
// leads to, when the destination itself spells the name: a link between two
// files of a project that doesn't keeps working when the folder is renamed.
func resolve(rel, dest string) (k Kind, name string, ok bool) {
	type segment struct {
		name     string
		fromLink bool
	}
	var at []segment
	if !strings.HasPrefix(dest, "/") {
		if dir := path.Dir(rel); dir != "." {
			for _, d := range strings.Split(dir, "/") {
				at = append(at, segment{name: d})
			}
		}
	}
	for _, d := range strings.Split(dest, "/") {
		switch d {
		case "", ".":
		case "..":
			if len(at) == 0 {
				return 0, "", false
			}
			at = at[:len(at)-1]
		default:
			at = append(at, segment{name: d, fromLink: true})
		}
	}
	if len(at) < 2 || !at[1].fromLink {
		return 0, "", false
	}
	switch at[0].name {
	case Project.dir():
		return Project, at[1].name, true
	case Area.dir():
		if area, isMD := strings.CutSuffix(at[1].name, mdExt); isMD && len(at) == 2 {
			return Area, area, true
		}
	}
	return 0, "", false
}

// spellings returns v as it is and, when that differs, percent-decoded.
func spellings(v string) []string {
	if d, err := url.PathUnescape(v); err == nil && d != v {
		return []string{v, d}
	}
	return []string{v}
}

// shareKeys notes the project keys of the share block of .cg.json. It returns
// an error when the JSON can't be parsed.
func (s *scan) shareKeys(data []byte) error {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	var doc json.RawMessage // refuses invalid and too deeply nested JSON
	if err := json.Unmarshal(data, &doc); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	var at []string // the keys that lead to the current value; "" in an array
	line, counted := 0, 0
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
				t, err := dec.Token()
				if err != nil {
					return err
				}
				key, _ = t.(string)
				if len(at) == 4 && at[0] == "share" && at[1] == "audiences" && at[3] == "projects" {
					end := int(dec.InputOffset())
					line += bytes.Count(data[counted:end], []byte("\n"))
					counted = end
					s.add(Project, key, line, formShare)
				}
			}
			at = append(at, key)
			if err := walk(); err != nil {
				return err
			}
			at = at[:len(at)-1]
		}
		_, err = dec.Token()
		return err
	}
	return walk()
}

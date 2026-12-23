package rename

import (
	"bytes"
	"context"
	"io"
	"net/url"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mnemcik/consigliere/internal/namecheck"
	"github.com/mnemcik/consigliere/internal/session"
)

// Broken is a link that worked before a rename and doesn't after it.
type Broken struct {
	File string // its path after the rename
	Line int
	Link string
}

// BrokenLinks returns the links of the workspace whose target was there, letter
// for letter, and isn't where the link leads after the change.
func (c *Change) BrokenLinks() []Broken {
	t := c.before
	files, dirs := map[string]bool{}, map[string]bool{}
	notes := map[string][]string{}
	for _, p := range t.paths {
		to := c.moved(p)
		files[to] = true
		for i := strings.LastIndexByte(to, '/'); i > 0 && !dirs[to[:i]]; i = strings.LastIndexByte(to[:i], '/') {
			dirs[to[:i]] = true
		}
		if e := t.files[p]; e.Regular() && namecheck.IsMarkdown(to) {
			notes[namecheck.NoteKey(to)] = append(notes[namecheck.NoteKey(to)], to)
		}
	}
	was := func(p string) bool { _, ok := t.files[p]; return ok || t.dirs[p] }
	is := func(p string) bool { return files[p] || dirs[p] }

	var out []Broken
	for _, p := range t.paths {
		data, ok := t.kept[p]
		if !ok || !namecheck.IsMarkdown(p) {
			continue
		}
		after, to := data, c.moved(p)
		if text, ok := c.texts[p]; ok {
			after = text
		}
		var now map[int]namecheck.Link
		for _, l := range namecheck.Links(data) {
			if !l.Works(p, was, t.notes) {
				continue
			}
			if now == nil {
				now = map[int]namecheck.Link{}
				for _, n := range namecheck.Links(after) {
					now[n.At] = n
				}
			}
			n, ok := now[c.sc.Shift(c.uses[p], l.At)]
			if !ok || !n.Works(to, is, notes) {
				out = append(out, Broken{File: to, Line: l.Line, Link: l.Text})
			}
		}
	}
	return out
}

// Left is a line that still has the old name of an item after its rename.
type Left struct {
	Rename session.Rename
	File   string // its path after the rename
	Line   int    // 0 when only the file is known
	Link   bool   // it is a link on disk that led to the item, or into it
}

// maxLeft is how many Left are kept for each item; the others are counted.
const maxLeft = 1000

// binaryHead is how much of a file is looked at to tell whether it is text, as
// git does.
const binaryHead = 8000

// FindLeft looks through every text file for the old names of renames, and
// for links that led to what was renamed. It returns where they are and how many places for each more than maxLeft.
func (c *Change) FindLeft(ctx context.Context, renames []session.Rename) (left []Left, more map[session.Rename]int, err error) {
	t := c.before
	more = map[session.Rename]int{}
	count := map[session.Rename]int{}
	add := func(l Left) {
		count[l.Rename]++
		if count[l.Rename] > maxLeft {
			more[l.Rename]++
			return
		}
		left = append(left, l)
	}
	var paths []string
	for _, p := range t.paths {
		if e := t.files[p]; e.Regular() && p != session.RenamesFile {
			paths = append(paths, p)
		}
	}
	spelled := make([][][]byte, len(renames))
	for i, r := range renames {
		for _, s := range []string{r.Old, strings.ReplaceAll(r.Old, " ", "%20"), url.PathEscape(r.Old)} {
			if b := []byte(s); !slices.ContainsFunc(spelled[i], func(x []byte) bool { return bytes.Equal(x, b) }) {
				spelled[i] = append(spelled[i], b)
			}
		}
	}
	err = t.read(ctx, paths, func(p string, size int64, r io.Reader) error {
		to := c.moved(p)
		if size > namecheck.MaxFileBytes {
			found, err := searchLarge(r, spelled)
			for i, ok := range found {
				if ok {
					add(Left{Rename: renames[i], File: to})
				}
			}
			return err
		}
		data, ok := c.texts[p]
		if !ok {
			var err error
			if data, err = io.ReadAll(r); err != nil {
				return err
			}
		}
		if bytes.IndexByte(data[:min(len(data), binaryHead)], 0) >= 0 {
			return nil
		}
		for i, rn := range renames {
			for _, n := range linesWith(data, spelled[i], []byte(rn.New)) {
				add(Left{Rename: rn, File: to, Line: n})
			}
		}
		return nil
	})
	if err == nil {
		err = c.leftLinks(ctx, renames, add)
	}
	return left, more, err
}

// maxTarget is the longest link target that is read, in bytes.
const maxTarget = 4096

// leftLinks finds the links whose target was renamed and that don't lead to it
// any more. Only their text is read; none is followed.
func (c *Change) leftLinks(ctx context.Context, renames []session.Rename, add func(Left)) error {
	var links []string
	for _, p := range c.before.paths {
		if c.before.files[p].Mode == "120000" {
			links = append(links, p)
		}
	}
	return c.before.read(ctx, links, func(p string, size int64, r io.Reader) error {
		if size > maxTarget {
			return nil
		}
		text, err := io.ReadAll(r)
		if err != nil || path.IsAbs(string(text)) {
			return err
		}
		target, at := path.Join(path.Dir(p), string(text)), c.moved(p)
		to := c.moved(target)
		if to == target || path.Join(path.Dir(at), string(text)) == to {
			return nil
		}
		for _, rn := range renames {
			if item := kindOf(rn).Path(rn.Old); target == item || strings.HasPrefix(target, item+"/") {
				add(Left{Rename: rn, File: at, Link: true})
			}
		}
		return nil
	})
}

// linesWith returns the lines (from 1) that have one of names as a whole word.
// One that is a part of the new name, as in "con-x" for "con", doesn't count.
func linesWith(data []byte, names [][]byte, renamed []byte) []int {
	var out []int
	for _, name := range names {
		line, counted := 1, 0
		for at := 0; ; {
			i := bytes.Index(data[at:], name)
			if i < 0 {
				break
			}
			i += at
			at = i + 1
			before, _ := utf8.DecodeLastRune(data[:i])
			after, _ := utf8.DecodeRune(data[i+len(name):])
			if letter(before) || letter(after) || within(data, i, name, renamed) {
				continue
			}
			line += bytes.Count(data[counted:i], []byte("\n"))
			counted = i
			out = append(out, line)
			nl := bytes.IndexByte(data[i:], '\n')
			if nl < 0 {
				break
			}
			at = i + nl
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// within reports whether the name at data[i:] is a part of renamed there.
func within(data []byte, i int, name, renamed []byte) bool {
	for k := 0; k+len(name) <= len(renamed); k++ {
		if bytes.HasPrefix(renamed[k:], name) && i >= k && bytes.HasPrefix(data[i-k:], renamed) {
			return true
		}
	}
	return false
}

func letter(r rune) bool { return r != utf8.RuneError && (unicode.IsLetter(r) || unicode.IsDigit(r)) }

// searchLarge reports which of the names are in a file too large to keep in
// memory. A file that isn't text has none.
func searchLarge(r io.Reader, names [][][]byte) ([]bool, error) {
	found := make([]bool, len(names))
	longest := 0
	for _, ns := range names {
		for _, n := range ns {
			longest = max(longest, len(n))
		}
	}
	buf := make([]byte, 1<<20+longest)
	have, first := 0, true
	for {
		n, err := io.ReadFull(r, buf[have:])
		data := buf[:have+n]
		if first && bytes.IndexByte(data[:min(len(data), binaryHead)], 0) >= 0 {
			return found, nil
		}
		first = false
		for i, ns := range names {
			for _, name := range ns {
				found[i] = found[i] || bytes.Contains(data, name)
			}
		}
		if err == io.EOF || err == io.ErrUnexpectedEOF {
			return found, nil
		}
		if err != nil {
			return nil, err
		}
		have = copy(buf, data[len(data)-longest:]) // a name can be across two reads
	}
}

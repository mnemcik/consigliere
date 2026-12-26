package rename

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/jsonx"
	"github.com/mnemcik/consigliere/internal/namecheck"
	"github.com/mnemcik/consigliere/internal/session"
)

// RedoOptions are what Redo needs besides the commits.
type RedoOptions struct {
	Indexes    map[string]string // as .cg.json has them
	ParseIndex func(io.Reader) ([]namecheck.IndexRow, error)
}

// Redone are copies of a branch's commits in which the renames of the landing
// branch are made. They differ from one another only by what the branch itself
// changed, so a rebase that applies them has no conflict that a rename caused.
type Redone struct {
	Renames []session.Rename
	Picks   []Copy // what to apply, in order
	LeftOut []Copy
	Merges  bool // the branch has a merge among its own commits

	places []string // where the landed branch can have a file under a new name
}

// Copy is a commit of the branch and its copy.
type Copy struct {
	Commit, ID string
	Subject    string // the first line of its message, as the author wrote it
	Why        string // it was left out
}

// NotRedoneError says why the commits of a branch stay as they are.
type NotRedoneError struct{ Why string }

func (e *NotRedoneError) Error() string { return e.Why }

// commit is a commit object and what became of it.
type commit struct {
	id, tree string
	parents  []string
	ident    []string // the author, committer and encoding lines
	message  []byte   // with the empty line before it
	record   recordFile
	copy     string
	copyTree string
}

// Redo copies the commits that head has and tip, the last commit of the landing
// branch, doesn't, and makes the renames in tip's record in each copy. It
// returns nil when none of the commits has an old name, and a NotRedoneError when
// the renames can't be made. It writes objects to the repository and moves no
// branch. Both commits are full ids, and head doesn't contain tip.
func Redo(ctx context.Context, root, tip, head string, o *RedoOptions) (*Redone, error) {
	tipTree, err := ReadTree(ctx, root, tip)
	if err != nil {
		return nil, err
	}
	record, err := tipTree.Record(ctx)
	if err != nil {
		return nil, &NotRedoneError{"the record of renames on the landing branch can't be read: " + err.Error()}
	}
	if len(record.Entries) == 0 {
		return nil, nil //nolint:nilnil // nothing to redo
	}
	renames, err := redoable(ctx, root, tipTree, &record, head)
	if err != nil || len(renames) == 0 {
		return nil, err
	}
	own, from, err := branchCommits(ctx, root, tip, head)
	if err != nil || len(own) == 0 {
		return nil, err
	}
	c := &copier{dir: root, prefix: tipTree.prefix, tip: tipTree, record: record, moves: map[string]string{},
		news: map[string]bool{}, ids: map[string]string{}, records: map[string]recordFile{}, places: map[string]bool{}}
	changed, err := c.prepare(ctx, renames, own, from, o)
	if err != nil || !changed {
		return nil, err
	}
	if err := c.copyAll(ctx, own, from); err != nil {
		return nil, err
	}
	res := &Redone{Renames: renames}
	if err := c.pick(ctx, res, own, from, head); err != nil {
		return nil, err
	}
	for p := range c.places {
		res.places = append(res.places, p)
	}
	slices.Sort(res.places)
	return res, nil
}

// redoable returns the renames that hold for the branch at head: not those the
// landing branch took back, and not those whose old name was a newer item where
// the branch left the landing branch.
func redoable(ctx context.Context, root string, tip *Tree, record *session.Renames, head string) ([]session.Rename, error) {
	var base *Tree
	var before session.Renames
	if id, err := gitx.History(ctx, root, "merge-base", tip.Commit, head); err == nil {
		if base, err = ReadTree(ctx, root, id); err != nil {
			return nil, err
		}
		before, _ = base.Record(ctx) // one that can't be read has no entries
	}
	var out []session.Rename
	for _, r := range record.Entries {
		k := kindOf(r)
		if tip.has(k, r.Old) && !tip.has(k, r.New) {
			continue
		}
		if base != nil && base.has(k, r.Old) && before.Lookup(r.Kind, r.Old) != "" {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}

// branchCommits returns the commits of head that tip doesn't have, parents
// first, and the commits they start from.
func branchCommits(ctx context.Context, root, tip, head string) (own, from []*commit, err error) {
	out, err := gitx.History(ctx, root, "rev-list", "--topo-order", "--reverse", head, "^"+tip)
	if err != nil || out == "" {
		return nil, nil, err
	}
	if own, err = readCommits(ctx, root, strings.Fields(out)); err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	for _, c := range own {
		seen[c.id] = true
	}
	var ids []string
	for _, c := range own {
		for _, p := range c.parents {
			if !seen[p] {
				seen[p] = true
				ids = append(ids, p)
			}
		}
	}
	from, err = readCommits(ctx, root, ids)
	return own, from, err
}

func readCommits(ctx context.Context, root string, ids []string) ([]*commit, error) {
	raw, err := gitx.ReadCommits(ctx, root, ids)
	if err != nil {
		return nil, err
	}
	out := make([]*commit, 0, len(ids))
	for _, id := range ids {
		c := &commit{id: id}
		head, message, _ := bytes.Cut(raw[id], []byte("\n\n"))
		c.message = append([]byte("\n"), message...)
		for _, line := range strings.Split(string(head), "\n") {
			key, value, _ := strings.Cut(line, " ")
			switch key {
			case "tree":
				c.tree = value
			case "parent":
				c.parents = append(c.parents, value)
			case "author", "committer", "encoding":
				c.ident = append(c.ident, line)
			}
			// Others don't hold for a copy, such as the signature.
		}
		out = append(out, c)
	}
	return out, nil
}

func (c *commit) subject() string {
	first, _, _ := strings.Cut(strings.TrimSpace(string(c.message)), "\n")
	return first
}

// write stores the copy of c with the tree given.
func (c *commit) write(ctx context.Context, root, tree string, parents []string) error {
	var b bytes.Buffer
	b.WriteString("tree " + tree + "\n")
	for _, p := range parents {
		b.WriteString("parent " + p + "\n")
	}
	for _, line := range c.ident {
		b.WriteString(line + "\n")
	}
	b.Write(c.message)
	var err error
	c.copy, err = gitx.WriteCommit(ctx, root, b.Bytes())
	c.copyTree = tree
	return err
}

// copier applies the rename step to commits. What becomes of a file depends only
// on its path and content, and never on the commit it is in: two copies differ
// only where the commits do.
type copier struct {
	dir, prefix string
	tip         *Tree
	record      session.Renames // tip's
	moves       map[string]string
	news        map[string]bool // the items' new paths
	sc          *namecheck.Scanner
	ids         map[string]string // the new blob by path and blob, for each file that was looked at
	records     map[string]recordFile
	places      map[string]bool
}

// recordFile is a record of renames in one commit, and what the copy has.
type recordFile struct {
	entries []session.Rename
	unknown []string // the entries that don't count, without blanks
	blob    string   // "" without one
	broken  bool     // it can't be read
	id      string   // the copy's
}

// prepare works out what becomes of each file, and reports whether any of the
// commits has an old name.
func (c *copier) prepare(ctx context.Context, renames []session.Rename, own, from []*commit, o *RedoOptions) (bool, error) {
	names := map[namecheck.Kind]map[string]string{namecheck.Project: {}, namecheck.Area: {}}
	for _, r := range renames {
		k := kindOf(r)
		names[k][r.Old] = r.New
		c.moves[k.Path(r.Old)] = k.Path(r.New)
		c.news[k.Path(r.New)] = true
	}
	var files []gitx.TreeEntry
	for _, f := range from {
		list, err := gitx.ListTree(ctx, c.dir, f.id)
		if err != nil {
			return false, err
		}
		files = append(files, list...)
	}
	ids := make([]string, len(own))
	for i, o := range own {
		ids[i] = o.id
	}
	added, err := gitx.AddedFiles(ctx, c.dir, ids)
	if err != nil {
		return false, err
	}
	files = append(files, added...)

	all := &Tree{notes: map[string][]string{}, paths: slices.Clone(c.tip.paths)}
	for i := range files {
		if rel, ok := strings.CutPrefix(files[i].Path, c.prefix); ok {
			all.paths = append(all.paths, rel)
		}
	}
	slices.Sort(all.paths)
	all.paths = slices.Compact(all.paths)
	for _, p := range all.paths {
		if namecheck.IsMarkdown(p) {
			key := namecheck.NoteKey(p)
			all.notes[key] = append(all.notes[key], p)
		}
	}
	c.sc = &namecheck.Scanner{Names: names, Markdown: all.notes, Indexes: c.tip.indexes(o.Indexes), ParseIndex: o.ParseIndex,
		Entries: map[namecheck.Kind][]string{namecheck.Project: all.entries("projects"), namecheck.Area: all.entries("areas")}}
	if err := c.rewrite(ctx, files); err != nil {
		return false, err
	}
	return slices.ContainsFunc(files, func(e gitx.TreeEntry) bool { return c.renamed(e) != e }), nil
}

// rewrite stores the new content of each of the files that has a use.
func (c *copier) rewrite(ctx context.Context, files []gitx.TreeEntry) error {
	var ids, rels []string
	for i := range files {
		e := &files[i]
		rel, ok := strings.CutPrefix(e.Path, c.prefix)
		if !ok || !e.Regular() || !c.sc.Reads(rel) {
			continue
		}
		key := rel + "\x00" + e.ID
		if _, ok := c.ids[key]; ok {
			continue
		}
		c.ids[key] = e.ID
		ids, rels = append(ids, e.ID), append(rels, rel)
	}
	var keys []string
	var contents [][]byte
	err := gitx.ReadBlobs(ctx, c.dir, ids, func(i int, size int64, r io.Reader) error {
		if size > namecheck.MaxFileBytes {
			return nil
		}
		data, err := io.ReadAll(r)
		if err != nil {
			return err
		}
		if out, uses := c.sc.Rewrite(rels[i], data); len(uses) > 0 {
			keys, contents = append(keys, rels[i]+"\x00"+ids[i]), append(contents, out)
		}
		return nil
	})
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "cg-rename-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	stored, err := gitx.WriteBlobs(ctx, c.dir, tmp, contents)
	for i, id := range stored {
		c.ids[keys[i]] = id
	}
	return err
}

// renamed is what becomes of a file.
func (c *copier) renamed(e gitx.TreeEntry) gitx.TreeEntry {
	rel, ok := strings.CutPrefix(e.Path, c.prefix)
	if !ok {
		return e
	}
	if id := c.ids[rel+"\x00"+e.ID]; id != "" && e.Regular() {
		e.ID = id
	}
	e.Path = c.prefix + mover(c.moves)(rel)
	return e
}

// copyAll copies the commits, those the branch starts from first.
func (c *copier) copyAll(ctx context.Context, own, from []*commit) error {
	tmp, err := os.MkdirTemp("", "cg-rename-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	index := &gitx.TreeIndex{Dir: c.dir, File: filepath.Join(tmp, "index")}
	var last map[string]gitx.TreeEntry // what the index has
	byID := map[string]*commit{}
	for i, one := range slices.Concat(from, own) {
		if last == nil {
			if err := index.Read(ctx, one.id); err != nil {
				return err
			}
			if last, err = entries(ctx, c.dir, one.id); err != nil {
				return err
			}
		}
		list, err := gitx.ListTree(ctx, c.dir, one.id)
		if err != nil {
			return err
		}
		want, err := c.tree(ctx, one, list)
		if err != nil {
			return err
		}
		var parents []string
		if i < len(from) {
			// So that git finds where the copies and the landing branch part.
			parents = []string{one.id}
		} else {
			own := !slices.ContainsFunc(one.parents, func(p string) bool { return byID[p].record.blob == one.record.blob })
			if one.record.broken && own {
				return &NotRedoneError{"commit " + one.id[:7] + " has a record of renames that can't be read"}
			}
			if err := c.renamesOtherwise(one, byID); err != nil {
				return err
			}
			if err := takesBack(one, byID); err != nil {
				return err
			}
			for _, p := range one.parents {
				parents = append(parents, byID[p].copy)
			}
		}
		tree, err := c.store(ctx, index, last, want)
		if err != nil {
			return err
		}
		last = want
		if err := one.write(ctx, c.dir, tree, parents); err != nil {
			return err
		}
		byID[one.id] = one
	}
	return nil
}

// renamesOtherwise fails when a commit of the branch adds an entry whose old name
// has another new name on the landing branch: only one of them can stay.
func (c *copier) renamesOtherwise(one *commit, byID map[string]*commit) error {
	for _, r := range one.record.entries {
		renamed := c.record.Lookup(r.Kind, r.Old)
		if renamed == "" || renamed == r.New || slices.ContainsFunc(one.parents, func(p string) bool { return slices.Contains(byID[p].record.entries, r) }) {
			continue
		}
		return &NotRedoneError{"commit " + one.id[:7] + " records another new name for " + session.Quote(r.Old) + " than the landing branch"}
	}
	return nil
}

// takesBack fails when a commit of the branch removes a rename from the record,
// as a revert of the rename does: its other changes belong to the old names. An
// entry this cg doesn't know can be a rename too.
func takesBack(one *commit, byID map[string]*commit) error {
	if len(one.parents) == 0 {
		return nil
	}
	parents := make([]recordFile, 0, len(one.parents))
	for _, p := range one.parents {
		parents = append(parents, byID[p].record)
	}
	if removes(one.record.entries, parents, func(r *recordFile) []session.Rename { return r.entries }) {
		return &NotRedoneError{"commit " + one.id[:7] + " takes a rename back"}
	}
	if removes(one.record.unknown, parents, func(r *recordFile) []string { return r.unknown }) {
		return &NotRedoneError{"commit " + one.id[:7] + " removes or changes an entry of the record of renames that this version of cg doesn't know"}
	}
	return nil
}

// tree is what the copy of one has: the files in list under their new names, and
// the record.
func (c *copier) tree(ctx context.Context, one *commit, list []gitx.TreeEntry) (map[string]gitx.TreeEntry, error) {
	want := make(map[string]gitx.TreeEntry, len(list)+1)
	recordPath := c.prefix + session.RenamesFile
	var record gitx.TreeEntry
	joined := false // a file came to a folder that is there under its new name too
	for _, e := range list {
		if e.Path == recordPath {
			record = e
			continue
		}
		n := c.renamed(e)
		if other, there := want[n.Path]; there {
			if other != n {
				return nil, both(one, n.Path)
			}
			joined = true
		}
		want[n.Path] = n
		if c.isNew(n.Path) {
			c.places[n.Path] = true
			joined = joined || n.Path != e.Path
		}
	}
	if joined {
		for p := range want {
			for i := range len(p) {
				if p[i] != '/' {
					continue
				}
				if _, file := want[p[:i]]; file {
					return nil, both(one, p[:i])
				}
			}
		}
	}
	r, err := c.recordOf(ctx, record)
	if err != nil {
		return nil, err
	}
	one.record = r
	want[recordPath] = gitx.TreeEntry{Mode: "100644", ID: r.id, Path: recordPath}
	return want, nil
}

func both(one *commit, p string) error {
	return &NotRedoneError{"commit " + one.id[:7] + " has a file under the old and the new name, with different content (" + session.QuotePath(p) + ")"}
}

// isNew reports whether p, from the top of the repository, is in an item under
// its new name.
func (c *copier) isNew(p string) bool {
	rel, ok := strings.CutPrefix(p, c.prefix)
	return ok && c.news[itemPath(rel)]
}

// recordOf reads the record of a commit and returns it with the one that its copy
// gets: that of the landing branch, with what only the commit's has.
func (c *copier) recordOf(ctx context.Context, e gitx.TreeEntry) (recordFile, error) {
	if r, ok := c.records[e.ID]; ok {
		return r, nil
	}
	r := recordFile{blob: e.ID, broken: e.ID != ""}
	var parsed session.Renames
	if e.Regular() {
		err := gitx.ReadBlobs(ctx, c.dir, []string{e.ID}, func(_ int, size int64, rd io.Reader) error {
			if size > session.MaxRenamesBytes {
				return nil
			}
			data, err := io.ReadAll(rd)
			if err != nil {
				return err
			}
			if p, err := session.ParseRenames(data); err == nil {
				parsed, r.broken = p, false
			}
			return nil
		})
		if err != nil {
			return r, err
		}
	}
	r.entries = parsed.Entries
	joined := session.Renames{Entries: slices.Clone(c.record.Entries), Ignored: slices.Clone(c.record.Ignored)}
	has := map[string]bool{}
	for _, one := range c.record.Ignored {
		has[compact(one)] = true
	}
	for _, one := range parsed.Entries {
		joined.Add(one)
	}
	for _, one := range parsed.Ignored {
		key := compact(one)
		r.unknown = append(r.unknown, key)
		if !has[key] {
			has[key] = true
			joined.Ignored = append(joined.Ignored, one)
		}
	}
	if len(joined.Entries) == len(c.record.Entries) && len(joined.Ignored) == len(c.record.Ignored) {
		r.id = c.tip.files[session.RenamesFile].ID
	} else {
		data, err := joined.Marshal()
		if err != nil {
			return r, &NotRedoneError{"its record of renames and the landing branch's can't be joined: " + err.Error()}
		}
		tmp, err := os.MkdirTemp("", "cg-rename-")
		if err != nil {
			return r, err
		}
		defer func() { _ = os.RemoveAll(tmp) }()
		ids, err := gitx.WriteBlobs(ctx, c.dir, tmp, [][]byte{data})
		if err != nil {
			return r, err
		}
		r.id = ids[0]
	}
	c.records[e.ID] = r
	return r, nil
}

// removes reports whether left lacks one of the entries that all the parents'
// records have.
func removes[E comparable](left []E, parents []recordFile, list func(*recordFile) []E) bool {
	count := map[E]int{}
	for i := range parents {
		seen := map[E]bool{}
		for _, e := range list(&parents[i]) {
			if !seen[e] {
				seen[e] = true
				count[e]++
			}
		}
	}
	for _, e := range left {
		delete(count, e)
	}
	for _, n := range count {
		if n == len(parents) {
			return true
		}
	}
	return false
}

// compact is a value of the record, which is valid JSON, without blanks.
func compact(raw json.RawMessage) string {
	var b bytes.Buffer
	_ = jsonx.Compact(&b, raw)
	return b.String()
}

// store makes the tree want from the last one, and checks that git took all of
// it: it can leave out a path it refuses without an error.
func (c *copier) store(ctx context.Context, index *gitx.TreeIndex, last, want map[string]gitx.TreeEntry) (string, error) {
	var remove []string
	var add []gitx.TreeEntry
	for p := range last {
		if _, stays := want[p]; !stays {
			remove = append(remove, p)
		}
	}
	for p, e := range want {
		if last[p] != e {
			add = append(add, e)
		}
	}
	tree, err := index.Edit(ctx, remove, add)
	if err != nil {
		return "", err
	}
	has, err := entries(ctx, c.dir, tree)
	if err != nil {
		return "", err
	}
	if len(has) != len(want) {
		return "", errors.New("git didn't take every file into a copy")
	}
	for p, e := range want {
		if has[p] != e {
			return "", errors.New("git didn't take a file into a copy: " + session.QuotePath(p))
		}
	}
	return tree, nil
}

// pick sorts the copies into those to apply and those to leave out.
func (c *copier) pick(ctx context.Context, res *Redone, own, from []*commit, head string) error {
	byID := map[string]*commit{}
	for _, one := range slices.Concat(from, own) {
		byID[one.id] = one
	}
	was, err := c.notLanded(ctx, head)
	if err != nil {
		return err
	}
	is, err := c.notLanded(ctx, byID[head].copy)
	if err != nil {
		return err
	}
	for _, one := range own {
		if len(one.parents) > 1 {
			res.Merges = true
			res.LeftOut = append(res.LeftOut, Copy{Commit: one.id, Subject: one.subject(), Why: "it is a merge, and a rebase keeps none"})
			continue
		}
		n := Copy{Commit: one.id, ID: one.copy, Subject: one.subject()}
		empty := false // before the renames, as after git commit --allow-empty
		if len(one.parents) == 1 {
			p := byID[one.parents[0]]
			empty = p.tree == one.tree
			if !empty && p.copyTree == one.copyTree {
				n.Why = "it only makes or undoes these renames"
			}
		}
		if n.Why == "" && !empty && (!was[one.id] || !is[one.copy]) {
			n.Why = "its change is on the landing branch already"
		}
		if n.Why == "" {
			res.Picks = append(res.Picks, n)
		} else {
			res.LeftOut = append(res.LeftOut, n)
		}
	}
	for _, p := range c.tip.paths {
		if c.news[itemPath(p)] {
			c.places[c.prefix+p] = true
		}
	}
	c.places[c.prefix+session.RenamesFile] = true
	return nil
}

// notLanded lists the commits of head whose change the landing branch doesn't
// have, as git rebase finds them.
func (c *copier) notLanded(ctx context.Context, head string) (map[string]bool, error) {
	out, err := gitx.History(ctx, c.dir, "rev-list", "--cherry-pick", "--right-only", "--no-merges", c.tip.Commit+"..."+head)
	if err != nil {
		return nil, err
	}
	list := map[string]bool{}
	for _, id := range strings.Fields(out) {
		list[id] = true
	}
	return list, nil
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// InTheWay lists what is in the checkout with its top at dir, isn't tracked by
// git, and is where the landed branch can have a file under a new name. git
// replaces an ignored file without a word.
func (r *Redone) InTheWay(ctx context.Context, dir string) ([]string, error) {
	var found []string
	for _, p := range r.places {
		at, err := occupant(dir, place{to: p})
		if err != nil {
			return nil, errors.New(cmp.Or(errText(bare(err)), "cg can't look at a file there"))
		}
		if at != "" && !slices.Contains(found, at) {
			found = append(found, at)
		}
	}
	if len(found) == 0 {
		return nil, nil
	}
	out, err := gitx.RunRaw(ctx, dir, "ls-files", "-z")
	if err != nil {
		return nil, errors.New("git can't list the files it tracks")
	}
	tracked := map[string][]string{}
	for _, p := range strings.Split(string(out), "\x00") {
		tracked[strings.ToLower(p)] = append(tracked[strings.ToLower(p)], p)
	}
	return slices.DeleteFunc(found, func(p string) bool {
		// The same file under another spelling is tracked too.
		return slices.ContainsFunc(tracked[strings.ToLower(p)], func(t string) bool {
			a, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(p)))
			if err != nil {
				return false
			}
			b, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(t)))
			return err == nil && os.SameFile(a, b)
		})
	}), nil
}

package namecheck

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/session"
)

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("creating a link on Windows needs a privilege: %v", err)
		}
		t.Fatal(err)
	}
}

// find runs Find on the checkouts at dirs, the first being the caller's own.
func find(indexes map[string]string, dirs ...string) *Result {
	o := &Options{Indexes: indexes, ParseIndex: func(io.Reader) ([]IndexRow, error) { return nil, nil }}
	for i, d := range dirs {
		o.Checkouts = append(o.Checkouts, session.Checkout{Dir: d, Own: i == 0})
	}
	return Find(o)
}

func item(t *testing.T, r *Result, k Kind, name string) *Item {
	t.Helper()
	for _, it := range r.Items {
		if it.Kind == k && it.Name == name {
			return it
		}
	}
	t.Fatalf("no %s %q in %d items", k, name, len(r.Items))
	return nil
}

func itemNames(r *Result) []string {
	out := make([]string, 0, len(r.Items))
	for _, it := range r.Items {
		out = append(out, it.Kind.String()+" "+it.Name)
	}
	return out
}

// refLines gives an item's references as "file:line form;form".
func refLines(it *Item) []string {
	out := make([]string, 0, len(it.Refs))
	for _, r := range it.Refs {
		out = append(out, r.File+":"+strconv.Itoa(r.Line)+" "+strings.Join(r.Forms, ";"))
	}
	return out
}

func reasons(r *Result) map[string]string {
	out := map[string]string{}
	for _, u := range r.Unread {
		out[u.Path] = u.Reason
	}
	return out
}

func TestPropose(t *testing.T) {
	for in, want := range map[string]string{
		"My Project":                    "my-project",
		"Ops":                           "ops",
		"Foo  &  Bar!":                  "foo-bar",
		"_archive":                      "archive",
		"--x.-.":                        "x",
		"a_b.c":                         "a_b.c",
		"Café":                          "caf",
		"###":                           "",
		"CON":                           "con",
		strings.Repeat("a", 63) + " bc": strings.Repeat("a", 63),
		strings.Repeat("A", 70):         strings.Repeat("a", 64),
	} {
		if got := Propose(in); got != want {
			t.Errorf("Propose(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFindItems(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/My Project/README.md", "x")
	write(t, root, "projects/good/README.md", "x")
	write(t, root, "projects/TODO.md", "x")
	write(t, root, "projects/A File.md", "x")
	write(t, root, "projects/.obsidian/app.json", "x")
	write(t, root, "projects/.paused/resume.md", "x")
	write(t, root, "areas/Ops.md", "x")
	write(t, root, "areas/good.md", "x")
	write(t, root, "areas/INDEX.md", "x")
	write(t, root, "areas/._Ops.md", "x")
	write(t, root, "areas/.md", "x")
	write(t, root, "areas/.hidden.md", "x")
	write(t, root, "areas/Notes.txt", "x")
	write(t, root, "areas/Folder.md/x", "x")

	r := find(nil, root)
	want := []string{"project .paused", "project My Project", "area .hidden", "area Ops"}
	if got := itemNames(r); !reflect.DeepEqual(got, want) {
		t.Fatalf("items = %q, want %q", got, want)
	}
	if p := item(t, r, Project, "My Project"); p.Proposal != "my-project" || p.Holders[0].Paused {
		t.Errorf("My Project: %+v", p)
	}
	if !item(t, r, Project, ".paused").Holders[0].Paused {
		t.Error(".paused isn't marked paused")
	}
	if a := item(t, r, Area, "Ops"); a.Proposal != "ops" {
		t.Errorf("Ops on this file system: %+v", a)
	}
}

func TestFindSkipsConfiguredAreasIndex(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	write(t, root, "areas/All Areas.md", "x")
	write(t, other, "areas/Overview.md", "x")
	write(t, other, ".cg.json", `{"indexes":{"areas":"areas/Overview.md"}}`)
	r := find(map[string]string{"areas": "./areas/All Areas.md"}, root, other)
	if len(r.Items) != 0 {
		t.Fatalf("items = %q", itemNames(r))
	}
}

func TestProposalBlocked(t *testing.T) {
	for name, tc := range map[string]struct {
		entries []string
		item    string
		kind    Kind
		blocked string // "" when the proposal stands
	}{
		"same proposal":        {[]string{"projects/My Project/x", "projects/my+project/x"}, "My Project", Project, "would get"},
		"existing folder":      {[]string{"projects/My Project/x", "projects/my-project/x"}, "My Project", Project, "is taken"},
		"existing, other case": {[]string{"projects/My Project/x", "projects/My-Project"}, "My Project", Project, "is taken"},
		"areas index":          {[]string{"areas/_index.md", "areas/INDEX.md"}, "_index", Area, "is taken"},
		"existing area":        {[]string{"areas/My Ops.md", "areas/my-ops.md"}, "My Ops", Area, "is taken"},
		"nothing left":         {[]string{"projects/###/x"}, "###", Project, "nothing in it"},
		"longer name":          {[]string{"projects/My Project/x", "projects/my-project-2/x"}, "My Project", Project, ""},
		"other kind":           {[]string{"projects/Ops/x", "areas/ops.md"}, "Ops", Project, ""},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for _, e := range tc.entries {
				write(t, root, e, "x")
			}
			it := item(t, find(nil, root), tc.kind, tc.item)
			if (tc.blocked == "") != (it.Proposal != "") || !strings.Contains(it.Blocked, tc.blocked) {
				t.Errorf("proposal %q, blocked %q, want blocked %q", it.Proposal, it.Blocked, tc.blocked)
			}
		})
	}
	if runtime.GOOS != "windows" { // which can't create the folder
		root := t.TempDir()
		write(t, root, "projects/CON/x", "x")
		if it := item(t, find(nil, root), Project, "CON"); it.Proposal != "" || !strings.Contains(it.Blocked, "either") {
			t.Errorf("CON: %+v", it)
		}
	}
}

func TestFindAcrossCheckouts(t *testing.T) {
	a, b, c := t.TempDir(), t.TempDir(), t.TempDir()
	for _, d := range []string{a, b} {
		write(t, d, "projects/My Project/README.md", "x")
		write(t, d, "notes/n.md", "one\n[p](../projects/My%20Project/)\n")
	}
	write(t, b, "projects/My Project/resume.md", "x")
	write(t, b, "notes/n.md", "\n\none\n[p](../projects/My%20Project/)\nonly here [q](../projects/My%20Project/)\n")
	write(t, c, "projects/my-project/README.md", "x")
	write(t, c, "projects/Only C/README.md", "x")
	write(t, c, "notes/n.md", "stale [p](../projects/My%20Project/)\n")

	r := find(nil, a, b, c, filepath.Join(c, "gone"))
	it := item(t, r, Project, "My Project")
	if want := []Holder{{Dir: a}, {Dir: b, Paused: true}}; !reflect.DeepEqual(it.Holders, want) {
		t.Errorf("holders = %+v", it.Holders)
	}
	if it.Proposal != "my-project" || len(it.Notes) != 1 || !strings.Contains(it.Notes[0], c) {
		t.Errorf("proposal %q, notes %q", it.Proposal, it.Notes)
	}
	want := []Reference{
		{Dir: a, File: "notes/n.md", Line: 2, Forms: []string{"link"}},
		{Dir: b, File: "notes/n.md", Line: 5, Forms: []string{"link"}},
	}
	if !reflect.DeepEqual(it.Refs, want) {
		t.Errorf("refs = %+v", it.Refs)
	}
	if h := item(t, r, Project, "Only C").Holders; len(h) != 1 || h[0].Dir != c {
		t.Errorf("Only C: %+v", h)
	}
	if len(r.Unread) != 0 {
		t.Errorf("unread = %+v", r.Unread)
	}

	// A checkout that holds the item and can't take the name blocks it.
	write(t, b, "projects/my-project/README.md", "x")
	it = item(t, find(nil, a, b), Project, "My Project")
	if it.Proposal != "" || !strings.Contains(it.Blocked, b) {
		t.Errorf("proposal %q, blocked %q", it.Proposal, it.Blocked)
	}
}

func TestLinkForms(t *testing.T) {
	for line, want := range map[string]bool{
		`[x](../projects/My%20Project/)`:                         true,
		`[x](../projects/My%20Project)`:                          true,
		`[x](../projects/My%20Project/README.md#part)`:           true,
		`[x](<../projects/My Project/README.md>)`:                true,
		`[x](../projects/My Project/README.md)`:                  true,
		`[x](../projects/My Project/ "A title")`:                 true,
		`[x](../projects/My%20Project/ 'It (is) one)')`:          true,
		`![x](../projects/My%20Project/a.png)`:                   true,
		`a [y](z) b [x](../projects/My%20Project/) c`:            true,
		`[x](/projects/My%20Project/)`:                           true,
		`[x](./.././projects//My%20Project/)`:                    true,
		`[x]: ../projects/My%20Project/README.md "T"`:            true,
		`> [x]: <../projects/My Project/>`:                       true,
		`- [x]: ../projects/My%20Project/`:                       true,
		`      [x]: ../projects/My%20Project/`:                   true,
		`[x](../projects/My%20Project/100% done.md)`:             true,
		`[^1]: ../projects/My%20Project/README.md`:               false,
		`[x](../projects/My%20Project%202/)`:                     false,
		`[x](../projects/my%20project/)`:                         false,
		`[x](https://example.com/projects/My%20Project/)`:        false,
		`[x](//example.com/projects/My%20Project/)`:              false,
		`[x](../../projects/My%20Project/)`:                      false,
		`[x](projects/My%20Project/)`:                            false,
		`../projects/My Project/ in plain text`:                  false,
		`[[My Project]]`:                                         false,
		`[x](../projects/My%20Project/../good/)`:                 false,
		`[x](../projects/My%20Project/` + strings.Repeat("a", 9): false,
	} {
		t.Run(line, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, "projects/My Project/README.md", "x")
			write(t, root, "notes/n.md", "first\r\n"+line+"\r\nlast\r\n")
			got := refLines(item(t, find(nil, root), Project, "My Project"))
			if want != reflect.DeepEqual(got, []string{"notes/n.md:2 link"}) || !want && len(got) > 0 {
				t.Errorf("refs = %q, want listed %v", got, want)
			}
		})
	}
}

func TestLinkParentheses(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/Foo (old)/README.md", "x")
	write(t, root, "notes/n.md", "[x](../projects/Foo (old)/)\n[x](../projects/Foo (old))\n[x](../projects/Foo%20\\(old\\)/)\n"+
		"[x](../projects/Foo%20%28old%29/ (title))\n[x](../projects/Foo/ (old))\n")
	got := refLines(item(t, find(nil, root), Project, "Foo (old)"))
	want := []string{"notes/n.md:1 link", "notes/n.md:2 link", "notes/n.md:3 link", "notes/n.md:4 link"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("refs = %q", got)
	}
}

// A link that doesn't spell the project's name survives the rename.
func TestLinksInsideTheProject(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/My Project/README.md", "[t](todo.md)\n[t](./sub/x.md)\n[t](../My%20Project/todo.md)\n[g](../good/)\n")
	got := refLines(item(t, find(nil, root), Project, "My Project"))
	if want := []string{"projects/My Project/README.md:3 link"}; !reflect.DeepEqual(got, want) {
		t.Errorf("refs = %q, want %q", got, want)
	}
}

func TestAreaReferences(t *testing.T) {
	root := t.TempDir()
	write(t, root, "areas/Ops.md", "[self](Ops.md#top)\n")
	write(t, root, "areas/INDEX.md", "| Ops | Tags |\n|---|---|\n| [x](Ops.md) | a |\n| `Ops` | b |\n| Ops | c |\n| Ops team | d |\nOps\n")
	write(t, root, "ideas/flow.md", "---\ntitle: x\nareas: [home, Ops]\n---\n")
	write(t, root, "ideas/block.md", "---\nareas:\n  - home\n  - \"Ops\"\n---\n")
	write(t, root, "ideas/scalar.md", "\ufeff---\r\nareas: home, Ops\r\n---\r\n")
	write(t, root, "ideas/case.md", "---\nareas: [ops]\n---\n")
	write(t, root, "ideas/tags.md", "---\ntags: [Ops]\n---\n")
	write(t, root, "ideas/rule.md", "---\nareas: Ops\n")
	write(t, root, "ideas/meta.md", "# T\n\n## Meta\n\n- **Areas:** `home`, `Ops` (Ops)\n- **Tags:** Ops\n\n## Body\n\n- **Areas:** Ops\n")
	write(t, root, "ideas/wrapped.md", "## Meta\n- **Areas:** home,\n  Ops <!-- Ops -->\n- **Tags:** x\n  Ops\n")
	write(t, root, "ideas/nested.md", "## Meta\n- **Areas:**\n  - home\n  - `Ops`\n  - **Tags:** x\n  - Ops\n")
	write(t, root, "ideas/alias.md", "---\nx: &a [Ops]\nareas: *a\n---\n")
	write(t, root, "ideas/alias2.md", "---\nx: &a Ops\nareas: [home, *a]\n---\n")
	write(t, root, "ideas/twice.md", "---\nareas: Ops\nareas: Ops\n---\n")
	write(t, root, "ideas/directive.md", "---\n%TAG ! x\nareas: Ops\n---\n")
	write(t, root, "ideas/broken.md", "---\nareas: [Ops\n---\n")
	r := find(nil, root)
	got := refLines(item(t, r, Area, "Ops"))
	want := []string{
		"areas/INDEX.md:3 link", "areas/INDEX.md:4 areas index", "areas/INDEX.md:5 areas index",
		"areas/Ops.md:1 link",
		"ideas/alias.md:2 areas field", "ideas/alias2.md:2 areas field", "ideas/block.md:4 areas field", "ideas/flow.md:3 areas field", "ideas/meta.md:5 areas field",
		"ideas/nested.md:4 areas field",
		"ideas/scalar.md:2 areas field", "ideas/twice.md:2 areas field",
		"ideas/wrapped.md:3 areas field",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("refs =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if got := reasons(r); len(got) != 3 || !strings.Contains(got["ideas/twice.md"], "more than one") || !strings.Contains(got["ideas/broken.md"], "frontmatter") ||
		!strings.Contains(got["ideas/directive.md"], "frontmatter") {
		t.Errorf("unread = %q", got)
	}
}

func TestShareKeys(t *testing.T) {
	name := strings.Repeat("a", 65)
	root := t.TempDir()
	write(t, root, "projects/"+name+"/x", "x")
	write(t, root, ".cg.json", "{\n \"other\": {\"audiences\": {\"a\": {\"projects\": {\""+name+"\": {}}}}},\n \"share\": {\"audiences\": {\"a\": {\n"+
		"  \"projects\": {\n   \"b\": {\"include\": [\""+name+"\"]},\n   \""+name+"\": {}\n }}}}\n}\n")
	if got := refLines(item(t, find(nil, root), Project, name)); !reflect.DeepEqual(got, []string{".cg.json:6 share key"}) {
		t.Errorf("refs = %q", got)
	}
}

func TestSearchLeavesOut(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/My Project/README.md", "x")
	link := "[x](/projects/My%20Project/)\n"
	for _, f := range []string{".git/a.md", "node_modules/a.md", "sub/node_modules/a.md", "nested/a.md", "a.txt", "sub/.hidden/yes.md", "YES.MD"} {
		write(t, root, f, link)
	}
	write(t, root, "nested/.git", "gitdir: x\n")
	got := refLines(item(t, find(nil, root), Project, "My Project"))
	if want := []string{"YES.MD:1 link", "sub/.hidden/yes.md:1 link"}; !reflect.DeepEqual(got, want) {
		t.Errorf("refs = %q, want %q", got, want)
	}
}

func TestNotSearchedIsReported(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	link := "[x](/projects/My%20Project/)\n"
	write(t, root, "projects/My Project/README.md", "x")
	write(t, outside, "secret.md", link)
	write(t, root, "big.md", link+strings.Repeat("a", maxFileBytes))
	write(t, root, "fits.md", link+strings.Repeat("a", maxFileBytes-len(link)))
	symlink(t, filepath.Join(outside, "secret.md"), filepath.Join(root, "linked.md"))
	symlink(t, outside, filepath.Join(root, "linkeddir"))
	symlink(t, outside, filepath.Join(root, "areas"))
	r := find(nil, root)
	if got := refLines(item(t, r, Project, "My Project")); !reflect.DeepEqual(got, []string{"fits.md:1 link"}) {
		t.Errorf("refs = %q", got)
	}
	got := reasons(r)
	for p, want := range map[string]string{"big.md": "4 MiB", "linked.md": "link", "linkeddir": "link", "areas": "link"} {
		if !strings.Contains(got[p], want) {
			t.Errorf("%s: %q, want %q", p, got[p], want)
		}
	}
	if len(r.Unread) != 4 {
		t.Errorf("unread = %+v", r.Unread)
	}
}

// A linked projects folder isn't read, so nothing in it is an item.
func TestLinkedProjectsFolder(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	write(t, outside, "My Project/README.md", "x")
	symlink(t, outside, filepath.Join(root, "projects"))
	r := find(nil, root)
	if len(r.Items) != 0 || reasons(r)["projects"] != "it is a link" {
		t.Errorf("items %q, unread %+v", itemNames(r), r.Unread)
	}
}

// A project folder that is a link counts by its name; its content isn't read.
func TestLinkedProject(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	write(t, outside, "README.md", "[x](/projects/My%20Project/)\n")
	write(t, root, "projects/good/README.md", "x")
	symlink(t, outside, filepath.Join(root, "projects", "My Project"))
	symlink(t, filepath.Join(root, "nowhere"), filepath.Join(root, "projects", "Dangling One"))
	r := find(nil, root)
	if got := itemNames(r); !reflect.DeepEqual(got, []string{"project My Project"}) || len(r.Items[0].Refs) != 0 {
		t.Errorf("items = %q", got)
	}
}

func TestOtherCheckoutConfig(t *testing.T) {
	own, linked, broken := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, own, "cfg.json", `{"indexes":{"areas":"areas/Overview.md"}}`)
	symlink(t, filepath.Join(own, "cfg.json"), filepath.Join(linked, ".cg.json"))
	write(t, linked, "areas/Overview.md", "x")
	write(t, broken, ".cg.json", "{")
	r := find(nil, own, linked, broken)
	if got := itemNames(r); !reflect.DeepEqual(got, []string{"area Overview"}) {
		t.Errorf("items = %q: the linked .cg.json was read", got)
	}
	if len(r.Unread) != 2 || r.Unread[0].Dir != linked || r.Unread[1].Reason != "it can't be parsed" {
		t.Errorf("unread = %+v", r.Unread)
	}
}

// Files a cloned workspace can plant to slow the search down.
func TestHostileContentIsFast(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	write(t, root, "projects/My Project/README.md", "x")
	write(t, other, "projects/My Project/README.md", "x")
	write(t, root, "links.md", strings.Repeat("](", 1<<19))
	write(t, root, "quotes.md", strings.Repeat("]( \"", 1<<18))
	write(t, root, "bars.md", strings.Repeat("|-", 1<<19))
	write(t, root, "text.md", strings.Repeat("some text ", maxFileBytes/10))
	write(t, root, "attributes.md", strings.Repeat(" src='a\n> srcset=\"b,", 1<<14))
	// yaml takes any of its line breaks before a directive, a CR too.
	var tags strings.Builder
	for i := range maxFileBytes / 20 {
		tags.WriteString("%TAG !a" + strconv.Itoa(i) + "! x\r")
	}
	write(t, root, "directives.md", "---\n"+tags.String()+"\n---\n")
	write(t, other, ".cg.json", strings.Repeat("[", 1<<20))
	start := time.Now()
	find(nil, root, other)
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("took %s", d)
	}
}

// Many names in one folder take time in proportion to their number.
func TestManyNamesAreFast(t *testing.T) {
	c := &checkout{Checkout: session.Checkout{Dir: "d"}, entries: map[Kind][]string{}, items: map[Kind]map[string]*Item{Project: {}, Area: {}}}
	const n = 50_000
	items := make([]*Item, 0, n)
	for i := range n {
		name := "P " + strconv.Itoa(i)
		it := &Item{Kind: Project, Name: name}
		items = append(items, it)
		c.items[Project][name] = it
		c.entries[Project] = append(c.entries[Project], name)
	}
	start := time.Now()
	propose(items, []*checkout{c})
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("took %s", d)
	}
	if got := items[n-1].Proposal; got != "p-49999" {
		t.Errorf("proposal = %q", got)
	}
}

// A reference keeps nothing of the file it is in.
func TestReferencesDontKeepFiles(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/My Project/README.md", "x")
	const files, size = 12, 1 << 20
	for i := range files {
		write(t, root, "big"+strconv.Itoa(i)+".md", "[x](projects/My%20Project/)\n"+strings.Repeat("some text ", size/10))
	}
	heap := func() uint64 {
		runtime.GC()
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return m.HeapAlloc
	}
	before := heap()
	r := find(nil, root)
	after := heap()
	if n := len(item(t, r, Project, "My Project").Refs); n != files {
		t.Errorf("%d references, want %d", n, files)
	}
	if after > before+3*size {
		t.Errorf("%d bytes kept", after-before)
	}
	runtime.KeepAlive(r)
}

func TestFoldKey(t *testing.T) {
	for _, a := range []string{"ok", "OK", "o\u212a", "\u0131", "i", "I", "\u017f", "s", "\u00c9", "\u00e9"} {
		for _, b := range []string{"ok", "i", "s", "\u00e9"} {
			if got, want := foldKey(a) == foldKey(b), strings.EqualFold(a, b); got != want {
				t.Errorf("%q and %q: same key %v, EqualFold %v", a, b, got, want)
			}
		}
	}
}

// Entries that are listed but can't be looked up take the all-clear away.
func TestUnreachableEntriesAreReported(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs folder permissions that apply")
	}
	root := t.TempDir()
	write(t, root, "projects/My Project/README.md", "x")
	write(t, root, "areas/Ops.md", "x")
	for _, d := range []string{"projects", "areas"} {
		p := filepath.Join(root, d)
		if err := os.Chmod(p, 0o444); err != nil { //nolint:gosec // readable, not searchable
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(p, 0o755) }) //nolint:gosec // a test folder
	}
	got := reasons(find(nil, root))
	for _, p := range []string{"projects/My Project", "areas/Ops.md"} {
		if !strings.Contains(got[p], "can't be read") {
			t.Errorf("%s not reported: %v", p, got)
		}
	}
}

func TestAreaIndexRows(t *testing.T) {
	root := t.TempDir()
	write(t, root, "areas/Ops.md", "x")
	write(t, root, "areas/INDEX.md", "| Ops | tools |\n|---|---|\n| `Ops` | a |\n| - | - |\n| Ops | b |\n---\n\n| Ops |\n")
	got := refLines(item(t, find(nil, root), Area, "Ops"))
	want := []string{"areas/INDEX.md:3 areas index", "areas/INDEX.md:5 areas index", "areas/INDEX.md:8 areas index"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("rows = %q, want %q", got, want)
	}
}

func TestAreaFieldMixesBackticks(t *testing.T) {
	root := t.TempDir()
	write(t, root, "areas/Ops.md", "x")
	write(t, root, "areas/Net.md", "x")
	write(t, root, "a.md", "## Meta\n\n- **Areas:** `Net` (main), Ops\n")
	r := find(nil, root)
	for _, n := range []string{"Ops", "Net"} {
		if got := refLines(item(t, r, Area, n)); !reflect.DeepEqual(got, []string{"a.md:3 areas field"}) {
			t.Errorf("%s: %q", n, got)
		}
	}
}

// "index" is never proposed for an area, also when the index is elsewhere.
func TestAreaIndexIsReserved(t *testing.T) {
	root := t.TempDir()
	write(t, root, "areas/_index.md", "x")
	if it := item(t, find(map[string]string{"areas": "docs/areas.md"}, root), Area, "_index"); it.Proposal != "" || !strings.Contains(it.Blocked, "areas index") {
		t.Errorf("proposal %q, blocked %q", it.Proposal, it.Blocked)
	}
}

// linear fails the test when run allocates far more than four times as much
// for 4n as for n. It compares memory and not times, which a busy machine
// changes: work that is repeated for each part of a file mostly copies text each time. It
// doesn't see work that allocates nothing.
func linear(t *testing.T, n int, run func(n int)) {
	t.Helper()
	allocated := func(n int) uint64 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		run(n)
		runtime.ReadMemStats(&after)
		return after.TotalAlloc - before.TotalAlloc
	}
	allocated(n) // what is set up only once isn't counted
	small, large := allocated(n), allocated(4*n)
	t.Logf("%d bytes for %d, %d bytes for %d: %.1f times", small, n, large, 4*n, float64(large)/float64(small))
	if large > 8*small {
		t.Errorf("%d bytes for %d, %d bytes for %d", small, n, large, 4*n)
	}
}

// A share key far down in a large file is found on its line, and many keys don't
// make memory grow faster than the file.
func TestManyShareKeysAreLinear(t *testing.T) {
	c := &checkout{items: map[Kind]map[string]*Item{Project: {"My Project": {}}}}
	linear(t, 100_000, func(n int) {
		data := []byte(`{"share":{"audiences":{"a":{"projects":{` + strings.Repeat("\"k\":0,\n", n) + `"My Project":0}}}}}`)
		s := newScan(c, configFile, data)
		if err := s.shareKeys(data); err != nil {
			t.Fatal(err)
		}
		if got := s.found[c.items[Project]["My Project"]][n]; len(got) != 1 {
			t.Fatalf("no key on line %d", n+1)
		}
	})
}

// A long line that uses many items isn't hashed again for each.
func TestManyItemsOnOneLineAreLinear(t *testing.T) {
	linear(t, 2_000, func(n int) {
		c := &checkout{items: map[Kind]map[string]*Item{Area: {}}}
		var line strings.Builder
		for i := range n {
			name := "P " + strconv.Itoa(i)
			c.items[Area][name] = &Item{Kind: Area, Name: name}
			line.WriteString("[x](areas/P%20" + strconv.Itoa(i) + ".md) and some more text ")
		}
		s := newScan(c, "a.md", []byte(line.String()))
		s.links()
		s.record()
		if got := len(c.items[Area]["P 0"].Refs); got != 1 {
			t.Fatalf("%d references", got)
		}
	})
}

// The time for a link doesn't depend on how deep its file is.
func TestLinksInADeepFolderAreLinear(t *testing.T) {
	c := &checkout{items: map[Kind]map[string]*Item{Project: {}, Area: {}}}
	linear(t, 4_000, func(n int) {
		newScan(c, strings.Repeat("d/", n)+"a.md", []byte(strings.Repeat("[x](a) ", n))).links()
	})
}

// A file is opened by its whole path, so files in a deep folder take longer
// each: folders below the limit are left out, and that is reported once.
func TestDepthLimit(t *testing.T) {
	root := t.TempDir()
	write(t, root, "areas/Ops.md", "x")
	last := strings.Repeat("d/", maxDepth)
	for i := range 3 {
		name := fmt.Sprintf("%d.md", i)
		write(t, root, last+name, "---\nareas: Ops\n---\n")
		write(t, root, last+"d/"+name, "---\nareas: Ops\n---\n")
		write(t, root, last+"d/d/"+name, "---\nareas: Ops\n---\n")
	}
	r := find(nil, root)
	want := []string{last + "0.md:2 areas field", last + "1.md:2 areas field", last + "2.md:2 areas field"}
	if got := refLines(item(t, r, Area, "Ops")); !reflect.DeepEqual(got, want) {
		t.Errorf("refs = %q, want %q", got, want)
	}
	if got := reasons(r); len(got) != 1 || got[last+"d"] != "it is more than 64 folders deep" {
		t.Errorf("unread = %q", got)
	}
}

// Where a worktree was, a link isn't followed, whether git calls the worktree
// prunable or locked; an ordinary worktree can be reached through one.
func TestLinkWhereAWorktreeWas(t *testing.T) {
	for _, tc := range []struct {
		name     string
		c        session.Checkout
		worktree bool // the link leads to a worktree
		reported bool
	}{
		{"prunable", session.Checkout{Prunable: true}, false, true},
		{"prunable, another worktree", session.Checkout{Prunable: true}, true, true},
		{"locked", session.Checkout{Locked: true}, false, true},
		{"locked and there", session.Checkout{Locked: true}, true, false},
		{"ordinary", session.Checkout{}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			own, other := t.TempDir(), t.TempDir()
			write(t, other, "projects/My Project/README.md", "x")
			if tc.worktree {
				write(t, other, ".git", "gitdir: x")
			}
			link := filepath.Join(own, "wt")
			symlink(t, other, link)
			tc.c.Dir, tc.c.Top = link, link
			r := Find(&Options{Checkouts: []session.Checkout{{Dir: own, Own: true}, tc.c}})
			if reported := len(r.Unread) == 1 && r.Unread[0].Reason == "it is a link"; reported != tc.reported || (len(r.Items) == 0) != tc.reported {
				t.Errorf("items %q, unread %+v", itemNames(r), r.Unread)
			}
		})
	}
}

// Another worktree whose folder is missing is reported, unless git knows why.
func TestMissingWorktree(t *testing.T) {
	own := t.TempDir()
	gone := filepath.Join(own, "gone")
	for _, tc := range []struct {
		c    session.Checkout
		want int
	}{
		{session.Checkout{}, 1},
		{session.Checkout{Prunable: true}, 0},
		{session.Checkout{Locked: true}, 0},
		{session.Checkout{Misread: true}, 1},
		{session.Checkout{Misread: true, Locked: true}, 1},
		{session.Checkout{Misread: true, Prunable: true}, 0},
	} {
		tc.c.Dir, tc.c.Top = gone, gone
		r := Find(&Options{Checkouts: []session.Checkout{{Dir: own, Own: true}, tc.c}})
		if len(r.Unread) != tc.want {
			t.Errorf("%+v: unread = %+v, want %d", tc.c, r.Unread, tc.want)
		}
	}
	if runtime.GOOS == "windows" {
		return // what follows fails in another way there
	}
	// Not there, or just out of reach? git says prunable for both.
	far := filepath.Join(own, strings.Repeat("x", 300))
	r := Find(&Options{Checkouts: []session.Checkout{{Dir: own, Own: true}, {Dir: far, Top: far, Prunable: true}}})
	if len(r.Unread) != 1 || !strings.HasPrefix(r.Unread[0].Reason, "it can't be read") {
		t.Errorf("out of reach: unread = %+v", r.Unread)
	}
	shut := filepath.Join(t.TempDir(), "shut")
	write(t, shut, "projects/My Project/README.md", "x")
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o700) }) //nolint:gosec // a test folder
	if _, err := os.ReadDir(shut); err == nil {
		t.Skip("root can read any folder")
	}
	r = Find(&Options{Checkouts: []session.Checkout{{Dir: own, Own: true}, {Dir: shut, Top: shut, Prunable: true}}})
	if len(r.Unread) != 1 || r.Unread[0].Path != "" || !strings.HasPrefix(r.Unread[0].Reason, "it can't be read") {
		t.Errorf("a folder that can't be looked into: unread = %+v", r.Unread)
	}
}

// Large frontmatter isn't given to the YAML parser, and that is reported; the
// rest of the file is searched.
func TestFrontmatterLimit(t *testing.T) {
	root := t.TempDir()
	write(t, root, "areas/Ops.md", "x")
	front := func(n int) string {
		head := "areas: Ops\nx: "
		return "---\n" + head + strings.Repeat("a", n-len(head)) + "\n---\n[x](areas/Ops.md)\n"
	}
	write(t, root, "fits.md", front(maxFrontmatterBytes))
	write(t, root, "large.md", front(maxFrontmatterBytes+1))
	r := find(nil, root)
	want := []string{"fits.md:2 areas field", "fits.md:5 link", "large.md:5 link"}
	if got := refLines(item(t, r, Area, "Ops")); !reflect.DeepEqual(got, want) {
		t.Errorf("refs = %q, want %q", got, want)
	}
	if got := reasons(r); len(got) != 1 || !strings.Contains(got["large.md"], "only its frontmatter wasn't searched: it is larger than 64 KiB") {
		t.Errorf("unread = %q", got)
	}
}

// A value that many elements of an areas list stand for is read once.
func TestAliasesAreLinear(t *testing.T) {
	c := &checkout{items: map[Kind]map[string]*Item{Project: {}, Area: {}}}
	linear(t, 3_000, func(n int) {
		text := "---\na: &a \"" + strings.Repeat(" ", n) + "\"\nareas: [" + strings.Repeat("*a,", n) + "]\n---\n"
		if err := newScan(c, "a.md", []byte(text)).areasField(); err != nil {
			t.Fatal(err)
		}
	})
}

// A folder name can end in what looks like a link title.
func TestLinkToANameEndingInQuotes(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/The 'Old'/README.md", "x")
	write(t, root, "projects/The X/README.md", "x")
	write(t, root, "notes/n.md", "[x](../projects/The 'Old')\n[x](../projects/The X 'Old')\n")
	r := find(nil, root)
	for name, want := range map[string]string{"The 'Old'": "notes/n.md:1 link", "The X": "notes/n.md:2 link"} {
		if got := refLines(item(t, r, Project, name)); !reflect.DeepEqual(got, []string{want}) {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestShareKeysInAnyCase(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/My Project/x", "x")
	write(t, root, ".cg.json", `{"n":1e999,"Share":{"Audiences":{"a":{"Projects":{"My Project":{}}}}}}`)
	if got := refLines(item(t, find(nil, root), Project, "My Project")); !reflect.DeepEqual(got, []string{".cg.json:1 share key"}) {
		t.Errorf("refs = %q", got)
	}
}

func TestReferencesAreCapped(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/My Project/README.md", "x")
	var b strings.Builder
	for i := range maxRefs + 7 {
		b.WriteString("[x](projects/My%20Project/) " + strconv.Itoa(i) + "\n")
	}
	write(t, root, "n.md", b.String())
	if it := item(t, find(nil, root), Project, "My Project"); len(it.Refs) != maxRefs || it.MoreRefs != 7 {
		t.Errorf("%d references and %d more", len(it.Refs), it.MoreRefs)
	}
}

// What wasn't searched is capped too, but never a whole worktree.
func TestUnreadIsCapped(t *testing.T) {
	f := &finder{seen: map[Unread]bool{}}
	a, b := &checkout{Checkout: session.Checkout{Dir: "a"}}, &checkout{Checkout: session.Checkout{Dir: "b"}}
	for i := range maxUnread + 7 {
		f.unread(a, strconv.Itoa(i), "r")
		f.unread(a, strconv.Itoa(i), "r")
	}
	f.unread(b, "", "r")
	f.unread(b, "", "r")
	if n := len(f.res.Unread); n != maxUnread+1 || f.res.Unread[n-1].Dir != "b" || f.res.MoreUnread != 7 {
		t.Errorf("%d kept and %d more", n, f.res.MoreUnread)
	}
}

// A configured index that can't be reached is reported, also in a folder that
// the walk leaves out, and once.
func TestUnreachableIndexIsReported(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	write(t, root, "projects/My Project/README.md", "x")
	write(t, outside, "p.md", "x")
	symlink(t, outside, filepath.Join(root, "linked"))
	write(t, root, "node_modules/x", "x")
	symlink(t, outside, filepath.Join(root, "node_modules", "l"))
	for index, want := range map[string]string{
		"node_modules/l/p.md": "node_modules/l/p.md",
		"linked/p.md":         "linked",
		"../p.md":             "../p.md",
		"/abs/p.md":           "/abs/p.md",
	} {
		got := reasons(find(map[string]string{"projects": index}, root))
		delete(got, "linked")
		if want == "linked" {
			if len(got) != 0 {
				t.Errorf("%s: %q", index, got)
			}
		} else if len(got) != 1 || got[want] == "" {
			t.Errorf("%s: %q", index, got)
		}
	}
}

// On a file system that ignores case, an index configured in another case is
// still the index.
func TestIndexInAnotherCase(t *testing.T) {
	root := t.TempDir()
	write(t, root, "areas/Overview.md", "| a |\n|---|\n| Ops |\n")
	write(t, root, "areas/Ops.md", "x")
	if _, err := os.Stat(filepath.Join(root, "areas", "overview.md")); err != nil {
		t.Skip("the file system tells upper from lower case")
	}
	r := find(map[string]string{"areas": "areas/overview.md"}, root)
	if got := itemNames(r); !reflect.DeepEqual(got, []string{"area Ops"}) {
		t.Fatalf("items = %q", got)
	}
	if got := refLines(r.Items[0]); !reflect.DeepEqual(got, []string{"areas/Overview.md:3 areas index"}) {
		t.Errorf("refs = %q", got)
	}
}

// The pause mark follows the start gate, which lists such a name too.
func TestPausedNameWithControlCharacter(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder name can't hold control characters on Windows")
	}
	root := t.TempDir()
	write(t, root, "projects/a\tb/resume.md", "x")
	if h := item(t, find(nil, root), Project, "a\tb").Holders; len(h) != 1 || !h[0].Paused {
		t.Errorf("holders = %+v", h)
	}
}

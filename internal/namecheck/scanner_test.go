package namecheck

import (
	"bytes"
	"fmt"
	"io"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/owntime"
	"github.com/mnemcik/consigliere/internal/session"
)

// scanner renames project "My Project" and areas "Ops" and "R&D", in a
// workspace that also has a project "My Project Notes".
func scanner() *Scanner {
	sc := &Scanner{
		Names: map[Kind]map[string]string{
			Project: {"My Project": "my-project", "A,B": "a-b"},
			Area:    {"Ops": "ops", "R&D": "rnd"},
		},
		Entries: map[Kind][]string{
			Project: {"My Project", "My Project Notes", "TODO.md"},
			Area:    {"INDEX.md", "Ops", "Ops.md", "R&D.md", "Ops.md.old"},
		},
		Markdown: map[string][]string{},
		Indexes:  IndexPaths(nil),
		ParseIndex: func(r io.Reader) ([]IndexRow, error) {
			b, err := io.ReadAll(r)
			var rows []IndexRow
			for i, l := range strings.Split(string(b), "\n") {
				cells := strings.Split(l, "|")
				if i < 2 || cells[0] != "" || len(cells) < 5 {
					continue
				}
				cell := strings.TrimSpace(cells[4])
				if j := strings.Index(cell, "]("); j >= 0 {
					cell = strings.TrimSuffix(cell[j+2:], ")")
				}
				cell = strings.Trim(cell, "/")
				cell = cell[strings.LastIndex(cell, "/")+1:]
				rows = append(rows, IndexRow{Line: i + 1, Folder: cell, AreasCol: 3, FolderCol: 4})
			}
			return rows, err
		},
	}
	for _, f := range []string{"areas/INDEX.md", "areas/Ops.md", "areas/R&D.md"} {
		sc.Markdown[NoteKey(f)] = []string{f}
	}
	return sc
}

func TestRewrite(t *testing.T) {
	const same = "\x00same"
	for _, tc := range []struct{ name, file, in, want string }{
		// Links.
		{"link", "notes/a.md", "[x](../projects/My Project/README.md) y", "[x](../projects/my-project/README.md) y"},
		{"encoded link", "notes/a.md", "[x](../projects/My%20Project/)", "[x](../projects/my-project/)"},
		{"link in angle brackets", "notes/a.md", `[x]( <../projects/My Project/a.md> "My Project")`, `[x]( <../projects/my-project/a.md> "My Project")`},
		{"link with title", "notes/a.md", `[x](../areas/Ops.md#h "Ops")`, `[x](../areas/ops.md#h "Ops")`},
		{"escaped link", "notes/a.md", `[x](../areas/R\&D.md)`, `[x](../areas/rnd.md)`},
		{"reference definition", "notes/a.md", "[x]: ../areas/Ops.md\n", "[x]: ../areas/ops.md\n"},
		{"link from the same folder", "areas/x.md", "[x](Ops.md)", "[x](ops.md)"},
		{"link from the root", "a.md", "[x](/areas/Ops.md)", "[x](/areas/ops.md)"},
		{"link that leads elsewhere", "notes/a.md", "[x](projects/My Project/a.md)", same},
		{"web link", "notes/a.md", "[x](https://h/projects/My%20Project)", same},
		{"link text", "notes/a.md", "[projects/My Project](../projects/My%20Project/)", "[projects/my-project](../projects/my-project/)"},
		{"other case", "notes/a.md", "[x](../areas/ops.md) [y](../areas/OPS.md)", same},

		// Links in HTML.
		{"image", "notes/a.md", `<img alt="x" src="../projects/My%20Project/a.png">`, `<img alt="x" src="../projects/my-project/a.png">`},
		{"image, other quotes and case", "notes/a.md", `<IMG SRC = '../projects/My%20Project/a.png'/>`, `<IMG SRC = '../projects/my-project/a.png'/>`},
		{"image without quotes", "notes/a.md", `<img src=../projects/My%20Project/a.png>`, `<img src=../projects/my-project/a.png>`},
		{"html link from the project", "projects/x/a.md", `<a href="../My Project/a.md">x</a>`, `<a href="../my-project/a.md">x</a>`},
		{"html link from the area", "areas/x.md", `<a href="Ops.md#h">x</a>`, `<a href="ops.md#h">x</a>`},
		{"image set", "projects/x/a.md", `<source srcset="a.png 1x, ../My%20Project/b.png 2x">`, `<source srcset="a.png 1x, ../my-project/b.png 2x">`},
		{"image set, comma in a target", "projects/x/a.md", `<img srcset="../A,B/a.png 2x, ../My%20Project/b.png, ../A,B/c.png">`, `<img srcset="../a-b/a.png 2x, ../my-project/b.png, ../a-b/c.png">`},
		{"html target on the next line", "projects/x/a.md", "<a href=\r\n\"../My%20Project/a.md\">", "<a href=\r\n\"../my-project/a.md\">"},
		{"image set over lines", "projects/x/a.md", "<img srcset=\"../A,B/a.png 1x,\r\n  ../My%20Project/b.png 2x\n\">", "<img srcset=\"../a-b/a.png 1x,\r\n  ../my-project/b.png 2x\n\">"},
		{"html target after a line break in it", "projects/x/a.md", "<a href='\n ../My%20Project/b.md\n'>", "<a href='\n ../my-project/b.md\n'>"},
		{"image set in a block quote", "projects/x/a.md", "> <img srcset=\"../A,B/a.png 1x,\n>   ../A,B/b.png 2x\n> \">", "> <img srcset=\"../a-b/a.png 1x,\n>   ../a-b/b.png 2x\n> \">"},
		{"html targets in a block quote", "projects/x/a.md", "> > <a href=\"\r\n> > ../A,B/b.md\"> <a href=\n> '../A,B/c.md'>", "> > <a href=\"\r\n> > ../a-b/b.md\"> <a href=\n> '../a-b/c.md'>"},
		{"html attribute right after the mark of a block quote", "projects/x/a.md", "> <img alt=\"x\"\n>src=\"../A,B/a.png\"> <a href\n> =\"../A,B/b.md\">", "> <img alt=\"x\"\n>src=\"../a-b/a.png\"> <a href\n> =\"../a-b/b.md\">"},
		{"html attributes without a blank between", "projects/x/a.md", `<img src="a.png"srcset="../A,B/a.png">`, `<img src="a.png"srcset="../a-b/a.png">`},
		{"not an html attribute", "projects/x/a.md", "?a=src=../A,B/a.png data-src=../A,B/a.png", same},
		{"quote without its end in a block quote", "projects/x/a.md", "> a src=\"b\n>\n> <a href=\"../A,B/b.md\">", "> a src=\"b\n>\n> <a href=\"../a-b/b.md\">"},
		{"quote without its end", "projects/x/a.md", "a src=\"b\n\n<a href=\"../My%20Project/b.md\">", "a src=\"b\n\n<a href=\"../my-project/b.md\">"},
		{"path from the top in html", "notes/a.md", `<img src="projects/My Project/a.png">`, `<img src="projects/my-project/a.png">`},
		{"html link to the web", "notes/a.md", `<a href="https://h/projects/My%20Project">`, same},
		{"another attribute", "projects/x/a.md", `<img alt="../My%20Project/a.png">`, same},

		// Paths written out.
		{"path in text", "notes/a.md", "see projects/My Project/a.md.", "see projects/my-project/a.md."},
		{"path at the end", "notes/a.md", "see projects/My Project.", "see projects/my-project."},
		{"path in code", "notes/a.md", "`./projects/My Project` '../areas/Ops.md' \"/areas/Ops.md\"", "`./projects/my-project` '../areas/ops.md' \"/areas/ops.md\""},
		{"encoded path", "notes/a.md", "projects/My%20Project/x areas/R%26d.md areas/R%26D.md", "projects/my-project/x areas/R%26d.md areas/rnd.md"},
		{"code block", "notes/a.md", "```\ncd ../../projects/My Project/src\n```\n", "```\ncd ../../projects/my-project/src\n```\n"},
		{"longer path", "notes/a.md", "old/projects/My Project ~/projects/My Project xprojects/My Project a../projects/My Project", same},
		{"url", "notes/a.md", "https://h/x/projects/My%20Project https://projects/My%20Project ?p=projects/My%20Project", same},
		{"longer name", "notes/a.md", "projects/My Project Notes projects/My Project Notes/a projects/My%20Project%20Notes", same},
		{"longer word", "notes/a.md", "projects/My Projects projects/My Project-2 projects/My Project_x projects/My Project.md projects/My Projecté", same},
		{"folder next to an area", "notes/a.md", "areas/Ops/diagram.png areas/Ops.md", "areas/Ops/diagram.png areas/ops.md"},
		{"area without extension", "notes/a.md", "areas/Ops areas/Ops.md.old areas/Ops.mdx areas/Opsy.md", same},
		{"plain text", "notes/a.md", "My Project and Ops", same},

		// Wiki links.
		{"wiki path", "notes/a.md", "[[projects/My Project/a|My Project]] [[areas/Ops#Ops]] [[areas/Ops.md]]", "[[projects/my-project/a|My Project]] [[areas/ops#Ops]] [[areas/ops.md]]"},
		{"wiki name", "notes/a.md", "[[Ops]] [[Ops#h|Ops]] ![[Ops.md]] [[ Ops ]]", "[[ops]] [[ops#h|Ops]] ![[ops.md]] [[ ops ]]"},
		{"wiki in a table", "notes/a.md", `| [[Ops\|o]] |`, `| [[ops\|o]] |`},
		{"wiki elsewhere", "notes/a.md", "[[notes/Ops]] [[My Project]] [[Opsy]] [[x/projects/My Project]]", same},
		{"wiki name in another case", "notes/a.md", "[[OPS]] [[r&d.md|x]] [[ops]]", "[[ops]] [[rnd.md|x]] [[ops]]"},

		// Fields.
		{"flow list", "notes/a.md", "---\nareas: [Ops, 'Ops', \"R&D\"] # Ops\n---\n", "---\nareas: [ops, 'ops', \"rnd\"] # Ops\n---\n"},
		{"block list", "notes/a.md", "---\nx: é\nareas:\n  - Ops\n  - \"\\x52&D\"\n---\n", "---\nx: é\nareas:\n  - ops\n  - \"rnd\"\n---\n"},
		{"wide characters before", "notes/a.md", "---\n{é: é, areas: [Ops]}\n---\n", "---\n{é: é, areas: [ops]}\n---\n"},
		{"comma list", "notes/a.md", "---\nareas: home, Ops,\n   R&D\n---\n", "---\nareas: home, ops,\n   rnd\n---\n"},
		{"folded", "notes/a.md", "---\nareas: >\n  Ops,\n  R&D\n---\n", "---\nareas: >\n  ops,\n  rnd\n---\n"},
		{"anchor", "notes/a.md", "---\nx: &a Ops\nareas: [*a]\n---\n", "---\nx: &a ops\nareas: [*a]\n---\n"},
		{"other field", "notes/a.md", "---\ntags: [Ops]\n---\n", same},
		{"meta", "notes/a.md", "## Meta\n\n- **Areas:** `Ops`, R&D<!-- Ops -->\n- **Owner:** Ops\n", "## Meta\n\n- **Areas:** `ops`, rnd<!-- Ops -->\n- **Owner:** Ops\n"},
		{"byte order mark and CRLF", "notes/a.md", "\ufeff---\r\nareas: [Ops]\r\n---\r\n[x](../areas/Ops.md)\r\n", "\ufeff---\r\nareas: [ops]\r\n---\r\n[x](../areas/ops.md)\r\n"},
		{"invalid UTF-8", "notes/a.md", "\xff projects/My Project \xfe", "\xff projects/my-project \xfe"},

		// Indexes.
		{"project index", "projects/TODO.md", "|P|S|Areas|Folder|\n|-|-|-|-|\n|My Project|Ops|`Ops`, x|My Project/|\n", "|P|S|Areas|Folder|\n|-|-|-|-|\n|My Project|Ops|`ops`, x|my-project/|\n"},
		{"project index with a link", "projects/TODO.md", "|P|S|A|F|\n|-|-|-|-|\n|x|x|x|[My Project](../old/My Project/)|\n", "|P|S|A|F|\n|-|-|-|-|\n|x|x|x|[My Project](../old/my-project/)|\n"},
		{"areas index", "areas/INDEX.md", "| Area |\n|---|\n| `Ops` | \n| about Ops |\n", "| Area |\n|---|\n| `ops` | \n| about Ops |\n"},
		{"backlog", "ideas/BACKLOG.md", "| Idea | Areas |\n|---|---|\n| Ops | `R&D`, Ops |\n| a \\| Ops | Ops |\n\n| Ops |\n|---|\n| Ops |\n",
			"| Idea | Areas |\n|---|---|\n| Ops | `rnd`, ops |\n| a \\| Ops | ops |\n\n| Ops |\n|---|\n| Ops |\n"},
		{"the same table elsewhere", "ideas/x.md", "| Idea | Areas |\n|---|---|\n| Ops | Ops |\n", same},

		// .cg.json.
		{"share key", ".cg.json", `{"share": {"audiences": {"a": {"projects": { "My\u0020Project" : {"x": "My Project"}}}}}, "My Project": 1}`,
			`{"share": {"audiences": {"a": {"projects": { "my-project" : {"x": "My Project"}}}}}, "My Project": 1}`},
		{"share key that is there", ".cg.json", `{"share":{"audiences":{"a":{"projects":{"My Project":1,"my-project":2}},"b":{"projects":{"My Project":1}}}}}`,
			`{"share":{"audiences":{"a":{"projects":{"My Project":1,"my-project":2}},"b":{"projects":{"my-project":1}}}}}`},
		{"broken config", ".cg.json", `{"share": {"audiences": {"a": {"projects": {"My Project"`, same},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := tc.want
			if want == same {
				want = tc.in
			}
			got, _ := scanner().Rewrite(tc.file, []byte(tc.in))
			if string(got) != want {
				t.Errorf("got  %q\nwant %q", got, want)
			}
			if again, uses := scanner().Rewrite(tc.file, got); len(uses) > 0 {
				t.Errorf("a second time gives %q", again)
			}
		})
	}
}

func TestWikiNameThatFitsAnotherFile(t *testing.T) {
	for file, changes := range map[string]bool{"notes/Ops.md": false, "notes/ops.md": false, "areas/ops.md": true} {
		sc := scanner()
		sc.Markdown[NoteKey(file)] = append(sc.Markdown[NoteKey(file)], file)
		if _, uses := sc.Rewrite("a.md", []byte("[[Ops]]")); len(uses) > 0 != changes {
			t.Errorf("with %s: %d uses", file, len(uses))
		}
	}
}

// YAML reads some names as something other than text when they aren't quoted.
func TestRewriteQuotesInYAML(t *testing.T) {
	for name, want := range map[string]string{"2024": `"2024"`, "null": `"null"`, "1e3": `"1e3"`, "ops": "ops"} {
		sc := scanner()
		sc.Names[Area]["Ops"] = name
		got, _ := sc.Rewrite("a.md", []byte("---\nareas: [Ops, 'Ops']\n---\n[[areas/Ops]]\n"))
		if w := "---\nareas: [" + want + ", '" + name + "']\n---\n[[areas/" + name + "]]\n"; string(got) != w {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// Whatever the file: only the places reported change, a second time changes
// nothing, and a link that worked still works.
func TestRewriteProperties(t *testing.T) {
	pieces := []string{"projects/My Project", "projects/My%20Project/", "areas/Ops.md", "areas/R&D.md", "Ops", "My Project", "R&D",
		"[[", "]]", "[", "](", "](../", ")", "<", ">", "|", "`", "\"", "'", "\\", "/", "../", "./", " ", "\n", "\r\n", "---\n", "areas: [", "]", ", ",
		"## Meta\n", "- **Areas:** ", "<!--", "-->", "#", "%", "é", "\xff", "x", "[x](../projects/My Project/a.md)", "[[areas/Ops]]", " src=", " HREF = '", "../projects/My%20Project/a.md", " srcset=\"", "\n>", "\n| a | Areas |\n|---|---|\n| b | Ops |\n"}
	files := []string{"notes/a.md", "projects/TODO.md", "areas/INDEX.md", "ideas/BACKLOG.md", ".cg.json"}
	rng := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // the same cases in every run
	before := map[string]bool{"projects/My Project": true, "projects/My Project/a.md": true, "areas/Ops.md": true, "areas/R&D.md": true}
	after := map[string]bool{"projects/my-project": true, "projects/my-project/a.md": true, "areas/ops.md": true, "areas/rnd.md": true}
	notes := map[string][]string{NoteKey("ops.md"): {"areas/ops.md"}, NoteKey("rnd.md"): {"areas/rnd.md"}}
	for range 20_000 {
		var b strings.Builder
		for range rng.IntN(14) {
			b.WriteString(pieces[rng.IntN(len(pieces))])
		}
		in, file := []byte(b.String()), files[rng.IntN(len(files))]
		sc := scanner()
		out, uses := sc.Rewrite(file, in)
		at, shifted := 0, 0
		for _, u := range uses {
			gap := in[at:u.Start]
			if u.Start < at || !bytes.HasPrefix(out[shifted:], gap) {
				t.Fatalf("%s %q → %q changed outside of a use", file, in, out)
			}
			at, shifted = u.End, sc.Shift(uses, u.End)
		}
		if !bytes.Equal(in[at:], out[shifted:]) {
			t.Fatalf("%s %q → %q changed after the last use", file, in, out)
		}
		if _, again := scanner().Rewrite(file, out); len(again) > 0 {
			t.Fatalf("%s %q → %q: a second time changes %+v", file, in, out, again)
		}
		if file == ".cg.json" {
			continue
		}
		now := map[int]Link{}
		for _, l := range Links(out) {
			now[l.At] = l
		}
		for _, l := range Links(in) {
			if !l.Works(file, func(p string) bool { return before[p] }, sc.Markdown) {
				continue
			}
			n, ok := now[sc.Shift(uses, l.At)]
			// HTML entities and targets on the next line aren't rewritten:
			// there the check has to notice.
			if (!ok || !n.Works(file, func(p string) bool { return after[p] }, notes)) &&
				!strings.Contains(l.Text, "&amp;") && !strings.Contains(string(in), "](\n") && !strings.Contains(string(in), "](\r\n") {
				t.Fatalf("%s %q → %q breaks %q", file, in, out, l.Text)
			}
		}
	}
}

func TestHTMLTargetLines(t *testing.T) {
	got := make([]string, 0, 3)
	for _, l := range Links([]byte("x\n<img srcset=\"\na.png 1x,\nb.png\" src=c.png>\n")) {
		got = append(got, fmt.Sprintf("%d:%s", l.Line, l.Text))
	}
	if want := "3:a.png 4:b.png 4:c.png"; strings.Join(got, " ") != want {
		t.Errorf("got %v", got)
	}
}

func TestLinksNoticesWhatIsNotRewritten(t *testing.T) {
	exists := func(p string) bool { return p == "areas/R&D.md" || p == "areas/Ops.md" }
	for _, in := range []string{"[x](../areas/R&amp;D.md)", `<a href="../areas/R&amp;D.md">`, "[x](\n../areas/Ops.md)", "[x]:\n  ../areas/Ops.md\n"} {
		if _, uses := scanner().Rewrite("notes/a.md", []byte(in)); strings.Contains(in, "&amp;") && len(uses) > 0 {
			t.Errorf("%q was rewritten", in)
		}
		works := false
		for _, l := range Links([]byte(in)) {
			works = works || l.Works("notes/a.md", exists, nil)
		}
		if !works {
			t.Errorf("%q isn't noticed", in)
		}
	}
}

func TestHostileFilesAreRewrittenFast(t *testing.T) {
	long := strings.Repeat("a", 200)
	for name, in := range map[string]string{
		"paths":      strings.Repeat("projects/", 50_000),
		"dots":       strings.Repeat("../", 75_000) + "projects/My Project",
		"near names": strings.Repeat("projects/"+long+" ", 2_500),
		"escapes":    strings.Repeat("projects/%41%42", 25_000),
		"wiki":       strings.Repeat("[[", 125_000),
		"links":      strings.Repeat("](", 125_000),
		"open links": strings.Repeat("](\n", 75_000),
		"comments":   "## Meta\n- **Areas:** " + strings.Repeat("<!-- Ops -->,", 12_500),
	} {
		sc := scanner()
		sc.Entries[Project] = append(sc.Entries[Project], long+"b", long+"c")
		d := owntime.Of(t, func() {
			sc.Rewrite("notes/a.md", []byte(in))
			Links([]byte(in))
		})
		if d > 5*time.Second {
			t.Errorf("%s: %s", name, d)
		}
	}
}

func TestIDs(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/My Project/README.md", "x")
	write(t, root, "areas/My Project.md", "x")
	r := find(nil, root)
	p, a := item(t, r, Project, "My Project"), item(t, r, Area, "My Project")
	if p.ID != "p-51e3" || a.ID != "a-51e3" || !ValidID(p.ID) || ValidID("p-51e") || ValidID("x-51e3") || ValidID("p-51E3") {
		t.Errorf("IDs %q and %q", p.ID, a.ID)
	}
	// Two names whose hashes start alike get longer ones.
	byStart := map[string]string{}
	for i := 0; ; i++ {
		name := "N " + strings.Repeat("x", i%50) + string(rune('A'+i%26)) + strings.Repeat("y", i/50)
		h := ItemHash(Project, name)[:6]
		if other, ok := byStart[h]; ok && other != name {
			items := []*Item{{Name: name}, {Name: other}}
			setIDs(items)
			if len(items[0].ID) < 7 || items[0].ID == items[1].ID {
				t.Errorf("%q and %q", items[0].ID, items[1].ID)
			}
			return
		}
		byStart[h] = name
	}
}

func TestTipItems(t *testing.T) {
	root := t.TempDir()
	write(t, root, "projects/Here Only/README.md", "x")
	write(t, root, "projects/Both/README.md", "x")
	o := &Options{Tip: &Tip{Label: "the landing branch main",
		Entries: map[Kind][]string{Project: {"Both", "Gone", "Taken", "TAKEN", "both x"}},
		Items:   map[Kind][]string{Project: {"Both", "Gone", "Taken", "TAKEN"}}}}
	o.Checkouts = []session.Checkout{{Dir: root, Own: true}}
	r := Find(o)
	if it := item(t, r, Project, "Here Only"); it.OnTip || it.Holders[0].Tip {
		t.Errorf("%+v", it)
	}
	if it := item(t, r, Project, "Both"); !it.OnTip || it.Holders[0].Tip || it.Proposal != "both" {
		t.Errorf("%+v", it)
	}
	if it := item(t, r, Project, "Gone"); !it.OnTip || !it.Holders[0].Tip || it.Proposal != "gone" {
		t.Errorf("%+v", it)
	}
	if it := item(t, r, Project, "Taken"); it.Proposal != "" || !strings.Contains(it.Blocked, "the landing branch main") {
		t.Errorf("%+v", it)
	}
}

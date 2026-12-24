package rename

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/keptfiles"
	"github.com/mnemcik/consigliere/internal/namecheck"
	"github.com/mnemcik/consigliere/internal/session"
)

// repo is a repository whose commits are made as git objects, so that its files
// can have names the file system of the test doesn't allow.
type repo struct {
	t   *testing.T
	ctx context.Context
	dir string
	// before runs before each landing.
	before func(n int)
	lands  int
	fail   error
}

func newRepo(t *testing.T) *repo {
	t.Helper()
	if !gitx.Available() {
		t.Skip("git not available")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &repo{t: t, ctx: context.Background(), dir: dir}
	r.git("init", "--quiet", "--initial-branch=main")
	r.git("config", "user.name", "t")
	r.git("config", "user.email", "t@example.com")
	r.git("config", "commit.gpgsign", "false")
	r.git("commit", "--quiet", "--allow-empty", "-m", "init")
	return r
}

func (r *repo) git(args ...string) string {
	r.t.Helper()
	out, err := gitx.RunClean(r.ctx, r.dir, args...)
	if err != nil {
		r.t.Fatalf("git %v: %v", args, err)
	}
	return out
}

// link and submodule are contents that make commit store something else than a
// regular file.
type (
	link      string
	submodule struct{}
	script    string
)

// commit puts files into the last commit's tree, takes those that are nil out,
// and moves main there. The checkout doesn't change.
func (r *repo) commit(files map[string]any) string {
	r.t.Helper()
	tip := r.git("rev-parse", "main")
	var remove []string
	add := make([]gitx.TreeEntry, 0, len(files))
	for p, c := range files {
		e := gitx.TreeEntry{Mode: "100644", Path: p}
		text := ""
		switch c := c.(type) {
		case nil:
			remove = append(remove, p)
			continue
		case string:
			text = c
		case script:
			e.Mode, text = "100755", string(c)
		case link:
			e.Mode, text = "120000", string(c)
		case submodule:
			e.Mode, e.ID = "160000", tip
		}
		if e.ID == "" {
			ids, err := gitx.WriteBlobs(r.ctx, r.dir, r.t.TempDir(), [][]byte{[]byte(text)})
			if err != nil {
				r.t.Fatal(err)
			}
			e.ID = ids[0]
		}
		add = append(add, e)
	}
	tree, err := gitx.EditTree(r.ctx, r.dir, filepath.Join(r.t.TempDir(), "index"), tip, remove, add)
	if err != nil {
		r.t.Fatal(err)
	}
	c, err := gitx.CommitTree(r.ctx, r.dir, tree, tip, "change")
	if err != nil {
		r.t.Fatal(err)
	}
	r.git("update-ref", "refs/heads/main", c)
	return c
}

// files returns what main has: contents by path, with the mode in front of
// what isn't a plain file.
func (r *repo) files() map[string]string {
	r.t.Helper()
	list, err := gitx.ListTree(r.ctx, r.dir, "main")
	if err != nil {
		r.t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range list {
		if e.Mode == "160000" {
			out[e.Path] = e.Mode
			continue
		}
		err := gitx.ReadBlobs(r.ctx, r.dir, []string{e.ID}, func(_ int, _ int64, rd io.Reader) error {
			b, err := io.ReadAll(rd)
			out[e.Path] = string(b)
			return err
		})
		if err != nil {
			r.t.Fatal(err)
		}
		if e.Mode != "100644" {
			out[e.Path] = e.Mode + " " + out[e.Path]
		}
	}
	return out
}

func (r *repo) Label() string { return "the landing branch main" }

func (r *repo) Tip(context.Context) (string, error) { return r.git("rev-parse", "main"), nil }

func (r *repo) Land(ctx context.Context, commit, parent, _, _ string) (Landed, error) {
	r.lands++
	if r.before != nil {
		r.before(r.lands)
	}
	if r.fail != nil {
		return Landed{}, r.fail
	}
	if r.git("rev-parse", "main") != parent {
		return Landed{}, ErrMoved
	}
	r.git("update-ref", "refs/heads/main", commit)
	return Landed{SHA: commit}, nil
}

func (r *repo) apply(names ...Named) (*Report, error) {
	return Apply(r.ctx, r.options(names...))
}

func (r *repo) options(names ...Named) *ApplyOptions {
	return &ApplyOptions{Root: r.dir, Checkouts: []session.Checkout{{Dir: r.dir, Own: true}},
		ParseIndex: func(io.Reader) ([]namecheck.IndexRow, error) { return nil, nil }, Names: names, Lander: r}
}

func (r *repo) mustApply(names ...Named) *Report {
	r.t.Helper()
	rep, err := r.apply(names...)
	if err != nil {
		r.t.Fatal(err)
	}
	return rep
}

// unchanged fails when apply doesn't fail with want in its message, or main
// moves.
func (r *repo) unchanged(want string, names ...Named) {
	r.t.Helper()
	tip := r.git("rev-parse", "main")
	_, err := r.apply(names...)
	if err == nil || !strings.Contains(err.Error(), want) {
		r.t.Errorf("err = %v, want %q in it", err, want)
	}
	if now := r.git("rev-parse", "main"); now != tip {
		r.t.Error("main moved")
	}
}

func (r *repo) wantFiles(want map[string]string) {
	r.t.Helper()
	got := r.files()
	for p, c := range want {
		if g, ok := got[p]; !ok || c != "*" && g != c {
			r.t.Errorf("%q = %q (there: %v), want %q", p, g, ok, c)
		}
	}
	for p := range got {
		if _, ok := want[p]; !ok {
			r.t.Errorf("%q is there, with %q", p, got[p])
		}
	}
}

const oneEntry = "{\n  \"renames\": [\n    {\"kind\":\"project\",\"old\":\"My Project\",\"new\":\"my-project\"}\n  ]\n}\n"

func TestApplyKeepsEverythingElse(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	crlf := "a\r\n[x](projects/My%20Project/b.sh)\r\nmixed\n\xff no newline"
	r.commit(map[string]any{
		"projects/My Project/README.md": "x",
		"projects/My Project/b.sh":      script("#!/bin/sh\n# projects/My Project\n"),
		"projects/My Project/to-area":   link("../../areas"),
		"projects/my":                   "a file next to the folder",
		"a.md":                          crlf,
		"other.txt":                     "projects/My Project\n",
		"link.md":                       link("projects/My Project/README.md"),
	})
	rep := r.mustApply()
	r.wantFiles(map[string]string{
		"projects/my-project/README.md": "x",
		"projects/my-project/b.sh":      "100755 #!/bin/sh\n# projects/My Project\n",
		"projects/my-project/to-area":   "120000 ../../areas",
		"projects/my":                   "a file next to the folder",
		"a.md":                          strings.Replace(crlf, "My%20Project", "my-project", 1),
		"other.txt":                     "projects/My Project\n",
		"link.md":                       "120000 projects/My Project/README.md",
		session.RenamesFile:             oneEntry,
	})
	rn := session.Rename{Kind: session.RenameProject, Old: "My Project", New: "my-project"}
	if rep.Refs != 1 || rep.Files != 1 || !slices.Equal(rep.Renamed, []session.Rename{rn}) {
		t.Errorf("report %+v", rep)
	}
	want := []Left{{Rename: rn, File: "other.txt", Line: 1}, {Rename: rn, File: "projects/my-project/b.sh", Line: 2},
		{Rename: rn, File: "link.md", Link: true}}
	if !slices.Equal(rep.Left, want) {
		t.Errorf("left %+v, want %+v", rep.Left, want)
	}
	if n := r.git("rev-list", "--count", "main"); n != "3" {
		t.Errorf("%s commits", n)
	}
	// A5: a second run has nothing to do.
	if again := r.mustApply(); again.Changed() || r.lands != 1 {
		t.Errorf("a second run: %+v", again)
	}
}

// A workspace can be a folder of its repository; the rest of that isn't cg's.
func TestApplyInAFolderOfTheRepository(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.commit(map[string]any{"ws/areas/Ops.md": "x", "ws/n.md": "[[Ops]]", "areas/Ops.md": "x", "n.md": "[[Ops]]"})
	ws := filepath.Join(r.dir, "ws")
	if err := os.Mkdir(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	r.dir = ws
	r.mustApply()
	r.wantFiles(map[string]string{"ws/areas/ops.md": "x", "ws/n.md": "[[ops]]", "areas/Ops.md": "x", "n.md": "[[Ops]]", "ws/" + session.RenamesFile: "*"})
}

// Names a checkout can't always hold.
func TestApplyUnusualNames(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	files := map[string]any{}
	want := map[string]string{session.RenamesFile: "*"}
	quote := `quo"te\`
	if runtime.GOOS == "windows" {
		quote = `quo"te` // git takes a backslash before a slash for an empty name there
	}
	for old, to := range map[string]string{"nul": "", "a:b?": "a-b", "-rf x": "rf-x", ":(top)": "top", "tab\there": "tab-here",
		"new\nline": "new-line", "\xff\xfe bytes": "bytes", quote: "quo-te", "$(id)": "id", "TRAIL.": "trail"} {
		files["projects/"+old+"/README.md"] = old
		if to == "" {
			want["projects/"+old+"/README.md"] = old
		} else {
			want["projects/"+to+"/README.md"] = old
		}
	}
	r.commit(files)
	rep := r.mustApply()
	r.wantFiles(want)
	if len(rep.Skipped) != 1 || !rep.Skipped[0].NoName {
		t.Errorf("skipped %+v", rep.Skipped)
	}
	rec, err := session.ParseRenames([]byte(r.files()[session.RenamesFile]))
	if err != nil || rec.Lookup(session.RenameProject, "\xff\xfe bytes") != "bytes" || len(rec.Entries) != 9 {
		t.Errorf("record %+v, %v", rec, err)
	}
	if again := r.mustApply(); again.Changed() {
		t.Error("a second run changed something")
	}
}

func TestApplyWhenTheBranchMoves(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.commit(map[string]any{"projects/My Project/README.md": "x"})
	r.before = func(n int) {
		if n < maxRuns {
			r.commit(map[string]any{fmt.Sprintf("projects/My Project/%d.md", n): "[x](../../projects/My%20Project/README.md)"})
		}
	}
	r.mustApply()
	r.wantFiles(map[string]string{
		"projects/my-project/README.md": "x",
		"projects/my-project/1.md":      "[x](../../projects/my-project/README.md)",
		"projects/my-project/2.md":      "[x](../../projects/my-project/README.md)",
		session.RenamesFile:             "*",
	})

	r = newRepo(t)
	r.commit(map[string]any{"projects/My Project/README.md": "x"})
	r.before = func(n int) { r.commit(map[string]any{"n": fmt.Sprint(n)}) }
	_, err := r.apply()
	var coded *cgerr.CodedError
	if !errors.As(err, &coded) || coded.Code != cgerr.ExitPushFail || r.lands != maxRuns {
		t.Errorf("err %v after %d landings", err, r.lands)
	}
	if _, ok := r.files()["projects/My Project/README.md"]; !ok {
		t.Error("something was renamed")
	}
}

func TestApplyWhenLandingFails(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.commit(map[string]any{"projects/My Project/README.md": "x"})
	r.fail = errors.New("no landing today")
	r.unchanged("no landing today")
	r.fail = nil
	r.mustApply()
	r.wantFiles(map[string]string{"projects/my-project/README.md": "x", session.RenamesFile: oneEntry})
}

func TestApplyRewritesWhatAnOlderBranchBrought(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.commit(map[string]any{"projects/My Project/README.md": "x", "areas/Ops.md": "x"})
	r.mustApply()
	r.commit(map[string]any{"n.md": "[[Ops]] [x](projects/My Project/README.md)"})
	rep := r.mustApply()
	if !rep.Changed() || len(rep.Renamed) != 0 || rep.Refs != 2 || r.files()["n.md"] != "[[ops]] [x](projects/my-project/README.md)" {
		t.Errorf("report %+v, n.md %q", rep, r.files()["n.md"])
	}
	if !strings.HasPrefix(r.git("log", "-1", "--format=%s", "main"), "Use the new names") {
		t.Error("subject says something was renamed")
	}

	// The old name is an item again: what refers to it means that one.
	r.commit(map[string]any{"areas/Ops.md": "new", "n.md": "[[areas/Ops]] projects/My Project/README.md"})
	rep = r.mustApply()
	if got := r.files(); got["n.md"] != "[[areas/Ops]] projects/my-project/README.md" || got["areas/Ops.md"] != "new" || got["areas/ops.md"] != "x" {
		t.Errorf("files %q", got)
	}
	if len(rep.Skipped) != 1 || rep.Skipped[0].Recorded != "ops" || !rep.Skipped[0].NoName {
		t.Fatalf("skipped %+v", rep.Skipped)
	}
	rep = r.mustApply(Named{rep.Skipped[0].Item.ID, "operations"})
	got := r.files()
	if got["areas/operations.md"] != "new" || got["n.md"] != "[[areas/operations]] projects/my-project/README.md" {
		t.Errorf("files %q", got)
	}
	if !slices.Equal(rep.Again, []session.Rename{{Kind: session.RenameArea, Old: "Ops", New: "ops"}}) ||
		!strings.Contains(got[session.RenamesFile], `"old":"Ops","new":"ops"`) || strings.Contains(got[session.RenamesFile], "operations") {
		t.Errorf("again %+v, record %s", rep.Again, got[session.RenamesFile])
	}
}

// The renamed area was deleted since: a reference to its old name isn't changed
// to one that leads nowhere either.
func TestApplyLeavesReferencesToADeletedItem(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.commit(map[string]any{"areas/Ops.md": "x"})
	r.mustApply()
	r.commit(map[string]any{"areas/ops.md": nil, "n.md": "areas/Ops.md"})
	if rep := r.mustApply(); rep.Changed() || r.files()["n.md"] != "areas/Ops.md" {
		t.Errorf("report %+v, n.md %q", rep, r.files()["n.md"])
	}
}

// Without the workspace's place in the repository, every path would be wrong.
func TestTidyWithoutAnAnswerFromGit(t *testing.T) {
	t.Parallel()
	dir := t.TempDir() // no repository
	for _, d := range []string{"projects/Old", "projects/new"} {
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	moved, stays, _ := Tidy(context.Background(), dir, []session.Rename{{Kind: session.RenameProject, Old: "Old", New: "new"}})
	if moved != 0 || !slices.Equal(stays, []Stays{noPrefix}) {
		t.Errorf("moved %d, stays %+v", moved, stays)
	}
}

func TestApplyBrokenLinks(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"\n\n[x](../areas/R&amp;D.md)", "\n\n[x](\nR&D.md)", "\n\n<a href=\"R&amp;D.md\">x</a>"} {
		r := newRepo(t)
		r.commit(map[string]any{"areas/R&D.md": "x", "areas/n.md": text})
		r.unchanged("areas/n.md:3: ")
		r.unchanged(DataNotice)
	}
	r := newRepo(t)
	r.commit(map[string]any{"areas/R&D.md": "x", "areas/n.md": "[x](R&amp;D.md#" + strings.Repeat("a", 3000) + ")"})
	if _, err := r.apply(); err == nil || len(err.Error()) > 1000 {
		t.Errorf("err %v", err)
	}
	// One that was broken before is nobody's business here.
	r = newRepo(t)
	r.commit(map[string]any{"areas/R&D.md": "x", "notes/n.md": "[x](areas/R&amp;D.md) [y](../areas/r&amp;d.md)"})
	r.mustApply()
}

func TestApplyLeft(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	big := strings.Repeat("0123456789abcdef", namecheck.MaxFileBytes/16) + " Ops "
	r.commit(map[string]any{
		"areas/Ops.md": "# Ops\n",
		"big.md":       big + "[[Ops]]",
		"many.txt":     strings.Repeat("Ops Ops\n", maxLeft+5),
		"binary":       "\x00 Ops",
		"words.txt":    "Opsy\nxOps\n(Ops)\nOps",
		"link":         link("Ops"),
	})
	rep := r.mustApply()
	rn := session.Rename{Kind: session.RenameArea, Old: "Ops", New: "ops"}
	if len(rep.Left) != maxLeft || rep.Left[0] != (Left{Rename: rn, File: "areas/ops.md", Line: 1}) || rep.Left[1] != (Left{Rename: rn, File: "big.md"}) {
		t.Errorf("%d left, first %+v", len(rep.Left), rep.Left[:2])
	}
	if n := rep.MoreLeft[rn]; n != 2+5+2 {
		t.Errorf("%d more", n)
	}
	if got := r.files()["big.md"]; got != big+"[[Ops]]" {
		t.Error("a file over the limit changed")
	}
}

func TestApplyNames(t *testing.T) {
	t.Parallel()
	base := map[string]any{"projects/My Project/README.md": "x", "projects/###/README.md": "x", "projects/taken/README.md": "x",
		"projects/Same/README.md": "1", "projects/SAME/README.md": "2", "areas/Ops.md": "x"}
	id := func(k namecheck.Kind, name string) string { return namecheck.ItemHash(k, name)[:6] }
	mine, none := id(namecheck.Project, "My Project"), id(namecheck.Project, "###")
	r := newRepo(t)
	r.commit(base)
	for _, tc := range []struct {
		names []Named
		want  string
	}{
		{[]Named{{"p-0000", "x"}}, "no item has the ID p-0000"},
		{[]Named{{"p-12", "x"}}, "isn't an ID"},
		{[]Named{{"My Project", "x"}}, "isn't an ID"},
		{[]Named{{"a" + mine[1:], "x"}}, "no item has"},
		{[]Named{{mine, "My"}}, "isn't a valid name"},
		{[]Named{{mine, ""}}, "isn't a valid name"},
		{[]Named{{mine, "../x"}}, "isn't a valid name"},
		{[]Named{{mine, "taken"}}, "taken is taken"},
		{[]Named{{mine, "same"}}, "same is taken"},
		{[]Named{{mine, "a"}, {mine, "b"}}, "two names"},
		{[]Named{{mine, "a"}, {none, "a"}}, "would both be called a"},
		{[]Named{{none, "my-project"}}, "would both be called my-project"},
		{[]Named{{id(namecheck.Area, "Ops"), "index"}}, "index is taken"},
	} {
		r.unchanged(tc.want, tc.names...)
	}
	rep := r.mustApply(Named{namecheck.ItemHash(namecheck.Project, "My Project"), "mine"}, Named{none, "none"},
		Named{id(namecheck.Project, "SAME"), "other"})
	r.wantFiles(map[string]string{"projects/mine/README.md": "x", "projects/none/README.md": "x", "projects/taken/README.md": "x",
		"projects/Same/README.md": "1", "projects/other/README.md": "2", "areas/ops.md": "x", session.RenamesFile: "*"})
	// SAME was in the way of Same. It isn't any more.
	if len(rep.Skipped) != 1 || rep.Skipped[0].Item.Name != "Same" {
		t.Errorf("skipped %+v", rep.Skipped)
	}
	if rep = r.mustApply(); len(rep.Renamed) != 1 || rep.Renamed[0].New != "same" {
		t.Errorf("then renamed %+v", rep.Renamed)
	}
}

func TestApplyLinksAndSubmodules(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.commit(map[string]any{"projects/Real/README.md": "x", "projects/Link": link("Real"), "projects/Sub": submodule{}, "projects/Has Sub/deep/s": submodule{},
		"projects/File Link": link("Real/README.md"), "areas/Ops.md": link("../projects/Real/README.md")})
	rep := r.mustApply()
	got := map[string]string{}
	for _, s := range rep.Skipped {
		got[s.Item.Name] = s.Why
		if s.NoName {
			t.Errorf("%s: says a name would help", s.Item.Name)
		}
	}
	if len(got) != 4 || !strings.HasPrefix(got["Has Sub"], "it has a submodule") || got["Link"] != "it is a link" || got["Ops"] != "it is a link" || got["Sub"] != "it is a submodule" {
		t.Errorf("skipped %q", got)
	}
	if _, ok := r.files()["projects/real/README.md"]; !ok {
		t.Error("the folder wasn't renamed")
	}
	r.commit(map[string]any{"projects/X/README.md": "x"})
	r.unchanged("it is a link", Named{namecheck.ItemHash(namecheck.Project, "Link"), "l"})
}

func TestApplyUnusableRecord(t *testing.T) {
	t.Parallel()
	many := `{"renames":[` + strings.Repeat(`{"kind":"area","old":"A","new":"a"},`, session.MaxRenames) + `{}]}`
	for name, record := range map[string]any{"link": link("x"), "broken": "{", "large": strings.Repeat(" ", session.MaxRenamesBytes+1), "many": many} {
		t.Run(name, func(t *testing.T) {
			r := newRepo(t)
			r.commit(map[string]any{"projects/My Project/README.md": "x", session.RenamesFile: record})
			r.unchanged("the record of renames")
		})
	}
	for name, at := range map[string]string{"folder is a file": ".cg", "record is a folder": session.RenamesFile + "/x"} {
		t.Run(name, func(t *testing.T) {
			r := newRepo(t)
			r.commit(map[string]any{"projects/My Project/README.md": "x", at: "x"})
			r.unchanged("the record of renames")
		})
	}
}

// S4: a record can't rename anything outside projects/ and areas/, nor to
// something that isn't a name.
func TestApplyCraftedRecord(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	record := `{"renames":[{"kind":"project","old":"../notes","new":"x"},{"kind":"project","old":"..","new":"x"},{"kind":"project","old":"A","new":"../../x"},` +
		`{"kind":"note","old":"A","new":"a"},{"kind":"project","old":"A/B","new":"a"},{"kind":"project","old":"good","new":"bad"},{"kind":"project","old":"","new":"bad"},7]}`
	r.commit(map[string]any{"notes/a.md": "projects/A projects/../notes projects/good notes/a.md", session.RenamesFile: record})
	rep := r.mustApply()
	if rep.Changed() || rep.Ignored != 8 {
		t.Errorf("report %+v", rep)
	}
	// They are kept when the record is written.
	r.commit(map[string]any{"areas/Ops.md": "x"})
	r.mustApply()
	rec, err := session.ParseRenames([]byte(r.files()[session.RenamesFile]))
	if err != nil || len(rec.Ignored) != 8 || len(rec.Entries) != 1 {
		t.Errorf("%+v, %v", rec, err)
	}
}

func TestMessageHasNoOldName(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.commit(map[string]any{"projects/Fixes #1 @someone/README.md": "x"})
	r.mustApply()
	msg := r.git("log", "-1", "--format=%B", "main")
	if strings.Contains(msg, "#1") || strings.Contains(msg, "@") || !strings.HasPrefix(msg, "Rename 1 project to the new name rule\n\n- project fixes-1-someone\n") {
		t.Errorf("message %q", msg)
	}
}

func TestCount(t *testing.T) {
	t.Parallel()
	p, a := session.Rename{Kind: session.RenameProject}, session.Rename{Kind: session.RenameArea}
	for want, in := range map[string][]session.Rename{"1 project": {p}, "2 areas": {a, a}, "2 projects and 1 area": {p, a, p}} {
		if got := Count(in); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// tidyFixture has a checkout with projects/new tracked, and root to put files
// under.
func tidyFixture(t *testing.T) (r *repo, write func(p, text string)) {
	r = newRepo(t)
	write = func(p, text string) {
		t.Helper()
		full := filepath.Join(r.dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("projects/new/README.md", "tracked")
	r.git("add", "projects/new/README.md")
	r.git("commit", "--quiet", "-m", "x")
	return r, write
}

func (r *repo) read(p string) string {
	b, err := os.ReadFile(filepath.Join(r.dir, filepath.FromSlash(p)))
	if err != nil {
		return "-"
	}
	return string(b)
}

var oldToNew = []session.Rename{{Kind: session.RenameProject, Old: "Old One", New: "new"}}

func TestTidy(t *testing.T) {
	t.Parallel()
	r, write := tidyFixture(t)
	write("projects/Old One/a", "a")
	write("projects/Old One/deep/er/b", "b")
	write("projects/Old One/README.md", "mine")
	write("projects/Old One/clone/.git/HEAD", "x")
	write("projects/Old One/clone/c", "c")
	write("projects/Old One/file/x", "x")
	write("projects/new/file", "a file where the old folder has a folder")
	moved, stays, _ := Tidy(r.ctx, r.dir, oldToNew)
	if moved != 2 || r.read("projects/new/a") != "a" || r.read("projects/new/deep/er/b") != "b" || r.read("projects/new/README.md") != "tracked" ||
		r.read("projects/Old One/README.md") != "mine" || r.read("projects/Old One/clone/c") != "c" || r.read("projects/Old One/file/x") != "x" {
		t.Errorf("moved %d", moved)
	}
	got := make([]string, 0, len(stays))
	for _, s := range stays {
		got = append(got, s.Path)
	}
	slices.Sort(got)
	if want := []string{"projects/Old One/README.md", "projects/Old One/clone", "projects/Old One/file/x"}; !slices.Equal(got, want) {
		t.Errorf("stays %q", got)
	}
	if _, err := os.Stat(filepath.Join(r.dir, filepath.FromSlash("projects/Old One/deep"))); err == nil {
		t.Error("an emptied folder stays")
	}
}

func TestTidyRemovesTheEmptiedFolder(t *testing.T) {
	t.Parallel()
	r, write := tidyFixture(t)
	write("projects/Old One/.DS_Store", "x")
	if moved, stays, _ := Tidy(r.ctx, r.dir, oldToNew); moved != 1 || len(stays) != 0 {
		t.Errorf("moved %d, stays %+v", moved, stays)
	}
	if _, err := os.Stat(filepath.Join(r.dir, filepath.FromSlash("projects/Old One"))); err == nil {
		t.Error("the old folder stays")
	}
	if moved, stays, _ := Tidy(r.ctx, r.dir, oldToNew); moved != 0 || len(stays) != 0 {
		t.Errorf("a second time: moved %d, stays %+v", moved, stays)
	}
}

func TestTidyLeavesATrackedFolder(t *testing.T) {
	t.Parallel()
	r, write := tidyFixture(t)
	write("projects/Old One/tracked", "x")
	r.git("add", "projects/Old One/tracked")
	write("projects/Old One/other", "x")
	if moved, stays, _ := Tidy(r.ctx, r.dir, oldToNew); moved != 0 || len(stays) != 1 || r.read("projects/Old One/other") != "x" {
		t.Errorf("moved %d, stays %+v", moved, stays)
	}
}

func TestTidyAndLinks(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("making links needs a privilege on Windows")
	}
	symlink := func(t *testing.T, to, at string) {
		t.Helper()
		if err := os.Symlink(to, at); err != nil {
			t.Fatal(err)
		}
	}
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "f"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Run("a link moves as a link", func(t *testing.T) {
		r, write := tidyFixture(t)
		write("projects/Old One/a", "a")
		symlink(t, outside, filepath.Join(r.dir, filepath.FromSlash("projects/Old One/l")))
		if moved, stays, _ := Tidy(r.ctx, r.dir, oldToNew); moved != 2 || len(stays) != 0 {
			t.Errorf("moved %d, stays %+v", moved, stays)
		}
		if to, err := os.Readlink(filepath.Join(r.dir, filepath.FromSlash("projects/new/l"))); err != nil || to != outside {
			t.Errorf("link %q, %v", to, err)
		}
	})
	t.Run("a folder in the new place is a link", func(t *testing.T) {
		r, write := tidyFixture(t)
		write("projects/Old One/sub/a", "a")
		symlink(t, outside, filepath.Join(r.dir, filepath.FromSlash("projects/new/sub")))
		if moved, stays, _ := Tidy(r.ctx, r.dir, oldToNew); moved != 0 || len(stays) != 1 {
			t.Errorf("moved %d, stays %+v", moved, stays)
		}
	})
	t.Run("the old folder is a link", func(t *testing.T) {
		r, _ := tidyFixture(t)
		symlink(t, outside, filepath.Join(r.dir, filepath.FromSlash("projects/Old One")))
		if moved, _, _ := Tidy(r.ctx, r.dir, oldToNew); moved != 0 {
			t.Errorf("moved %d", moved)
		}
	})
	t.Run("the new folder is a link", func(t *testing.T) {
		r, write := tidyFixture(t)
		write("projects/Old One/a", "a")
		symlink(t, outside, filepath.Join(r.dir, filepath.FromSlash("projects/linked")))
		to := []session.Rename{{Kind: session.RenameProject, Old: "Old One", New: "linked"}}
		if moved, _, _ := Tidy(r.ctx, r.dir, to); moved != 0 {
			t.Errorf("moved %d", moved)
		}
	})
	t.Run("projects is a link", func(t *testing.T) {
		r, write := tidyFixture(t)
		write("elsewhere/Old One/a", "a")
		write("elsewhere/new/b", "b")
		if err := os.RemoveAll(filepath.Join(r.dir, "projects")); err != nil {
			t.Fatal(err)
		}
		symlink(t, "elsewhere", filepath.Join(r.dir, "projects"))
		if moved, _, _ := Tidy(r.ctx, r.dir, oldToNew); moved != 0 {
			t.Errorf("moved %d", moved)
		}
	})
	if b, err := os.ReadDir(outside); err != nil || len(b) != 1 {
		t.Errorf("the folder outside has %d entries, %v", len(b), err)
	}
}

// A folder that is replaced by a link between the check and the use.
func TestOpenFolderAndLinks(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("making links needs a privilege on Windows")
	}
	r, write := tidyFixture(t)
	write("notes/n", "x")
	write("projects/Old One/a", "a")
	folder, err := os.OpenRoot(filepath.Join(r.dir, "projects"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = folder.Close() }()
	src, _, err := keptfiles.OpenFolder(folder, "Old One")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }()
	at := filepath.Join(r.dir, "projects", "Old One")
	if err := os.Rename(at, at+" away"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "notes"), at); err != nil {
		t.Fatal(err)
	}
	if _, _, err := keptfiles.OpenFolder(folder, "Old One"); err == nil {
		t.Error("opened a link")
	}
	// What was opened before is still the folder that was checked.
	dst, _, err := keptfiles.OpenFolder(folder, "new")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dst.Close() }()
	if moved, _ := moveFiles(r.ctx, src, dst, "projects/Old One"); len(moved) != 1 || r.read("projects/new/a") != "a" || r.read("notes/n") != "x" {
		t.Errorf("moved %d", len(moved))
	}
}

func TestTidyWithADamagedIndex(t *testing.T) {
	t.Parallel()
	r, write := tidyFixture(t)
	write("projects/Old One/a", "a")
	write(".git/index", "damaged")
	moved, stays, _ := Tidy(r.ctx, r.dir, oldToNew)
	if moved != 0 || len(stays) != 1 || strings.Contains(stays[0].Why, "Old One") || r.read("projects/Old One/a") != "a" {
		t.Errorf("moved %d, stays %+v", moved, stays)
	}
}

// A27, where the file system takes both spellings for one folder.
func TestTidySpelling(t *testing.T) {
	t.Parallel()
	r, write := tidyFixture(t)
	if r.read("projects/NEW/README.md") != "tracked" {
		t.Skip("this file system tells upper and lower case apart")
	}
	write("projects/new/local", "x")
	if err := os.Rename(filepath.Join(r.dir, filepath.FromSlash("projects/new")), filepath.Join(r.dir, filepath.FromSlash("projects/New"))); err != nil {
		t.Fatal(err)
	}
	_, stays, _ := Tidy(r.ctx, r.dir, []session.Rename{{Kind: session.RenameProject, Old: "New", New: "new"}})
	list, err := os.ReadDir(filepath.Join(r.dir, "projects"))
	if err != nil || len(list) != 1 || list[0].Name() != "new" || len(stays) != 0 || r.read("projects/new/local") != "x" {
		t.Errorf("%v, stays %+v, %v", list, stays, err)
	}
}

// Names that another file system can't hold, inside what is renamed: git must
// not leave them out.
func TestApplyKeepsFilesWithUnusualNames(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	files := map[string]any{}
	want := map[string]string{session.RenamesFile: "*"}
	for _, f := range []string{"a:b.txt", "nul", "x. ", `back\slash`, "git~1", ".g\u200cit"} {
		files["projects/My Project/"+f] = f
		want["projects/my-project/"+f] = f
	}
	r.commit(files)
	r.mustApply()
	r.wantFiles(want)
}

func TestApplyLinksThatLedThere(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.commit(map[string]any{"projects/My Project/README.md": "x", "areas/Ops.md": "x",
		"current":                     link("projects/My Project"),
		"projects/My Project/self":    link("README.md"),
		"projects/My Project/around":  link("../My Project/README.md"),
		"projects/My Project/to-area": link("../../areas/Ops.md"),
		"elsewhere":                   link("/projects/My Project"),
		"outside":                     link("../projects/My Project"),
	})
	rep := r.mustApply()
	var got []string
	for _, l := range rep.Left {
		if l.Link {
			got = append(got, l.File+" "+l.Rename.Old)
		}
	}
	if want := []string{"current My Project", "projects/my-project/around My Project", "projects/my-project/to-area Ops"}; !slices.Equal(got, want) {
		t.Errorf("links %q, want %q", got, want)
	}
}

func TestApplyKnowsNamesOfOtherBranches(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	if err := os.MkdirAll(filepath.Join(r.dir, "projects", "My Project"), 0o755); err != nil {
		t.Fatal(err)
	}
	r.commit(map[string]any{"projects/My/README.md": "x", "n.md": "projects/My Project/n.md projects/My/README.md"})
	r.mustApply()
	if got := r.files()["n.md"]; got != "projects/My Project/n.md projects/my/README.md" {
		t.Errorf("n.md %q", got)
	}
}

func TestApplyIndexInARenamedProject(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.commit(map[string]any{".cg.json": `{"indexes":{"projects":"projects/My Project/index.md","notes":"projects/My Project/n.md","insights":"insights/i.md"}}`, "projects/My Project/index.md": "x"})
	if rep := r.mustApply(); !slices.Equal(rep.Indexes, []MovedIndex{{"notes", "projects/my-project/n.md"}, {"projects", "projects/my-project/index.md"}}) {
		t.Errorf("indexes %+v", rep.Indexes)
	}
}

// The old name isn't left where it is only a part of the new one.
func TestApplyNewNameHasTheOldOne(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	r.commit(map[string]any{"areas/con.md": "x", "n.md": "[[con]]\ncon-y\nmy-con-x\n"})
	rep := r.mustApply(Named{namecheck.ItemHash(namecheck.Area, "con"), "con-x"})
	if r.files()["n.md"] != "[[con-x]]\ncon-y\nmy-con-x\n" || len(rep.Left) != 1 || rep.Left[0].Line != 2 {
		t.Errorf("n.md %q, left %+v", r.files()["n.md"], rep.Left)
	}
}

func TestTidyAndIgnoredFiles(t *testing.T) {
	t.Parallel()
	r, write := tidyFixture(t)
	write(".gitignore", "projects/Old One/.env\n*.log\n")
	write("projects/Old One/.env", "secret")
	write("projects/Old One/a.log", "x")
	write("projects/Old One/plain", "x")
	moved, stays, unignored := Tidy(r.ctx, r.dir, oldToNew)
	if moved != 3 || len(stays) != 0 || !slices.Equal(unignored, []string{"projects/new/.env"}) {
		t.Errorf("moved %d, stays %+v, unignored %q", moved, stays, unignored)
	}
}

// A28, and the permissions of folders that are made.
func TestTidyPermissions(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs permissions that hold")
	}
	r, write := tidyFixture(t)
	write("projects/Old One/open/a", "a")
	write("projects/Old One/shut/b", "b")
	shut := filepath.Join(r.dir, "projects", "Old One", "shut")
	if err := os.Chmod(shut, 0o555); err != nil { //nolint:gosec // the test is about permissions
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) }) //nolint:gosec // so that the folder can be removed
	moved, stays, _ := Tidy(r.ctx, r.dir, oldToNew)
	if moved != 1 || len(stays) != 1 || stays[0].Path != "projects/Old One/shut/b" || r.read("projects/Old One/shut/b") != "b" {
		t.Errorf("moved %d, stays %+v", moved, stays)
	}
	if info, err := os.Stat(filepath.Join(r.dir, "projects", "new", "open")); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("%v, %v", info, err)
	}
}

// A9: signed when git is set to sign commits.
func TestApplySigns(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the fake gpg is a shell script")
	}
	r := newRepo(t)
	r.commit(map[string]any{"projects/My Project/README.md": "x"})
	gpg := filepath.Join(t.TempDir(), "gpg")
	script := "#!/bin/sh\ncat >/dev/null\nprintf '\\n[GNUPG:] SIG_CREATED x\\n' >&2\n" +
		"printf -- '-----BEGIN PGP SIGNATURE-----\\nfake\\n-----END PGP SIGNATURE-----\\n'\n"
	if err := os.WriteFile(gpg, []byte(script), 0o755); err != nil { //nolint:gosec // test script
		t.Fatal(err)
	}
	r.git("config", "gpg.program", gpg)
	r.git("config", "commit.gpgsign", "true")
	r.mustApply()
	if c := r.git("cat-file", "commit", "main"); !strings.Contains(c, "gpgsig -----BEGIN") {
		t.Errorf("not signed:\n%s", c)
	}
}

// A folder that others can't read doesn't become one that they can.
func TestTidyKeepsFoldersPrivate(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("no such permissions")
	}
	r, write := tidyFixture(t)
	write("projects/Old One/sub/a", "a")
	write("projects/new/sub/b", "b")
	old := filepath.Join(r.dir, "projects", "Old One")
	for dir, mode := range map[string]os.FileMode{old: 0o700, filepath.Join(old, "sub"): 0o750} {
		if err := os.Chmod(dir, mode); err != nil {
			t.Fatal(err)
		}
	}
	if moved, stays, _ := Tidy(r.ctx, r.dir, oldToNew); moved != 1 || len(stays) != 0 {
		t.Errorf("moved %d, stays %+v", moved, stays)
	}
	for dir, mode := range map[string]os.FileMode{"new": 0o700, "new/sub": 0o750} {
		if info, err := os.Stat(filepath.Join(r.dir, "projects", dir)); err != nil || info.Mode().Perm() != mode {
			t.Errorf("%s: %v, %v", dir, info.Mode(), err)
		}
	}
}

func TestCauseHasNoPath(t *testing.T) {
	t.Parallel()
	for _, err := range []error{fmt.Errorf("SECRET exists"), &os.PathError{Op: "open", Path: "SECRET", Err: os.ErrPermission}} {
		if got := cause(err); strings.Contains(got, "SECRET") {
			t.Errorf("%q", got)
		}
	}
}

func TestCompleteFindsWhatGitLeftOut(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	tip := r.commit(map[string]any{"projects/My Project/README.md": "x", "other.md": "x"})
	tree, err := ReadTree(r.ctx, r.dir, tip)
	if err != nil {
		t.Fatal(err)
	}
	whole := r.git("rev-parse", "main^{tree}")
	r.commit(map[string]any{"other.md": nil})
	less := r.git("rev-parse", "main^{tree}")
	for id, ok := range map[string]bool{whole: true, less: false} {
		c := &Change{before: tree, ID: id}
		if err := c.complete(r.ctx, nil, nil); (err == nil) != ok {
			t.Errorf("%s: %v", id, err)
		}
	}
	c := &Change{before: tree, ID: whole}
	if err := c.complete(r.ctx, []string{"other.md"}, nil); err == nil {
		t.Error("a file that should be gone wasn't noticed")
	}
}

func TestApplyAndFilesInTheWay(t *testing.T) {
	t.Parallel()
	r := newRepo(t)
	write := func(p string) {
		p = filepath.Join(r.dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil { //nolint:gosec // test folder
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("mine"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	gone := func(p string) {
		if err := os.RemoveAll(filepath.Join(r.dir, filepath.FromSlash(p))); err != nil {
			t.Fatal(err)
		}
	}
	r.commit(map[string]any{"projects/My Project/a/README.md": "x", "areas/Ops.md": "x"})
	for _, p := range []string{"projects/my-project/a/README.md", "projects/my-project/a", session.RenamesFile} {
		write(p)
		r.unchanged(session.QuotePath(p))
		gone("projects/my-project")
		gone(session.RenamesFile)
	}
	write("projects/my-project/other")                                                           // not where a file goes
	if err := os.Mkdir(filepath.Join(r.dir, "projects", "my-project", "a"), 0o755); err != nil { //nolint:gosec // test folder
		t.Fatal(err)
	}
	r.commit(map[string]any{"projects/My Project/a/README.md": nil, "projects/My Project/a": "x"})
	r.mustApply()
}

// What the check before landing can't see stops the run, and a link doesn't make
// the user's file look like git's.
func TestFilesInTheWayWithoutAnAnswer(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs links, and permissions that hold")
	}
	dir := t.TempDir()
	mine := filepath.Join(dir, "projects", "new", "sub")
	if err := os.MkdirAll(mine, 0o755); err != nil { //nolint:gosec // test folder
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mine, "f"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "projects", "Old"), 0o755); err != nil { //nolint:gosec // test folder
		t.Fatal(err)
	}
	if err := os.Symlink("../new/sub", filepath.Join(dir, "projects", "Old", "sub")); err != nil {
		t.Fatal(err)
	}
	p := place{from: "projects/Old/sub/f", to: "projects/new/sub/f"}
	if got, err := occupant(dir, p); got != p.to || err != nil {
		t.Errorf("%q, %v", got, err)
	}
	if err := os.Chmod(mine, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(mine, 0o755) }) //nolint:gosec // so that it can be removed
	if got, err := occupant(dir, p); err == nil {
		t.Errorf("%q without an error", got)
	}
}

// A7a: what is accepted is an ordinary repository, from each of its worktrees.
func TestCheckMainCheckout(t *testing.T) {
	const ws = "vault/"
	type layout struct {
		name   string
		prefix string
		init   []string
		change func(r *repo, base string)
		// linkedOnly is whether it is tried only from the linked worktree.
		submodule, linkedOnly, accepted bool
	}
	branchWithout := func(file string) func(*repo, string) {
		return func(r *repo, _ string) {
			r.git("switch", "--quiet", "--orphan", "pages")
			if file != "" {
				if err := os.WriteFile(filepath.Join(r.dir, file), nil, 0o600); err != nil {
					r.t.Fatal(err)
				}
				r.git("add", file)
			}
			r.git("commit", "--quiet", "--allow-empty", "-m", "pages")
		}
	}
	for _, l := range []layout{
		{name: "ordinary", accepted: true},
		{name: "workspace in a folder", prefix: ws, accepted: true},
		{name: "main checkout without the workspace", change: branchWithout(""), accepted: true},
		{name: "a file called as the workspace's folder", prefix: ws, change: branchWithout("vault"), accepted: true},
		{name: "sparse main checkout without the workspace", prefix: ws, linkedOnly: true, accepted: true, change: func(r *repo, _ string) {
			r.git("sparse-checkout", "set", "other")
			if _, err := os.Lstat(filepath.Join(r.dir, "vault", ".cg.json")); err == nil {
				r.t.Fatal("the workspace is still there")
			}
		}},
		{name: "separate git folder", init: []string{"elsewhere.git"}},
		{name: "separate git folder called .git", init: []string{"store", ".git"}},
		{name: "submodule", submodule: true},
		{name: "core.worktree", linkedOnly: true, change: func(r *repo, base string) {
			r.git("config", "extensions.worktreeConfig", "true")
			r.git("config", "--worktree", "core.worktree", base)
		}},
	} {
		t.Run(l.name, func(t *testing.T) {
			t.Parallel()
			r := newRepo(t)
			base, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range []string{l.prefix + ".cg.json", "other/f"} {
				p := filepath.Join(r.dir, filepath.FromSlash(f))
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil { //nolint:gosec // test folder
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte("{}"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			r.git("add", ".")
			r.git("commit", "--quiet", "-m", "workspace")
			if l.init != nil {
				to := filepath.Join(append([]string{base}, l.init...)...)
				if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil { //nolint:gosec // test folder
					t.Fatal(err)
				}
				r.git("init", "--quiet", "--separate-git-dir", to)
			}
			main, linked := r.dir, filepath.Join(base, "linked")
			if l.submodule {
				super := filepath.Join(base, "super")
				main = filepath.Join(super, "sub")
				r.git("init", "--quiet", super)
				r.git("-C", super, "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", r.dir, "sub")
			}
			r.git("-C", main, "worktree", "add", "--quiet", "-b", "linked", linked)
			if l.change != nil {
				l.change(r, base)
			}
			dirs := []string{filepath.Join(linked, filepath.FromSlash(l.prefix))}
			if !l.linkedOnly {
				at := filepath.Join(main, filepath.FromSlash(l.prefix))
				if info, err := os.Stat(at); err != nil || !info.IsDir() {
					at = main
				}
				dirs = append(dirs, at)
			}
			for _, dir := range dirs {
				if err := CheckMainCheckout(r.ctx, dir); (err == nil) != l.accepted {
					t.Errorf("in %s: %v", dir, err)
				}
			}
		})
	}
}

// A line break in a worktree's path can look like another entry of git's list,
// also like a bare repository.
func TestCheckMainCheckoutLineBreak(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a line break in a path")
	}
	t.Parallel()
	r := newRepo(t)
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	main, linked := base+"/m\nbare\n\nworktree x", filepath.Join(base, "linked")
	r.git("clone", "--quiet", r.dir, main)
	r.git("-C", main, "worktree", "add", "--quiet", "-b", "linked", linked)
	if err := CheckMainCheckout(r.ctx, linked); err == nil {
		t.Error("accepted")
	}
}

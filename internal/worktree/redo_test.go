package worktree

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/namecheck"
	"github.com/mnemcik/consigliere/internal/rename"
	"github.com/mnemcik/consigliere/internal/session"
	"github.com/mnemcik/consigliere/internal/workspace"
)

var (
	oldProject = session.Rename{Kind: session.RenameProject, Old: "Old One", New: "new-one"}
	oldArea    = session.Rename{Kind: session.RenameArea, Old: "Home Lab", New: "home-lab"}
)

// renamed is a workspace with a session's worktree made before its landing branch
// renames things.
type renamed struct {
	t        *testing.T
	ctx      context.Context
	root, wt string
	strategy string
	log      bytes.Buffer
}

func newRenamed(t *testing.T, strategy string) *renamed {
	t.Helper()
	r := &renamed{t: t, strategy: strategy}
	opt := localOpts
	if strategy == workspace.StrategyLocal {
		r.ctx, r.root = setupLocalWorkspace(t)
	} else {
		r.ctx, r.root = setupWorkspace(t)
		opt = defaultOpts
	}
	r.git(r.root, "config", "core.autocrlf", "false")
	r.commit(r.root, "start", map[string]string{
		".cg.json":                   "{}\n",
		".gitignore":                 "*.log\n",
		"projects/TODO.md":           "# Projects\n\n- [Old One](Old%20One/README.md) in work\n- [other](other/README.md) idle\n",
		"projects/Old One/README.md": "---\nareas: Home Lab\n---\n# Old One\n\ntext\n",
		"projects/Old One/plan.md":   "one\ntwo\nthree\n",
		"projects/other/README.md":   "# Other\n\nSee [it](../Old%20One/plan.md).\n",
		"areas/Home Lab.md":          "# Home Lab\n",
		"notes/n.md":                 "a\nb\nc\n",
	})
	r.push()
	wt, err := Create(r.ctx, "s", opt(r.root), &r.log)
	if err != nil {
		t.Fatal(err)
	}
	r.wt = wt
	return r
}

func (r *renamed) git(dir string, args ...string) string {
	r.t.Helper()
	out, err := gitx.Run(r.ctx, dir, args...)
	if err != nil {
		r.t.Fatalf("git %v: %v", args, err)
	}
	return out
}

func (r *renamed) push() {
	r.t.Helper()
	if r.strategy != workspace.StrategyLocal {
		r.git(r.root, "push", "--quiet", "origin", "main")
	}
}

// write puts files into the checkout; one with the content "-" is deleted.
func (r *renamed) write(dir string, files map[string]string) {
	r.t.Helper()
	for p, text := range files {
		p = filepath.Join(dir, filepath.FromSlash(p))
		if text == "-" {
			if err := os.Remove(p); err != nil {
				r.t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
}

func (r *renamed) commit(dir, message string, files map[string]string) {
	r.t.Helper()
	r.write(dir, files)
	for p := range files {
		r.git(dir, "add", "-A", "--", p)
	}
	r.git(dir, "commit", "--quiet", "--allow-empty", "-m", message)
}

func (r *renamed) read(dir, p string) string {
	data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(p)))
	if err != nil {
		return ""
	}
	return string(data)
}

// rename makes renames on the landing branch, in the main checkout.
func (r *renamed) rename(renames ...session.Rename) {
	r.t.Helper()
	tree, err := rename.ReadTree(r.ctx, r.root, r.git(r.root, "rev-parse", "HEAD"))
	if err != nil {
		r.t.Fatal(err)
	}
	record, err := tree.Record(r.ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	for _, one := range renames {
		record.Add(one)
	}
	data, err := record.Marshal()
	if err != nil {
		r.t.Fatal(err)
	}
	c, err := rename.Step(r.ctx, tree, renames, rename.Options{Indexes: namecheck.IndexPaths(nil), Record: data})
	if err != nil {
		r.t.Fatal(err)
	}
	id, err := gitx.CommitTree(r.ctx, r.root, c.ID, tree.Commit, "rename")
	if err != nil {
		r.t.Fatal(err)
	}
	r.git(r.root, "merge", "--quiet", "--ff-only", id)
	r.push()
}

func (r *renamed) land() error {
	r.t.Helper()
	r.log.Reset()
	opt := landOpts(r.wt)
	opt.Strategy = r.strategy
	opt.Names = &NamesOptions{Root: r.wt}
	_, err := Land(r.ctx, opt, &r.log)
	return err
}

func (r *renamed) mustLand() {
	r.t.Helper()
	if err := r.land(); err != nil {
		r.t.Fatalf("land: %v\n%s", err, r.log.String())
	}
}

// landed is the branch that the land updated.
func (r *renamed) landed() string {
	switch r.strategy {
	case workspace.StrategyLocal:
		return "main"
	case workspace.StrategyPR:
		return "origin/session/s"
	}
	return "origin/main"
}

// has checks a file on the landed branch; want "-" is for one that isn't there.
func (r *renamed) has(p, want string) {
	r.t.Helper()
	got := "-"
	if out, err := gitx.RunRaw(r.ctx, r.wt, "show", r.landed()+":"+p); err == nil {
		got = string(out)
	}
	if got != want {
		r.t.Errorf("%s is %q, want %q\n%s", p, got, want, r.log.String())
	}
}

func (r *renamed) said(parts ...string) {
	r.t.Helper()
	for _, p := range parts {
		if !strings.Contains(r.log.String(), p) {
			r.t.Errorf("the output lacks %q:\n%s", p, r.log.String())
		}
	}
}

// asBefore checks that landing didn't look at the branch as one with old names.
func (r *renamed) asBefore() {
	r.t.Helper()
	for _, p := range []string{"with the new names", "has old names"} {
		if strings.Contains(r.log.String(), p) {
			r.t.Errorf("the output has %q:\n%s", p, r.log.String())
		}
	}
}

// ghList puts a gh on PATH that answers `pr list` with list and anything else
// with a URL.
func ghList(t *testing.T, list string) {
	t.Helper()
	ghFork(t, list, "echo '{\"isFork\":false,\"parent\":null}'")
}

// ghFork is ghList with an answer to `repo view` too.
func ghFork(t *testing.T, list, view string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("fake gh is a shell script")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nif [ \"$2\" = list ]; then\n  " + list + "\nelif [ \"$1\" = repo ]; then\n  " + view + "\nelse\n  echo https://example.com/pull/1\nfi\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil { //nolint:gosec // test script
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

const noPR = "echo '[]'"

// B1.
func TestLandAfterRename(t *testing.T) {
	for _, strategy := range []string{workspace.StrategyLocal, workspace.StrategyDirectToMain, workspace.StrategyPR} {
		t.Run(strategy, func(t *testing.T) {
			if strategy == workspace.StrategyPR {
				ghList(t, noPR)
			}
			r := newRenamed(t, strategy)
			r.write(r.wt, map[string]string{"projects/Old One/added.md": "new\n",
				"projects/TODO.md": "# Projects\n\n- [Old One](Old%20One/README.md) done\n- [other](other/README.md) idle\n"})
			r.git(r.wt, "add", "projects")
			r.git(r.wt, "-c", "user.name=Ann", "commit", "--quiet", "--date=2020-01-02T03:04:05+0600", "-m", "work\n\nmore about it")
			r.commit(r.wt, "a new use", map[string]string{"notes/use.md": "---\nareas: Home Lab\n---\n[plan](../projects/Old%20One/plan.md)\n"})
			r.rename(oldProject, oldArea)
			r.commit(r.root, "later", map[string]string{"notes/n.md": "a\nb\nC\n"})
			r.push()
			main := r.git(r.root, "rev-parse", "HEAD")
			r.mustLand()

			r.has("projects/new-one/added.md", "new\n")
			r.has("projects/TODO.md", "# Projects\n\n- [Old One](new-one/README.md) done\n- [other](other/README.md) idle\n")
			r.has("notes/use.md", "---\nareas: home-lab\n---\n[plan](../projects/new-one/plan.md)\n")
			r.has("projects/Old One/added.md", "-")
			r.has("notes/n.md", "a\nb\nC\n")
			if got := r.git(r.wt, "diff", "--name-only", main, r.landed()); got != "notes/use.md\nprojects/TODO.md\nprojects/new-one/added.md" {
				t.Errorf("changed on the landing branch: %s", got)
			}
			if got := r.git(r.wt, "log", "--format=%an %aI %B", main+".."+r.landed()); got !=
				"Test "+r.git(r.wt, "log", "-1", "--format=%aI")+" a new use\n\nAnn 2020-01-02T03:04:05+06:00 work\n\nmore about it" {
				t.Errorf("commits: %s", got)
			}
			r.said(`project "Old One" is now new-one`, `area "Home Lab" is now home-lab`)
		})
	}
}

// B2.
func TestLandRenameAndMerges(t *testing.T) {
	t.Parallel()
	r := newRenamed(t, workspace.StrategyLocal)
	r.commit(r.wt, "one", map[string]string{"projects/Old One/plan.md": "ONE\ntwo\nthree\n"})
	r.commit(r.root, "before", map[string]string{"notes/n.md": "A\nb\nc\n"})
	r.git(r.wt, "merge", "--quiet", "--no-edit", "main")
	r.commit(r.wt, "two", map[string]string{"projects/Old One/b.md": "b\n"})
	r.rename(oldProject)
	r.git(r.wt, "-c", "merge.directoryRenames=true", "merge", "--quiet", "--no-edit", "main")
	r.commit(r.wt, "three", map[string]string{"projects/new-one/c.md": "[l](../../areas/Home%20Lab.md)\n"})
	r.rename(oldArea)
	r.mustLand()
	if n := strings.Count(r.log.String(), "it is a merge, and a rebase keeps none"); n != 2 {
		t.Errorf("%d merges named:\n%s", n, r.log.String())
	}
	r.has("projects/new-one/plan.md", "ONE\ntwo\nthree\n")
	r.has("projects/new-one/b.md", "b\n")
	r.has("projects/new-one/c.md", "[l](../../areas/home-lab.md)\n")
	r.has("projects/Old One/plan.md", "-")
}

// B3, and the commits that are left out.
func TestLandBranchThatRenamedByHand(t *testing.T) {
	t.Parallel()
	r := newRenamed(t, workspace.StrategyLocal)
	r.commit(r.wt, "one", map[string]string{"projects/Old One/a.md": "a\n"})
	r.commit(r.wt, "picked", map[string]string{"projects/Old One/plan.md": "one\ntwo\n3\n"})
	r.git(r.wt, "mv", "projects/Old One", "projects/new-one")
	r.git(r.wt, "commit", "--quiet", "-m", "by hand")
	r.commit(r.wt, "two", map[string]string{"projects/new-one/b.md": "b\n"})
	r.commit(r.wt, "nothing", nil)
	r.commit(r.root, "picked", map[string]string{"projects/Old One/plan.md": "one\ntwo\n3\n"})
	r.commit(r.root, "other", map[string]string{"projects/Old One/plan.md": "1\ntwo\n3\n"})
	r.rename(oldProject)
	r.mustLand()
	r.has("projects/new-one/a.md", "a\n")
	r.has("projects/new-one/b.md", "b\n")
	r.has("projects/new-one/plan.md", "1\ntwo\n3\n")
	if got := r.git(r.root, "log", "-3", "--format=%s"); got != "nothing\ntwo\none" {
		t.Errorf("commits: %s", got)
	}
	r.said(`"by hand": it only makes or undoes these renames`, `"picked": its change is on the landing branch already`)
}

// A commit that was picked between two renames shows both names there. It isn't
// recognised, but its change isn't made twice.
func TestLandPickedBetweenRenames(t *testing.T) {
	t.Parallel()
	r := newRenamed(t, workspace.StrategyLocal)
	line := "see projects/Old One/plan.md and areas/Home Lab.md\n"
	r.commit(r.wt, "picked", map[string]string{"notes/n.md": "a\nb\n" + line})
	r.commit(r.wt, "more", map[string]string{"projects/Old One/a.md": "a\n"})
	r.rename(oldProject)
	r.commit(r.root, "picked", map[string]string{"notes/n.md": "a\nb\nsee projects/new-one/plan.md and areas/Home Lab.md\n"})
	r.rename(oldArea)
	r.mustLand()
	r.has("notes/n.md", "a\nb\nsee projects/new-one/plan.md and areas/home-lab.md\n")
	r.has("projects/new-one/a.md", "a\n")
	if got := r.git(r.root, "log", "-2", "--format=%s"); got != "more\nrename" {
		t.Errorf("commits: %s", got)
	}
}

// A commit whose change landed after the rename is left out, and named.
func TestLandPickedAfterRename(t *testing.T) {
	t.Parallel()
	r := newRenamed(t, workspace.StrategyLocal)
	r.commit(r.wt, "picked", map[string]string{"projects/Old One/a.md": "a\n"})
	r.commit(r.wt, "more", map[string]string{"projects/Old One/b.md": "b\n"})
	r.rename(oldProject)
	r.commit(r.root, "theirs", map[string]string{"projects/new-one/a.md": "a\n"})
	r.mustLand()
	r.said(`"picked": its change is on the landing branch already`)
	r.has("projects/new-one/b.md", "b\n")
}

// What only the branch's record has stays in it.
func TestLandKeepsOwnRecord(t *testing.T) {
	t.Parallel()
	r := newRenamed(t, workspace.StrategyLocal)
	r.commit(r.wt, "own", map[string]string{"projects/Old One/a.md": "a\n",
		session.RenamesFile: `{"renames":[{"kind":"project","old":"My Own","new":"my-own"}]}`})
	r.rename(oldProject)
	r.mustLand()
	r.has(session.RenamesFile, "{\n  \"renames\": [\n    {\"kind\":\"project\",\"old\":\"My Own\",\"new\":\"my-own\"},\n"+
		"    {\"kind\":\"project\",\"old\":\"Old One\",\"new\":\"new-one\"}\n  ]\n}\n")
}

// With two new names for one old name, only one entry could stay.
func TestLandRenamedOtherwise(t *testing.T) {
	t.Parallel()
	r := newRenamed(t, workspace.StrategyLocal)
	r.git(r.wt, "mv", "projects/Old One", "projects/my-one")
	r.commit(r.wt, "mine", map[string]string{session.RenamesFile: `{"renames":[{"kind":"project","old":"Old One","new":"my-one"}]}`})
	r.rename(oldProject)
	before := r.git(r.wt, "rev-parse", "HEAD")
	if err := r.land(); err == nil {
		t.Error("landed")
	}
	r.said(`records another new name for "Old One" than the landing branch`)
	if got := r.git(r.wt, "rev-parse", "session/s"); got != before {
		t.Error("the branch was redone")
	}
}

// A rebase can stop without a conflict, here for a signature.
func TestLandRenameStopsWithoutConflict(t *testing.T) {
	t.Parallel()
	r := newRenamed(t, workspace.StrategyLocal)
	r.commit(r.wt, "mine", map[string]string{"projects/Old One/a.md": "a\n"})
	r.commit(r.root, "later", map[string]string{"notes/n.md": "a\nb\nC\n"})
	r.rename(oldProject)
	r.git(r.root, "config", "gpg.program", filepath.Join(t.TempDir(), "none"))
	r.git(r.root, "config", "commit.gpgsign", "true")
	err := r.land()
	wantExit(t, err, cgerr.ExitConflict, &r.log)
	if !strings.Contains(err.Error(), "stopped without a conflict") || !strings.Contains(err.Error(), "gpg") {
		t.Errorf("%v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(r.root, ".git", "worktrees", "*", "cg-redo*")); len(left) > 0 {
		t.Errorf("left behind: %q", left)
	}
}

// An entry this cg doesn't know stays too, also in a commit of its own, and a
// record that can't be read keeps the branch as it is.
func TestLandKeepsUnknownEntries(t *testing.T) {
	t.Parallel()
	idea := `{"kind":"idea","old":"My Idea","new":"my-idea"}`
	r := newRenamed(t, workspace.StrategyLocal)
	r.commit(r.wt, "mine", map[string]string{"projects/Old One/a.md": "a\n"})
	r.commit(r.wt, "entry", map[string]string{session.RenamesFile: `{"renames":[` + strings.ReplaceAll(idea, ",", ", ") + `]}`})
	r.rename(oldProject)
	r.mustLand()
	r.has("projects/new-one/a.md", "a\n")
	if got := r.read(r.wt, session.RenamesFile); !strings.Contains(got, idea) || !strings.Contains(got, `"new-one"`) {
		t.Errorf("the record is %s\n%s", got, r.log.String())
	}
	if strings.Contains(r.log.String(), "left out") {
		t.Errorf("%s", r.log.String())
	}

	// Taken out again on the branch, in either form, or changed.
	for _, record := range []string{`{"renames":[]}`, "-", `{"renames":[` + strings.ReplaceAll(idea, "my-idea", "our-idea") + `]}`} {
		r = newRenamed(t, workspace.StrategyLocal)
		r.commit(r.root, "entry", map[string]string{session.RenamesFile: `{"renames":[` + idea + `]}`})
		r.git(r.wt, "merge", "--quiet", "--ff-only", "main")
		r.commit(r.wt, "out", map[string]string{"projects/Old One/a.md": "a\n", session.RenamesFile: record})
		r.rename(oldProject)
		before := r.git(r.wt, "rev-parse", "HEAD")
		_ = r.land()
		r.said("removes or changes an entry of the record of renames that this version of cg doesn't know")
		if got := r.git(r.wt, "rev-parse", "session/s"); got != before {
			t.Error("the branch was redone")
		}
	}

	// A broken record from before the branch, repaired since, is no reason.
	r = newRenamed(t, workspace.StrategyLocal)
	r.commit(r.root, "broken", map[string]string{session.RenamesFile: "{"})
	r.git(r.wt, "merge", "--quiet", "--ff-only", "main")
	r.commit(r.wt, "mine", map[string]string{"projects/Old One/a.md": "a\n"})
	r.commit(r.root, "repaired", map[string]string{session.RenamesFile: "{\"renames\":[]}"})
	r.rename(oldProject)
	r.mustLand()
	r.has("projects/new-one/a.md", "a\n")

	r = newRenamed(t, workspace.StrategyLocal)
	r.commit(r.wt, "broken", map[string]string{"projects/Old One/a.md": "a\n", session.RenamesFile: "{"})
	r.rename(oldProject)
	_ = r.land()
	r.said("a record of renames that can't be read")
	r.git(r.wt, "rebase", "--abort")
	if got := r.read(r.wt, session.RenamesFile); got != "{" {
		t.Errorf("the record is %q", got)
	}
}

// B4, B5.
func TestLandRenameConflict(t *testing.T) {
	t.Parallel()
	for _, abort := range []bool{false, true} {
		r := newRenamed(t, workspace.StrategyLocal)
		r.commit(r.wt, "mine", map[string]string{"projects/Old One/plan.md": "one\nMINE\nthree\n"})
		r.rename(oldProject)
		r.commit(r.root, "theirs", map[string]string{"projects/new-one/plan.md": "one\nTHEIRS\nthree\n"})
		before := r.git(r.wt, "rev-parse", "HEAD")
		err := r.land()
		wantExit(t, err, cgerr.ExitConflict, &r.log)
		if !strings.Contains(err.Error(), rename.DataNotice+" Conflicts: projects/new-one/plan.md") || !strings.Contains(err.Error(), "git rebase --abort") {
			t.Errorf("%v", err)
		}
		if got := r.git(r.wt, "rev-parse", "session/s"); got != before {
			t.Error("the branch moved")
		}
		if abort {
			r.git(r.wt, "rebase", "--abort")
			if got := r.git(r.wt, "rev-parse", "HEAD"); got != before || r.read(r.wt, "projects/Old One/plan.md") != "one\nMINE\nthree\n" {
				t.Error("not as it was")
			}
			r.commit(r.root, "gives way", map[string]string{"projects/new-one/plan.md": "one\ntwo\nthree\n"})
			r.rename(oldArea)
			r.mustLand()
			r.has("projects/new-one/plan.md", "one\nMINE\nthree\n")
			continue
		}
		r.write(r.wt, map[string]string{"projects/new-one/plan.md": "one\nBOTH\nthree\n", "projects/Old One/x.log": "log\n"})
		r.git(r.wt, "add", "projects/new-one/plan.md")
		r.git(r.wt, "-c", "core.editor=true", "rebase", "--continue")
		r.mustLand()
		r.has("projects/new-one/plan.md", "one\nBOTH\nthree\n")
		// B18 after a rebase finished by hand.
		if r.read(r.wt, "projects/new-one/x.log") != "log\n" {
			t.Errorf("not moved: %s", r.log.String())
		}
	}
}

func TestLandRenameCannotStart(t *testing.T) {
	t.Parallel()
	r := newRenamed(t, workspace.StrategyLocal)
	r.commit(r.wt, "mine", map[string]string{"projects/Old One/a.md": "a\n"})
	r.commit(r.root, "file", map[string]string{"notes/way.md": "theirs\n"})
	r.rename(oldProject)
	r.write(r.wt, map[string]string{"notes/way.md": "untracked\n"})
	before := r.git(r.wt, "rev-parse", "HEAD")
	err := r.land()
	var coded *cgerr.CodedError
	if err == nil || errors.As(err, &coded) || // cg exits 1 for an error without a code
		!strings.Contains(err.Error(), rename.DataNotice+` git says: "error: `) || !strings.Contains(err.Error(), "notes/way.md") || !strings.HasSuffix(err.Error(), `"`) {
		t.Fatalf("%v", err)
	}
	if r.git(r.wt, "symbolic-ref", "HEAD") != "refs/heads/session/s" || r.git(r.wt, "rev-parse", "HEAD") != before ||
		r.read(r.wt, "notes/way.md") != "untracked\n" || gitx.RebasingBranch(r.ctx, r.wt) != "" || r.git(r.wt, "status", "--porcelain") != "?? notes/way.md" {
		t.Error("something changed: " + r.git(r.wt, "status"))
	}
}

// B6.
func TestLandRenameTakenBack(t *testing.T) {
	t.Parallel()
	t.Run("on the branch", func(t *testing.T) {
		r := newRenamed(t, workspace.StrategyLocal)
		r.rename(oldProject)
		r.git(r.wt, "merge", "--quiet", "--ff-only", "main")
		r.git(r.wt, "revert", "--no-edit", "HEAD")
		r.commit(r.root, "later", map[string]string{"notes/n.md": "a\nb\nC\n"})
		r.mustLand()
		r.said("takes a rename back")
		r.has("projects/Old One/plan.md", "one\ntwo\nthree\n")
		r.has("projects/new-one/plan.md", "-")
	})
	for _, keep := range []bool{false, true} {
		t.Run("on the landing branch", func(t *testing.T) {
			r := newRenamed(t, workspace.StrategyLocal)
			r.commit(r.wt, "mine", map[string]string{"projects/Old One/plan.md": "one\nMINE\nthree\n"})
			r.rename(oldProject)
			record := r.read(r.root, session.RenamesFile)
			r.git(r.root, "revert", "--no-edit", "HEAD")
			if keep {
				r.commit(r.root, "entry", map[string]string{session.RenamesFile: record})
			}
			r.mustLand()
			r.asBefore()
			r.has("projects/Old One/plan.md", "one\nMINE\nthree\n")
			r.has("projects/new-one/plan.md", "-")
		})
	}
	t.Run("both folders", func(t *testing.T) {
		r := newRenamed(t, workspace.StrategyLocal)
		r.commit(r.wt, "mine", map[string]string{"projects/Old One/a.md": "a\n"})
		r.rename(oldProject)
		r.commit(r.root, "left", map[string]string{"projects/Old One/left.md": "left\n"})
		r.mustLand()
		r.has("projects/new-one/a.md", "a\n")
		r.has("projects/Old One/a.md", "-")
		r.has("projects/Old One/left.md", "left\n")
	})
	t.Run("a new project", func(t *testing.T) {
		r := newRenamed(t, workspace.StrategyLocal)
		r.rename(oldProject)
		r.commit(r.root, "again", map[string]string{"projects/Old One/first.md": "# Another\n"})
		r.git(r.wt, "merge", "--quiet", "--ff-only", "main")
		r.commit(r.wt, "mine", map[string]string{"projects/Old One/a.md": "a\n"})
		r.commit(r.root, "later", map[string]string{"notes/n.md": "a\nb\nC\n"})
		r.mustLand()
		r.asBefore()
		r.has("projects/Old One/a.md", "a\n")
		r.has("projects/new-one/a.md", "-")
	})
}

// B7.
func TestLandRenameFilesInTheWay(t *testing.T) {
	t.Parallel()
	r := newRenamed(t, workspace.StrategyLocal)
	r.commit(r.wt, "mine", map[string]string{"projects/Old One/a.log.md": "a\n"})
	r.rename(oldProject)
	before := r.git(r.wt, "rev-parse", "HEAD")
	refused := func(name string) {
		t.Helper()
		err := r.land()
		wantExit(t, err, cgerr.ExitDirty, &r.log)
		if !strings.Contains(err.Error(), name) {
			t.Errorf("doesn't name %s: %v", name, err)
		}
		if r.git(r.wt, "rev-parse", "HEAD") != before || r.git(r.wt, "symbolic-ref", "HEAD") != "refs/heads/session/s" {
			t.Error("something changed")
		}
	}
	r.write(r.wt, map[string]string{"notes/n.md": "changed\n"})
	refused("notes/n.md")
	r.git(r.wt, "add", "notes/n.md")
	refused("notes/n.md")
	r.git(r.wt, "reset", "--quiet", "--hard")

	r.write(r.wt, map[string]string{"projects/new-one/plan.md": "untracked\n"})
	refused("projects/new-one/plan.md")
	r.write(r.wt, map[string]string{".git-exclude": "", "projects/new-one/plan.md": "-"})
	exclude := r.git(r.wt, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude")
	if err := os.MkdirAll(filepath.Dir(exclude), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exclude, []byte("new-one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.write(r.wt, map[string]string{"projects/new-one/a.log.md": "ignored\n"})
	refused("projects/new-one/a.log.md")
	r.write(r.wt, map[string]string{"projects/new-one/a.log.md": "-"})
	r.mustLand()
}

// B7, B18: only upper and lower case differ.
func TestLandRenameOfCase(t *testing.T) {
	t.Parallel()
	r := newRenamed(t, workspace.StrategyLocal)
	r.commit(r.root, "p", map[string]string{"projects/Mixed/README.md": "# m\n", "projects/Mixed/b.md": "b\n"})
	r.git(r.wt, "merge", "--quiet", "--ff-only", "main")
	r.commit(r.wt, "mine", map[string]string{"projects/Mixed/a.md": "a\n"})
	r.write(r.wt, map[string]string{"projects/Mixed/x.log": "x\n"})
	r.rename(session.Rename{Kind: session.RenameProject, Old: "Mixed", New: "mixed"})
	r.mustLand()
	r.has("projects/mixed/a.md", "a\n")
	r.has("projects/Mixed/a.md", "-")
	if got := r.git(r.wt, "status", "--porcelain"); got != "" {
		t.Errorf("status: %s", got)
	}
	if r.read(r.wt, "projects/mixed/x.log") != "x\n" {
		t.Error("x.log is lost")
	}
	list, err := os.ReadDir(filepath.Join(r.wt, "projects"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range list {
		if e.Name() == "Mixed" {
			t.Error("the folder has its old spelling")
		}
	}
}

// B8.
func TestLandRenameBothFolders(t *testing.T) {
	t.Parallel()
	r := newRenamed(t, workspace.StrategyLocal)
	r.commit(r.wt, "both", map[string]string{"projects/new-one/plan.md": "another\n"})
	r.rename(oldProject)
	wantExit(t, r.land(), cgerr.ExitConflict, &r.log) // as today
	r.said("under the old and the new name")
	// The same content in both isn't a clash.
	r = newRenamed(t, workspace.StrategyLocal)
	r.commit(r.wt, "both", map[string]string{"projects/new-one/plan.md": "one\ntwo\nthree\n", "projects/new-one/b.md": "b\n"})
	r.rename(oldProject)
	r.mustLand()
	r.has("projects/new-one/b.md", "b\n")
	r.has("projects/Old One/plan.md", "-")
}

// B9.
func TestLandRenamePullRequests(t *testing.T) {
	start := func(t *testing.T, list string) *renamed {
		ghList(t, list)
		r := newRenamed(t, workspace.StrategyPR)
		r.commit(r.wt, "mine", map[string]string{"projects/Old One/a.md": "a\n"})
		return r
	}
	asToday := func(t *testing.T, r *renamed, why string) {
		t.Helper()
		head := r.git(r.wt, "rev-parse", "HEAD")
		_ = r.land()
		r.said(why)
		if r.git(r.wt, "rev-parse", "HEAD") != head {
			t.Error("the branch was redone")
		}
	}
	for name, list := range map[string]string{"open": "echo '[{\"number\":1}]'", "gh can't tell": "exit 1"} {
		t.Run(name, func(t *testing.T) {
			r := start(t, list)
			r.rename(oldProject)
			asToday(t, r, "open pull request")
			r.has("projects/Old One/a.md", "a\n")
		})
	}
	t.Run("a merge", func(t *testing.T) {
		r := start(t, noPR)
		r.commit(r.root, "later", map[string]string{"notes/n.md": "a\nb\nC\n"})
		r.git(r.wt, "merge", "--quiet", "--no-edit", "main")
		r.push()
		r.rename(oldProject)
		asToday(t, r, "a merge of its own")
		r.has("projects/Old One/a.md", "a\n")
	})
	t.Run("a copy with a merge", func(t *testing.T) {
		r := start(t, noPR)
		r.commit(r.root, "later", map[string]string{"notes/n.md": "a\nb\nC\n"})
		r.git(r.wt, "merge", "--quiet", "--no-edit", "main")
		r.push()
		r.mustLand()
		at := r.git(r.wt, "rev-parse", "HEAD")
		r.rename(oldProject)
		// The user rebases by hand, which leaves the merge out.
		r.git(r.wt, "fetch", "--quiet", "origin")
		r.git(r.wt, "-c", "merge.directoryRenames=true", "rebase", "--quiet", "origin/main")
		if err := r.land(); err == nil {
			t.Error("landed")
		}
		if got := r.git(r.root, "ls-remote", "origin", "refs/heads/session/s"); !strings.HasPrefix(got, at) {
			t.Error("the copy with a merge was replaced")
		}
	})
	t.Run("open where the push goes", func(t *testing.T) {
		r := start(t, `case "$*" in *--repo=*) echo '[{"number":1}]' ;; *) echo '[]' ;; esac`)
		r.rename(oldProject)
		asToday(t, r, "open pull request")
	})
	for name, view := range map[string]string{
		"open at the fork's parent":       `echo '{"isFork":true,"parent":{"name":"up","owner":{"login":"acme"}}}'`,
		"open at the parent's parent":     `case "$*" in *mid/r) p='{"name":"up","owner":{"login":"acme"}}' ;; *) p='{"name":"r","owner":{"login":"mid"}}' ;; esac; echo "{\"isFork\":true,\"parent\":$p}"`,
		"gh can't tell the fork's parent": "exit 1",
		"a fork without a parent":         `echo '{"isFork":true,"parent":null}'`,
		"gh doesn't say if it is a fork":  `echo '{"parent":null}'`,
	} {
		t.Run(name, func(t *testing.T) {
			r := start(t, noPR)
			ghFork(t, `case "$*" in *acme/up*) echo '[{"number":1}]' ;; *) echo '[]' ;; esac`, view)
			r.rename(oldProject)
			asToday(t, r, "open pull request")
		})
	}
	t.Run("old names left after a rebase by hand", func(t *testing.T) {
		r := start(t, noPR)
		r.mustLand()
		at := r.git(r.wt, "rev-parse", "HEAD")
		r.rename(oldProject)
		r.git(r.wt, "fetch", "--quiet", "origin")
		r.git(r.wt, "-c", "merge.directoryRenames=true", "rebase", "--quiet", "origin/main")
		r.commit(r.root, "later", map[string]string{"notes/n.md": "a\nb\nC\n"})
		r.git(r.wt, "merge", "--quiet", "--no-edit", "--no-ff", "main")
		r.rename(oldArea)
		asToday(t, r, "a merge of its own")
		if got := r.git(r.root, "ls-remote", "origin", "refs/heads/session/s"); !strings.HasPrefix(got, at) {
			t.Error("the copy was replaced by a branch with old names")
		}
	})
	t.Run("a clone that keeps another branch", func(t *testing.T) {
		r := start(t, noPR)
		r.git(r.root, "config", "remote.origin.fetch", "+refs/heads/dev:refs/remotes/origin/dev")
		r.git(r.root, "update-ref", "-d", "refs/remotes/origin/main")
		r.git(r.root, "tag", "refs/remotes/origin/main", "main") // not the copy
		r.mustLand()
		r.said("this clone doesn't keep origin's main")
		if got := r.git(r.root, "ls-remote", "origin", "refs/heads/session/s"); !strings.HasPrefix(got, r.git(r.wt, "rev-parse", "HEAD")) {
			t.Errorf("not pushed: %q", got)
		}
	})
	t.Run("a copy of this branch", func(t *testing.T) {
		r := start(t, noPR)
		r.mustLand()
		r.commit(r.wt, "amended", map[string]string{"projects/Old One/b.md": "b\n"})
		r.rename(oldProject)
		was := r.git(r.wt, "rev-parse", "origin/session/s")
		r.mustLand()
		r.said("the last of which was " + was)
		r.has("projects/new-one/b.md", "b\n")
		r.has("projects/Old One/a.md", "-")
	})
	t.Run("a copy with another commit", func(t *testing.T) {
		r := start(t, noPR)
		r.mustLand()
		r.git(r.root, "fetch", "--quiet", "origin")
		r.git(r.root, "checkout", "--quiet", "--detach", "origin/session/s")
		r.commit(r.root, "someone's", map[string]string{"notes/x.md": "x\n"})
		r.git(r.root, "push", "--quiet", "origin", "HEAD:refs/heads/session/s")
		theirs := r.git(r.root, "rev-parse", "HEAD")
		r.git(r.root, "checkout", "--quiet", "main")
		r.rename(oldProject)
		asToday(t, r, "would be lost")
		if got := r.git(r.root, "ls-remote", "origin", "refs/heads/session/s"); !strings.HasPrefix(got, theirs) {
			t.Error("someone's commit was replaced")
		}
	})
	t.Run("no fetch", func(t *testing.T) {
		r := start(t, noPR)
		r.git(r.root, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone"))
		if err := r.land(); err == nil {
			t.Error("landed")
		}
		r.said(rename.DataNotice+"\nnote: main couldn't be fetched", `there: "`)
	})
	t.Run("after a conflict", func(t *testing.T) {
		r := start(t, noPR)
		r.commit(r.wt, "plan", map[string]string{"projects/Old One/plan.md": "MINE\n"})
		r.mustLand()
		r.commit(r.root, "theirs", map[string]string{"projects/Old One/plan.md": "THEIRS\n"})
		r.rename(oldProject)
		wantExit(t, r.land(), cgerr.ExitConflict, &r.log)
		r.write(r.wt, map[string]string{"projects/new-one/plan.md": "BOTH\n"})
		r.git(r.wt, "add", "projects/new-one/plan.md")
		r.git(r.wt, "-c", "core.editor=true", "rebase", "--continue")
		r.commit(r.root, "someone else", map[string]string{"notes/n.md": "a\nb\nC\n"}) // main moves on
		r.push()
		r.mustLand()
		r.has("projects/new-one/plan.md", "BOTH\n")
	})
}

// B10.
func TestLandRenamePaused(t *testing.T) {
	t.Parallel()
	r := newRenamed(t, workspace.StrategyLocal)
	r.commit(r.wt, "WIP", map[string]string{"projects/Old One/resume.md": "here\n"})
	r.rename(oldProject)
	before := r.git(r.wt, "rev-parse", "HEAD")
	err := r.land()
	wantExit(t, err, cgerr.ExitDirty, &r.log)
	if !strings.Contains(err.Error(), "pause cursor") || r.git(r.wt, "rev-parse", "HEAD") != before {
		t.Errorf("%v", err)
	}
}

// B11.
func TestLandWithoutOldNames(t *testing.T) {
	t.Parallel()
	r := newRenamed(t, workspace.StrategyLocal)
	r.rename(oldProject)
	r.git(r.wt, "merge", "--quiet", "--ff-only", "main")
	r.commit(r.wt, "mine", map[string]string{"notes/x.md": "x\n"})
	r.commit(r.root, "later", map[string]string{"notes/n.md": "a\nb\nC\n"})
	r.mustLand()
	r.has("notes/x.md", "x\n")
	r.said("rebasing session/s onto main\n")
	// The landing branch was merged, and an old name is left.
	r.commit(r.wt, "old use", map[string]string{"notes/y.md": "[l](../projects/Old%20One/plan.md)\n"})
	r.mustLand()
	r.has("notes/y.md", "[l](../projects/Old%20One/plan.md)\n")
}

// B17: other worktrees and branches stay as they are.
func TestLandRenameLeavesOthers(t *testing.T) {
	t.Parallel()
	r := newRenamed(t, workspace.StrategyLocal)
	other, err := Create(r.ctx, "other", localOpts(r.root), &r.log)
	if err != nil {
		t.Fatal(err)
	}
	r.commit(other, "theirs", map[string]string{"projects/Old One/o.md": "o\n"})
	r.write(other, map[string]string{"projects/Old One/x.log": "x\n"})
	head := r.git(other, "rev-parse", "HEAD")
	r.commit(r.wt, "mine", map[string]string{"projects/Old One/a.md": "a\n"})
	r.rename(oldProject)
	r.mustLand()
	if r.git(other, "rev-parse", "HEAD") != head || r.git(other, "status", "--porcelain") != "" || r.read(other, "projects/Old One/x.log") != "x\n" {
		t.Error("the other worktree changed")
	}
}

// B18.
func TestLandRenameUntrackedFiles(t *testing.T) {
	t.Parallel()
	r := newRenamed(t, workspace.StrategyLocal)
	r.commit(r.wt, "mine", map[string]string{"projects/Old One/a.md": "a\n"})
	r.write(r.wt, map[string]string{"projects/Old One/run.log": "log\n", "projects/Old One/sub/draft.txt": "draft\n"})
	r.rename(oldProject)
	r.mustLand()
	if r.read(r.wt, "projects/new-one/run.log") != "log\n" || r.read(r.wt, "projects/new-one/sub/draft.txt") != "draft\n" {
		t.Error("not moved")
	}
	if _, err := os.Lstat(filepath.Join(r.wt, "projects", "Old One")); err == nil {
		t.Error("the old folder is still there")
	}
	r.said(`"projects/Old One/run.log", which git doesn't track, to projects/new-one/run.log`, "sub/draft.txt")
	if n := strings.Count(r.log.String(), rename.DataNotice); n != 1 || strings.Index(r.log.String(), rename.DataNotice) > strings.Index(r.log.String(), "Old One") {
		t.Errorf("the notice is there %d times, or too late:\n%s", n, r.log.String())
	}

	// A new project of the old name.
	r.write(r.wt, map[string]string{"projects/Old One/README.md": "# Another\n", "projects/Old One/y.log": "y\n"})
	r.commit(r.wt, "more", map[string]string{"notes/x.md": "x\n"})
	r.mustLand()
	if r.read(r.wt, "projects/Old One/README.md") != "# Another\n" || r.read(r.wt, "projects/Old One/y.log") != "y\n" {
		t.Error("the new project was moved")
	}
	r.said("it is a new project")
}

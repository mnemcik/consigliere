package session

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestProposeName(t *testing.T) {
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
		if got := ProposeName(in); got != want {
			t.Errorf("ProposeName(%q) = %q, want %q", in, got, want)
		}
	}
}

// renamedPause is pausedWorktreeRepo with the paused folder called old. With a
// record, the main checkout says that it was renamed to new.
func renamedPause(t *testing.T, old, renamed string) (mainWS, linkedWS string) {
	t.Helper()
	// On a busy machine git can miss the deadline, and nothing would be found.
	prev := resumeLookupTimeout
	resumeLookupTimeout = 30 * time.Second
	t.Cleanup(func() { resumeLookupTimeout = prev })
	mainWS, linkedWS = pausedWorktreeRepo(t, "")
	if err := os.WriteFile(filepath.Join(mainWS, ".cg.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(linkedWS, "projects", "p"), filepath.Join(linkedWS, "projects", old)); err != nil {
		t.Fatal(err)
	}
	if renamed != "" {
		record(t, mainWS, Rename{RenameProject, old, renamed})
		mkProject(t, mainWS, renamed)
	}
	return mainWS, linkedWS
}

func record(t *testing.T, ws string, entries ...Rename) {
	t.Helper()
	data, err := (&Renames{Entries: entries}).Marshal()
	if err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(ws, filepath.FromSlash(RenamesFile))
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func mkProject(t *testing.T, ws, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(ws, "projects", name), 0o755); err != nil {
		t.Fatal(err)
	}
}

// B12, B13, B15: under both names it is the one paused project, wherever the
// caller is, and nothing is found twice where case doesn't count.
func TestPausedUnderBothNames(t *testing.T) {
	for name, c := range map[string]struct {
		old, renamed string
	}{
		"in the record":        {"Old One", "new-one"},
		"with an accent":       {"M\u00f4j", "moj"},
		"only the case":        {"Old-One", "old-one"},
		"only in its worktree": {"Old One", ""},
	} {
		t.Run(name, func(t *testing.T) {
			mainWS, linkedWS := renamedPause(t, c.old, c.renamed)
			is := c.renamed
			if is == "" {
				is = "old-one"
			}
			for _, ws := range []string{mainWS, linkedWS} {
				for _, ask := range []string{c.old, is} {
					got, err := FindResume(ws, ask)
					if err != nil || len(got) != 1 || got[0].File != ResumeFile(linkedWS, c.old) || got[0].Project != is ||
						got[0].Folder != c.old || got[0].Recorded != (c.renamed != "") {
						t.Errorf("FindResume(%q) from %s = (%+v, %v)", ask, ws, got, err)
					}
				}
				if got := PausedProjects(ws); len(got) != 1 || got[0].Project != is || got[0].Folder != c.old {
					t.Errorf("PausedProjects from %s = %+v", ws, got)
				}
			}
			text, _ := Gate(context.Background(), mainWS, &GateInput{Prompt: "carry on", SessionID: "s", CWD: mainWS, WorkspaceRoot: mainWS}, "", 0)
			if !strings.Contains(text, "\n  - "+is+": "+ResumeFile(linkedWS, c.old)) || !strings.Contains(text, "still has the old name "+Quote(c.old)) {
				t.Errorf("gate:\n%s", text)
			}

			// The pausing session has the old name, and keeps its claim until the
			// project is resumed under the new one.
			claim(t, mainWS, "pauser", c.old)
			if ok, err := MarkPaused(mainWS, "pauser", time.Now()); !ok || err != nil {
				t.Fatal(ok, err)
			}
			if released, err := EndSession(mainWS, mainWS, "pauser"); released || err != nil {
				t.Errorf("EndSession released the paused claim: %v, %v", released, err)
			}
			opts := ActiveOptions{WorkspaceRoot: mainWS, Now: time.Now(), ActiveWindow: time.Hour, DirtyWindow: time.Hour}
			if got, _, err := ActiveProjects(mainWS, opts); err != nil || len(got) != 1 || got[0].Project != is || got[0].State != StatePaused {
				t.Errorf("paused: %+v, %v", got, err)
			}
			claim(t, mainWS, "resumer", is)
			retired, err := HandOver(mainWS, lookUp(mainWS), "resumer", is)
			if err != nil || !reflect.DeepEqual(retired, []string{"pauser"}) {
				t.Errorf("HandOver = %v, %v", retired, err)
			}
			if got, _, err := ActiveProjects(mainWS, opts); err != nil || len(got) != 1 || got[0].Project != is || got[0].State != StateLive {
				t.Errorf("resumed: %+v, %v", got, err)
			}
		})
	}
}

func claim(t *testing.T, ws, id, project string) {
	t.Helper()
	if err := WriteContext(ws, id, Claim{Area: "a", Project: project}); err != nil {
		t.Fatal(err)
	}
}

// A session on an ordinary project leaves the claim of a paused one alone, though a
// record on the paused one's branch says that they are one.
func TestClaimsOfProjectsKeptApart(t *testing.T) {
	for name, c := range map[string]struct {
		other string
		third bool // it is in a worktree of its own
	}{
		"the same new name":                   {"Old Two", false},
		"the new name is in main":             {"new-one", false},
		"the new name is in a third worktree": {"new-one", true},
	} {
		t.Run(name, func(t *testing.T) {
			mainWS, linkedWS := renamedPause(t, "Old One", "")
			record(t, linkedWS, Rename{RenameProject, "Old One", "new-one"}, Rename{RenameProject, "Old Two", "new-one"})
			other, ws := c.other, mainWS
			if c.third {
				ws = filepath.Join(filepath.Dir(mainWS), "ws--third")
				gitRun(t, context.Background(), mainWS, "worktree", "add", "--quiet", "-b", "session/third", ws)
			}
			mkProject(t, ws, other)
			claim(t, mainWS, "pauser", "Old One")
			if ok, err := MarkPaused(mainWS, "pauser", time.Now()); !ok || err != nil {
				t.Fatal(ok, err)
			}
			claim(t, mainWS, "worker", other)
			if retired, err := HandOver(mainWS, lookUp(ws), "worker", other); err != nil || len(retired) != 0 {
				t.Errorf("HandOver = %v, %v", retired, err)
			}
			opts := ActiveOptions{WorkspaceRoot: mainWS, Now: time.Now(), ActiveWindow: time.Hour, DirtyWindow: time.Hour}
			got, _, err := ActiveProjects(mainWS, opts)
			states := map[string]string{}
			for _, p := range got {
				states[p.Project] = p.State
			}
			if want := map[string]string{"Old One": StatePaused, other: StateLive}; err != nil || !reflect.DeepEqual(states, want) {
				t.Errorf("active: %v, %v, want %v", states, err, want)
			}
		})
	}
}

// A paused folder that isn't clearly the project with the proposed name stays a
// project of its own.
func TestNotTheProposedName(t *testing.T) {
	for name, prepare := range map[string]func(t *testing.T, mainWS, linkedWS string){
		"also in the main checkout":   func(t *testing.T, mainWS, _ string) { mkProject(t, mainWS, "Old One") },
		"the name is taken there":     func(t *testing.T, _, linkedWS string) { mkProject(t, linkedWS, "old-one") },
		"another would get it too":    func(t *testing.T, _, linkedWS string) { mkProject(t, linkedWS, "Old  One") },
		"not paused, but in progress": func(t *testing.T, _, linkedWS string) { _ = os.Remove(ResumeFile(linkedWS, "Old One")) },
	} {
		t.Run(name, func(t *testing.T) {
			mainWS, linkedWS := renamedPause(t, "Old One", "")
			prepare(t, mainWS, linkedWS)
			if got, err := FindResume(mainWS, "old-one"); err != nil || len(got) != 0 {
				t.Errorf("FindResume = %+v, %v", got, err)
			}
			if got := aliasesOf(Checkouts(mainWS)).project("Old One"); got != "Old One" {
				t.Errorf("it goes by %q", got)
			}
			for _, r := range PausedProjects(mainWS) {
				if r.Project != "Old One" {
					t.Errorf("listed as %q", r.Project)
				}
			}
		})
	}
}

// The main checkout's record counts before that of another checkout, also when
// the caller is in the other one.
func TestAliasesMainRecordFirst(t *testing.T) {
	mainWS, linkedWS := renamedPause(t, "Old One", "new-one")
	record(t, linkedWS, Rename{RenameProject, "Old One", "other"}, Rename{RenameProject, "Older", "older-one"})
	a := aliasesOf(Checkouts(linkedWS))
	if got := a.project("Old One"); got != "new-one" {
		t.Errorf("Old One is %q", got)
	}
	if got := a.project("Older"); got != "older-one" {
		t.Errorf("a record in only one checkout: Older is %q", got)
	}
	// A record that can't be used changes nothing.
	if err := os.WriteFile(filepath.Join(mainWS, filepath.FromSlash(RenamesFile)), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := aliasesOf(Checkouts(mainWS)).project("Old One"); got != "other" {
		t.Errorf("with a broken record in main: %q", got)
	}
}

// B16.
func TestClaimWarningsGiveTheNewName(t *testing.T) {
	ws := t.TempDir()
	record(t, ws, Rename{RenameProject, "Old One", "new-one"}, Rename{RenameArea, "Ops", "operations"})
	got := ClaimWarnings(Claim{Project: "Old One", Area: "Ops, Old One"}, lookUp(ws))
	if len(got) != 3 || !strings.Contains(got[0], "this project was renamed to new-one") ||
		!strings.Contains(got[1], "this area was renamed to operations") || strings.Contains(got[2], "was renamed") {
		t.Errorf("%q", got)
	}
}

// A name in use in any checkout isn't proposed: both projects stay listed, and
// resuming one doesn't take the other's claim.
func TestProposedNameTakenAnywhere(t *testing.T) {
	for name, other := range map[string]string{"by its name": "my-project", "in another case": "MY-project", "by a second proposal": "My  Project"} {
		for at := range 3 {
			cs := []Checkout{{Dir: t.TempDir(), Main: true, Own: true}, {Dir: t.TempDir()}, {Dir: t.TempDir()}}
			writeResume(t, cs[1].Dir, "My Project", time.Now())
			if got := aliasesOf(cs).project("My Project"); got != "my-project" {
				t.Fatalf("not taken: %q", got)
			}
			writeResume(t, cs[at].Dir, other, time.Now())
			l := newLookup(cs)
			if got := l.names.project("My Project"); got != "My Project" {
				t.Errorf("taken %s in checkout %d: %q", name, at, got)
			}
			if got := l.Paused().Resumes; len(got) != 2 {
				t.Errorf("taken %s in checkout %d: %d listed", name, at, len(got))
			}
		}
	}
}

// A record can't make one project of several: those stay listed, each with its
// own claim.
func TestRecordDoesNotJoinProjects(t *testing.T) {
	setup := func(t *testing.T) []Checkout {
		cs := []Checkout{{Dir: t.TempDir(), Main: true, Own: true}, {Dir: t.TempDir()}}
		writeResume(t, cs[1].Dir, "Old One", time.Now())
		record(t, cs[1].Dir, Rename{RenameProject, "Old One", "new"}, Rename{RenameProject, "Old Two", "new"})
		if got := aliasesOf(cs).project("Old One"); got != "new" {
			t.Fatalf("Old One is %q", got)
		}
		return cs
	}
	t.Run("two paused with one new name", func(t *testing.T) {
		cs := setup(t)
		writeResume(t, cs[0].Dir, "Old Two", time.Now())
		if got := newLookup(cs).Paused().Resumes; len(got) != 2 {
			t.Errorf("%+v", got)
		}
	})
	readme := func(t *testing.T, dir, project string) {
		t.Helper()
		mkProject(t, dir, project)
		if err := os.WriteFile(filepath.Join(dir, "projects", project, "README.md"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// A session on the project that isn't paused takes no claim of the paused one.
	apart := func(t *testing.T, cs []Checkout, other string) {
		t.Helper()
		l := newLookup(cs)
		if got := l.Paused().Resumes; len(got) != 1 || got[0].Project != "Old One" {
			t.Errorf("paused: %+v", got)
		}
		if got, err := l.Find(other); err != nil || len(got.Resumes) != 0 {
			t.Errorf("%s: %+v", other, got)
		}
		if one, two := l.names.project("Old One"), l.names.project(other); one != "Old One" || two != other {
			t.Errorf("Old One is %q, %s is %q", one, other, two)
		}
	}
	t.Run("two with one new name, one not paused", func(t *testing.T) {
		cs := setup(t)
		readme(t, cs[0].Dir, "Old Two")
		apart(t, cs, "Old Two")
		record(t, cs[0].Dir, Rename{RenameProject, "Old One", "new"}, Rename{RenameProject, "Old Two", "new"})
		apart(t, cs, "Old Two")
	})
	t.Run("the main checkout has the new name, not paused", func(t *testing.T) {
		cs := setup(t)
		readme(t, cs[0].Dir, "new")
		apart(t, cs, "new")
		record(t, cs[0].Dir, Rename{RenameProject, "Old One", "new"})
		if got, err := newLookup(cs).Find("new"); err != nil || len(got.Resumes) != 1 {
			t.Errorf("landed: %+v", got)
		}
	})
	t.Run("a third worktree has the new name, not paused", func(t *testing.T) {
		for _, known := range []bool{true, false} {
			cs := append(setup(t), Checkout{Dir: t.TempDir()})
			cs[0].Main = known
			readme(t, cs[2].Dir, "new")
			apart(t, cs, "new")
			// Another record there doesn't make it the renamed project.
			record(t, cs[2].Dir, Rename{RenameProject, "Older", "older-one"}, Rename{RenameProject, "Old One", "other"})
			apart(t, cs, "new")
		}
	})
	t.Run("the rename is on its own branch", func(t *testing.T) {
		for _, known := range []bool{true, false} {
			cs := append(setup(t), Checkout{Dir: t.TempDir()})
			cs[0].Main = known
			readme(t, cs[0].Dir, "Old One")
			readme(t, cs[2].Dir, "new")
			// The same record as in the paused worktree, then one of its own.
			for _, more := range []string{"Old Two", "Old Three"} {
				record(t, cs[2].Dir, Rename{RenameProject, "Old One", "new"}, Rename{RenameProject, more, "new"})
				l := newLookup(cs)
				if got := l.Paused().Resumes; len(got) != 1 || got[0].Project != "new" {
					t.Errorf("main known: %v: paused: %+v", known, got)
				}
				for _, name := range []string{"Old One", "new"} {
					if got, err := l.Find(name); err != nil || len(got.Resumes) != 1 {
						t.Errorf("main known: %v: %s: %+v, %v", known, name, got, err)
					}
				}
			}
		}
	})
	t.Run("the new name is paused too", func(t *testing.T) {
		cs := setup(t)
		writeResume(t, cs[0].Dir, "new", time.Now())
		if got := newLookup(cs).Paused().Resumes; len(got) != 2 {
			t.Errorf("not landed: %+v", got)
		}
		record(t, cs[0].Dir, Rename{RenameProject, "Old One", "new"})
		if got := newLookup(cs).Paused().Resumes; len(got) != 1 {
			t.Errorf("landed: %+v", got)
		}
	})
	t.Run("only the new name is paused", func(t *testing.T) {
		cs := []Checkout{{Dir: t.TempDir(), Main: true, Own: true}, {Dir: t.TempDir()}, {Dir: t.TempDir()}}
		mkProject(t, cs[1].Dir, "Old One")
		record(t, cs[1].Dir, Rename{RenameProject, "Old One", "new"})
		if got := aliasesOf(cs).project("Old One"); got != "new" {
			t.Errorf("nothing paused: %q", got)
		}
		writeResume(t, cs[2].Dir, "new", time.Now())
		if got := aliasesOf(cs).project("Old One"); got != "Old One" {
			t.Errorf("%q", got)
		}
		record(t, cs[2].Dir, Rename{RenameProject, "Old One", "new"})
		if got := aliasesOf(cs).project("Old One"); got != "Old One" {
			t.Errorf("with the rename in its record: %q", got)
		}
	})
	t.Run("both folders on an old branch", func(t *testing.T) {
		cs := append(setup(t), Checkout{Dir: t.TempDir()})
		mkProject(t, cs[0].Dir, "new")
		record(t, cs[0].Dir, Rename{RenameProject, "Old One", "new"})
		mkProject(t, cs[2].Dir, "new")
		mkProject(t, cs[2].Dir, "Old One")
		if err := os.WriteFile(filepath.Join(cs[2].Dir, "projects", "Old One", "README.md"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := aliasesOf(cs).project("Old One"); got != "new" {
			t.Errorf("%q", got)
		}
	})
	t.Run("the old name is a project again", func(t *testing.T) {
		cs := setup(t)
		record(t, cs[0].Dir, Rename{RenameProject, "Old One", "new"})
		mkProject(t, cs[0].Dir, "new")
		mkProject(t, cs[0].Dir, "Old One")
		if got := aliasesOf(cs).project("Old One"); got != "new" {
			t.Errorf("a folder left behind: %q", got)
		}
		if err := os.WriteFile(filepath.Join(cs[0].Dir, "projects", "Old One", "README.md"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if got := aliasesOf(cs).project("Old One"); got != "Old One" {
			t.Errorf("%q", got)
		}
	})
}

// Where case or the spelling of an accent doesn't count, a paused project is in
// the way under any spelling that finds it.
func TestRecordAgainstOtherSpellings(t *testing.T) {
	for name, c := range map[string]struct{ old, oldFolder, newFolder string }{
		"the new name in another case": {"Old One", "Old One", "New"},
		"the old name's accent":        {"M\u00f4j", "Mo\u0302j", "new"},
	} {
		cs := []Checkout{{Dir: t.TempDir(), Main: true, Own: true}, {Dir: t.TempDir()}}
		writeResume(t, cs[1].Dir, c.oldFolder, time.Now())
		writeResume(t, cs[0].Dir, c.newFolder, time.Now())
		if !HoldsPaused(cs[1], c.old) || !HoldsPaused(cs[0], "new") {
			t.Logf("%s: this file system tells the spellings apart", name)
			continue
		}
		record(t, cs[1].Dir, Rename{RenameProject, c.old, "new"})
		if got := aliasesOf(cs).project(c.old); got != c.old {
			t.Errorf("%s: %q", name, got)
		}
	}
	// So is a project that isn't paused: here it is one of its own again, and in
	// the next case the main checkout has it.
	const old, onDisk = "M\u00f4j", "Mo\u0302j"
	cs := []Checkout{{Dir: t.TempDir(), Main: true, Own: true}, {Dir: t.TempDir()}}
	writeResume(t, cs[1].Dir, old, time.Now())
	mkProject(t, cs[0].Dir, onDisk)
	if _, err := os.Stat(filepath.Join(cs[0].Dir, "projects", old)); err != nil {
		t.Log("this file system tells the spellings of an accent apart")
	} else {
		if got := aliasesOf(cs).project(old); got != old {
			t.Errorf("in the main checkout: %q", got)
		}
		if err := os.WriteFile(filepath.Join(cs[0].Dir, "projects", onDisk, "README.md"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		mkProject(t, cs[0].Dir, "new")
		record(t, cs[0].Dir, Rename{RenameProject, old, "new"})
		if got := aliasesOf(cs).project(old); got != old {
			t.Errorf("a project again: %q", got)
		}
	}
	// One folder isn't two projects.
	cs = []Checkout{{Dir: t.TempDir(), Main: true, Own: true}, {Dir: t.TempDir()}}
	writeResume(t, cs[1].Dir, "Old-One", time.Now())
	record(t, cs[1].Dir, Rename{RenameProject, "Old-One", "old-one"})
	mkProject(t, cs[0].Dir, "Old-One")
	if got := aliasesOf(cs).project("Old-One"); got != "old-one" {
		t.Errorf("only the case: %q", got)
	}
}

// Names come only from checkouts that are where git says, through no link.
func TestAliasesFollowNoLink(t *testing.T) {
	outside, top := t.TempDir(), t.TempDir()
	record(t, outside, Rename{RenameProject, "Old One", "new"})
	own := Checkout{Dir: t.TempDir(), Main: true, Own: true}
	at := func(c Checkout) string { return aliasesOf([]Checkout{own, c}).project("Old One") }
	if got := at(Checkout{Dir: outside, Top: outside}); got != "new" {
		t.Errorf("a real folder: %q", got)
	}
	if got := at(Checkout{Dir: outside, Top: outside, Misread: true}); got != "Old One" {
		t.Errorf("a misread worktree: %q", got)
	}
	if err := os.Symlink(outside, filepath.Join(top, "ws")); err != nil {
		t.Skip(err)
	}
	if got := at(Checkout{Dir: filepath.Join(top, "ws"), Top: top}); got != "Old One" {
		t.Errorf("behind a link: %q", got)
	}
}

// A project behind a link is found as before, so its name is in use.
func TestNamesBehindLinksAreInUse(t *testing.T) {
	for name, rel := range map[string]string{"the workspace": "ws", "projects": "projects"} {
		t.Run(name, func(t *testing.T) {
			outside, top := t.TempDir(), t.TempDir()
			target := outside
			c := Checkout{Dir: filepath.Join(top, "ws"), Top: top}
			if rel == "projects" {
				c.Dir, target = top, filepath.Join(outside, "projects")
			}
			writeResume(t, outside, "my-project", time.Now())
			cs := []Checkout{{Dir: t.TempDir(), Main: true, Own: true}, {Dir: t.TempDir()}, c}
			writeResume(t, cs[1].Dir, "My Project", time.Now())
			if err := os.Symlink(target, filepath.Join(top, rel)); err != nil {
				t.Skip(err)
			}
			if got := newLookup(cs).Paused().Resumes; len(got) != 2 {
				t.Errorf("%+v", got)
			}
			// It gives no names itself.
			writeResume(t, outside, "Other One", time.Now())
			if got := aliasesOf(cs).project("Other One"); got != "Other One" {
				t.Errorf("%q", got)
			}
		})
	}
}

func TestAliasesOwnRecordBeforeOthers(t *testing.T) {
	cs := []Checkout{{Dir: t.TempDir(), Own: true}, {Dir: t.TempDir(), Main: true}, {Dir: t.TempDir()}}
	record(t, cs[0].Dir, Rename{RenameProject, "Old One", "own"})
	record(t, cs[2].Dir, Rename{RenameProject, "Old One", "other"})
	if got := aliasesOf(cs).project("Old One"); got != "own" {
		t.Errorf("%q", got)
	}
}

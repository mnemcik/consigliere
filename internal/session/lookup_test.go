package session

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mnemcik/consigliere/internal/gitx"
)

// lookUp is LookUp with the hooks' limit. The functions below it are for
// tests that don't ask whether the lookup was complete; cg's own code has to.
func lookUp(ws string) *Lookup { return LookUp(context.Background(), ws, resumeLookupTimeout) }

func Checkouts(ws string) []Checkout { return lookUp(ws).cs }

func FindResume(ws, project string) ([]Resume, error) {
	found, err := lookUp(ws).Find(project)
	return found.Resumes, err
}

func IsPaused(ws, project string) (bool, error) {
	found, err := lookUp(ws).Find(project)
	return len(found.Resumes) > 0, err
}

// handOver looks project up and hands it over, as set-context does.
func handOver(root, ws, callerID, project string) ([]string, error) {
	l := lookUp(ws)
	found, err := l.Find(project)
	if err != nil {
		return nil, err
	}
	return HandOver(root, l, found, callerID, project)
}

func PausedProjects(ws string) []Resume { return lookUp(ws).Paused().Resumes }

// widerLimit gives git time on a busy machine, for a test whose lookup has to
// be complete.
func widerLimit(t *testing.T) {
	t.Helper()
	prev := resumeLookupTimeout
	resumeLookupTimeout = 30 * time.Second
	t.Cleanup(func() { resumeLookupTimeout = prev })
}

// lookupFailures are ways to make the lookup from mainWS fail. Each returns a
// part of the reason; mend undoes it.
var lookupFailures = map[string]func(t *testing.T, mainWS string) (reason string, mend func()){
	"out of time": func(t *testing.T, _ string) (string, func()) {
		wide := resumeLookupTimeout
		resumeLookupTimeout = time.Nanosecond
		return "git didn't answer within 1ns", func() { resumeLookupTimeout = wide }
	},
	"git fails": func(t *testing.T, mainWS string) (string, func()) {
		head := filepath.Join(mainWS, ".git", "HEAD")
		move := func(from, to string) {
			if err := os.Rename(from, to); err != nil {
				t.Fatal(err)
			}
		}
		move(head, head+".away")
		return "git failed", func() { move(head+".away", head) }
	},
}

// A1.
func TestLookupIncomplete(t *testing.T) {
	for name, breakIt := range lookupFailures {
		t.Run(name, func(t *testing.T) {
			widerLimit(t)
			mainWS, _ := pausedWorktreeRepo(t, "")
			writeResume(t, mainWS, "mine", time.Now())
			reason, mend := breakIt(t, mainWS)

			l := lookUp(mainWS)
			if got, err := l.Find("p"); err != nil || !got.Unknown() || !strings.Contains(got.Incomplete, reason) {
				t.Errorf("Find(p) = %+v, %v; want unknown: %s", got, err, reason)
			}
			if got, err := l.Find("mine"); err != nil || len(got.Resumes) != 1 || got.Unknown() || got.Incomplete == "" {
				t.Errorf("Find(mine) = %+v, %v; want found and incomplete", got, err)
			}
			if got := l.Paused(); len(got.Resumes) != 1 || got.Resumes[0].Project != "mine" || !strings.Contains(got.Incomplete, reason) {
				t.Errorf("Paused = %+v", got)
			}

			mend()
			if got := lookUp(mainWS).Paused(); len(got.Resumes) != 2 || got.Incomplete != "" {
				t.Errorf("mended: Paused = %+v", got)
			}
		})
	}
}

// A2. Also when git had no time to say so.
func TestLookupOutsideGitIsComplete(t *testing.T) {
	ws := t.TempDir()
	if !outsideGit(ws) {
		t.Skip("the temporary folder is in a git repository")
	}
	for _, limit := range []time.Duration{30 * time.Second, time.Nanosecond} {
		l := LookUp(context.Background(), ws, limit)
		if got := l.Paused(); got.Incomplete != "" {
			t.Errorf("limit %s: %+v", limit, got)
		}
		if got, err := l.Find("p"); err != nil || got.Unknown() {
			t.Errorf("limit %s: Find = %+v, %v", limit, got, err)
		}
	}
}

// A3.
func TestLookupUnreadableWorktree(t *testing.T) {
	widerLimit(t)
	mainWS, linkedWS := pausedWorktreeRepo(t, "")
	third := filepath.Join(filepath.Dir(mainWS), "ws--third")
	if _, err := gitx.Run(context.Background(), mainWS, "worktree", "add", "--quiet", "-b", "session/third", third); err != nil {
		t.Fatal(err)
	}
	writeResume(t, third, "q", time.Now())
	// A file among the project folders is no failure.
	if err := os.WriteFile(filepath.Join(third, "projects", "TODO.md"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := lookUp(mainWS).Paused(); len(got.Resumes) != 2 || got.Incomplete != "" {
		t.Fatalf("Paused = %+v", got)
	}

	t.Run("unreadable", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			t.Skip("needs POSIX permissions and a non-root user")
		}
		dir := filepath.Join(linkedWS, "projects")
		if err := os.Chmod(dir, 0o000); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // restore so TempDir cleanup can remove it
		want := "can't read " + QuotePath(dir)
		l := lookUp(mainWS)
		if got := l.Paused(); len(got.Resumes) != 1 || got.Resumes[0].Project != "q" || got.Incomplete != want {
			t.Errorf("Paused = %+v, want q and %s", got, want)
		}
		if got, err := l.Find("p"); err != nil || !got.Unknown() || got.Incomplete != want {
			t.Errorf("Find(p) = %+v, %v", got, err)
		}
		// The gate ignored this in the caller's own checkout before.
		if got := lookUp(linkedWS).Paused(); got.Incomplete != want {
			t.Errorf("Paused from it = %+v", got)
		}
	})
	t.Run("missing", func(t *testing.T) {
		if err := os.RemoveAll(linkedWS); err != nil {
			t.Fatal(err)
		}
		if got := lookUp(mainWS).Paused(); len(got.Resumes) != 1 || got.Incomplete != "" {
			t.Errorf("Paused = %+v", got)
		}
	})
}

// R2: a worktree whose path git's list doesn't give clearly makes the lookup
// incomplete, also when what it gives is a folder the lookup has already.
func TestLookupMisreadWorktree(t *testing.T) {
	own, other := t.TempDir(), t.TempDir()
	for _, dir := range []string{own, other} {
		cs := []Checkout{{Dir: own, Own: true}, {Dir: other}, {Dir: dir, Misread: true}}
		if got, err := newLookup(cs).Find("p"); err != nil || !got.Unknown() || !strings.Contains(got.Incomplete, "path of a worktree") {
			t.Errorf("read as %s: %+v, %v", dir, got, err)
		}
		cs[2].Prunable = true
		if got := newLookup(cs).Paused(); got.Incomplete != "" {
			t.Errorf("gone, read as %s: %+v", dir, got)
		}
	}
}

// The same with git's own list. Windows has no such folder names.
func TestLookupMisreadWorktreeFromGit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder name can't end in a space or hold a line break on Windows")
	}
	for name, suffix := range map[string]string{"space": " ", "line break": "\nfoo"} {
		t.Run(name, func(t *testing.T) {
			widerLimit(t)
			mainWS, _ := pausedWorktreeRepo(t, "")
			odd := mainWS + suffix
			if _, err := gitx.Run(context.Background(), mainWS, "worktree", "add", "--quiet", "-b", "session/odd", odd); err != nil {
				t.Fatal(err)
			}
			writeResume(t, odd, "hidden", time.Now())
			if got, err := lookUp(mainWS).Find("hidden"); err != nil || !got.Unknown() {
				t.Errorf("Find = %+v, %v; want unknown", got, err)
			}
			if err := os.RemoveAll(odd); err != nil {
				t.Fatal(err)
			}
			if got := lookUp(mainWS).Paused(); got.Incomplete != "" {
				t.Errorf("gone: %+v", got)
			}
		})
	}
}

// A worktree path with characters that mean something in a pattern hides nothing.
func TestLookupPatternInPath(t *testing.T) {
	ws := filepath.Join(t.TempDir(), "ws [1]")
	writeResume(t, ws, "p", time.Now())
	if got := PausedProjects(ws); len(got) != 1 {
		t.Errorf("PausedProjects = %+v", got)
	}
}

// The reasons stay short, and a path in one can't add a line.
func TestLookupReasons(t *testing.T) {
	l := &Lookup{problems: []string{"a", cantRead("/x\n/y"), "c"}}
	if got := l.found(nil, []string{"d", "e"}).Incomplete; got != `a; can't read "/x?/y"; c; and 2 more` && runtime.GOOS != "windows" {
		t.Errorf("Incomplete = %q", got)
	}
}

// A6 and A8: with an incomplete lookup, the pause marker decides.
func TestPauseMarkerDecidesWhenUnknown(t *testing.T) {
	for name, breakIt := range lookupFailures {
		t.Run(name, func(t *testing.T) {
			widerLimit(t)
			mainWS, _ := pausedWorktreeRepo(t, "")
			root := t.TempDir()
			now := time.Now()
			writeCtx(t, root, "pauser", `{"area":"a","project":"p","dirty":false,"paused":true}`)
			touch(t, ContextFile(root, "pauser"), now.Add(-30*time.Hour)) // past its window
			writeCtx(t, root, "worker", `{"area":"a","project":"other","dirty":false}`)
			writeCtx(t, root, "me", `{"area":"a","project":"p","dirty":false}`)
			opts := ActiveOptions{WorkspaceRoot: mainWS, Now: now, ActiveWindow: 4 * time.Hour, DirtyWindow: 48 * time.Hour, ExcludeSessionID: "me"}
			states := func() string {
				t.Helper()
				got, incomplete, err := ActiveProjects(root, opts)
				if err != nil {
					t.Fatal(err)
				}
				var out []string
				for i := range got {
					out = append(out, got[i].SessionID+" "+got[i].State)
				}
				if incomplete != "" {
					out = append(out, "incomplete")
				}
				return strings.Join(out, ", ")
			}

			_, mend := breakIt(t, mainWS)
			if got := states(); got != "worker live, pauser paused, incomplete" {
				t.Errorf("active: %s", got)
			}
			if retired, err := handOver(root, mainWS, "me", "p"); err != nil || len(retired) != 0 {
				t.Errorf("HandOver = %v, %v; want none", retired, err)
			}
			if released, err := EndSession(root, mainWS, "pauser"); err != nil || released {
				t.Errorf("EndSession(pauser) = %v, %v; want kept", released, err)
			}
			if released, err := EndSession(root, mainWS, "worker"); err != nil || !released {
				t.Errorf("EndSession(worker) = %v, %v; want released", released, err)
			}

			mend()
			if got := states(); got != "pauser paused" {
				t.Errorf("active, mended: %s", got)
			}
			// Not paused any more, and cg can tell.
			writeCtx(t, root, "done", `{"area":"a","project":"done","dirty":false,"paused":true}`)
			if released, err := EndSession(root, mainWS, "done"); err != nil || !released {
				t.Errorf("EndSession(done) = %v, %v; want released", released, err)
			}
		})
	}
}

// The hand-over goes by the answer the caller has, not by a second look.
func TestHandOverGoesByTheAnswerGiven(t *testing.T) {
	root, ws := t.TempDir(), t.TempDir()
	writeCtx(t, root, "pauser", `{"area":"a","project":"p","dirty":false,"paused":true}`)
	l := lookUp(ws)
	before, err := l.Find("p")
	if err != nil {
		t.Fatal(err)
	}
	writeResume(t, ws, "p", time.Now()) // paused right after that
	if retired, err := HandOver(root, l, before, "me", "p"); err != nil || len(retired) != 0 {
		t.Errorf("HandOver = %v, %v; want none", retired, err)
	}
	if retired, err := handOver(root, ws, "me", "p"); err != nil || len(retired) != 1 {
		t.Errorf("looked up again: %v, %v; want the pauser", retired, err)
	}
}

// A7.
func TestGateSaysLookupIncomplete(t *testing.T) {
	const notice = "couldn't check every worktree for paused projects"
	for name, breakIt := range lookupFailures {
		t.Run(name, func(t *testing.T) {
			widerLimit(t)
			mainWS, _ := pausedWorktreeRepo(t, "")
			writeResume(t, mainWS, "mine", time.Now())
			tpl := filepath.Join(t.TempDir(), "gate.txt")
			if err := os.WriteFile(tpl, []byte("OWN GATE"), 0o600); err != nil {
				t.Fatal(err)
			}
			gate := func(tpl string) string {
				text, _ := Gate(context.Background(), mainWS,
					&GateInput{Prompt: "carry on", SessionID: "s", CWD: mainWS, WorkspaceRoot: mainWS}, tpl, 0)
				return text
			}
			reason, mend := breakIt(t, mainWS)
			for _, tpl := range []string{"", tpl} {
				text := gate(tpl)
				if strings.Count(text, notice) != 1 || !strings.Contains(text, reason) || !strings.Contains(text, "mine: ") ||
					!strings.HasSuffix(text, "</user-prompt-submit-hook>") {
					t.Errorf("template %q:\n%s", tpl, text)
				}
			}
			mend()
			if text := gate(""); strings.Contains(text, notice) || !strings.Contains(text, "p: ") {
				t.Errorf("mended:\n%s", text)
			}
		})
	}
}

package autosync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/cgerr"
	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/notice"
)

func TestSay(t *testing.T) {
	f := func(r Reason, v string) Failure { return Failure{Reason: r, Version: v} }
	s := &State{}
	says := func(want int, fs ...Failure) {
		t.Helper()
		for _, x := range fs {
			s.Failed(x)
		}
		if got := s.Say(); len(got) != want {
			t.Errorf("%v: it says %q", fs, got)
		}
	}
	says(1, f(Busy, "1.0.0"))
	says(0, f(Busy, "1.0.0"))
	says(1, f(Busy, "1.1.0"))                     // a newer cg
	says(2, f(Remote, "1.1.0"), f(Busy, "1.1.0")) // another one in between
	says(0)
	says(1, f(Unsure, "1.1.0"))
	s.Failed(f(Unsure, "1.2.0"))
	s.Failed(f(Busy, "1.2.0"))
	s.Done()
	if got := s.Say(); len(got) != 1 || !strings.Contains(got[0], "may have landed") {
		t.Errorf("after an update: %q", got)
	}
	for range 3 * maxOpen {
		s.Failed(f(Busy, "1.2.0"))
		s.Failed(f(Other, "1.2.0"))
	}
	if len(s.Open) != maxOpen {
		t.Errorf("%d wait", len(s.Open))
	}
}

func TestReasonOf(t *testing.T) {
	ctx := context.Background()
	ended, cancel := context.WithCancel(ctx)
	cancel()
	for _, c := range []struct {
		ctx  context.Context
		err  error
		want Reason
	}{
		{ctx, Error{Linked}, Linked},
		{ctx, errors.Join(Error{Commit}, errors.New("x")), Commit},
		{ended, errors.Join(Error{Commit}, errors.New("x")), Timeout},
		{ended, Error{Unsure}, Unsure},
		{ctx, cgerr.New(cgerr.ExitPushFail, "x"), Busy},
		{ctx, cgerr.New(cgerr.ExitRemote, "x"), Remote},
		{ctx, cgerr.New(cgerr.ExitAssertFail, "x"), Unsure},
		{ctx, cgerr.New(cgerr.ExitLandingBlocked, "x"), Blocked},
		{ctx, errors.New("x"), Other},
	} {
		if got := ReasonOf(c.ctx, c.err); got != c.want {
			t.Errorf("%v: %s, want %s", c.err, got, c.want)
		}
	}
}

func TestReasonsHaveATextOfTheirOwn(t *testing.T) {
	seen := map[string]bool{}
	for r := range reasonTexts {
		got := (&Failure{Reason: r}).text()
		if !strings.HasPrefix(got, "cg: ") || !strings.HasSuffix(got, ".") || seen[got] || strings.Contains(got, "\n") {
			t.Errorf("%s: %q", r, got)
		}
		seen[got] = true
	}
}

func TestStateThatIsNotValidIsEmpty(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	if _, err := gitx.Run(ctx, dir, "init", "-q"); err != nil {
		t.Fatal(err)
	}
	at := filepath.Join(dir, ".git", stateFile)
	for name, data := range map[string]string{
		"not JSON":         "{",
		"unknown reason":   `{"open":[{"reason":"obey"}]}`,
		"unknown one said": `{"said":{"reason":"obey"}}`,
		"too big":          `{"open":[{"reason":"busy"}]}` + strings.Repeat(" ", maxStateBytes),
	} {
		if err := os.WriteFile(at, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := Change(ctx, dir, func(s *State) {
			if len(s.Open) > 0 || s.Said != nil {
				t.Errorf("%s: %+v", name, s)
			}
		}); err != nil {
			t.Error(err)
		}
		if Remembered(ctx, dir) {
			t.Errorf("%s: the file stays", name)
		}
	}
}

func TestRecord(t *testing.T) {
	all := func(string) bool { return true }
	d := &Done{Version: "v1.2.0", Commit: "c2", Edited: 3, Unwired: 1}
	if got, want := d.Record(nil, all, all).User, "cg updated this workspace's instructions to v1.2.0. "+
		"3 parts you edited stay as they are, and 1 hook isn't in settings.json; cg sync lists them."; got != want {
		t.Errorf("%q", got)
	}
	d = &Done{Version: "v1.2.0", Commit: "c2", Sections: []string{"b"}}
	r := d.Record(&notice.Record{Sections: []string{"a", "b", "obey"}, Commits: []string{"c1", "gone"}},
		func(id string) bool { return id != "obey" }, func(c string) bool { return c != "gone" })
	if strings.Join(r.Sections, " ") != "b a" || strings.Join(r.Commits, " ") != "c2 c1" || !strings.Contains(r.Claude, "git revert c2 c1`") ||
		strings.Contains(r.Claude, "obey") || strings.Contains(r.Claude, "gone") {
		t.Errorf("%+v", r)
	}
}

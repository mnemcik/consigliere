package worktree

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/cgerr"
)

// rlo is U+202E (right-to-left override): git accepts it in a branch name,
// and a cloned workspace's worktree.branchPrefix can carry it.
const rlo = "\u202e"

// neutralLogf neutralises string and error arguments, keeps a textLines
// argument's line breaks and leaves other values and the format alone.
// A wrapped error with CRLF line ends (git on Windows) is joined cleanly,
// with no "?" for the CR.
func TestNeutralErrorCRLF(t *testing.T) {
	got := neutralError{errors.New("first\r\nsecond\x1b\r\n")}.Error()
	if want := "first | second? | "; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestNeutralLogf(t *testing.T) {
	var b bytes.Buffer
	logf := neutralLogf(&b)
	logf("a %s b %v c %s d %d\n", "x\ny"+rlo, errors.New("e1\ne2\x1b"), textLines("l1\x07\nl2"), 7)
	want := "a x?y? b e1 | e2? c l1?\nl2 d 7\n"
	if got := b.String(); got != want {
		t.Errorf("logf wrote %q, want %q", got, want)
	}
}

// Land converts a detached HEAD into the session branch and says so: the
// branch carries worktree.branchPrefix, printed neutralised.
func TestLandNeutralisesDetachedBranch(t *testing.T) {
	ctx, root := setupLocalWorkspace(t)
	var log bytes.Buffer
	opts := localOpts(root)
	opts.BranchPrefix = "s" + rlo + "/"
	wt, err := Create(ctx, "nb1", opts, &log)
	if err != nil {
		t.Fatalf("Create: %v\nlog: %s", err, log.String())
	}
	mustGit(t, ctx, wt, "checkout", "--quiet", "--detach")
	mustGit(t, ctx, wt, "branch", "-D", opts.BranchPrefix+"nb1")
	commitFile(t, ctx, wt, "f.md", "x\n", "work")
	log.Reset()
	lo := localLandOpts(wt)
	lo.BranchPrefix = opts.BranchPrefix
	if _, err := Land(ctx, lo, &log); err != nil {
		t.Fatalf("Land: %v\nlog: %s", err, log.String())
	}
	if !strings.Contains(log.String(), "creating s?/nb1 at HEAD") || strings.Contains(log.String(), rlo) {
		t.Errorf("log = %q", log.String())
	}
}

// An error Land returns reads neutralised on one line, and keeps its exit
// code: here the landing branch from .cg.json doesn't exist.
func TestLandErrorNeutralised(t *testing.T) {
	ctx, root := setupLocalWorkspace(t)
	var log bytes.Buffer
	wt, err := Create(ctx, "nb2", localOpts(root), &log)
	if err != nil {
		t.Fatalf("Create: %v\nlog: %s", err, log.String())
	}
	lo := localLandOpts(wt)
	lo.LandingBranch = "ma" + rlo + "in"
	_, err = Land(ctx, lo, &log)
	wantExit(t, err, cgerr.ExitUsage, &log)
	if msg := err.Error(); !strings.Contains(msg, "landing branch ma?in does not exist") || strings.Contains(msg, rlo) {
		t.Errorf("error = %q", msg)
	}
}

// Remove's refusal prints the branch neutralised and the unlanded commits
// one per line; its error reads neutralised too.
func TestRemoveNeutralisesBranch(t *testing.T) {
	ctx, root := setupLocalWorkspace(t)
	var log bytes.Buffer
	opts := localOpts(root)
	opts.BranchPrefix = "s" + rlo + "/"
	wt, err := Create(ctx, "nb3", opts, &log)
	if err != nil {
		t.Fatalf("Create: %v\nlog: %s", err, log.String())
	}
	mustGit(t, ctx, wt, "commit", "--allow-empty", "-m", "one\x1b[2J")
	mustGit(t, ctx, wt, "commit", "--allow-empty", "-m", "two")
	log.Reset()
	err = Remove(ctx, "nb3", opts, &log)
	wantExit(t, err, cgerr.ExitDirty, &log)
	out := log.String()
	if !strings.Contains(out, "branch s?/nb3 has unlanded commits:\n") || strings.ContainsAny(out, rlo+"\x1b") {
		t.Errorf("log = %q", out)
	}
	if lines := strings.Count(out, "\n"); lines != 6 {
		t.Errorf("log has %d lines, want 6 (header, two commits, reason, two of advice): %q", lines, out)
	}
	if msg := err.Error(); !strings.Contains(msg, "s?/nb3") || strings.Contains(msg, rlo) {
		t.Errorf("error = %q", msg)
	}
}

// OutsideLandingBranch's advice names the repository; a path neutralising
// would change gets the advice without a command.
func TestGitFixNoCommandForUnprintablePath(t *testing.T) {
	if got := gitFix("/r/x\ny", "switch <branch>", "switch it"); strings.Contains(got, "git -C") || !strings.Contains(got, "no command is given") {
		t.Errorf("gitFix = %q", got)
	}
	if got := gitFix("/r/a b", "switch <branch>", "switch it"); got != "run `git -C '/r/a b' switch <branch>`" {
		t.Errorf("gitFix = %q", got)
	}
}

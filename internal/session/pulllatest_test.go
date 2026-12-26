package session

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitx"
)

func gitRun(t *testing.T, ctx context.Context, dir string, args ...string) {
	t.Helper()
	if _, err := gitx.Run(ctx, dir, args...); err != nil {
		t.Fatalf("git %v in %s: %v", args, dir, err)
	}
}

// twoClones sets up a bare origin with a committed main branch and two working
// clones tracking it. Returns (ctx, ws, ws2).
func twoClones(t *testing.T) (ctx context.Context, ws, ws2 string) {
	t.Helper()
	if !gitx.Available() {
		t.Skip("git not available")
	}
	ctx = context.Background()
	base := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(base); err == nil {
		base = resolved
	}
	origin := filepath.Join(base, "origin.git")
	gitRun(t, ctx, "", "init", "--bare", "--initial-branch=main", origin)

	ws = filepath.Join(base, "ws")
	gitRun(t, ctx, "", "clone", "--quiet", origin, ws)
	configClone(t, ctx, ws)
	gitRun(t, ctx, ws, "commit", "--allow-empty", "-m", "c1")
	gitRun(t, ctx, ws, "push", "--quiet", "-u", "origin", "main")

	ws2 = filepath.Join(base, "ws2")
	gitRun(t, ctx, "", "clone", "--quiet", origin, ws2)
	configClone(t, ctx, ws2)
	return ctx, ws, ws2
}

func configClone(t *testing.T, ctx context.Context, dir string) {
	gitRun(t, ctx, dir, "config", "user.email", "t@e.com")
	gitRun(t, ctx, dir, "config", "user.name", "T")
	gitRun(t, ctx, dir, "config", "commit.gpgsign", "false")
}

func TestPullLatestUpToDate(t *testing.T) {
	ctx, ws, _ := twoClones(t)
	if res := PullLatest(ctx, ws, "main"); res.SystemMessage != "" {
		t.Errorf("up-to-date should be silent, got %q", res.SystemMessage)
	}
}

func TestPullLatestFastForward(t *testing.T) {
	ctx, ws, ws2 := twoClones(t)
	// Advance origin/main from ws2.
	gitRun(t, ctx, ws2, "commit", "--allow-empty", "-m", "c2")
	gitRun(t, ctx, ws2, "push", "--quiet", "origin", "main")

	res := PullLatest(ctx, ws, "main")
	if !strings.Contains(res.SystemMessage, "Pulled") {
		t.Errorf("expected a Pulled message, got %q", res.SystemMessage)
	}
	// ws should now be at origin/main.
	if !gitx.IsAncestor(ctx, ws, "origin/main", "HEAD") {
		t.Error("ws HEAD should include origin/main after fast-forward")
	}
}

// Tags named like the landing branch, here and on origin, change nothing.
func TestPullLatestBesideTags(t *testing.T) {
	ctx, ws, ws2 := twoClones(t)
	for _, tag := range []string{"main", "origin/main"} {
		gitRun(t, ctx, ws, "tag", tag)
	}
	gitRun(t, ctx, ws, "push", "--quiet", "origin", "refs/tags/main")
	gitRun(t, ctx, ws2, "commit", "--allow-empty", "-m", "c2")
	gitRun(t, ctx, ws2, "push", "--quiet", "origin", "refs/heads/main")

	res := PullLatest(ctx, ws, "main")
	want, err := gitx.RevParse(ctx, ws2, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if res.To != want || !strings.Contains(res.SystemMessage, "Pulled origin/main") {
		t.Errorf("pulled to %q (%s), want %s", res.To, res.SystemMessage, want)
	}
}

func TestPullLatestNotOnLandingBranch(t *testing.T) {
	ctx, ws, _ := twoClones(t)
	gitRun(t, ctx, ws, "checkout", "-q", "-b", "feature")
	if res := PullLatest(ctx, ws, "main"); res.SystemMessage != "" {
		t.Errorf("off-branch should be silent, got %q", res.SystemMessage)
	}
}

func TestPullLatestDiverged(t *testing.T) {
	ctx, ws, ws2 := twoClones(t)
	// ws commits locally (not pushed); origin advances differently via ws2.
	gitRun(t, ctx, ws, "commit", "--allow-empty", "-m", "local-only")
	gitRun(t, ctx, ws2, "commit", "--allow-empty", "-m", "remote-only")
	gitRun(t, ctx, ws2, "push", "--quiet", "origin", "main")

	res := PullLatest(ctx, ws, "main")
	if !strings.Contains(res.SystemMessage, "diverged") {
		t.Errorf("expected a diverged warning, got %q", res.SystemMessage)
	}
}

func TestFetchFailureMessageByClass(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		ctxErr error
		want   string
	}{
		{"unreachable", fmt.Errorf("git fetch: %w", gitx.ErrRemoteUnreachable), nil, "origin is unreachable"},
		{"auth", fmt.Errorf("git fetch: %w", gitx.ErrRemoteAuth), nil, "did not accept git's credentials"},
		{"timeout", errors.New("git fetch: signal: killed"), context.DeadlineExceeded, "did not finish within 25s"},
		{"other", errors.New("git fetch: fatal: couldn't find remote ref main"), nil, "Auto-pull: `git fetch` failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := fetchFailureMessage(tt.err, tt.ctxErr, "/ws")
			if !strings.Contains(got, tt.want) || !strings.Contains(got, "git -C /ws fetch origin") {
				t.Errorf("message = %q, want it to contain %q and the manual command", got, tt.want)
			}
		})
	}
}

// The fetch can take a while, and the checkout can change meanwhile.
func TestPullLatestCheckoutChangedDuringFetch(t *testing.T) {
	ctx, ws, ws2 := twoClones(t)
	gitRun(t, ctx, ws2, "commit", "--allow-empty", "-m", "c2")
	gitRun(t, ctx, ws2, "push", "--quiet", "origin", "main")
	second := filepath.Join(t.TempDir(), "second")
	gitRun(t, ctx, ws, "worktree", "add", "--quiet", "--detach", second)
	before, err := gitx.RevParse(ctx, ws, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	// git runs this in a shell for the fetch: the checkout leaves the branch, and
	// another worktree takes it.
	gitRun(t, ctx, ws, "config", "remote.origin.uploadpack", fmt.Sprintf(
		"git -C '%s' checkout --quiet --detach && git -C '%s' checkout --quiet main && git upload-pack",
		filepath.ToSlash(ws), filepath.ToSlash(second)))
	if res := PullLatest(ctx, ws, "main"); res != (PullResult{}) {
		t.Errorf("it pulled: %+v", res)
	}
	if head, err := gitx.HeadBranch(ctx, second); err != nil || head != "main" {
		t.Fatalf("the second worktree is on %q, %v, so the fetch changed nothing", head, err)
	}
	if got, err := gitx.RevParse(ctx, ws, "HEAD"); err != nil || got != before {
		t.Errorf("the checkout is at %s, %v, want %s", got, err, before)
	}
}

// The landing branch can be an alias of the branch git has checked out (#520).
func TestPullLatestOnAlias(t *testing.T) {
	ctx, ws, ws2 := twoClones(t)
	gitRun(t, ctx, ws, "branch", "-m", "main", "trunk")
	gitRun(t, ctx, ws, "symbolic-ref", "refs/heads/main", "refs/heads/trunk")
	gitRun(t, ctx, ws, "tag", "v1")
	gitRun(t, ctx, ws2, "commit", "--allow-empty", "-m", "c2")
	gitRun(t, ctx, ws2, "push", "--quiet", "origin", "main")
	want, err := gitx.RevParse(ctx, ws2, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if res := PullLatest(ctx, ws, "main"); res.To != want {
		t.Errorf("pulled to %q (%s), want %s", res.To, res.SystemMessage, want)
	}
	if got, err := gitx.RevParse(ctx, ws, "refs/heads/trunk"); err != nil || got != want {
		t.Errorf("trunk = %s, %v, want %s", got, err, want)
	}

	// With a second worktree on the branch, a pull would leave that one's files.
	second := filepath.Join(t.TempDir(), "second")
	gitRun(t, ctx, ws, "worktree", "add", "--quiet", second, "main")
	gitRun(t, ctx, ws2, "commit", "--allow-empty", "-m", "for two")
	gitRun(t, ctx, ws2, "push", "--quiet", "origin", "main")
	if res := PullLatest(ctx, ws, "main"); res != (PullResult{}) {
		t.Errorf("with two worktrees on the branch: %+v", res)
	}
	if got, err := gitx.RevParse(ctx, ws, "refs/heads/trunk"); err != nil || got != want {
		t.Errorf("trunk = %s, %v, want %s", got, err, want)
	}
	// Nor under a rebase of it.
	if _, err := gitx.RunEnv(ctx, second, []string{"GIT_SEQUENCE_EDITOR=true"}, "rebase", "-i", "--exec", "false", "HEAD~1", "main"); err == nil {
		t.Fatal("expected the rebase to stop")
	}
	if res := PullLatest(ctx, ws, "main"); res != (PullResult{}) {
		t.Errorf("during a rebase: %+v", res)
	}
	gitRun(t, ctx, second, "rebase", "--quit")
	gitRun(t, ctx, ws, "worktree", "remove", "--force", second)

	gitRun(t, ctx, ws, "symbolic-ref", "refs/heads/main", "refs/tags/v1")
	gitRun(t, ctx, ws2, "commit", "--allow-empty", "-m", "c3")
	gitRun(t, ctx, ws2, "push", "--quiet", "origin", "main")
	if res := PullLatest(ctx, ws, "main"); res != (PullResult{}) {
		t.Errorf("with an alias of a tag: %+v", res)
	}
	if got, err := gitx.RevParse(ctx, ws, "HEAD"); err != nil || got != want {
		t.Errorf("the checkout is at %s, %v, want %s", got, err, want)
	}
}

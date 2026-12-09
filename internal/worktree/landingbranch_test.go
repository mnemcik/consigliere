package worktree

import (
	"context"
	"testing"

	"github.com/mnemcik/consigliere/internal/cgerr"
)

// A worktree.landingBranch from .cg.json reaches git's and gh's argv, so only
// a plain branch name is accepted.
func TestCheckConfiguredLandingBranch(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	for _, ok := range []string{"main", "trunk", "release/2.x"} {
		if err := CheckConfiguredLandingBranch(ctx, dir, ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "-x", "--upload-pack=touch x", "a..b", "@{-1}", "bad name", "x.lock"} {
		err := CheckConfiguredLandingBranch(ctx, dir, bad)
		wantExitMsg(t, err, cgerr.ExitUsage, "worktree.landingBranch")
	}
}

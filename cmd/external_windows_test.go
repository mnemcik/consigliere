package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/mnemcik/consigliere/internal/workspace"
)

// R4 (specs/gh-586-link-targets): a .cg.json that is a link to nothing on a share
// can't be read. It doesn't count as one that leads nowhere, which needs a lookup.
func TestLinkToAShareIsNotDangling(t *testing.T) {
	for target, want := range map[string]bool{`\\localhost\no-share\c.json`: false, "none": true} {
		dir := t.TempDir()
		p := filepath.Join(dir, workspace.ConfigFile)
		if err := os.Symlink(target, p); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
		if got := danglingConfig(dir, dir); (got == p) != want {
			t.Errorf("%s: %q", target, got)
		}
	}
}

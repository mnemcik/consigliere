package cmd

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mnemcik/consigliere/internal/gitx"
	"github.com/mnemcik/consigliere/internal/nofollow"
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

// R1, R2 (specs/gh-586-link-targets): cg share looks at where the workspace's folder in
// the main checkout leads, but not at the main checkout's own folder.
func TestShareRootBehindALink(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	repo := newGitRepo(t, filepath.Join(t.TempDir(), "repo"), "kb", `{"type":"consigliere"}`)
	wt := addWorktree(t, repo)
	kb := filepath.Join(repo, "kb")
	if err := os.Rename(kb, kb+".away"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(`\\localhost\no-share\kb`, kb); err != nil {
		t.Skipf("no symlinks here: %v", err)
	}
	t.Chdir(filepath.Join(wt, "kb"))
	_, err := landedWorkspaceRoot(cmdIn(t))
	if !errors.Is(err, nofollow.ErrElsewhere) || !strings.Contains(err.Error(), "kb") {
		t.Errorf("a link to a share: %v", err)
	}
}

func TestShareRootReachedThroughAVolumeName(t *testing.T) {
	if !gitx.Available() {
		t.Skip("git not available")
	}
	dir := t.TempDir()
	repo := newGitRepo(t, filepath.Join(dir, "repo"), ".", `{"type":"consigliere"}`)
	vol := filepath.VolumeName(repo)
	out, err := exec.CommandContext(t.Context(), "mountvol", vol+`\`, "/L").Output() //nolint:gosec // a test fixture
	if err != nil {
		t.Skipf("no volume name: %v", err)
	}
	at := filepath.Join(dir, "j")
	target := strings.TrimSpace(string(out)) + strings.TrimPrefix(repo, vol+`\`)
	if out, err := exec.CommandContext(t.Context(), "cmd", "/c", "mklink", "/J", at, target).CombinedOutput(); err != nil { //nolint:gosec // as above
		t.Fatalf("junction: %v %s", err, out)
	}
	t.Chdir(at)
	if _, err := landedWorkspaceRoot(cmdIn(t)); err != nil {
		t.Errorf("the main checkout itself was checked: %v", err)
	}
}

// R5 (specs/gh-586-link-targets): a folder with all three markers, one of them a link to
// a share, may be a workspace of its own. In the workspace around it, the push check
// then only refuses. A folder that lacks a marker changes nothing.
func TestPushGateMarkerOnAShare(t *testing.T) {
	ext, ws := externalClone(t, "org/r"), policyWorkspace(t, "| org/r | pr |\n")
	for name, feature := range map[string]string{"all three": "", "one missing": "allow", "none linked": ""} {
		inner := filepath.Join(ws, name)
		writeFile(t, inner, "areas/INDEX.md", "x")
		if name != "one missing" {
			writeFile(t, inner, "projects/TODO.md", "x")
		}
		wantMain := "deny"
		if name == "none linked" {
			writeFile(t, inner, "CLAUDE.md", "x")
			wantMain = "" // a workspace of its own, without a policy
		} else if err := os.Symlink(`\\localhost\no-share\CLAUDE.md`, filepath.Join(inner, "CLAUDE.md")); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
		setHookEnv(t, "", inner)
		for command, want := range map[string]string{"git push origin main": wantMain, "git push origin feature": feature} {
			if got, _ := hookMessage(t, pushGate(t, "", ext, command)); got != want {
				t.Errorf("%s: %q: got %q, want %q", name, command, got, want)
			}
		}
	}
}

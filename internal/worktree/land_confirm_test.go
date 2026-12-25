package worktree

import (
	"strings"
	"testing"
)

// #406 T2: a landing branch that starts with "-" gets no command in the
// confirmation text; a plain one does.
func TestLandConfirmTextOptionLikeBranch(t *testing.T) {
	for _, b := range []string{"-x", "--upload-pack=x", "-"} {
		got := landConfirmText(b, "abc123")
		if strings.Contains(got, "`git fetch") || !strings.Contains(got, "no command is given") {
			t.Errorf("%q: %s", b, got)
		}
	}
	got := landConfirmText("main", "abc123")
	if !strings.Contains(got, "`git fetch origin refs/heads/main && git merge-base --is-ancestor abc123 refs/remotes/origin/main`") {
		t.Errorf("plain branch: %s", got)
	}
}

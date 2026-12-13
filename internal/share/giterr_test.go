package share

import (
	"errors"
	"strings"
	"testing"
)

// A value cg passed to git that git repeats in its error is neutralised;
// git's own line breaks and the credential redaction stay.
func TestGitErrTextNeutralisesValues(t *testing.T) {
	repo := "https://user:secret@host/r\nFORGED"
	err := errors.New("git ls-remote " + repo + ": exit status 128\nfatal: repository not found")
	got := gitErrText(err, repo)
	if strings.Contains(got, "\nFORGED") || strings.Contains(got, "secret") || !strings.Contains(got, "\nfatal: repository not found") {
		t.Errorf("gitErrText = %q", got)
	}
}

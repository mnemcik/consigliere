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

// A control or invisible character inside the userinfo doesn't stop the
// credential from being redacted.
func TestGitErrTextRedactsBeforeNeutralising(t *testing.T) {
	for _, repo := range []string{"https://user:to\x01ken@host/r", "https://user:to\u200bken@host/r"} {
		err := errors.New("git ls-remote " + repo + ": exit status 128")
		if got := gitErrText(err, repo); strings.Contains(got, "ken@") || !strings.Contains(got, "***@host/r") {
			t.Errorf("gitErrText(%q) = %q", repo, got)
		}
	}
}

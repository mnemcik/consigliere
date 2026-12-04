package shellx

import (
	"slices"
	"testing"
)

func TestWords(t *testing.T) {
	got := Words("a 'b c' \"d\"e  f\ng my\\ dir C:\\x")
	if want := []string{"a", "b c", "de", "f", "g", "my dir", `C:\x`}; !slices.Equal(got, want) {
		t.Errorf("Words = %q, want %q", got, want)
	}
}

func TestJoinContinuations(t *testing.T) {
	if got := JoinContinuations("cg worktree land \\\n  --strategy x \\\r\n y\nz"); got != "cg worktree land    --strategy x   y\nz" {
		t.Errorf("JoinContinuations = %q", got)
	}
}

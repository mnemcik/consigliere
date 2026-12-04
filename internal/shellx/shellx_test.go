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

func TestWordsQuoted(t *testing.T) {
	words, quoted := WordsQuoted(`a "b>c" x'y' '' d>e`)
	if want := []string{"a", "b>c", "xy", "", "d>e"}; !slices.Equal(words, want) {
		t.Errorf("words = %q, want %q", words, want)
	}
	if want := []bool{false, true, true, true, false}; !slices.Equal(quoted, want) {
		t.Errorf("quoted = %v, want %v", quoted, want)
	}
}

func TestJoinContinuations(t *testing.T) {
	if got := JoinContinuations("cg worktree land \\\n  --strategy x \\\r\n y\nz"); got != "cg worktree land    --strategy x   y\nz" {
		t.Errorf("JoinContinuations = %q", got)
	}
}
